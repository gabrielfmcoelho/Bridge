package models

import "time"

// DNSRecord is a managed domain entry, optionally linked to hosts via
// dns_host_links. Persistence lives in internal/store.DNSRepo — this file is
// the pure data type only.
type DNSRecord struct {
	ID          int64     `json:"id"`
	Domain      string    `json:"domain"`
	HasHTTPS    bool      `json:"has_https"`
	Situacao    string    `json:"situacao"`
	Responsavel string    `json:"responsavel"`
	Observacoes string    `json:"observacoes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// DeletedAt is set while the record sits in the trash.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	DNSCert
	DNSObservation
	DNSExternal
}

// DNSObservation is the domain as last seen from outside (embedded, flat
// JSON). ObsRecordType is "A" or "CNAME" ("" = did not resolve or is an IP
// literal); ObsTarget is the addresses (", "-joined) or the CNAME target —
// usually a proxy's public address, so it need not match the linked host's
// IP. Status codes are 0 when the port gave no HTTP answer. ObsStatus is one
// of online / no_content / error / offline. ObservedAt nil = never probed.
// ObsRedirect is where the name sends a visitor when that is another host
// ("https://other.example/path", no query), "" otherwise; ObsRedirectError is
// what is wrong with that destination's certificate ("" = fine or not https):
// one hop, the destination's own redirects are not followed.
type DNSObservation struct {
	ObsRecordType  string     `json:"obs_record_type"`
	ObsTarget      string     `json:"obs_target"`
	ObsHTTPStatus  int        `json:"obs_http_status"`
	ObsHTTPSStatus int        `json:"obs_https_status"`
	ObsStatus      string     `json:"obs_status"`
	ObservedAt     *time.Time `json:"observed_at"`

	ObsRedirect      string `json:"obs_redirect"`
	ObsRedirectError string `json:"obs_redirect_error"`
}

// DNSExternal is the domain as resolved from outside the network, posted by
// `sshcm dns-external-scan` (Bridge's own probe sees the internal answer).
// ExtTarget has ObsTarget's format; ExtObservedAt nil = never scanned from
// outside, set with an empty ExtTarget = the name is not public. Proxy is
// read-only: ProxySslip for an sslip.io name, else the alias
// (dns_proxy_aliases) of an internal target, else of an external one, else
// ProxyOther when the record has a target no alias claims,
// "" when it resolved nowhere.
type DNSExternal struct {
	ExtTarget     string     `json:"ext_target"`
	ExtObservedAt *time.Time `json:"ext_observed_at"`
	Proxy         string     `json:"proxy"`
}

// ProxyOther is DNSExternal.Proxy for a target no alias claims.
const ProxyOther = "outros"

// ProxySslip is DNSExternal.Proxy for an sslip.io name, whatever its target:
// it reaches the address it spells directly, no proxy in front.
const ProxySslip = "sslip.io"

// DNSProxyAlias names the entry point behind one target: an address or a
// CNAME target, lowercase. Several targets may share an alias.
type DNSProxyAlias struct {
	Target string `json:"target"`
	Alias  string `json:"alias"`
}

// DNSCert is the domain's TLS certificate as last read by the cert scan
// (embedded in DNSRecord, so the JSON stays flat). CertCheckedAt nil = never
// scanned. CertError with nil CertExpiresAt = unreachable (dial/handshake
// failed); CertError with CertExpiresAt set = the cert was read but did not
// verify (self-signed, expired, wrong name, ...). CertSANs is the DNS names
// joined with ", ".
type DNSCert struct {
	CertNotBefore *time.Time `json:"cert_not_before"`
	CertExpiresAt *time.Time `json:"cert_expires_at"`
	CertIssuer    string     `json:"cert_issuer"`
	CertSubject   string     `json:"cert_subject"`
	CertSANs      string     `json:"cert_sans"`
	CertError     string     `json:"cert_error"`
	CertCheckedAt *time.Time `json:"cert_checked_at"`
}

// DNSFilter is the value object describing list/count predicates, sort, and
// pagination for DNS records. Consumed by store.DNSRepo.ListFiltered /
// CountFiltered. HasHTTPS is tri-state: "" (any), "yes", "no". Cert is a
// certificate bucket: "" (any), "expired", "7" / "30" (expires within that
// many days, not yet expired), "error", "unscanned" (has_https, never scanned).
type DNSFilter struct {
	Search      string
	Situacao    string
	Tag         string
	Responsavel string
	HasHTTPS    string
	HasHosts    string // "yes" | "no": has / has no linked host
	HasServices string // "yes" | "no": has / has no linked service
	Cert        string
	Proxy       string // "" (any), an alias, ProxyOther, ProxySslip, or "none" (no target)
	SortBy      string
	SortDir     string
	Page        int
	PerPage     int
}
