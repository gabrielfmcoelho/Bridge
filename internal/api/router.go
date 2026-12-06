package api

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/httpx"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// NewRouter creates the API mux with all routes and middleware.
func NewRouter(db *database.DB, configPath string) http.Handler {
	e := newEcho()

	// Wire the whole graph once (db → registry → deps → handlers), then bind the
	// short names the route table below uses to the container's handler fields.
	app := newApp(db, configPath)
	deps := app.deps
	ah := app.auth
	hh := app.host
	dh := app.dns
	ph := app.project
	sh := app.service
	oh := app.orchestrator
	ssh := app.ssh
	gh := app.graph
	dash := app.dashboard
	eh := app.enum
	sth := app.settings
	ih := app.issue
	rh := app.release
	th := app.tool
	ch := app.contact
	imh := app.importH
	bkh := app.backup
	gih := app.globalIssue
	hah := app.hostAlert
	hch := app.hostChamado
	ish := app.integrationSettings
	oah := app.oauth
	glh := app.gitlab
	pglh := app.projectGitlab
	aih := app.ai
	clh := app.coolify
	grh := app.grafana
	gwh := app.grafanaWebhook
	olh := app.outline
	glpih := app.glpi
	glpiv2h := app.glpiv2

	// Self-registering handler groups own their route+role tables next to their
	// handler (R2). The integration/misc groups further below are not yet
	// migrated and remain inline.
	rr := routeRegistrar{e: e, db: db}
	ah.registerRoutes(rr)           // /api/auth/*, /api/users/*
	app.apiToken.registerRoutes(rr) // /api/auth/tokens/*
	oah.registerRoutes(rr)          // /api/auth/oauth/*
	eth := app.entidade
	eth.registerRoutes(rr)         // /api/entidades/*, /api/assets/*
	hh.registerRoutes(rr)          // /api/hosts/*
	hah.registerRoutes(rr)         // /api/hosts/{slug}/alerts/*
	hch.registerRoutes(rr)         // /api/hosts/{slug}/chamados/*
	dh.registerRoutes(rr)          // /api/dns/*
	ph.registerRoutes(rr)          // /api/projects/*
	sh.registerRoutes(rr)          // /api/services/*
	app.proxmox.registerRoutes(rr) // /api/proxmox/*

	// (Legacy /api/services/{id}/credentials and /api/services/credentials/all
	// were removed in Phase 1 cutover — callers use /api/secrets directly.)

	// Unified secrets (Phase 1 — spec §6). Auth at the perimeter only;
	// per-row ACL (RBAC for shared, ownership for personal) lives in vault.
	secretRepo := deps.Secrets
	secretH := &secretHandlers{db: db, repo: secretRepo}
	secretH.registerRoutes(rr) // /api/secrets/*

	// /api/settings/routines: the daily scans (StartRoutines runs them).
	(&routineHandlers{rt: &routines{db: db, configPath: configPath}}).registerRoutes(rr)

	// (Per-secret /api/share/{token} retired in R3 — single-secret shares are
	// now bundles; redemption is GET /api/share-bundle/{token} below.)

	// Atlas REST API catalog (Phase A/B). Browsing is authenticated;
	// import/mutate is editor; delete is admin — applied per-route inside
	// register.
	apiCatalogH := &apiCatalogHandlers{db: db, allowPrivateFetch: atlasAllowPrivateFetch()}
	apiCatalogH.registerRoutes(rr)                 // /api/api-catalog/*
	(&databaseHandlers{db: db}).registerRoutes(rr) // /api/databases/*
	app.apiKey.registerRoutes(rr)                  // /api/api-catalog/{id}/keys*, /key-management*

	// Share bundles (Phase D). Authenticated owner routes + a public,
	// unwrapped redemption sibling to /api/share/{token}. Bundles reuse the
	// secret repo for crypto/ACL/reveal.
	bundleH := &bundleHandlers{repo: secretRepo, db: db}
	rr.auth("POST /api/share-bundles", bundleH.handleCreate)
	rr.auth("POST /api/share-bundles/reissue", bundleH.handleReissue)
	rr.role("admin", "POST /api/share-bundles/revoke-all", bundleH.handleRevokeAll)
	rr.role("admin", "POST /api/share-bundles/{id}/reveal", bundleH.handleReveal)
	rr.auth("GET /api/share-bundles", bundleH.handleList)
	rr.auth("PATCH /api/share-bundles/{id}", bundleH.handleRenew)
	rr.auth("PUT /api/share-bundles/{id}/items", bundleH.handleUpdateItems)
	rr.auth("PUT /api/share-bundles/{id}/details", bundleH.handleUpdateDetails)
	rr.auth("DELETE /api/share-bundles/{id}", bundleH.handleRevoke)
	rr.auth("POST /api/share-bundles/{id}/send", bundleH.handleSend)
	rr.auth("GET /api/share-bundles/{id}/access-log", bundleH.handleAccessLog)
	rr.auth("GET /api/projects/{id}/share-backlog", bundleH.handleBacklogPreview)
	rr.auth("GET /api/projects/{id}/share-topology", bundleH.handleTopologyPreview)
	// One meter for every public share route: a caller's budget is per address
	// and per link, whichever route it hits.
	shareMeter := auth.NewKeyMeter()
	publicBundleH := &publicBundleHandlers{repo: secretRepo, db: db, meter: shareMeter}
	rr.public("GET /api/share-bundle/{token}", publicBundleH.handleRedeem)
	(&shareFileHandlers{repo: secretRepo, db: db, meter: shareMeter}).registerRoutes(rr) // /api/share-files/*, files on links

	// Orchestrators
	oh.registerRoutes(rr) // /api/orchestrators/*

	// SSH operations
	ssh.registerRoutes(rr) // /api/ssh/*

	// Graph & Dashboard
	gh.registerRoutes(rr)   // /api/graph
	dash.registerRoutes(rr) // /api/dashboard

	// Enums
	eh.registerRoutes(rr) // /api/enums/*

	// Issues (project board + by-service)
	ih.registerRoutes(rr) // /api/projects/{id}/issues/*, /api/services/{id}/issues

	// Global issues
	gih.registerRoutes(rr) // /api/issues/*

	// Releases (public GET for timeline, auth for management)
	rh.registerRoutes(rr) // /api/releases/*

	// External tools (legacy /api/tools/{id}/credentials* removed in Phase 1 —
	// callers query /api/secrets?scope=service&parent_id=<tool.service_id>).
	th.registerRoutes(rr) // /api/tools/*

	// App settings (appearance + alert thresholds)
	sth.registerRoutes(rr) // /api/settings/appearance*, /api/settings/alerts

	// Integration settings, permissions, role mappings (admin only)
	ish.registerRoutes(rr) // /api/settings/integrations/*, /api/settings/permissions, /api/settings/role-mappings*

	// GitLab — per-user token (profile-level, optional)
	glh.registerRoutes(rr) // /api/gitlab/*

	// GitLab Code Management — per-project link management + aggregated commits (uses shared service PAT)
	pglh.registerRoutes(rr)                          // /api/projects/{id}/gitlab/*
	app.projectEmbed.registerRoutes(rr)              // /api/projects/{id}/embeds/*
	(&gestorHandlers{db: app.db}).registerRoutes(rr) // /api/gestor/*

	// AI / LLM integration
	aih.registerRoutes(rr) // /api/ai/*, /api/projects/{id}/ai/analyze

	// Grafana integration
	grh.registerRoutes(rr)           // /api/grafana/*, /api/hosts/{slug}/metrics/live, host/service grafana provision
	app.telemetry.registerRoutes(rr) // /api/telemetry/requests (SigNoz)
	app.gateway.registerRoutes(rr)   // /api/gateway/* (APISIX routes)
	app.sentinel.registerRoutes(rr)  // /api/sentinel/*, host + service Sentinel reads (Coolify)
	app.vuln.registerRoutes(rr)      // /api/vulnerabilities/*

	// Public webhook — no auth middleware; HMAC-signed by Grafana and verified in the handler.
	gwh.registerRoutes(rr) // POST /api/webhooks/grafana/alerts

	// GLPI integration
	glpih.registerRoutes(rr)   // /api/settings/integrations/glpi/*, /api/glpi/*, project/host glpi tickets
	glpiv2h.registerRoutes(rr) // /api/glpi-sead/* (SEAD/NTGD GLPI, independent integration)

	// Outline (wiki) integration
	olh.registerRoutes(rr) // /api/projects/{id}/wiki/*, /api/wiki/*

	// Coolify integration
	clh.registerRoutes(rr) // /api/coolify/*

	// Contacts
	ch.registerRoutes(rr)           // /api/contacts/*
	app.canvas.registerRoutes(rr)   // /api/canvases/*
	app.relation.registerRoutes(rr) // /api/relations

	// (/api/ssh-keys retired in v91 — host credentials are vault secrets:
	// /api/secrets?kind=host_cred.)

	// Bulk import (admin only)
	imh.registerRoutes(rr) // /api/import/*

	// Database backup/restore (admin only)
	bkh.registerRoutes(rr) // /api/backup, /api/restore

	// Tags
	rr.auth("GET /api/tags", handleTags(db))

	// API reference (ReDoc) at /docs; see docs_handlers.go.
	registerDocs(e, db)

	// loggingMiddleware is outermost: it installs the actor sink before auth runs
	// and times the full request (incl. CORS handling) through to its final status.
	return loggingMiddleware(corsMiddleware(e))
}

