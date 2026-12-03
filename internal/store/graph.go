package store

import (
	"context"
	"database/sql"
)

// LinkPair is one row of a two-column link table: (from, to).
type LinkPair struct{ From, To int64 }

// GraphLinks holds every two-column link table between inventory assets. The
// topology graph draws edges from it, and list endpoints enrich a page of rows
// from it instead of querying links per row.
type GraphLinks struct {
	DNSHost        []LinkPair // dns_id -> host_id
	ServiceHost    []LinkPair // service_id -> host_id
	ServiceDNS     []LinkPair // service_id -> dns_id
	ProjectHost    []LinkPair // project_id -> host_id
	ServiceDepends []LinkPair // service_id -> depends_on_id
	ProjectDNS     []LinkPair // project_id -> dns_id
	APIService     []LinkPair // api_id -> service_id
	APIConsumer    []LinkPair // api_id -> consumer service_id
	APIProject     []LinkPair // api_id -> project_id
	DBInstance     []LinkPair // database_id -> instance service_id
	DBConsumer     []LinkPair // database_id -> consumer service_id
	DBProject      []LinkPair // database_id -> project_id
	ServiceProxies []LinkPair // web_routes: proxy service_id -> target service_id
	HostProxies    []LinkPair // web_routes: proxy host_id -> target host_id (another host)
	DNSProxyHost   []LinkPair // dns_id -> the host its proxy alias stands for
}

// ByFrom groups pairs as from -> []to.
func ByFrom(pairs []LinkPair) map[int64][]int64 {
	m := make(map[int64][]int64)
	for _, p := range pairs {
		m[p.From] = append(m[p.From], p.To)
	}
	return m
}

// ByTo groups pairs as to -> []from.
func ByTo(pairs []LinkPair) map[int64][]int64 {
	m := make(map[int64][]int64)
	for _, p := range pairs {
		m[p.To] = append(m[p.To], p.From)
	}
	return m
}

// GraphRepo reads the graph's edges in one query per link table, instead of
// one query per entity (the per-id HostIDs/DNSIDs helpers made /api/graph
// issue ~1k round-trips). Rows are unscoped, so a caller drops invisible ends
// itself: graph edges need both ends in the scoped node maps, and list
// enrichment, keyed by the listed row's own id, filters the other end with
// VisibleSet + KeepVisible (a shared row links the other side's assets).
// Links from soft-deleted services/projects are dropped where a count reads
// them (DNS list), matching ServiceRepo.CountsByHost.
type GraphRepo struct{ db *sql.DB }

func NewGraphRepo(db *sql.DB) *GraphRepo { return &GraphRepo{db: db} }

func (r *GraphRepo) Links(ctx context.Context) (GraphLinks, error) {
	var g GraphLinks
	for _, q := range []struct {
		dst  *[]LinkPair
		from string
	}{
		{&g.DNSHost, `SELECT l.dns_id, l.host_id FROM dns_host_links l JOIN dns_records d ON d.id = l.dns_id WHERE d.deleted_at IS NULL`},
		{&g.ServiceHost, `SELECT service_id, host_id FROM service_host_links`},
		{&g.ServiceDNS, `SELECT l.service_id, l.dns_id FROM service_dns_links l JOIN services s ON s.id = l.service_id JOIN dns_records d ON d.id = l.dns_id WHERE s.deleted_at IS NULL AND d.deleted_at IS NULL`},
		{&g.ProjectHost, `SELECT project_id, host_id FROM project_host_links`},
		{&g.ServiceDepends, `SELECT service_id, depends_on_id FROM service_dependencies`},
		{&g.ProjectDNS, `SELECT l.project_id, l.dns_id FROM project_dns_links l JOIN projects p ON p.id = l.project_id JOIN dns_records d ON d.id = l.dns_id WHERE p.deleted_at IS NULL AND d.deleted_at IS NULL`},
		{&g.APIService, `SELECT api_id, service_id FROM api_service_links`},
		{&g.APIConsumer, `SELECT api_id, service_id FROM api_consumer_links`},
		{&g.APIProject, `SELECT api_id, project_id FROM api_project_links`},
		{&g.DBInstance, `SELECT id, instance_service_id FROM databases WHERE instance_service_id IS NOT NULL AND deleted_at IS NULL`},
		{&g.DBConsumer, `SELECT database_id, service_id FROM database_consumer_links`},
		{&g.DBProject, `SELECT database_id, project_id FROM database_project_links`},
		{&g.ServiceProxies, `SELECT DISTINCT proxy_service_id, target_service_id FROM web_routes WHERE proxy_service_id IS NOT NULL AND target_service_id IS NOT NULL AND proxy_service_id <> target_service_id`},
		{&g.HostProxies, `SELECT DISTINCT proxy_host_id, target_host_id FROM web_routes WHERE target_host_id IS NOT NULL AND target_host_id <> proxy_host_id`},
		// A proxy alias stands for a host when one of its targets is that
		// host's address (hosts.hostname): the record's proxy (dnsProxyExpr)
		// names the alias, the alias's targets name the machine.
		{&g.DNSProxyHost, `SELECT DISTINCT dns_records.id, h.id FROM dns_records
			JOIN dns_proxy_aliases pa ON pa.alias = ` + dnsProxyExpr + `
			JOIN hosts h ON lower(h.hostname) = pa.target
			WHERE dns_records.deleted_at IS NULL`},
	} {
		rows, err := r.db.QueryContext(ctx, q.from)
		if err != nil {
			return g, err
		}
		for rows.Next() {
			var p LinkPair
			if err := rows.Scan(&p.From, &p.To); err != nil {
				rows.Close()
				return g, err
			}
			*q.dst = append(*q.dst, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return g, err
		}
	}
	return g, nil
}
