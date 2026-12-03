package api

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/httpx"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/mailer"
	minioclient "github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/minio"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/secretshare"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// Files on share links (vault/share_files.go): the template library, a
// project's links, what links received, and the three public routes a guest
// uses — download a file, send a workbook back, list what was sent.

// Limits of the public share routes, per minute: each caller address, and each
// link at twice that (an office behind one address shares a link). Uploads get
// their own, smaller budget.
const (
	sharePublicReadsPerMinute   = 60
	sharePublicUploadsPerMinute = 10
	// A link locks for sharePassphraseWindow after this many wrong passphrases,
	// from any address: each guess costs an Argon2 hash, and a passphrase
	// people type is short.
	sharePassphraseTries  = 10
	sharePassphraseWindow = 15 * time.Minute
)

// errFilesUnavailable: object storage (MinIO) is off or incomplete.
var errFilesUnavailable = vault.ErrFilesUnavailable

// shareSubmissionRule is Bridge's lifecycle rule on the received files'
// prefix: the backstop behind the janitor's purge.
const shareSubmissionRule = "bridge-share-submissions"

// ShareFileStore is the opener of the share files' object storage, for the
// janitor (cmd/web.go).
func ShareFileStore(db *database.DB) func(context.Context) (vault.FileStore, error) {
	return func(context.Context) (vault.FileStore, error) { return minioFileStore(db) }
}

// minioFileStore opens the configured MinIO as the share files' store.
func minioFileStore(db *database.DB) (vault.FileStore, error) {
	s, err := minioclient.LoadSettings(db.SQL, db.Encryptor)
	if err != nil {
		return nil, err
	}
	if !s.Ready() {
		return nil, errFilesUnavailable
	}
	return minioclient.New(s)
}

// openFileStore opens the object storage through files (nil = MinIO) or
// answers 503 when it isn't set up.
func openFileStore(w http.ResponseWriter, r *http.Request, db *database.DB, files func(context.Context) (vault.FileStore, error)) (vault.FileStore, bool) {
	var fs vault.FileStore
	var err error
	if files != nil {
		fs, err = files(r.Context())
	} else {
		fs, err = minioFileStore(db)
	}
	switch {
	case err == nil:
		return fs, true
	case errors.Is(err, errFilesUnavailable):
		jsonError(w, http.StatusServiceUnavailable, "file storage (MinIO) is not configured")
	default:
		jsonServerError(w, r, "open file storage", err)
	}
	return nil, false
}

// sharePassphrase reads the guest's passphrase from the X-Share-Passphrase
// header, percent-encoded (a header can't carry arbitrary UTF-8). Never from
// the query string: URLs stay in proxy and access logs.
func sharePassphrase(r *http.Request) string {
	v := r.Header.Get("X-Share-Passphrase")
	if dec, err := url.PathUnescape(v); err == nil {
		return dec
	}
	return v
}

// sharePublicLimited answers 429 (and reports true) when the caller's address
// or the link is past perMinute requests of this class, or the link is locked
// after too many wrong passphrases.
//
// shortcut: the lock is per link, so whoever holds only the URL can keep a
// link locked with ten wrong tries every 15 minutes; add a per link+address
// key if that is ever used against a recipient.
func sharePublicLimited(m *auth.KeyMeter, w http.ResponseWriter, r *http.Request, token, class string, perMinute int) bool {
	refuse := func(retry int) bool {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		jsonError(w, http.StatusTooManyRequests, "too many requests; try again later")
		return true
	}
	// The address first: once past its own budget it touches no other key, so
	// one caller can neither spend a link's budget for everyone nor fill the
	// meter with tokens it made up.
	if n, retry := m.Hit(class+":ip:"+auth.ClientIP(r), time.Minute); n > perMinute {
		return refuse(retry)
	}
	link := string(secretshare.HashToken(token))
	if n, retry := m.Hit(class+":link:"+link, time.Minute); n > 2*perMinute {
		return refuse(retry)
	}
	// A passphrase is a try, taken here — before it is hashed — and given back
	// by sharePassphraseSettled unless it was wrong: tries that arrive together
	// can't all get through. With none, the page is only asking whether the
	// link needs one: refused while the link is locked, never counted.
	if sharePassphrase(r) != "" {
		if n, retry := m.Hit("pass:"+link, sharePassphraseWindow); n > sharePassphraseTries {
			return refuse(retry)
		}
	} else if n, retry := m.Count("pass:"+link, sharePassphraseWindow); n >= sharePassphraseTries {
		return refuse(retry)
	}
	return false
}

