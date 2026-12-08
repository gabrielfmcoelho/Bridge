package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
)

// DNSRepo owns SQL for dns_records and the dns_host_links junction. Used by the
// DNS service (enrichment) and inline by host/service/tool/dashboard handlers.
type DNSRepo struct {
	db *sql.DB
}

// NewDNSRepo constructs a DNSRepo over the given DB handle.
func NewDNSRepo(db *sql.DB) *DNSRepo { return &DNSRepo{db: db} }

const dnsCols = `id, domain, has_https, situacao, responsavel, observacoes, created_at, updated_at,
	cert_not_before, cert_expires_at, cert_issuer, cert_subject, cert_sans, cert_error, cert_checked_at, deleted_at,
	obs_record_type, obs_target, obs_http_status, obs_https_status, obs_status, observed_at,
	ext_target, ext_observed_at, ` + dnsProxyExpr + ` AS proxy, obs_redirect, obs_redirect_error`

// dnsProxyExpr is models.DNSExternal.Proxy: "sslip.io" for an sslip.io name
// (it reaches the address it spells, whatever proxy that address is aliased
// to), else the alias of one of the record's internal targets, else of an
// external one (the team works from inside the network, so that view names
// the proxy first), else "outros" when it has a target, "" when it has none.
const dnsProxyExpr = `CASE WHEN ` + dnsSslipExpr + ` THEN '` + models.ProxySslip + `' ELSE COALESCE(
	(SELECT a.alias FROM dns_proxy_aliases a WHERE a.target = ANY(string_to_array(lower(dns_records.obs_target), ', ')) ORDER BY a.alias LIMIT 1),
	(SELECT a.alias FROM dns_proxy_aliases a WHERE a.target = ANY(string_to_array(lower(dns_records.ext_target), ', ')) ORDER BY a.alias LIMIT 1),
	CASE WHEN dns_records.ext_target <> '' OR dns_records.obs_target <> '' THEN '` + models.ProxyOther + `' ELSE '' END) END`

// dnsSslipExpr: the record is an sslip.io name (proxy "sslip.io").
const dnsSslipExpr = `dns_records.domain ~* '\.sslip\.io\.?(:[0-9]+)?$'`

// dnsLive keeps trashed records out of every live read.
const dnsLive = "dns_records.deleted_at IS NULL"

func scanDNS(scanner interface{ Scan(...any) error }, d *models.DNSRecord) error {
	return scanner.Scan(&d.ID, &d.Domain, &d.HasHTTPS, &d.Situacao, &d.Responsavel, &d.Observacoes, &d.CreatedAt, &d.UpdatedAt,
		&d.CertNotBefore, &d.CertExpiresAt, &d.CertIssuer, &d.CertSubject, &d.CertSANs, &d.CertError, &d.CertCheckedAt, &d.DeletedAt,
		&d.ObsRecordType, &d.ObsTarget, &d.ObsHTTPStatus, &d.ObsHTTPSStatus, &d.ObsStatus, &d.ObservedAt,
		&d.ExtTarget, &d.ExtObservedAt, &d.Proxy, &d.ObsRedirect, &d.ObsRedirectError)
}

// Create inserts a DNS record and sets d.ID.
func (r *DNSRepo) Create(ctx context.Context, d *models.DNSRecord) error {
	id, err := database.InsertReturningID(r.db,
		`INSERT INTO dns_records (domain, has_https, situacao, responsavel, observacoes) VALUES (?, ?, ?, ?, ?)`,
		d.Domain, d.HasHTTPS, d.Situacao, d.Responsavel, d.Observacoes,
	)
	if err != nil {
		return err
	}
	d.ID = id
	return nil
}

// Get returns a DNS record by id, or (nil, nil) if absent (or invisible to the
// caller's entidade scope).
func (r *DNSRepo) Get(ctx context.Context, id int64) (*models.DNSRecord, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	d := &models.DNSRecord{}
	err := scanDNS(r.db.QueryRowContext(ctx, `SELECT `+dnsCols+` FROM dns_records WHERE id = ? AND `+dnsLive+` AND `+vis, append([]any{id}, vargs...)...), d)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return d, err
}

