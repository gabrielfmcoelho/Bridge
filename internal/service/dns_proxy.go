package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
)

// ErrDNSProxyInput marks a proxy alias list or an external scan payload the
// caller must fix (400); the message says what.
var ErrDNSProxyInput = errors.New("invalid input")

// ProxyAliases returns the proxy alias list.
func (s *DNSService) ProxyAliases(ctx context.Context) ([]models.DNSProxyAlias, error) {
	return s.dns.ProxyAliases(ctx)
}

// SetProxyAliases replaces the alias list and returns it as stored. Targets
// are trimmed and lowercased. Refused: a blank target or alias, a target
// listed twice, and the three names the proxy filter keeps for itself.
func (s *DNSService) SetProxyAliases(ctx context.Context, list []models.DNSProxyAlias) ([]models.DNSProxyAlias, error) {
	seen := map[string]bool{}
	for i := range list {
		a := &list[i]
		a.Target = strings.ToLower(strings.TrimSpace(a.Target))
		a.Alias = strings.TrimSpace(a.Alias)
		switch {
		case a.Target == "" || a.Alias == "":
			return nil, fmt.Errorf("%w: target and alias are required", ErrDNSProxyInput)
		case !validTarget(a.Target) || strings.Contains(a.Target, ","):
			return nil, fmt.Errorf("%w: target %q is not an address or a host name", ErrDNSProxyInput, a.Target)
		case strings.EqualFold(a.Alias, models.ProxyOther) || strings.EqualFold(a.Alias, models.ProxySslip) ||
			strings.EqualFold(a.Alias, "none"):
			return nil, fmt.Errorf("%w: alias %q is reserved", ErrDNSProxyInput, a.Alias)
		case seen[a.Target]:
			return nil, fmt.Errorf("%w: target %q is listed twice", ErrDNSProxyInput, a.Target)
		}
		seen[a.Target] = true
	}
	if err := s.dns.ReplaceProxyAliases(ctx, list); err != nil {
		return nil, err
	}
	return s.dns.ProxyAliases(ctx)
}

// ExternalScanItem is one domain as resolved from outside the network:
// Target in ObsTarget's format, "" when the name is not public.
type ExternalScanItem struct {
	Domain string `json:"domain"`
	Target string `json:"target"`
}

// ExternalScanSummary: Updated records, and the domains no live record the
// caller can see holds.
type ExternalScanSummary struct {
	Updated int      `json:"updated"`
	Unknown []string `json:"unknown"`
}

// RecordExternalScan stores the outside view of each domain. The whole
// payload is checked first: one bad target and nothing is written.
func (s *DNSService) RecordExternalScan(ctx context.Context, items []ExternalScanItem) (ExternalScanSummary, error) {
	for i := range items {
		it := &items[i]
		it.Domain = strings.TrimSpace(it.Domain)
		it.Target = strings.ToLower(strings.TrimSpace(it.Target))
		if it.Domain == "" || !validTarget(it.Target) {
			return ExternalScanSummary{}, fmt.Errorf("%w: item %d (%q)", ErrDNSProxyInput, i, it.Domain)
		}
	}
	sum := ExternalScanSummary{Unknown: []string{}}
	now := time.Now()
	for _, it := range items {
		found, err := s.dns.SetExternalTarget(ctx, it.Domain, it.Target, now)
		if err != nil {
			return sum, err
		}
		if found {
			sum.Updated++
		} else {
			sum.Unknown = append(sum.Unknown, it.Domain)
		}
	}
	return sum, nil
}

// ExternalTargets resolves each domain the way the native probe does
// (resolve), with this machine's resolver — off the VPN that is the outside
// view — or, when server is set ("1.1.1.1"), asking that DNS server. IP
// literals are skipped. A name the DNS says does not exist keeps an empty
// target; one whose lookup failed (resolver down, timeout) comes back in
// unresolved instead, so a flaky connection never records "not public".
// onDone, when set, is called once per name as it finishes (serialized).
func ExternalTargets(ctx context.Context, domains []string, server string, onDone func(domain, target string, ok bool)) (items []ExternalScanItem, unresolved []string) {
	r := net.DefaultResolver
	if server != "" {
		// Go's own client, pointed at server whatever resolv.conf says.
		r = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(server, "53"))
		}}
	}
	items = make([]ExternalScanItem, 0, len(domains))
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, certScanConcurrency)
	)
	for _, domain := range domains {
		host, _ := certTarget(domain)
		if net.ParseIP(host) != nil {
			continue
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			target, ok := resolveSure(ctx, r, host)
			mu.Lock()
			defer mu.Unlock()
			if onDone != nil {
				onDone(domain, target, ok)
			}
			if ok {
				items = append(items, ExternalScanItem{Domain: domain, Target: target})
			} else {
				unresolved = append(unresolved, domain)
			}
		})
	}
	wg.Wait()
	return items, unresolved
}

// resolveSure is resolve with a verdict: ok is false when both tries ended in
// a lookup error other than "no such host" (20 s at worst).
func resolveSure(ctx context.Context, r *net.Resolver, host string) (target string, ok bool) {
	for range 2 {
		if _, target = resolveWith(ctx, r, host); target != "" {
			return target, true
		}
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := r.LookupHost(lctx, host)
		cancel()
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return "", true
		}
	}
	return "", false
}

// InternalAnswers returns the domains whose target holds a private or
// loopback address: an outside resolver never answers one, so any here means
// the scan ran on the VPN (or against the internal DNS). A name that spells
// the address itself (10.0.122.91.sslip.io) answers it from anywhere and
// doesn't count.
func InternalAnswers(items []ExternalScanItem) []string {
	var domains []string
	for _, it := range items {
		for _, addr := range strings.Split(it.Target, ", ") {
			ip := net.ParseIP(addr)
			if ip == nil || !(ip.IsPrivate() || ip.IsLoopback()) {
				continue
			}
			if strings.Contains(it.Domain, addr) || strings.Contains(it.Domain, strings.ReplaceAll(addr, ".", "-")) {
				continue
			}
			domains = append(domains, it.Domain)
			break
		}
	}
	return domains
}

// validTarget accepts what resolve produces, lowercased: addresses joined
// with ", " or one host name. Empty is valid (did not resolve).
func validTarget(t string) bool {
	if len(t) > 512 {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune(".:-_, ", c)) {
			return false
		}
	}
	return true
}
