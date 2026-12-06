package service

import (
	"context"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

func TestDoorExposure(t *testing.T) {
	now := time.Now()
	seen := func(target string) *models.DNSRecord {
		r := &models.DNSRecord{}
		r.ExtTarget, r.ExtObservedAt = target, &now
		return r
	}
	for _, c := range []struct {
		name string
		rec  *models.DNSRecord
		want string
	}{
		{"api-gestor.10.0.122.91.sslip.io", nil, "internal"},
		{"10.0.122.91", nil, "internal"},
		{"x.sead.pi.gov.br", &models.DNSRecord{}, "not_probed"},
		{"x.sead.pi.gov.br", nil, "not_probed"},
		{"x.sead.pi.gov.br", seen(""), "internal"},
		{"x.sead.pi.gov.br", seen("10.0.100.58"), "internal"},
		{"x.sead.pi.gov.br", seen("200.23.153.234"), "public"},
		{"x.sead.pi.gov.br", seen("10.0.0.1, 200.1.1.1"), "public"},
	} {
		if got := doorExposure(c.name, c.rec); got != c.want {
			t.Errorf("doorExposure(%q, %+v) = %q, want %q", c.name, c.rec, got, c.want)
		}
	}
}

func TestLoadBypass(t *testing.T) {
	ctx := store.WithSystemScope(context.Background())
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatal(err)
	}
	hosts := store.NewHostRepo(d.SQL)
	mk := func(slug, addr string) *models.Host {
		h := &models.Host{Nickname: slug, OficialSlug: slug, Hostname: addr, Situacao: "active"}
		if err := hosts.Create(ctx, h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	gw, h, legacy := mk("gw", "10.0.0.9"), mk("backend", "10.0.122.91"), mk("legacy", "10.0.0.20")
	scan := `{"web_servers":[{"kind":"apisix","apisix":{"version":"3.13.0","route_list":[
		{"id":"1","name":"gestor","uris":["/gestor","/gestor/*"],"hosts":["Gateway.sead.pi.gov.br"],"targets":["http://api-gestor.10.0.122.91.sslip.io:80"],"mode":"token"},
		{"id":"2","name":"orphan","uris":["/orphan"],"hosts":["gateway.sead.pi.gov.br"],"targets":["http://10.9.9.9:80"],"mode":"token"},
		{"id":"3","name":"pub","uris":["/pub"],"hosts":["gateway.sead.pi.gov.br"],"targets":["https://pub.sead.pi.gov.br"],"mode":"token"}]}}]}`
	if err := store.NewHostScanRepo(d.SQL).Create(ctx, gw.ID, scan); err != nil {
		t.Fatal(err)
	}
	svc := &models.Service{Nickname: "gestor-api"}
	if err := store.NewServiceRepo(d.SQL).Create(ctx, svc); err != nil {
		t.Fatal(err)
	}
	svc2 := &models.Service{Nickname: "pub-api"}
	if err := store.NewServiceRepo(d.SQL).Create(ctx, svc2); err != nil {
		t.Fatal(err)
	}
	dnsRepo := store.NewDNSRepo(d.SQL)
	var ids []int64
	mkDNS := func(domain, ext string, link bool) int64 {
		r := &models.DNSRecord{Domain: domain, Situacao: "active"}
		if err := dnsRepo.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		if ext != "-" {
			if _, err := dnsRepo.SetExternalTarget(ctx, domain, ext, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if link {
			ids = append(ids, r.ID)
		}
		return r.ID
	}
	sslipID := mkDNS("api-gestor.10.0.122.91.sslip.io", "-", true)
	mkDNS("gestor.sead.pi.gov.br", "200.23.153.234", true)
	mkDNS("gateway.sead.pi.gov.br", "200.23.153.234", true)
	legadoID := mkDNS("legado.sead.pi.gov.br", "200.23.153.235", false)
	if err := store.NewServiceRepo(d.SQL).SetDNSLinks(ctx, svc.ID, ids); err != nil {
		t.Fatal(err)
	}
	pubID := mkDNS("pub.sead.pi.gov.br", "200.23.153.236", false)
	if err := store.NewServiceRepo(d.SQL).SetDNSLinks(ctx, svc2.ID, []int64{pubID}); err != nil {
		t.Fatal(err)
	}
	mkDNS("semid.sead.pi.gov.br", "200.23.153.237", false) // a proxy row with no dns_id: found by name
	mkDNS("catalogo.sead.pi.gov.br", "200.23.153.238", false)
	reach := func(proxy, ns int64, name string, dns int64, target string) store.WebRoute {
		return store.WebRoute{ProxyHostID: proxy, ServerName: name, DNSID: dns, Path: "/", Target: target, TargetAddr: "10.0.122.91", TargetPort: 80, TargetHostID: h.ID, TargetServiceID: svc.ID}
	}
	toS2 := store.WebRoute{ProxyHostID: gw.ID, ServerName: "gateway.sead.pi.gov.br", Path: "/pub", Target: "10.0.122.91:81", TargetAddr: "10.0.122.91", TargetPort: 81, TargetHostID: h.ID, TargetServiceID: svc2.ID}
	wr := store.NewWebRouteRepo(d.SQL)
	for _, c := range []struct {
		host int64
		rs   []store.WebRoute
	}{
		{gw.ID, []store.WebRoute{{ProxyHostID: gw.ID, ServerName: "gateway.sead.pi.gov.br", Path: "/gestor", Target: "10.0.122.91:80", TargetAddr: "10.0.122.91", TargetPort: 80, TargetHostID: h.ID, TargetServiceID: svc.ID}, toS2}},
		{legacy.ID, []store.WebRoute{reach(legacy.ID, 0, "legado.sead.pi.gov.br", legadoID, "10.0.122.91:80"),
			reach(legacy.ID, 0, "semid.sead.pi.gov.br", 0, "10.0.122.91:80")}},
		// H's own Traefik: its origin name folds into the origin door, another site stays a proxy door.
		{h.ID, []store.WebRoute{reach(h.ID, 0, "api-gestor.10.0.122.91.sslip.io", 0, "svc:80"),
			reach(h.ID, 0, "admin.10.0.122.91.sslip.io", 0, "svc:80")}},
	} {
		if err := wr.ReplaceForHost(ctx, c.host, nil, c.rs); err != nil {
			t.Fatal(err)
		}
	}

	var owner int64
	if err := d.SQL.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES ('u','x','admin') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	api := &models.APICatalog{OwnerUserID: owner, CreatedBy: owner, Name: "Gestor", SourceType: models.APICatalogSourceManual, Origem: models.APIOrigemPropria, BaseURL: "https://gateway.sead.pi.gov.br/gestor"}
	if err := store.NewAPICatalogRepo(d.SQL).Create(ctx, api, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.NewAPICatalogRepo(d.SQL).SetURLs(ctx, api.ID, []models.APICatalogURL{{Label: "direct", URL: "https://catalogo.sead.pi.gov.br/gestor"}}); err != nil {
		t.Fatal(err)
	}

	gws, apis, err := LoadGateways(ctx, d.SQL)
	if err != nil {
		t.Fatal(err)
	}
	bs, err := LoadBypass(ctx, d.SQL, gws, apis)
	if err != nil || len(bs) != 3 {
		t.Fatalf("backends = %+v err = %v", bs, err)
	}
	b := bs[0]
	if b.RouteID != "1" || b.TargetServiceID != svc.ID || b.TargetHostID != h.ID || b.Path != "/gestor" || b.Mode != "token" {
		t.Errorf("backend 0 = %+v", b)
	}
	type key struct{ kind, name string }
	got := map[key]Door{}
	for _, dr := range b.Doors {
		got[key{dr.Kind, dr.Name}] = dr
	}
	for _, c := range []struct {
		k        key
		exposure string
		flagged  bool
	}{
		{key{"origin", "api-gestor.10.0.122.91.sslip.io"}, "internal", false},
		{key{"dns", "gestor.sead.pi.gov.br"}, "public", true},
		{key{"proxy", "legado.sead.pi.gov.br"}, "public", true},
		{key{"proxy", "admin.10.0.122.91.sslip.io"}, "internal", false},
		{key{"proxy", "semid.sead.pi.gov.br"}, "public", true},
		{key{"catalog", "catalogo.sead.pi.gov.br"}, "public", true},
	} {
		dr, ok := got[c.k]
		if !ok || dr.Exposure != c.exposure || dr.Flagged != c.flagged {
			t.Errorf("door %v = %+v (found %v), want %s flagged=%v", c.k, dr, ok, c.exposure, c.flagged)
		}
	}
	if _, ok := got[key{"dns", "gateway.sead.pi.gov.br"}]; ok || len(b.Doors) != 6 {
		t.Errorf("doors = %+v, want 6 and none for the gateway's own name", b.Doors)
	}
	if _, ok := got[key{"proxy", "api-gestor.10.0.122.91.sslip.io"}]; ok {
		t.Errorf("the origin name on H's own Traefik is listed twice: %+v", b.Doors)
	}
	if p := got[key{"proxy", "legado.sead.pi.gov.br"}]; p.ProxyHostID != legacy.ID || p.DNSID != legadoID {
		t.Errorf("proxy door = %+v", p)
	}
	if !b.Doors[0].Flagged || !b.Doors[1].Flagged || !b.Doors[2].Flagged || !b.Doors[3].Flagged || b.Doors[4].Flagged || b.Doors[5].Flagged {
		t.Errorf("flagged doors must come first: %+v", b.Doors)
	}
	if p := bs[2]; p.RouteID != "3" || p.TargetServiceID != svc2.ID || len(p.Doors) != 1 || p.Doors[0].Kind != "origin" || !p.Doors[0].Flagged {
		t.Errorf("public origin backend = %+v, want one flagged origin door", p)
	}
	if o := bs[1]; o.RouteID != "2" || o.Reason != "target_not_resolved" || o.Doors == nil || len(o.Doors) != 0 {
		t.Errorf("backend 1 = %+v", o)
	}

	t.Run("scoped caller", func(t *testing.T) {
		// Sees the gateway, the backend host, its service, the API and the sslip
		// record; not the legacy proxy host, the public records or the second service.
		var e int64
		if err := d.SQL.QueryRow(`INSERT INTO entidades (name, slug) VALUES ('E', 'e') RETURNING id`).Scan(&e); err != nil {
			t.Fatal(err)
		}
		grants := store.NewAssetEntidadeRepo(d.SQL)
		for _, g := range []struct {
			typ store.AssetType
			id  int64
		}{{store.AssetHost, gw.ID}, {store.AssetHost, h.ID}, {store.AssetService, svc.ID}, {store.AssetAPICatalog, api.ID}, {store.AssetDNS, sslipID}} {
			if err := grants.Replace(ctx, d.SQL, g.typ, g.id, models.AssetGrants{CreatorEntidadeID: &e}); err != nil {
				t.Fatal(err)
			}
		}
		scoped := store.WithScope(context.Background(), store.Scope{EntidadeIDs: []int64{e}, PrimaryEntidadeID: e})
		gws, apis, err := LoadGateways(scoped, d.SQL)
		if err != nil {
			t.Fatal(err)
		}
		bs, err := LoadBypass(scoped, d.SQL, gws, apis)
		if err != nil || len(bs) != 3 {
			t.Fatalf("backends = %+v err = %v", bs, err)
		}
		got := map[key]Door{}
		for _, dr := range bs[0].Doors {
			got[key{dr.Kind, dr.Name}] = dr
		}
		// The legacy proxy's doors and the hidden records' are absent.
		if len(got) != 3 || got[key{"origin", "api-gestor.10.0.122.91.sslip.io"}].Exposure != "internal" ||
			got[key{"proxy", "admin.10.0.122.91.sslip.io"}].Exposure != "internal" {
			t.Errorf("doors = %+v, want origin, H's other site and the catalog URL", bs[0].Doors)
		}
		// A catalog URL on a hidden record is judged by its name alone.
		if c, ok := got[key{"catalog", "catalogo.sead.pi.gov.br"}]; !ok || c.Exposure != "not_probed" || c.DNSID != 0 {
			t.Errorf("catalog door = %+v (found %v), want not_probed with no dns_id", c, ok)
		}
		if p := bs[2]; p.RouteID != "3" || p.TargetServiceID != 0 || p.Reason != "target_not_resolved" {
			t.Errorf("hidden service backend = %+v, want target_not_resolved", p)
		}
	})
}
