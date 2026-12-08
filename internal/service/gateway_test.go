package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

func TestGatewayPath(t *testing.T) {
	pub := sshtest.APISIXModePublic
	for _, c := range []struct {
		in   []string
		mode string
		want string
	}{
		{[]string{"/gestor", "/gestor/*"}, "", "/gestor"},
		{[]string{"/gestor/*", "/gestor"}, "", "/gestor"},
		{[]string{"/gestor/openapi.json"}, "", "/gestor/openapi.json"},
		{[]string{}, "", ""},
		// A public route that also opens the bare prefix (imoveis) shows as its docs,
		// not as a second "/imoveis" next to the token route.
		{[]string{"/imoveis/openapi.json", "/imoveis/docs", "/imoveis", "/imoveis/health"}, pub, "/imoveis/docs"},
		{[]string{"/vp/openapi.json", "/vp/docs", "/vp/"}, pub, "/vp/docs"},
		{[]string{"/x/health"}, pub, "/x/health"},
	} {
		if got := gatewayPath(sshtest.APISIXRoute{URIs: c.in, Mode: c.mode}); got != c.want {
			t.Errorf("gatewayPath(%v, %q) = %q, want %q", c.in, c.mode, got, c.want)
		}
	}
}

// Coolify names a compose application's containers "<service>-<resource uuid>-<deploy>":
// the gateway's own upstream "keycloak:8080" is the keycloak container, not keycloak-db.
func TestContainerIsCoolify(t *testing.T) {
	const kc, db = "keycloak-9ey3c8eeohydnng2ictcjpg0-20261014T130304", "keycloak-db-9ey3c8eeohydnng2ictcjpg0-20261014T130304"
	if !containerIs(kc, "keycloak") || containerIs(db, "keycloak") || !containerIs(db, "keycloak-db") {
		t.Error("Coolify compose service names not matched")
	}
	if !containerIs("api-jc84cg44g8kscco4s8oocg8c-162006317685", "api") || !containerIs("proj-web-1", "web") {
		t.Error("compose names regressed")
	}
}

func TestMatchAPI(t *testing.T) {
	const gw = "gateway.sead.pi.gov.br"
	api := func(id int64, base string, urls ...string) models.APICatalog {
		a := models.APICatalog{ID: id, Name: base, BaseURL: base}
		for _, u := range urls {
			a.URLs = append(a.URLs, models.APICatalogURL{URL: u})
		}
		return a
	}
	hosts := []string{gw}
	for _, c := range []struct {
		name  string
		hosts []string
		path  string
		apis  []models.APICatalog
		want  int64
	}{
		{"base url", hosts, "/gestor", []models.APICatalog{api(1, "https://"+gw+"/gestor")}, 1},
		{"trailing slash", hosts, "/visualizador-de-processos", []models.APICatalog{api(1, "https://"+gw+"/visualizador-de-processos/")}, 1},
		{"extra url on the gateway", hosts, "/gestor", []models.APICatalog{api(1, "https://origin.sead.pi.gov.br", "https://"+gw+":443/gestor")}, 1},
		{"other host", hosts, "/gestor", []models.APICatalog{api(1, "https://other.sead.pi.gov.br/gestor")}, 0},
		{"segment boundary", hosts, "/gestor", []models.APICatalog{api(1, "https://"+gw+"/gestorx")}, 0},
		{"tie", hosts, "/x", []models.APICatalog{api(1, "https://"+gw+"/x/v2"), api(2, "https://"+gw+"/x/v3")}, 0},
		{"exact beats deeper", hosts, "/x", []models.APICatalog{api(1, "https://"+gw+"/x/v2"), api(2, "https://"+gw+"/x")}, 2},
		{"tie then better", hosts, "/x", []models.APICatalog{api(1, "https://"+gw+"/x/v2"), api(2, "https://"+gw+"/x/v3"), api(3, "https://"+gw+"/x")}, 3},
		{"route uri with trailing slash", hosts, "/gestor/", []models.APICatalog{api(1, "https://"+gw+"/gestor")}, 1},
		{"schemeless base url", hosts, "/gestor", []models.APICatalog{api(1, gw+"/gestor")}, 1},
		{"empty path", hosts, "", []models.APICatalog{api(1, "https://"+gw)}, 0},
		{"host case", []string{"Gateway.SEAD.pi.gov.br"}, "/gestor", []models.APICatalog{api(1, "https://"+gw+"/gestor")}, 1},
		{"no hosts", nil, "/gestor", []models.APICatalog{api(1, "https://"+gw+"/gestor")}, 0},
	} {
		if id, _ := matchAPI(c.hosts, c.path, c.apis); id != c.want {
			t.Errorf("%s: id = %d, want %d", c.name, id, c.want)
		}
	}
}

