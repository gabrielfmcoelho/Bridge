package api

import (
	"net/http"
	"strconv"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

type gatewayHandlers struct {
	db *database.DB
}

func (h *gatewayHandlers) registerRoutes(rr routeRegistrar) {
	rr.perm("gateway.view", "GET /api/gateway", h.handleList)
	rr.auth("GET /api/gateway/routes", h.handleRoutes)
	rr.perm("gateway.view", "GET /api/gateway/gaps", h.handleGaps)
	rr.perm("gateway.view", "GET /api/gateway/bypass", h.handleBypass)
}

type gatewayResponse struct {
	Gateways []service.Gateway `json:"gateways"`
}

// handleList returns the APISIX nodes of the gateway hosts the caller sees.
//
//	@Summary		API gateways (APISIX) from the latest host scans
//	@Description	Needs gateway.view. One entry per APISIX node in a visible host's latest scan, with its routes, the web_routes rows recorded for each and the catalog API each route fronts. Hosts the caller can't see are absent.
//	@Tags			gateway
//	@Produce		json
//	@Success		200	{object}	gatewayResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Router			/api/gateway [get]
func (h *gatewayHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	gws, _, err := service.LoadGateways(r.Context(), h.db.SQL)
	if err != nil {
		jsonServerError(w, r, "load gateways", err)
		return
	}
	jsonOK(w, gatewayResponse{Gateways: gws})
}

// handleRoutes lists the gateway routes that front one catalog API.
//
//	@Summary		Gateway routes of an API
//	@Description	Any role that can see the API (404 otherwise). The routes of every visible gateway whose matched catalog API is api_id.
//	@Tags			gateway
//	@Produce		json
//	@Param			api_id		query		int	true	"Catalog API id"
//	@Param			page		query		int	false	"Page (1-based)"
//	@Param			per_page	query		int	false	"Page size (max 200); omitted = all"
//	@Success		200			{object}	ListEnvelope[service.GatewayRoute]
//	@Failure		400			{object}	httpx.ErrorResponse
//	@Failure		404			{object}	httpx.ErrorResponse
//	@Router			/api/gateway/routes [get]
func (h *gatewayHandlers) handleRoutes(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("api_id"), 10, 64)
	if err != nil || id <= 0 {
		jsonError(w, http.StatusBadRequest, "api_id is required")
		return
	}
	a, err := store.NewAPICatalogRepo(h.db.SQL).Get(r.Context(), id)
	if err != nil {
		jsonServerError(w, r, "load api", err)
		return
	}
	if a == nil {
		jsonError(w, http.StatusNotFound, "not found")
		return
	}
	gws, _, err := service.LoadGateways(r.Context(), h.db.SQL)
	if err != nil {
		jsonServerError(w, r, "load gateways", err)
		return
	}
	routes := []service.GatewayRoute{}
	for _, g := range gws {
		for _, rt := range g.Routes {
			if rt.APIID == id {
				routes = append(routes, rt)
			}
		}
	}
	jsonPaged(w, r, routes)
}

// handleGaps reports what the gateway and the catalog disagree on.
//
//	@Summary		Gateway gaps
//	@Description	Needs gateway.view. Visible catalog APIs with no route behind a gateway, routes matching no catalog API, and routes made by hand (not managed by the gateway bootstrap).
//	@Tags			gateway
//	@Produce		json
//	@Success		200	{object}	service.GatewayGaps
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Router			/api/gateway/gaps [get]
func (h *gatewayHandlers) handleGaps(w http.ResponseWriter, r *http.Request) {
	gws, apis, err := service.LoadGateways(r.Context(), h.db.SQL)
	if err != nil {
		jsonServerError(w, r, "load gateways", err)
		return
	}
	jsonOK(w, service.Gaps(gws, apis))
}

type bypassResponse struct {
	Backends []service.Backend `json:"backends"`
}

// handleBypass lists the other doors to each backend behind a gateway route.
//
//	@Summary		Doors around the gateway
//	@Description	Needs gateway.view. For each backend service a visible gateway route reaches: DNS names, other proxies' sites and catalog URLs that reach the same service, with the publicly exposed ones flagged (the ways around the gateway). Only records, hosts and services the caller sees are listed.
//	@Tags			gateway
//	@Produce		json
//	@Success		200	{object}	bypassResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Router			/api/gateway/bypass [get]
func (h *gatewayHandlers) handleBypass(w http.ResponseWriter, r *http.Request) {
	gws, apis, err := service.LoadGateways(r.Context(), h.db.SQL)
	if err != nil {
		jsonServerError(w, r, "load gateways", err)
		return
	}
	bs, err := service.LoadBypass(r.Context(), h.db.SQL, gws, apis)
	if err != nil {
		jsonServerError(w, r, "load bypass doors", err)
		return
	}
	jsonOK(w, bypassResponse{Backends: bs})
}