// sharePassphraseSettled gives back the try sharePublicLimited took, unless
// the gate found the passphrase wrong. Call it with the gate's result.
func sharePassphraseSettled(m *auth.KeyMeter, r *http.Request, token string, err error) {
	if sharePassphrase(r) != "" && !errors.Is(err, vault.ErrShareLinkPassphraseBad) {
		m.Forgive("pass:"+string(secretshare.HashToken(token)), sharePassphraseWindow)
	}
}

// sharePublicError answers a public share route's failure: every "not
// redeemable" reason is the same 404 so a guesser can't probe link state, and
// a missing or wrong passphrase is 401.
func sharePublicError(w http.ResponseWriter, r *http.Request, what string, err error) {
	switch {
	case errors.Is(err, vault.ErrShareLinkPassphraseBad):
		jsonError(w, http.StatusUnauthorized, "passphrase required or incorrect")
	case errors.Is(err, vault.ErrShareLinkNotFound),
		errors.Is(err, vault.ErrShareLinkExpired),
		errors.Is(err, vault.ErrShareLinkRevoked),
		errors.Is(err, vault.ErrShareLinkMaxViews):
		jsonError(w, http.StatusNotFound, "share bundle not found")
	default:
		jsonServerError(w, r, what, err)
	}
}

// jsonCodedError is jsonError plus a stable "code" the public page maps to its
// own (translated) message.
func jsonCodedError(w http.ResponseWriter, status int, code, msg string) {
	httpx.WriteJSON(w, status, map[string]string{"error": msg, "code": code})
}

