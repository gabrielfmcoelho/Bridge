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
@routes [{"id":"imoveis","uri":"/imoveis/*","status":1,"upstream":{"nodes":[{"host":"10.153.1.38","port":80,"weight":1}],"scheme":"http","pass_host":"rewrite","upstream_host":"api-imoveis.sead.pi.gov.br"}},{"id":2,"uris":["/gestor","/gestor/*"],"hosts":["gateway.sead.pi.gov.br"],"upstream_id":"gestor"},{"id":"legado","uri":"/legado/*","host":"api.sead.pi.gov.br","service_id":7},{"id":"off","uri":"/off","status":0,"upstream_id":"gestor"},{"id":"token","uri":"/token"}]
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
	if len(empty) != 1 || empty[0].Error != "" || len(empty[0].Sites) != 0 {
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
	for _, want := range []string{`request_uri("http://127.0.0.1:9090" .. path)`, `"/v1/routes"`, `io.write("@routes " .. cjson.encode(routes) .. "\n")`} {
		if !strings.Contains(string(prog), want) {
			t.Errorf("Lua program lacks %q:\n%s", want, prog)
		}
	}
	// Plugin config can hold secrets: the program must never forward it.
	if strings.Contains(string(prog), "plugins") {
		t.Errorf("the Lua program mentions plugins:\n%s", prog)
	}
	servers := webServersFrom(webSections(string(out)))
	if len(servers) != 1 || servers[0].Kind != "apisix" || servers[0].Error != "" || servers[0].APISIX.Version != "3.13.0" {
		t.Errorf("parsed = %+v", servers)
	}
}

// testdata/apisix-control-3.13.txt is apisixInnerScript's real output: its
// Lua run by resty against a stand-in Control API whose routes carried plugin
// secrets (a client secret, a key, a bearer token). shortcut: the Control API
// itself was a fixture shaped after APISIX 3.13, not a live node.
func TestParseAPISIXCapture(t *testing.T) {
	raw, err := os.ReadFile("testdata/apisix-control-3.13.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"plugins", "secret", "SECRET", "Bearer", "client_id"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the capture holds %q: plugin config left the VM", leak)
		}
	}
	servers := webServersFrom(webSections(string(raw)))
	if len(servers) != 1 || servers[0].Kind != "apisix" || servers[0].Error != "" {
		t.Fatalf("servers = %+v, want one readable apisix node", servers)
	}
	got := map[string][]string{}
	for _, s := range servers[0].Sites {
		for _, l := range s.Locations {
			got[s.Names[0]+" "+l.Path] = l.Proxy
		}
	}
	want := map[string][]string{
		"_ /imoveis/*": {"http://api-imoveis.sead.pi.gov.br:80"},
		"_ /gestor":    {"http://api-gestor.10.0.122.91.sslip.io:80"},
		"_ /gestor/*":  {"http://api-gestor.10.0.122.91.sslip.io:80"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations =\n%v\nwant\n%v", got, want)
	}
}
