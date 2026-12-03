package vault

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// Files on share links (v137). A link can hand files out (item type 'file',
// a share_files row of kind 'template') and, with accepts_uploads, take .xlsx
// workbooks back (share_bundle_submissions, kind 'submission'). The guest
// never gets an account: token and passphrase gate every route, as for the
// rest of the link.
//
// Content lives in object storage (FileStore), encrypted here with the vault
// key before it leaves the process: the configured bucket is shared with the
// datalake, and the workbooks carry personal data. Postgres keeps the name,
// size, SHA-256 and nonce; purging deletes the object and keeps the row.
//
// Who works a project's exchange (its templates, its links, what they
// received): admins, and editors on the project's RESPONSIBLE side — see
// onExchangeSide. The owner of a link and admins alone renew, revoke, resend
// and purge.

const (
	// BundleItemFile references a share_files template by ref_id.
	BundleItemFile = "file"

	shareFileTemplate   = "template"
	shareFileSubmission = "submission"

	// MaxTemplateBytes caps a file Bridge hands out on a link.
	MaxTemplateBytes = 20 << 20
	// A link that takes files back gets these caps when it names none, and may
	// ask for at most the ceilings below: every upload is held in memory while
	// it is checked and encrypted.
	DefaultUploadMaxFiles = 10
	DefaultUploadMaxBytes = 5 << 20
	maxUploadMaxFiles     = 50
	maxUploadMaxBytes     = 20 << 20

	// A received file's content is purged this many days after receipt at the
	// latest, and this many after it is marked processed.
	submissionKeepDays = 60
	processedKeepDays  = 30

	// ShareSubmissionPrefix holds the received files, apart from the
	// templates, so a bucket lifecycle rule of SubmissionRuleDays can back the
	// janitor up (a day past submissionKeepDays: the janitor gets there first
	// and records the purge).
	ShareSubmissionPrefix = shareFilesPrefix + shareFileSubmission + "/"
	SubmissionRuleDays    = submissionKeepDays + 1
	shareFilesPrefix      = "bridge/share-files/"

	// noticeQuiet is how long after an upload further ones send no email.
	noticeQuiet = 10 * time.Minute

	// MinUploadPassphraseLen is the shortest passphrase of a link that takes
	// files back: it alone stands between the link's holder and sending files
	// in the recipient's name (Bridge's generated one is 19).
	MinUploadPassphraseLen = 12
)

var (
	// ErrBundlePassphraseRequired: a link that takes files back has no
	// passphrase, or one shorter than MinUploadPassphraseLen.
	ErrBundlePassphraseRequired = errors.New("a link that accepts files needs a passphrase of at least 12 characters")
	// ErrBundleProjectNotFound: the project is missing or the actor is not on
	// its responsible side (the two are not told apart).
	ErrBundleProjectNotFound = errors.New("project not found")
	// ErrUploadTooLarge: the file is past the link's (or the template) size cap.
	ErrUploadTooLarge = errors.New("file is too large")
	// ErrUploadLimit: the link already received as many files as it accepts.
	ErrUploadLimit = errors.New("this link has received all the files it accepts")
	// ErrFileInvalid: no usable name, or no content.
	ErrFileInvalid = errors.New("file has no name or no content")
	// ErrShareFileNotFound: no such template in the actor's reach.
	ErrShareFileNotFound = errors.New("share file not found")
	// ErrSubmissionNotFound: no such received file on that link.
	ErrSubmissionNotFound = errors.New("submission not found")
	// ErrSubmissionPurged: the received file's content is gone (retention).
	ErrSubmissionPurged = errors.New("submission content was purged")
	// ErrSubmissionStatusInvalid: not one of the submission statuses.
	ErrSubmissionStatusInvalid = errors.New("invalid submission status")
	// ErrFilesUnavailable: object storage is off or incomplete (what a
	// FileStore opener answers then).
	ErrFilesUnavailable = errors.New("file storage (MinIO) is not configured")
)