// serveFile writes a stored file as a download: whatever it contains, the
// browser saves it and never renders it in Bridge's origin.
func serveFile(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

type shareFileHandlers struct {
	repo  *vault.SecretRepo
	db    *database.DB
	meter *auth.KeyMeter // public routes' limits; nil = unlimited (tests)
	// files opens the object storage; nil = MinIO from the settings.
	files func(context.Context) (vault.FileStore, error)
	// send delivers one email; nil = mailer.Send.
	send func(context.Context, mailer.Settings, mailer.Message) error
	// notices tracks the owner mails still being sent (tests wait on it).
	notices sync.WaitGroup
}

func (h *shareFileHandlers) registerRoutes(rr routeRegistrar) {
	rr.role("editor", "POST /api/share-files", h.handleUploadTemplate)
	rr.role("editor", "GET /api/share-files", h.handleListTemplates)
	rr.role("editor", "GET /api/share-files/{id}/download", h.handleDownloadTemplate)
	rr.role("editor", "DELETE /api/share-files/{id}", h.handleDeleteTemplate)
	rr.role("editor", "GET /api/projects/{id}/share-bundles", h.handleProjectBundles)
	rr.auth("GET /api/share-bundles/{id}/submissions", h.handleListSubmissions)
	rr.auth("GET /api/share-bundles/{id}/submissions/{sid}/download", h.handleDownloadSubmission)
	rr.auth("PATCH /api/share-bundles/{id}/submissions/{sid}", h.handleSetSubmissionStatus)
	rr.auth("DELETE /api/share-bundles/{id}/submissions/{sid}", h.handlePurgeSubmission)
	rr.public("GET /api/share-bundle/{token}/files/{itemId}", h.handlePublicFile)
	rr.public("POST /api/share-bundle/{token}/submissions", h.handlePublicUpload)
	rr.public("GET /api/share-bundle/{token}/submissions", h.handlePublicSubmissions)
}

// optionalProjectID reads project_id from the query or form ("" = none).
func optionalProjectID(v string) (*int64, error) {
	if v == "" {
		return nil, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// handleUploadTemplate godoc
//
//	@Summary		Add a file to hand out on share links
//	@Description	Editor. Multipart "file" (any type, up to 20 MB), stored encrypted in object storage. With "project_id" it joins that project's set and the caller must be on the project's responsible side (404 otherwise); without, it is the caller's own. 503 when object storage (MinIO) is not configured.
//	@Tags			share-files
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			file		formData	file	true	"The file"
//	@Param			project_id	formData	int		false	"Project whose set it joins"
//	@Success		201			{object}	vault.ShareFile
//	@Failure		400			{object}	httpx.ErrorResponse
//	@Failure		401			{object}	httpx.ErrorResponse
//	@Failure		403			{object}	httpx.ErrorResponse
//	@Failure		404			{object}	httpx.ErrorResponse
//	@Failure		503			{object}	httpx.ErrorResponse
//	@Router			/api/share-files [post]
func (h *shareFileHandlers) handleUploadTemplate(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	hdr, data, ok := readUploadFile(w, r, "file", vault.MaxTemplateBytes)
	if !ok {
		return
	}
	projectID, err := optionalProjectID(r.FormValue("project_id"))
	if err != nil {
		jsonBadRequest(w, r, "invalid project_id", err)
		return
	}
	f, err := h.repo.AddTemplate(r.Context(), fs, actor, projectID, hdr.Filename, hdr.Header.Get("Content-Type"), data)
	switch {
	case err == nil:
		jsonCreated(w, f)
	case errors.Is(err, vault.ErrFileInvalid):
		jsonError(w, http.StatusBadRequest, "the file needs a name and some content")
	case errors.Is(err, vault.ErrUploadTooLarge):
		jsonError(w, http.StatusBadRequest, "file too large")
	case errors.Is(err, vault.ErrBundleProjectNotFound):
		jsonError(w, http.StatusNotFound, "project not found")
	case errors.Is(err, vault.ErrSecretForbidden):
		jsonError(w, http.StatusForbidden, "forbidden")
	default:
		jsonServerError(w, r, "store share file", err)
	}
}

// handleListTemplates godoc
//
//	@Summary		List the files to hand out on share links
//	@Description	Editor. With project_id: that project's set, for its responsible side (404 otherwise). Without: the caller's own project-less files (an admin: everyone's).
//	@Tags			share-files
//	@Produce		json
//	@Param			project_id	query		int	false	"Project"
//	@Success		200			{object}	ListEnvelope[vault.ShareFile]
//	@Failure		400			{object}	httpx.ErrorResponse
//	@Failure		401			{object}	httpx.ErrorResponse
//	@Failure		404			{object}	httpx.ErrorResponse
//	@Router			/api/share-files [get]
func (h *shareFileHandlers) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	projectID, err := optionalProjectID(r.URL.Query().Get("project_id"))
	if err != nil {
		jsonBadRequest(w, r, "invalid project_id", err)
		return
	}
	files, err := h.repo.ListTemplates(r.Context(), actor, projectID)
	switch {
	case err == nil:
		jsonPaged(w, r, files)
	case errors.Is(err, vault.ErrBundleProjectNotFound):
		jsonError(w, http.StatusNotFound, "project not found")
	default:
		jsonServerError(w, r, "list share files", err)
	}
}

// handleDownloadTemplate godoc
//
//	@Summary		Download a file kept for share links
//	@Description	Editor; the file must be in the caller's reach (own, or of a project on whose responsible side they are), else 404. Sent as an attachment.
//	@Tags			share-files
//	@Produce		application/octet-stream
//	@Param			id	path		int	true	"File ID"
//	@Success		200	{file}		binary
//	@Failure		400	{object}	httpx.ErrorResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		404	{object}	httpx.ErrorResponse
//	@Failure		503	{object}	httpx.ErrorResponse
//	@Router			/api/share-files/{id}/download [get]
func (h *shareFileHandlers) handleDownloadTemplate(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid file id", err)
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	f, data, err := h.repo.OpenTemplate(r.Context(), fs, actor, id)
	switch {
	case err == nil:
		serveFile(w, f.Filename, data)
	case errors.Is(err, vault.ErrShareFileNotFound):
		jsonError(w, http.StatusNotFound, "share file not found")
	default:
		jsonServerError(w, r, "read share file", err)
	}
}

// handleDeleteTemplate godoc
//
//	@Summary		Delete a file kept for share links
//	@Description	Editor; same reach as the download (404 otherwise). The content is deleted and the file drops out of every link that carried it.
//	@Tags			share-files
//	@Param			id	path	int	true	"File ID"
//	@Success		204
//	@Failure		400	{object}	httpx.ErrorResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		404	{object}	httpx.ErrorResponse
//	@Failure		503	{object}	httpx.ErrorResponse
//	@Router			/api/share-files/{id} [delete]
func (h *shareFileHandlers) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid file id", err)
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	switch err := h.repo.DeleteTemplate(r.Context(), fs, actor, id); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, vault.ErrShareFileNotFound):
		jsonError(w, http.StatusNotFound, "share file not found")
	default:
		jsonServerError(w, r, "delete share file", err)
	}
}

