package vault

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/topology"
)

// A project's topology on a share link (v140). The item kind `topology`
// (ref_id = the project) shows a guest the project's topology as its page
// shows it — the project, its services, APIs and databases, their hosts and
// DNS records, the proxies and gateways in front — read live at every
// opening, read-only.
//
// What leaves Bridge is names, kinds, status and relations (topology.ForGuest:
// an allowlist). A host's address goes along only when the link's owner
// asked. And never more than the owner sees: the graph is built with the
// visibility of the user who created the link (ownerContext), so a project
// shared between entidades can't expose the other side's hosts.

// BundleItemTopology references a project by ref_id: its topology goes in the link.
const BundleItemTopology = "topology"

// TopologySelector is a topology item's options, stored as JSON in the item's
// selector column. Addresses sends each host's address (off unless the owner
// asks: an internal IP is infrastructure detail).
type TopologySelector struct {
	Addresses bool `json:"addresses,omitempty"`
}

// BundleTopology is one project's topology in a link.
type BundleTopology struct {
	ProjectID int64           `json:"project_id"`
	Project   string          `json:"project"`
	Nodes     []topology.Node `json:"nodes"`
	Edges     []topology.Edge `json:"edges"`
}

// projectTopology reads a project's topology as a guest gets it. ctx's
// entidade scope decides what is in it; nil when that scope doesn't see the
// project (gone, trashed, or out of reach).
func (r *SecretRepo) projectTopology(ctx context.Context, projectID int64, sel TopologySelector) (*BundleTopology, error) {
	name, err := r.projectForBacklog(ctx, projectID)
	if errors.Is(err, ErrBundleProjectNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g, err := topology.Build(ctx, r.db)
	if err != nil {
		return nil, err
	}
	view, ok := topology.ProjectView(g, projectID)
	if !ok {
		return nil, nil
	}
	guest := topology.ForGuest(view, sel.Addresses)
	return &BundleTopology{ProjectID: projectID, Project: name, Nodes: guest.Nodes, Edges: guest.Edges}, nil
}

// ProjectTopology is the owner's preview: exactly what a link with these
// options would show a guest right now — the same read, under the caller's
// own visibility, which is the one a link they create will use. The caller
// must see the project (ErrBundleProjectNotFound otherwise).
func (r *SecretRepo) ProjectTopology(ctx context.Context, _ ActorContext, projectID int64, sel TopologySelector) (*BundleTopology, error) {
	t, err := r.projectTopology(ctx, projectID, sel)
	if err == nil && t == nil {
		return nil, ErrBundleProjectNotFound
	}
	return t, err
}

// ownerContext returns ctx carrying the visibility of the user who created
// the link: a guest's topology is built as that user sees it. An owner who
// is gone sees only what is global — the read fails closed.
func (r *SecretRepo) ownerContext(ctx context.Context, bundleID int64) context.Context {
	scope := store.Scope{EntidadeIDs: []int64{}}
	var userID int64
	var role string
	err := r.db.QueryRowContext(ctx,
		`SELECT u.id, u.role FROM share_bundles b JOIN users u ON u.id = b.created_by WHERE b.id = ?`, bundleID).Scan(&userID, &role)
	if err == nil {
		if role == "admin" {
			scope = store.Scope{Admin: true}
		} else if sc, err := store.NewEntidadeRepo(r.db).ScopeForUser(ctx, userID); err == nil {
			scope = sc
		}
	}
	return store.WithScope(ctx, scope)
}

// keepTopologyOptions gives every topology item that arrives WITHOUT options
// the ones the link already holds for that project, like keepIssuesFilters:
// editing a link resends its whole item set, and a client that doesn't know
// the options must not switch addresses on or off.
func (r *SecretRepo) keepTopologyOptions(ctx context.Context, bundleID int64, items []BundleItemInput) error {
	rows, err := r.db.QueryContext(ctx,
		`SELECT ref_id, selector FROM share_bundle_items WHERE bundle_id = ? AND item_type = 'topology'`, bundleID)
	if err != nil {
		return err
	}
	defer rows.Close()
	stored := map[int64]TopologySelector{}
	for rows.Next() {
		var project int64
		var raw sql.NullString
		if err := rows.Scan(&project, &raw); err != nil {
			return err
		}
		var sel TopologySelector
		if json.Unmarshal([]byte(raw.String), &sel) == nil {
			stored[project] = sel
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if items[i].Type != BundleItemTopology || items[i].Topology != nil {
			continue
		}
		if sel, ok := stored[items[i].RefID]; ok {
			items[i].Topology = &sel
		}
	}
	return nil
}

// topologySelectorJSON is the stored form of a topology item's options.
func topologySelectorJSON(sel *TopologySelector) string {
	if sel == nil {
		sel = &TopologySelector{}
	}
	b, _ := json.Marshal(sel) // one plain field: cannot fail
	return string(b)
}
