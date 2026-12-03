package api

import (
	"cmp"
	"database/sql"
	"log"
	"net/http"
	"strconv"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

type globalIssueHandlers struct {
	db *database.DB
}

// loadVisibleIssue returns the issue iff it exists and its parent
// (entity_type, entity_id) is visible to the caller; nil otherwise so
// handlers answer 404 for invisible issues (never 403).
func loadVisibleIssue(r *http.Request, db *sql.DB, id int64) *models.Issue {
	issue, err := models.GetIssue(db, id)
	if err != nil || issue == nil {
		return nil
	}
	ok, err := store.CanSee(r.Context(), db, store.AssetType(issue.EntityType), issue.EntityID)
	if err != nil || !ok {
		return nil
	}
	return issue
}

// settleIssueEdit pins what an edit may not decide on its own. A project's
// board can go out on a share link, so where an item sits and where it came
// from are the server's word:
//   - the parent defaults to the stored one, and a NEW parent must be one the
//     caller sees — an item can't be moved onto a board its author can't see;
//   - the origin stays what creation recorded (an edit can't turn an alert's
//     item into a person's); a blank one becomes "manual", since a person is
//     editing it now.
//
// False = already answered 404.
func settleIssueEdit(w http.ResponseWriter, r *http.Request, db *sql.DB, existing, req *models.Issue) bool {
	if req.EntityType == "" {
		req.EntityType = existing.EntityType
	}
	if req.EntityID == 0 {
		req.EntityID = existing.EntityID
	}
	if req.EntityType != existing.EntityType || req.EntityID != existing.EntityID {
		if ok, err := store.CanSee(r.Context(), db, store.AssetType(req.EntityType), req.EntityID); err != nil || !ok {
			jsonError(w, http.StatusNotFound, "parent not found")
			return false
		}
	}
	req.Source = cmp.Or(existing.Source, "manual")
	return true
}

// issueWithLinks is an issue list row with its assignee and alert IDs.
type issueWithLinks struct {
	models.Issue
	AssigneeIDs []int64 `json:"assignee_ids"`
	AlertIDs    []int64 `json:"alert_ids"`
}

// handleList godoc
//
//	@Summary		List issues
//	@Description	Issues across every entity, with assignee and alert IDs; only those whose parent is visible. Any role.
//	@Tags			issues
//	@Produce		json
//	@Param			entity_type			query		string	false	"Parent type (project, host, service, ...)"
//	@Param			entity_id			query		int		false	"Parent ID"
//	@Param			status				query		string	false	"Board column"
//	@Param			priority			query		string	false	"Priority"
//	@Param			assignee_id			query		int		false	"Assigned user"
//	@Param			search				query		string	false	"Title search"
//	@Param			exclude_archived	query		bool	false	"Hide archived issues"
//	@Param			page				query		int		false	"Page (1-based)"
//	@Param			per_page			query		int		false	"Page size (max 200); omit for every row"
//	@Success		200					{object}	ListEnvelope[issueWithLinks]
//	@Failure		401					{object}	httpx.ErrorResponse
//	@Router			/api/issues [get]
func (h *globalIssueHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := models.IssueFilter{
		EntityType:      q.Get("entity_type"),
		Status:          q.Get("status"),
		Priority:        q.Get("priority"),
		Search:          q.Get("search"),
		ExcludeArchived: q.Get("exclude_archived") == "true",
	}
	if v := q.Get("entity_id"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.EntityID = n
		}
	}
	if v := q.Get("assignee_id"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.AssigneeID = n
		}
	}
	f.VisibleSQL, f.VisibleArgs = store.VisibleExprDyn(r.Context(), "entity_type", "entity_id")

	issues, err := models.ListIssues(h.db.SQL, f)
	if err != nil {
		jsonServerError(w, r, "failed to list issues", err)
		return
	}

	// Enrich with assignee IDs and alert IDs
	assigneeMap, _ := models.GetIssueAssigneesBulk(h.db.SQL)
	alertMap, _ := models.GetIssueAlertsBulk(h.db.SQL)

	result := make([]issueWithLinks, len(issues))
	for i, issue := range issues {
		result[i] = issueWithLinks{Issue: issue, AssigneeIDs: assigneeMap[issue.ID], AlertIDs: alertMap[issue.ID]}
	}

	jsonPaged(w, r, result)
}

// issueCreateRequest is the issue plus its assignee and alert links.
type issueCreateRequest struct {
	models.Issue
	AssigneeIDs []int64 `json:"assignee_ids"`
	AlertIDs    []int64 `json:"alert_ids"`
}