// handleProjectBundles godoc
//
//	@Summary		A project's share links
//	@Description	Editor on the project's responsible side — an org unit holding the project's "responsible" grant is the caller's or below it — or admin; anyone else gets 404, including editors who see the project through its creator or global grant. Every link tied to the project, whoever created it, with what each received.
//	@Tags			share-bundles
//	@Produce		json
//	@Param			id			path		int	true	"Project ID"
//	@Param			page		query		int	false	"Page (1-based)"
//	@Param			per_page	query		int	false	"Page size (max 200); omit for every row"
//	@Success		200			{object}	ListEnvelope[vault.BundleView]
//	@Failure		400			{object}	httpx.ErrorResponse
//	@Failure		401			{object}	httpx.ErrorResponse
//	@Failure		404			{object}	httpx.ErrorResponse
//	@Router			/api/projects/{id}/share-bundles [get]
func (h *shareFileHandlers) handleProjectBundles(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid project id", err)
		return
	}
	bundles, err := h.repo.ListProjectBundles(r.Context(), actor, id)
	switch {
	case err == nil:
		jsonPaged(w, r, bundles)
	case errors.Is(err, vault.ErrBundleNotFound):
		jsonError(w, http.StatusNotFound, "project not found")
	default:
		jsonServerError(w, r, "list project share bundles", err)
	}
}

// submissionIDs reads {id} and {sid}.
func submissionIDs(w http.ResponseWriter, r *http.Request) (bundleID, subID int64, ok bool) {
	bundleID, err := pathInt64(r, "id")
	if err == nil {
		subID, err = pathInt64(r, "sid")
	}
	if err != nil {
		jsonBadRequest(w, r, "invalid id", err)
		return 0, 0, false
	}
	return bundleID, subID, true
}

// submissionError maps the link-side submission errors.
func submissionError(w http.ResponseWriter, r *http.Request, what string, err error) {
	switch {
	case errors.Is(err, vault.ErrBundleNotFound):
		jsonError(w, http.StatusNotFound, "share bundle not found")
	case errors.Is(err, vault.ErrSubmissionNotFound):
		jsonError(w, http.StatusNotFound, "submission not found")
	case errors.Is(err, vault.ErrSubmissionPurged):
		jsonError(w, http.StatusGone, "this file's content was purged")
	case errors.Is(err, vault.ErrSubmissionStatusInvalid):
		jsonError(w, http.StatusBadRequest, "status must be received, downloaded, processed or rejected")
	default:
		jsonServerError(w, r, what, err)
	}
}

// handleListSubmissions godoc
//
//	@Summary		Files a share link received
//	@Description	The link's owner, an admin, or an editor on the responsible side of the link's project (others get 404). Newest first; a purged file keeps its row and fingerprint.
//	@Tags			share-bundles
//	@Produce		json
//	@Param			id			path		int	true	"Bundle ID"
//	@Param			page		query		int	false	"Page (1-based)"
//	@Param			per_page	query		int	false	"Page size (max 200); omit for every row"
//	@Success		200			{object}	ListEnvelope[vault.Submission]
//	@Failure		400			{object}	httpx.ErrorResponse
//	@Failure		401			{object}	httpx.ErrorResponse
//	@Failure		404			{object}	httpx.ErrorResponse
//	@Router			/api/share-bundles/{id}/submissions [get]
func (h *shareFileHandlers) handleListSubmissions(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid bundle id", err)
		return
	}
	subs, err := h.repo.ListSubmissions(r.Context(), actor, id)
	if err != nil {
		submissionError(w, r, "list submissions", err)
		return
	}
	jsonPaged(w, r, subs)
}

