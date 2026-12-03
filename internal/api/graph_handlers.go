package api

import (
	"net/http"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/topology"
)

type graphHandlers struct {
	db *database.DB
}

// handleGraph godoc
//
//	@Summary		Inventory graph
//	@Description	Any role. {"nodes": [graphNode], "edges": [graphEdge]} over visible hosts, DNS records, projects, services, APIs and databases; edges only between visible nodes.
//	@Tags			graph
//	@Produce		json
//	@Success		200	{object}	topology.Graph
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		500	{object}	httpx.ErrorResponse
//	@Router			/api/graph [get]
func (h *graphHandlers) handleGraph(w http.ResponseWriter, r *http.Request) {
	g, err := topology.Build(r.Context(), h.db.SQL)
	if err != nil {
		jsonErrorLogged(w, r, http.StatusInternalServerError, "failed to load graph", err)
		return
	}
	jsonOK(w, g)
}

// registerRoutes wires this group's routes (self-registration, R2).
func (h *graphHandlers) registerRoutes(rr routeRegistrar) {
	rr.auth("GET /api/graph", h.handleGraph)
}