// handleCreate godoc
//
//	@Summary		Create an issue
//	@Description	Editor+. entity_type is required and the parent must be visible (404 otherwise). Defaults: status "backlog", priority "medium", source "manual".
//	@Tags			issues
//	@Accept			json
//	@Produce		json
//	@Param			body	body		issueCreateRequest	true	"Issue with assignee and alert links"
//	@Success		201		{object}	models.Issue
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Router			/api/issues [post]
func (h *globalIssueHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())

	var req issueCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}
	if req.Title == "" {
		jsonError(w, http.StatusBadRequest, "title is required")
		return
	}
	if req.EntityType == "" {
		jsonError(w, http.StatusBadRequest, "entity_type is required")
		return
	}

	req.CreatedBy = user.ID
	if req.Status == "" {
		req.Status = "backlog"
	}
	if req.Priority == "" {
		req.Priority = "medium"
	}
	if req.Source == "" {
		req.Source = "manual"
	}
	// Backward compat: set project_id if entity is a project
	if req.EntityType == "project" {
		id := req.EntityID
		req.ProjectID = &id
	}
	if ok, err := store.CanSee(r.Context(), h.db.SQL, store.AssetType(req.EntityType), req.EntityID); err != nil || !ok {
		jsonError(w, http.StatusNotFound, "parent not found")
		return
	}
	// On any other parent project_id is the caller's word: it puts the item on
	// that project's board, so it must be a project they see.
	if req.EntityType != "project" && req.ProjectID != nil {
		if ok, err := store.CanSee(r.Context(), h.db.SQL, store.AssetProject, *req.ProjectID); err != nil || !ok {
			jsonError(w, http.StatusNotFound, "parent not found")
			return
		}
	}
	// An entidade parent has no grant rows to prove it exists, and admins skip
	// the predicate entirely, so check the row (issues.entity_id has no FK).
	if req.EntityType == string(store.AssetEntidade) {
		if e, err := store.NewEntidadeRepo(h.db.SQL).Get(r.Context(), req.EntityID); err != nil || e == nil {
			jsonError(w, http.StatusNotFound, "parent not found")
			return
		}
	}

	log.Printf("[issues] Creating issue: entity_type=%s entity_id=%d project_id=%v title=%q source=%s alert_ids=%v",
		req.EntityType, req.EntityID, req.ProjectID, req.Title, req.Source, req.AlertIDs)

	if err := models.CreateIssue(h.db.SQL, &req.Issue); err != nil {
		log.Printf("[issues] CreateIssue error: %v", err)
		jsonServerError(w, r, "failed to create issue", err)
		return
	}

	log.Printf("[issues] Created issue #%d, setting links: assignees=%v alerts=%v", req.Issue.ID, req.AssigneeIDs, req.AlertIDs)

	if len(req.AssigneeIDs) > 0 {
		if err := models.SetIssueAssignees(h.db.SQL, req.Issue.ID, req.AssigneeIDs); err != nil {
			log.Printf("[issues] SetIssueAssignees error: %v", err)
		}
	}
	if len(req.AlertIDs) > 0 {
		if err := models.SetIssueAlertLinks(h.db.SQL, req.Issue.ID, req.AlertIDs); err != nil {
			log.Printf("[issues] SetIssueAlertLinks error: %v", err)
		}
	}

	jsonCreated(w, req.Issue)
}

// issueUpdateRequest is the issue plus optional assignee and alert links
// (omit either list to keep it).
type issueUpdateRequest struct {
	models.Issue
	AssigneeIDs *[]int64 `json:"assignee_ids"`
	AlertIDs    *[]int64 `json:"alert_ids"`
}

// handleUpdate godoc
//
//	@Summary		Update an issue
//	@Description	Editor+. Empty fields keep their stored value; omit a link list to keep it. Status "done" resolves the linked alerts.
//	@Tags			issues
//	@Accept			json
//	@Produce		json
//	@Param			id		path		int					true	"Issue ID"
//	@Param			body	body		issueUpdateRequest	true	"Issue with optional links"
//	@Success		200		{object}	models.Issue
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Router			/api/issues/{id} [put]
func (h *globalIssueHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	issueID, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid issue id", err)
		return
	}

	existing := loadVisibleIssue(r, h.db.SQL, issueID)
	if existing == nil {
		jsonError(w, http.StatusNotFound, "issue not found")
		return
	}

	var req issueUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}

	req.ID = issueID
	req.CreatedBy = existing.CreatedBy
	if !settleIssueEdit(w, r, h.db.SQL, existing, &req.Issue) {
		return
	}
	if req.Status == "" {
		req.Status = existing.Status
	}
	if req.Priority == "" {
		req.Priority = existing.Priority
	}
	// Preserve auto-managed date fields
	if req.StartDate == "" {
		req.StartDate = existing.StartDate
	}
	if req.EndDate == "" {
		req.EndDate = existing.EndDate
	}
	if req.AlertID == nil {
		req.AlertID = existing.AlertID
	}

	if err := models.UpdateIssue(h.db.SQL, &req.Issue); err != nil {
		jsonServerError(w, r, "failed to update issue", err)
		return
	}

	if req.AssigneeIDs != nil {
		models.SetIssueAssignees(h.db.SQL, issueID, *req.AssigneeIDs)
	}
	if req.AlertIDs != nil {
		models.SetIssueAlertLinks(h.db.SQL, issueID, *req.AlertIDs)
	}

	// Auto-resolve linked alerts when issue is done
	if req.Status == "done" {
		if err := store.NewHostAlertRepo(h.db.SQL).ResolveByIssue(r.Context(), issueID); err != nil {
			log.Printf("[issues] ResolveAlertsByIssueID error: %v", err)
		}
	}

	jsonOK(w, req.Issue)
}