func TestGaps(t *testing.T) {
	apis := []models.APICatalog{
		{ID: 1, Name: "ext", Origem: "externa"},
		{ID: 2, Name: "behind", Origem: "propria"},
		{ID: 3, Name: "loose", Origem: "terceiro", BaseURL: "https://x/loose"},
		{ID: 4, Name: "off", Origem: "propria"},
	}
	route := func(id string, api int64, mode string, managed bool) GatewayRoute {
		return GatewayRoute{APISIXRoute: sshtest.APISIXRoute{ID: id, Mode: mode, Managed: managed}, APIID: api}
	}
	gws := []Gateway{{Routes: []GatewayRoute{
		route("a", 2, sshtest.APISIXModePublic, true), // behind through a public route
		route("b", 0, sshtest.APISIXModePublic, true),
		route("c", 0, sshtest.APISIXModeKeycloak, true),
		route("d", 0, sshtest.APISIXModeToken, true),
		route("e", 0, sshtest.APISIXModePassthrough, false),
		{APISIXRoute: sshtest.APISIXRoute{ID: "f", Mode: sshtest.APISIXModeToken, Managed: true, Disabled: true}, APIID: 4}, // 4's only route is off
	}}}
	g := Gaps(gws, apis)
	if len(g.APIsNotBehind) != 2 || g.APIsNotBehind[0].ID != 3 || g.APIsNotBehind[0].BaseURL != "https://x/loose" || g.APIsNotBehind[1].ID != 4 {
		t.Errorf("APIsNotBehind = %+v, want 3 and 4", g.APIsNotBehind)
	}
	if len(g.RoutesWithoutAPI) != 2 || g.RoutesWithoutAPI[0].ID != "d" || g.RoutesWithoutAPI[1].ID != "e" {
		t.Errorf("RoutesWithoutAPI = %+v, want d,e", g.RoutesWithoutAPI)
	}
	if len(g.HandMade) != 1 || g.HandMade[0].ID != "e" {
		t.Errorf("HandMade = %+v, want e", g.HandMade)
	}
	b, _ := json.Marshal(Gaps(nil, nil))
	if string(b) != `{"apis_not_behind":[],"routes_without_api":[],"hand_made":[]}` {
		t.Errorf("empty gaps json = %s", b)
	}
}

