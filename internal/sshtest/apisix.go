package sshtest

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// apisixInnerScript is webInnerScript's APISIX part (it reuses $T and P).
// Each running APISIX node — an OpenResty master whose -p prefix holds an
// apisix/ directory — is asked its Control API on localhost (the address is
// read from the generated nginx.conf; it needs no key, unlike the Admin API,
// whose key sits in conf/config.yaml and is never read). resty, which every
// APISIX ships, fetches and keeps only where each route goes, its id and name,
// the names of its plugins and whether its managed-by label says
// gateway-bootstrap: a route's plugin config can hold secrets (client
// secrets, keys, Lua bodies), so it never leaves the VM. Output: "@prefix",
// "@version", then "@routes|@upstreams|@services <json>", or "@error …".
// Images without ps are read through /proc.
//
// The three lists are fetched at once, 2 s each: a container gets 6 s for the
// whole web probe, and on the SEAD gateway the upstream list did not come
// back (24 routes, no upstream). An upstream a route names that the list
// didn't bring is asked for by id; what still fails is said in "@warn …"
// lines, kept on the node, instead of reading as "no upstream".
const apisixInnerScript = `for p in $({ ps -eo args= 2>/dev/null || for f in /proc/[0-9]*/cmdline; do tr '\0' ' ' <"$f" 2>/dev/null; echo; done; } | sed -n 's/^nginx: master process .* -p \([^ ]*\).*/\1/p' | sort -u); do
  p=${p%/}; [ -d "$p/apisix" ] && [ -f "$p/conf/nginx.conf" ] || continue
  P apisix; echo "@prefix $p"
  a=$(awk '$1 == "listen" {l=$2} /http_control\(\)/ {print l; exit}' "$p/conf/nginx.conf" 2>/dev/null | tr -d ';')
  [ -n "$a" ] || { echo "@error control API off"; continue; }
  case "$a" in 0.0.0.0:*|"[::]:"*) a="127.0.0.1:${a##*:}" ;; esac
  command -v resty >/dev/null 2>&1 || { echo "@error resty not found"; continue; }
  v=$($T apisix version 2>/dev/null | tail -n 1); [ -n "$v" ] && echo "@version $v"
  $T resty -I "$p/deps/share/lua/5.1" -e "$(cat <<LUA
local http = require("resty.http")
local cjson = require("cjson.safe")
local function get(path)
  local h = http.new()
  h:set_timeout(2000)
  local r, e = h:request_uri("http://$a" .. path)
  if not r then return nil, tostring(e) end
  if r.status ~= 200 then return nil, "HTTP " .. r.status end
  local v = cjson.decode(r.body)
  if type(v) ~= "table" then return nil, "not JSON" end
  return v
end
local function up(u)
  if type(u) ~= "table" then return nil end
  local nodes = {}
  if type(u.nodes) == "table" then
    for k, n in pairs(u.nodes) do
      if type(n) == "table" and n.host then nodes[#nodes + 1] = tostring(n.host) .. ":" .. tostring(n.port or 80)
      elseif type(k) == "string" then nodes[#nodes + 1] = k end
    end
  end
  return { id = u.id, nodes = nodes, scheme = u.scheme, pass_host = u.pass_host, upstream_host = u.upstream_host }
end
local function keys(t)
  local out = {}
  if type(t) == "table" then for k in pairs(t) do out[#out + 1] = tostring(k) end end
  table.sort(out)
  return out
end
local function route(v)
  return { id = v.id, uri = v.uri, uris = v.uris, host = v.host, hosts = v.hosts, status = v.status,
    upstream = up(v.upstream), upstream_id = v.upstream_id, service_id = v.service_id,
    name = v.name, plugin_names = keys(v.plugins),
    managed = type(v.labels) == "table" and v.labels["managed-by"] == "gateway-bootstrap" }
end
local function service(v)
  return { id = v.id, hosts = v.hosts, upstream = up(v.upstream), upstream_id = v.upstream_id }
end
local function list(path, pick)
  local l, e = get(path)
  if not l then return nil, e end
  local out = {}
  for _, it in ipairs(l) do
    local v = type(it) == "table" and it.value
    if type(v) == "table" then out[#out + 1] = pick(v) end
  end
  return out
end
local function wait(th)
  local ok, a, b = ngx.thread.wait(th)
  if ok then return a, b end
  return nil, tostring(a)
end
local tr, tu, ts = ngx.thread.spawn(list, "/v1/routes", route), ngx.thread.spawn(list, "/v1/upstreams", up), ngx.thread.spawn(list, "/v1/services", service)
local routes, e = wait(tr)
if not routes then io.write("@error " .. tostring(e) .. "\n") return end
local ups, ue = wait(tu)
local svcs, se = wait(ts)
if not ups then io.write("@warn upstreams: " .. tostring(ue) .. "\n") ups = {} end
if not svcs then io.write("@warn services: " .. tostring(se) .. "\n") svcs = {} end
local have, want = {}, {}
for _, u in ipairs(ups) do if u.id ~= nil then have[tostring(u.id)] = true end end
local function need(id)
  if id ~= nil and not have[tostring(id)] and #want < 40 then have[tostring(id)] = true want[#want + 1] = tostring(id) end
end
for _, r in ipairs(routes) do need(r.upstream_id) end
for _, s in ipairs(svcs) do need(s.upstream_id) end
local ths = {}
for i, id in ipairs(want) do
  ths[i] = ngx.thread.spawn(function()
    local it, err = get("/v1/upstream/" .. id)
    if not it then return nil, err end
    local u = up(it.value)
    if not u then return nil, "no value" end
    if u.id == nil then u.id = id end
    return u
  end)
end
for i, th in ipairs(ths) do
  local u, err = wait(th)
  if u then ups[#ups + 1] = u else io.write("@warn upstream " .. want[i] .. ": " .. tostring(err) .. "\n") end
end
local function line(tag, v) io.write(tag .. " " .. (cjson.encode(v) or "[]") .. "\n") end
line("@routes", routes)
line("@upstreams", ups)
line("@services", svcs)
LUA
)" 2>&1 | head -c 262144
  echo
done
`

