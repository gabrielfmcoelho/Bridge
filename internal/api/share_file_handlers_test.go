package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/mailer"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// memFileStore is an in-memory vault.FileStore.
type memFileStore struct {
	mu    sync.Mutex
	objs  map[string][]byte
	rules []string // EnsureRule calls, as "id prefix days"
}

func (m *memFileStore) EnsureRule(_ context.Context, id, prefix string, days int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = append(m.rules, id+" "+prefix+" "+strconv.Itoa(days))
	return nil
}

func (m *memFileStore) PutBytes(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objs[key] = append([]byte(nil), data...)
	return nil
}

func (m *memFileStore) GetBytes(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.objs[key]; ok {
		return b, nil
	}
	return nil, errors.New("no such object")
}

func (m *memFileStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objs, key)
	return nil
}

const testXLSXType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// testXLSX builds a minimal workbook; extra names are added as entries.
func testXLSX(t *testing.T, extra ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, n := range append([]string{"[Content_Types].xml", "xl/workbook.xml"}, extra...) {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("<x/>"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// uploadReq builds a multipart request with one "file" part and form fields.
func uploadReq(t *testing.T, method, target, filename, contentType string, data []byte, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	hdr.Set("Content-Type", contentType)
	part, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	r := httptest.NewRequest(method, target, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return r
}

// exchangeHandlerFixture is the bundle fixture plus a project whose
// responsible org unit is NTGD, an in-memory file store and captured mail.
type exchangeHandlerFixture struct {
	*bundleHandlerFixture
	files   *memFileStore
	h       *shareFileHandlers
	bh      *bundleHandlers
	project int64
	ntgd    int64
	mailMu  sync.Mutex
	mails   []mailer.Message
}

func newExchangeHandlerFixture(t *testing.T) *exchangeHandlerFixture {
	t.Helper()
	f := &exchangeHandlerFixture{bundleHandlerFixture: newBundleHandlerFixture(t), files: &memFileStore{objs: map[string][]byte{}}}
	if err := f.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'ntgd'`).Scan(&f.ntgd); err != nil {
		t.Fatal(err)
	}
	if err := f.d.SQL.QueryRow(`INSERT INTO projects (name) VALUES ('Gestor') RETURNING id`).Scan(&f.project); err != nil {
		t.Fatal(err)
	}
	if err := store.NewAssetEntidadeRepo(f.d.SQL).Replace(context.Background(), f.d.SQL, store.AssetProject, f.project,
		models.AssetGrants{ResponsibleEntidadeIDs: []int64{f.ntgd}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.SQL.Exec(`UPDATE users SET email = 'owner@sead.example' WHERE id = ?`, f.owner.ID); err != nil {
		t.Fatal(err)
	}
	// SMTP "configured": the notice path loads settings before it sends.
	for k, v := range map[string]string{"smtp_enabled": "true", "smtp_host": "smtp.example", "smtp_port": "587", "smtp_from": "bridge@sead.example", "smtp_link_base_url": "https://bridge.example"} {
		if _, err := f.d.SQL.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, k, v); err != nil {
			t.Fatalf("seed smtp setting %s: %v", k, err)
		}
	}
	files := func(context.Context) (vault.FileStore, error) { return f.files, nil }
	send := func(_ context.Context, _ mailer.Settings, m mailer.Message) error {
		f.mailMu.Lock()
		defer f.mailMu.Unlock()
		f.mails = append(f.mails, m)
		return nil
	}
	f.h = &shareFileHandlers{repo: f.repo, db: f.d, files: files, send: send}
	f.bh = &bundleHandlers{repo: f.repo, db: f.d, files: files, send: send}
	return f
}

// onNTGD is f.as plus the visible set of an NTGD member.
func (f *exchangeHandlerFixture) onNTGD(u *models.User, r *http.Request) *http.Request {
	r = f.as(u, r)
	return r.WithContext(store.WithScope(r.Context(), store.Scope{EntidadeIDs: []int64{f.ntgd}}))
}

func (f *exchangeHandlerFixture) sentMails() []mailer.Message {
	f.mailMu.Lock()
	defer f.mailMu.Unlock()
	return append([]mailer.Message(nil), f.mails...)
}

func decodeJSONAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

// The passphrase travels in a header, percent-encoded; the query string —
// which proxies and access logs keep — is not read at all.
func TestPublicBundle_PassphraseInHeaderOnly(t *testing.T) {
	f := newBundleHandlerFixture(t)
	h := &publicBundleHandlers{repo: f.repo, db: f.d}
	tok, _, err := f.repo.CreateBundle(context.Background(), f.actor,
		[]vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: f.secretID}},
		vault.CreateBundleOpts{TTL: time.Hour, Passphrase: "não sei"})
	if err != nil {
		t.Fatal(err)
	}
	redeem := func(target, header string) int {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.SetPathValue("token", tok)
		if header != "" {
			r.Header.Set("X-Share-Passphrase", header)
		}
		rec := httptest.NewRecorder()
		h.handleRedeem(rec, r)
		return rec.Code
	}
	if code := redeem("/api/share-bundle/"+tok+"?passphrase=n%C3%A3o%20sei", ""); code != http.StatusUnauthorized {
		t.Errorf("passphrase in the query string: status %d, want 401", code)
	}
	if code := redeem("/api/share-bundle/"+tok, "n%C3%A3o%20sei"); code != http.StatusOK {
		t.Errorf("passphrase in the header: status %d, want 200", code)
	}
}

func TestPublicBundle_RateLimitAndPassphraseLock(t *testing.T) {
	f := newBundleHandlerFixture(t)
	h := &publicBundleHandlers{repo: f.repo, db: f.d, meter: auth.NewKeyMeter()}
	tok, _, err := f.repo.CreateBundle(context.Background(), f.actor,
		[]vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: f.secretID}},
		vault.CreateBundleOpts{TTL: time.Hour, Passphrase: "certa"})
	if err != nil {
		t.Fatal(err)
	}
	redeem := func(ip, pass string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/share-bundle/"+tok, nil)
		r.RemoteAddr = ip + ":1234"
		r.SetPathValue("token", tok)
		r.Header.Set("X-Share-Passphrase", pass)
		rec := httptest.NewRecorder()
		h.handleRedeem(rec, r)
		return rec
	}
	// Opening the page asks with no passphrase at all, on every load: those
	// questions never lock the link.
	for i := 0; i < sharePassphraseTries+2; i++ {
		if rec := redeem("198.51.100.250", ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("probe %d: status %d", i, rec.Code)
		}
	}
	if rec := redeem("198.51.100.250", "certa"); rec.Code != http.StatusOK {
		t.Fatalf("right passphrase after %d page loads: status %d", sharePassphraseTries+2, rec.Code)
	}
	// Wrong passphrases from many addresses: the link locks, not the address.
	for i := 0; i < sharePassphraseTries; i++ {
		if rec := redeem("198.51.100."+strconv.Itoa(i+1), "errada"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("try %d: status %d", i, rec.Code)
		}
	}
	rec := redeem("198.51.100.200", "certa")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("right passphrase on a locked link: status %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}

	// One address hammering another link is cut off, whatever it sends.
	h.meter = auth.NewKeyMeter()
	for i := 0; i < sharePublicReadsPerMinute; i++ {
		if rec := redeem("203.0.113.5", "certa"); rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d", i, rec.Code)
		}
	}
	if rec := redeem("203.0.113.5", "certa"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request past the limit: status %d", rec.Code)
	}
	if rec := redeem("203.0.113.6", "certa"); rec.Code != http.StatusOK {
		t.Fatalf("another address was cut off too: status %d", rec.Code)
	}
}

// The whole exchange through the HTTP handlers: templates in, link out, file
// down, workbook back, SEAD reads it.
func TestShareFileHandlers_Exchange(t *testing.T) {
	f := newExchangeHandlerFixture(t)
	tpl := testXLSX(t)
	pid := strconv.FormatInt(f.project, 10)

	// Template library.
	rec := httptest.NewRecorder()
	f.h.handleUploadTemplate(rec, f.onNTGD(f.owner, uploadReq(t, http.MethodPost, "/api/share-files", "2-pessoas.xlsx", testXLSXType, tpl, map[string]string{"project_id": pid})))
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload template: %d %s", rec.Code, rec.Body)
	}
	file := decodeJSONAs[vault.ShareFile](t, rec)
	rec = httptest.NewRecorder()
	f.h.handleListTemplates(rec, f.onNTGD(f.owner, httptest.NewRequest(http.MethodGet, "/api/share-files?project_id="+pid, nil)))
	if rec.Code != http.StatusOK || len(decodeEnvelopeData(t, rec)) != 1 {
		t.Fatalf("list templates: %d %s", rec.Code, rec.Body)
	}
	// Off the responsible side — here an editor of another org unit — the
	// project's set does not exist.
	var etipi int64
	if err := f.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'etipi'`).Scan(&etipi); err != nil {
		t.Fatal(err)
	}
	offSide := f.as(f.other, httptest.NewRequest(http.MethodGet, "/api/share-files?project_id="+pid, nil))
	offSide = offSide.WithContext(store.WithScope(offSide.Context(), store.Scope{EntidadeIDs: []int64{etipi}}))
	rec = httptest.NewRecorder()
	f.h.handleListTemplates(rec, offSide)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("list templates off-side: %d", rec.Code)
	}

	// A request that is refused sets nothing on the bucket.
	rec = httptest.NewRecorder()
	viewer := &models.User{ID: f.other.ID, Username: "other", Role: "viewer"}
	f.bh.handleCreate(rec, f.onNTGD(viewer, httptest.NewRequest(http.MethodPost, "/api/share-bundles",
		strings.NewReader(`{"title":"x","ttl_seconds":3600,"accepts_uploads":true}`))))
	if rec.Code != http.StatusForbidden || len(f.files.rules) != 0 {
		t.Fatalf("viewer creating an upload link: %d, bucket rules %v", rec.Code, f.files.rules)
	}

	// A link that takes files back gets a passphrase from Bridge, shown once.
	body := `{"title":"SSP","ttl_seconds":3600,"accepts_uploads":true,"project_id":` + pid + `,"items":[{"type":"file","ref_id":` + strconv.FormatInt(file.ID, 10) + `}]}`
	rec = httptest.NewRecorder()
	f.bh.handleCreate(rec, f.onNTGD(f.owner, httptest.NewRequest(http.MethodPost, "/api/share-bundles", strings.NewReader(body))))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create link: %d %s", rec.Code, rec.Body)
	}
	link := decodeJSONAs[struct {
		ID         int64  `json:"id"`
		Token      string `json:"token"`
		Passphrase string `json:"passphrase"`
	}](t, rec)
	if len(link.Passphrase) < 16 || link.Token == "" {
		t.Fatalf("link = %+v", link)
	}
	// The first such link puts the retention backstop on the bucket.
	if len(f.files.rules) != 1 || f.files.rules[0] != "bridge-share-submissions bridge/share-files/submission/ 61" {
		t.Fatalf("bucket rules = %v", f.files.rules)
	}
	guest := func(r *http.Request) *http.Request {
		r.SetPathValue("token", link.Token)
		r.Header.Set("X-Share-Passphrase", link.Passphrase)
		return r
	}

	// The emailed link never carries that passphrase.
	rec = httptest.NewRecorder()
	sendReq := f.as(f.owner, httptest.NewRequest(http.MethodPost, "/api/share-bundles/1/send", strings.NewReader(`{"emails":["orgao@ssp.example"]}`)))
	sendReq.SetPathValue("id", strconv.FormatInt(link.ID, 10))
	f.bh.handleSend(rec, sendReq)
	mails := f.sentMails()
	if rec.Code != http.StatusOK || len(mails) != 1 {
		t.Fatalf("send: %d %s (%d mails)", rec.Code, rec.Body, len(mails))
	}
	if strings.Contains(mails[0].Body+mails[0].HTML, link.Passphrase) || !strings.Contains(mails[0].Body, "outro canal") {
		t.Fatalf("link mail carries the passphrase or does not say where it comes from:\n%s", mails[0].Body)
	}

	// Guest: the page lists the file, the download is an attachment.
	ph := &publicBundleHandlers{repo: f.repo, db: f.d}
	rec = httptest.NewRecorder()
	ph.handleRedeem(rec, guest(httptest.NewRequest(http.MethodGet, "/api/share-bundle/x", nil)))
	page := decodeJSONAs[struct {
		Files          []vault.BundleFileItem `json:"files"`
		AcceptsUploads bool                   `json:"accepts_uploads"`
	}](t, rec)
	if rec.Code != http.StatusOK || len(page.Files) != 1 || !page.AcceptsUploads {
		t.Fatalf("redeem: %d %s", rec.Code, rec.Body)
	}
	r := guest(httptest.NewRequest(http.MethodGet, "/api/share-bundle/x/files/1", nil))
	r.SetPathValue("itemId", strconv.FormatInt(page.Files[0].ID, 10))
	rec = httptest.NewRecorder()
	f.h.handlePublicFile(rec, r)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), tpl) {
		t.Fatalf("public download: %d (%d bytes)", rec.Code, rec.Body.Len())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "2-pessoas.xlsx") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Errorf("download headers = %v", rec.Header())
	}

	// Guest sends files back: a macro workbook is refused with a code the page
	// can translate, a plain one gets a receipt, and the owner one mail.
	send := func(name string, data []byte) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.h.handlePublicUpload(rec, guest(uploadReq(t, http.MethodPost, "/api/share-bundle/x/submissions", name, testXLSXType, data, map[string]string{"note": "segue"})))
		return rec
	}
	if rec := send("a.xlsx", testXLSX(t, "xl/vbaProject.bin")); rec.Code != http.StatusBadRequest || decodeJSONAs[map[string]string](t, rec)["code"] != "has_macros" {
		t.Fatalf("macro upload: %d %s", rec.Code, rec.Body)
	}
	if rec := send("a.xlsx", append(testXLSX(t), make([]byte, vault.DefaultUploadMaxBytes)...)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload: %d %s", rec.Code, rec.Body)
	}
	filled := testXLSX(t, "xl/worksheets/sheet1.xml")
	rec = send("2-pessoas.xlsx", filled)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	receipt := decodeJSONAs[vault.SubmissionReceipt](t, rec)
	if len(receipt.SHA256) != 64 || receipt.Filename != "2-pessoas.xlsx" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if rec := send("3-projetos.xlsx", filled); rec.Code != http.StatusCreated {
		t.Fatalf("second upload: %d", rec.Code)
	}
	f.h.notices.Wait()
	mails = f.sentMails()
	if len(mails) != 2 || !strings.Contains(mails[1].To, "owner@sead.example") || !strings.Contains(mails[1].Body, "2-pessoas.xlsx") {
		t.Fatalf("owner notices: %d mails, last = %+v", len(mails)-1, mails[len(mails)-1])
	}
	rec = httptest.NewRecorder()
	f.h.handlePublicSubmissions(rec, guest(httptest.NewRequest(http.MethodGet, "/api/share-bundle/x/submissions", nil)))
	if rec.Code != http.StatusOK || len(decodeEnvelopeData(t, rec)) != 2 || strings.Contains(rec.Body.String(), "status") {
		t.Fatalf("guest list: %d %s", rec.Code, rec.Body)
	}

	// SEAD side: the project tab's links, then the file.
	rec = httptest.NewRecorder()
	r = f.onNTGD(f.other, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-bundles", nil))
	r.SetPathValue("id", pid)
	f.h.handleProjectBundles(rec, r)
	if rec.Code != http.StatusOK || len(decodeEnvelopeData(t, rec)) != 1 {
		t.Fatalf("project links: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r = f.as(f.other, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-bundles", nil)) // no org unit on the responsible side
	r.SetPathValue("id", pid)
	f.h.handleProjectBundles(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("project links off-side: %d", rec.Code)
	}
	sub := func(method, tail, body string, u *models.User) *httptest.ResponseRecorder {
		r := f.onNTGD(u, httptest.NewRequest(method, "/api/share-bundles/1/submissions"+tail, strings.NewReader(body)))
		r.SetPathValue("id", strconv.FormatInt(link.ID, 10))
		r.SetPathValue("sid", strconv.FormatInt(receipt.ID, 10))
		rec := httptest.NewRecorder()
		switch {
		case method == http.MethodGet && tail == "":
			f.h.handleListSubmissions(rec, r)
		case method == http.MethodGet:
			f.h.handleDownloadSubmission(rec, r)
		case method == http.MethodPatch:
			f.h.handleSetSubmissionStatus(rec, r)
		default:
			f.h.handlePurgeSubmission(rec, r)
		}
		return rec
	}
	if rec := sub(http.MethodGet, "", "", f.other); rec.Code != http.StatusOK || len(decodeEnvelopeData(t, rec)) != 2 {
		t.Fatalf("list submissions: %d %s", rec.Code, rec.Body)
	}
	if rec := sub(http.MethodGet, "/1/download", "", f.other); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), filled) {
		t.Fatalf("download submission: %d", rec.Code)
	}
	rec = sub(http.MethodPatch, "/1", `{"status":"processed","note":"lote 12"}`, f.other)
	if rec.Code != http.StatusOK || decodeJSONAs[vault.Submission](t, rec).Status != "processed" {
		t.Fatalf("set status: %d %s", rec.Code, rec.Body)
	}
	if rec := sub(http.MethodPatch, "/1", `{"status":"shredded"}`, f.other); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status: %d", rec.Code)
	}
	if rec := sub(http.MethodDelete, "/1", "", f.other); rec.Code != http.StatusNotFound {
		t.Fatalf("purge by a non-owner: %d", rec.Code)
	}
	if rec := sub(http.MethodDelete, "/1", "", f.owner); rec.Code != http.StatusNoContent {
		t.Fatalf("purge by the owner: %d %s", rec.Code, rec.Body)
	}
	if rec := sub(http.MethodGet, "/1/download", "", f.owner); rec.Code != http.StatusGone {
		t.Fatalf("download after purge: %d", rec.Code)
	}
}