// List returns all DNS records ordered by domain.
func (r *DNSRepo) List(ctx context.Context) ([]models.DNSRecord, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	rows, err := r.db.QueryContext(ctx, `SELECT `+dnsCols+` FROM dns_records WHERE `+dnsLive+` AND `+vis+` ORDER BY domain`, vargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []models.DNSRecord
	for rows.Next() {
		var d models.DNSRecord
		if err := scanDNS(rows, &d); err != nil {
			return nil, err
		}
		records = append(records, d)
	}
	return records, rows.Err()
}

// dnsWhere builds the shared WHERE predicates (and bound args) for the filtered
// list/count queries. Mirrors projectWhere, including the soft-delete
// clause. Dynamic clauses use `?` placeholders
// (the driver rebinds `?`→$N), ILIKE search via database.LikeOp(), and a tag
// subquery against the unified tags table. Always ends with the entidade
// visibility predicate for the caller's scope.
func dnsWhere(ctx context.Context, f models.DNSFilter) ([]string, []any) {
	where := []string{dnsLive}
	var args []any

	if f.Search != "" {
		op := database.LikeOp()
		where = append(where, "(domain "+op+" ? OR id IN (SELECT rs.entity_id FROM responsaveis rs JOIN contacts c ON c.id = rs.contact_id AND c.deleted_at IS NULL WHERE rs.entity_type = 'dns' AND c.name "+op+" ?))")
		s := "%" + f.Search + "%"
		args = append(args, s, s)
	}
	if f.Situacao != "" {
		where = append(where, "situacao = ?")
		args = append(args, f.Situacao)
	}
	if f.Tag != "" {
		where = append(where, "id IN (SELECT entity_id FROM tags WHERE entity_type = 'dns' AND tag = ?)")
		args = append(args, f.Tag)
	}
	if f.Responsavel != "" {
		where = append(where, responsavelNameFilter("dns", "id"))
		args = append(args, f.Responsavel)
	}
	switch f.HasHTTPS {
	case "yes":
		where = append(where, "has_https = true")
	case "no":
		where = append(where, "has_https = false")
	}
	// Link filters count link rows, like the list's host_ids / services_count.
	for _, lf := range [][2]string{{f.HasHosts, "dns_host_links"}, {f.HasServices, "service_dns_links"}} {
		switch lf[0] {
		case "yes":
			where = append(where, "EXISTS (SELECT 1 FROM "+lf[1]+" l WHERE l.dns_id = dns_records.id)")
		case "no":
			where = append(where, "NOT EXISTS (SELECT 1 FROM "+lf[1]+" l WHERE l.dns_id = dns_records.id)")
		}
	}
	// Cert buckets: literal SQL only. "30" includes the "7" rows; both exclude
	// already-expired certs. The frontend's matchesCertFilter mirrors these.
	switch f.Cert {
	case "expired":
		where = append(where, "cert_expires_at < NOW()")
	case "7":
		where = append(where, "cert_expires_at >= NOW() AND cert_expires_at < NOW() + INTERVAL '7 days'")
	case "30":
		where = append(where, "cert_expires_at >= NOW() AND cert_expires_at < NOW() + INTERVAL '30 days'")
	case "error":
		// The name's own certificate, or the one of where it redirects to. An
		// sslip.io name spells an internal address no public CA signs: its
		// error is expected (frontend certFailing).
		where = append(where, "(cert_error <> '' OR obs_redirect_error <> '') AND NOT "+dnsSslipExpr)
	case "unscanned":
		where = append(where, "has_https = true AND cert_checked_at IS NULL")
	}
	switch f.Proxy {
	case "":
	case "none":
		where = append(where, dnsProxyExpr+" = ''")
	default:
		where = append(where, dnsProxyExpr+" = ?")
		args = append(args, f.Proxy)
	}
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	where = append(where, vis)
	args = append(args, vargs...)
	return where, args
}

// ListFiltered returns DNS records matching the filter, with sort + pagination
// applied. Mirrors ProjectRepo.ListFiltered. When f.PerPage <= 0 the result is
// unbounded (no LIMIT) — the path the frontend's full-list query uses.
func (r *DNSRepo) ListFiltered(ctx context.Context, f models.DNSFilter) ([]models.DNSRecord, error) {
	query := `SELECT ` + dnsCols + ` FROM dns_records`
	where, args := dnsWhere(ctx, f)
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}

	allowedSorts := map[string]string{
		"domain":   "domain",
		"situacao": "situacao",
		// The main responsável contact (the old free-text column is retired).
		"responsavel":     "(SELECT c.name FROM responsaveis rs JOIN contacts c ON c.id = rs.contact_id AND c.deleted_at IS NULL WHERE rs.entity_type = 'dns' AND rs.entity_id = dns_records.id AND rs.is_main LIMIT 1)",
		"cert_expires_at": "cert_expires_at",
		"proxy":           dnsProxyExpr,
	}
	sortCol := "domain"
	if col, ok := allowedSorts[f.SortBy]; ok {
		sortCol = col
	}
	sortDir := "ASC"
	if f.SortDir == "desc" {
		sortDir = "DESC"
	}
	query += " ORDER BY " + sortCol + " " + sortDir
	if sortCol == "cert_expires_at" { // never-scanned rows sink in both directions
		query += " NULLS LAST"
	}

	if f.PerPage > 0 {
		offset := 0
		if f.Page > 1 {
			offset = (f.Page - 1) * f.PerPage
		}
		query += fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, offset)
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []models.DNSRecord
	for rows.Next() {
		var d models.DNSRecord
		if err := scanDNS(rows, &d); err != nil {
			return nil, err
		}
		records = append(records, d)
	}
	return records, rows.Err()
}