// issueMoveRequest moves an issue to a board column and position. Shared by
// the global and per-project move routes.
type issueMoveRequest struct {
	Status   string  `json:"status"`
	Position float64 `json:"position"`
}

// handleMove godoc
//
//	@Summary		Move an issue on the board
//	@Description	Editor+. Moving to "done" resolves the linked alerts.
//	@Tags			issues
//	@Accept			json
//	@Produce		json
//	@Param			id		path		int					true	"Issue ID"
//	@Param			body	body		issueMoveRequest	true	"Target column and position"
//	@Success		200		{object}	StatusResponse
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Router			/api/issues/{id}/move [patch]
func (h *globalIssueHandlers) handleMove(w http.ResponseWriter, r *http.Request) {
	issueID, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid issue id", err)
		return
	}

	var req issueMoveRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}
	if req.Status == "" {
		jsonError(w, http.StatusBadRequest, "status is required")
		return
	}
	if loadVisibleIssue(r, h.db.SQL, issueID) == nil {
		jsonError(w, http.StatusNotFound, "issue not found")
		return
	}

	if err := models.MoveIssue(h.db.SQL, issueID, req.Status, req.Position); err != nil {
		jsonServerError(w, r, "failed to move issue", err)
		return
	}

	// Auto-resolve linked alerts when issue is moved to done
	if req.Status == "done" {
		if err := store.NewHostAlertRepo(h.db.SQL).ResolveByIssue(r.Context(), issueID); err != nil {
			log.Printf("[issues] ResolveAlertsByIssueID error: %v", err)
		}
	}

	jsonOK(w, map[string]string{"status": "ok"})
}

// handleArchive godoc
//
//	@Summary		Toggle an issue's archived flag
//	@Description	Editor+.
//	@Tags			issues
//	@Produce		json
//	@Param			id	path		int	true	"Issue ID"
//	@Success		200	{object}	models.Issue
//	@Failure		400	{object}	httpx.ErrorResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Failure		404	{object}	httpx.ErrorResponse
//	@Router			/api/issues/{id}/archive [patch]
func (h *globalIssueHandlers) handleArchive(w http.ResponseWriter, r *http.Request) {
	issueID, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid issue id", err)
		return
	}

	existing := loadVisibleIssue(r, h.db.SQL, issueID)
	if existing == nil {
		jsonError(w, http.StatusNotFound, "issue not found")
		return
	}

	existing.Archived = !existing.Archived
	if err := models.UpdateIssue(h.db.SQL, existing); err != nil {
		jsonServerError(w, r, "failed to archive issue", err)
		return
	}

	jsonOK(w, existing)
}

// handleDelete godoc
//
//	@Summary		Delete an issue
//	@Description	Admin.
//	@Tags			issues
//	@Produce		json
//	@Param			id	path		int	true	"Issue ID"
//	@Success		200	{object}	StatusResponse
//	@Failure		400	{object}	httpx.ErrorResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Failure		404	{object}	httpx.ErrorResponse
//	@Router			/api/issues/{id} [delete]
func (h *globalIssueHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	issueID, err := pathInt64(r, "id")
	if err != nil {
		jsonBadRequest(w, r, "invalid issue id", err)
		return
	}
	if loadVisibleIssue(r, h.db.SQL, issueID) == nil {
		jsonError(w, http.StatusNotFound, "issue not found")
		return
	}

	if err := models.DeleteIssue(h.db.SQL, issueID); err != nil {
		jsonServerError(w, r, "failed to delete issue", err)
		return
	}

	jsonOK(w, map[string]string{"status": "deleted"})
}

// registerRoutes wires this group's routes (self-registration, R2).
func (h *globalIssueHandlers) registerRoutes(rr routeRegistrar) {
	rr.auth("GET /api/issues", h.handleList)
	rr.role("editor", "POST /api/issues", h.handleCreate)
	rr.role("editor", "PUT /api/issues/{id}", h.handleUpdate)
	rr.role("editor", "PATCH /api/issues/{id}/move", h.handleMove)
	rr.role("editor", "PATCH /api/issues/{id}/archive", h.handleArchive)
	rr.role("admin", "DELETE /api/issues/{id}", h.handleDelete)
}
