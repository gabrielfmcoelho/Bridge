package vault

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// A project's backlog on a share link (v138). The item kind `issues`
// (ref_id = the project) shows a guest the project's BOARD, read live at
// every opening like the rest of a link: what has to be done, and each item's
// description as its specification. Read-only.
//
// What leaves Bridge is planning work a person wrote, and nothing else of the
// item: see backlogOrigins and the columns backlog() selects. An item's links
// to hosts, DNS records, services and alerts, its creator and its origin
// reference are never read here, so they can't be sent.

const (
	// BundleItemIssues references a project by ref_id: its board goes in the link.
	BundleItemIssues = "issues"

	// maxBacklogIssues caps one backlog in a link (Truncated says it bit).
	maxBacklogIssues = 500
)

// backlogStatuses is the board's columns, in board order.
var backlogStatuses = []string{"backlog", "todo", "in_progress", "review", "done"}

// backlogReading is the order a guest reads them in: what is being done
// first, ideas last. Items come out in it, so the cap cuts ideas, never the
// work in hand.
var backlogReading = []string{"in_progress", "review", "todo", "backlog", "done"}

// backlogOrigins is the allowlist of issues.source a link may show: items a
// person wrote on the board or sent there from a canvas. Everything else —
// monitoring alerts, vulnerability findings, any origin added later — stays
// in: an allowlist fails closed.
var backlogOrigins = []string{"manual", "canvas"}

// IssuesSelector is a backlog item's filter, stored as JSON in the item's
// selector column. Statuses empty means every column but done; Assignees
// sends the names of who each item is assigned to (SEAD staff: off unless
// the owner asks).
type IssuesSelector struct {
	Statuses  []string `json:"statuses,omitempty"`
	Assignees bool     `json:"assignees,omitempty"`
}

// columns returns the statuses to show, or ErrBundleInvalidItem for one the
// board doesn't have.
func (s IssuesSelector) columns() ([]string, error) {
	if len(s.Statuses) == 0 {
		return backlogStatuses[:len(backlogStatuses)-1], nil
	}
	for _, st := range s.Statuses {
		if !slices.Contains(backlogStatuses, st) {
			return nil, ErrBundleInvalidItem
		}
	}
	return s.Statuses, nil
}

