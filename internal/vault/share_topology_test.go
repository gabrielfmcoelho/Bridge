package vault_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// topologyFixture gives the fixture's project (ETIPI creates, NTGD answers
// for) one service on two hosts: NTGD's and one only ETIPI sees. bob, who
// owns the links, is an editor on NTGD.
func topologyFixture(t *testing.T) (f *exchangeFixture, hostNTGD, hostETIPI string) {
	t.Helper()
	f = newExchangeFixture(t)
	ctx := context.Background()
	id := func(q string, args ...any) (n int64) {
		t.Helper()
		if err := f.d.SQL.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	grant := func(a store.AssetType, asset int64, g models.AssetGrants) {
		t.Helper()
		if err := store.NewAssetEntidadeRepo(f.d.SQL).Replace(ctx, f.d.SQL, a, asset, g); err != nil {
			t.Fatalf("grant: %v", err)
		}
	}
	svc := id(`INSERT INTO services (nickname, project_id, container_name) VALUES ('gestor-api', ?, 'gestor-api-abc123') RETURNING id`, f.project)
	hn := id(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('vm-ntgd', 'VM-NTGD-01', '10.0.0.5') RETURNING id`)
	he := id(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('vm-etipi', 'VM-ETIPI-01', '10.0.0.6') RETURNING id`)
	grant(store.AssetService, svc, models.AssetGrants{CreatorEntidadeID: &f.etipi, ResponsibleEntidadeIDs: []int64{f.ntgd}})
	grant(store.AssetHost, hn, models.AssetGrants{CreatorEntidadeID: &f.ntgd})
	grant(store.AssetHost, he, models.AssetGrants{CreatorEntidadeID: &f.etipi})
	for _, h := range []int64{hn, he} {
		if _, err := f.d.SQL.Exec(`INSERT INTO service_host_links (service_id, host_id) VALUES (?, ?)`, svc, h); err != nil {
			t.Fatalf("link: %v", err)
		}
	}
	if _, err := f.d.SQL.Exec(`UPDATE users SET role = 'editor' WHERE id = ?`, f.bob.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.SQL.Exec(`DELETE FROM user_entidades WHERE user_id = ?`, f.bob.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.SQL.Exec(`INSERT INTO user_entidades (user_id, entidade_id, is_primary) VALUES (?, ?, TRUE)`, f.bob.UserID, f.ntgd); err != nil {
		t.Fatal(err)
	}
	return f, "vm-ntgd", "vm-etipi"
}

func topologyLabels(ts []vault.BundleTopology) string {
	var out []string
	for _, tp := range ts {
		for _, n := range tp.Nodes {
			out = append(out, n.Type+":"+n.Label)
		}
	}
	sort.Strings(out)
	return strings.Join(out, " | ")
}

// A guest gets the project's topology as the link's owner sees it — never
// the hosts of another entidade on a shared project — and only names, kinds
// and relations: an address goes along only when the owner asked.
func TestTopology_GuestSeesWhatTheOwnerSees(t *testing.T) {
	f, _, hostETIPI := topologyFixture(t)
	ctx := as(f.ntgd)
	item := func(addresses bool) []vault.BundleItemInput {
		return []vault.BundleItemInput{{Type: vault.BundleItemTopology, RefID: f.project, Topology: &vault.TopologySelector{Addresses: addresses}}}
	}
	tok, view, err := f.repo.CreateBundle(ctx, f.bob, item(false), vault.CreateBundleOpts{TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	redeem := func() []vault.BundleTopology {
		t.Helper()
		p, err := f.repo.RedeemBundle(context.Background(), tok, "", vault.RedeemMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return p.Topologies
	}

	got := redeem()
	if want := "host:vm-ntgd | project:Gestor | service:gestor-api"; topologyLabels(got) != want {
		t.Fatalf("guest sees %q, want %q (never %s: the owner can't see it)", topologyLabels(got), want, hostETIPI)
	}
	// service → project, service → host, and the derived host → project.
	if got[0].Project != "Gestor" || got[0].ProjectID != f.project || len(got[0].Edges) != 3 {
		t.Errorf("topology = project %q (%d), %d edges; want Gestor and 3 edges", got[0].Project, got[0].ProjectID, len(got[0].Edges))
	}
	for _, n := range got[0].Nodes {
		for _, leak := range []string{"hostname", "slug", "container_name", "project_id", "hospedagem"} {
			if _, ok := n.Data[leak]; ok {
				t.Errorf("%s carries %q: only names, kinds and relations leave", n.ID, leak)
			}
		}
	}

	// The owner's preview is the same read.
	prev, err := f.repo.ProjectTopology(ctx, f.bob, f.project, vault.TopologySelector{})
	if err != nil || topologyLabels([]vault.BundleTopology{*prev}) != topologyLabels(got) {
		t.Errorf("preview = %v, %v; want what the guest gets", prev, err)
	}

	// Addresses on: the host's address, still nothing else.
	if _, err := f.repo.UpdateBundleItems(ctx, f.bob, view.ID, item(true)); err != nil {
		t.Fatal(err)
	}
	for _, n := range redeem()[0].Nodes {
		if n.Type == "host" && (n.Data["hostname"] != "10.0.0.5" || len(n.Data) != 1) {
			t.Errorf("host data with addresses = %v, want only the address", n.Data)
		}
	}
	// Resent bare (a client that doesn't know the option): it stays on.
	if _, err := f.repo.UpdateBundleItems(ctx, f.bob, view.ID, []vault.BundleItemInput{{Type: vault.BundleItemTopology, RefID: f.project}}); err != nil {
		t.Fatal(err)
	}
	for _, n := range redeem()[0].Nodes {
		if n.Type == "host" && n.Data["hostname"] != "10.0.0.5" {
			t.Errorf("after a bare resend the address is gone: %v", n.Data)
		}
	}

	// The owner leaves the entidade: the link shows the project no more.
	if _, err := f.d.SQL.Exec(`DELETE FROM user_entidades WHERE user_id = ?`, f.bob.UserID); err != nil {
		t.Fatal(err)
	}
	if left := redeem(); len(left) != 0 {
		t.Errorf("an owner with no reach still shows %q", topologyLabels(left))
	}
}

// Who may put a project's topology in a link: whoever sees the project, and
// once per link.
func TestTopology_WhoMayShareIt(t *testing.T) {
	f, _, _ := topologyFixture(t)
	item := []vault.BundleItemInput{{Type: vault.BundleItemTopology, RefID: f.project}}
	elsewhere := as(f.seadpi)
	if _, _, err := f.repo.CreateBundle(elsewhere, f.bob, item, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleItemNotFound) {
		t.Errorf("a project the caller can't see: %v", err)
	}
	if _, err := f.repo.ProjectTopology(elsewhere, f.bob, f.project, vault.TopologySelector{}); !errors.Is(err, vault.ErrBundleProjectNotFound) {
		t.Errorf("preview of a project the caller can't see: %v", err)
	}
	twice := append(item, vault.BundleItemInput{Type: vault.BundleItemTopology, RefID: f.project, Topology: &vault.TopologySelector{Addresses: true}})
	if _, _, err := f.repo.CreateBundle(as(f.ntgd), f.bob, twice, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleInvalidItem) {
		t.Errorf("two topologies of one project in a link: %v", err)
	}
	// Next to the same project's backlog is fine: they are different items.
	both := append(item, vault.BundleItemInput{Type: vault.BundleItemIssues, RefID: f.project})
	_, view, err := f.repo.CreateBundle(as(f.ntgd), f.bob, both, vault.CreateBundleOpts{})
	if err != nil || len(view.Items) != 2 || view.Items[0].Label != "Gestor" {
		t.Errorf("topology and backlog together: view = %+v, err = %v", view, err)
	}
}
