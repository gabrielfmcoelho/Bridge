package sshtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// What Traefik's API says (v3 shapes): a Docker-label router with a path, a
// file-provider router on two names, Traefik's own dashboard, and a rule that
// names no Host.
const traefikAPISection = "@@traefik\n" +
	"@routers [{\"name\":\"gestor@docker\",\"rule\":\"Host(`gestor.sead.pi.gov.br`) && PathPrefix(`/api`)\",\"service\":\"gestor\",\"provider\":\"docker\",\"status\":\"enabled\",\"tls\":{}}," +
	"{\"name\":\"https-outros_agespisa-0@file\",\"rule\":\"Host(`agespisa.com.br`) || Host(`WWW.agespisa.com.br`)\",\"service\":\"outros_agespisa-0\",\"provider\":\"file\",\"status\":\"enabled\",\"tls\":{}}," +
	"{\"name\":\"dashboard@internal\",\"rule\":\"Host(`traefik.local`)\",\"service\":\"dashboard@internal\",\"provider\":\"internal\",\"status\":\"enabled\"}," +
	"{\"name\":\"re@file\",\"rule\":\"HostRegexp(`.+\\\\.example\\\\.com`)\",\"service\":\"x\",\"provider\":\"file\",\"status\":\"enabled\"}]\n" +
	"@services [{\"name\":\"gestor@docker\",\"loadBalancer\":{\"servers\":[{\"url\":\"http://gestor-api:8000\"}]}}," +
	"{\"name\":\"outros_agespisa-0@file\",\"loadBalancer\":{\"servers\":[{\"url\":\"http://outros_agespisa:80/\"}]}}]\n"

