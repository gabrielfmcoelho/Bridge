package topology

import "fmt"

// Edge labels a focused view follows one hop further (frontend twin:
// ENTERS_THROUGH / PROXIES_TO in src/lib/topology.ts).
const (
	entersThrough = "enters through"
	proxiesTo     = "proxies to"
)

// ProjectView is what a project's topology page shows: the project and what
// links to it, the hosts and DNS records of its services, then what stands in
// front of those — the proxy host of each DNS record and the service proxying
// to each service. A host's other services stay out (collapsed in the app).
// The Go twin of focusSet in frontend/src/lib/topology.ts for a project focus:
// change both. ok is false when g has no such project.
func ProjectView(g Graph, projectID int64) (view Graph, ok bool) {
	focus := fmt.Sprintf("project-%d", projectID)
	kind := make(map[string]string, len(g.Nodes))
	for _, n := range g.Nodes {
		kind[n.ID] = n.Type
	}
	if kind[focus] != "project" {
		return Graph{Nodes: []Node{}, Edges: []Edge{}}, false
	}
	adj := map[string][]string{}
	front := map[string][]string{} // node → the nodes standing in front of it
	for _, e := range g.Edges {
		if kind[e.Source] == "" || kind[e.Target] == "" {
			continue
		}
		adj[e.Source] = append(adj[e.Source], e.Target)
		adj[e.Target] = append(adj[e.Target], e.Source)
		switch {
		case e.Label == entersThrough:
			front[e.Source] = append(front[e.Source], e.Target)
		case e.Label == proxiesTo && kind[e.Source] == "service":
			front[e.Target] = append(front[e.Target], e.Source)
		}
	}
	keep := map[string]bool{focus: true}
	for _, n := range adj[focus] {
		keep[n] = true
	}
	for _, svc := range adj[focus] {
		if kind[svc] != "service" {
			continue
		}
		for _, n := range adj[svc] {
			if kind[n] == "host" || kind[n] == "dns" {
				keep[n] = true
			}
		}
	}
	shown := make([]string, 0, len(keep))
	for id := range keep {
		shown = append(shown, id)
	}
	for _, id := range shown {
		for _, n := range front[id] {
			keep[n] = true
		}
	}
	view = Graph{Nodes: []Node{}, Edges: []Edge{}}
	for _, n := range g.Nodes {
		if keep[n.ID] {
			view.Nodes = append(view.Nodes, n)
		}
	}
	for _, e := range g.Edges {
		if keep[e.Source] && keep[e.Target] {
			view.Edges = append(view.Edges, e)
		}
	}
	return view, true
}

// guestData is the node data a share link may carry, per node type: an
// allowlist, so a field the app's graph gains later stays in by default.
// Never here: slugs and ids into Bridge, container names, URLs, database
// names and sensitivity.
var guestData = map[string][]string{
	"host":     {"proxy"},
	"dns":      {"has_https"},
	"service":  {"manager"},
	"database": {"engine"},
}

// ForGuest strips a graph to what leaves Bridge on a share link: each node's
// name, kind and status, the relations, and the guestData fields. A host's
// address goes along only when the link's owner asked (addresses).
func ForGuest(g Graph, addresses bool) Graph {
	out := Graph{Nodes: make([]Node, 0, len(g.Nodes)), Edges: g.Edges}
	if out.Edges == nil {
		out.Edges = []Edge{}
	}
	for _, n := range g.Nodes {
		data := map[string]any{}
		for _, key := range guestData[n.Type] {
			if v, ok := n.Data[key]; ok {
				data[key] = v
			}
		}
		if addresses && n.Type == "host" {
			if v, ok := n.Data["hostname"]; ok {
				data["hostname"] = v
			}
		}
		n.Data = data
		out.Nodes = append(out.Nodes, n)
	}
	return out
}
