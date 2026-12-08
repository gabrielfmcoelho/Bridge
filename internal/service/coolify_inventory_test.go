package service_test

import (
	"context"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/coolify"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

func TestCoolifyInventorySync(t *testing.T) {
	ctx := context.Background()
	dnsSvc, d := newDNSService(t)
	const (
		appUUID   = "a1rwyyxk4rby396m4ooq4ubu"
		stackUUID = "kefmb9um8tyct5itlwaml1tp"
		ghostUUID = "zwkg80s48g4gogko44o8gg4g"
	)
	var host, manualProject, mappedProject, envProject int64
	if err := d.SQL.QueryRow(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('h','h','10.0.0.91') RETURNING id`).Scan(&host); err != nil {
		t.Fatal(err)
	}
	for name, dst := range map[string]*int64{"Manual": &manualProject, "Mapped": &mappedProject, "Env": &envProject} {
		if err := d.SQL.QueryRow(`INSERT INTO projects (name) VALUES (?) RETURNING id`, name).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	projects := store.NewProjectRepo(d.SQL)
	// Project-wide mapping for "Gestor", overridden for its "homologa" env.
	if err := projects.SetCoolifyLinks(ctx, mappedProject, []models.ProjectCoolifyLink{{CoolifyProject: "Gestor"}}); err != nil {
		t.Fatal(err)
	}
	if err := projects.SetCoolifyLinks(ctx, envProject, []models.ProjectCoolifyLink{{CoolifyProject: "Gestor", CoolifyEnvironment: "homologa"}}); err != nil {
		t.Fatal(err)
	}

	// The scan found the app container and one stack member; the member already
	// has a project chosen by hand.
	repo := store.NewServiceRepo(d.SQL)
	if err := repo.ReconcileDiscovered(ctx, host, store.DiscoveredInventory{ContainersKnown: true, Containers: []sshtest.ContainerInfo{
		{ID: "c1", Name: appUUID + "-111111111111", Image: "api:latest"},
		{ID: "c2", Name: "apisix-" + stackUUID, Image: "apache/apisix"},
	}}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	rows, _ := d.SQL.Query(`SELECT id, discovery_key FROM services`)
	for rows.Next() {
		var id int64
		var k string
		rows.Scan(&id, &k)
		ids[k] = id
	}
	rows.Close()
	if _, err := d.SQL.Exec(`UPDATE services SET project_id = ? WHERE id = ?`, manualProject, ids["apisix-"+stackUUID]); err != nil {
		t.Fatal(err)
	}
	// An API reached through the gateway (base_url) and at the app's own domain
	// (extra url), not linked to anything yet.
	var apiID, userID int64
	if err := d.SQL.QueryRow(`SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&userID); err != nil {
		if err := d.SQL.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES ('t', 'x', 'admin') RETURNING id`).Scan(&userID); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.SQL.QueryRow(`INSERT INTO api_catalog (scope, name, source_type, spec_json, owner_user_id, created_by, base_url)
		VALUES ('avulso', 'Bridge', 'url', '{}', ?, ?, 'https://gw.x/bridge') RETURNING id`, userID, userID).Scan(&apiID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SQL.Exec(`INSERT INTO api_catalog_urls (api_id, label, url) VALUES (?, 'Origem', 'https://bridge.x/api')`, apiID); err != nil {
		t.Fatal(err)
	}

	srv := coolify.ServerRef{UUID: "srv-91", IP: "10.0.0.91"}
	resources := []coolify.Resource{
		{UUID: appUUID, Type: "application", Name: "Bridge - API", Project: "Gestor", Environment: "homologa",
			GitRepository: "https://h/r.git", GitBranch: "main", Server: srv, FQDNs: []string{"https://bridge.x"}},
		{UUID: stackUUID, Type: "service", Name: "gateway", Project: "Gestor", Environment: "production", Server: srv,
			Members: []string{"apisix-" + stackUUID}},
		{UUID: ghostUUID, Type: "database", Name: "Old DB", Project: "Gestor", Environment: "production", Server: srv},
		{UUID: "nohostnohostnohostnohos1", Type: "application", Name: "Elsewhere", Server: coolify.ServerRef{UUID: "x", IP: "1.1.1.1"}},
	}
	inv := service.NewCoolifyInventoryService(d.SQL)
	sum, err := inv.Sync(ctx, resources)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Matched != 2 || sum.Created != 1 || sum.HostsUUIDFilled != 1 || len(sum.Unmatched) != 1 || sum.Unmatched[0] != "Elsewhere" {
		t.Fatalf("summary = %+v", sum)
	}
	app, _ := repo.Get(ctx, ids[appUUID])
	if app.CoolifyProject != "Gestor" || app.CoolifyEnvironment != "homologa" || app.CoolifyStack != "Bridge - API" || app.GitBranch != "main" {
		t.Errorf("app fields = %+v", app)
	}
	if app.ProjectID == nil || *app.ProjectID != envProject {
		t.Errorf("app project = %v, want the exact-environment mapping %d", app.ProjectID, envProject)
	}
	member, _ := repo.Get(ctx, ids["apisix-"+stackUUID])
	if member.ProjectID == nil || *member.ProjectID != manualProject || member.CoolifyStack != "gateway" {
		t.Errorf("member = project %v stack %q; manual project must win", member.ProjectID, member.CoolifyStack)
	}
	var ghostProject int64
	if err := d.SQL.QueryRow(`SELECT COALESCE(project_id, 0) FROM services WHERE discovery_key = ? AND source = 'coolify' AND container_status = 'offline'`, ghostUUID).Scan(&ghostProject); err != nil {
		t.Fatalf("placeholder for the unseen database: %v", err)
	}
	if ghostProject != mappedProject {
		t.Errorf("placeholder project = %d, want the project-wide mapping %d", ghostProject, mappedProject)
	}

	// DNS sync after the inventory: each domain links to its resource's service.
	dsum, err := dnsSvc.SyncFromCoolify(ctx, []coolify.DomainRef{
		{Domain: "bridge.x", HTTPS: true, ServerUUID: "srv-91", ResourceUUID: appUUID, Source: "Bridge - API"},
		{Domain: "gw.x", HTTPS: true, ServerUUID: "srv-91", ResourceUUID: stackUUID, Source: "gateway"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if dsum.ServiceLinksAdded != 2 {
		t.Fatalf("dns summary = %+v, want two service links", dsum)
	}
	// Then the API links through its origin's DNS — not the gateway's.
	linked, err := inv.LinkAPIs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if linked != 1 {
		t.Fatalf("LinkAPIs = %d, want 1", linked)
	}
	var apiSvc, apiGw, apiProj int64
	d.SQL.QueryRow(`SELECT COUNT(*) FROM api_service_links WHERE api_id = ? AND service_id = ?`, apiID, ids[appUUID]).Scan(&apiSvc)
	d.SQL.QueryRow(`SELECT COUNT(*) FROM api_service_links WHERE api_id = ? AND service_id = ?`, apiID, ids["apisix-"+stackUUID]).Scan(&apiGw)
	d.SQL.QueryRow(`SELECT COUNT(*) FROM api_project_links WHERE api_id = ? AND project_id = ?`, apiID, envProject).Scan(&apiProj)
	if apiSvc != 1 || apiGw != 0 || apiProj != 1 {
		t.Errorf("api links: origin service=%d gateway=%d project=%d", apiSvc, apiGw, apiProj)
	}
	// Second inventory sync: idempotent.
	sum2, err := inv.Sync(ctx, resources)
	if err != nil {
		t.Fatal(err)
	}
	if sum2.Created != 0 || sum2.Updated != 0 || sum2.ProjectsSet != 0 || sum2.Renamed != 0 {
		t.Fatalf("second sync = %+v, want no changes", sum2)
	}
}

// A scanned container still named after itself (its name holds the Coolify
// uuid) takes its resource's name — a stack's part "<stack> · <member>", a
// database proxy "<db> · proxy" — and a name someone typed is never touched.
func TestCoolifyInventoryNames(t *testing.T) {
	ctx := context.Background()
	_, d := newDNSService(t)
	const (
		appUUID   = "lkc0o8c8ck0woo0cgockwgcw"
		stackUUID = "9ey3c8eeohydnng2ictcjpg0"
		dbUUID    = "ooosck4c0kkcwogkww0oo0sc"
		keptUUID  = "a1rwyyxk4rby396m4ooq4ubu"
	)
	var host int64
	if err := d.SQL.QueryRow(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('h','h','10.0.0.91') RETURNING id`).Scan(&host); err != nil {
		t.Fatal(err)
	}
	repo := store.NewServiceRepo(d.SQL)
	if err := repo.ReconcileDiscovered(ctx, host, store.DiscoveredInventory{ContainersKnown: true, Containers: []sshtest.ContainerInfo{
		{ID: "c1", Name: appUUID + "-145523654321", Image: "api:1"},
		{ID: "c2", Name: "apisix-" + stackUUID + "-20261014T130304", Image: "apache/apisix"},
		{ID: "c3", Name: dbUUID + "-proxy", Image: "nginx"},
		{ID: "c4", Name: keptUUID + "-111111111111", Image: "web:1"},
	}}); err != nil {
		t.Fatal(err)
	}
	byContainer := map[string]int64{}
	rows, _ := d.SQL.Query(`SELECT id, container_name FROM services`)
	for rows.Next() {
		var id int64
		var name string
		rows.Scan(&id, &name)
		byContainer[name] = id
	}
	rows.Close()
	kept := byContainer[keptUUID+"-111111111111"]
	if _, err := d.SQL.Exec(`UPDATE services SET nickname = 'Portal (nome dado à mão)' WHERE id = ?`, kept); err != nil {
		t.Fatal(err)
	}
	srv := coolify.ServerRef{UUID: "srv-91", IP: "10.0.0.91"}
	resources := []coolify.Resource{
		{UUID: appUUID, Type: "application", Name: "Imóveis PI - API", Server: srv},
		{UUID: stackUUID, Type: "service", Name: "Gateway de APIs - APISIX + Keycloak", Server: srv, Members: []string{"apisix-" + stackUUID}},
		{UUID: dbUUID, Type: "database", Name: "Imóveis PI - DB", Server: srv},
		{UUID: keptUUID, Type: "application", Name: "Portal - Front", Server: srv},
	}
	inv := service.NewCoolifyInventoryService(d.SQL)
	sum, err := inv.Sync(ctx, resources)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Renamed != 3 {
		t.Errorf("renamed = %d, want 3", sum.Renamed)
	}
	want := map[string]string{
		appUUID + "-145523654321":                  "Imóveis PI - API",
		"apisix-" + stackUUID + "-20261014T130304": "Gateway de APIs - APISIX + Keycloak · apisix",
		dbUUID + "-proxy":                          "Imóveis PI - DB · proxy",
		keptUUID + "-111111111111":                 "Portal (nome dado à mão)",
	}
	for container, name := range want {
		var got string
		if err := d.SQL.QueryRow(`SELECT nickname FROM services WHERE id = ?`, byContainer[container]).Scan(&got); err != nil || got != name {
			t.Errorf("%s: nickname %q (%v), want %q", container, got, err, name)
		}
	}
	// A later scan keeps the name: nickname is not a scan-owned field.
	if err := repo.ReconcileDiscovered(ctx, host, store.DiscoveredInventory{ContainersKnown: true, Containers: []sshtest.ContainerInfo{
		{ID: "c1", Name: appUUID + "-145523654321", Image: "api:1"},
		{ID: "c2", Name: "apisix-" + stackUUID + "-20261119T150651", Image: "apache/apisix"},
		{ID: "c3", Name: dbUUID + "-proxy", Image: "nginx"},
		{ID: "c4", Name: keptUUID + "-111111111111", Image: "web:1"},
	}}); err != nil {
		t.Fatal(err)
	}
	var gw string
	d.SQL.QueryRow(`SELECT nickname FROM services WHERE id = ?`, byContainer["apisix-"+stackUUID+"-20261014T130304"]).Scan(&gw)
	if gw != "Gateway de APIs - APISIX + Keycloak · apisix" {
		t.Errorf("after a redeploy and rescan the gateway is named %q", gw)
	}
	if again, _ := inv.Sync(ctx, resources); again.Renamed != 0 {
		t.Errorf("second sync renamed %d", again.Renamed)
	}
}

// A pull request's preview container ("<uuid>-pr-7") belongs to its
// application: it gets the app's Coolify fields (no branch: a preview runs the
// MR's), its mapped project and "<app> · PR #7", but stays a row of its own —
// not the app's container, so the app still gets its placeholder and the
// app's own domains never link to it.
func TestCoolifyInventoryPreviews(t *testing.T) {
	ctx := context.Background()
	dnsSvc, d := newDNSService(t)
	const appUUID = "49g6tahejkn8m8khcsoe3ghu"
	var host, project int64
	if err := d.SQL.QueryRow(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('sga02','sga02','10.0.122.83') RETURNING id`).Scan(&host); err != nil {
		t.Fatal(err)
	}
	if err := d.SQL.QueryRow(`INSERT INTO projects (name) VALUES ('Gestor v2') RETURNING id`).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if err := store.NewProjectRepo(d.SQL).SetCoolifyLinks(ctx, project, []models.ProjectCoolifyLink{{CoolifyProject: "Gestor"}}); err != nil {
		t.Fatal(err)
	}
	repo := store.NewServiceRepo(d.SQL)
	if err := repo.ReconcileDiscovered(ctx, host, store.DiscoveredInventory{ContainersKnown: true, Containers: []sshtest.ContainerInfo{
		{ID: "p7", Name: appUUID + "-pr-7", Image: "gestor:pr-7"},
	}}); err != nil {
		t.Fatal(err)
	}
	var preview int64
	if err := d.SQL.QueryRow(`SELECT id FROM services WHERE container_name = ?`, appUUID+"-pr-7").Scan(&preview); err != nil {
		t.Fatal(err)
	}
	resources := []coolify.Resource{{UUID: appUUID, Type: "application", Name: "Gestor - App - V2", Project: "Gestor",
		Environment: "production", GitRepository: "git@h:g/gestor-v2.git", GitBranch: "main",
		Server: coolify.ServerRef{UUID: "srv-83", IP: "10.0.122.83"}, FQDNs: []string{"https://gestor.pi.gov.br"}}}
	sum, err := service.NewCoolifyInventoryService(d.SQL).Sync(ctx, resources)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Created != 1 || sum.Renamed != 1 {
		t.Fatalf("summary = %+v, want the app's placeholder and the preview renamed", sum)
	}
	p, _ := repo.Get(ctx, preview)
	if p.Nickname != "Gestor - App - V2 · PR #7" || p.CoolifyResourceUUID != appUUID || p.CoolifyStack != "Gestor - App - V2" ||
		p.GitRepository != "git@h:g/gestor-v2.git" || p.GitBranch != "" {
		t.Errorf("preview = %q uuid %q stack %q repo %q branch %q", p.Nickname, p.CoolifyResourceUUID, p.CoolifyStack, p.GitRepository, p.GitBranch)
	}
	if p.ProjectID == nil || *p.ProjectID != project {
		t.Errorf("preview project = %v, want %d", p.ProjectID, project)
	}

	// The app's own domain links to the app (its placeholder), not the preview.
	if _, err := dnsSvc.SyncFromCoolify(ctx, []coolify.DomainRef{
		{Domain: "gestor.pi.gov.br", HTTPS: true, ServerUUID: "srv-83", ResourceUUID: appUUID, Source: "Gestor - App - V2"},
	}); err != nil {
		t.Fatal(err)
	}
	var toPreview, toApp int
	d.SQL.QueryRow(`SELECT COUNT(*) FROM service_dns_links WHERE service_id = ?`, preview).Scan(&toPreview)
	d.SQL.QueryRow(`SELECT COUNT(*) FROM service_dns_links l JOIN services s ON s.id = l.service_id WHERE s.discovery_key = ?`, appUUID).Scan(&toApp)
	if toPreview != 0 || toApp != 1 {
		t.Errorf("domain links: preview %d, app %d; want 0 and 1", toPreview, toApp)
	}
}

// A preview offline for a week is a closed merge request: the sync moves its
// container and the name Coolify gave it to the trash. One offline for less,
// an online one, and the app's own domain stay.
func TestCoolifyInventoryTrashesClosedPreviews(t *testing.T) {
	ctx := context.Background()
	_, d := newDNSService(t)
	const appUUID = "49g6tahejkn8m8khcsoe3ghu"
	var host int64
	if err := d.SQL.QueryRow(`INSERT INTO hosts (nickname, oficial_slug, hostname) VALUES ('sga02','sga02','10.0.122.83') RETURNING id`).Scan(&host); err != nil {
		t.Fatal(err)
	}
	repo := store.NewServiceRepo(d.SQL)
	scan := func(names ...string) {
		t.Helper()
		var cs []sshtest.ContainerInfo
		for _, n := range names {
			cs = append(cs, sshtest.ContainerInfo{ID: n, Name: n, Image: "gestor:x"})
		}
		if err := repo.ReconcileDiscovered(ctx, host, store.DiscoveredInventory{ContainersKnown: true, Containers: cs}); err != nil {
			t.Fatal(err)
		}
	}
	scan(appUUID+"-111111111111", appUUID+"-pr-7", appUUID+"-pr-9", appUUID+"-pr-10")
	scan(appUUID+"-111111111111", appUUID+"-pr-10") // #7 and #9 closed
	ids := map[string]int64{}
	rows, _ := d.SQL.Query(`SELECT id, container_name FROM services`)
	for rows.Next() {
		var id int64
		var n string
		rows.Scan(&id, &n)
		ids[n] = id
	}
	rows.Close()
	for pr, days := range map[string]int{"7": 10, "9": 2} {
		if _, err := d.SQL.Exec(`UPDATE services SET last_seen_at = NOW() - make_interval(days => ?) WHERE id = ?`, days, ids[appUUID+"-pr-"+pr]); err != nil {
			t.Fatal(err)
		}
	}
	for _, dom := range []string{"7.gestor.10.0.122.83.sslip.io", "9.gestor.10.0.122.83.sslip.io", "gestor.pi.gov.br"} {
		if _, err := d.SQL.Exec(`INSERT INTO dns_records (domain) VALUES (?)`, dom); err != nil {
			t.Fatal(err)
		}
	}

	resources := []coolify.Resource{{UUID: appUUID, Type: "application", Name: "Gestor - App - V2",
		Server: coolify.ServerRef{UUID: "srv-83", IP: "10.0.122.83"}, FQDNs: []string{"https://gestor.pi.gov.br"},
		PreviewTemplate: "{{pr_id}}.gestor.10.0.122.83.sslip.io"}}
	inv := service.NewCoolifyInventoryService(d.SQL)
	sum, err := inv.Sync(ctx, resources)
	if err != nil {
		t.Fatal(err)
	}
	if sum.PreviewsTrashed != 1 || sum.Matched != 1 {
		t.Fatalf("summary = %+v, want PR #7 trashed and the app matched", sum)
	}
	trashed := func(q string, arg any) bool {
		t.Helper()
		var gone bool
		if err := d.SQL.QueryRow(q, arg).Scan(&gone); err != nil {
			t.Fatal(err)
		}
		return gone
	}
	for name, want := range map[string]bool{appUUID + "-pr-7": true, appUUID + "-pr-9": false, appUUID + "-pr-10": false, appUUID + "-111111111111": false} {
		if got := trashed(`SELECT deleted_at IS NOT NULL FROM services WHERE id = ?`, ids[name]); got != want {
			t.Errorf("service %s trashed = %v, want %v", name, got, want)
		}
	}
	for dom, want := range map[string]bool{"7.gestor.10.0.122.83.sslip.io": true, "9.gestor.10.0.122.83.sslip.io": false, "gestor.pi.gov.br": false} {
		if got := trashed(`SELECT deleted_at IS NOT NULL FROM dns_records WHERE domain = ?`, dom); got != want {
			t.Errorf("dns %s trashed = %v, want %v", dom, got, want)
		}
	}
	if again, err := inv.Sync(ctx, resources); err != nil || again.PreviewsTrashed != 0 {
		t.Errorf("second sync trashed %d (%v), want 0", again.PreviewsTrashed, err)
	}
}