func TestParseTraefikAPI(t *testing.T) {
	servers := webServersFrom(webSections(traefikAPISection))
	if len(servers) != 1 || servers[0].Kind != "traefik" || servers[0].Error != "" {
		t.Fatalf("servers = %+v, want one readable traefik", servers)
	}
	got := map[string][]string{}
	tls := map[string]bool{}
	for _, s := range servers[0].Sites {
		tls[s.Names[0]] = s.TLS
		for _, l := range s.Locations {
			got[s.Names[0]+" "+l.Path] = l.Proxy
		}
	}
	want := map[string][]string{
		"gestor.sead.pi.gov.br /api": {"http://gestor-api:8000"},
		"agespisa.com.br ":           {"http://outros_agespisa:80"},
		"www.agespisa.com.br ":       {"http://outros_agespisa:80"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations =\n%v\nwant\n%v", got, want)
	}
	if !tls["agespisa.com.br"] || len(tls) != 3 {
		t.Errorf("sites = %v, want the three routed names (no dashboard, no HostRegexp), TLS on", tls)
	}
}

// With no API, the file provider's Host rules still name the sites; with
// neither, the node says so and keeps its previous routes.
func TestParseTraefikRulesAndNothing(t *testing.T) {
	rules := webServersFrom(webSections("@@traefik\n@rule Host(`a.pi.gov.br`) || Host(`b.pi.gov.br`)\n@rule Host(`a.pi.gov.br`)\n"))
	var names []string
	for _, s := range rules[0].Sites {
		names = append(names, s.Names[0])
		if len(s.Locations) != 0 {
			t.Errorf("%v: locations %v, want none (no target is known)", s.Names, s.Locations)
		}
	}
	if rules[0].Error != "" || !reflect.DeepEqual(names, []string{"a.pi.gov.br", "b.pi.gov.br"}) {
		t.Errorf("rules-only = %+v", rules)
	}
	// A v3 rule may quote its names with double quotes instead of backticks.
	quoted := webServersFrom(webSections("@@traefik\n@rule Host(\"www.sead.pi.gov.br\") && PathPrefix(\"/\")\n@rule Host(\"a.pi.gov.br\", \"b.pi.gov.br\")\n"))
	names = nil
	for _, s := range quoted[0].Sites {
		names = append(names, s.Names[0])
	}
	if !reflect.DeepEqual(names, []string{"a.pi.gov.br", "b.pi.gov.br", "www.sead.pi.gov.br"}) {
		t.Errorf("double-quoted rules = %v", names)
	}
	none := webServersFrom(webSections("@@traefik\n"))
	if len(none) != 1 || none[0].Kind != "traefik" || !strings.HasPrefix(none[0].Error, "Traefik: ") {
		t.Errorf("silent traefik = %+v, want one node with an error", none)
	}
	bad := webServersFrom(webSections("@@traefik\n@routers <html>404</html>\n"))
	if len(bad) != 1 || !strings.HasPrefix(bad[0].Error, "Traefik API: ") {
		t.Errorf("unreadable API = %+v", bad)
	}
}

// The script's shell side, run for real, both ways: the API answers (a
// stand-in wget), and the API is off, so the Host rules come out of the
// dynamic files the static config points at — and nothing else of them does.
func TestTraefikInnerScriptRuns(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	run := func(t *testing.T, bin, root string) string {
		t.Helper()
		cmd := exec.Command("sh", "-c", "T=''; P(){ printf '@@%s\\n' \"$1\"; }\n"+traefikInnerScript)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "BRIDGE_ROOT=" + root}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("script failed: %v\n%s", err, out)
		}
		return string(out)
	}
	stub := func(t *testing.T, dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("api", func(t *testing.T) {
		bin := t.TempDir()
		stub(t, bin, "traefik", "exit 0\n")
		stub(t, bin, "wget", "case \"$*\" in *routers*) echo '[{\"name\":\"a@file\",\"rule\":\"Host(`a.pi.gov.br`)\",\"service\":\"a\",\"provider\":\"file\",\"status\":\"enabled\"}]' ;; *services*) echo '[{\"name\":\"a@file\",\"loadBalancer\":{\"servers\":[{\"url\":\"http://app:80\"}]}}]' ;; esac\n")
		servers := webServersFrom(webSections(run(t, bin, t.TempDir())))
		if len(servers) != 1 || servers[0].Error != "" || len(servers[0].Sites) != 1 || !reflect.DeepEqual(servers[0].Sites[0].Proxy, []string{"http://app:80"}) {
			t.Fatalf("parsed = %+v, want a.pi.gov.br to app:80", servers)
		}
	})

	t.Run("file provider", func(t *testing.T) {
		bin, root := t.TempDir(), t.TempDir()
		stub(t, bin, "traefik", "exit 0\n")
		stub(t, bin, "wget", "exit 4\n") // the API is off
		for _, d := range []string{"etc/traefik", "data/config", "proc/1"} {
			if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		files := map[string]string{
			"proc/1/cmdline":          "traefik\x00--configFile=/etc/traefik/traefik.yml\x00",
			"etc/traefik/traefik.yml": "providers:\n  file:\n    directory: \"/data/config\"\n    watch: true\n",
			"data/config/main.yaml":   "{\"http\":{\"routers\":{\"r1\":{\"rule\":\"Host(`agespisa.com.br`) || Host(`www.agespisa.com.br`)\",\"service\":\"s1\"}},\"middlewares\":{\"auth\":{\"basicAuth\":{\"users\":[\"admin:$apr1$SEGREDO\"]}}}}}\n",
			"data/config/other.yaml":  "http:\n  routers:\n    r2:\n      rule: \"Host(`segov.pi.gov.br`) && PathPrefix(`/`)\"\n",
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out := run(t, bin, root)
		if strings.Contains(out, "SEGREDO") || strings.Contains(out, "basicAuth") || strings.Contains(out, "users") {
			t.Fatalf("the dynamic file left the VM, not just its Host rules:\n%s", out)
		}
		servers := webServersFrom(webSections(out))
		var names []string
		for _, s := range servers[0].Sites {
			names = append(names, s.Names[0])
		}
		if servers[0].Error != "" || !reflect.DeepEqual(names, []string{"agespisa.com.br", "segov.pi.gov.br", "www.agespisa.com.br"}) {
			t.Fatalf("names = %v (error %q), from:\n%s", names, servers[0].Error, out)
		}
	})
}

// Coolify configures Traefik with container labels, which only the host can
// read. The host's label section fills in the Traefik container that told
// nothing itself (its error cleared), its routers becoming sites aimed at the
// labeled containers on their service ports.
func TestTraefikLabelsFillTheProxy(t *testing.T) {
	raw := "@@traefiklabels\n" +
		"/api-imoveis-lkc0-145523\n" +
		"traefik.http.routers.http-0-lkc0.rule=Host(`api-imoveis.sead.pi.gov.br`) && PathPrefix(`/`)\n" +
		"traefik.http.routers.https-0-lkc0.rule=Host(`api-imoveis.sead.pi.gov.br`) && PathPrefix(`/`)\n" +
		"traefik.http.routers.https-0-lkc0.tls=true\n" +
		"traefik.http.services.http-0-lkc0.loadbalancer.server.port=8000\n" +
		"/front-only-router\n" +
		"traefik.http.routers.front.rule=Host(\"imoveis.sead.pi.gov.br\")\n" +
		"/no-labels\n" +
		"@@CTR aaaaaaaaaaaa coolify-proxy traefik:v3.1\n" +
		"@@traefik\n" +
		"@@exit 0\n"
	servers, _ := parseWebProbe(raw)
	if len(servers) != 1 || servers[0].Kind != "traefik" || servers[0].Container != "coolify-proxy" || servers[0].Error != "" {
		t.Fatalf("servers = %+v, want the coolify-proxy traefik, filled in", servers)
	}
	got := map[string][]string{}
	tls := map[string]bool{}
	for _, s := range servers[0].Sites {
		tls[s.Names[0]] = s.TLS
		for _, l := range s.Locations {
			got[s.Names[0]+" "+l.Path] = l.Proxy
		}
	}
	want := map[string][]string{
		// The router names no service: the container's only service port.
		"api-imoveis.sead.pi.gov.br ": {"http://api-imoveis-lkc0-145523:8000"},
		// No port label at all: 80.
		"imoveis.sead.pi.gov.br ": {"http://front-only-router:80"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations =\n%v\nwant\n%v", got, want)
	}
	if !tls["api-imoveis.sead.pi.gov.br"] || tls["imoveis.sead.pi.gov.br"] {
		t.Errorf("tls = %v, want it on only where a router says so", tls)
	}

	// A Traefik whose API answered keeps its sites; labels add what it lacks.
	api := webServersFrom(webSections(traefikAPISection))
	merged := withTraefikLabels(api, parseTraefikLabels("/x\ntraefik.http.routers.r.rule=Host(`gestor.sead.pi.gov.br`)\ntraefik.http.routers.n.rule=Host(`novo.pi.gov.br`)\n"))
	var names []string
	for _, s := range merged[0].Sites {
		names = append(names, s.Names[0])
	}
	if len(merged) != 1 || !reflect.DeepEqual(names, []string{"agespisa.com.br", "gestor.sead.pi.gov.br", "novo.pi.gov.br", "www.agespisa.com.br"}) {
		t.Errorf("merged = %v", names)
	}
	// No Traefik met: the labels become a host Traefik.
	if alone := withTraefikLabels(nil, parseTraefikLabels("/x\ntraefik.http.routers.r.rule=Host(`a.pi.gov.br`)\n")); len(alone) != 1 || alone[0].Container != "" || len(alone[0].Sites) != 1 {
		t.Errorf("alone = %+v", alone)
	}
	// Labels found in a container frame (Coolify's own docker CLI) are not read.
	inFrame := webServersFrom(webSections("@@traefiklabels\n/x\ntraefik.http.routers.r.rule=Host(`a.pi.gov.br`)\n"))
	if len(inFrame) != 0 {
		t.Errorf("a label section alone made servers %+v", inFrame)
	}
}

// The label script's shell side, run for real with a stand-in docker: only
// container names and the router/port labels leave — never a middleware's
// basic-auth users, never another label.
func TestTraefikLabelsScriptRuns(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	bin := t.TempDir()
	docker := "#!/bin/sh\ncase \"$1\" in\n  ps) printf 'aaa\\nbbb\\n' ;;\n  inspect) printf '%s\\n' '//coolify-app' " +
		"'traefik.http.routers.r.rule=Host(`app.pi.gov.br`)' " +
		"'traefik.http.middlewares.auth.basicauth.users=admin:$apr1$SEGREDO' " +
		"'traefik.http.services.s.loadbalancer.server.port=3000' " +
		"'coolify.managed=true' " +
		"'traefik.enable=true' ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", "T=''; P(){ printf '@@%s\\n' \"$1\"; }\n"+traefikLabelsScript)
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	for _, leak := range []string{"SEGREDO", "basicauth", "middlewares", "coolify.managed", "traefik.enable"} {
		if strings.Contains(string(out), leak) {
			t.Errorf("output holds %q:\n%s", leak, out)
		}
	}
	sec := webSections(string(out))["traefiklabels"]
	sites := parseTraefikLabels(sec)
	if len(sites) != 1 || sites[0].Names[0] != "app.pi.gov.br" || !reflect.DeepEqual(sites[0].Proxy, []string{"http://coolify-app:3000"}) {
		t.Fatalf("sites = %+v, from:\n%s", sites, out)
	}
}
