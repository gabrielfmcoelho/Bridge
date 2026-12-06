package service

import (
	"context"
	"database/sql"
	"net"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// Door is one way to reach a gateway backend other than through the gateway.
type Door struct {
	Kind             string `json:"kind"`     // "dns" | "proxy" | "catalog" | "origin"
	Name             string `json:"name"`     // domain, proxy site name or URL host
	Exposure         string `json:"exposure"` // "public" | "internal" | "not_probed"
	Flagged          bool   `json:"flagged"`  // Exposure == "public", whatever the kind
	DNSID            int64  `json:"dns_id,omitempty"`
	ProxyHostID      int64  `json:"proxy_host_id,omitempty"`
	ProxyHostName    string `json:"proxy_host_name,omitempty"`
	ProxyServiceName string `json:"proxy_service_name,omitempty"`
	URL              string `json:"url,omitempty"`
}

// Backend is one (route, target service) pair with the doors around it.
type Backend struct {
	RouteID           string `json:"route_id"`
	Path              string `json:"path"`
	Mode              string `json:"mode"`
	TargetHostID      int64  `json:"target_host_id,omitempty"`
	TargetServiceID   int64  `json:"target_service_id,omitempty"`
	TargetServiceName string `json:"target_service_name,omitempty"`
	Doors             []Door `json:"doors"`            // flagged first
	Reason            string `json:"reason,omitempty"` // "target_not_resolved"
}

func privateIP(ip net.IP) bool { return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() }

// doorExposure says whether a name is reachable from outside the network,
// from the record's outside view (v139).
func doorExposure(name string, rec *models.DNSRecord) string {
	name = strings.ToLower(name)
	if ip := net.ParseIP(name); strings.HasSuffix(name, ".sslip.io") || (ip != nil && privateIP(ip)) {
		return "internal"
	}
	if rec == nil || rec.ExtObservedAt == nil {
		return "not_probed"
	}
	if rec.ExtTarget == "" {
		return "internal"
	}
	for _, a := range strings.Split(rec.ExtTarget, ", ") {
		if ip := net.ParseIP(strings.TrimSpace(a)); ip == nil || !privateIP(ip) {
			return "public"
		}
	}
	return "internal"
}

// bypassHost is the lowercase host of a target or catalog URL (scheme optional).
func bypassHost(raw string) string {
	u, err := url.Parse(raw)
	if err == nil && u.Host == "" {
		u, err = url.Parse("https://" + raw)
	}
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// LoadBypass lists, for each service a gateway route reaches, the other doors
// to it and flags the public ones. Every repo read filters by visibility, so a
// hidden record is never read; a door that points at one stays listed, judged
// by its name alone (dropping it would reveal the hidden record).
func LoadBypass(ctx context.Context, db *sql.DB, gws []Gateway, apis []models.APICatalog) ([]Backend, error) {
	dnsRepo, svcRepo, wr := store.NewDNSRepo(db), store.NewServiceRepo(db), store.NewWebRouteRepo(db)
	apiByID := map[int64]models.APICatalog{}
	for _, a := range apis {
		apiByID[a.ID] = a
	}
	out := []Backend{}
	own := map[string]bool{}    // every gateway's own names
	gwHosts := map[int64]bool{} // and hosts: their rows are the gateways, not doors
	for _, g := range gws {
		gwHosts[g.HostID] = true
		for _, r := range g.Routes {
			for _, h := range r.Hosts {
				own[strings.ToLower(h)] = true
				if n, _ := LinkableName(h); n != "" {
					own[n] = true
				}
			}
		}
	}
	c := &bypassCache{dns: dnsRepo, svc: svcRepo, wr: wr, in: map[int64][]store.WebRouteView{}, outb: map[int64][]store.WebRouteView{},
		ids: map[int64][]int64{}, recs: map[int64]*models.DNSRecord{}}
	for _, g := range gws {
		for _, r := range g.Routes {
			seen := map[int64]bool{}
			var bs []Backend
			for _, l := range r.Links {
				if l.TargetServiceID == 0 || seen[l.TargetServiceID] {
					continue
				}
				seen[l.TargetServiceID] = true
				b := Backend{RouteID: r.ID, Path: r.Path, Mode: r.Mode, TargetHostID: l.TargetHostID,
					TargetServiceID: l.TargetServiceID, TargetServiceName: l.TargetServiceName, Doors: []Door{}}
				var err error
				if b.Doors, err = bypassDoors(ctx, c, gwHosts, r, apiByID[r.APIID], b, own); err != nil {
					return nil, err
				}
				bs = append(bs, b)
			}
			if len(bs) == 0 {
				bs = []Backend{{RouteID: r.ID, Path: r.Path, Mode: r.Mode, Doors: []Door{}, Reason: "target_not_resolved"}}
			}
			out = append(out, bs...)
		}
	}
	return out, nil
}

// bypassCache memoises reads within one LoadBypass call: routes share targets.
type bypassCache struct {
	dns      *store.DNSRepo
	svc      *store.ServiceRepo
	wr       *store.WebRouteRepo
	in, outb map[int64][]store.WebRouteView
	ids      map[int64][]int64
	recs     map[int64]*models.DNSRecord
}

func (c *bypassCache) dnsIDs(ctx context.Context, svc int64) ([]int64, error) {
	if v, ok := c.ids[svc]; ok {
		return v, nil
	}
	v, err := c.svc.DNSIDs(ctx, svc)
	if err == nil {
		c.ids[svc] = v
	}
	return v, err
}

func (c *bypassCache) record(ctx context.Context, id int64) (*models.DNSRecord, error) {
	if v, ok := c.recs[id]; ok {
		return v, nil
	}
	v, err := c.dns.Get(ctx, id)
	if err == nil {
		c.recs[id] = v
	}
	return v, err
}

func (c *bypassCache) routes(ctx context.Context, host int64) ([]store.WebRouteView, error) {
	if v, ok := c.in[host]; ok {
		return append(append([]store.WebRouteView{}, v...), c.outb[host]...), nil
	}
	in, err := c.wr.Inbound(ctx, host)
	if err != nil {
		return nil, err
	}
	outb, err := c.wr.Outbound(ctx, host)
	if err != nil {
		return nil, err
	}
	c.in[host], c.outb[host] = in, outb
	return append(append([]store.WebRouteView{}, in...), outb...), nil
}

func bypassDoors(ctx context.Context, c *bypassCache, gwHosts map[int64]bool, r GatewayRoute, api models.APICatalog, b Backend, own map[string]bool) ([]Door, error) {
	origins := map[string]bool{}
	for _, t := range r.Targets {
		if h := bypassHost(t); h != "" {
			origins[h] = true
		}
	}
	doors := []Door{}
	add := func(d Door) {
		if own[strings.ToLower(d.Name)] || slices.ContainsFunc(doors, func(x Door) bool { return x.Kind == d.Kind && x.Name == d.Name }) {
			return
		}
		d.Flagged = d.Exposure == "public"
		doors = append(doors, d)
	}

	ids, err := c.dnsIDs(ctx, b.TargetServiceID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		rec, err := c.record(ctx, id)
		if err != nil {
			return nil, err
		}
		if rec == nil {
			continue
		}
		name := strings.ToLower(rec.Domain)
		kind := "dns"
		if origins[name] {
			kind = "origin"
		}
		add(Door{Kind: kind, Name: name, Exposure: doorExposure(name, rec), DNSID: rec.ID})
	}

	if b.TargetHostID != 0 {
		rows, err := c.routes(ctx, b.TargetHostID)
		if err != nil {
			return nil, err
		}
		for _, l := range rows {
			if l.TargetServiceID != b.TargetServiceID || gwHosts[l.ProxyHostID] {
				continue
			}
			name := l.ServerName
			if name == "" {
				name = l.ProxyHostName
			}
			// The backend's own Traefik serving its origin name is that origin, not another proxy.
			if l.ProxyHostID == b.TargetHostID && slices.ContainsFunc(doors, func(x Door) bool { return x.Kind == "origin" && x.Name == strings.ToLower(name) }) {
				continue
			}
			var rec *models.DNSRecord
			var err error
			if l.DNSID != 0 {
				rec, err = c.record(ctx, l.DNSID)
			} else if l.ServerName != "" {
				rec, err = c.dns.GetByDomain(ctx, l.ServerName)
			}
			if err != nil {
				return nil, err
			}
			exposure := doorExposure(name, rec)
			add(Door{Kind: "proxy", Name: name, Exposure: exposure, DNSID: l.DNSID, ProxyHostID: l.ProxyHostID,
				ProxyHostName: l.ProxyHostName, ProxyServiceName: l.ProxyServiceName})
		}
	}

	for _, raw := range append([]string{api.BaseURL}, urlsOf(api)...) {
		host := bypassHost(raw)
		if raw == "" || host == "" || own[host] {
			continue
		}
		rec, err := c.dns.GetByDomain(ctx, host)
		if err != nil {
			return nil, err
		}
		d := Door{Kind: "catalog", Name: host, Exposure: doorExposure(host, rec), URL: raw}
		if rec != nil {
			d.DNSID = rec.ID
		}
		add(d)
	}
	sort.SliceStable(doors, func(i, j int) bool { return doors[i].Flagged && !doors[j].Flagged })
	return doors, nil
}
