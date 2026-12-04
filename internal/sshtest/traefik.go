package sshtest

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// traefikInnerScript is webInnerScript's Traefik part (it reuses $T and P):
// it runs where the traefik binary is — in practice inside the Traefik
// container, which the probe enters like any other. Traefik knows every name
// it routes, whatever provider configured it (Docker labels, Swarm, a file
// written by a panel such as Easypanel), and the applications behind it only
// see their container's address. Two sources, in order:
//   - its API on 127.0.0.1:8080 (api.insecure, as Coolify runs it): "@routers
//     <json>" and "@services <json>". Those two endpoints hold names, rules
//     and server URLs; middlewares, where basic-auth users live, are not asked.
//   - else its file provider: only the Host(...) expressions are taken out of
//     the dynamic files ("@rule ..."), never the files themselves.
//
// shortcut: the API is only tried on 8080 (the default entry point); a
// renamed one falls back to the files. A label-only setup (Coolify) is read
// from the host instead: traefikLabelsScript. B holds a backtick: this script sits in a Go raw string.
// BRIDGE_ROOT prefixes every path it reads, for the tests' fake root.
const traefikInnerScript = `if command -v traefik >/dev/null 2>&1; then
  P traefik
  F(){ if command -v wget >/dev/null 2>&1; then $T wget -qO- -T 5 "http://127.0.0.1:8080$1" 2>/dev/null; elif command -v curl >/dev/null 2>&1; then $T curl -fsS -m 5 "http://127.0.0.1:8080$1" 2>/dev/null; fi; }
  r=$(F /api/http/routers | head -c 524288 | tr -d '\n')
  if [ -n "$r" ]; then
    printf '@routers %s\n' "$r"
    printf '@services %s\n' "$(F /api/http/services | head -c 524288 | tr -d '\n')"
  else
    B=$(printf '\140'); R=${BRIDGE_ROOT:-}
    a=$(tr '\0' '\n' <"$R/proc/1/cmdline" 2>/dev/null)
    d=$(printf '%s\n' "$a" | sed -n 's/^--providers\.file\.directory=//p; s/^--providers\.file\.filename=//p')
    for f in $(printf '%s\n' "$a" | sed -n 's/^--[cC]onfig[fF]ile=//p') /etc/traefik/traefik.yml /etc/traefik/traefik.yaml /etc/traefik/traefik.toml; do
      [ -f "$R$f" ] && d="$d $(sed -n 's/^[[:space:]]*directory[[:space:]]*[:=][[:space:]]*//p; s/^[[:space:]]*filename[[:space:]]*[:=][[:space:]]*//p' "$R$f" | tr -d "\"'")"
    done
    for x in $d /etc/traefik/dynamic /etc/traefik/conf.d /data/config; do
      $T grep -rhoE "Host\\([${B}\"][^)]*\\)" "$R$x" 2>/dev/null
    done | sort -u | head -n 500 | sed 's/^/@rule /'
  fi
fi
`

// traefikLabelsScript runs on the host (webInnerScript, but only the host's
// "@@traefiklabels" section is read): Coolify and docker-compose configure
// Traefik through container labels, which the Traefik container can't see.
// Of every running container's labels only the router rule, its service and
// tls flag, and the service port go out, after the container's name —
// middleware labels, where basic-auth users live, are filtered on the VM.
const traefikLabelsScript = `if command -v docker >/dev/null 2>&1; then
  DK(){ $T docker "$@" 2>/dev/null || { [ -n "$SUDO" ] && $T sudo -n docker "$@" 2>/dev/null; }; }
  ids=$(DK ps -q | head -n 200)
  l=$([ -n "$ids" ] && DK inspect --format '/{{.Name}}{{range $k, $v := .Config.Labels}}{{"\n"}}{{$k}}={{$v}}{{end}}' $ids | grep -E '^/|^traefik\.http\.routers\.[^.=]+\.(rule|service|tls)=|^traefik\.http\.services\.[^.=]+\.loadbalancer\.server\.port=')
  if printf '%s\n' "$l" | grep -q '^traefik\.http\.routers\.'; then P traefiklabels; printf '%s\n' "$l" | head -n 5000; fi
fi
`

