// Package topology builds the inventory graph (GET /api/graph) and the views
// of it that leave the app: a project's topology on a share link.
package topology

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// Graph is the wire shape of GET /api/graph.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node is one asset: id "<type>-<id>", type host | dns | project | service |
// api | database.
type Node struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Label  string         `json:"label"`
	Status string         `json:"status,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
}

type Edge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label"`
	// Derived edges are not stored: host/DNS → project reached through one of
	// the project's services (the same rule the project page uses).
	Derived bool `json:"derived,omitempty"`
}

// Build assembles the inventory graph the caller may see: hosts, DNS records,
// projects, services, APIs and databases as nodes (each read through its
// repo, so ctx's entidade scope applies), and an edge only between two nodes
// that are both in it — an invisible asset never leaks through a link.
func Build(ctx context.Context, db *sql.DB) (Graph, error) {
	nodes := []Node{}
	edges := []Edge{}

	// Hosts. A host whose address is a proxy alias's target is that proxy.
	aliases, _ := store.NewDNSRepo(db).ProxyAliases(ctx)
	proxyByAddr := make(map[string]string, len(aliases))
	for _, a := range aliases {
		proxyByAddr[a.Target] = a.Alias
	}
	hosts, _ := store.NewHostRepo(db).List(ctx, models.HostFilter{})
	hostIDMap := make(map[int64]string)
	for _, host := range hosts {
		nid := fmt.Sprintf("host-%d", host.ID)
		hostIDMap[host.ID] = nid
		data := map[string]any{
			"hostname":   host.Hostname,
			"hospedagem": host.Hospedagem,
			"slug":       host.OficialSlug,
		}
		if alias := proxyByAddr[strings.ToLower(strings.TrimSpace(host.Hostname))]; alias != "" {
			data["proxy"] = alias
		}
		nodes = append(nodes, Node{
			ID:     nid,
			Type:   "host",
			Label:  host.Nickname,
			Status: host.Situacao,
			Data:   data,
		})
	}

	// DNS records
	dnsRecords, _ := store.NewDNSRepo(db).List(ctx)
	dnsIDMap := make(map[int64]string)
	for _, dns := range dnsRecords {
		nid := fmt.Sprintf("dns-%d", dns.ID)
		dnsIDMap[dns.ID] = nid
		nodes = append(nodes, Node{
			ID:     nid,
			Type:   "dns",
			Label:  dns.Domain,
			Status: dns.Situacao,
			Data: map[string]any{
				"has_https": dns.HasHTTPS,
			},
		})

	}

	// Projects
	projects, _ := store.NewProjectRepo(db).List(ctx)
	projectIDMap := make(map[int64]string)
	for _, p := range projects {
		nid := fmt.Sprintf("project-%d", p.ID)
		projectIDMap[p.ID] = nid
		nodes = append(nodes, Node{
			ID:     nid,
			Type:   "project",
			Label:  p.Name,
			Status: p.Situacao,
		})
	}

	// Services
	services, _ := store.NewServiceRepo(db).List(ctx)
	serviceIDMap := make(map[int64]string)
	for _, svc := range services {
		nid := fmt.Sprintf("service-%d", svc.ID)
		serviceIDMap[svc.ID] = nid
		nodes = append(nodes, Node{
			ID:    nid,
			Type:  "service",
			Label: svc.Nickname,
			Data: map[string]any{
				"technology_stack":       svc.TechnologyStack,
				"developed_by":           svc.DevelopedBy,
				"is_external_dependency": svc.IsExternalDependency,
				"container_name":         svc.ContainerName,
				"source":                 svc.Source,
				"coolify_project":        svc.CoolifyProject,
				"coolify_environment":    svc.CoolifyEnvironment,
				"coolify_stack":          svc.CoolifyStack,
				"manager":                serviceManager(svc),
				"project_id":             svc.ProjectID,
			},
		})

		// Service -> Project edge
		if svc.ProjectID != nil {
			if target, ok := projectIDMap[*svc.ProjectID]; ok {
				edges = append(edges, Edge{Source: nid, Target: target, Label: "part of"})
			}
		}

	}

	// APIs (the Atlas catalog). Listed through VisibleExpr like the rest, so
	// only visible APIs become nodes; List already drops trashed ones.
	apis, _ := store.NewAPICatalogRepo(db).List(ctx, models.APICatalogFilter{})
	apiIDMap := make(map[int64]string)
	for _, a := range apis {
		nid := fmt.Sprintf("api-%d", a.ID)
		apiIDMap[a.ID] = nid
		nodes = append(nodes, Node{
			ID:    nid,
			Type:  "api",
			Label: a.Name,
			Data: map[string]any{
				"operation_count": a.OperationCount,
				"base_url":        a.BaseURL,
			},
		})
	}

	// Databases (Atlas catalogue), scoped like the rest.
	dbs, _ := store.NewDatabaseRepo(db).List(ctx, models.DatabaseFilter{})
	dbIDMap := make(map[int64]string)
	for _, d := range dbs {
		nid := fmt.Sprintf("database-%d", d.ID)
		dbIDMap[d.ID] = nid
		nodes = append(nodes, Node{
			ID:    nid,
			Type:  "database",
			Label: d.Name,
			Data: map[string]any{
				"engine":      d.Engine,
				"db_name":     d.DBName,
				"environment": d.Environment,
				"sensitivity": d.Sensitivity,
				"external":    d.InstanceServiceID == nil,
			},
		})
	}

	// Link-table edges: one query per table. An edge is drawn only when both
	// ends are in the scoped node maps above, so invisible assets never leak.
	links, err := store.NewGraphRepo(db).Links(ctx)
	if err != nil {
		return Graph{}, err
	}
	addEdges := func(pairs []store.LinkPair, from, to map[int64]string, label string) {
		for _, p := range pairs {
			src, ok1 := from[p.From]
			dst, ok2 := to[p.To]
			if ok1 && ok2 {
				edges = append(edges, Edge{Source: src, Target: dst, Label: label})
			}
		}
	}
	addEdges(links.DNSHost, dnsIDMap, hostIDMap, "points to")
	addEdges(links.ServiceHost, serviceIDMap, hostIDMap, "runs on")
	addEdges(links.ServiceDNS, serviceIDMap, dnsIDMap, "served at")
	// Stored project -> host; drawn host -> project, as before.
	for _, p := range links.ProjectHost {
		src, ok1 := hostIDMap[p.To]
		dst, ok2 := projectIDMap[p.From]
		if ok1 && ok2 {
			edges = append(edges, Edge{Source: src, Target: dst, Label: "part of"})
		}
	}
	// Stored project -> dns; drawn dns -> project, like hosts.
	for _, p := range links.ProjectDNS {
		src, ok1 := dnsIDMap[p.To]
		dst, ok2 := projectIDMap[p.From]
		if ok1 && ok2 {
			edges = append(edges, Edge{Source: src, Target: dst, Label: "part of"})
		}
	}
	addEdges(links.ServiceDepends, serviceIDMap, serviceIDMap, "depends on")
	addEdges(links.APIService, apiIDMap, serviceIDMap, "served by")
	addEdges(links.APIConsumer, apiIDMap, serviceIDMap, "consumed by")
	addEdges(links.APIProject, apiIDMap, projectIDMap, "part of")
	addEdges(links.DBInstance, dbIDMap, serviceIDMap, "runs on")
	addEdges(links.DBConsumer, dbIDMap, serviceIDMap, "consumed by")
	addEdges(links.DBProject, dbIDMap, projectIDMap, "part of")
	// Directed (proxy -> backend), from the scans' web routes.
	addEdges(links.ServiceProxies, serviceIDMap, serviceIDMap, "proxies to")
	addEdges(links.HostProxies, hostIDMap, hostIDMap, "proxies to")
	// The entry point in front of a name: its proxy alias's machine.
	addEdges(links.DNSProxyHost, dnsIDMap, hostIDMap, "enters through")
	edges = append(edges, derivedProjectEdges(services, links, hostIDMap, dnsIDMap, projectIDMap)...)

	return Graph{Nodes: nodes, Edges: edges}, nil
}