// FileStore is where share files' encrypted bytes live: MinIO in production
// (minio.Client), a map in tests.
type FileStore interface {
	PutBytes(ctx context.Context, key string, data []byte) error
	GetBytes(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// ShareFile is a stored file's record (never its content).
type ShareFile struct {
	ID            int64     `json:"id"`
	ProjectID     *int64    `json:"project_id,omitempty"`
	Filename      string    `json:"filename"`
	SizeBytes     int64     `json:"size_bytes"`
	SHA256        string    `json:"sha256"`
	ContentType   string    `json:"content_type"`
	CreatedByName string    `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`

	objectKey string
	nonce     []byte
}

// BundleFileItem is a file a guest may download from a link; ID is the item's
// (GET /api/share-bundle/{token}/files/{id}).
type BundleFileItem struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

// SubmissionReceipt is what the guest gets for a file sent, and sees in the
// link's list of what was sent: never the content, nor what was done with it.
type SubmissionReceipt struct {
	ID         int64     `json:"id"`
	Filename   string    `json:"filename"`
	SizeBytes  int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256"`
	Note       string    `json:"note"`
	ReceivedAt time.Time `json:"received_at"`
}

// Submission is a received file as the link's side sees it.
type Submission struct {
	SubmissionReceipt
	RemoteIP     string     `json:"remote_ip"`
	Status       string     `json:"status"`
	StatusNote   string     `json:"status_note"`
	StatusByName string     `json:"status_by_name,omitempty"`
	StatusAt     *time.Time `json:"status_at,omitempty"`
	PurgeAfter   time.Time  `json:"purge_after"`
	// Purged: the content is gone; the record and fingerprint remain.
	Purged bool `json:"purged"`
}

// SubmissionNotice is what the owner's "files arrived" email needs. First is
// false when another file reached the link in the last minutes, so a batch
// sends one mail.
type SubmissionNotice struct {
	BundleID   int64
	ProjectID  *int64
	Title      string
	Recipient  string
	OwnerName  string
	OwnerEmail string
	Filename   string
	First      bool
}

// GeneratePassphrase returns a random passphrase a person can read out or
// type: four groups of four from an alphabet without look-alikes (~79 bits).
func GeneratePassphrase() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no i, l, o, 0, 1
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic(err) // crypto/rand does not fail on a working system
	}
	var b strings.Builder
	for i, c := range buf {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		// shortcut: modulo bias on 31 symbols (256 % 31 = 8) costs a fraction of a bit.
		b.WriteByte(alphabet[int(c)%len(alphabet)])
	}
	return b.String()
}

// cleanFileName keeps the last element of a client-supplied name (a browser
// may send C:\Users\…), without control characters, at most 200 bytes with
// the extension kept. "" when nothing usable is left.
func cleanFileName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name))
	if name == "." || name == ".." || name == "/" {
		return ""
	}
	ext := path.Ext(name)
	if len(ext) > 20 {
		ext = ""
	}
	base := name[:len(name)-len(ext)]
	for len(base)+len(ext) > 200 {
		_, n := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-n]
	}
	return base + ext
}

// exchangeEntidades is the visible set an editor brings to the exchange rule:
// nil for anyone who can't be on a project's responsible side that way (a
// viewer, or a context with no scope attached).
func exchangeEntidades(ctx context.Context, actor ActorContext) []int64 {
	s, ok := store.ScopeFrom(ctx)
	if actor.Role != "editor" || !ok || len(s.EntidadeIDs) == 0 {
		return nil
	}
	return s.EntidadeIDs
}

// responsibleSideSQL is true when one of the org units in the bound set holds
// the `responsible` grant on the project whose id is projectExpr. The creator
// and global grants open the project, not its file exchange — which is why
// this is not store.VisibleExpr, which accepts any of the three.
func responsibleSideSQL(projectExpr string) string {
	return `EXISTS (SELECT 1 FROM asset_entidades ae WHERE ae.asset_type = 'project' AND ae.asset_id = ` + projectExpr +
		` AND ae.relation = 'responsible' AND ae.entidade_id = ANY(?))`
}

// onExchangeSide says whether the actor works a project's file exchange: an
// admin, or an editor with one of the org units holding the project's
// `responsible` grant in their visible set (their own and everything below).
func (r *SecretRepo) onExchangeSide(ctx context.Context, actor ActorContext, projectID int64) (bool, error) {
	q, args := `SELECT EXISTS (SELECT 1 FROM projects p WHERE p.id = ? AND p.deleted_at IS NULL`, []any{projectID}
	if actor.Role != "admin" {
		ids := exchangeEntidades(ctx, actor)
		if ids == nil {
			return false, nil
		}
		q, args = q+` AND `+responsibleSideSQL("p.id"), append(args, ids)
	}
	var ok bool
	err := r.db.QueryRowContext(ctx, q+`)`, args...).Scan(&ok)
	return ok, err
}

