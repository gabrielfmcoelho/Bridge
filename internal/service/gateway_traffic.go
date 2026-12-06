package service

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/signoz"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// Caller is one address that reached a backend directly, with the Bridge host
// it resolved to when exactly one live host the viewer sees has that address.
type Caller struct {
	Addr     string    `json:"addr"`
	Count    int64     `json:"count"`
	LastSeen time.Time `json:"last_seen"`
	Paths    []string  `json:"paths"`
	HostID   int64     `json:"host_id,omitempty"`
	HostSlug string    `json:"host_slug,omitempty"`
	HostName string    `json:"host_name,omitempty"`
}

// BackendTraffic is who called one backend service, through a gateway or not.
type BackendTraffic struct {
	RouteID         string   `json:"route_id"`
	Path            string   `json:"path"`
	TargetServiceID int64    `json:"target_service_id"`
	Domains         []string `json:"domains"`
	Observed        bool     `json:"observed"` // its host runs Traefik (visible to the caller) and it has domains
	ViaGateway      int64    `json:"via_gateway"`
	Direct          int64    `json:"direct"`
	Callers         []Caller `json:"callers"`             // direct only, by count desc
	Truncated       bool     `json:"truncated,omitempty"` // SigNoz answered its row limit: the counts are lower bounds
}

// trafficTimeout bounds LoadTraffic's ClickHouse queries (one per backend, in sequence).
var trafficTimeout = 30 * time.Second

// LoadTraffic counts, per distinct target service of the gateways' routes, the
// Traefik server spans of its domains that came from a gateway (the peer is a
// gateway's address) and from anywhere else.
func LoadTraffic(ctx context.Context, db *sql.DB, sig *signoz.Client, gws []Gateway, rng string) ([]BackendTraffic, error) {
	scans, err := store.NewHostScanRepo(db).LatestWithWebServer(ctx, "traefik")
	if err != nil {
		return nil, err
	}
	traefik := map[int64]bool{}
	for _, s := range scans {
		traefik[s.HostID] = true
	}
	gwAddr := map[string]bool{}
	via := []string{}
	for _, g := range gws {
		if !gwAddr[g.Address] {
			via = append(via, g.Address)
		}
		gwAddr[g.Address] = true
	}
	svcs := store.NewServiceRepo(db)
	hosts := store.NewHostRepo(db)
	resolved := map[string]*Caller{} // address → host fields, nil when unresolved
	ctx, cancel := context.WithTimeout(ctx, trafficTimeout)
	defer cancel()

	out := []BackendTraffic{}
	seen := map[int64]bool{}
	for _, g := range gws {
		for _, rt := range g.Routes {
			for _, l := range rt.Links {
				if l.TargetServiceID == 0 || seen[l.TargetServiceID] {
					continue
				}
				seen[l.TargetServiceID] = true
				bt := BackendTraffic{RouteID: rt.ID, Path: rt.Path, TargetServiceID: l.TargetServiceID, Domains: []string{}, Callers: []Caller{}}
				svc, err := svcs.Get(ctx, l.TargetServiceID)
				if err != nil {
					return nil, err
				}
				if svc != nil {
					if bt.Domains, err = ServiceDomains(ctx, db, svc.ID, svc.ExternalURL); err != nil {
						return nil, err
					}
					if bt.Domains == nil {
						bt.Domains = []string{}
					}
				}
				if bt.Observed = len(bt.Domains) > 0 && traefik[l.TargetHostID]; bt.Observed {
					peers, err := sig.Peers(ctx, bt.Domains, via, rng)
					if err != nil {
						return nil, err
					}
					bt.Truncated = len(peers) >= signoz.PeersLimit
					byAddr := map[string]*Caller{}
					for _, p := range peers {
						if gwAddr[p.Peer] {
							bt.ViaGateway += p.Count
							continue
						}
						bt.Direct += p.Count
						c := byAddr[p.Caller]
						if c == nil {
							c = &Caller{Addr: p.Caller, Paths: []string{}}
							byAddr[p.Caller] = c
						}
						c.Count += p.Count
						if p.LastSeen.After(c.LastSeen) {
							c.LastSeen = p.LastSeen
						}
						for _, path := range p.Paths {
							if len(c.Paths) < 3 && !slices.Contains(c.Paths, path) {
								c.Paths = append(c.Paths, path)
							}
						}
					}
					for addr, c := range byAddr {
						r, done := resolved[addr]
						if !done {
							if r, err = resolveCaller(ctx, db, hosts, addr); err != nil {
								return nil, err
							}
							resolved[addr] = r
						}
						if r != nil {
							c.HostID, c.HostSlug, c.HostName = r.HostID, r.HostSlug, r.HostName
						}
						bt.Callers = append(bt.Callers, *c)
					}
					sort.Slice(bt.Callers, func(i, j int) bool {
						if bt.Callers[i].Count != bt.Callers[j].Count {
							return bt.Callers[i].Count > bt.Callers[j].Count
						}
						return bt.Callers[i].Addr < bt.Callers[j].Addr
					})
				}
				out = append(out, bt)
			}
		}
	}
	return out, nil
}

// resolveCaller finds the one live host whose hostname is addr, nil when there
// are none, several, or the caller can't see it.
func resolveCaller(ctx context.Context, db *sql.DB, hosts *store.HostRepo, addr string) (*Caller, error) {
	if addr == "" {
		return nil, nil
	}
	// "Exactly one" counts hidden hosts too: counting only visible ones would
	// name the wrong host when a hidden one shares the address.
	hs, err := hosts.LiveByHostname(ctx, addr)
	if err != nil || len(hs) != 1 {
		return nil, err
	}
	ok, err := store.CanSee(ctx, db, store.AssetHost, hs[0].ID)
	if err != nil || !ok {
		return nil, err
	}
	return &Caller{HostID: hs[0].ID, HostSlug: hs[0].OficialSlug, HostName: hs[0].Nickname}, nil
}
