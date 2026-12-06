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
	Flagged          bool   `json:"flagged"`  // Exposure == "public" && Kind != "origin"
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
// to it and flags the public ones. Every record, host and service it names is
// one the caller sees: the repos filter, and a door whose record is hidden is
// not listed.
func LoadBypass(ctx context.Context, db *sql.DB, gws []Gateway, apis []models.APICatalog) ([]Backend, error) {
	dnsRepo, svcRepo, wr := store.NewDNSRepo(db), store.NewServiceRepo(db), store.NewWebRouteRepo(db)
	apiByID := map[int64]models.APICatalog{}
	for _, a := range apis {
		apiByID[a.ID] = a
	}
	out := []Backend{}
	for _, g := range gws {
		own := map[string]bool{} // the gateway's own names
		for _, r := range g.Routes {
			for _, h := range r.Hosts {
				own[strings.ToLower(h)] = true
				if n, _ := LinkableName(h); n != "" {
					own[n] = true
				}
			}
		}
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
				if b.Doors, err = bypassDoors(ctx, dnsRepo, svcRepo, wr, g, r, apiByID[r.APIID], b, own); err != nil {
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

func bypassDoors(ctx context.Context, dnsRepo *store.DNSRepo, svcRepo *store.ServiceRepo, wr *store.WebRouteRepo,
	g Gateway, r GatewayRoute, api models.APICatalog, b Backend, own map[string]bool) ([]Door, error) {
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
		d.Flagged = d.Exposure == "public" && d.Kind != "origin"
		doors = append(doors, d)
	}

	ids, err := svcRepo.DNSIDs(ctx, b.TargetServiceID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		rec, err := dnsRepo.Get(ctx, id)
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
		in, err := wr.Inbound(ctx, b.TargetHostID)
		if err != nil {
			return nil, err
		}
		outb, err := wr.Outbound(ctx, b.TargetHostID)
		if err != nil {
			return nil, err
		}
		for _, l := range append(in, outb...) {
			if l.TargetServiceID != b.TargetServiceID || l.ProxyHostID == g.HostID {
				continue
			}
			name := l.ServerName
			if name == "" {
				name = l.ProxyHostName
			}
			exposure := doorExposure(name, nil)
			if l.DNSID != 0 {
				rec, err := dnsRepo.Get(ctx, l.DNSID)
				if err != nil {
					return nil, err
				}
				if rec != nil {
					exposure = doorExposure(name, rec)
				}
			}
			add(Door{Kind: "proxy", Name: name, Exposure: exposure, DNSID: l.DNSID, ProxyHostID: l.ProxyHostID,
				ProxyHostName: l.ProxyHostName, ProxyServiceName: l.ProxyServiceName})
		}
	}

	for _, raw := range append([]string{api.BaseURL}, urlsOf(api)...) {
		host := bypassHost(raw)
		if raw == "" || host == "" || own[host] {
			continue
		}
		rec, err := dnsRepo.GetByDomain(ctx, host)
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