// APISIXNode is one APISIX gateway node the scan reached through its Control
// API. Its routes become the WebServer's sites (route host → site, route uri
// → location, upstream nodes → proxy targets).
type APISIXNode struct {
	Prefix    string `json:"prefix"`
	Version   string `json:"version,omitempty"`
	Routes    int    `json:"routes"`
	Upstreams int    `json:"upstreams"`
	// Unlinked counts the enabled routes whose upstream is unknown: they
	// became no site. Warnings is what the Control API refused or didn't answer.
	Unlinked int      `json:"unlinked,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	// RouteList is one entry per route in Control API order, disabled ones
	// included; [] for a readable node with no route, absent in older scans.
	RouteList []APISIXRoute `json:"route_list"`
}

// APISIXRoute is one route as the gateway page shows it. Plugins are names only.
type APISIXRoute struct {
	ID       string   `json:"id"`
	Name     string   `json:"name,omitempty"`
	URIs     []string `json:"uris"`
	Hosts    []string `json:"hosts"`   // as written; [] = answers on every host
	Plugins  []string `json:"plugins"` // sorted names
	Managed  bool     `json:"managed"` // labels["managed-by"] == "gateway-bootstrap"
	Disabled bool     `json:"disabled,omitempty"`
	Targets  []string `json:"targets"` // apisixUpstream.targets() of its upstream; [] when none
	Mode     string   `json:"mode"`
	Internal bool     `json:"internal"`
}

// apisixID reads an id APISIX writes as a string or a number.
type apisixID string

func (id *apisixID) UnmarshalJSON(b []byte) error {
	*id = apisixID(strings.Trim(string(b), `"`))
	if string(b) == "null" {
		*id = ""
	}
	return nil
}

// apisixNodes reads an upstream's nodes as "host:port". The script sends them
// already so; APISIX itself accepts a list of {host, port} and a map of
// "host:port" → weight, read too.
type apisixNodes []string

func (n *apisixNodes) UnmarshalJSON(b []byte) error {
	*n = nil
	var addrs []string
	if json.Unmarshal(b, &addrs) == nil {
		*n = addrs
		return nil
	}
	var list []struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if json.Unmarshal(b, &list) == nil {
		for _, x := range list {
			if x.Host == "" {
				continue
			}
			if x.Port == 0 {
				x.Port = 80
			}
			*n = append(*n, x.Host+":"+strconv.Itoa(x.Port))
		}
		return nil
	}
	var byAddr map[string]json.RawMessage
	if json.Unmarshal(b, &byAddr) == nil {
		for addr := range byAddr {
			*n = append(*n, addr)
		}
		sort.Strings(*n)
	}
	return nil
}

