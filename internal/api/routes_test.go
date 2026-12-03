package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// TestSelfRegisteredRoutes_Wired verifies the migrated handler groups' routes
// are actually registered with the expected auth policy through NewRouter:
// protected routes must reject an unauthenticated request (401, not 404), and
// public routes must not 401. A 404 would mean the route was dropped during the
// self-registration migration.
func TestSelfRegisteredRoutes_Wired(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	router := NewRouter(d, "/tmp/sshcm-test-config")

	protected := []struct{ method, path string }{
		{"GET", "/api/hosts"},
		{"POST", "/api/hosts"},
		{"GET", "/api/hosts/x"},
		{"DELETE", "/api/hosts/x"},
		{"GET", "/api/hosts/x/alerts"},
		{"GET", "/api/hosts/x/chamados"},
		{"GET", "/api/dns"},
		{"POST", "/api/dns"},
		{"POST", "/api/dns/cert-scan"},
		{"POST", "/api/dns/1/cert-scan"},
		{"GET", "/api/dns/proxy-aliases"},
		{"PUT", "/api/dns/proxy-aliases"},
		{"POST", "/api/dns/external-scan"},
		{"GET", "/api/settings/routines"},
		{"PUT", "/api/settings/routines"},
		{"POST", "/api/settings/routines/run"},
		{"POST", "/api/coolify/dns-sync"},
		{"POST", "/api/proxmox/sync"},
		{"POST", "/api/proxmox/test"},
		{"GET", "/api/proxmox/servers"},
		{"POST", "/api/proxmox/servers"},
		{"PUT", "/api/proxmox/servers/1"},
		{"DELETE", "/api/proxmox/servers/1"},
		{"GET", "/api/ssh/custom-operations"},
		{"POST", "/api/ssh/custom-operations"},
		{"PUT", "/api/ssh/custom-operations/1"},
		{"DELETE", "/api/ssh/custom-operations/1"},
		{"POST", "/api/ssh/custom-operations/1/run/x"},
		{"GET", "/api/relations"},
		{"GET", "/api/projects"},
		{"GET", "/api/services"},
		{"POST", "/api/services/1/fixate"},
		{"GET", "/api/orchestrators"},
		{"GET", "/api/users"},
		{"GET", "/api/auth/me"},
		{"GET", "/api/graph"},
		{"GET", "/api/dashboard"},
		{"GET", "/api/enums"},
		{"GET", "/api/projects/1/issues"},
		{"GET", "/api/services/1/issues"},
		{"GET", "/api/issues"},
		{"GET", "/api/vulnerabilities"},
		{"GET", "/api/vulnerabilities/1"},
		{"GET", "/api/vulnerabilities/cves"},
		{"GET", "/api/vulnerabilities/cves/CVE-2024-0001"},
		{"GET", "/api/vulnerabilities/dependencies"},
		{"GET", "/api/vulnerabilities/dependencies/1"},
		{"POST", "/api/vulnerabilities/dependencies/evaluate"},
		{"POST", "/api/vulnerabilities/1/cve-analysis"},
		{"GET", "/api/vulnerabilities/1/fix-plan"},
		{"POST", "/api/vulnerabilities/1/fix-plan"},
		{"PATCH", "/api/vulnerabilities/1"},
		{"POST", "/api/vulnerabilities/1/links"},
		{"DELETE", "/api/vulnerabilities/1/links"},
		{"POST", "/api/vulnerabilities/import/etipi"},
		{"POST", "/api/wazuh/test"},
		{"POST", "/api/wazuh/sync"},
		{"GET", "/api/releases"},
		{"POST", "/api/releases"},
		{"GET", "/api/tools"},
		{"GET", "/api/settings/alerts"},
		{"GET", "/api/contacts"},
		{"GET", "/api/hosts/trash"},
		{"POST", "/api/hosts/1/restore"},
		{"GET", "/api/services/trash"},
		{"POST", "/api/services/1/restore"},
		{"GET", "/api/projects/trash"},
		{"POST", "/api/projects/1/restore"},
		{"POST", "/api/import"},
		{"GET", "/api/backup"},
		{"GET", "/api/ai/status"},
		{"POST", "/api/ai/chat"},
		{"GET", "/api/entidades"},
		{"POST", "/api/entidades"},
		{"GET", "/api/entidades/unassigned"},
		{"POST", "/api/entidades/bulk-assign"},
		{"GET", "/api/entidades/1"},
		{"PUT", "/api/entidades/1"},
		{"DELETE", "/api/entidades/1"},
		{"GET", "/api/assets/host/1/entidades"},
		{"PUT", "/api/assets/host/1/entidades"},

		// Swagger UI + spec
		{"GET", "/docs/openapi.json"},

		// Share bundles (owner routes)
		{"POST", "/api/share-bundles"},
		{"POST", "/api/share-bundles/reissue"},
		{"GET", "/api/share-bundles"},
		{"PATCH", "/api/share-bundles/1"},
		{"DELETE", "/api/share-bundles/1"},
		{"GET", "/api/share-bundles/1/access-log"},
		{"POST", "/api/share-bundles/revoke-all"},
		{"POST", "/api/share-bundles/1/reveal"},

		// SSH operations
		{"GET", "/api/ssh/preview-config"},
		{"POST", "/api/ssh/generate-config"},
		{"POST", "/api/ssh/test/x"},
		{"POST", "/api/ssh/network-test/x"},
		{"POST", "/api/ssh/setup-key/x"},
		{"POST", "/api/ssh/fix-dev-null/x"},
		{"POST", "/api/ssh/setup-sudo-nopasswd/x"},
		{"POST", "/api/ssh/create-remote-user/x"},
		{"POST", "/api/ssh/delete-remote-user/x"},
		{"GET", "/api/ssh/keys"},
		{"GET", "/api/ssh/download-config"},
		{"GET", "/api/ssh/server-info"},
		{"GET", "/api/ssh/operation-logs/x"},
		{"POST", "/api/ssh/list-remote-keys/x"},
		{"POST", "/api/ssh/docker-setup/x"},
		{"POST", "/api/ssh/docker-logs/x"},
		{"POST", "/api/ssh/docker-logs-rotation/x"},
		{"POST", "/api/ssh/nginx-cleanup/x"},
		{"POST", "/api/ssh/grafana-agent-setup/x"},
		{"GET", "/api/ssh/host-config/x"},

		// Integration settings, permissions, role mappings (admin only)
		{"GET", "/api/settings/integrations"},
		{"PUT", "/api/settings/integrations/x"},
		{"POST", "/api/settings/integrations/test/ldap"},
		{"POST", "/api/settings/integrations/test/gitlab-code"},
		{"POST", "/api/settings/integrations/test/gestor"},
		{"POST", "/api/settings/integrations/test/llm"},
		{"POST", "/api/settings/integrations/test/grafana"},
		{"POST", "/api/settings/integrations/test/outline"},
		{"DELETE", "/api/settings/integrations/x/secret/y"},
		{"GET", "/api/settings/permissions"},
		{"PUT", "/api/settings/permissions"},
		{"GET", "/api/settings/role-mappings"},
		{"POST", "/api/settings/role-mappings"},
		{"DELETE", "/api/settings/role-mappings/1"},

		// GitLab — per-user token
		{"GET", "/api/gitlab/status"},
		{"POST", "/api/gitlab/token"},
		{"DELETE", "/api/gitlab/token"},
		{"GET", "/api/gitlab/projects/1/commits"},
		{"GET", "/api/gitlab/projects/1/issues"},
		{"POST", "/api/gitlab/projects/1/link"},

		// GitLab Code Management — per-project
		{"GET", "/api/projects/1/gitlab/links"},
		{"POST", "/api/projects/1/gitlab/links"},
		{"DELETE", "/api/projects/1/gitlab/links/1"},
		{"GET", "/api/settings/gitlab/repos"},
		{"POST", "/api/settings/gitlab/repo-links"},
		{"DELETE", "/api/settings/gitlab/repo-links/1"},
		{"GET", "/api/projects/1/gitlab/commits"},

		// Grafana integration
		{"GET", "/api/grafana/embed-url"},
		{"GET", "/api/hosts/x/metrics/live"},
		{"POST", "/api/hosts/x/grafana/provision"},
		{"POST", "/api/services/1/grafana/provision"},

		// SigNoz request telemetry
		{"GET", "/api/telemetry/status"},
		{"GET", "/api/telemetry/requests"},
		{"GET", "/api/telemetry/spans"},
		{"GET", "/api/telemetry/traces/x"},
		// Coolify Sentinel
		{"GET", "/api/hosts/x/sentinel"},
		{"GET", "/api/hosts/x/sentinel/metrics"},
		{"GET", "/api/hosts/x/sentinel/containers"},
		{"POST", "/api/hosts/x/sentinel/sync"},
		{"GET", "/api/services/1/sentinel/traffic"},
		{"GET", "/api/services/1/sentinel/traffic/breakdown/status"},
		{"GET", "/api/services/1/sentinel/resources"},
		{"GET", "/api/sentinel/hosts"},
		{"POST", "/api/sentinel/sync"},

		// GLPI integration
		{"GET", "/api/settings/integrations/glpi/tokens"},
		{"POST", "/api/settings/integrations/glpi/tokens"},
		{"PUT", "/api/settings/integrations/glpi/tokens/1"},
		{"DELETE", "/api/settings/integrations/glpi/tokens/1"},
		{"POST", "/api/settings/integrations/glpi/tokens/1/test"},
		{"GET", "/api/settings/integrations/glpi/dropdowns"},
		{"GET", "/api/settings/integrations/glpi/dropdowns/x"},
		{"PUT", "/api/settings/integrations/glpi/dropdowns/x"},
		{"DELETE", "/api/settings/integrations/glpi/dropdowns/x"},
		{"POST", "/api/glpi/tickets"},
		{"GET", "/api/glpi/tickets/1"},
		{"GET", "/api/glpi/tickets/1/details"},
		{"GET", "/api/glpi/documents/1"},
		{"GET", "/api/glpi/forms"},
		{"GET", "/api/glpi/forms/1"},
		{"POST", "/api/glpi/forms/1/submit"},
		{"POST", "/api/glpi/forms/uploads"},
		{"GET", "/api/glpi/dropdowns/x/search"},
		{"GET", "/api/glpi/users/search"},
		{"GET", "/api/glpi/formcreator/tags/search"},
		{"GET", "/api/projects/1/glpi/tickets"},
		{"GET", "/api/glpi/profiles/1/tickets"},
		{"GET", "/api/hosts/x/glpi/tickets"},
		{"POST", "/api/hosts/x/chamados/1/glpi/refresh"},

		// Outline (wiki) integration
		{"GET", "/api/projects/1/wiki"},
		{"POST", "/api/projects/1/wiki/documents"},
		{"GET", "/api/projects/1/wiki/search"},
		{"GET", "/api/wiki/documents"},
		{"POST", "/api/wiki/documents"},
		{"GET", "/api/wiki/search"},
		{"GET", "/api/wiki/collections"},
		{"GET", "/api/wiki/tree"},
		{"GET", "/api/wiki/documents/1"},

		{"GET", "/api/gestor/projetos"},
		{"GET", "/api/gestor/autores"},
		{"POST", "/api/gestor/autores/varrer"},
		{"GET", "/api/gestor/autores/varrer"},
		{"PUT", "/api/gestor/autores/1"},
		{"GET", "/api/gestor/pessoas"},

		// Coolify integration
		{"GET", "/api/coolify/status"},
		{"POST", "/api/coolify/test"},
		{"GET", "/api/coolify/server-status/x"},
		{"POST", "/api/coolify/check/x"},
		{"POST", "/api/coolify/register/x"},
		{"POST", "/api/coolify/validate/x"},
		{"POST", "/api/coolify/sync/x"},
		{"POST", "/api/coolify/server/x/key"},
		{"DELETE", "/api/coolify/server/x"},
		{"GET", "/api/coolify/keys/1/check"},
		{"POST", "/api/coolify/keys/1/sync"},
	}
	for _, rt := range protected {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(rt.method, rt.path, nil))
		if rec.Code == http.StatusNotFound {
			t.Errorf("%s %s -> 404 (route not registered)", rt.method, rt.path)
		}
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s -> %d, want 401 (auth middleware)", rt.method, rt.path, rec.Code)
		}
	}

	// Public routes must be reachable without auth (not 401, not 404).
	public := []struct{ method, path string }{
		{"GET", "/api/auth/status"},
		{"GET", "/api/settings/appearance"},
		{"POST", "/api/webhooks/grafana/alerts"},
	}
	for _, rt := range public {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(rt.method, rt.path, nil))
		if rec.Code == http.StatusNotFound || rec.Code == http.StatusUnauthorized {
			t.Errorf("%s %s -> %d, want a non-401/404 (public route)", rt.method, rt.path, rec.Code)
		}
	}
}

