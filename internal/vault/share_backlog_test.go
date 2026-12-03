package vault_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// boardItem puts one item on a project's board and returns its id.
func boardItem(t *testing.T, f *exchangeFixture, project int64, title, status, origin string, archived bool) int64 {
	t.Helper()
	i := &models.Issue{ProjectID: &project, Title: title, Description: "Especificação de " + title, Status: status,
		Priority: "high", Source: origin, CreatedBy: f.bob.UserID, ExpectedEndDate: "2026-12-20", Archived: archived}
	if err := models.CreateIssue(f.d.SQL, i); err != nil {
		t.Fatalf("seed board item %q: %v", title, err)
	}
	return i.ID
}

func backlogTitles(b []vault.BundleBacklog) string {
	var out []string
	for _, bl := range b {
		for _, i := range bl.Issues {
			out = append(out, i.Status+":"+i.Title)
		}
	}
	return strings.Join(out, " | ")
}

// A link shows the project's board as planning work written by people: never
// what monitoring or the vulnerability scanner put there, never archived
// items, and done ones only when asked.
func TestBacklog_GuestSeesOnlyWhatIsMeant(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := as(f.ntgd)
	todo := boardItem(t, f, f.project, "Login gov.br", "todo", "manual", false)
	boardItem(t, f, f.project, "Exportar CSV", "in_progress", "canvas", false)
	boardItem(t, f, f.project, "Mapa por município", "backlog", "manual", false)
	boardItem(t, f, f.project, "Já entregue", "done", "manual", false)
	boardItem(t, f, f.project, "Arquivado", "todo", "manual", true)
	boardItem(t, f, f.project, "Disco cheio em vm-12", "todo", "alert", false)
	boardItem(t, f, f.project, "CVE-2026-0001 no nginx", "in_progress", "vuln", false)
	boardItem(t, f, f.project, "Origem desconhecida", "todo", "robot", false)
	var other int64
	if err := f.d.SQL.QueryRow(`INSERT INTO projects (name) VALUES ('Outro') RETURNING id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	boardItem(t, f, other, "De outro projeto", "todo", "manual", false)
	// An item that only NAMES the project (project_id) while sitting on
	// something else is not on the project's own board: that field is a link,
	// not a parent, and a link must not put an item in front of outsiders.
	elsewhere := &models.Issue{ProjectID: &f.project, EntityType: "service", EntityID: 4242, Title: "De um serviço", Status: "todo",
		Priority: "medium", Source: "manual", CreatedBy: f.bob.UserID}
	if err := models.CreateIssue(f.d.SQL, elsewhere); err != nil {
		t.Fatal(err)
	}
	// bob has a display name; carol only a login, which must never reach a guest.
	if _, err := f.d.SQL.Exec(`UPDATE users SET display_name = 'Roberto Lima' WHERE id = ?`, f.bob.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.SQL.Exec(`INSERT INTO issue_assignees (issue_id, user_id) VALUES (?, ?), (?, ?)`, todo, f.bob.UserID, todo, f.carol.UserID); err != nil {
		t.Fatal(err)
	}

	tok, view, err := f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemIssues, RefID: f.project}},
		vault.CreateBundleOpts{Title: "Imóveis PI", TTL: time.Hour})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	if view.Items[0].Label != "Gestor" || view.Items[0].Type != vault.BundleItemIssues {
		t.Fatalf("item view = %+v", view.Items[0])
	}
	payload, err := f.repo.RedeemBundle(context.Background(), tok, "", vault.RedeemMeta{})
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	// Reading order: what is being done first, the backlog column last.
	if got, want := backlogTitles(payload.Backlogs), "in_progress:Exportar CSV | todo:Login gov.br | backlog:Mapa por município"; got != want {
		t.Fatalf("guest sees %q, want %q", got, want)
	}
	bl := payload.Backlogs[0]
	it := bl.Issues[1] // the todo item
	if bl.Project != "Gestor" || it.ID != todo || it.Description != "Especificação de Login gov.br" || it.Priority != "high" || it.ExpectedEndDate != "2026-12-20" || it.UpdatedAt.IsZero() {
		t.Fatalf("item = %+v of %q", it, bl.Project)
	}
	if len(it.Assignees) != 0 {
		t.Fatalf("assignee names sent without being asked for: %v", it.Assignees)
	}

	// The filter is the link's: statuses and names on request, and what the
	// owner list shows is the filter it was created with.
	tok2, _, err := f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemIssues, RefID: f.project,
		Issues: &vault.IssuesSelector{Statuses: []string{"todo", "done"}, Assignees: true}}}, vault.CreateBundleOpts{TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	payload, err = f.repo.RedeemBundle(context.Background(), tok2, "", vault.RedeemMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := backlogTitles(payload.Backlogs), "todo:Login gov.br | done:Já entregue"; got != want {
		t.Fatalf("filtered link shows %q, want %q", got, want)
	}
	if got := fmt.Sprint(payload.Backlogs[0].Issues[0].Assignees); got != "[Roberto Lima]" {
		t.Fatalf("assignees = %s, want only the display name", got)
	}
	links, err := f.repo.ListBundles(ctx, f.bob)
	if err != nil || len(links) != 2 || links[0].Items[0].Label != "Gestor" || links[0].Items[0].Selector == nil || !strings.Contains(*links[0].Items[0].Selector, `"done"`) {
		t.Fatalf("owner list: %v %+v", err, links)
	}

	// The owner's preview is the same read, not a second rule.
	prev, err := f.repo.ProjectBacklog(ctx, f.bob, f.project, vault.IssuesSelector{Statuses: []string{"todo", "done"}, Assignees: true})
	if err != nil || backlogTitles([]vault.BundleBacklog{*prev}) != "todo:Login gov.br | done:Já entregue" {
		t.Fatalf("preview: %v %+v", err, prev)
	}

	// A trashed project drops out of its links like any deleted source.
	if _, err := f.d.SQL.Exec(`UPDATE projects SET deleted_at = CURRENT_TIMESTAMP WHERE id = ?`, f.project); err != nil {
		t.Fatal(err)
	}
	payload, err = f.repo.RedeemBundle(context.Background(), tok, "", vault.RedeemMeta{})
	if err != nil || len(payload.Backlogs) != 0 {
		t.Fatalf("after the project was trashed: %v %+v", err, payload.Backlogs)
	}
}

// Only someone who sees the project's board can put it in a link, and only
// with statuses the board has.
func TestBacklog_WhoMayShareIt(t *testing.T) {
	f := newExchangeFixture(t)
	item := []vault.BundleItemInput{{Type: vault.BundleItemIssues, RefID: f.project}}
	var sga int64
	if err := f.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'sga'`).Scan(&sga); err != nil {
		t.Fatal(err)
	}
	elsewhere := store.WithScope(context.Background(), store.Scope{EntidadeIDs: []int64{sga}})

	if _, _, err := f.repo.CreateBundle(elsewhere, f.bob, item, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleItemNotFound) {
		t.Errorf("a project the caller can't see: %v", err)
	}
	if _, err := f.repo.ProjectBacklog(elsewhere, f.bob, f.project, vault.IssuesSelector{}); !errors.Is(err, vault.ErrBundleProjectNotFound) {
		t.Errorf("preview of a project the caller can't see: %v", err)
	}
	if _, _, err := f.repo.CreateBundle(as(f.ntgd), f.bob, []vault.BundleItemInput{{Type: vault.BundleItemIssues, RefID: 999999}}, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleItemNotFound) {
		t.Errorf("a project that does not exist: %v", err)
	}
	bad := []vault.BundleItemInput{{Type: vault.BundleItemIssues, RefID: f.project, Issues: &vault.IssuesSelector{Statuses: []string{"todo", "secret"}}}}
	if _, _, err := f.repo.CreateBundle(as(f.ntgd), f.bob, bad, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleInvalidItem) {
		t.Errorf("a status the board doesn't have: %v", err)
	}
	// The creator side sees the project, so it may share its board: a backlog
	// is not the received files.
	if _, _, err := f.repo.CreateBundle(as(f.etipi), f.carol, item, vault.CreateBundleOpts{}); err != nil {
		t.Errorf("a viewer on the creator side: %v", err)
	}
}