type apisixUpstream struct {
	ID           apisixID    `json:"id"`
	Nodes        apisixNodes `json:"nodes"`
	Scheme       string      `json:"scheme"`
	PassHost     string      `json:"pass_host"`
	UpstreamHost string      `json:"upstream_host"`
}

// targets lists where the upstream sends a request. With pass_host "rewrite"
// the node is a shared reverse proxy and upstream_host the application it
// selects, so that name is the target (on the node's port).
func (u *apisixUpstream) targets() []string {
	if u == nil {
		return nil
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "http"
	}
	var out []string
	for _, node := range u.Nodes {
		if u.PassHost == "rewrite" && u.UpstreamHost != "" {
			port := "80"
			if i := strings.LastIndexByte(node, ':'); i >= 0 {
				port = node[i+1:]
			}
			node = u.UpstreamHost + ":" + port
		}
		out = appendUnique(out, scheme+"://"+node)
	}
	return out
}

type apisixRoute struct {
	ID          apisixID         `json:"id"`
	Name        string           `json:"name"`
	PluginNames kongList[string] `json:"plugin_names"`
	Managed     bool             `json:"managed"`
	URI         string           `json:"uri"`
	URIs        kongList[string] `json:"uris"`
	Host        string           `json:"host"`
	Hosts       kongList[string] `json:"hosts"`
	Status      *int             `json:"status"` // 0 = disabled
	Upstream    *apisixUpstream  `json:"upstream"`
	UpstreamID  apisixID         `json:"upstream_id"`
	ServiceID   apisixID         `json:"service_id"`
}

type apisixService struct {
	ID         apisixID         `json:"id"`
	Hosts      kongList[string] `json:"hosts"`
	Upstream   *apisixUpstream  `json:"upstream"`
	UpstreamID apisixID         `json:"upstream_id"`
}