// parseTraefikLabels turns the host's @@traefiklabels section into sites: a
// router's Host names, its PathPrefix as the location, and as target the
// labeled container itself on the router's service port (the only service's
// port when the router names none; 80 without any).
func parseTraefikLabels(text string) []WebSite {
	type router struct {
		rule, service string
		tls           bool
	}
	type ctr struct {
		name    string
		routers map[string]*router
		ports   map[string]string
	}
	var ctrs []*ctr
	var cur *ctr
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "/") {
			cur = &ctr{name: strings.TrimLeft(line, "/"), routers: map[string]*router{}, ports: map[string]string{}}
			ctrs = append(ctrs, cur)
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || cur == nil {
			continue
		}
		parts := strings.Split(key, ".")
		switch {
		case len(parts) == 5 && parts[1] == "http" && parts[2] == "routers":
			r := cur.routers[parts[3]]
			if r == nil {
				r = &router{}
				cur.routers[parts[3]] = r
			}
			switch parts[4] {
			case "rule":
				r.rule = val
			case "service":
				r.service = val
			case "tls":
				r.tls = val == "true"
			}
		case len(parts) == 7 && parts[1] == "http" && parts[2] == "services" && parts[6] == "port":
			cur.ports[parts[3]] = val
		}
	}
	set := newTraefikSites()
	for _, c := range ctrs {
		for _, r := range c.routers {
			port := c.ports[r.service]
			if port == "" && len(c.ports) == 1 {
				for _, p := range c.ports {
					port = p
				}
			}
			if port == "" {
				port = "80"
			}
			path := ""
			if m := traefikPathRule.FindStringSubmatch(r.rule); m != nil && m[1] != "/" {
				path = m[1]
			}
			for _, h := range traefikHosts(r.rule) {
				set.add(h, path, r.tls, []string{"http://" + c.name + ":" + port})
			}
		}
	}
	return set.sites()
}

// withTraefikLabels gives the host's label sites to its Traefik: merged by
// name into the first Traefik server found (its error, if any, cleared — the
// labels are where this Traefik's routes are), or as a host Traefik when the
// probe met none.
func withTraefikLabels(servers []WebServer, sites []WebSite) []WebServer {
	if len(sites) == 0 {
		return servers
	}
	for i := range servers {
		if servers[i].Kind != "traefik" {
			continue
		}
		ws := &servers[i]
		ws.Error = ""
		at := map[string]int{}
		for j, s := range ws.Sites {
			at[s.Names[0]] = j
		}
		for _, s := range sites {
			j, ok := at[s.Names[0]]
			if !ok {
				ws.Sites = append(ws.Sites, s)
				continue
			}
			have := &ws.Sites[j]
			have.TLS = have.TLS || s.TLS
			for _, l := range s.Locations {
				known := false
				for _, hl := range have.Locations {
					known = known || hl.Path == l.Path
				}
				if !known {
					have.Locations = append(have.Locations, l)
				}
			}
			for _, t := range s.Proxy {
				have.Proxy = appendUnique(have.Proxy, t)
			}
		}
		sort.Slice(ws.Sites, func(a, b int) bool { return ws.Sites[a].Names[0] < ws.Sites[b].Names[0] })
		return servers
	}
	return append(servers, WebServer{Kind: "traefik", Sites: sites})
}

// traefikSites gathers sites by name and path, for both Traefik sources.
type traefikSites struct {
	tls  map[string]bool
	locs map[string]map[string][]string
}

func newTraefikSites() *traefikSites {
	return &traefikSites{tls: map[string]bool{}, locs: map[string]map[string][]string{}}
}

func (t *traefikSites) add(name, path string, tls bool, targets []string) {
	if t.locs[name] == nil {
		t.locs[name] = map[string][]string{}
	}
	t.tls[name] = t.tls[name] || tls
	if _, ok := t.locs[name][path]; !ok {
		t.locs[name][path] = nil
	}
	for _, x := range targets {
		t.locs[name][path] = appendUnique(t.locs[name][path], x)
	}
}