// serviceManager names what runs a service's lifecycle, for the topology's
// "manager" grouping: Coolify when its sync knows the resource, else the
// orchestrator tool someone set by hand ("none" and "manual" manage nothing).
func serviceManager(s models.Service) string {
	tool := strings.ToLower(strings.TrimSpace(s.OrchestratorTool))
	switch {
	case s.CoolifyResourceUUID != "" || s.CoolifyProject != "" || tool == "coolify":
		return "Coolify"
	case tool != "" && tool != "none" && tool != "manual":
		return s.OrchestratorTool
	}
	return ""
}

// derivedProjectEdges draws host → project and dns → project for the hosts
// and DNS records of a project's services that have no direct link to it —
// what the project page already lists as the project's hosts/DNS.
func derivedProjectEdges(services []models.Service, links store.GraphLinks, hostIDs, dnsIDs, projectIDs map[int64]string) []Edge {
	direct := map[[2]string]bool{}
	for _, p := range links.ProjectHost {
		direct[[2]string{hostIDs[p.To], projectIDs[p.From]}] = true
	}
	for _, p := range links.ProjectDNS {
		direct[[2]string{dnsIDs[p.To], projectIDs[p.From]}] = true
	}
	svcHosts, svcDNS := store.ByFrom(links.ServiceHost), store.ByFrom(links.ServiceDNS)
	var out []Edge
	add := func(src string, ok bool, dst string) {
		if !ok || direct[[2]string{src, dst}] {
			return
		}
		direct[[2]string{src, dst}] = true
		out = append(out, Edge{Source: src, Target: dst, Label: "via service", Derived: true})
	}
	for _, svc := range services {
		if svc.ProjectID == nil {
			continue
		}
		dst, ok := projectIDs[*svc.ProjectID]
		if !ok {
			continue
		}
		for _, h := range svcHosts[svc.ID] {
			src, okh := hostIDs[h]
			add(src, okh, dst)
		}
		for _, d := range svcDNS[svc.ID] {
			src, okd := dnsIDs[d]
			add(src, okd, dst)
		}
	}
	return out
}
