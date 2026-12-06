package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// viewerSeesAPI puts the viewer in an org unit holding the API (never the host).
func gatewayFixture(t *testing.T, viewerSeesAPI bool) (get func(cookie, path string) (int, map[string]any), admin, editor, viewer string, apiID int64) {
	t.Helper()
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := store.WithSystemScope(context.Background())
	router := NewRouter(d, "/tmp/sshcm-test-config")
	session := func(name, role string) (string, int64) {
		u := &models.User{Username: name, Role: role, AuthProvider: "local"}
		if err := store.NewUserRepo(d.SQL).Create(ctx, u); err != nil {
			t.Fatalf("user: %v", err)
		}
		tok, _, err := auth.CreateSession(d.SQL, u.ID)
		if err != nil {
			t.Fatalf("session: %v", err)
		}
		return tok, u.ID
	}
	admin, adminID := session("ana", "admin")
	editor, _ = session("edu", "editor")
	viewer, viewerID := session("vic", "viewer")
	get = func(cookie, path string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: "sshcm_session", Value: cookie})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var obj map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &obj)
		return rec.Code, obj
	}

	// No grants on the host or the API: admin-only.
	h := &models.Host{Nickname: "gw", OficialSlug: "gw", Hostname: "10.0.0.9", Situacao: "active"}
	if err := store.NewHostRepo(d.SQL).Create(ctx, h); err != nil {
		t.Fatal(err)
	}
	scan := `{"web_servers":[{"kind":"apisix","apisix":{"version":"3.13.0","route_list":[
		{"id":"1","name":"gestor","uris":["/gestor","/gestor/*"],"hosts":["gateway.example"],"managed":true,"mode":"token"}]}}]}`
	if err := store.NewHostScanRepo(d.SQL).Create(ctx, h.ID, scan); err != nil {
		t.Fatal(err)
	}
	a := &models.APICatalog{Name: "Gestor", SourceType: models.APICatalogSourceUpload, SpecJSON: `{"openapi":"3.0.0"}`,
		BaseURL: "https://gateway.example/gestor", OwnerUserID: adminID, CreatedBy: adminID}
	if err := store.NewAPICatalogRepo(d.SQL).Create(ctx, a, nil); err != nil {
		t.Fatalf("api: %v", err)
	}
	if viewerSeesAPI {
		var e int64
		if err := d.SQL.QueryRow(`INSERT INTO entidades (name, slug) VALUES ('E', 'e') RETURNING id`).Scan(&e); err != nil {
			t.Fatal(err)
		}
		if err := store.NewUserEntidadeRepo(d.SQL).Replace(ctx, viewerID, []int64{e}, e); err != nil {
			t.Fatal(err)
		}
		if err := store.NewAssetEntidadeRepo(d.SQL).Replace(ctx, d.SQL, store.AssetAPICatalog, a.ID, models.AssetGrants{CreatorEntidadeID: &e}); err != nil {
			t.Fatal(err)
		}
	}
	return get, admin, editor, viewer, a.ID
}

func TestGatewayPermission(t *testing.T) {
	get, admin, editor, viewer, _ := gatewayFixture(t, false)
	if code, _ := get(viewer, "/api/gateway"); code != http.StatusForbidden {
		t.Errorf("viewer = %d, want 403", code)
	}
	if code, _ := get(editor, "/api/gateway"); code != http.StatusOK {
		t.Errorf("editor = %d, want 200", code)
	}
	code, obj := get(admin, "/api/gateway")
	if gws, _ := obj["gateways"].([]any); code != http.StatusOK || len(gws) != 1 {
		t.Errorf("admin = %d %v, want one gateway", code, obj)
	}
	if code, _ := get(viewer, "/api/gateway/gaps"); code != http.StatusForbidden {
		t.Errorf("viewer gaps = %d, want 403", code)
	}
	if code, obj := get(admin, "/api/gateway/gaps"); code != http.StatusOK || obj["apis_not_behind"] == nil {
		t.Errorf("admin gaps = %d %v", code, obj)
	}
}

func TestGatewayInvisibleHost(t *testing.T) {
	get, _, editor, _, _ := gatewayFixture(t, false)
	code, obj := get(editor, "/api/gateway")
	if gws, ok := obj["gateways"].([]any); code != http.StatusOK || !ok || len(gws) != 0 {
		t.Errorf("editor = %d %v, want 200 {gateways:[]}", code, obj)
	}
}

func TestGatewayRoutesByAPI(t *testing.T) {
	get, admin, _, viewer, id := gatewayFixture(t, false)
	code, obj := get(admin, "/api/gateway/routes?api_id="+itoa(id))
	data, _ := obj["data"].([]any)
	if code != http.StatusOK || len(data) != 1 {
		t.Fatalf("visible api = %d %v, want one route", code, obj)
	}
	if code, _ := get(viewer, "/api/gateway/routes?api_id="+itoa(id)); code != http.StatusNotFound {
		t.Errorf("invisible api = %d, want 404", code)
	}
	for _, p := range []string{"/api/gateway/routes", "/api/gateway/routes?api_id=x"} {
		if code, _ := get(admin, p); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", p, code)
		}
	}
}

func TestGatewayBypassEndpoint(t *testing.T) {
	get, admin, _, viewer, _ := gatewayFixture(t, false)
	if code, _ := get(viewer, "/api/gateway/bypass"); code != http.StatusForbidden {
		t.Errorf("viewer = %d, want 403", code)
	}
	code, obj := get(admin, "/api/gateway/bypass")
	if bs, ok := obj["backends"].([]any); code != http.StatusOK || !ok || len(bs) != 1 {
		t.Fatalf("admin = %d %v, want one backend", code, obj)
	}
	b := obj["backends"].([]any)[0].(map[string]any)
	if doors, ok := b["doors"].([]any); !ok || len(doors) != 0 || b["reason"] != "target_not_resolved" {
		t.Errorf("backend = %v", b)
	}
}

func TestGatewayTrafficUnavailable(t *testing.T) {
	get, admin, _, viewer, _ := gatewayFixture(t, false)
	if code, _ := get(viewer, "/api/gateway/bypass/traffic"); code != http.StatusForbidden {
		t.Errorf("viewer = %d, want 403", code)
	}
	code, obj := get(admin, "/api/gateway/bypass/traffic")
	if code != http.StatusOK || obj["available"] != false || obj["reason"] != "not_configured" || obj["backends"] == nil {
		t.Errorf("disabled = %d %v", code, obj)
	}
	if code, obj := get(admin, "/api/gateway/bypass"); code != http.StatusOK || len(obj["backends"].([]any)) != 1 {
		t.Errorf("bypass = %d %v", code, obj)
	}
	if code, _ := get(admin, "/api/gateway/bypass/traffic?range=3d"); code != http.StatusBadRequest {
		t.Errorf("bad range = %d, want 400", code)
	}
}

// A caller who sees the API but not the gateway host gets no route, not a 404.
func TestGatewayRoutesHiddenGateway(t *testing.T) {
	get, _, _, viewer, id := gatewayFixture(t, true)
	code, obj := get(viewer, "/api/gateway/routes?api_id="+itoa(id))
	if data, ok := obj["data"].([]any); code != http.StatusOK || !ok || len(data) != 0 {
		t.Errorf("hidden gateway = %d %v, want 200 {data:[]}", code, obj)
	}
}
