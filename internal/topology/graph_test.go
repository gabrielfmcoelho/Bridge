package topology

import (
	"reflect"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

func TestDerivedProjectEdges(t *testing.T) {
	p := int64(1)
	services := []models.Service{{ID: 10, ProjectID: &p}, {ID: 11, ProjectID: &p}, {ID: 12}}
	links := store.GraphLinks{
		ServiceHost: []store.LinkPair{{From: 10, To: 100}, {From: 11, To: 100}, {From: 11, To: 101}, {From: 12, To: 102}},
		ServiceDNS:  []store.LinkPair{{From: 10, To: 200}},
		ProjectHost: []store.LinkPair{{From: 1, To: 101}}, // direct: no derived twin
	}
	hosts := map[int64]string{100: "host-100", 101: "host-101", 102: "host-102"}
	dns := map[int64]string{200: "dns-200"}
	projects := map[int64]string{1: "project-1"}
	got := derivedProjectEdges(services, links, hosts, dns, projects)
	want := map[string]bool{"host-100>project-1": true, "dns-200>project-1": true}
	if len(got) != len(want) {
		t.Fatalf("edges = %+v, want %v", got, want)
	}
	for _, e := range got {
		if !want[e.Source+">"+e.Target] || !e.Derived || e.Label != "via service" {
			t.Errorf("unexpected edge %+v", e)
		}
	}
}

func TestServiceManager(t *testing.T) {
	for _, c := range []struct {
		svc  models.Service
		want string
	}{
		{models.Service{CoolifyResourceUUID: "abc"}, "Coolify"},
		{models.Service{CoolifyProject: "4. Trin"}, "Coolify"},
		{models.Service{OrchestratorTool: "coolify"}, "Coolify"},
		{models.Service{OrchestratorTool: "portainer"}, "portainer"},
		{models.Service{OrchestratorTool: "none"}, ""},
		{models.Service{OrchestratorTool: "manual"}, ""},
		{models.Service{}, ""},
	} {
		if got := serviceManager(c.svc); got != c.want {
			t.Errorf("serviceManager(%+v) = %q; want %q", c.svc, got, c.want)
		}
	}
}

// The project view is the app's project topology: the project, its services
// and API, their hosts and DNS, the proxy in front of the DNS and the gateway
// in front of a service — one hop, never the gateway's own host or the
// proxy's other records.
func TestProjectView(t *testing.T) {
	n := func(id, typ string) Node { return Node{ID: id, Type: typ, Label: id} }
	e := func(src, dst, label string) Edge { return Edge{Source: src, Target: dst, Label: label} }
	g := Graph{
		Nodes: []Node{n("project-1", "project"), n("project-2", "project"),
			n("service-1", "service"), n("service-2", "service"), n("service-7", "service"), n("service-9", "service"),
			n("host-1", "host"), n("host-5", "host"), n("host-6", "host"),
			n("dns-1", "dns"), n("dns-8", "dns"), n("api-1", "api")},
		Edges: []Edge{
			e("service-1", "project-1", "part of"), e("api-1", "project-1", "part of"),
			e("service-1", "host-1", "runs on"), e("service-2", "host-1", "runs on"), // service-2: a sibling on the host
			e("service-1", "dns-1", "served at"),
			e("dns-1", "host-5", "enters through"), e("dns-8", "host-5", "enters through"),
			e("service-7", "service-1", "proxies to"), e("service-7", "host-6", "runs on"),
			e("service-9", "project-2", "part of"),
		},
	}
	v, ok := ProjectView(g, 1)
	if !ok {
		t.Fatal("project-1 not found")
	}
	got := map[string]bool{}
	for _, node := range v.Nodes {
		got[node.ID] = true
	}
	want := []string{"project-1", "service-1", "api-1", "host-1", "dns-1", "host-5", "service-7"}
	if len(got) != len(want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	for _, id := range want {
		if !got[id] {
			t.Errorf("node %s missing from %v", id, got)
		}
	}
	for _, edge := range v.Edges {
		if !got[edge.Source] || !got[edge.Target] {
			t.Errorf("edge %+v leaves the view", edge)
		}
	}
	if _, ok := ProjectView(g, 99); ok {
		t.Error("a project that is not in the graph must answer ok=false")
	}
}

// What a guest gets of a node is an allowlist: a new field never leaves by
// default, and a host's address only when the link's owner asked.
func TestForGuest(t *testing.T) {
	g := Graph{Nodes: []Node{
		{ID: "host-1", Type: "host", Label: "vm", Status: "Ativa", Data: map[string]any{"hostname": "10.0.0.5", "slug": "VM-01", "hospedagem": "ETIPI", "proxy": "Novo", "future": "x"}},
		{ID: "service-1", Type: "service", Label: "api", Data: map[string]any{"container_name": "c-123", "coolify_project": "p", "manager": "Coolify", "project_id": 3}},
		{ID: "database-1", Type: "database", Label: "db", Data: map[string]any{"engine": "postgres", "db_name": "prod", "sensitivity": "high"}},
		{ID: "api-1", Type: "api", Label: "API", Data: map[string]any{"base_url": "https://x", "operation_count": 3}},
	}, Edges: []Edge{{Source: "service-1", Target: "host-1", Label: "runs on"}}}
	closed, open := ForGuest(g, false), ForGuest(g, true)
	want := []map[string]any{{"proxy": "Novo"}, {"manager": "Coolify"}, {"engine": "postgres"}, {}}
	for i, n := range closed.Nodes {
		if !reflect.DeepEqual(n.Data, want[i]) || n.Label != g.Nodes[i].Label || n.Status != g.Nodes[i].Status {
			t.Errorf("%s: data = %v, want %v (label and status kept)", n.ID, n.Data, want[i])
		}
	}
	if !reflect.DeepEqual(open.Nodes[0].Data, map[string]any{"proxy": "Novo", "hostname": "10.0.0.5"}) {
		t.Errorf("with addresses: host data = %v", open.Nodes[0].Data)
	}
	if len(closed.Edges) != 1 || g.Nodes[0].Data["slug"] != "VM-01" {
		t.Error("edges must be kept and the source graph left untouched")
	}
}
