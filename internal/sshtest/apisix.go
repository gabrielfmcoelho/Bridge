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
// APISIX ships, fetches and keeps only where each route goes: a route's
// plugin config can hold secrets (client secrets, keys), so it never leaves
// the VM. Output: "@prefix", "@version", then "@routes|@upstreams|@services
// <json>", or "@error …". Images without ps are read through /proc.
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
  h:set_timeout(5000)
  local r, e = h:request_uri("http://$a" .. path)
  if not r then return nil, tostring(e) end
  if r.status ~= 200 then return nil, "HTTP " .. r.status end
  return cjson.decode(r.body)
end
local function up(u)
  if type(u) ~= "table" then return nil end
  return { id = u.id, name = u.name, nodes = u.nodes, scheme = u.scheme, pass_host = u.pass_host, upstream_host = u.upstream_host }
end
local function each(path, pick)
  local list, e = get(path)
  if type(list) ~= "table" then return nil, e or "not a list" end
  local out = {}
  for _, it in ipairs(list) do
    local v = type(it) == "table" and it.value
    if type(v) == "table" then out[#out + 1] = pick(v) end
  end
  return out
end
local routes, e = each("/v1/routes", function(v)
  return { id = v.id, name = v.name, uri = v.uri, uris = v.uris, host = v.host, hosts = v.hosts, status = v.status,
    upstream = up(v.upstream), upstream_id = v.upstream_id, service_id = v.service_id }
end)
if not routes then io.write("@error " .. tostring(e) .. "\n") return end
io.write("@routes " .. cjson.encode(routes) .. "\n")
io.write("@upstreams " .. cjson.encode(each("/v1/upstreams", up) or {}) .. "\n")
io.write("@services " .. cjson.encode(each("/v1/services", function(v)
  return { id = v.id, hosts = v.hosts, upstream = up(v.upstream), upstream_id = v.upstream_id }
end) or {}) .. "\n")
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

// apisixNodes reads an upstream's nodes as "host:port": APISIX accepts a list
// of {host, port} and a map of "host:port" → weight.
type apisixNodes []string

func (n *apisixNodes) UnmarshalJSON(b []byte) error {
	*n = nil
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
	URI        string           `json:"uri"`
	URIs       kongList[string] `json:"uris"`
	Host       string           `json:"host"`
	Hosts      kongList[string] `json:"hosts"`
	Status     *int             `json:"status"` // 0 = disabled
	Upstream   *apisixUpstream  `json:"upstream"`
	UpstreamID apisixID         `json:"upstream_id"`
	ServiceID  apisixID         `json:"service_id"`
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
	var prefix, nodeErr string
	flush := func() {
		if prefix != "" {
			out = append(out, apisixServer(prefix, nodeErr, raw))
		}
	}
	for _, line := range strings.Split(text, "\n") {
		tag, body, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch tag {
		case "@prefix":
			flush()
			prefix, nodeErr, raw = body, "", map[string]string{}
		case "@error":
			nodeErr = body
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
	ws.Sites = apisixSites(routes, upstreams, services)
	return ws
}

// apisixSites groups the enabled routes by host ("_" when a route has none,
// as nginx's default server) and uri, each forwarding to its upstream: the
// route's own, the one it names, or its service's.
func apisixSites(routes []apisixRoute, upstreams map[apisixID]*apisixUpstream, services map[apisixID]*apisixService) []WebSite {
	sites := map[string]map[string][]string{}
	for _, r := range routes {
		if r.Status != nil && *r.Status == 0 {
			continue
		}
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
		targets := up.targets()
		if len(targets) == 0 {
			continue // a route answered by a plugin alone forwards nowhere
		}
		hosts := []string(r.Hosts)
		if r.Host != "" {
			hosts = append([]string{r.Host}, hosts...)
		}
		if len(hosts) == 0 && svc != nil {
			hosts = svc.Hosts
		}
		if len(hosts) == 0 {
			hosts = []string{"_"}
		}
		uris := []string(r.URIs)
		if r.URI != "" {
			uris = append([]string{r.URI}, uris...)
		}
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
	var out []WebSite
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
	return out
}
