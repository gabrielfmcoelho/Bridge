package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// A project's board can go out on a share link, so two things about an item
// must be the server's word, not the caller's: which project it sits on, and
// where it came from.
func TestIssueTrust(t *testing.T) {
	f := newExchangeHandlerFixture(t) // project "Gestor": responsible NTGD
	pid := strconv.FormatInt(f.project, 10)
	gh := &globalIssueHandlers{db: f.d}
	ph := &issueHandlers{db: f.d}
	var sga int64
	if err := f.d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = 'sga'`).Scan(&sga); err != nil {
		t.Fatal(err)
	}
	sgaID := strconv.FormatInt(sga, 10)
	// outsider is an editor of SGA: the project is invisible to them.
	outsider := func(method, target, body string) *http.Request {
		r := f.as(f.other, httptest.NewRequest(method, target, strings.NewReader(body)))
		return r.WithContext(store.WithScope(r.Context(), store.Scope{EntidadeIDs: []int64{sga}}))
	}
	member := func(method, target, body string) *http.Request {
		return f.onNTGD(f.owner, httptest.NewRequest(method, target, strings.NewReader(body)))
	}
	shared := func() string { // what a link carrying this board shows right now
		t.Helper()
		b, err := f.repo.ProjectBacklog(context.Background(), vault.ActorContext{Role: "admin"}, f.project, vault.IssuesSelector{})
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, i := range b.Issues {
			titles = append(titles, i.Title)
		}
		return strings.Join(titles, " | ")
	}

	// 1. Nobody outside the project can put an item on its board.
	rec := httptest.NewRecorder()
	gh.handleCreate(rec, outsider(http.MethodPost, "/api/issues",
		`{"title":"plantado 1","entity_type":"entidade","entity_id":`+sgaID+`,"project_id":`+pid+`}`))
	if rec.Code != http.StatusNotFound {
		t.Errorf("global create naming a project the caller can't see: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r := outsider(http.MethodPost, "/api/projects/1/issues", `{"title":"plantado 2","entity_type":"entidade","entity_id":`+sgaID+`}`)
	r.SetPathValue("id", pid)
	ph.handleCreate(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Errorf("project-route create on a project the caller can't see: %d %s", rec.Code, rec.Body)
	}
	// …nor move one of their own onto it.
	own := &models.Issue{EntityType: "entidade", EntityID: sga, Title: "plantado 3", Status: "todo", Priority: "medium", Source: "manual", CreatedBy: f.other.ID}
	if err := models.CreateIssue(f.d.SQL, own); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	r = outsider(http.MethodPut, "/api/issues/1", `{"title":"plantado 3","entity_type":"project","entity_id":`+pid+`}`)
	r.SetPathValue("id", strconv.FormatInt(own.ID, 10))
	gh.handleUpdate(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Errorf("re-parenting onto a project the caller can't see: %d %s", rec.Code, rec.Body)
	}
	if got := shared(); got != "" {
		t.Fatalf("an outsider's items reached the shared board: %q", got)
	}

	// 2. An item made through the project route is a person's, like one made
	// through the global route.
	rec = httptest.NewRecorder()
	r = member(http.MethodPost, "/api/projects/1/issues", `{"title":"Login gov.br","status":"todo"}`)
	r.SetPathValue("id", pid)
	ph.handleCreate(rec, r)
	created := decodeJSONAs[models.Issue](t, rec)
	if rec.Code != http.StatusCreated || created.Source != "manual" {
		t.Fatalf("project-route create: %d, origin %q", rec.Code, created.Source)
	}

	// 3. An edit never rewrites where an item came from: what monitoring
	// created stays monitoring's, through either route.
	alert := &models.Issue{ProjectID: &f.project, Title: "Disco cheio", Status: "todo", Priority: "high", Source: "alert", CreatedBy: f.owner.ID}
	if err := models.CreateIssue(f.d.SQL, alert); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	r = member(http.MethodPut, "/api/issues/1", `{"title":"Disco cheio","source":"manual","status":"todo"}`)
	r.SetPathValue("id", strconv.FormatInt(alert.ID, 10))
	gh.handleUpdate(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("global update: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r = member(http.MethodPut, "/api/projects/1/issues/1", `{"title":"Disco cheio","source":"manual","status":"todo"}`)
	r.SetPathValue("id", pid)
	r.SetPathValue("issueId", strconv.FormatInt(alert.ID, 10))
	ph.handleUpdate(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("project update: %d %s", rec.Code, rec.Body)
	}
	if got, _ := models.GetIssue(f.d.SQL, alert.ID); got.Source != "alert" || got.EntityType != "project" || got.EntityID != f.project {
		t.Fatalf("after two edits the alert item is %+v", got)
	}
	// …and a plain edit of a person's item keeps it a person's.
	rec = httptest.NewRecorder()
	r = member(http.MethodPut, "/api/projects/1/issues/1", `{"title":"Login gov.br (v2)","status":"todo"}`)
	r.SetPathValue("id", pid)
	r.SetPathValue("issueId", strconv.FormatInt(created.ID, 10))
	ph.handleUpdate(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("project update of a manual item: %d %s", rec.Code, rec.Body)
	}
	if got := shared(); got != "Login gov.br (v2)" {
		t.Fatalf("the shared board shows %q, want only the person's item", got)
	}
}