// parseAPISIX turns the @@apisix section (one or more nodes) into one
// WebServer of kind "apisix" per node. A node whose Control API didn't answer
// carries an Error, so its previous web routes are kept (see RecordWebDNS).
func parseAPISIX(text string) []WebServer {
	var out []WebServer
	var raw map[string]string
	var warns []string
	var prefix, nodeErr string
	flush := func() {
		if prefix != "" {
			ws := apisixServer(prefix, nodeErr, raw)
			ws.APISIX.Warnings = warns
			out = append(out, ws)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		tag, body, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch tag {
		case "@prefix":
			flush()
			prefix, nodeErr, raw, warns = body, "", map[string]string{}, nil
		case "@error":
			nodeErr = body
		case "@warn":
			if len(warns) < 20 {
				warns = append(warns, firstLine(body))
			}
		case "@version", "@routes", "@upstreams", "@services":
			if raw != nil {
				raw[tag[1:]] = body
			}
		}
	}
	flush()
	return out
}

func apisixServer(prefix, nodeErr string, raw map[string]string) WebServer {
	node := &APISIXNode{Prefix: prefix, Version: raw["version"]}
	ws := WebServer{Kind: "apisix", APISIX: node}
	var routes kongList[apisixRoute]
	if nodeErr == "" {
		if _, ok := raw["routes"]; !ok {
			nodeErr = "no answer"
		} else if json.Unmarshal([]byte(raw["routes"]), &routes) != nil {
			nodeErr = firstLine(raw["routes"])
		}
	}
	if nodeErr != "" {
		ws.Error = "APISIX Control API: " + firstLine(nodeErr)
		return ws
	}
	var ups kongList[apisixUpstream]
	_ = json.Unmarshal([]byte(raw["upstreams"]), &ups)
	upstreams := map[apisixID]*apisixUpstream{}
	for i := range ups {
		upstreams[ups[i].ID] = &ups[i]
	}
	var svcs kongList[apisixService]
	_ = json.Unmarshal([]byte(raw["services"]), &svcs)
	services := map[apisixID]*apisixService{}
	for i := range svcs {
		services[svcs[i].ID] = &svcs[i]
	}
	node.Routes, node.Upstreams = len(routes), len(ups)
	ws.Sites, node.Unlinked = apisixSites(routes, upstreams, services)
	node.RouteList = apisixRouteList(routes, upstreams, services)
	setAPISIXModes(node.RouteList)
	return ws
}

// resolveUpstream finds where a route forwards: its own upstream, the one it
// names, or its service's. The service is returned too (nil when none).
func resolveUpstream(r apisixRoute, upstreams map[apisixID]*apisixUpstream, services map[apisixID]*apisixService) (*apisixUpstream, *apisixService) {
	svc := services[r.ServiceID]
	up := r.Upstream
	if up == nil && r.UpstreamID != "" {
		up = upstreams[r.UpstreamID]
	}
	if up == nil && svc != nil {
		if up = svc.Upstream; up == nil {
			up = upstreams[svc.UpstreamID]
		}
	}
	return up, svc
}

// routeHosts is a route's hosts as written (host, then hosts), else its
// service's; empty when it answers on every host.
func routeHosts(r apisixRoute, svc *apisixService) []string {
	hosts := []string(r.Hosts)
	if r.Host != "" {
		hosts = append([]string{r.Host}, hosts...)
	}
	if len(hosts) == 0 && svc != nil {
		hosts = svc.Hosts
	}
	return hosts
}

// routeURIs is a route's uri, then its uris.
func routeURIs(r apisixRoute) []string {
	if r.URI != "" {
		return append([]string{r.URI}, r.URIs...)
	}
	return r.URIs
}

// apisixRouteList is every route, disabled ones too, with its targets.
func apisixRouteList(routes []apisixRoute, upstreams map[apisixID]*apisixUpstream, services map[apisixID]*apisixService) []APISIXRoute {
	out := make([]APISIXRoute, 0, len(routes))
	for _, r := range routes {
		up, svc := resolveUpstream(r, upstreams, services)
		out = append(out, APISIXRoute{
			ID:       string(r.ID),
			Name:     r.Name,
			URIs:     append([]string{}, routeURIs(r)...),
			Hosts:    append([]string{}, routeHosts(r, svc)...),
			Plugins:  append([]string{}, r.PluginNames...),
			Managed:  r.Managed,
			Disabled: r.disabled(),
			Targets:  append([]string{}, up.targets()...),
		})
	}
	return out
}

// apisixSites groups the enabled routes by host ("_" when a route has none,
// as nginx's default server) and uri, each forwarding to its upstream: the
// route's own, the one it names, or its service's. unlinked counts the
// enabled routes that name an upstream (or a service) the node didn't tell.
func apisixSites(routes []apisixRoute, upstreams map[apisixID]*apisixUpstream, services map[apisixID]*apisixService) (out []WebSite, unlinked int) {
	sites := map[string]map[string][]string{}
	for _, r := range routes {
		if r.disabled() {
			continue
		}
		up, svc := resolveUpstream(r, upstreams, services)
		targets := up.targets()
		if len(targets) == 0 {
			// A route answered by a plugin alone forwards nowhere; one that
			// names an upstream we couldn't read is a link we are missing.
			if up == nil && (r.UpstreamID != "" || r.ServiceID != "") {
				unlinked++
			}
			continue
		}
		hosts := routeHosts(r, svc)
		if len(hosts) == 0 {
			hosts = []string{"_"}
		}
		uris := routeURIs(r)
		if len(uris) == 0 {
			uris = []string{""}
		}
		for _, h := range hosts {
			if sites[h] == nil {
				sites[h] = map[string][]string{}
			}
			for _, u := range uris {
				for _, t := range targets {
					sites[h][u] = appendUnique(sites[h][u], t)
				}
			}
		}
	}
	names := make([]string, 0, len(sites))
	for n := range sites {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		ws := WebSite{Names: []string{n}}
		paths := make([]string, 0, len(sites[n]))
		for p := range sites[n] {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			ws.Locations = append(ws.Locations, WebLocation{Path: p, Proxy: sites[n][p]})
			for _, t := range sites[n][p] {
				ws.Proxy = appendUnique(ws.Proxy, t)
			}
		}
		out = append(out, ws)
	}
	return out, unlinked
}

func (r apisixRoute) disabled() bool { return r.Status != nil && *r.Status == 0 }
