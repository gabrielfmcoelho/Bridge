package vault_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// zipOf builds a ZIP from name/body pairs, in order (duplicates allowed).
func zipOf(t *testing.T, pairs ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i := 0; i < len(pairs); i += 2 {
		w, err := zw.Create(pairs[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(pairs[i+1]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const cleanTypes = `<Types><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`

// What a part IS comes from its declared content type, not from its folder:
// renaming must not get a macro, an external link or an embedded object in.
func TestCheckXLSX_RenamingDoesNotEvade(t *testing.T) {
	declare := func(ct string) string {
		return `<Types><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/other/part1.bin" ContentType="` + ct + `"/></Types>`
	}
	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"external link outside xl/externalLinks", zipOf(t, "[Content_Types].xml", declare("application/vnd.openxmlformats-officedocument.spreadsheetml.externalLink+xml"), "xl/workbook.xml", "<w/>", "xl/other/part1.bin", "x"), vault.ErrFileHasExternalLinks},
		{"data connections", zipOf(t, "[Content_Types].xml", declare("application/vnd.openxmlformats-officedocument.spreadsheetml.connections+xml"), "xl/workbook.xml", "<w/>", "xl/other/part1.bin", "x"), vault.ErrFileHasExternalLinks},
		{"vba project renamed", zipOf(t, "[Content_Types].xml", declare("application/vnd.ms-office.vbaProject"), "xl/workbook.xml", "<w/>", "xl/other/part1.bin", "x"), vault.ErrFileHasMacros},
		{"embedded OLE object", zipOf(t, "[Content_Types].xml", declare("application/vnd.openxmlformats-officedocument.oleObject"), "xl/workbook.xml", "<w/>", "xl/other/part1.bin", "x"), vault.ErrFileHasMacros},
		{"ActiveX control", zipOf(t, "[Content_Types].xml", declare("application/vnd.ms-office.activeX+xml"), "xl/workbook.xml", "<w/>", "xl/other/part1.bin", "x"), vault.ErrFileHasMacros},
		{"macro workbook declared", zipOf(t, "[Content_Types].xml", `<Types><Override PartName="/xl/workbook.xml" ContentType="application/vnd.ms-excel.sheet.macroEnabled.main+xml"/></Types>`, "xl/workbook.xml", "<w/>"), vault.ErrFileHasMacros},
		// Two content-types parts: readers disagree on which one counts.
		{"duplicate content types, macro first", zipOf(t, "[Content_Types].xml", declare("application/vnd.ms-office.vbaProject"), "xl/workbook.xml", "<w/>", "[Content_Types].xml", cleanTypes), vault.ErrFileNotXLSX},
		{"duplicate differing only in case", zipOf(t, "[Content_Types].xml", cleanTypes, "xl/workbook.xml", "<w/>", "XL/Workbook.xml", "<w/>"), vault.ErrFileNotXLSX},
		{"backslash part name", zipOf(t, "[Content_Types].xml", cleanTypes, "xl/workbook.xml", "<w/>", `xl\vbaProject.bin`, "x"), vault.ErrFileNotXLSX},
		// A declaration hidden past the part of the file that gets read.
		{"oversized content types", zipOf(t, "[Content_Types].xml", `<Types>`+strings.Repeat(" ", 1<<20)+`<Override PartName="/x" ContentType="application/vnd.ms-office.vbaProject"/></Types>`, "xl/workbook.xml", "<w/>"), vault.ErrFileNotXLSX},
		// Bytes in front of the ZIP: a polyglot some readers open as something else.
		{"prefix before the zip", append([]byte(strings.Repeat("%PDF-1.7\n", 400)), zipOf(t, "[Content_Types].xml", cleanTypes, "xl/workbook.xml", "<w/>")...), vault.ErrFileNotXLSX},
		{"plain workbook still passes", zipOf(t, "[Content_Types].xml", cleanTypes, "xl/workbook.xml", "<w/>", "xl/worksheets/sheet1.xml", "<s/>"), nil},
	}
	for _, c := range cases {
		if err := vault.CheckXLSX("planilha.xlsx", xlsxMIME, c.data); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

// A link that takes files is guarded by its passphrase alone: a short one is
// refused at creation and at every later change.
func TestShareFiles_PassphraseMinimum(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := as(f.ntgd)
	none := []vault.BundleItemInput{}
	if _, _, err := f.repo.CreateBundle(ctx, f.bob, none, vault.CreateBundleOpts{AcceptsUploads: true, Passphrase: "1234"}); !errors.Is(err, vault.ErrBundlePassphraseRequired) {
		t.Fatalf("short passphrase at creation: %v", err)
	}
	_, view, err := f.repo.CreateBundle(ctx, f.bob, none, vault.CreateBundleOpts{AcceptsUploads: true, Passphrase: vault.GeneratePassphrase()})
	if err != nil {
		t.Fatal(err)
	}
	short, long := "1234", "uma-senha-bem-comprida"
	if _, err := f.repo.UpdateBundleDetails(ctx, f.bob, view.ID, vault.BundleDetails{Passphrase: &short}); !errors.Is(err, vault.ErrBundlePassphraseRequired) {
		t.Errorf("short passphrase on change: %v", err)
	}
	if _, err := f.repo.UpdateBundleDetails(ctx, f.bob, view.ID, vault.BundleDetails{Passphrase: &long}); err != nil {
		t.Errorf("long passphrase on change: %v", err)
	}
	// A plain link keeps its freedom: any passphrase, or none.
	sid, _ := f.repo.Create(ctx, f.bob, mkInput("avulso", "personal", "pw", 0, f.bob), "v")
	if _, _, err := f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: sid}}, vault.CreateBundleOpts{Passphrase: "1234"}); err != nil {
		t.Errorf("plain link with a short passphrase: %v", err)
	}
}

// A file returned for correction frees its slot: three workbooks through
// several correction rounds must not exhaust the link.
func TestShareFiles_RejectedFreesASlot(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := context.Background()
	tok, view, _ := f.exchangeLink(t, vault.CreateBundleOpts{UploadMaxFiles: 1})
	send := func() error {
		_, _, err := f.repo.AddSubmission(ctx, f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t))
		return err
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	if err := send(); !errors.Is(err, vault.ErrUploadLimit) {
		t.Fatalf("second file on a 1-file link: %v", err)
	}
	subs, _ := f.repo.ListSubmissions(as(f.ntgd), f.bob, view.ID)
	if _, err := f.repo.SetSubmissionStatus(as(f.ntgd), f.bob, view.ID, subs[0].ID, "rejected", "CPF inválido na linha 4"); err != nil {
		t.Fatal(err)
	}
	if err := send(); err != nil {
		t.Fatalf("corrected file after a rejection: %v", err)
	}
}

// Uploads racing for the last slot: exactly the cap gets in, and what lost
// the race leaves nothing in object storage.
func TestShareFiles_LastSlotHoldsUnderConcurrency(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := context.Background()
	tok, _, _ := f.exchangeLink(t, vault.CreateBundleOpts{UploadMaxFiles: 2})
	before := f.files.len()
	var wg sync.WaitGroup
	var ok atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := f.repo.AddSubmission(ctx, f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t)); err == nil {
				ok.Add(1)
			} else if !errors.Is(err, vault.ErrUploadLimit) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 2 || f.files.len() != before+2 {
		t.Fatalf("%d uploads accepted on a 2-file link, %d objects stored", ok.Load(), f.files.len()-before)
	}
}

// slowFiles blocks every PUT until released.
type slowFiles struct {
	*memFiles
	entered, release chan struct{}
}

func (s *slowFiles) PutBytes(ctx context.Context, key string, data []byte) error {
	s.entered <- struct{}{}
	<-s.release
	return s.memFiles.PutBytes(ctx, key, data)
}

// A slow object store must not freeze the link: while an upload waits on its
// PUT, the page still opens and the owner can still revoke.
func TestShareFiles_SlowStoreDoesNotHoldTheLink(t *testing.T) {
	f := newExchangeFixture(t)
	tok, view, _ := f.exchangeLink(t, vault.CreateBundleOpts{})
	slow := &slowFiles{memFiles: f.files, entered: make(chan struct{}, 1), release: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, _, err := f.repo.AddSubmission(context.Background(), slow, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t))
		done <- err
	}()
	<-slow.entered // the upload is now inside its PUT

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := f.repo.RedeemBundle(ctx, tok, "senha-do-orgao", vault.RedeemMeta{}); err != nil {
		t.Errorf("page open during a slow upload: %v", err)
	}
	// Bounded, so a regression fails here instead of hanging the suite.
	rctx, rcancel := context.WithTimeout(as(f.ntgd), 5*time.Second)
	defer rcancel()
	if err := f.repo.RevokeBundle(rctx, f.bob, view.ID); err != nil {
		t.Errorf("revoke during a slow upload: %v", err)
	}
	close(slow.release)
	// Revoked while the file was on its way: the upload is refused or lands,
	// but it ends either way.
	<-done
}

