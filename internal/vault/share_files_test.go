package vault_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// memFiles is an in-memory vault.FileStore.
type memFiles struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func newMemFiles() *memFiles { return &memFiles{objs: map[string][]byte{}} }

func (m *memFiles) PutBytes(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objs[key] = append([]byte(nil), data...)
	return nil
}

func (m *memFiles) GetBytes(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objs[key]
	if !ok {
		return nil, errors.New("no such object")
	}
	return b, nil
}

func (m *memFiles) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objs, key)
	return nil
}

func (m *memFiles) len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.objs)
}

// xlsx builds a minimal workbook; extra names are added as empty entries.
func xlsx(t *testing.T, extra ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	add("[Content_Types].xml", `<Types><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`)
	add("xl/workbook.xml", `<workbook/>`)
	for _, n := range extra {
		add(n, "x")
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const xlsxMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func TestCheckXLSX(t *testing.T) {
	plain := xlsx(t)
	cases := []struct {
		name, file, ctype string
		data              []byte
		want              error
	}{
		{"plain workbook", "pessoas.xlsx", xlsxMIME, plain, nil},
		{"upper-case extension, generic type", "PESSOAS.XLSX", "application/octet-stream", plain, nil},
		{"no declared type", "pessoas.xlsx", "", plain, nil},
		{"wrong extension", "pessoas.xls", xlsxMIME, plain, vault.ErrFileNotXLSX},
		{"macro extension", "pessoas.xlsm", xlsxMIME, plain, vault.ErrFileNotXLSX},
		{"wrong declared type", "pessoas.xlsx", "text/html", plain, vault.ErrFileNotXLSX},
		{"not a zip", "pessoas.xlsx", xlsxMIME, []byte("<html>hello</html>"), vault.ErrFileNotXLSX},
		{"a zip that is no workbook", "pessoas.xlsx", xlsxMIME, func() []byte {
			var b bytes.Buffer
			zw := zip.NewWriter(&b)
			w, _ := zw.Create("readme.txt")
			_, _ = w.Write([]byte("x"))
			_ = zw.Close()
			return b.Bytes()
		}(), vault.ErrFileNotXLSX},
		{"vba project", "pessoas.xlsx", xlsxMIME, xlsx(t, "xl/vbaProject.bin"), vault.ErrFileHasMacros},
		{"excel 4 macro sheet", "pessoas.xlsx", xlsxMIME, xlsx(t, "xl/macrosheets/sheet1.xml"), vault.ErrFileHasMacros},
		{"external link", "pessoas.xlsx", xlsxMIME, xlsx(t, "xl/externalLinks/externalLink1.xml"), vault.ErrFileHasExternalLinks},
	}
	for _, c := range cases {
		if err := vault.CheckXLSX(c.file, c.ctype, c.data); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

func TestGeneratePassphrase(t *testing.T) {
	a, b := vault.GeneratePassphrase(), vault.GeneratePassphrase()
	if len(a) != 19 || a == b {
		t.Fatalf("passphrases %q / %q", a, b)
	}
}

// actions returns a bundle's access-log actions with their detail, newest first.
func actions(t *testing.T, env *secretTestEnv, bundleID int64) []string {
	t.Helper()
	log, err := env.repo.BundleAccessLog(context.Background(), env.alice, bundleID)
	if err != nil {
		t.Fatalf("access log: %v", err)
	}
	out := make([]string, len(log))
	for i, e := range log {
		out[i] = e.Action + ":" + e.Detail
	}
	return out
}

func TestBundle_RefusalsAreLogged(t *testing.T) {
	env := newSecretTestEnv(t)
	ctx := context.Background()
	sid, err := env.repo.Create(ctx, env.bob, mkInput("avulso", "personal", "pw", 0, env.bob), "v")
	if err != nil {
		t.Fatal(err)
	}
	tok, view, err := env.repo.CreateBundle(ctx, env.bob, []vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: sid}},
		vault.CreateBundleOpts{TTL: time.Hour, Passphrase: "certa", MaxViews: 1})
	if err != nil {
		t.Fatal(err)
	}
	meta := vault.RedeemMeta{RemoteIP: "203.0.113.9", UserAgent: "test"}
	if _, err := env.repo.RedeemBundle(ctx, tok, "errada", meta); !errors.Is(err, vault.ErrShareLinkPassphraseBad) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, err := env.repo.RedeemBundle(ctx, tok, "certa", meta); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if _, err := env.repo.RedeemBundle(ctx, tok, "certa", meta); !errors.Is(err, vault.ErrShareLinkMaxViews) {
		t.Fatalf("second view: %v", err)
	}
	got := actions(t, env, view.ID)
	want := []string{"denied:max_views", "redeem:", "denied:passphrase"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("access log = %v, want %v", got, want)
	}
}

// A dead link that keeps being hit logs the refusal once a minute, not once a
// request: the log must stay readable, and whoever holds a revoked link can't
// fill the table.
func TestBundle_DeadLinkRefusalsAreCollapsed(t *testing.T) {
	env := newSecretTestEnv(t)
	ctx := context.Background()
	sid, err := env.repo.Create(ctx, env.bob, mkInput("avulso", "personal", "pw", 0, env.bob), "v")
	if err != nil {
		t.Fatal(err)
	}
	tok, view, err := env.repo.CreateBundle(ctx, env.bob, []vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: sid}},
		vault.CreateBundleOpts{TTL: time.Hour, Passphrase: "certa"})
	if err != nil {
		t.Fatal(err)
	}
	// Wrong passphrases are never collapsed: each attempt is evidence.
	for i := 0; i < 3; i++ {
		_, _ = env.repo.RedeemBundle(ctx, tok, "errada", vault.RedeemMeta{})
	}
	if err := env.repo.RevokeBundle(ctx, env.bob, view.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := env.repo.RedeemBundle(ctx, tok, "certa", vault.RedeemMeta{}); !errors.Is(err, vault.ErrShareLinkRevoked) {
			t.Fatalf("revoked redeem: %v", err)
		}
	}
	got := actions(t, env, view.ID)
	want := []string{"denied:revoked", "denied:passphrase", "denied:passphrase", "denied:passphrase"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("access log = %v, want %v", got, want)
	}
}

