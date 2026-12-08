package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// GatewayRoute is one scanned APISIX route with the web_routes rows the
// gateway host recorded for it and the catalog API it fronts.
type GatewayRoute struct {
	sshtest.APISIXRoute
	Path    string               `json:"path"` // gatewayPath(URIs)
	APIID   int64                `json:"api_id,omitempty"`
	APIName string               `json:"api_name,omitempty"`
	Links   []store.WebRouteView `json:"links"` // the gateway host's web_routes rows for this route
}

// Gateway is one APISIX node as the host's latest scan saw it.
type Gateway struct {
	HostID      int64          `json:"host_id"`
	HostSlug    string         `json:"host_slug"`
	HostName    string         `json:"host_name"`
	Address     string         `json:"address"`
	ScannedAt   time.Time      `json:"scanned_at"`
	Version     string         `json:"version,omitempty"`
	Error       string         `json:"error,omitempty"`
	Warnings    []string       `json:"warnings,omitempty"`
	Unlinked    int            `json:"unlinked,omitempty"`
	NeedsRescan bool           `json:"needs_rescan"` // apisix node readable but RouteList nil
	Routes      []GatewayRoute `json:"routes"`
}

type APIRef struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
}

type GatewayGaps struct {
	APIsNotBehind    []APIRef       `json:"apis_not_behind"`
	RoutesWithoutAPI []GatewayRoute `json:"routes_without_api"`
	HandMade         []GatewayRoute `json:"hand_made"`
}

// LoadGateways builds one Gateway per apisix web server in the latest scans
// the caller can see, and returns the catalog list it matched them against.
func LoadGateways(ctx context.Context, db *sql.DB) ([]Gateway, []models.APICatalog, error) {
	scans, err := store.NewHostScanRepo(db).LatestWithWebServer(ctx, "apisix")
	if err != nil {
		return nil, nil, err
	}
	apis, err := store.NewAPICatalogRepo(db).List(ctx, models.APICatalogFilter{})
	if err != nil {
		return nil, nil, err
	}
	wr := store.NewWebRouteRepo(db)
	gws := []Gateway{}
	for _, s := range scans {
		var scan struct {
			WebServers []sshtest.WebServer `json:"web_servers"`
		}
		if json.Unmarshal([]byte(s.Data), &scan) != nil {
			continue
		}
		var links []store.WebRouteView
		var linksLoaded bool // one query per host, however many nodes it runs
		for _, ws := range scan.WebServers {
			if ws.Kind != "apisix" {
				continue
			}
			g := Gateway{HostID: s.HostID, HostSlug: s.HostSlug, HostName: s.HostName, Address: s.Address,
				ScannedAt: s.ScannedAt, Error: ws.Error, Routes: []GatewayRoute{}}
			if n := ws.APISIX; n != nil {
				g.Version, g.Warnings, g.Unlinked = n.Version, n.Warnings, n.Unlinked
				g.NeedsRescan = ws.Error == "" && n.RouteList == nil
				if len(n.RouteList) > 0 && !linksLoaded {
					if links, err = wr.Outbound(ctx, s.HostID); err != nil {
						return nil, nil, err
					}
					linksLoaded = true
				}
				for _, r := range n.RouteList {
					gr := GatewayRoute{APISIXRoute: r, Path: gatewayPath(r), Links: []store.WebRouteView{}}
					// web_routes keeps LinkableName(host), "" for a name it rejects ("_", wildcards).
					names := []string{""}
					if len(r.Hosts) > 0 {
						names = names[:0]
						for _, h := range r.Hosts {
							n, _ := LinkableName(h)
							names = append(names, n)
						}
					}
					for _, l := range links {
						if slices.Contains(names, l.ServerName) && slices.Contains(r.URIs, l.Path) {
							gr.Links = append(gr.Links, l)
						}
					}
					apiPath := gr.Path
					if r.Mode == sshtest.APISIXModePublic {
						apiPath = strings.TrimSuffix(apiPath, "/docs") // the docs of the API at the prefix
					}
					if id, name := matchAPI(r.Hosts, apiPath, apis); id != 0 {
						gr.APIID, gr.APIName = id, name
					}
					g.Routes = append(g.Routes, gr)
				}
			}
			gws = append(gws, g)
		}
	}
	return gws, apis, nil
}

