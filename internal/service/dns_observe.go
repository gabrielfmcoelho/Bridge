package service

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
)

// observeClient answers with the first response it gets: no redirects
// followed (a 301 is the observation), any certificate accepted (the cert
// probe judges it), no keep-alive (each probe is one request).
var observeClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
	Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10},
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, spelledAddr(addr))
		},
	},
}

// probeObservation resolves the domain and reads the HTTP status on 80 and
// 443 (an explicit host:port is used for both). It never fails: what didn't
// answer stays empty / 0.
func probeObservation(ctx context.Context, domain string, now time.Time) models.DNSObservation {
	o := models.DNSObservation{ObservedAt: &now}
	host, _ := certTarget(domain)
	if net.ParseIP(host) == nil {
		o.ObsRecordType, o.ObsTarget = resolve(ctx, host)
	}
	target := strings.TrimSpace(domain)
	var httpTo, httpsTo string
	o.ObsHTTPStatus, _, httpTo = httpProbe(ctx, "http://"+target+"/", 0)
	o.ObsHTTPSStatus, _, httpsTo = httpProbe(ctx, "https://"+target+"/", 0)
	o.ObsStatus = obsStatus(o.ObsHTTPStatus, o.ObsHTTPSStatus)
	// Where a visitor ends up: the https answer first, as a browser tries it.
	for _, hop := range [][2]string{{"https://" + target + "/", httpsTo}, {"http://" + target + "/", httpTo}} {
		if to := leavesHost(hop[0], hop[1]); to != nil {
			o.ObsRedirect = to.Scheme + "://" + to.Host + to.EscapedPath()
			if to.Scheme == "https" {
				o.ObsRedirectError = probeCert(ctx, to.Host, now).CertError
			}
			break
		}
	}
	return o
}

// leavesHost returns where a redirect goes when it leaves the name: location
// (a Location header, maybe relative) resolved against from, with another
// host than from's. nil for no redirect, an unreadable one, or one that stays
// on the same host (http → https, a path). The query and fragment are
// dropped by the caller: they can carry tokens.
func leavesHost(from, location string) *url.URL {
	if location == "" {
		return nil
	}
	base, err := url.Parse(from)
	if err != nil {
		return nil
	}
	to, err := base.Parse(location)
	if err != nil || to.Hostname() == "" || (to.Scheme != "http" && to.Scheme != "https") {
		return nil
	}
	if strings.EqualFold(to.Hostname(), base.Hostname()) {
		return nil
	}
	return to
}

// resolve returns ("CNAME", target) when the name is an alias, else
// ("A", addresses). Both empty when it doesn't resolve.
func resolve(ctx context.Context, host string) (kind, target string) {
	return resolveWith(ctx, net.DefaultResolver, host)
}

// resolveWith is resolve asking r (the external scan may name a DNS server).
// An sslip.io name is answered from the name itself (SpelledIP).
func resolveWith(ctx context.Context, r *net.Resolver, host string) (kind, target string) {
	if ip := SpelledIP(host); ip != "" {
		return "A", ip
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if cname, err := r.LookupCNAME(ctx, host); err == nil {
		if c := strings.TrimSuffix(cname, "."); !strings.EqualFold(c, host) {
			return "CNAME", c
		}
	}
	addrs, err := r.LookupHost(ctx, host)
	if err != nil || len(addrs) == 0 {
		return "", ""
	}
	return "A", strings.Join(addrs, ", ")
}

// httpProbe is one request with observeClient (no redirect followed): the
// status, up to limit bytes of the body, and the Location header of a
// redirect. 0 when nothing answered.
func httpProbe(ctx context.Context, url string, limit int64) (code int, body, location string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", ""
	}
	resp, err := observeClient.Do(req)
	if err != nil {
		return 0, "", ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		location = resp.Header.Get("Location")
	}
	return resp.StatusCode, string(b), location
}

// obsStatus sums up the two ports the way the ETIPI inventory does: the best
// answer wins — any 2xx/3xx is online, else a 4xx is "no_content" (up but
// serving nothing), else a 5xx is "error", nothing at all is "offline".
func obsStatus(codes ...int) string {
	best := 0
	for _, c := range codes {
		if c > 0 && (best == 0 || c < best) {
			best = c
		}
	}
	switch {
	case best == 0:
		return "offline"
	case best < 400:
		return "online"
	case best < 500:
		return "no_content"
	default:
		return "error"
	}
}

// SpelledIP is the IPv4 address an sslip.io name spells, the way sslip.io's
// own DNS answers it — "7.gestor.10.0.122.83.sslip.io" and
// "app-10-0-122-91.sslip.io" — or "" for any other name. A port is ignored.
// Asking a resolver is pointless and can lie: the FortiGate answers its block
// page (208.91.112.55) for sslip.io from the Bridge server.
func SpelledIP(name string) string {
	host := strings.ToLower(strings.TrimSpace(name))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	rest, ok := strings.CutSuffix(strings.TrimSuffix(host, "."), ".sslip.io")
	if !ok {
		return ""
	}
	labels := strings.Split(rest, ".")
	dashed := strings.Split(labels[len(labels)-1], "-")
	for _, parts := range [][]string{labels, dashed} {
		if len(parts) < 4 {
			continue
		}
		if ip := net.ParseIP(strings.Join(parts[len(parts)-4:], ".")); ip != nil {
			return ip.String()
		}
	}
	return ""
}

// spelledAddr is addr ("host:port") aimed at the address its host spells
// (SpelledIP); any other addr comes back unchanged.
func spelledAddr(addr string) string {
	if host, port, err := net.SplitHostPort(addr); err == nil {
		if ip := SpelledIP(host); ip != "" {
			return net.JoinHostPort(ip, port)
		}
	}
	return addr
}