// failingFiles fails PUTs, or the delete of one key.
type failingFiles struct {
	*memFiles
	failPut   bool
	failDelOf string
}

func (s *failingFiles) PutBytes(ctx context.Context, key string, data []byte) error {
	if s.failPut {
		return errors.New("minio is down")
	}
	return s.memFiles.PutBytes(ctx, key, data)
}

func (s *failingFiles) Delete(ctx context.Context, key string) error {
	if key == s.failDelOf {
		return errors.New("access denied")
	}
	return s.memFiles.Delete(ctx, key)
}

// When object storage fails, no row is left pointing at nothing; and one
// object that can't be deleted doesn't stop the retention sweep for the rest.
func TestShareFiles_StoreFailures(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := context.Background()
	tok, view, _ := f.exchangeLink(t, vault.CreateBundleOpts{})
	down := &failingFiles{memFiles: f.files, failPut: true}
	if _, _, err := f.repo.AddSubmission(ctx, down, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t)); err == nil {
		t.Fatal("upload succeeded with the store down")
	}
	if subs, _ := f.repo.ListSubmissions(as(f.ntgd), f.bob, view.ID); len(subs) != 0 {
		t.Fatalf("a failed upload left %d rows", len(subs))
	}
	if _, err := f.repo.AddTemplate(as(f.ntgd), down, f.bob, &f.project, "t.xlsx", xlsxMIME, xlsx(t)); err == nil {
		t.Fatal("template stored with the store down")
	}
	if tpls, _ := f.repo.ListTemplates(as(f.ntgd), f.bob, &f.project); len(tpls) != 1 {
		t.Fatalf("a failed template upload left a row: %d templates", len(tpls))
	}

	for i := 0; i < 3; i++ {
		if _, _, err := f.repo.AddSubmission(ctx, f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.d.SQL.Exec(`UPDATE share_bundle_submissions SET purge_after = received_at - make_interval(days => id::int)`); err != nil {
		t.Fatal(err)
	}
	var firstDue string // the one the sweep meets first
	if err := f.d.SQL.QueryRow(`SELECT f.object_key FROM share_bundle_submissions s JOIN share_files f ON f.id = s.file_id ORDER BY s.purge_after LIMIT 1`).Scan(&firstDue); err != nil {
		t.Fatal(err)
	}
	stuck := &failingFiles{memFiles: f.files, failDelOf: firstDue}
	n, err := f.repo.PurgeDueSubmissions(ctx, stuck)
	if n != 2 || err == nil {
		t.Fatalf("sweep with one undeletable object: purged %d, err %v; want 2 and the error", n, err)
	}
}

// Everything behind the exchange is closed to an outsider, call by call —
// not only the lists.
func TestShareFiles_OutsiderIsRefusedEverywhere(t *testing.T) {
	f := newExchangeFixture(t)
	tok, view, tpl := f.exchangeLink(t, vault.CreateBundleOpts{})
	if _, _, err := f.repo.AddSubmission(context.Background(), f.files, tok, "senha-do-orgao", vault.RedeemMeta{}, "a.xlsx", xlsxMIME, "", xlsx(t)); err != nil {
		t.Fatal(err)
	}
	subs, _ := f.repo.ListSubmissions(as(f.ntgd), f.bob, view.ID)
	var dave vault.ActorContext
	if err := f.d.SQL.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES ('dave','x','editor') RETURNING id`).Scan(&dave.UserID); err != nil {
		t.Fatal(err)
	}
	dave.Role = "editor"

	outsiders := []struct {
		name  string
		ctx   context.Context
		actor vault.ActorContext
	}{
		{"creator-side editor", as(f.etipi), dave},
		{"editor with no org unit", context.Background(), dave},
		{"viewer on the responsible side", as(f.ntgd), f.carol},
	}
	for _, o := range outsiders {
		if _, _, err := f.repo.OpenSubmission(o.ctx, f.files, o.actor, view.ID, subs[0].ID); !errors.Is(err, vault.ErrBundleNotFound) {
			t.Errorf("%s downloads a received file: %v", o.name, err)
		}
		if _, err := f.repo.SetSubmissionStatus(o.ctx, o.actor, view.ID, subs[0].ID, "processed", ""); !errors.Is(err, vault.ErrBundleNotFound) {
			t.Errorf("%s sets a status: %v", o.name, err)
		}
		if _, err := f.repo.BundleAccessLog(o.ctx, o.actor, view.ID); !errors.Is(err, vault.ErrBundleNotFound) {
			t.Errorf("%s reads the access log: %v", o.name, err)
		}
		if _, _, err := f.repo.OpenTemplate(o.ctx, f.files, o.actor, tpl.ID); !errors.Is(err, vault.ErrShareFileNotFound) {
			t.Errorf("%s downloads a template: %v", o.name, err)
		}
		if err := f.repo.DeleteTemplate(o.ctx, f.files, o.actor, tpl.ID); !errors.Is(err, vault.ErrShareFileNotFound) {
			t.Errorf("%s deletes a template: %v", o.name, err)
		}
		if _, err := f.repo.AddTemplate(o.ctx, f.files, o.actor, &f.project, "x.xlsx", xlsxMIME, xlsx(t)); err == nil {
			t.Errorf("%s adds a template to the project", o.name)
		}
	}
	// Nothing they tried left a trace on the file.
	if after, _ := f.repo.ListSubmissions(as(f.ntgd), f.bob, view.ID); after[0].Status != "received" {
		t.Errorf("status changed to %q", after[0].Status)
	}
}