// Without object storage nothing that needs it is offered: no link that takes
// files, no template.
func TestShareFileHandlers_NoStorage(t *testing.T) {
	f := newExchangeHandlerFixture(t)
	none := func(context.Context) (vault.FileStore, error) { return nil, errFilesUnavailable }
	f.h.files, f.bh.files = none, none
	rec := httptest.NewRecorder()
	f.bh.handleCreate(rec, f.onNTGD(f.owner, httptest.NewRequest(http.MethodPost, "/api/share-bundles",
		strings.NewReader(`{"title":"x","ttl_seconds":3600,"accepts_uploads":true}`))))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("create upload link: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	f.h.handleUploadTemplate(rec, f.onNTGD(f.owner, uploadReq(t, http.MethodPost, "/api/share-files", "a.xlsx", testXLSXType, testXLSX(t), nil)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("upload template: %d %s", rec.Code, rec.Body)
	}
}

// The owner's preview and a link's "issues" item through the HTTP layer.
func TestBacklogHandlers(t *testing.T) {
	f := newExchangeHandlerFixture(t)
	pid := strconv.FormatInt(f.project, 10)
	for _, it := range []models.Issue{
		{Title: "Login gov.br", Description: "## Critérios\n- entrar com gov.br", Status: "todo", Source: "manual"},
		{Title: "Disco cheio", Status: "todo", Source: "alert"},
		{Title: "Entregue", Status: "done", Source: "manual"},
	} {
		it.ProjectID, it.CreatedBy, it.Priority = &f.project, f.owner.ID, "medium"
		if err := models.CreateIssue(f.d.SQL, &it); err != nil {
			t.Fatal(err)
		}
	}
	preview := func(r *http.Request) *httptest.ResponseRecorder {
		r.SetPathValue("id", pid)
		rec := httptest.NewRecorder()
		f.bh.handleBacklogPreview(rec, r)
		return rec
	}
	rec := preview(f.onNTGD(f.owner, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-backlog", nil)))
	got := decodeJSONAs[vault.BundleBacklog](t, rec)
	if rec.Code != http.StatusOK || len(got.Issues) != 1 || got.Issues[0].Title != "Login gov.br" || !strings.Contains(got.Issues[0].Description, "Critérios") {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	rec = preview(f.onNTGD(f.owner, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-backlog?statuses=done,todo", nil)))
	if got := decodeJSONAs[vault.BundleBacklog](t, rec); len(got.Issues) != 2 {
		t.Fatalf("preview with done: %d %s", rec.Code, rec.Body)
	}
	if rec := preview(f.onNTGD(f.owner, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-backlog?statuses=nope", nil))); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown column: %d", rec.Code)
	}
	var sga int64
	if err := f.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'sga'`).Scan(&sga); err != nil {
		t.Fatal(err)
	}
	outsider := f.as(f.other, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-backlog", nil))
	outsider = outsider.WithContext(store.WithScope(outsider.Context(), store.Scope{EntidadeIDs: []int64{sga}}))
	if rec := preview(outsider); rec.Code != http.StatusNotFound {
		t.Fatalf("preview of a project the caller can't see: %d", rec.Code)
	}

	// The link, and what its guest gets.
	rec = httptest.NewRecorder()
	f.bh.handleCreate(rec, f.onNTGD(f.owner, httptest.NewRequest(http.MethodPost, "/api/share-bundles",
		strings.NewReader(`{"title":"Imóveis PI","ttl_seconds":3600,"items":[{"type":"issues","ref_id":`+pid+`,"issues":{"statuses":["todo"]}}]}`))))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create link: %d %s", rec.Code, rec.Body)
	}
	tok := decodeJSONAs[struct {
		Token string `json:"token"`
	}](t, rec).Token
	r := httptest.NewRequest(http.MethodGet, "/api/share-bundle/x", nil)
	r.SetPathValue("token", tok)
	rec = httptest.NewRecorder()
	(&publicBundleHandlers{repo: f.repo, db: f.d}).handleRedeem(rec, r)
	page := decodeJSONAs[struct {
		Backlogs []vault.BundleBacklog `json:"backlogs"`
	}](t, rec)
	if rec.Code != http.StatusOK || len(page.Backlogs) != 1 || len(page.Backlogs[0].Issues) != 1 || page.Backlogs[0].Project != "Gestor" {
		t.Fatalf("guest page: %d %s", rec.Code, rec.Body)
	}
	if body := rec.Body.String(); strings.Contains(body, "Disco cheio") || strings.Contains(body, "created_by") || strings.Contains(body, "source") {
		t.Fatalf("guest payload carries what it must not: %s", body)
	}
}

// The topology preview answers what a link would show: names and relations,
// an address only on request, and 404 for a project the caller can't see.
func TestTopologyPreviewHandler(t *testing.T) {
	f := newExchangeHandlerFixture(t)
	pid := strconv.FormatInt(f.project, 10)
	var svc, host int64
	if err := f.d.SQL.QueryRow(`INSERT INTO services (nickname, project_id) VALUES ('app', ?) RETURNING id`, f.project).Scan(&svc); err != nil {
		t.Fatal(err)
	}
	if err := f.d.SQL.QueryRow(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('vm', 'VM-01', '10.0.0.5') RETURNING id`).Scan(&host); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.SQL.Exec(`INSERT INTO service_host_links (service_id, host_id) VALUES (?, ?)`, svc, host); err != nil {
		t.Fatal(err)
	}
	preview := func(r *http.Request) *httptest.ResponseRecorder {
		r.SetPathValue("id", pid)
		rec := httptest.NewRecorder()
		f.bh.handleTopologyPreview(rec, r)
		return rec
	}
	admin := func(url string) *http.Request {
		r := f.as(f.owner, httptest.NewRequest(http.MethodGet, url, nil))
		return r.WithContext(store.WithSystemScope(r.Context()))
	}
	rec := preview(admin("/api/projects/1/share-topology"))
	got := decodeJSONAs[vault.BundleTopology](t, rec)
	if rec.Code != http.StatusOK || len(got.Nodes) != 3 || strings.Contains(rec.Body.String(), "10.0.0.5") || strings.Contains(rec.Body.String(), "VM-01") {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	if rec := preview(admin("/api/projects/1/share-topology?addresses=true")); !strings.Contains(rec.Body.String(), "10.0.0.5") || strings.Contains(rec.Body.String(), "VM-01") {
		t.Fatalf("preview with addresses: %d %s", rec.Code, rec.Body)
	}
	var sga int64
	if err := f.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'sga'`).Scan(&sga); err != nil {
		t.Fatal(err)
	}
	outsider := f.as(f.other, httptest.NewRequest(http.MethodGet, "/api/projects/1/share-topology", nil))
	outsider = outsider.WithContext(store.WithScope(outsider.Context(), store.Scope{EntidadeIDs: []int64{sga}}))
	if rec := preview(outsider); rec.Code != http.StatusNotFound {
		t.Fatalf("preview of a project the caller can't see: %d", rec.Code)
	}
}