// seedGateway makes a host whose latest scan is data.
func seedGateway(t *testing.T, ctx context.Context, data string) func() ([]Gateway, []models.APICatalog, error) {
	t.Helper()
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	h := &models.Host{Nickname: "gw", OficialSlug: "gw", Hostname: "10.0.0.9", Situacao: "active"}
	if err := store.NewHostRepo(d.SQL).Create(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := store.NewHostScanRepo(d.SQL).Create(ctx, h.ID, data); err != nil {
		t.Fatal(err)
	}
	return func() ([]Gateway, []models.APICatalog, error) { return LoadGateways(ctx, d.SQL) }
}

func TestLoadGateways(t *testing.T) {
	ctx := store.WithSystemScope(context.Background())
	data := `{"web_servers":[{"kind":"apisix","apisix":{"version":"3.13.0","route_list":[
		{"id":"1","name":"gestor","uris":["/gestor","/gestor/*"],"hosts":["gateway.sead.pi.gov.br"],"managed":true,"mode":"token"},
		{"id":"2","name":"other","uris":["/other"],"hosts":["gateway.sead.pi.gov.br"]},
		{"id":"3","name":"nohost","uris":["/nohost"]},
		{"id":"4","name":"wild","uris":["/wild"],"hosts":["*.sead.pi.gov.br"]},
		{"id":"5","name":"case","uris":["/case"],"hosts":["Gateway.SEAD.pi.gov.br"]}]}}]}`
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatal(err)
	}
	h := &models.Host{Nickname: "gw", OficialSlug: "gw", Hostname: "10.0.0.9", Situacao: "active"}
	if err := store.NewHostRepo(d.SQL).Create(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := store.NewHostScanRepo(d.SQL).Create(ctx, h.ID, data); err != nil {
		t.Fatal(err)
	}
	if err := store.NewWebRouteRepo(d.SQL).ReplaceForHost(ctx, h.ID, nil, []store.WebRoute{
		{ProxyHostID: h.ID, ServerName: "gateway.sead.pi.gov.br", Path: "/gestor", Target: "10.0.0.5:80", TargetAddr: "10.0.0.5", TargetPort: 80},
		{ProxyHostID: h.ID, ServerName: "", Path: "/nohost", Target: "10.0.0.7:80", TargetAddr: "10.0.0.7", TargetPort: 80},
		{ProxyHostID: h.ID, ServerName: "", Path: "/wild", Target: "10.0.0.7:80", TargetAddr: "10.0.0.7", TargetPort: 80},
		{ProxyHostID: h.ID, ServerName: "gateway.sead.pi.gov.br", Path: "/case", Target: "10.0.0.7:80", TargetAddr: "10.0.0.7", TargetPort: 80},
		{ProxyHostID: h.ID, ServerName: "elsewhere.example.com", Path: "/gestor", Target: "10.0.0.6:80", TargetAddr: "10.0.0.6", TargetPort: 80},
	}); err != nil {
		t.Fatal(err)
	}
	var owner int64
	if err := d.SQL.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES ('u','x','admin') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	api := &models.APICatalog{OwnerUserID: owner, CreatedBy: owner, Name: "Gestor", SourceType: models.APICatalogSourceManual, Origem: models.APIOrigemPropria, BaseURL: "https://gateway.sead.pi.gov.br/gestor"}
	if err := store.NewAPICatalogRepo(d.SQL).Create(ctx, api, nil); err != nil {
		t.Fatal(err)
	}

	gws, apis, err := LoadGateways(ctx, d.SQL)
	if err != nil || len(gws) != 1 || len(apis) != 1 {
		t.Fatalf("gws = %+v apis = %d err = %v", gws, len(apis), err)
	}
	g := gws[0]
	if g.HostID != h.ID || g.HostSlug != "gw" || g.Address != "10.0.0.9" || g.Version != "3.13.0" || g.NeedsRescan || len(g.Routes) != 5 {
		t.Fatalf("gateway = %+v", g)
	}
	r := g.Routes[0]
	if len(r.Links) != 1 || r.Links[0].ServerName != "gateway.sead.pi.gov.br" || r.APIID != api.ID || r.APIName != "Gestor" || r.Path != "/gestor" {
		t.Errorf("route 0 = %+v", r)
	}
	if r2 := g.Routes[1]; r2.Links == nil || len(r2.Links) != 0 || r2.APIID != 0 {
		t.Errorf("route 1 = %+v, want empty non-nil links and no API", r2)
	}
	for _, i := range []int{2, 3, 4} { // no host, wildcard host, mixed-case host
		if n := len(g.Routes[i].Links); n != 1 {
			t.Errorf("route %s: %d links, want 1", g.Routes[i].ID, n)
		}
	}
}

func TestLoadGatewaysOldScan(t *testing.T) {
	ctx := store.WithSystemScope(context.Background())
	load := seedGateway(t, ctx, `{"web_servers":[{"kind":"apisix","sites":[{"server_names":["gateway.sead.pi.gov.br"]}],"apisix":{"prefix":"/usr/local/apisix","version":"3.13.0","routes":4,"upstreams":2}}]}`)
	gws, _, err := load()
	if err != nil || len(gws) != 1 {
		t.Fatalf("gws = %+v err = %v", gws, err)
	}
	if !gws[0].NeedsRescan || gws[0].Routes == nil || len(gws[0].Routes) != 0 || gws[0].Error != "" {
		t.Errorf("gateway = %+v", gws[0])
	}
}

func TestLoadGatewaysNodeError(t *testing.T) {
	ctx := store.WithSystemScope(context.Background())
	load := seedGateway(t, ctx, `{"web_servers":[{"kind":"apisix","error":"APISIX Control API: connection refused","apisix":{"prefix":"/usr/local/apisix","routes":0,"upstreams":0,"route_list":null}}]}`)
	gws, _, err := load()
	if err != nil || len(gws) != 1 {
		t.Fatalf("gws = %+v err = %v", gws, err)
	}
	if gws[0].Error != "APISIX Control API: connection refused" || gws[0].NeedsRescan || gws[0].Routes == nil || len(gws[0].Routes) != 0 {
		t.Errorf("gateway = %+v", gws[0])
	}
}