// handleDownloadSubmission godoc
//
//	@Summary		Download a file a share link received
//	@Description	Same callers as the list. Sent as an attachment; every download is written to the link's access log with the caller, and a file nobody had touched becomes "downloaded". 410 when the content was purged.
//	@Tags			share-bundles
//	@Produce		application/octet-stream
//	@Param			id	path		int	true	"Bundle ID"
//	@Param			sid	path		int	true	"Submission ID"
//	@Success		200	{file}		binary
//	@Failure		400	{object}	httpx.ErrorResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		404	{object}	httpx.ErrorResponse
//	@Failure		410	{object}	httpx.ErrorResponse
//	@Failure		503	{object}	httpx.ErrorResponse
//	@Router			/api/share-bundles/{id}/submissions/{sid}/download [get]
func (h *shareFileHandlers) handleDownloadSubmission(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	bundleID, subID, ok := submissionIDs(w, r)
	if !ok {
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	f, data, err := h.repo.OpenSubmission(r.Context(), fs, actor, bundleID, subID)
	if err != nil {
		submissionError(w, r, "read submission", err)
		return
	}
	serveFile(w, f.Filename, data)
}

type submissionStatusRequest struct {
	Status string `json:"status"`
	// Note belongs to the status: the import batch for "processed", the reason
	// for "rejected". Each status change replaces it.
	Note string `json:"note"`
}

// handleSetSubmissionStatus godoc
//
//	@Summary		Record what was done with a received file
//	@Description	Same callers as the list. status is received, downloaded, processed (imported: note holds e.g. the batch number) or rejected (returned for correction: note says why); the note is replaced with each change. "processed" starts the short retention: the content is purged 30 days later, and 60 days after receipt at the latest.
//	@Tags			share-bundles
//	@Accept			json
//	@Produce		json
//	@Param			id		path		int						true	"Bundle ID"
//	@Param			sid		path		int						true	"Submission ID"
//	@Param			body	body		submissionStatusRequest	true	"Status and note"
//	@Success		200		{object}	vault.Submission
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Router			/api/share-bundles/{id}/submissions/{sid} [patch]
func (h *shareFileHandlers) handleSetSubmissionStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	bundleID, subID, ok := submissionIDs(w, r)
	if !ok {
		return
	}
	var req submissionStatusRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}
	sub, err := h.repo.SetSubmissionStatus(r.Context(), actor, bundleID, subID, req.Status, req.Note)
	if err != nil {
		submissionError(w, r, "set submission status", err)
		return
	}
	jsonOK(w, sub)
}