// readScope widens ownerScope for READING a link (its row, what it received,
// its access log): the responsible side of the link's project reads it too.
// alias is share_bundles' name in the caller's query.
func readScope(ctx context.Context, actor ActorContext, alias string) (string, []any) {
	if actor.Role == "admin" {
		return "TRUE", nil
	}
	ids := exchangeEntidades(ctx, actor)
	if ids == nil {
		return alias + ".created_by = ?", []any{actor.UserID}
	}
	return `(` + alias + `.created_by = ? OR ` + responsibleSideSQL(alias+".project_id") + `)`, []any{actor.UserID, ids}
}

// checkBundleRead answers ErrBundleNotFound when the bundle is missing or
// outside the actor's readScope.
func (r *SecretRepo) checkBundleRead(ctx context.Context, actor ActorContext, bundleID int64) error {
	scope, args := readScope(ctx, actor, "b")
	var one int
	err := r.db.QueryRowContext(ctx,
		`SELECT 1 FROM share_bundles b WHERE b.id = ? AND `+scope, append([]any{bundleID}, args...)...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrBundleNotFound
	}
	return err
}

// templateScope limits share_files (alias f) to the templates the actor may
// hand out and manage: an admin all, an editor their own project-less ones
// plus those of every project on whose responsible side they are.
func templateScope(ctx context.Context, actor ActorContext) (string, []any) {
	if actor.Role == "admin" {
		return "TRUE", nil
	}
	own := `(f.project_id IS NULL AND f.created_by = ?)`
	ids := exchangeEntidades(ctx, actor)
	if ids == nil {
		return own, []any{actor.UserID}
	}
	return `(` + own + ` OR ` + responsibleSideSQL("f.project_id") + `)`, []any{actor.UserID, ids}
}

const shareFileColumns = `f.id, f.project_id, f.filename, f.size_bytes, f.sha256, f.content_type, f.created_at,
	COALESCE((SELECT COALESCE(NULLIF(u.display_name, ''), u.username) FROM users u WHERE u.id = f.created_by), ''),
	f.object_key, f.cipher_nonce`

func scanShareFile(s interface{ Scan(...any) error }) (*ShareFile, error) {
	var f ShareFile
	var project sql.NullInt64
	if err := s.Scan(&f.ID, &project, &f.Filename, &f.SizeBytes, &f.SHA256, &f.ContentType, &f.CreatedAt,
		&f.CreatedByName, &f.objectKey, &f.nonce); err != nil {
		return nil, err
	}
	if project.Valid {
		f.ProjectID = &project.Int64
	}
	return &f, nil
}

// putFile encrypts data and puts it in object storage under a fresh key. No
// row exists yet: the caller records it (recordFile) or drops it (dropObject).
func (r *SecretRepo) putFile(ctx context.Context, fs FileStore, kind string, projectID *int64, name, contentType string, data []byte) (*ShareFile, error) {
	ct, nonce, err := r.enc.Encrypt(string(data))
	if err != nil {
		return nil, fmt.Errorf("encrypt file: %w", err)
	}
	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		return nil, err
	}
	key := shareFilesPrefix + kind + "/" + hex.EncodeToString(rnd)
	if err := fs.PutBytes(ctx, key, ct); err != nil {
		return nil, fmt.Errorf("store file: %w", err)
	}
	sum := sha256.Sum256(data)
	return &ShareFile{ProjectID: projectID, Filename: name, SizeBytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:]),
		ContentType: contentType, CreatedAt: time.Now().UTC(), objectKey: key, nonce: nonce}, nil
}

