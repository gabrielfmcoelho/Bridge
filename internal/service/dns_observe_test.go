package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// Rows from the ETIPI inventory of 25/09/2026 (HTTP, HTTPS → its "Status").
func TestObsStatus(t *testing.T) {
	for _, c := range []struct {
		http, https int
		want        string
	}{
		{302, 404, "online"},     // agentes.sead
		{301, 500, "online"},     // api.painel.sead
		{502, 302, "online"},     // deploy.sead
		{404, 503, "no_content"}, // api.agentes.sead
		{503, 0, "error"},        // dashboards.inteligencia.sead
		{502, 502, "error"},      // dev.admin.cellguard
		{0, 0, "offline"},        // biruta.sead
	} {
		if got := obsStatus(c.http, c.https); got != c.want {
			t.Errorf("obsStatus(%d, %d) = %q, want %q", c.http, c.https, got, c.want)
		}
	}
}

// leavesHost: only a redirect to another host counts. http → https on the
// same name, a path, and a different port of the same host all stay.
func TestLeavesHost(t *testing.T) {
	for _, c := range []struct{ from, location, want string }{
		{"https://agespisa.pi.gov.br/", "https://agespisa.com.br/", "agespisa.com.br"},
		{"https://a.pi.gov.br/", "https://www.a.pi.gov.br/x?y=1", "www.a.pi.gov.br"},
		{"http://a.pi.gov.br/", "//cdn.example/", "cdn.example"},
		{"http://a.pi.gov.br/", "https://a.pi.gov.br/", ""},
		{"https://a.pi.gov.br/", "https://A.PI.GOV.BR:8443/", ""},
		{"https://a.pi.gov.br/", "/login", ""},
		{"https://a.pi.gov.br/", "", ""},
		{"https://a.pi.gov.br/", "mailto:x@example.com", ""},
		{"https://a.pi.gov.br/", "http://[::1", ""},
	} {
		got := ""
		if to := leavesHost(c.from, c.location); to != nil {
			got = to.Hostname()
		}
		if got != c.want {
			t.Errorf("leavesHost(%q, %q) = %q, want %q", c.from, c.location, got, c.want)
		}
	}
}

// A name can end in a browser warning with nothing wrong of its own: it
// redirects to another host whose certificate doesn't verify. The probe
// follows that one hop, keeps where it leads (no query: it may carry a
// token) and what is wrong there.
func TestProbeObservationFollowsRedirect(t *testing.T) {
	ctx := context.Background()
	// Its certificate is for 127.0.0.1 and example.com, from an unknown CA.
	dest := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer dest.Close()
	_, port, _ := net.SplitHostPort(dest.Listener.Addr().String())
	location := ""
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if location == "" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, location, http.StatusMovedPermanently)
	}))
	defer src.Close()
	domain := strings.TrimPrefix(src.URL, "http://")

	location = "https://localhost:" + port + "/entrar?token=segredo#topo"
	o := probeObservation(ctx, domain, time.Now())
	if o.ObsHTTPStatus != http.StatusMovedPermanently || o.ObsRedirect != "https://localhost:"+port+"/entrar" {
		t.Fatalf("status %d, redirect %q; want 301 to the destination without its query", o.ObsHTTPStatus, o.ObsRedirect)
	}
	if o.ObsRedirectError == "" {
		t.Error("the destination's certificate doesn't verify: an error was expected")
	}

	// A destination that is not https has no certificate to judge.
	location = "http://localhost:" + port + "/"
	if o := probeObservation(ctx, domain, time.Now()); o.ObsRedirect == "" || o.ObsRedirectError != "" {
		t.Errorf("plain http destination: redirect %q, error %q", o.ObsRedirect, o.ObsRedirectError)
	}
	// Staying on the host is no redirect to record; neither is no redirect.
	for _, stay := range []string{"/outra", ""} {
		location = stay
		if o := probeObservation(ctx, domain, time.Now()); o.ObsRedirect != "" || o.ObsRedirectError != "" {
			t.Errorf("location %q: redirect %q, error %q; want none", stay, o.ObsRedirect, o.ObsRedirectError)
		}
	}
}

