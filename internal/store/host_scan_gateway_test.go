package store_test

import (
	"context"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

func TestLatestWithWebServer(t *testing.T) {
	bg := context.Background()
	d := openDB(t)
	sga := entidadeID(t, d, "sga")
	grants := store.NewAssetEntidadeRepo(d.SQL)
	mk := func(slug, addr string) int64 {
		t.Helper()
		h := &models.Host{Nickname: slug + "-nick", OficialSlug: slug, Hostname: addr, Situacao: "active"}
		if err := store.NewHostRepo(d.SQL).Create(bg, h); err != nil {
			t.Fatal(err)
		}
		if err := grants.Replace(bg, d.SQL, store.AssetHost, h.ID, models.AssetGrants{CreatorEntidadeID: &sga}); err != nil {
			t.Fatal(err)
		}
		return h.ID
	}
	scan := func(host int64, data, at string) {
		t.Helper()
		if _, err := d.SQL.Exec(`INSERT INTO host_scans (host_id, data, scanned_at) VALUES ($1, $2, $3)`, host, data, at); err != nil {
			t.Fatal(err)
		}
	}
	a, b, c := mk("gw-a", "10.0.0.1"), mk("gw-b", "10.0.0.2"), mk("gw-c", "10.0.0.3")
	scan(a, `{"web_servers":[{"kind":"nginx"},{"kind":"apisix"}]}`, "2026-01-02")
	scan(b, `{"web_servers":[{"kind":"apisix"}]}`, "2026-01-01")
	scan(b, `{"web_servers":[{"kind":"nginx"}]}`, "2026-01-02")
	scan(c, `{"web_servers":[{"kind":"apisix"}]}`, "2026-01-02")
	if _, err := d.SQL.Exec(`UPDATE hosts SET deleted_at = NOW() WHERE id = $1`, c); err != nil {
		t.Fatal(err)
	}

	repo := store.NewHostScanRepo(d.SQL)
	sys := store.WithSystemScope(bg)
	got, err := repo.LatestWithWebServer(sys, "apisix")
	if err != nil || len(got) != 1 {
		t.Fatalf("apisix = %+v, %v; want only host A", got, err)
	}
	g := got[0]
	if g.HostID != a || g.HostSlug != "gw-a" || g.HostName != "gw-a-nick" || g.Address != "10.0.0.1" || g.ScanID == 0 || g.ScannedAt.IsZero() || g.Data == "" {
		t.Fatalf("row = %+v", g)
	}
	if got, err := repo.LatestWithWebServer(sys, "traefik"); err != nil || len(got) != 0 {
		t.Fatalf("traefik = %+v, %v; want none", got, err)
	}
	if got, err := repo.LatestWithWebServer(store.WithScope(bg, store.Scope{EntidadeIDs: []int64{sga}}), "apisix"); err != nil || len(got) != 1 {
		t.Fatalf("scoped in = %+v, %v; want host A", got, err)
	}
	if got, err := repo.LatestWithWebServer(store.WithScope(bg, store.Scope{EntidadeIDs: []int64{}}), "apisix"); err != nil || len(got) != 0 {
		t.Fatalf("scoped out = %+v, %v; want none", got, err)
	}
}