// recordFile writes the row of a file putFile stored, through q (a tx when
// the caller has more to write with it).
func recordFile(q database.Execer, f *ShareFile, kind string, createdBy any) error {
	var project any
	if f.ProjectID != nil {
		project = *f.ProjectID
	}
	id, err := database.InsertReturningID(q,
		`INSERT INTO share_files (kind, project_id, object_key, filename, size_bytes, sha256, content_type, cipher_nonce, created_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		kind, project, f.objectKey, f.Filename, f.SizeBytes, f.SHA256, f.ContentType, f.nonce, createdBy)
	if err != nil {
		return fmt.Errorf("record file: %w", err)
	}
	f.ID = id
	return nil
}

// dropObject deletes an object no row points at (a write that failed after
// its PUT). On its own short deadline: the request's context may be gone, and
// a store that hangs must not hang the caller with it.
func dropObject(ctx context.Context, fs FileStore, key string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := fs.Delete(ctx, key); err != nil {
		log.Printf("[share-files] orphan object %s: %v", key, err)
	}
}

// fileContent reads and decrypts a stored file.
func (r *SecretRepo) fileContent(ctx context.Context, fs FileStore, f *ShareFile) ([]byte, error) {
	ct, err := fs.GetBytes(ctx, f.objectKey)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	plain, err := r.enc.Decrypt(ct, f.nonce)
	if err != nil {
		return nil, err
	}
	return []byte(plain), nil
}

// purgeFile deletes a file's object and marks its row: the content is gone,
// the record stays.
func (r *SecretRepo) purgeFile(ctx context.Context, fs FileStore, fileID int64, key string) error {
	if err := fs.Delete(ctx, key); err != nil {
		return fmt.Errorf("delete file: %w", err)
	}
	_, err := r.db.ExecContext(ctx,
		`UPDATE share_files SET deleted_at = CURRENT_TIMESTAMP WHERE id = ? AND deleted_at IS NULL`, fileID)
	return err
}

// logBundleEvent writes one access-log row. actor nil = the anonymous guest
// (network metadata from meta); otherwise the user who did it.
func (r *SecretRepo) logBundleEvent(ctx context.Context, bundleID int64, action, detail string, meta RedeemMeta, usedPassphrase bool, actor *ActorContext) error {
	var actorID any
	if actor != nil {
		actorID = actor.UserID
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO share_bundle_access_log (bundle_id, action, detail, remote_ip, user_agent, used_passphrase, actor_user_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		bundleID, action, detail, meta.RemoteIP, meta.UserAgent, usedPassphrase, actorID)
	return err
}

// --- templates ----------------------------------------------------------

// AddTemplate stores a file Bridge will hand out on links. With projectID it
// joins that project's set (the actor must be on its exchange side);
// without, it is the actor's own.
func (r *SecretRepo) AddTemplate(ctx context.Context, fs FileStore, actor ActorContext, projectID *int64, name, contentType string, data []byte) (*ShareFile, error) {
	if actor.Role != "admin" && actor.Role != "editor" {
		return nil, ErrSecretForbidden
	}
	name = cleanFileName(name)
	if name == "" || len(data) == 0 {
		return nil, ErrFileInvalid
	}
	if len(data) > MaxTemplateBytes {
		return nil, ErrUploadTooLarge
	}
	if projectID != nil {
		if ok, err := r.onExchangeSide(ctx, actor, *projectID); err != nil {
			return nil, err
		} else if !ok {
			return nil, ErrBundleProjectNotFound
		}
	}
	f, err := r.putFile(ctx, fs, shareFileTemplate, projectID, name, contentType, data)
	if err != nil {
		return nil, err
	}
	if err := recordFile(r.db, f, shareFileTemplate, actor.UserID); err != nil {
		dropObject(ctx, fs, f.objectKey)
		return nil, err
	}
	return f, nil
}

// ListTemplates returns a project's template set (ErrBundleProjectNotFound
// off its exchange side), or with no project the actor's own project-less
// templates (an admin's: everyone's).
func (r *SecretRepo) ListTemplates(ctx context.Context, actor ActorContext, projectID *int64) ([]ShareFile, error) {
	where, args := `f.project_id IS NULL`, []any(nil)
	if projectID != nil {
		if ok, err := r.onExchangeSide(ctx, actor, *projectID); err != nil {
			return nil, err
		} else if !ok {
			return nil, ErrBundleProjectNotFound
		}
		where, args = `f.project_id = ?`, []any{*projectID}
	}
	scope, sargs := templateScope(ctx, actor)
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+shareFileColumns+` FROM share_files f
		  WHERE f.kind = 'template' AND f.deleted_at IS NULL AND `+where+` AND `+scope+`
		  ORDER BY f.filename, f.id`, append(args, sargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShareFile{}
	for rows.Next() {
		f, err := scanShareFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

// template is a live template in the actor's templateScope, or
// ErrShareFileNotFound.
func (r *SecretRepo) template(ctx context.Context, actor ActorContext, id int64) (*ShareFile, error) {
	scope, args := templateScope(ctx, actor)
	f, err := scanShareFile(r.db.QueryRowContext(ctx,
		`SELECT `+shareFileColumns+` FROM share_files f
		  WHERE f.id = ? AND f.kind = 'template' AND f.deleted_at IS NULL AND `+scope, append([]any{id}, args...)...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrShareFileNotFound
	}
	return f, err
}

// OpenTemplate returns a template and its content to someone who may manage it.
func (r *SecretRepo) OpenTemplate(ctx context.Context, fs FileStore, actor ActorContext, id int64) (*ShareFile, []byte, error) {
	f, err := r.template(ctx, actor, id)
	if err != nil {
		return nil, nil, err
	}
	data, err := r.fileContent(ctx, fs, f)
	return f, data, err
}

// DeleteTemplate removes a template for good: it drops out of every link that
// carried it (links resolve live) and its object is deleted.
func (r *SecretRepo) DeleteTemplate(ctx context.Context, fs FileStore, actor ActorContext, id int64) error {
	f, err := r.template(ctx, actor, id)
	if err != nil {
		return err
	}
	return r.purgeFile(ctx, fs, f.ID, f.objectKey)
}

// fileNames returns id → filename for the live templates among ids.
func (r *SecretRepo) fileNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, filename FROM share_files WHERE id = ANY(?) AND kind = 'template' AND deleted_at IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// OpenBundleFile is the public download of one file item: the same gates as
// opening the link (it counts no view), then the file, logged by name.
func (r *SecretRepo) OpenBundleFile(ctx context.Context, fs FileStore, token, passphrase string, meta RedeemMeta, itemID int64) (*ShareFile, []byte, error) {
	g, err := r.openBundle(ctx, token, passphrase, meta)
	if err != nil {
		return nil, nil, err
	}
	f, err := scanShareFile(r.db.QueryRowContext(ctx,
		`SELECT `+shareFileColumns+` FROM share_bundle_items i JOIN share_files f ON f.id = i.ref_id
		  WHERE i.id = ? AND i.bundle_id = ? AND i.item_type = 'file' AND f.kind = 'template' AND f.deleted_at IS NULL`,
		itemID, g.id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrShareLinkNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	data, err := r.fileContent(ctx, fs, f)
	if err != nil {
		return nil, nil, err
	}
	_ = r.logBundleEvent(ctx, g.id, "file_download", f.Filename, meta, g.hasPassphrase, nil)
	return f, data, nil
}

// --- submissions (guest side) -------------------------------------------

// UploadCap gates a link for an upload before the handler reads the body, and
// answers the link's size cap. A link that takes no files is not-found.
func (r *SecretRepo) UploadCap(ctx context.Context, token, passphrase string, meta RedeemMeta) (int64, error) {
	g, err := r.openBundle(ctx, token, passphrase, meta)
	if err != nil {
		return 0, err
	}
	if !g.acceptsUploads {
		return 0, ErrShareLinkNotFound
	}
	return g.maxBytes, nil
}

// AddSubmission is the public upload: the link's gates, then the file must be
// a plain .xlsx within the link's caps. It is encrypted and stored, and the
// receipt carries its SHA-256 so both sides can name the same file later.
func (r *SecretRepo) AddSubmission(ctx context.Context, fs FileStore, token, passphrase string, meta RedeemMeta, name, contentType, note string, data []byte) (*SubmissionReceipt, *SubmissionNotice, error) {
	g, err := r.openBundle(ctx, token, passphrase, meta)
	if err != nil {
		return nil, nil, err
	}
	if !g.acceptsUploads {
		return nil, nil, ErrShareLinkNotFound // nothing here takes files: don't say more
	}
	name = cleanFileName(name)
	if int64(len(data)) > g.maxBytes {
		return nil, nil, ErrUploadTooLarge
	}
	if err := CheckXLSX(name, contentType, data); err != nil {
		return nil, nil, err
	}
	if note = strings.TrimSpace(note); len(note) > 500 {
		note = strings.ToValidUTF8(note[:500], "")
	}

	// A cheap look before the file is stored; the locked count in
	// recordSubmission decides.
	if full, err := uploadsFull(ctx, r.db, g); err != nil {
		return nil, nil, err
	} else if full {
		return nil, nil, ErrUploadLimit
	}
	// Stored BEFORE the transaction: a slow object store must not hold the
	// link's row, and with it every page open, revoke and log write of the link.
	f, err := r.putFile(ctx, fs, shareFileSubmission, nil, name, contentType, data)
	if err != nil {
		return nil, nil, err
	}
	rec, n, err := r.recordSubmission(ctx, g, f, note, meta)
	if err != nil {
		dropObject(ctx, fs, f.objectKey) // no row points at it
		return nil, nil, err
	}
	return rec, n, nil
}

// uploadsFull says whether the link already holds as many files as it takes.
// A file returned for correction frees its slot: the corrected one replaces it.
func uploadsFull(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, g *bundleGate) (bool, error) {
	var count int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM share_bundle_submissions WHERE bundle_id = ? AND status <> 'rejected'`, g.id).Scan(&count)
	return count >= g.maxFiles, err
}

