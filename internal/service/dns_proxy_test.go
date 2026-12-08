package service_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// A record's proxy is "sslip.io" for an sslip.io name, else the alias of an
// internal target, else of an external one, else "outros" when it has a
// target, "" when it has none — and the list filters by it.
func TestDNSService_ProxyFromAliases(t *testing.T) {
	bg := context.Background()
	svc, d := newDNSService(t)

	// domain, internal (obs_target), external (ext_target), wanted proxy
	rows := [][4]string{
		{"old.pi.gov.br", "10.0.122.94", "200.23.153.234", "Antigo"},
		{"new-inside.pi.gov.br", "10.0.100.58", "", "Novo"},
		// Both views name a proxy: the inside answer wins.
		{"moved.pi.gov.br", "10.0.100.58", "200.23.153.234", "Novo"},
		// One of several addresses is enough; CNAME targets match any case.
		{"multi.pi.gov.br", "10.0.122.74, 10.0.100.58", "", "Novo"},
		{"aws.pi.gov.br", "LB-1.elb.amazonaws.com", "", "AWS"},
		{"elsewhere.pi.gov.br", "10.0.122.78", "200.23.153.236", models.ProxyOther},
		{"dead.pi.gov.br", "", "", ""},
		// An sslip.io name reaches the address it spells, no proxy in front:
		// its own group, even on an aliased address or with no target yet.
		{"api.10.0.100.58.sslip.io", "10.0.100.58", "", models.ProxySslip},
		{"x.10.0.0.1.sslip.io:3000", "", "", models.ProxySslip},
	}
	for _, r := range rows {
		if _, err := d.SQL.Exec(`INSERT INTO dns_records (domain, obs_target, ext_target) VALUES (?, ?, ?)`, r[0], r[1], r[2]); err != nil {
			t.Fatalf("seed %s: %v", r[0], err)
		}
	}
	saved, err := svc.SetProxyAliases(bg, []models.DNSProxyAlias{
		{Target: " 200.23.153.234 ", Alias: "Antigo"},
		{Target: "200.23.153.160", Alias: "Novo"},
		{Target: "10.0.100.58", Alias: "Novo"},
		{Target: "lb-1.ELB.amazonaws.com", Alias: " AWS "},
	})
	if err != nil {
		t.Fatalf("SetProxyAliases: %v", err)
	}
	want := []models.DNSProxyAlias{
		{Target: "lb-1.elb.amazonaws.com", Alias: "AWS"},
		{Target: "200.23.153.234", Alias: "Antigo"},
		{Target: "10.0.100.58", Alias: "Novo"},
		{Target: "200.23.153.160", Alias: "Novo"},
	}
	if !reflect.DeepEqual(saved, want) {
		t.Fatalf("saved aliases = %+v; want trimmed, lowercase targets %+v", saved, want)
	}

	list, err := svc.List(bg, models.DNSFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	got := map[string]string{}
	for _, it := range list {
		got[it.Domain] = it.Proxy
	}
	for _, r := range rows {
		if got[r[0]] != r[3] {
			t.Errorf("%s (internal %q, external %q): proxy = %q; want %q", r[0], r[1], r[2], got[r[0]], r[3])
		}
	}

	for filter, n := range map[string]int{"Antigo": 1, "Novo": 3, "AWS": 1, models.ProxyOther: 1, models.ProxySslip: 2, "none": 1, "": len(rows)} {
		f := models.DNSFilter{Proxy: filter}
		list, err := svc.List(bg, f)
		count, cErr := svc.Count(bg, f)
		if err != nil || cErr != nil || len(list) != n || count != n {
			t.Errorf("filter proxy=%q: %d rows, count %d (%v, %v); want %d", filter, len(list), count, err, cErr, n)
		}
	}

	// A bad list changes nothing.
	for name, bad := range map[string][]models.DNSProxyAlias{
		"blank alias":    {{Target: "1.1.1.1", Alias: " "}},
		"blank target":   {{Target: "", Alias: "x"}},
		"reserved alias": {{Target: "1.1.1.1", Alias: "Outros"}},
		"reserved none":  {{Target: "1.1.1.1", Alias: "none"}},
		"reserved sslip": {{Target: "1.1.1.1", Alias: "SSLIP.io"}},
		"twice":          {{Target: "1.1.1.1", Alias: "a"}, {Target: "1.1.1.1 ", Alias: "b"}},
		"two addresses":  {{Target: "1.1.1.1, 2.2.2.2", Alias: "a"}},
	} {
		if _, err := svc.SetProxyAliases(bg, bad); !errors.Is(err, service.ErrDNSProxyInput) {
			t.Errorf("%s: err = %v; want ErrDNSProxyInput", name, err)
		}
	}
	if after, _ := svc.ProxyAliases(bg); !reflect.DeepEqual(after, want) {
		t.Errorf("aliases after refused saves = %+v; want them unchanged", after)
	}
}

// The external scan writes by domain, only on records the caller can see, and
// refuses the whole payload on one bad target.
func TestDNSService_RecordExternalScan(t *testing.T) {
	bg := context.Background()
	svc, d := newDNSService(t)
	var sga, sgp, mine, theirs int64
	for slug, id := range map[string]*int64{"sga": &sga, "sgp": &sgp} {
		if err := d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = ?`, slug).Scan(id); err != nil {
			t.Fatalf("entidade %s: %v", slug, err)
		}
	}
	grants := store.NewAssetEntidadeRepo(d.SQL)
	for domain, to := range map[string]struct {
		id  *int64
		ent int64
	}{"Mine.pi.gov.br": {&mine, sga}, "theirs.pi.gov.br": {&theirs, sgp}} {
		if err := d.SQL.QueryRow(`INSERT INTO dns_records (domain) VALUES (?) RETURNING id`, domain).Scan(to.id); err != nil {
			t.Fatalf("seed %s: %v", domain, err)
		}
		if err := grants.Replace(bg, d.SQL, store.AssetDNS, *to.id, models.AssetGrants{CreatorEntidadeID: &to.ent}); err != nil {
			t.Fatalf("grant %s: %v", domain, err)
		}
	}
	asSGA := store.WithScope(bg, store.Scope{EntidadeIDs: []int64{sga}})

	sum, err := svc.RecordExternalScan(asSGA, []service.ExternalScanItem{
		{Domain: "mine.pi.gov.br", Target: "200.23.153.160"},
		{Domain: "theirs.pi.gov.br", Target: "200.23.153.234"},
		{Domain: "nowhere.pi.gov.br", Target: ""},
	})
	if err != nil {
		t.Fatalf("RecordExternalScan: %v", err)
	}
	if sum.Updated != 1 || !reflect.DeepEqual(sum.Unknown, []string{"theirs.pi.gov.br", "nowhere.pi.gov.br"}) {
		t.Fatalf("summary = %+v; want 1 updated and the invisible + missing domains unknown", sum)
	}
	recMine, _ := svc.Get(bg, mine)
	recTheirs, _ := svc.Get(bg, theirs)
	if r := recMine.Record; r.ExtTarget != "200.23.153.160" || r.ExtObservedAt == nil || r.Proxy != models.ProxyOther {
		t.Errorf("mine = target %q, at %v, proxy %q; want it recorded, proxy outros", r.ExtTarget, r.ExtObservedAt, r.Proxy)
	}
	if r := recTheirs.Record; r.ExtTarget != "" || r.ExtObservedAt != nil {
		t.Errorf("theirs = target %q, at %v; an invisible record must stay untouched", r.ExtTarget, r.ExtObservedAt)
	}

	// An empty answer is a result too: scanned, not public.
	if _, err := svc.RecordExternalScan(bg, []service.ExternalScanItem{{Domain: "mine.pi.gov.br", Target: ""}}); err != nil {
		t.Fatalf("empty target: %v", err)
	}
	if r, _ := svc.Get(bg, mine); r.Record.ExtTarget != "" || r.Record.ExtObservedAt == nil || r.Record.Proxy != "" {
		t.Errorf("after empty answer: target %q, at %v, proxy %q; want cleared but scanned", r.Record.ExtTarget, r.Record.ExtObservedAt, r.Record.Proxy)
	}

	_, err = svc.RecordExternalScan(bg, []service.ExternalScanItem{
		{Domain: "mine.pi.gov.br", Target: "1.2.3.4"},
		{Domain: "theirs.pi.gov.br", Target: "<script>"},
	})
	if !errors.Is(err, service.ErrDNSProxyInput) {
		t.Fatalf("bad target: err = %v; want ErrDNSProxyInput", err)
	}
	if r, _ := svc.Get(bg, mine); r.Record.ExtTarget != "" {
		t.Errorf("a refused payload wrote %q", r.Record.ExtTarget)
	}
}

// The VPN guard of `sshcm dns-external-scan`: a private answer gives the
// internal view away, except on names that spell the address themselves.
func TestInternalAnswers(t *testing.T) {
	got := service.InternalAnswers([]service.ExternalScanItem{
		{Domain: "public.pi.gov.br", Target: "200.23.153.234"},
		{Domain: "cname.pi.gov.br", Target: "lb-1.elb.amazonaws.com"},
		{Domain: "dead.pi.gov.br", Target: ""},
		{Domain: "inside.pi.gov.br", Target: "10.0.122.91"},
		{Domain: "mixed.pi.gov.br", Target: "138.122.61.138, 192.168.0.4"},
		{Domain: "app.10.0.122.91.sslip.io", Target: "10.0.122.91"},
		{Domain: "app-10-0-122-91.nip.io", Target: "10.0.122.91"},
	})
	if want := []string{"inside.pi.gov.br", "mixed.pi.gov.br"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("InternalAnswers = %v; want %v", got, want)
	}
}

// A lookup that fails for the connection's sake is not an answer: the name is
// reported, never recorded as "not public". IP literals are skipped.
func TestExternalTargets_LookupErrorIsNotAnAnswer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // every lookup fails, none with "no such host"
	var seen []string
	items, unresolved := service.ExternalTargets(ctx, []string{"portal.pi.gov.br", "10.0.0.1"}, "", func(domain, _ string, ok bool) {
		seen = append(seen, fmt.Sprintf("%s %v", domain, ok))
	})
	if !reflect.DeepEqual(seen, []string{"portal.pi.gov.br false"}) {
		t.Fatalf("onDone saw %v; want one call for the looked-up name", seen)
	}
	if len(items) != 0 || !reflect.DeepEqual(unresolved, []string{"portal.pi.gov.br"}) {
		t.Fatalf("items = %+v, unresolved = %v; want no item and the name unresolved", items, unresolved)
	}
}