// BundleIssue is one board item as a guest sees it.
type BundleIssue struct {
	ID              int64     `json:"id"`
	Title           string    `json:"title"`
	Description     string    `json:"description"` // markdown: the item's specification
	Status          string    `json:"status"`
	Priority        string    `json:"priority"`
	ExpectedEndDate string    `json:"expected_end_date,omitempty"`
	StartDate       string    `json:"start_date,omitempty"`
	EndDate         string    `json:"end_date,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
	Assignees       []string  `json:"assignees,omitempty"`
}

// BundleBacklog is one project's board in a link, in reading order
// (backlogReading), then board position.
type BundleBacklog struct {
	Project   string        `json:"project"`
	Issues    []BundleIssue `json:"issues"`
	Truncated bool          `json:"truncated,omitempty"`
}

// backlog reads what a link with this filter shows of a project's board:
// nil when the project is gone. No ACL — the caller already authorized (a
// valid token at redeem, the actor's own visibility in ProjectBacklog).
func (r *SecretRepo) backlog(ctx context.Context, projectID int64, sel IssuesSelector) (*BundleBacklog, error) {
	statuses, err := sel.columns()
	if err != nil {
		return nil, err
	}
	out := &BundleBacklog{Issues: []BundleIssue{}}
	err = r.db.QueryRowContext(ctx,
		`SELECT name FROM projects WHERE id = ? AND deleted_at IS NULL`, projectID).Scan(&out.Project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// The items whose PARENT is the project — not every row that names it in
	// project_id: that column is a link an item on a service or an org unit
	// can carry, and a link must not put an item in front of outsiders.
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, title, description, status, priority, expected_end_date, start_date, end_date, updated_at
		   FROM issues
		  WHERE entity_type = 'project' AND entity_id = ? AND NOT archived AND source = ANY(?) AND status = ANY(?)
		  ORDER BY array_position(?::text[], status), position, id
		  LIMIT ?`,
		projectID, backlogOrigins, statuses, backlogReading, maxBacklogIssues+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	at := map[int64]int{}
	for rows.Next() {
		var i BundleIssue
		if err := rows.Scan(&i.ID, &i.Title, &i.Description, &i.Status, &i.Priority,
			&i.ExpectedEndDate, &i.StartDate, &i.EndDate, &i.UpdatedAt); err != nil {
			return nil, err
		}
		if len(out.Issues) == maxBacklogIssues {
			out.Truncated = true
			break
		}
		at[i.ID] = len(out.Issues)
		ids = append(ids, i.ID)
		out.Issues = append(out.Issues, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !sel.Assignees || len(ids) == 0 {
		return out, nil
	}
	// The display name only: a login name is not for outsiders, so an
	// assignee without one is left out.
	names, err := r.db.QueryContext(ctx,
		`SELECT ia.issue_id, u.display_name
		   FROM issue_assignees ia JOIN users u ON u.id = ia.user_id
		  WHERE ia.issue_id = ANY(?) AND u.display_name <> '' ORDER BY 2`, ids)
	if err != nil {
		return nil, err
	}
	defer names.Close()
	for names.Next() {
		var id int64
		var name string
		if err := names.Scan(&id, &name); err != nil {
			return nil, err
		}
		out.Issues[at[id]].Assignees = append(out.Issues[at[id]].Assignees, name)
	}
	return out, names.Err()
}

// projectForBacklog answers the name of a project whose board the actor may
// put in a link — anyone who sees the project, the same rule as reading its
// board — or ErrBundleProjectNotFound.
func (r *SecretRepo) projectForBacklog(ctx context.Context, projectID int64) (string, error) {
	vis, args := store.VisibleExpr(ctx, store.AssetProject, "p.id")
	var name string
	err := r.db.QueryRowContext(ctx,
		`SELECT p.name FROM projects p WHERE p.id = ? AND p.deleted_at IS NULL AND `+vis,
		append([]any{projectID}, args...)...).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBundleProjectNotFound
	}
	return name, err
}

// ProjectBacklog is the owner's preview: exactly what a link with this filter
// would show a guest right now — the same read, so the two can't drift. The
// caller must see the project (ErrBundleProjectNotFound otherwise).
func (r *SecretRepo) ProjectBacklog(ctx context.Context, _ ActorContext, projectID int64, sel IssuesSelector) (*BundleBacklog, error) {
	if _, err := sel.columns(); err != nil {
		return nil, err
	}
	if _, err := r.projectForBacklog(ctx, projectID); err != nil {
		return nil, err
	}
	b, err := r.backlog(ctx, projectID, sel)
	if err == nil && b == nil {
		return nil, ErrBundleProjectNotFound
	}
	return b, err
}

// keepIssuesFilters gives every backlog item that arrives WITHOUT a filter the
// one the link already holds for that project. Editing a link resends its
// whole item set, and a client that doesn't know the filter (an old tab,
// another dialog) resends the item bare: the link must keep what its owner
// chose, not widen to the defaults.
func (r *SecretRepo) keepIssuesFilters(ctx context.Context, bundleID int64, items []BundleItemInput) error {
	rows, err := r.db.QueryContext(ctx,
		`SELECT ref_id, selector FROM share_bundle_items WHERE bundle_id = ? AND item_type = 'issues'`, bundleID)
	if err != nil {
		return err
	}
	defer rows.Close()
	stored := map[int64]IssuesSelector{}
	for rows.Next() {
		var project int64
		var raw sql.NullString
		if err := rows.Scan(&project, &raw); err != nil {
			return err
		}
		var sel IssuesSelector
		if json.Unmarshal([]byte(raw.String), &sel) == nil {
			stored[project] = sel
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if items[i].Type != BundleItemIssues || items[i].Issues != nil {
			continue
		}
		if sel, ok := stored[items[i].RefID]; ok {
			items[i].Issues = &sel
		}
	}
	return nil
}

// issuesSelectorJSON is the stored form of a backlog item's filter.
func issuesSelectorJSON(sel *IssuesSelector) string {
	if sel == nil {
		sel = &IssuesSelector{}
	}
	b, _ := json.Marshal(sel) // two plain fields: cannot fail
	return string(b)
}

// projectNames returns id → name for the live projects among ids (labels of
// links the caller already sees).
func (r *SecretRepo) projectNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, name FROM projects WHERE id = ANY(?) AND deleted_at IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}
