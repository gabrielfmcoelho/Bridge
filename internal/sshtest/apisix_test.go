package sshtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// What apisixInnerScript prints for a node: routes with an inline upstream
// (rewriting the Host, so the application's name is the target), a named
// upstream written as a map, a service's upstream, a disabled route and a
// route a plugin answers alone (hand-written: the shapes the capture below
// doesn't have — numeric ids, nodes as a map, a service).
const apisixSection = `@@apisix
@prefix /usr/local/apisix
@version 3.13.0
@routes [{"id":"imoveis","uri":"/imoveis/*","status":1,"upstream":{"nodes":[{"host":"10.153.1.38","port":80,"weight":1}],"scheme":"http","pass_host":"rewrite","upstream_host":"api-imoveis.sead.pi.gov.br"}},{"id":2,"name":"gestor","plugin_names":["openid-connect","proxy-rewrite"],"managed":true,"uris":["/gestor","/gestor/*"],"hosts":["gateway.sead.pi.gov.br"],"upstream_id":"gestor"},{"id":"legado","uri":"/legado/*","host":"api.sead.pi.gov.br","service_id":7},{"id":"off","uri":"/off","status":0,"upstream_id":"gestor"},{"id":"token","uri":"/token"}]
@upstreams [{"id":"gestor","nodes":{"10.0.122.91:80":1,"10.0.122.92:8080":1},"scheme":"https"}]
@services [{"id":7,"upstream":{"nodes":[{"host":"10.0.122.11","port":8180}]}}]
`