// A redirect's destination enters the inventory only when it lands on one of
// our hosts: it takes that host's entidades and links to it. A destination
// elsewhere, one already listed and one in the trash are left alone.
func TestInventoryRedirect(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	svc := NewDNSService(d.SQL)
	host := &models.Host{Nickname: "sites", OficialSlug: "sites", Hostname: "10.0.122.73", Situacao: "active"}
	if err := store.NewHostRepo(d.SQL).Create(ctx, host); err != nil {
		t.Fatal(err)
	}
	var sga int64
	if err := d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'sga'`).Scan(&sga); err != nil {
		t.Fatal(err)
	}
	if err := store.NewAssetEntidadeRepo(d.SQL).Replace(ctx, d.SQL, store.AssetHost, host.ID, models.AssetGrants{CreatorEntidadeID: &sga}); err != nil {
		t.Fatal(err)
	}
	addrs := map[string][]string{"agespisa.com.br": {"10.0.122.73"}, "sso.acesso.gov.br": {"161.148.1.1"}, "antigo.com.br": {"10.0.122.73"}}
	old := lookupRedirect
	lookupRedirect = func(_ context.Context, name string) ([]string, error) { return addrs[name], nil }
	t.Cleanup(func() { lookupRedirect = old })
	to := func(url string) models.DNSObservation { return models.DNSObservation{ObsRedirect: url} }

	created, err := svc.inventoryRedirect(ctx, "agespisa.pi.gov.br", to("https://agespisa.com.br/"))
	if err != nil || !created {
		t.Fatalf("a destination on our host: created=%v err=%v", created, err)
	}
	id, found, _, _ := svc.dns.IDByDomain(ctx, "agespisa.com.br")
	rec, _ := svc.dns.Get(store.WithScope(ctx, store.Scope{EntidadeIDs: []int64{sga}}), id)
	hosts, _ := svc.dns.HostIDs(ctx, id)
	if !found || rec == nil || !rec.HasHTTPS || !strings.Contains(rec.Observacoes, "agespisa.pi.gov.br") || len(hosts) != 1 || hosts[0] != host.ID {
		t.Fatalf("record = %+v, hosts %v; want it https, visible to the host's entidade and linked to the host", rec, hosts)
	}
	if again, _ := svc.inventoryRedirect(ctx, "agespisa.pi.gov.br", to("https://agespisa.com.br/")); again {
		t.Error("a name already in the inventory was created again")
	}
	if ext, _ := svc.inventoryRedirect(ctx, "a.pi.gov.br", to("https://sso.acesso.gov.br/login")); ext {
		t.Error("a destination that is not on our hosts must not be listed")
	}
	if _, err := d.SQL.Exec(`INSERT INTO dns_records (domain, deleted_at) VALUES ('antigo.com.br', NOW())`); err != nil {
		t.Fatal(err)
	}
	if trashed, _ := svc.inventoryRedirect(ctx, "a.pi.gov.br", to("https://antigo.com.br/")); trashed {
		t.Error("a trashed name must not come back")
	}
	if none, _ := svc.inventoryRedirect(ctx, "a.pi.gov.br", to("")); none {
		t.Error("no redirect, nothing to create")
	}
}

func TestSpelledIP(t *testing.T) {
	for name, want := range map[string]string{
		"7.gestor.10.0.122.83.sslip.io":    "10.0.122.83",
		"10.0.122.91.sslip.io":             "10.0.122.91",
		"app-10-0-122-91.sslip.io":         "10.0.122.91",
		"10-0-122-91.sslip.io":             "10.0.122.91",
		"API.10.0.122.91.SSLIP.IO.":        "10.0.122.91",
		"semana.10.0.122.74.sslip.io:8080": "10.0.122.74",
		"999.1.2.3.sslip.io":               "",
		"abc.sslip.io":                     "",
		"sslip.io":                         "",
		"x.10.0.0.1.sslip.io.evil.com":     "",
		"gestor.pi.gov.br":                 "",
		"10.0.122.89":                      "",
	} {
		if got := SpelledIP(name); got != want {
			t.Errorf("SpelledIP(%q) = %q, want %q", name, got, want)
		}
	}
}

// An sslip.io name spells its address, so the probe takes it from the name
// and dials it: no DNS question for a filtering resolver to answer with its
// block page (the FortiGate answers 208.91.112.55 for sslip.io).
func TestProbeObservationSpelledAddress(t *testing.T) {
	old := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no DNS in this test")
	}}
	defer func() { net.DefaultResolver = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())

	o := probeObservation(context.Background(), "app.127.0.0.1.sslip.io:"+port, time.Now())
	if o.ObsRecordType != "A" || o.ObsTarget != "127.0.0.1" || o.ObsHTTPStatus != http.StatusOK || o.ObsStatus != "online" {
		t.Fatalf("observation = type %q target %q http %d status %q; want A 127.0.0.1 200 online",
			o.ObsRecordType, o.ObsTarget, o.ObsHTTPStatus, o.ObsStatus)
	}
	if c := probeCert(context.Background(), "app.127.0.0.1.sslip.io:"+port, time.Now()); strings.Contains(c.CertError, "no DNS") {
		t.Errorf("cert probe looked the name up: %s", c.CertError)
	}
}