// The guest page opens a link with no passphrase to learn whether it needs
// one. That is a question, not an attempt: refused, but not logged as one.
func TestBundle_NoPassphraseIsNotAnAttempt(t *testing.T) {
	env := newSecretTestEnv(t)
	ctx := context.Background()
	sid, err := env.repo.Create(ctx, env.bob, mkInput("avulso", "personal", "pw", 0, env.bob), "v")
	if err != nil {
		t.Fatal(err)
	}
	tok, view, err := env.repo.CreateBundle(ctx, env.bob, []vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: sid}},
		vault.CreateBundleOpts{TTL: time.Hour, Passphrase: "certa"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.repo.RedeemBundle(ctx, tok, "", vault.RedeemMeta{}); !errors.Is(err, vault.ErrShareLinkPassphraseBad) {
		t.Fatalf("no passphrase: %v", err)
	}
	if got := actions(t, env, view.ID); len(got) != 0 {
		t.Fatalf("a probe was logged: %v", got)
	}
}

// Guests racing for the last view: exactly max_views of them get it.
func TestBundle_MaxViewsHoldsUnderConcurrency(t *testing.T) {
	env := newSecretTestEnv(t)
	ctx := context.Background()
	sid, err := env.repo.Create(ctx, env.bob, mkInput("avulso", "personal", "pw", 0, env.bob), "v")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := env.repo.CreateBundle(ctx, env.bob, []vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: sid}},
		vault.CreateBundleOpts{TTL: time.Hour, MaxViews: 2})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := env.repo.RedeemBundle(ctx, tok, "", vault.RedeemMeta{}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 2 {
		t.Fatalf("%d redemptions on a 2-view link", ok)
	}
}

// exchangeFixture is a project whose creator is ETIPI and whose responsible
// org unit is NTGD, like the Gestor project.
type exchangeFixture struct {
	*secretTestEnv
	files               *memFiles
	project             int64
	ntgd, seadpi, etipi int64
}