// Editing a link's items resends the whole set. A client that doesn't know
// about the filter (an old tab, another dialog) resends the backlog item bare:
// the link keeps the filter it had, it doesn't silently widen to the defaults.
func TestBacklog_ResentItemKeepsItsFilter(t *testing.T) {
	f := newExchangeFixture(t)
	ctx := as(f.ntgd)
	boardItem(t, f, f.project, "A fazer", "todo", "manual", false)
	boardItem(t, f, f.project, "No backlog", "backlog", "manual", false)
	sid, _ := f.repo.Create(ctx, f.bob, mkInput("avulso", "personal", "pw", 0, f.bob), "v")

	tok, view, err := f.repo.CreateBundle(ctx, f.bob, []vault.BundleItemInput{{Type: vault.BundleItemIssues, RefID: f.project,
		Issues: &vault.IssuesSelector{Statuses: []string{"todo"}}}}, vault.CreateBundleOpts{TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	shown := func() string {
		t.Helper()
		p, err := f.repo.RedeemBundle(context.Background(), tok, "", vault.RedeemMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return backlogTitles(p.Backlogs)
	}
	// Resent bare, next to a new item: still only "todo".
	if _, err := f.repo.UpdateBundleItems(ctx, f.bob, view.ID, []vault.BundleItemInput{
		{Type: vault.BundleItemIssues, RefID: f.project},
		{Type: vault.BundleItemSecret, RefID: sid},
	}); err != nil {
		t.Fatal(err)
	}
	if got := shown(); got != "todo:A fazer" {
		t.Fatalf("after a bare resend the guest sees %q, want only the todo item", got)
	}
	// Resent with a filter: that one wins.
	if _, err := f.repo.UpdateBundleItems(ctx, f.bob, view.ID, []vault.BundleItemInput{
		{Type: vault.BundleItemIssues, RefID: f.project, Issues: &vault.IssuesSelector{Statuses: []string{"backlog"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := shown(); got != "backlog:No backlog" {
		t.Fatalf("after an explicit new filter the guest sees %q", got)
	}
}

// The cap keeps what matters: with a huge backlog column, the items being
// worked on still reach the guest, and the list says it was cut.
func TestBacklog_CapKeepsActiveWork(t *testing.T) {
	f := newExchangeFixture(t)
	if _, err := f.d.SQL.Exec(
		`INSERT INTO issues (project_id, entity_type, entity_id, title, status, priority, source, created_by, position)
		 SELECT ?, 'project', ?, 'Ideia ' || g, 'backlog', 'low', 'manual', ?, g FROM generate_series(1, 510) g`,
		f.project, f.project, f.bob.UserID); err != nil {
		t.Fatal(err)
	}
	boardItem(t, f, f.project, "Em andamento", "in_progress", "manual", false)
	boardItem(t, f, f.project, "Em revisão", "review", "manual", false)
	b, err := f.repo.ProjectBacklog(as(f.ntgd), f.bob, f.project, vault.IssuesSelector{})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Issues) != 500 || !b.Truncated || b.Issues[0].Title != "Em andamento" || b.Issues[1].Title != "Em revisão" {
		t.Fatalf("%d items, truncated=%v, first two %q, %q", len(b.Issues), b.Truncated, b.Issues[0].Title, b.Issues[1].Title)
	}
}

// One project, one backlog per link: two would leave "which filter is the
// link's" without an answer.
func TestBacklog_OnePerProject(t *testing.T) {
	f := newExchangeFixture(t)
	twice := []vault.BundleItemInput{
		{Type: vault.BundleItemIssues, RefID: f.project, Issues: &vault.IssuesSelector{Statuses: []string{"todo"}}},
		{Type: vault.BundleItemIssues, RefID: f.project},
	}
	if _, _, err := f.repo.CreateBundle(as(f.ntgd), f.bob, twice, vault.CreateBundleOpts{}); !errors.Is(err, vault.ErrBundleInvalidItem) {
		t.Fatalf("two backlogs of one project in a link: %v", err)
	}
}