func TestParseAPISIX(t *testing.T) {
	servers := webServersFrom(webSections(apisixSection))
	if len(servers) != 1 || servers[0].Kind != "apisix" || servers[0].Error != "" || servers[0].APISIX == nil {
		t.Fatalf("servers = %+v, want one readable apisix node", servers)
	}
	if n := servers[0].APISIX; n.Prefix != "/usr/local/apisix" || n.Version != "3.13.0" || n.Routes != 5 || n.Upstreams != 1 {
		t.Errorf("node = %+v", n)
	}
	got := map[string][]string{}
	for _, s := range servers[0].Sites {
		for _, l := range s.Locations {
			got[s.Names[0]+" "+l.Path] = l.Proxy
		}
	}
	want := map[string][]string{
		// pass_host rewrite: the app's name on the node's port, not the shared proxy's IP.
		"_ /imoveis/*":                     {"http://api-imoveis.sead.pi.gov.br:80"},
		"gateway.sead.pi.gov.br /gestor":   {"https://10.0.122.91:80", "https://10.0.122.92:8080"},
		"gateway.sead.pi.gov.br /gestor/*": {"https://10.0.122.91:80", "https://10.0.122.92:8080"},
		"api.sead.pi.gov.br /legado/*":     {"http://10.0.122.11:8180"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations =\n%v\nwant\n%v", got, want)
	}
	n := servers[0].APISIX
	if len(n.RouteList) != 5 {
		t.Fatalf("route list = %+v, want the 5 routes", n.RouteList)
	}
	byID := apisixRoutesByID(n.RouteList)
	want2 := APISIXRoute{ID: "2", Name: "gestor", URIs: []string{"/gestor", "/gestor/*"},
		Hosts: []string{"gateway.sead.pi.gov.br"}, Plugins: []string{"openid-connect", "proxy-rewrite"}, Managed: true, Mode: APISIXModeToken,
		Targets: []string{"https://10.0.122.91:80", "https://10.0.122.92:8080"}}
	if !reflect.DeepEqual(byID["2"], want2) {
		t.Errorf("route 2 = %+v, want %+v", byID["2"], want2)
	}
	if !byID["off"].Disabled {
		t.Errorf("route off = %+v, want it disabled", byID["off"])
	}
	if r := byID["token"]; len(r.Targets) != 0 {
		t.Errorf("route token = %+v, want no target", r)
	}
}

func apisixRoutesByID(list []APISIXRoute) map[string]APISIXRoute {
	out := map[string]APISIXRoute{}
	for _, r := range list {
		out[r.ID] = r
	}
	return out
}

// A node whose Control API didn't answer is kept, with an error, so the scan
// keeps its previous routes; empty lists come as {} (cjson).
func TestParseAPISIXErrorsAndEmpty(t *testing.T) {
	for name, sec := range map[string]string{
		"control off": "@@apisix\n@prefix /usr/local/apisix\n@error control API off\n",
		"refused":     "@@apisix\n@prefix /usr/local/apisix\n@version 3.13.0\n@error connection refused\n",
		"no answer":   "@@apisix\n@prefix /usr/local/apisix\n",
		"not json":    "@@apisix\n@prefix /usr/local/apisix\n@routes <html>502</html>\n",
	} {
		servers := webServersFrom(webSections(sec))
		if len(servers) != 1 || !strings.HasPrefix(servers[0].Error, "APISIX Control API: ") || len(servers[0].Sites) != 0 {
			t.Errorf("%s: servers = %+v, want one node with an error", name, servers)
		}
	}
	empty := webServersFrom(webSections("@@apisix\n@prefix /p\n@routes {}\n@upstreams {}\n@services {}\n"))
	if len(empty) != 1 || empty[0].Error != "" || len(empty[0].Sites) != 0 || empty[0].APISIX.RouteList == nil {
		t.Errorf("empty node = %+v, want it readable with no site", empty)
	}
	// Next to APISIX the nginx on PATH is its OpenResty: an [emerg] is no finding.
	both := webServersFrom(webSections("@@nginx\nnginx: [emerg] open() failed\n@@apisix\n@prefix /p\n@routes {}\n"))
	if len(both) != 1 || both[0].Kind != "apisix" {
		t.Errorf("servers = %+v, want only the apisix node", both)
	}
}

// The script's shell side, run for real: it finds the node by its -p prefix,
// reads the control address from nginx.conf and hands resty a Lua program
// aimed at it. ps and resty are stand-ins; the Lua itself is not run here.
func TestAPISIXInnerScriptRuns(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	prefix := filepath.Join(dir, "apisix-home")
	bin := filepath.Join(dir, "bin")
	for _, d := range []string{filepath.Join(prefix, "apisix"), filepath.Join(prefix, "conf"), bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	conf := "http {\n server { listen 0.0.0.0:9080; }\n server {\n  listen 127.0.0.1:9090;\n  location / { content_by_lua_block { apisix.http_control() } }\n }\n server { listen 9180; }\n}\n"
	if err := os.WriteFile(filepath.Join(prefix, "conf", "nginx.conf"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	lua := filepath.Join(dir, "program.lua")
	stubs := map[string]string{
		"ps":     "#!/bin/sh\necho 'nginx: master process /usr/bin/openresty -p " + prefix + "/ -g daemon off;'\necho 'nginx: worker process'\n",
		"resty":  "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = -e ] && printf '%s' \"$2\" > " + lua + "; shift; done\necho '@routes {}'\n",
		"apisix": "#!/bin/sh\necho 3.13.0\n",
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script := "T=''; P(){ printf '@@%s\\n' \"$1\"; }\n" + apisixInnerScript
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	for _, want := range []string{"@@apisix", "@prefix " + prefix, "@version 3.13.0", "@routes {}"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	prog, err := os.ReadFile(lua)
	if err != nil {
		t.Fatalf("resty got no program: %v\n%s", err, out)
	}
	for _, want := range []string{`request_uri("http://127.0.0.1:9090" .. path)`, `"/v1/routes"`, `"/v1/upstream/" .. id`, `line("@routes", routes)`} {
		if !strings.Contains(string(prog), want) {
			t.Errorf("Lua program lacks %q:\n%s", want, prog)
		}
	}
	// Plugin config can hold secrets: of v.plugins only its keys leave, of
	// v.labels only managed-by. Any other read of either table fails here.
	for _, want := range []string{`keys(v.plugins)`, `v.labels["managed-by"]`} {
		if !strings.Contains(string(prog), want) {
			t.Errorf("Lua program lacks %q:\n%s", want, prog)
		}
	}
	if c := strings.Count(string(prog), "plugins"); c != 1 {
		t.Errorf("the Lua program mentions plugins %d times, want once (inside keys):\n%s", c, prog)
	}
	if c := strings.Count(string(prog), "labels"); c != 2 {
		t.Errorf("the Lua program mentions labels %d times, want 2 (type check, managed-by):\n%s", c, prog)
	}
	servers := webServersFrom(webSections(string(out)))
	if len(servers) != 1 || servers[0].Kind != "apisix" || servers[0].Error != "" || servers[0].APISIX.Version != "3.13.0" {
		t.Errorf("parsed = %+v", servers)
	}
}

// apisixLocations reads a capture and returns its one node and each
// "site path" → targets.
func apisixLocations(t *testing.T, file string) (*APISIXNode, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// The routes carried plugins whose config holds canaries (a header, a
	// client secret, a Lua body): their names may leave the VM, their config not.
	for _, leak := range []string{"CANARY", "plugins", "client_secret", "regex_uri", "X-Token", "labels", "gateway-bootstrap"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("%s holds %q: plugin config left the VM", file, leak)
		}
	}
	servers := webServersFrom(webSections(string(raw)))
	if len(servers) != 1 || servers[0].Kind != "apisix" || servers[0].Error != "" || servers[0].APISIX == nil {
		t.Fatalf("%s: servers = %+v, want one readable apisix node", file, servers)
	}
	got := map[string][]string{}
	for _, s := range servers[0].Sites {
		for _, l := range s.Locations {
			got[s.Names[0]+" "+l.Path] = l.Proxy
		}
	}
	return servers[0].APISIX, got
}

// testdata/apisix-control-3.13.txt is apisixInnerScript's real output, run
// with docker exec inside apache/apisix:3.13.0-debian (etcd-backed) set up
// the way the SEAD gateway's bootstrap does: upstreams named by id with their
// nodes as a map and the Host rewritten, routes that reference them, labelled
// managed-by gateway-bootstrap but one, and plugins whose config holds
// canaries (proxy-rewrite's header, openid-connect's client_secret, a
// serverless-post-function body).
func TestParseAPISIXCapture(t *testing.T) {
	node, got := apisixLocations(t, "testdata/apisix-control-3.13.txt")
	if node.Version != "3.13.0" || node.Routes != 5 || node.Upstreams != 4 || node.Unlinked != 0 || len(node.Warnings) != 0 {
		t.Errorf("node = %+v, want 5 routes on 4 upstreams, nothing unlinked", node)
	}
	gw := "gateway.sead.pi.gov.br "
	want := map[string][]string{
		// pass_host rewrite: the application's name on the node's port.
		gw + "/imoveis":             {"http://api-imoveis.sead.pi.gov.br:80"},
		gw + "/imoveis/*":           {"http://api-imoveis.sead.pi.gov.br:80"},
		gw + "/gestor":              {"http://api-gestor.10.0.122.91.sslip.io:80"},
		gw + "/gestor/*":            {"http://api-gestor.10.0.122.91.sslip.io:80"},
		gw + "/gestor/openapi.json": {"http://api-gestor.10.0.122.91.sslip.io:80"},
		gw + "/realms/apis/protocol/openid-connect/token": {"http://keycloak:8080"},
		"_ /legado":   {"http://apx-etcd:2379"},
		"_ /legado/*": {"http://apx-etcd:2379"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations =\n%v\nwant\n%v", got, want)
	}
	byID := apisixRoutesByID(node.RouteList)
	for id, mode := range map[string]string{"gestor": APISIXModeToken, "gestor-public": APISIXModePublic, "realm-token": APISIXModeKeycloak, "imoveis": APISIXModePassthrough, "legado-nome": APISIXModePassthrough} {
		if byID[id].Mode != mode {
			t.Errorf("route %s mode = %q, want %q", id, byID[id].Mode, mode)
		}
	}
	for id, w := range map[string]struct {
		plugins []string
		managed bool
	}{
		"gestor":        {[]string{"openid-connect", "proxy-rewrite", "serverless-post-function"}, true},
		"gestor-public": {[]string{"proxy-rewrite"}, true},
		"imoveis":       {[]string{"proxy-rewrite"}, true},
		"realm-token":   {[]string{}, true},
		"legado-nome":   {[]string{"proxy-rewrite"}, false},
	} {
		r, ok := byID[id]
		if !ok || !reflect.DeepEqual(r.Plugins, w.plugins) || r.Managed != w.managed {
			t.Errorf("route %s = %+v, want plugins %q managed %v", id, r, w.plugins, w.managed)
		}
	}
}

// testdata/apisix-control-3.13-fallback.txt: the same program (run by that
// image's resty) against a Control API serving the node's own payloads but no
// upstream list — what the SEAD gateway did: 24 routes, no upstream. Each
// upstream a route names is then asked for by id; the two that answer link
// their routes, the two that don't are counted and said, not passed off as
// "no upstream".
func TestParseAPISIXCaptureFallback(t *testing.T) {
	node, got := apisixLocations(t, "testdata/apisix-control-3.13-fallback.txt")
	if node.Routes != 4 || node.Upstreams != 2 || node.Unlinked != 2 {
		t.Errorf("node = %+v, want 4 routes, 2 upstreams fetched by id, 2 routes unlinked", node)
	}
	// Taken before routes carried their labels: none reads as managed.
	if len(node.RouteList) != 4 {
		t.Errorf("route list = %+v, want the 4 routes", node.RouteList)
	}
	for _, r := range node.RouteList {
		if r.Managed {
			t.Errorf("route %s is managed, want none in a capture without labels", r.ID)
		}
	}
	wantWarn := []string{"upstreams: HTTP 404", "upstream keycloak: HTTP 404", "upstream legado-nome: HTTP 404"}
	if !reflect.DeepEqual(node.Warnings, wantWarn) {
		t.Errorf("warnings = %q, want %q", node.Warnings, wantWarn)
	}
	gw := "gateway.sead.pi.gov.br "
	want := map[string][]string{
		gw + "/imoveis":   {"http://api-imoveis.sead.pi.gov.br:80"},
		gw + "/imoveis/*": {"http://api-imoveis.sead.pi.gov.br:80"},
		gw + "/gestor":    {"http://api-gestor.10.0.122.91.sslip.io:80"},
		gw + "/gestor/*":  {"http://api-gestor.10.0.122.91.sslip.io:80"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations =\n%v\nwant\n%v", got, want)
	}
}