// sites lists them by name; a name with no known target is still a site.
func (t *traefikSites) sites() []WebSite {
	names := make([]string, 0, len(t.locs))
	for n := range t.locs {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []WebSite
	for _, n := range names {
		s := WebSite{Names: []string{n}, TLS: t.tls[n]}
		paths := make([]string, 0, len(t.locs[n]))
		for p := range t.locs[n] {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			if len(t.locs[n][p]) == 0 {
				continue
			}
			s.Locations = append(s.Locations, WebLocation{Path: p, Proxy: t.locs[n][p]})
			for _, x := range t.locs[n][p] {
				s.Proxy = appendUnique(s.Proxy, x)
			}
		}
		out = append(out, s)
	}
	return out
}

type traefikRouter struct {
	Name     string `json:"name"`
	Rule     string `json:"rule"`
	Service  string `json:"service"`
	Provider string `json:"provider"`
	Status   string `json:"status"`
	TLS      *struct {
	} `json:"tls"`
}

type traefikService struct {
	Name         string `json:"name"`
	LoadBalancer *struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
	} `json:"loadBalancer"`
}

var (
	// Host(`a`, `b`) — not HostRegexp(...) nor HostSNI(...).
	traefikHostRule = regexp.MustCompile("\\bHost\\(([^)]*)\\)")
	// A v3 rule quotes its values with backticks or double quotes.
	traefikPathRule = regexp.MustCompile("\\bPathPrefix\\([`\"]([^`\"]+)[`\"]")
	traefikQuoted   = regexp.MustCompile("[`\"]([^`\"]+)[`\"]")
)

// traefikHosts lists the names a router rule matches by Host(...).
func traefikHosts(rule string) []string {
	var out []string
	for _, m := range traefikHostRule.FindAllStringSubmatch(rule, -1) {
		for _, q := range traefikQuoted.FindAllStringSubmatch(m[1], -1) {
			out = appendUnique(out, strings.ToLower(q[1]))
		}
	}
	return out
}

// parseTraefik turns the @@traefik section into one WebServer of kind
// "traefik": a site per name a router matches, the router's PathPrefix as the
// location, its service's servers as targets (none when only the file
// provider's rules were read). A Traefik that told nothing carries an Error,
// so its previous web routes are kept (see RecordWebDNS).
func parseTraefik(text string) []WebServer {
	var routersJSON, servicesJSON string
	var rules []string
	for _, line := range strings.Split(text, "\n") {
		tag, body, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch tag {
		case "@routers":
			routersJSON = body
		case "@services":
			servicesJSON = body
		case "@rule":
			rules = append(rules, body)
		}
	}
	ws := WebServer{Kind: "traefik"}
	set := newTraefikSites()
	add := set.add
	switch {
	case routersJSON != "":
		var routers []traefikRouter
		if json.Unmarshal([]byte(routersJSON), &routers) != nil {
			ws.Error = "Traefik API: " + firstLine(routersJSON)
			return []WebServer{ws}
		}
		var svcs []traefikService
		_ = json.Unmarshal([]byte(servicesJSON), &svcs)
		servers := map[string][]string{}
		for _, s := range svcs {
			if s.LoadBalancer == nil {
				continue
			}
			for _, sv := range s.LoadBalancer.Servers {
				if sv.URL != "" {
					servers[s.Name] = appendUnique(servers[s.Name], strings.TrimSuffix(sv.URL, "/"))
				}
			}
		}
		for _, r := range routers {
			if r.Provider == "internal" || r.Status == "disabled" {
				continue // Traefik's own dashboard and API routers
			}
			targets := servers[r.Service]
			if targets == nil && r.Provider != "" {
				targets = servers[r.Service+"@"+r.Provider]
			}
			path := ""
			if m := traefikPathRule.FindStringSubmatch(r.Rule); m != nil && m[1] != "/" {
				path = m[1]
			}
			for _, h := range traefikHosts(r.Rule) {
				add(h, path, r.TLS != nil, targets)
			}
		}
	case len(rules) > 0:
		for _, rule := range rules {
			for _, h := range traefikHosts(rule) {
				add(h, "", false, nil)
			}
		}
	default:
		// Labels read on the host may still fill it in (withTraefikLabels).
		ws.Error = "Traefik: its API did not answer on 127.0.0.1:8080 and no file provider rule was found"
		return []WebServer{ws}
	}
	ws.Sites = set.sites()
	return []WebServer{ws}
}