// recordSubmission writes a stored file as a submission of the link, in one
// short transaction: the slot is counted under the link's row lock, so two
// uploads racing for the last one can't both take it. NO KEY UPDATE: it must
// not block the link's own log writes, which only reference the row.
func (r *SecretRepo) recordSubmission(ctx context.Context, g *bundleGate, f *ShareFile, note string, meta RedeemMeta) (*SubmissionReceipt, *SubmissionNotice, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT id FROM share_bundles WHERE id = ? FOR NO KEY UPDATE`, g.id).Scan(new(int64)); err != nil {
		return nil, nil, err
	}
	if full, err := uploadsFull(ctx, tx, g); err != nil {
		return nil, nil, err
	} else if full {
		return nil, nil, ErrUploadLimit
	}
	n := &SubmissionNotice{BundleID: g.id, Title: g.title, Filename: f.Filename}
	var project sql.NullInt64
	var recent bool
	if err := tx.QueryRowContext(ctx,
		`SELECT b.project_id,
		        COALESCE(NULLIF((SELECT c.name FROM contacts c WHERE c.id = b.recipient_contact_id), ''), b.recipient_label),
		        COALESCE(NULLIF(u.display_name, ''), u.username), u.email,
		        EXISTS (SELECT 1 FROM share_bundle_submissions s WHERE s.bundle_id = b.id AND s.received_at > ?)
		   FROM share_bundles b JOIN users u ON u.id = b.created_by WHERE b.id = ?`,
		time.Now().Add(-noticeQuiet), g.id).Scan(&project, &n.Recipient, &n.OwnerName, &n.OwnerEmail, &recent); err != nil {
		return nil, nil, err
	}
	n.First = !recent
	if project.Valid {
		n.ProjectID = &project.Int64
	}
	if err := recordFile(tx, f, shareFileSubmission, nil); err != nil {
		return nil, nil, err
	}
	rec := &SubmissionReceipt{Filename: f.Filename, SizeBytes: f.SizeBytes, SHA256: f.SHA256, Note: note}
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO share_bundle_submissions (bundle_id, file_id, note, remote_ip, user_agent, purge_after)
		 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP + make_interval(days => ?)) RETURNING id, received_at`,
		g.id, f.ID, note, meta.RemoteIP, meta.UserAgent, submissionKeepDays).Scan(&rec.ID, &rec.ReceivedAt); err != nil {
		return nil, nil, fmt.Errorf("record submission: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO share_bundle_access_log (bundle_id, action, detail, remote_ip, user_agent, used_passphrase)
		 VALUES (?, 'upload', ?, ?, ?, ?)`, g.id, f.Filename, meta.RemoteIP, meta.UserAgent, g.hasPassphrase); err != nil {
		return nil, nil, fmt.Errorf("log submission: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("record submission: %w", err)
	}
	return rec, n, nil
}

// ListBundleSubmissions is the guest's view of what this link already
// received, newest first.
func (r *SecretRepo) ListBundleSubmissions(ctx context.Context, token, passphrase string, meta RedeemMeta) ([]SubmissionReceipt, error) {
	g, err := r.openBundle(ctx, token, passphrase, meta)
	if err != nil {
		return nil, err
	}
	subs, err := r.submissions(ctx, g.id)
	out := make([]SubmissionReceipt, len(subs))
	for i, s := range subs {
		out[i] = s.SubmissionReceipt
	}
	return out, err
}

// --- submissions (link side) --------------------------------------------

const submissionColumns = `s.id, f.filename, f.size_bytes, f.sha256, s.note, s.received_at, s.remote_ip, s.status, s.status_note,
	COALESCE((SELECT COALESCE(NULLIF(u.display_name, ''), u.username) FROM users u WHERE u.id = s.status_by), ''),
	s.status_at, s.purge_after, (f.deleted_at IS NOT NULL)`

func scanSubmission(s interface{ Scan(...any) error }) (*Submission, error) {
	var v Submission
	var at sql.NullTime
	if err := s.Scan(&v.ID, &v.Filename, &v.SizeBytes, &v.SHA256, &v.Note, &v.ReceivedAt, &v.RemoteIP, &v.Status, &v.StatusNote,
		&v.StatusByName, &at, &v.PurgeAfter, &v.Purged); err != nil {
		return nil, err
	}
	if at.Valid {
		v.StatusAt = &at.Time
	}
	return &v, nil
}

func (r *SecretRepo) submissions(ctx context.Context, bundleID int64) ([]Submission, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+submissionColumns+` FROM share_bundle_submissions s JOIN share_files f ON f.id = s.file_id
		  WHERE s.bundle_id = ? ORDER BY s.received_at DESC, s.id DESC`, bundleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Submission{}
	for rows.Next() {
		v, err := scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

// ListSubmissions returns what a link received, newest first, to anyone who
// may read the link (readScope).
func (r *SecretRepo) ListSubmissions(ctx context.Context, actor ActorContext, bundleID int64) ([]Submission, error) {
	if err := r.checkBundleRead(ctx, actor, bundleID); err != nil {
		return nil, err
	}
	return r.submissions(ctx, bundleID)
}

// submission loads one received file of a link the caller was already checked
// against, with its stored file.
func (r *SecretRepo) submission(ctx context.Context, bundleID, id int64) (*Submission, *ShareFile, error) {
	var v Submission
	var f ShareFile
	var at sql.NullTime
	err := r.db.QueryRowContext(ctx,
		`SELECT `+submissionColumns+`, f.id, f.content_type, f.object_key, f.cipher_nonce
		   FROM share_bundle_submissions s JOIN share_files f ON f.id = s.file_id
		  WHERE s.id = ? AND s.bundle_id = ?`, id, bundleID).Scan(
		&v.ID, &v.Filename, &v.SizeBytes, &v.SHA256, &v.Note, &v.ReceivedAt, &v.RemoteIP, &v.Status, &v.StatusNote,
		&v.StatusByName, &at, &v.PurgeAfter, &v.Purged, &f.ID, &f.ContentType, &f.objectKey, &f.nonce)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrSubmissionNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if at.Valid {
		v.StatusAt = &at.Time
	}
	f.Filename, f.SizeBytes, f.SHA256, f.CreatedAt = v.Filename, v.SizeBytes, v.SHA256, v.ReceivedAt
	return &v, &f, nil
}

// OpenSubmission hands a received file to someone who may read the link. The
// download is logged with the actor first — no row, no file — and a file
// nobody had touched becomes 'downloaded'.
func (r *SecretRepo) OpenSubmission(ctx context.Context, fs FileStore, actor ActorContext, bundleID, id int64) (*ShareFile, []byte, error) {
	if err := r.checkBundleRead(ctx, actor, bundleID); err != nil {
		return nil, nil, err
	}
	v, f, err := r.submission(ctx, bundleID, id)
	if err != nil {
		return nil, nil, err
	}
	if v.Purged {
		return nil, nil, ErrSubmissionPurged
	}
	if err := r.logBundleEvent(ctx, bundleID, "submission_download", f.Filename, RedeemMeta{}, false, &actor); err != nil {
		return nil, nil, fmt.Errorf("audit download: %w", err)
	}
	data, err := r.fileContent(ctx, fs, f)
	if err != nil {
		return nil, nil, err
	}
	if _, err := r.db.ExecContext(ctx,
		`UPDATE share_bundle_submissions SET status = 'downloaded', status_by = ?, status_at = CURRENT_TIMESTAMP
		  WHERE id = ? AND status = 'received'`, actor.UserID, id); err != nil {
		return nil, nil, err
	}
	return f, data, nil
}

// SetSubmissionStatus records what was done with a received file: 'processed'
// (imported; note holds e.g. the batch number), 'rejected' (returned for
// correction), or back to 'received' / 'downloaded'. Processing starts the
// short retention clock; any other status restores the long one.
func (r *SecretRepo) SetSubmissionStatus(ctx context.Context, actor ActorContext, bundleID, id int64, status, note string) (*Submission, error) {
	if err := r.checkBundleRead(ctx, actor, bundleID); err != nil {
		return nil, err
	}
	switch status {
	case "received", "downloaded", "processed", "rejected":
	default:
		return nil, ErrSubmissionStatusInvalid
	}
	v, _, err := r.submission(ctx, bundleID, id)
	if err != nil {
		return nil, err
	}
	keep := submissionKeepDays // from receipt
	if status == "processed" {
		keep = processedKeepDays // from now, and never past the long one
	}
	if _, err := r.db.ExecContext(ctx,
		`UPDATE share_bundle_submissions
		    SET status = ?, status_note = ?, status_by = ?, status_at = CURRENT_TIMESTAMP,
		        purge_after = LEAST(received_at + make_interval(days => ?),
		                            CASE WHEN ? = 'processed' THEN CURRENT_TIMESTAMP ELSE received_at END + make_interval(days => ?))
		  WHERE id = ?`,
		status, strings.TrimSpace(note), actor.UserID, submissionKeepDays, status, keep, id); err != nil {
		return nil, err
	}
	if err := r.logBundleEvent(ctx, bundleID, "submission_status", v.Filename+": "+status, RedeemMeta{}, false, &actor); err != nil {
		return nil, err
	}
	v, _, err = r.submission(ctx, bundleID, id)
	return v, err
}

// PurgeSubmission deletes a received file's content now (owner or admin; the
// project's side reads, it does not destroy). The row and fingerprint stay.
func (r *SecretRepo) PurgeSubmission(ctx context.Context, fs FileStore, actor ActorContext, bundleID, id int64) error {
	if err := r.checkBundleScope(ctx, actor, bundleID); err != nil {
		return err
	}
	v, f, err := r.submission(ctx, bundleID, id)
	if err != nil || v.Purged {
		return err
	}
	if err := r.purgeFile(ctx, fs, f.ID, f.objectKey); err != nil {
		return err
	}
	return r.logBundleEvent(ctx, bundleID, "submission_purge", f.Filename, RedeemMeta{}, false, &actor)
}

// PurgeDueSubmissions deletes the content of every received file past its
// purge_after (the janitor's sweep), oldest first, and answers how many. One
// object that can't be deleted doesn't stop the rest: retention of the others
// is not its hostage. The failures come back joined.
func (r *SecretRepo) PurgeDueSubmissions(ctx context.Context, fs FileStore) (int, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT s.bundle_id, f.id, f.object_key, f.filename
		   FROM share_bundle_submissions s JOIN share_files f ON f.id = s.file_id
		  WHERE s.purge_after < CURRENT_TIMESTAMP AND f.deleted_at IS NULL
		  ORDER BY s.purge_after, s.id`)
	if err != nil {
		return 0, err
	}
	type due struct {
		bundle, file int64
		key, name    string
	}
	var all []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.bundle, &d.file, &d.key, &d.name); err != nil {
			rows.Close()
			return 0, err
		}
		all = append(all, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, d := range all {
		if err := r.purgeFile(ctx, fs, d.file, d.key); err != nil {
			failed = append(failed, fmt.Errorf("file %d: %w", d.file, err))
			continue
		}
		n++
		_ = r.logBundleEvent(ctx, d.bundle, "submission_purge", d.name, RedeemMeta{}, false, nil)
	}
	return n, errors.Join(failed...)
}

// ListProjectBundles returns every link tied to a project, whoever created
// it, to the project's exchange side (ErrBundleNotFound otherwise).
func (r *SecretRepo) ListProjectBundles(ctx context.Context, actor ActorContext, projectID int64) ([]BundleView, error) {
	if ok, err := r.onExchangeSide(ctx, actor, projectID); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrBundleNotFound
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+bundleViewColumns+` FROM share_bundles b WHERE b.project_id = ? ORDER BY b.created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	return r.scanBundleViews(ctx, rows)
}