// newEcho returns the bare Echo router every route mounts on. Its own errors
// (unknown path 404, wrong method 405) use the canonical {"error": msg} shape
// instead of Echo's default body; handlers never return errors (see adapt).
func newEcho() *echo.Echo {
	e := echo.New()
	e.HideBanner, e.HidePort = true, true
	e.HTTPErrorHandler = func(err error, c echo.Context) {
		if c.Response().Committed {
			return
		}
		code, msg := http.StatusInternalServerError, "internal error"
		var he *echo.HTTPError
		if errors.As(err, &he) {
			code, msg = he.Code, strings.ToLower(fmt.Sprint(he.Message))
		} else {
			log.Printf("[api] %s %s: %v", c.Request().Method, scrubPath(c.Request().URL.Path), err)
		}
		httpx.WriteError(c.Response(), code, msg)
	}
	return e
}

// authenticated wraps a handler with RequireAuth middleware.
func authenticated(db *database.DB, next http.Handler) http.Handler {
	return auth.RequireAuth(db.SQL, next)
}

// authedRole wraps a handler with RequireAuth + RequireRole middleware.
func authedRole(db *database.DB, role string, next http.Handler) http.Handler {
	return auth.RequireAuth(db.SQL, auth.RequireRole(role, next))
}

// authedPermission wraps a handler with RequireAuth + RequirePermission middleware.
func authedPermission(db *database.DB, permission string, next http.Handler) http.Handler {
	return auth.RequireAuth(db.SQL, auth.RequirePermission(db.SQL, permission, next))
}

// handleTags godoc
//
//	@Summary		List distinct tags
//	@Description	Any role. Every distinct tag in use, or only those of one entity type.
//	@Tags			tags
//	@Produce		json
//	@Param			type	query		string	false	"Entity type to restrict to (e.g. host, service)"
//	@Success		200		{array}		string
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Router			/api/tags [get]
func handleTags(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		entityType := r.URL.Query().Get("type")
		tags := []string{}
		var err error
		if entityType != "" {
			tags, err = store.NewTagRepo(db.SQL).Distinct(r.Context(), entityType)
		} else {
			tags, err = store.NewTagRepo(db.SQL).AllDistinct(r.Context())
		}
		if err != nil {
			jsonError(w, http.StatusInternalServerError, "failed to list tags")
			return
		}
		jsonOK(w, tags)
	}
}

// pathInt64 extracts an int64 path parameter.
func pathInt64(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(r.PathValue(name), 10, 64)
}