// gatewayPath is the route's public path: its shortest URI minus a trailing "/*".
// A public route shows as its /docs page: it may also open the bare prefix, which
// would read as a second copy of the token route.
func gatewayPath(r sshtest.APISIXRoute) string {
	best := ""
	for i, u := range r.URIs {
		if r.Mode == sshtest.APISIXModePublic && strings.HasSuffix(u, "/docs") {
			return u
		}
		if i == 0 || len(u) < len(best) {
			best = u
		}
	}
	return strings.TrimSuffix(best, "/*")
}

// matchAPI finds the catalog API a route fronts: one of its URLs sits on one
// of the route's hosts under the route's path. An exact path wins, else the
// shortest URL path; a tie, no hosts or an empty path match nothing.
func matchAPI(hosts []string, path string, apis []models.APICatalog) (int64, string) {
	path = strings.TrimSuffix(path, "/")
	if len(hosts) == 0 || path == "" {
		return 0, ""
	}
	var bestID int64
	var bestName string
	bestRank, tie := -1, false // rank: 0 = exact path, else URL path length
	for _, a := range apis {
		rank := -1
		for _, raw := range append([]string{a.BaseURL}, urlsOf(a)...) {
			u, err := url.Parse(raw)
			if err == nil && u.Host == "" { // the catalog stores base_url as typed, scheme or not
				u, err = url.Parse("https://" + raw)
			}
			if err != nil || !slices.ContainsFunc(hosts, func(h string) bool { return strings.EqualFold(h, u.Hostname()) }) {
				continue
			}
			p := strings.TrimSuffix(u.Path, "/")
			if p != path && !strings.HasPrefix(p, path+"/") {
				continue
			}
			r := len(p)
			if p == path {
				r = 0
			}
			if rank < 0 || r < rank {
				rank = r
			}
		}
		switch {
		case rank < 0:
		case bestRank < 0 || rank < bestRank:
			bestID, bestName, bestRank, tie = a.ID, a.Name, rank, false
		case rank == bestRank:
			tie = true
		}
	}
	if tie || bestRank < 0 {
		return 0, ""
	}
	return bestID, bestName
}

func urlsOf(a models.APICatalog) []string {
	out := make([]string, len(a.URLs))
	for i, u := range a.URLs {
		out[i] = u.URL
	}
	return out
}

// Gaps compares the gateways with the catalog.
func Gaps(gws []Gateway, apis []models.APICatalog) GatewayGaps {
	g := GatewayGaps{APIsNotBehind: []APIRef{}, RoutesWithoutAPI: []GatewayRoute{}, HandMade: []GatewayRoute{}}
	behind := map[int64]bool{}
	for _, gw := range gws {
		for _, r := range gw.Routes {
			if r.APIID != 0 {
				if !r.Disabled { // a disabled route fronts nothing
					behind[r.APIID] = true
				}
			} else if r.Mode != sshtest.APISIXModePublic && r.Mode != sshtest.APISIXModeKeycloak {
				g.RoutesWithoutAPI = append(g.RoutesWithoutAPI, r)
			}
			if !r.Managed {
				g.HandMade = append(g.HandMade, r)
			}
		}
	}
	for _, a := range apis {
		if a.Origem != models.APIOrigemExterna && !behind[a.ID] {
			g.APIsNotBehind = append(g.APIsNotBehind, APIRef{ID: a.ID, Name: a.Name, BaseURL: a.BaseURL})
		}
	}
	return g
}