func newExchangeFixture(t *testing.T) *exchangeFixture {
	t.Helper()
	env := newSecretTestEnv(t)
	f := &exchangeFixture{secretTestEnv: env, files: newMemFiles()}
	slug := func(s string) (id int64) {
		if err := env.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = ?`, s).Scan(&id); err != nil {
			t.Fatalf("entidade %s: %v", s, err)
		}
		return id
	}
	f.ntgd, f.seadpi, f.etipi = slug("ntgd"), slug("sead-pi"), slug("etipi")
	if err := env.d.SQL.QueryRow(`INSERT INTO projects (name) VALUES ('Gestor') RETURNING id`).Scan(&f.project); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := store.NewAssetEntidadeRepo(env.d.SQL).Replace(context.Background(), env.d.SQL, store.AssetProject, f.project,
		models.AssetGrants{CreatorEntidadeID: &f.etipi, ResponsibleEntidadeIDs: []int64{f.ntgd}}); err != nil {
		t.Fatalf("grant project: %v", err)
	}
	return f
}

// as is ctx carrying a visible set, the way RequireAuth attaches it.
func as(entidades ...int64) context.Context {
	return store.WithScope(context.Background(), store.Scope{EntidadeIDs: entidades})
}

// exchangeLink creates a link on the project that hands out one template and
// takes files back.
func (f *exchangeFixture) exchangeLink(t *testing.T, opts vault.CreateBundleOpts) (tok string, view *vault.BundleView, tpl *vault.ShareFile) {
	t.Helper()
	ctx := as(f.ntgd)
	tpl, err := f.repo.AddTemplate(ctx, f.files, f.bob, &f.project, "2-pessoas.xlsx", xlsxMIME, xlsx(t))
	if err != nil {
		t.Fatalf("add template: %v", err)
	}
	opts.TTL, opts.AcceptsUploads, opts.ProjectID = time.Hour, true, &f.project
	if opts.Passphrase == "" {
		opts.Passphrase = "senha-do-orgao"
	}
	tok, view, err = f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemFile, RefID: tpl.ID}}, opts)
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	return tok, view, tpl
}

func TestShareFiles_TemplateGoesOutEncrypted(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := context.Background()
	content := xlsx(t)
	tok, view, tpl := f.exchangeLink(t, vault.CreateBundleOpts{})

	if !view.AcceptsUploads || view.ProjectID == nil || *view.ProjectID != f.project || view.Items[0].Label != "2-pessoas.xlsx" {
		t.Fatalf("view = %+v", view)
	}
	// What sits in object storage is not the workbook.
	for _, obj := range f.files.objs {
		if bytes.Contains(obj, []byte("xl/workbook.xml")) {
			t.Fatal("stored object is not encrypted")
		}
	}

	payload, err := f.repo.RedeemBundle(ctx, tok, "senha-do-orgao", vault.RedeemMeta{})
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if len(payload.Files) != 1 || payload.Files[0].Name != "2-pessoas.xlsx" || payload.Files[0].SizeBytes != int64(len(content)) || !payload.AcceptsUploads {
		t.Fatalf("payload = %+v", payload)
	}

	meta, data, err := f.repo.OpenBundleFile(ctx, f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, payload.Files[0].ID)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if !bytes.Equal(data, content) || meta.Filename != "2-pessoas.xlsx" {
		t.Fatalf("downloaded %d bytes of %q", len(data), meta.Filename)
	}
	// Same gates as opening the link, and an item id of another link is nothing.
	if _, _, err := f.repo.OpenBundleFile(ctx, f.files, tok, "errada", vault.RedeemMeta{}, payload.Files[0].ID); !errors.Is(err, vault.ErrShareLinkPassphraseBad) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, _, err := f.repo.OpenBundleFile(ctx, f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, payload.Files[0].ID+999); !errors.Is(err, vault.ErrShareLinkNotFound) {
		t.Fatalf("foreign item: %v", err)
	}
	if got := actions(t, f.secretTestEnv, view.ID); got[0] != "denied:passphrase" || got[1] != "file_download:2-pessoas.xlsx" {
		t.Fatalf("access log = %v", got)
	}

	// A deleted template drops out of the link and leaves object storage.
	if err := f.repo.DeleteTemplate(as(f.ntgd), f.files, f.bob, tpl.ID); err != nil {
		t.Fatalf("delete template: %v", err)
	}
	if f.files.len() != 0 {
		t.Fatalf("%d objects left after delete", f.files.len())
	}
	payload, err = f.repo.RedeemBundle(ctx, tok, "senha-do-orgao", vault.RedeemMeta{})
	if err != nil || len(payload.Files) != 0 {
		t.Fatalf("after delete: %v, files = %+v", err, payload.Files)
	}
}

func TestShareFiles_LinkRules(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := as(f.ntgd)
	file := []vault.BundleItemInput{}

	// A link that takes files back needs a passphrase, an editor, and — when
	// tied to a project — the project's responsible side.
	if _, _, err := f.repo.CreateBundle(ctx, f.bob, file, vault.CreateBundleOpts{AcceptsUploads: true}); !errors.Is(err, vault.ErrBundlePassphraseRequired) {
		t.Errorf("no passphrase: %v", err)
	}
	if _, _, err := f.repo.CreateBundle(ctx, f.carol, file, vault.CreateBundleOpts{AcceptsUploads: true, Passphrase: "senha-do-orgao"}); !errors.Is(err, vault.ErrSecretForbidden) {
		t.Errorf("viewer: %v", err)
	}
	if _, _, err := f.repo.CreateBundle(as(f.etipi), f.bob, file, vault.CreateBundleOpts{AcceptsUploads: true, Passphrase: "senha-do-orgao", ProjectID: &f.project}); !errors.Is(err, vault.ErrBundleProjectNotFound) {
		t.Errorf("creator side: %v", err)
	}
	// Upload-only: no items is fine when the link takes files back, not otherwise.
	if _, _, err := f.repo.CreateBundle(ctx, f.bob, file, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleEmpty) {
		t.Errorf("empty plain link: %v", err)
	}
	_, view, err := f.repo.CreateBundle(ctx, f.bob, file, vault.CreateBundleOpts{AcceptsUploads: true, Passphrase: "senha-do-orgao", UploadMaxFiles: 9999, UploadMaxBytes: 1 << 40})
	if err != nil {
		t.Fatalf("upload-only link: %v", err)
	}
	if view.UploadMaxFiles > 50 || view.UploadMaxBytes > 20<<20 {
		t.Errorf("caps not clamped: %d files, %d bytes", view.UploadMaxFiles, view.UploadMaxBytes)
	}
	// Its passphrase can be changed, never removed.
	empty := ""
	if _, err := f.repo.UpdateBundleDetails(ctx, f.bob, view.ID, vault.BundleDetails{Passphrase: &empty}); !errors.Is(err, vault.ErrBundlePassphraseRequired) {
		t.Errorf("remove passphrase: %v", err)
	}
	// A file somebody else keeps outside any project is not yours to hand out.
	other, err := f.repo.AddTemplate(ctx, f.files, f.alice, nil, "interno.txt", "text/plain", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemFile, RefID: other.ID}}, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleItemNotFound) {
		t.Errorf("foreign template: %v", err)
	}
}

func TestShareFiles_SubmissionRoundTrip(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := context.Background()
	tok, view, _ := f.exchangeLink(t, vault.CreateBundleOpts{UploadMaxFiles: 2, UploadMaxBytes: 64 << 10})
	meta := vault.RedeemMeta{RemoteIP: "203.0.113.9", UserAgent: "test"}
	filled := xlsx(t, "xl/worksheets/sheet1.xml")
	send := func(name string, data []byte) (*vault.SubmissionReceipt, error) {
		rec, _, err := f.repo.AddSubmission(ctx, f.files, tok, "senha-do-orgao", meta, name, xlsxMIME, "segue", data)
		return rec, err
	}

	if _, _, err := f.repo.AddSubmission(ctx, f.files, tok, "errada", meta, "a.xlsx", xlsxMIME, "", filled); !errors.Is(err, vault.ErrShareLinkPassphraseBad) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, err := send("a.xlsm", filled); !errors.Is(err, vault.ErrFileNotXLSX) {
		t.Fatalf("xlsm: %v", err)
	}
	if _, err := send("a.xlsx", xlsx(t, "xl/vbaProject.bin")); !errors.Is(err, vault.ErrFileHasMacros) {
		t.Fatalf("macros: %v", err)
	}
	if _, err := send("a.xlsx", append(filled, make([]byte, 65<<10)...)); !errors.Is(err, vault.ErrUploadTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	before := f.files.len()

	rec, notice, err := f.repo.AddSubmission(ctx, f.files, tok, "senha-do-orgao", meta, `C:\Users\ana\2-pessoas.xlsx`, xlsxMIME, "segue", filled)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if rec.Filename != "2-pessoas.xlsx" || rec.SizeBytes != int64(len(filled)) || len(rec.SHA256) != 64 {
		t.Fatalf("receipt = %+v", rec)
	}
	if !notice.First || notice.BundleID != view.ID || notice.ProjectID == nil {
		t.Fatalf("notice = %+v", notice)
	}
	if f.files.len() != before+1 {
		t.Fatalf("objects: %d → %d", before, f.files.len())
	}
	if _, notice, err = f.repo.AddSubmission(ctx, f.files, tok, "senha-do-orgao", meta, "3-projetos.xlsx", xlsxMIME, "", filled); err != nil || notice.First {
		t.Fatalf("second send: %v, first = %v", err, notice != nil && notice.First)
	}
	if _, err := send("4.xlsx", filled); !errors.Is(err, vault.ErrUploadLimit) {
		t.Fatalf("third file on a 2-file link: %v", err)
	}

	// The guest sees what was sent, never the content or what SEAD did with it.
	sent, err := f.repo.ListBundleSubmissions(ctx, tok, "senha-do-orgao", meta)
	if err != nil || len(sent) != 2 || sent[0].Filename != "3-projetos.xlsx" {
		t.Fatalf("guest list: %v %+v", err, sent)
	}

	// A plain link takes nothing.
	sid, _ := f.repo.Create(ctx, f.bob, mkInput("avulso", "personal", "pw", 0, f.bob), "v")
	plainTok, _, err := f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: sid}}, vault.CreateBundleOpts{TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.repo.AddSubmission(ctx, f.files, plainTok, "", meta, "a.xlsx", xlsxMIME, "", filled); !errors.Is(err, vault.ErrShareLinkNotFound) {
		t.Fatalf("upload to a plain link: %v", err)
	}

	// SEAD side: download, mark, purge.
	ntgd := as(f.ntgd)
	subs, err := f.repo.ListSubmissions(ntgd, f.bob, view.ID)
	if err != nil || len(subs) != 2 || subs[1].Status != "received" || subs[1].RemoteIP != "203.0.113.9" {
		t.Fatalf("list: %v %+v", err, subs)
	}
	id := subs[1].ID
	file, data, err := f.repo.OpenSubmission(ntgd, f.files, f.bob, view.ID, id)
	if err != nil || !bytes.Equal(data, filled) || file.Filename != "2-pessoas.xlsx" {
		t.Fatalf("open: %v", err)
	}
	sub, err := f.repo.SetSubmissionStatus(ntgd, f.bob, view.ID, id, "processed", "lote 12")
	if err != nil || sub.Status != "processed" || sub.StatusNote != "lote 12" || sub.StatusByName != "bob" {
		t.Fatalf("status: %v %+v", err, sub)
	}
	if sub.PurgeAfter.After(time.Now().Add(31 * 24 * time.Hour)) {
		t.Fatalf("processed file kept until %v", sub.PurgeAfter)
	}
	if _, err := f.repo.SetSubmissionStatus(ntgd, f.bob, view.ID, id, "shredded", ""); !errors.Is(err, vault.ErrSubmissionStatusInvalid) {
		t.Fatalf("bad status: %v", err)
	}
	if err := f.repo.PurgeSubmission(ntgd, f.files, f.bob, view.ID, id); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, _, err := f.repo.OpenSubmission(ntgd, f.files, f.bob, view.ID, id); !errors.Is(err, vault.ErrSubmissionPurged) {
		t.Fatalf("open after purge: %v", err)
	}
	subs, _ = f.repo.ListSubmissions(ntgd, f.bob, view.ID)
	if !subs[1].Purged || len(subs[1].SHA256) != 64 {
		t.Fatalf("purged row lost its record: %+v", subs[1])
	}
	got := actions(t, f.secretTestEnv, view.ID)
	want := []string{"submission_purge:2-pessoas.xlsx", "submission_status:2-pessoas.xlsx: processed", "submission_download:2-pessoas.xlsx"}
	if fmt.Sprint(got[:3]) != fmt.Sprint(want) {
		t.Fatalf("access log = %v", got)
	}

	// The janitor purges what is past its date and nothing else.
	if _, err := f.d.SQL.Exec(`UPDATE share_bundle_submissions SET purge_after = ? WHERE id = ?`, time.Now().Add(-time.Hour), subs[0].ID); err != nil {
		t.Fatal(err)
	}
	janitor := vault.NewShareLinkJanitor(f.d.SQL).WithFiles(func(context.Context) (vault.FileStore, error) { return f.files, nil })
	n, err := janitor.PurgeFiles(ctx)
	if err != nil || n != 1 {
		t.Fatalf("janitor purge: n=%d err=%v", n, err)
	}
	if f.files.len() != before {
		t.Fatalf("%d objects left, want the template only (%d)", f.files.len(), before)
	}
}

// Only the project's responsible side works the exchange: NTGD and the org
// units above it. The creator side (ETIPI), a global grant and viewers don't.
func TestShareFiles_ResponsibleSideOnly(t *testing.T) {
	f := newExchangeFixture(t)
	tok, view, _ := f.exchangeLink(t, vault.CreateBundleOpts{})
	if _, _, err := f.repo.AddSubmission(context.Background(), f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t)); err != nil {
		t.Fatal(err)
	}
	var dave vault.ActorContext // another editor: not the link's owner
	if err := f.d.SQL.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES ('dave','x','editor') RETURNING id`).Scan(&dave.UserID); err != nil {
		t.Fatal(err)
	}
	dave.Role = "editor"
	viewer := f.carol

	sees := func(ctx context.Context, actor vault.ActorContext) bool {
		t.Helper()
		links, err := f.repo.ListProjectBundles(ctx, actor, f.project)
		if errors.Is(err, vault.ErrBundleNotFound) {
			// The tab is closed: every door behind it must be too.
			if _, err := f.repo.ListSubmissions(ctx, actor, view.ID); !errors.Is(err, vault.ErrBundleNotFound) {
				t.Errorf("submissions open behind a closed tab: %v", err)
			}
			if _, err := f.repo.ListTemplates(ctx, actor, &f.project); !errors.Is(err, vault.ErrBundleProjectNotFound) {
				t.Errorf("templates open behind a closed tab: %v", err)
			}
			return false
		}
		if err != nil || len(links) != 1 || links[0].SubmissionCount != 1 {
			t.Fatalf("project links: %v %+v", err, links)
		}
		if _, err := f.repo.ListSubmissions(ctx, actor, view.ID); err != nil {
			t.Errorf("submissions closed behind an open tab: %v", err)
		}
		return true
	}

	if !sees(as(f.ntgd), dave) {
		t.Error("NTGD editor does not see the exchange")
	}
	if !sees(as(f.seadpi, f.ntgd), dave) {
		t.Error("SEAD-PI editor (NTGD is below) does not see the exchange")
	}
	if sees(as(f.etipi), dave) {
		t.Error("ETIPI editor (creator side) sees the exchange")
	}
	if sees(as(f.ntgd), viewer) {
		t.Error("viewer sees the exchange")
	}
	if !sees(context.Background(), f.alice) {
		t.Error("admin does not see the exchange")
	}
	// A global grant on the project opens the project, not the files.
	if err := store.NewAssetEntidadeRepo(f.d.SQL).Replace(context.Background(), f.d.SQL, store.AssetProject, f.project,
		models.AssetGrants{CreatorEntidadeID: &f.etipi, ResponsibleEntidadeIDs: []int64{f.ntgd}, IsGlobal: true}); err != nil {
		t.Fatal(err)
	}
	if sees(as(f.etipi), dave) {
		t.Error("global grant opened the exchange")
	}

	// Seeing is not owning: the team downloads and marks, the owner renews,
	// revokes and purges.
	ntgd := as(f.ntgd)
	subs, _ := f.repo.ListSubmissions(ntgd, dave, view.ID)
	if _, _, err := f.repo.OpenSubmission(ntgd, f.files, dave, view.ID, subs[0].ID); err != nil {
		t.Errorf("team download: %v", err)
	}
	if err := f.repo.PurgeSubmission(ntgd, f.files, dave, view.ID, subs[0].ID); !errors.Is(err, vault.ErrBundleNotFound) {
		t.Errorf("team purge: %v", err)
	}
	if err := f.repo.RevokeBundle(ntgd, dave, view.ID); !errors.Is(err, vault.ErrBundleNotFound) {
		t.Errorf("team revoke: %v", err)
	}
	// A submission id of another link is nothing.
	_, other, _ := f.exchangeLink(t, vault.CreateBundleOpts{})
	if _, _, err := f.repo.OpenSubmission(ntgd, f.files, f.bob, other.ID, subs[0].ID); !errors.Is(err, vault.ErrSubmissionNotFound) {
		t.Errorf("submission through another link: %v", err)
	}
}