// CountFiltered returns the number of DNS records matching the same predicates
// ListFiltered paginates over (no order/limit).
func (r *DNSRepo) CountFiltered(ctx context.Context, f models.DNSFilter) (int, error) {
	query := `SELECT COUNT(*) FROM dns_records`
	where, args := dnsWhere(ctx, f)
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	var count int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&count)
	return count, err
}

// Update writes the mutable fields of a DNS record by id. Invisible rows are
// untouched (0 rows affected).
func (r *DNSRepo) Update(ctx context.Context, d *models.DNSRecord) error {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	_, err := r.db.ExecContext(ctx,
		`UPDATE dns_records SET domain = ?, has_https = ?, situacao = ?, responsavel = ?, observacoes = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND `+dnsLive+` AND `+vis,
		append([]any{d.Domain, d.HasHTTPS, d.Situacao, d.Responsavel, d.Observacoes, d.ID}, vargs...)...,
	)
	return err
}

// SetCert stores the latest cert scan result for a DNS record. Invisible rows
// are untouched. updated_at is left alone: it tracks edits, not scans.
func (r *DNSRepo) SetCert(ctx context.Context, id int64, c models.DNSCert) error {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	_, err := r.db.ExecContext(ctx,
		`UPDATE dns_records SET cert_not_before = ?, cert_expires_at = ?, cert_issuer = ?, cert_subject = ?, cert_sans = ?, cert_error = ?, cert_checked_at = ? WHERE id = ? AND `+dnsLive+` AND `+vis,
		append([]any{c.CertNotBefore, c.CertExpiresAt, c.CertIssuer, c.CertSubject, c.CertSANs, c.CertError, c.CertCheckedAt, id}, vargs...)...,
	)
	return err
}

// SetObservation stores the latest DNS/HTTP probe of a record. Like SetCert,
// invisible rows are untouched and updated_at is left alone.
func (r *DNSRepo) SetObservation(ctx context.Context, id int64, o models.DNSObservation) error {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	_, err := r.db.ExecContext(ctx,
		`UPDATE dns_records SET obs_record_type = ?, obs_target = ?, obs_http_status = ?, obs_https_status = ?, obs_status = ?, observed_at = ?, obs_redirect = ?, obs_redirect_error = ? WHERE id = ? AND `+dnsLive+` AND `+vis,
		append([]any{o.ObsRecordType, o.ObsTarget, o.ObsHTTPStatus, o.ObsHTTPSStatus, o.ObsStatus, o.ObservedAt, o.ObsRedirect, o.ObsRedirectError, id}, vargs...)...,
	)
	return err
}

