package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/secretshare"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// protectedLink is a passphrase-protected link and a way to open it.
func protectedLink(t *testing.T) (h *publicBundleHandlers, redeem func(ip, pass string) int) {
	t.Helper()
	f := newBundleHandlerFixture(t)
	h = &publicBundleHandlers{repo: f.repo, db: f.d, meter: auth.NewKeyMeter()}
	tok, _, err := f.repo.CreateBundle(context.Background(), f.actor,
		[]vault.BundleItemInput{{Type: vault.BundleItemSecret, RefID: f.secretID}},
		vault.CreateBundleOpts{TTL: time.Hour, Passphrase: "certa"})
	if err != nil {
		t.Fatal(err)
	}
	return h, func(ip, pass string) int {
		r := httptest.NewRequest(http.MethodGet, "/api/share-bundle/"+tok, nil)
		r.RemoteAddr = ip + ":1234"
		r.SetPathValue("token", tok)
		if pass != "" {
			r.Header.Set("X-Share-Passphrase", pass)
		}
		rec := httptest.NewRecorder()
		h.handleRedeem(rec, r)
		return rec.Code
	}
}

// Wrong passphrases arriving together can't all be tried: the try is taken
// before the hash, so at most the lock's worth reach it.
func TestPublicBundle_LockHoldsUnderConcurrency(t *testing.T) {
	_, redeem := protectedLink(t)
	var wg sync.WaitGroup
	var tried, refused atomic.Int32
	for i := 0; i < 3*sharePassphraseTries; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch redeem("198.51.100."+strconv.Itoa(i+1), "errada") {
			case http.StatusUnauthorized:
				tried.Add(1)
			case http.StatusTooManyRequests:
				refused.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if tried.Load() != sharePassphraseTries || refused.Load() != 2*sharePassphraseTries {
		t.Fatalf("%d wrong passphrases were tried and %d refused; want %d and %d", tried.Load(), refused.Load(), sharePassphraseTries, 2*sharePassphraseTries)
	}
}

// The right passphrase is not a try: a recipient who opens the page and
// fetches its files many times never locks their own link.
func TestPublicBundle_RightPassphraseNeverLocks(t *testing.T) {
	_, redeem := protectedLink(t)
	for i := 0; i < 3*sharePassphraseTries; i++ {
		if code := redeem("203.0.113.5", "certa"); code != http.StatusOK {
			t.Fatalf("request %d with the right passphrase: status %d", i, code)
		}
	}
	// Tries still count afterwards.
	for i := 0; i < sharePassphraseTries; i++ {
		redeem("203.0.113.6", "errada")
	}
	if code := redeem("203.0.113.7", "certa"); code != http.StatusTooManyRequests {
		t.Fatalf("after %d wrong tries: status %d, want 429", sharePassphraseTries, code)
	}
}

// One address past its own budget spends nothing else: not the link's budget,
// and no meter entry for a token it made up.
func TestPublicBundle_AddressOverBudgetSpendsNothingElse(t *testing.T) {
	h, redeem := protectedLink(t)
	for i := 0; i < 3*sharePublicReadsPerMinute; i++ { // past the link's own 2x budget, from one address
		redeem("203.0.113.5", "certa")
	}
	if code := redeem("203.0.113.9", "certa"); code != http.StatusOK {
		t.Fatalf("another address after one address hammered the link: status %d, want 200", code)
	}
	// Made-up tokens from an address already cut off add no link windows.
	for i := 0; i < 50; i++ {
		r := httptest.NewRequest(http.MethodGet, "/api/share-bundle/x", nil)
		r.RemoteAddr = "203.0.113.5:1234"
		tok := "made-up-" + strconv.Itoa(i)
		r.SetPathValue("token", tok)
		rec := httptest.NewRecorder()
		h.handleRedeem(rec, r)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("request %d from an address over budget: status %d", i, rec.Code)
		}
		if n, _ := h.meter.Count("read:link:"+string(secretshare.HashToken(tok)), time.Minute); n != 0 {
			t.Fatalf("a refused address still counted against link %q", tok)
		}
	}
}

// The twelve new routes sit behind the right door in the real router.
func TestShareFileRoutes_Wiring(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	router := NewRouter(d, "/tmp/sshcm-test-config")
	session := func(name, role string) string {
		u := &models.User{Username: name, Role: role, AuthProvider: "local"}
		if err := store.NewUserRepo(d.SQL).Create(context.Background(), u); err != nil {
			t.Fatalf("user: %v", err)
		}
		tok, _, err := auth.CreateSession(d.SQL, u.ID)
		if err != nil {
			t.Fatalf("session: %v", err)
		}
		return tok
	}
	editor, viewer := session("bia", "editor"), session("caio", "viewer")

	for _, c := range []struct {
		method, path, cookie string
		want                 int
	}{
		// Guest routes: reachable with no session; an unknown token is 404, never 401.
		{"GET", "/api/share-bundle/nope/files/1", "", http.StatusServiceUnavailable}, // needs storage: none in tests
		{"GET", "/api/share-bundle/nope/submissions", "", http.StatusNotFound},
		{"POST", "/api/share-bundle/nope/submissions", "", http.StatusNotFound},
		// Everything else needs a session…
		{"GET", "/api/share-files", "", http.StatusUnauthorized},
		{"POST", "/api/share-files", "", http.StatusUnauthorized},
		{"GET", "/api/share-files/1/download", "", http.StatusUnauthorized},
		{"DELETE", "/api/share-files/1", "", http.StatusUnauthorized},
		{"GET", "/api/projects/1/share-bundles", "", http.StatusUnauthorized},
		{"GET", "/api/share-bundles/1/submissions", "", http.StatusUnauthorized},
		{"GET", "/api/share-bundles/1/submissions/1/download", "", http.StatusUnauthorized},
		{"PATCH", "/api/share-bundles/1/submissions/1", "", http.StatusUnauthorized},
		{"DELETE", "/api/share-bundles/1/submissions/1", "", http.StatusUnauthorized},
		// …the library and a project's links an editor…
		{"GET", "/api/share-files", viewer, http.StatusForbidden},
		{"POST", "/api/share-files", viewer, http.StatusForbidden},
		{"GET", "/api/share-files/1/download", viewer, http.StatusForbidden},
		{"DELETE", "/api/share-files/1", viewer, http.StatusForbidden},
		{"GET", "/api/projects/1/share-bundles", viewer, http.StatusForbidden},
		{"GET", "/api/share-files", editor, http.StatusOK},
		{"GET", "/api/projects/999/share-bundles", editor, http.StatusNotFound},
		// …and what a link received follows the link, whatever the role.
		{"GET", "/api/share-bundles/999/submissions", viewer, http.StatusNotFound},
		{"PATCH", "/api/share-bundles/999/submissions/1", editor, http.StatusNotFound},
		{"DELETE", "/api/share-bundles/999/submissions/1", editor, http.StatusServiceUnavailable}, // opens storage first: none in tests
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(`{"status":"processed"}`))
		req.Header.Set("Content-Type", "application/json")
		if c.cookie != "" {
			req.AddCookie(&http.Cookie{Name: "sshcm_session", Value: c.cookie})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s (session %t) = %d, want %d: %s", c.method, c.path, c.cookie != "", rec.Code, c.want, rec.Body)
		}
	}
}
