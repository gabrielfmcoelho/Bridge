package sshtest

import (
	"net"
	"net/url"
	"sort"
	"strings"
)

// How a route answers who calls it.
const (
	APISIXModeToken       = "token"       // openid-connect validates a bearer token
	APISIXModePublic      = "public"      // same targets as a token route, no check
	APISIXModePassthrough = "passthrough" // forwarded as is
	APISIXModeKeycloak    = "keycloak"    // the realm's own endpoints
)

// setAPISIXModes fills Mode and Internal of every route in place.
func setAPISIXModes(routes []APISIXRoute) {
	tokenTargets := map[string]bool{}
	for _, r := range routes {
		if hasPlugin(r, "openid-connect") {
			tokenTargets[targetsKey(r)] = true
		}
	}
	for i := range routes {
		r := &routes[i]
		switch {
		case hasPlugin(*r, "openid-connect"):
			r.Mode = APISIXModeToken
		case targetsKeycloak(*r):
			r.Mode = APISIXModeKeycloak
		case len(r.Targets) > 0 && tokenTargets[targetsKey(*r)]:
			r.Mode = APISIXModePublic
		default:
			r.Mode = APISIXModePassthrough
		}
		r.Internal = len(r.Hosts) > 0
		for _, h := range r.Hosts {
			ip := net.ParseIP(h)
			if !(ip != nil && (ip.IsPrivate() || ip.IsLoopback())) && !strings.HasSuffix(h, ".sslip.io") {
				r.Internal = false
			}
		}
	}
}

func hasPlugin(r APISIXRoute, name string) bool {
	for _, p := range r.Plugins {
		if p == name {
			return true
		}
	}
	return false
}

func targetsKey(r APISIXRoute) string {
	t := append([]string{}, r.Targets...)
	sort.Strings(t)
	return strings.Join(t, "\n")
}

func targetsKeycloak(r APISIXRoute) bool {
	for _, t := range r.Targets {
		if u, err := url.Parse(t); err == nil && u.Hostname() == "keycloak" {
			return true
		}
	}
	return false
}