// SetExternalTarget stores what a domain resolves to from outside the
// network, by domain. False when no live record the caller can see holds it.
// Like SetObservation, updated_at is left alone.
func (r *DNSRepo) SetExternalTarget(ctx context.Context, domain, target string, at time.Time) (bool, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	res, err := r.db.ExecContext(ctx,
		`UPDATE dns_records SET ext_target = ?, ext_observed_at = ? WHERE lower(domain) = lower(?) AND `+dnsLive+` AND `+vis,
		append([]any{target, at, domain}, vargs...)...,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ProxyAliases returns every proxy alias, by alias then target. Global
// configuration: not scoped by entidade.
func (r *DNSRepo) ProxyAliases(ctx context.Context) ([]models.DNSProxyAlias, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT target, alias FROM dns_proxy_aliases ORDER BY alias, target`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []models.DNSProxyAlias{}
	for rows.Next() {
		var a models.DNSProxyAlias
		if err := rows.Scan(&a.Target, &a.Alias); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// ReplaceProxyAliases swaps the whole alias list (one tx).
func (r *DNSRepo) ReplaceProxyAliases(ctx context.Context, list []models.DNSProxyAlias) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM dns_proxy_aliases`); err != nil {
		return err
	}
	for _, a := range list {
		if _, err := tx.ExecContext(ctx, `INSERT INTO dns_proxy_aliases (target, alias) VALUES (?, ?)`, a.Target, a.Alias); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Delete moves a DNS record to the trash (its links, tags and grants stay, so
// a restore brings it back whole). Invisible rows are untouched.
func (r *DNSRepo) Delete(ctx context.Context, id int64) error {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	_, err := r.db.ExecContext(ctx,
		`UPDATE dns_records SET deleted_at = CURRENT_TIMESTAMP WHERE id = ? AND `+dnsLive+` AND `+vis,
		append([]any{id}, vargs...)...)
	return err
}

// ListTrash returns the visible records in the trash, latest first.
func (r *DNSRepo) ListTrash(ctx context.Context) ([]models.DNSRecord, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+dnsCols+` FROM dns_records WHERE deleted_at IS NOT NULL AND `+vis+` ORDER BY deleted_at DESC`, vargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []models.DNSRecord{}
	for rows.Next() {
		var d models.DNSRecord
		if err := scanDNS(rows, &d); err != nil {
			return nil, err
		}
		records = append(records, d)
	}
	return records, rows.Err()
}

// Restore takes a visible record out of the trash; false when there was none.
func (r *DNSRepo) Restore(ctx context.Context, id int64) (bool, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	res, err := r.db.ExecContext(ctx,
		`UPDATE dns_records SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL AND `+vis,
		append([]any{id}, vargs...)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// InTrash reports whether a trashed record holds this domain (a create would
// hit the UNIQUE key; the caller says "restore it" instead).
func (r *DNSRepo) InTrash(ctx context.Context, domain string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM dns_records WHERE lower(domain) = lower(?) AND deleted_at IS NOT NULL)`, domain).Scan(&exists)
	return exists, err
}

// SetHostLinks replaces a DNS record's host links among the hosts the caller
// can see (one tx); links to hosts it can't see are kept.
func (r *DNSRepo) SetHostLinks(ctx context.Context, dnsID int64, hostIDs []int64) error {
	return replaceVisibleLinks(ctx, r.db, `dns_host_links`, `dns_id`, dnsID, `host_id`, `hosts`, AssetHost, hostIDs)
}

// SetLinksForHost replaces a host's DNS links among the records the caller
// can see (one tx); links to records it can't see are kept.
func (r *DNSRepo) SetLinksForHost(ctx context.Context, hostID int64, dnsIDs []int64) error {
	return replaceVisibleLinks(ctx, r.db, `dns_host_links`, `host_id`, hostID, `dns_id`, `dns_records`, AssetDNS, dnsIDs)
}

// AddHostLink links a host to a DNS record without touching its other links.
// Reports whether a new row was added.
func (r *DNSRepo) AddHostLink(ctx context.Context, dnsID, hostID int64) (bool, error) {
	res, err := r.db.ExecContext(ctx, `INSERT INTO dns_host_links (dns_id, host_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, dnsID, hostID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// IDByDomain finds a record by domain, case-insensitively and unscoped (the
// Coolify sync must see every row to avoid duplicates). trashed reports a
// record in the trash: it still owns the domain, but nothing should link to it.
func (r *DNSRepo) IDByDomain(ctx context.Context, domain string) (id int64, found, trashed bool, err error) {
	err = r.db.QueryRowContext(ctx,
		`SELECT id, deleted_at IS NOT NULL FROM dns_records WHERE lower(domain) = lower(?) ORDER BY id LIMIT 1`, domain).Scan(&id, &trashed)
	if err == sql.ErrNoRows {
		return 0, false, false, nil
	}
	return id, err == nil, trashed, err
}

// SetServiceLinks replaces a DNS record's service links among the services
// the caller can see (one tx); links to services it can't see are kept.
func (r *DNSRepo) SetServiceLinks(ctx context.Context, dnsID int64, serviceIDs []int64) error {
	return replaceVisibleLinks(ctx, r.db, `service_dns_links`, `dns_id`, dnsID, `service_id`, `services`, AssetService, serviceIDs)
}

// ServiceIDs returns the ids of the services linked to a DNS record that the
// caller can see: a record shared across entidades must not reveal the other
// side's services, not even as ids or a count.
func (r *DNSRepo) ServiceIDs(ctx context.Context, dnsID int64) ([]int64, error) {
	return visibleLinkIDs(ctx, r.db, `service_dns_links`, `dns_id`, dnsID, `service_id`, `services`, AssetService)
}

// SetProjectLinks replaces a DNS record's direct project links among the
// projects the caller can see (one tx); the others are kept.
func (r *DNSRepo) SetProjectLinks(ctx context.Context, dnsID int64, projectIDs []int64) error {
	return replaceVisibleLinks(ctx, r.db, `project_dns_links`, `dns_id`, dnsID, `project_id`, `projects`, AssetProject, projectIDs)
}

// ProjectIDs returns the ids of the projects directly linked to a DNS record
// that the caller can see.
func (r *DNSRepo) ProjectIDs(ctx context.Context, dnsID int64) ([]int64, error) {
	return visibleLinkIDs(ctx, r.db, `project_dns_links`, `dns_id`, dnsID, `project_id`, `projects`, AssetProject)
}

// HostIDs returns the ids of the hosts linked to a DNS record that the caller
// can see.
func (r *DNSRepo) HostIDs(ctx context.Context, dnsID int64) ([]int64, error) {
	return visibleLinkIDs(ctx, r.db, `dns_host_links`, `dns_id`, dnsID, `host_id`, `hosts`, AssetHost)
}

// RecordsByHost returns all DNS records linked to a host, ordered by domain.
func (r *DNSRepo) RecordsByHost(ctx context.Context, hostID int64) ([]models.DNSRecord, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	// dns_host_links has only (dns_id, host_id), so dnsCols stays unambiguous.
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+dnsCols+` FROM dns_records JOIN dns_host_links l ON l.dns_id = dns_records.id
		 WHERE l.host_id = ? AND `+dnsLive+` AND `+vis+` ORDER BY domain`, append([]any{hostID}, vargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []models.DNSRecord
	for rows.Next() {
		var d models.DNSRecord
		if err := scanDNS(rows, &d); err != nil {
			return nil, err
		}
		records = append(records, d)
	}
	return records, rows.Err()
}

// Count returns the total number of DNS records visible to the caller.
func (r *DNSRepo) Count(ctx context.Context) (int, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM dns_records WHERE `+dnsLive+` AND `+vis, vargs...).Scan(&n)
	return n, err
}

// CountsByHost returns host_id → number of linked DNS records the caller can see.
func (r *DNSRepo) CountsByHost(ctx context.Context) (map[int64]int, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	rows, err := r.db.QueryContext(ctx, `SELECT l.host_id, COUNT(*) FROM dns_host_links l JOIN dns_records ON dns_records.id = l.dns_id AND `+dnsLive+` WHERE `+vis+` GROUP BY l.host_id`, vargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[int64]int)
	for rows.Next() {
		var hostID int64
		var cnt int
		if err := rows.Scan(&hostID, &cnt); err != nil {
			return nil, err
		}
		m[hostID] = cnt
	}
	return m, rows.Err()
}

func scanInt64s(rows *sql.Rows) ([]int64, error) {
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetByDomain returns the live record the caller can see for a domain
// (case-insensitive), or (nil, nil).
func (r *DNSRepo) GetByDomain(ctx context.Context, domain string) (*models.DNSRecord, error) {
	vis, vargs := VisibleExpr(ctx, AssetDNS, "dns_records.id")
	d := &models.DNSRecord{}
	err := scanDNS(r.db.QueryRowContext(ctx, `SELECT `+dnsCols+` FROM dns_records WHERE lower(domain) = lower(?) AND `+dnsLive+` AND `+vis+` ORDER BY id LIMIT 1`, append([]any{domain}, vargs...)...), d)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return d, err
}
