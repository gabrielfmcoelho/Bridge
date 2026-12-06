package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/signoz"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

func TestLoadTraffic(t *testing.T) {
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
	gw, backend, bare, caller := mk("gw", "10.0.122.89"), mk("backend", "10.0.122.91"), mk("bare", "10.0.122.92"), mk("caller", "10.0.122.25")
	scans := store.NewHostScanRepo(d.SQL)
	if err := scans.Create(ctx, gw.ID, `{"web_servers":[{"kind":"apisix","apisix":{"route_list":[
		{"id":"1","name":"a","uris":["/a"],"hosts":["gateway.sead.pi.gov.br"],"mode":"token"},
		{"id":"2","name":"b","uris":["/b"],"hosts":["gateway.sead.pi.gov.br"],"mode":"token"}]}}]}`); err != nil {
		t.Fatal(err)
	}
	if err := scans.Create(ctx, backend.ID, `{"web_servers":[{"kind":"traefik"}]}`); err != nil {
		t.Fatal(err)
	}
	svcs, dns := store.NewServiceRepo(d.SQL), store.NewDNSRepo(d.SQL)
	mkSvc := func(name, domain string) *models.Service {
		s := &models.Service{Nickname: name}
		if err := svcs.Create(ctx, s); err != nil {
			t.Fatal(err)
		}
		r := &models.DNSRecord{Domain: domain, Situacao: "active"}
		if err := dns.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		if err := svcs.SetDNSLinks(ctx, s.ID, []int64{r.ID}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	sa, sb := mkSvc("a-api", "A.sead.pi.gov.br"), mkSvc("b-api", "b.sead.pi.gov.br")
	route := func(path string, host int64, s *models.Service) store.WebRoute {
		return store.WebRoute{ProxyHostID: gw.ID, ServerName: "gateway.sead.pi.gov.br", Path: path, Target: "x:80", TargetAddr: "x", TargetPort: 80, TargetHostID: host, TargetServiceID: s.ID}
	}
	if err := store.NewWebRouteRepo(d.SQL).ReplaceForHost(ctx, gw.ID, nil, []store.WebRoute{route("/a", backend.ID, sa), route("/b", bare.ID, sb)}); err != nil {
		t.Fatal(err)
	}

	var asked []string
	ch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "AS peer") {
			asked = append(asked, r.URL.Query().Get("param_domains"))
			io.WriteString(w, `{"data":[
				{"peer":"10.0.122.89","caller":"200.1.1.1","count":40,"ms":1700000000000,"paths":["/a"]},
				{"peer":"10.0.122.25","caller":"10.0.122.25","count":3,"ms":1700000005000,"paths":["/x","/y"]},
				{"peer":"10.0.122.77","caller":"10.0.122.77","count":1,"ms":1700000001000,"paths":[]}]}`)
		}
	}))
	defer ch.Close()

	gws, _, err := LoadGateways(ctx, d.SQL)
	if err != nil {
		t.Fatal(err)
	}
	bs, err := LoadTraffic(ctx, d.SQL, signoz.NewClient(ch.URL, "u", "p"), gws, "24h")
	if err != nil || len(bs) != 2 {
		t.Fatalf("traffic = %+v err = %v", bs, err)
	}
	a, b := bs[0], bs[1]
	if a.RouteID != "1" || a.TargetServiceID != sa.ID || !a.Observed || a.ViaGateway != 40 || a.Direct != 4 || len(a.Callers) != 2 {
		t.Fatalf("a = %+v", a)
	}
	if len(a.Domains) != 1 || a.Domains[0] != "a.sead.pi.gov.br" || len(asked) != 1 || asked[0] != "a.sead.pi.gov.br" {
		t.Errorf("domains = %v asked = %v", a.Domains, asked)
	}
	c0, c1 := a.Callers[0], a.Callers[1]
	if c0.Addr != "10.0.122.25" || c0.Count != 3 || c0.HostID != caller.ID || c0.HostSlug != "caller" || len(c0.Paths) != 2 {
		t.Errorf("resolved caller = %+v", c0)
	}
	if c1.Addr != "10.0.122.77" || c1.HostID != 0 || c1.Paths == nil {
		t.Errorf("unknown caller = %+v", c1)
	}
	if b.Observed || b.Direct != 0 || b.ViaGateway != 0 || b.Callers == nil || b.Domains == nil {
		t.Errorf("host without traefik scan = %+v, want not observed, empty non-nil slices", b)
	}
}
