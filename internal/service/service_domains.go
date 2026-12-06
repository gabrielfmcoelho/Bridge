package service

import (
	"context"
	"database/sql"
	"net/url"
	"strings"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// ServiceDomains is the domains a service answers on, lower-case: its linked
// DNS records and its external URL's host. Traefik spans are matched on them.
func ServiceDomains(ctx context.Context, db *sql.DB, serviceID int64, externalURL string) ([]string, error) {
	ids, err := store.NewServiceRepo(db).DNSIDs(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		if d = CleanDomain(d); d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	dns := store.NewDNSRepo(db)
	for _, id := range ids {
		rec, err := dns.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			add(rec.Domain)
		}
	}
	if u, err := url.Parse(externalURL); err == nil {
		add(u.Hostname())
	}
	return out, nil
}

// CleanDomain lower-cases a domain and drops scheme, port and path; "" when
// it can't be one (or would break the comma-joined parameter).
func CleanDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	if i := strings.Index(d, "://"); i >= 0 {
		d = d[i+3:]
	}
	d, _, _ = strings.Cut(d, "/")
	d, _, _ = strings.Cut(d, ":")
	if d == "" || strings.ContainsAny(d, ", ") {
		return ""
	}
	return d
}