// handlePurgeSubmission godoc
//
//	@Summary		Purge a received file now
//	@Description	The link's owner or an admin (others get 404, the project's side included: it reads, it does not destroy). Deletes the content; the row and its fingerprint stay.
//	@Tags			share-bundles
//	@Param			id	path	int	true	"Bundle ID"
//	@Param			sid	path	int	true	"Submission ID"
//	@Success		204
//	@Failure		400	{object}	httpx.ErrorResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		404	{object}	httpx.ErrorResponse
//	@Failure		503	{object}	httpx.ErrorResponse
//	@Router			/api/share-bundles/{id}/submissions/{sid} [delete]
func (h *shareFileHandlers) handlePurgeSubmission(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	bundleID, subID, ok := submissionIDs(w, r)
	if !ok {
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	if err := h.repo.PurgeSubmission(r.Context(), fs, actor, bundleID, subID); err != nil {
		submissionError(w, r, "purge submission", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// publicToken reads {token}, sets the public routes' hardened headers and
// applies their limits. False = already answered.
func (h *shareFileHandlers) publicToken(w http.ResponseWriter, r *http.Request, class string, perMinute int) (string, bool) {
	token := r.PathValue("token")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if token == "" {
		jsonError(w, http.StatusNotFound, "share bundle not found")
		return "", false
	}
	return token, !sharePublicLimited(h.meter, w, r, token, class, perMinute)
}

func redeemMeta(r *http.Request) vault.RedeemMeta {
	return vault.RedeemMeta{RemoteIP: auth.ClientIP(r), UserAgent: r.UserAgent()}
}

// handlePublicFile godoc
//
//	@Summary		Download a file from a share bundle
//	@Description	Public, no auth; the token is the capability and the passphrase, when the bundle has one, goes percent-encoded in X-Share-Passphrase. itemId is a file's "id" in the redeemed "files". Same gates as redeeming (404 / 401), but it counts no view. Sent as an attachment; the download is logged by file name. 429 past the per-address or per-link limit.
//	@Tags			share-bundles
//	@Produce		application/octet-stream
//	@Param			token				path		string	true	"Raw bundle token"
//	@Param			itemId				path		int		true	"File item ID"
//	@Param			X-Share-Passphrase	header		string	false	"Passphrase, percent-encoded"
//	@Success		200					{file}		binary
//	@Failure		401					{object}	httpx.ErrorResponse
//	@Failure		404					{object}	httpx.ErrorResponse
//	@Failure		429					{object}	httpx.ErrorResponse
//	@Failure		503					{object}	httpx.ErrorResponse
//	@Router			/api/share-bundle/{token}/files/{itemId} [get]
func (h *shareFileHandlers) handlePublicFile(w http.ResponseWriter, r *http.Request) {
	token, ok := h.publicToken(w, r, "read", sharePublicReadsPerMinute)
	if !ok {
		return
	}
	itemID, err := pathInt64(r, "itemId")
	if err != nil {
		jsonError(w, http.StatusNotFound, "share bundle not found")
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	f, data, err := h.repo.OpenBundleFile(r.Context(), fs, token, sharePassphrase(r), redeemMeta(r), itemID)
	sharePassphraseSettled(h.meter, r, token, err)
	if err != nil {
		sharePublicError(w, r, "read share file", err)
		return
	}
	serveFile(w, f.Filename, data)
}

// handlePublicUpload godoc
//
//	@Summary		Send a workbook back through a share bundle
//	@Description	Public, no auth; for a bundle that accepts files. Multipart "file" plus an optional "note". Only a plain .xlsx within the link's size cap, and as many files as the link accepts: refusals carry a "code" (not_xlsx, has_macros, has_external_links, too_large, limit_reached). The file is stored encrypted; the answer is the receipt, with the SHA-256 both sides can quote. The link's owner is mailed (once per burst). 404 for a bundle that takes no files.
//	@Tags			share-bundles
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			token				path		string	true	"Raw bundle token"
//	@Param			X-Share-Passphrase	header		string	false	"Passphrase, percent-encoded"
//	@Param			file				formData	file	true	"The .xlsx workbook"
//	@Param			note				formData	string	false	"A note for whoever receives it"
//	@Success		201					{object}	vault.SubmissionReceipt
//	@Failure		400					{object}	httpx.ErrorResponse
//	@Failure		401					{object}	httpx.ErrorResponse
//	@Failure		404					{object}	httpx.ErrorResponse
//	@Failure		409					{object}	httpx.ErrorResponse
//	@Failure		413					{object}	httpx.ErrorResponse
//	@Failure		429					{object}	httpx.ErrorResponse
//	@Failure		503					{object}	httpx.ErrorResponse
//	@Router			/api/share-bundle/{token}/submissions [post]
func (h *shareFileHandlers) handlePublicUpload(w http.ResponseWriter, r *http.Request) {
	token, ok := h.publicToken(w, r, "upload", sharePublicUploadsPerMinute)
	if !ok {
		return
	}
	pass, meta := sharePassphrase(r), redeemMeta(r)
	// Gate before reading the body: without a live link that takes files and
	// its passphrase, nothing is buffered.
	maxBytes, err := h.repo.UploadCap(r.Context(), token, pass, meta)
	sharePassphraseSettled(h.meter, r, token, err)
	if err != nil {
		sharePublicError(w, r, "check upload", err)
		return
	}
	fs, ok := openFileStore(w, r, h.db, h.files)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1<<20)
	if err := r.ParseMultipartForm(maxBytes + 1<<20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			jsonCodedError(w, http.StatusRequestEntityTooLarge, "too_large", "file too large")
			return
		}
		jsonBadRequest(w, r, "malformed upload", err)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		jsonBadRequest(w, r, "missing file", err)
		return
	}
	defer file.Close()
	// One byte past the cap is enough for the repo to say "too large".
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		jsonServerError(w, r, "read upload", err)
		return
	}
	rec, notice, err := h.repo.AddSubmission(r.Context(), fs, token, pass, meta, hdr.Filename, hdr.Header.Get("Content-Type"), r.FormValue("note"), data)
	switch {
	case err == nil:
		h.notifyOwner(notice)
		jsonCreated(w, rec)
	case errors.Is(err, vault.ErrFileNotXLSX):
		jsonCodedError(w, http.StatusBadRequest, "not_xlsx", "only .xlsx workbooks are accepted")
	case errors.Is(err, vault.ErrFileHasMacros):
		jsonCodedError(w, http.StatusBadRequest, "has_macros", "the workbook contains macros")
	case errors.Is(err, vault.ErrFileHasExternalLinks):
		jsonCodedError(w, http.StatusBadRequest, "has_external_links", "the workbook links to other files")
	case errors.Is(err, vault.ErrUploadTooLarge):
		jsonCodedError(w, http.StatusRequestEntityTooLarge, "too_large", "file too large")
	case errors.Is(err, vault.ErrUploadLimit):
		jsonCodedError(w, http.StatusConflict, "limit_reached", "this link has received all the files it accepts")
	default:
		sharePublicError(w, r, "store submission", err)
	}
}

// handlePublicSubmissions godoc
//
//	@Summary		List what was sent through a share bundle
//	@Description	Public, no auth; same gates as redeeming, counts no view. Name, size, SHA-256, note and time of each file this link received, newest first — never the content, nor what was done with it.
//	@Tags			share-bundles
//	@Produce		json
//	@Param			token				path		string	true	"Raw bundle token"
//	@Param			X-Share-Passphrase	header		string	false	"Passphrase, percent-encoded"
//	@Success		200					{object}	ListEnvelope[vault.SubmissionReceipt]
//	@Failure		401					{object}	httpx.ErrorResponse
//	@Failure		404					{object}	httpx.ErrorResponse
//	@Failure		429					{object}	httpx.ErrorResponse
//	@Router			/api/share-bundle/{token}/submissions [get]
func (h *shareFileHandlers) handlePublicSubmissions(w http.ResponseWriter, r *http.Request) {
	token, ok := h.publicToken(w, r, "read", sharePublicReadsPerMinute)
	if !ok {
		return
	}
	sent, err := h.repo.ListBundleSubmissions(r.Context(), token, sharePassphrase(r), redeemMeta(r))
	sharePassphraseSettled(h.meter, r, token, err)
	if err != nil {
		sharePublicError(w, r, "list submissions", err)
		return
	}
	jsonPaged(w, r, sent)
}

// notifyOwner mails the link's owner that a file arrived, in the background:
// the guest's upload never waits on SMTP. Only the first file of a burst
// sends, and a missing address or unconfigured SMTP sends nothing.
func (h *shareFileHandlers) notifyOwner(n *vault.SubmissionNotice) {
	if n == nil || !n.First || n.OwnerEmail == "" {
		return
	}
	h.notices.Add(1)
	go func() {
		defer h.notices.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		settings, err := mailer.LoadSettings(ctx, h.db.SQL, h.db.Encryptor)
		if err != nil {
			if !errors.Is(err, mailer.ErrNotConfigured) {
				log.Printf("[share-files] notice for bundle %d: load smtp settings: %v", n.BundleID, err)
			}
			return
		}
		where := settings.LinkBaseURL + "/shares"
		if n.ProjectID != nil {
			where = settings.LinkBaseURL + "/projects/" + strconv.FormatInt(*n.ProjectID, 10) + "?tab=planilhas"
		}
		msg, err := mailer.SubmissionEmail(mailer.SubmissionData{
			Name: n.OwnerName, Title: cmp.Or(n.Title, "Compartilhamento"), Recipient: n.Recipient, Filename: n.Filename, URL: where,
		})
		if err != nil {
			log.Printf("[share-files] notice for bundle %d: %v", n.BundleID, err)
			return
		}
		msg.To = n.OwnerEmail
		send := h.send
		if send == nil {
			send = mailer.Send
		}
		if err := send(ctx, settings, msg); err != nil {
			log.Printf("[share-files] notice for bundle %d: %v", n.BundleID, err)
		}
	}()
}
