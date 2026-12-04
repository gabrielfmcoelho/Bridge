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
// renamed one falls back to the files, and a label-only setup with no API
// yields nothing. B holds a backtick: this script sits in a Go raw string.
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
	type site struct {
		tls  bool
		locs map[string][]string
	}
	sites := map[string]*site{}
	add := func(name, path string, tls bool, targets []string) {
		st := sites[name]
		if st == nil {
			st = &site{locs: map[string][]string{}}
			sites[name] = st
		}
		st.tls = st.tls || tls
		if _, ok := st.locs[path]; !ok {
			st.locs[path] = nil
		}
		for _, t := range targets {
			st.locs[path] = appendUnique(st.locs[path], t)
		}
	}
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
		ws.Error = "Traefik: its API did not answer on 127.0.0.1:8080 and no file provider rule was found"
		return []WebServer{ws}
	}
	names := make([]string, 0, len(sites))
	for n := range sites {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		st := sites[n]
		s := WebSite{Names: []string{n}, TLS: st.tls}
		paths := make([]string, 0, len(st.locs))
		for p := range st.locs {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			if len(st.locs[p]) == 0 {
				continue // a name with no known target is still a site
			}
			s.Locations = append(s.Locations, WebLocation{Path: p, Proxy: st.locs[p]})
			for _, t := range st.locs[p] {
				s.Proxy = appendUnique(s.Proxy, t)
			}
		}
		ws.Sites = append(ws.Sites, s)
	}
	return []WebServer{ws}
}