// sessionCookies creates a viewer and returns the cookies of a live session.
func sessionCookies(t *testing.T, d *database.DB) []*http.Cookie {
	t.Helper()
	u := &models.User{Username: "probe", DisplayName: "probe", Role: "viewer", Email: "probe@example.com"}
	if err := store.NewUserRepo(d.SQL).Create(context.Background(), u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	token, exp, err := auth.CreateSession(d.SQL, u.ID)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	rec := httptest.NewRecorder()
	auth.SetSessionCookie(rec, token, exp)
	return rec.Result().Cookies()
}

// TestRouter_PathValueReachesHandler proves the Echo adapter (routes.go adapt):
// a request through the real auth middleware reaches a plain net/http handler
// with r.PathValue set — unescaped, as ServeMux delivered it — and with the
// session user still on the context. The 401-only table above can't show this.
func TestRouter_PathValueReachesHandler(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })

	e := newEcho()
	var gotID, gotName, gotUser string
	routeRegistrar{e: e, db: d}.auth("GET /api/hosts/{id}/{name}", func(w http.ResponseWriter, r *http.Request) {
		gotID, gotName = r.PathValue("id"), r.PathValue("name")
		if cu := auth.UserFromContext(r.Context()); cu != nil {
			gotUser = cu.Username
		}
		jsonOK(w, nil)
	})

	req := httptest.NewRequest("GET", "/api/hosts/42/a%20b%2Fc", nil)
	for _, c := range sessionCookies(t, d) {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if gotID != "42" || gotName != "a b/c" || gotUser != "probe" {
		t.Errorf("id=%q name=%q user=%q, want 42, \"a b/c\", probe", gotID, gotName, gotUser)
	}
}

// TestRouter_SpecServed checks a logged-in user gets the generated spec (the
// docs package is registered and the route passes auth).
func TestRouter_SpecServed(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	router := NewRouter(d, "/tmp/sshcm-test-config")

	req := httptest.NewRequest("GET", "/docs/openapi.json", nil)
	for _, c := range sessionCookies(t, d) {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"/api/contacts"`) {
		t.Fatalf("status %d, body starts %.200s", rec.Code, rec.Body)
	}
}
