package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/httpx"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// Daily routines: once a day, at a set time, Bridge runs the scans people
// otherwise start by hand — the Coolify sync (names, projects, closed PR
// previews), the DNS scan (targets, HTTP status, certificates, redirects) and
// a background scan of every host it can log in to. Off until an admin turns
// it on (Settings › Rotinas).
//
// One goroutine ticks every 30 s. A day is run once: the instance that first
// writes today's date into app_settings (an atomic claim) does it, so several
// instances, or a restart, never run it twice.

const (
	routinesKey       = "routines"             // RoutineSettings as JSON
	routinesDayKey    = "routines_last_day"    // "2006-01-02" of the last run, in the routine's zone
	routinesResultKey = "routines_last_result" // what the last run did
	// A run that missed its time (Bridge was down) still happens within this
	// window; later, it waits for tomorrow rather than scan in working hours.
	routineCatchUp = 2 * time.Hour
)

// RoutineSettings is what an admin sets. Time is "HH:MM" in Timezone (an IANA
// name). LastDay and LastResult are read-only.
type RoutineSettings struct {
	Enabled     bool   `json:"enabled"`
	Time        string `json:"time"`
	Timezone    string `json:"timezone"`
	SyncCoolify bool   `json:"sync_coolify"`
	ScanDNS     bool   `json:"scan_dns"`
	ScanHosts   bool   `json:"scan_hosts"`
	LastDay     string `json:"last_day"`
	LastResult  string `json:"last_result"`
}

func defaultRoutineSettings() RoutineSettings {
	// Settings saved before sync_coolify existed decode over these: it starts on.
	return RoutineSettings{Time: "04:00", Timezone: "America/Fortaleza", SyncCoolify: true, ScanDNS: true, ScanHosts: true}
}

// routineClock parses the settings' time of day and zone.
func routineClock(s RoutineSettings) (hour, minute int, loc *time.Location, err error) {
	t, err := time.Parse("15:04", s.Time)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("time must be HH:MM")
	}
	loc, err = time.LoadLocation(s.Timezone)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("unknown timezone %q", s.Timezone)
	}
	return t.Hour(), t.Minute(), loc, nil
}

// routineDue answers the day to run for, or "" when it isn't time: the
// routine is on, now is within routineCatchUp after today's set time, and
// today hasn't been run (lastDay).
func routineDue(now time.Time, s RoutineSettings, lastDay string) string {
	if !s.Enabled {
		return ""
	}
	h, m, loc, err := routineClock(s)
	if err != nil {
		return ""
	}
	now = now.In(loc)
	at := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, loc)
	today := now.Format("2006-01-02")
	if now.Before(at) || now.Sub(at) >= routineCatchUp || lastDay == today {
		return ""
	}
	return today
}

type routines struct {
	db         *database.DB
	configPath string
}

func (rt *routines) settings(ctx context.Context) RoutineSettings {
	repo := store.NewAppSettingsRepo(rt.db.SQL)
	s := defaultRoutineSettings()
	if raw := repo.Value(ctx, routinesKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &s)
	}
	s.LastDay, s.LastResult = repo.Value(ctx, routinesDayKey), repo.Value(ctx, routinesResultKey)
	return s
}

// run does the routine's work and stores what it did. The Coolify sync goes
// first (the DNS scan then sees the names it links), and it and the DNS scan
// run to the end here; the host scan is a background run like any other
// (Hosts › scans), which this only starts.
func (rt *routines) run(ctx context.Context, s RoutineSettings) string {
	ctx = store.WithSystemScope(ctx)
	var parts []string
	if s.SyncCoolify {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		res, err := runCoolifySync(cctx, rt.db, service.NewDNSService(rt.db.SQL))
		cancel()
		part := fmt.Sprintf("Coolify: %d resources, %d renamed, %d given a project, %d closed previews trashed, %d domains added",
			res.Resources, res.Renamed, res.ProjectsSet, res.PreviewsTrashed, res.DNS.Created)
		if err != nil {
			part = "Coolify: " + err.Error()
		}
		parts = append(parts, part)
	}
	if s.ScanDNS {
		dctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		sum, err := service.NewDNSService(rt.db.SQL).ScanCerts(dctx)
		cancel()
		part := fmt.Sprintf("DNS: %d observed, %d certificates read (%d failing), %d added", sum.Observed, sum.Scanned, sum.Failed, sum.Created)
		if err != nil {
			part += " — " + err.Error()
		}
		parts = append(parts, part)
	}
	if s.ScanHosts {
		parts = append(parts, rt.scanHosts(ctx))
	}
	result := time.Now().UTC().Format(time.RFC3339) + " " + strings.Join(parts, "; ")
	if err := store.NewAppSettingsRepo(rt.db.SQL).Set(ctx, routinesResultKey, result); err != nil {
		log.Printf("[routines] save result: %v", err)
	}
	log.Printf("[routines] %s", result)
	return result
}

// scanHosts starts one background scan run over the hosts Bridge can log in
// to (a key or password test that succeeded): scanning the others would only
// fill the run with refusals.
func (rt *routines) scanHosts(ctx context.Context) string {
	hosts, err := store.NewHostRepo(rt.db.SQL).List(ctx, models.HostFilter{})
	if err != nil {
		return "hosts: " + err.Error()
	}
	worked := func(st *string) bool { return st != nil && *st == "success" }
	var ids []int64
	for _, h := range hosts {
		if worked(h.KeyTestStatus) || worked(h.PasswordTestStatus) {
			ids = append(ids, h.ID)
		}
	}
	if len(ids) == 0 {
		return "hosts: none with a working login"
	}
	run := models.OSUpdateRun{Kind: models.RunKindScan, Concurrency: scanDefaultConcurrency}
	if err := store.NewOSUpdateRepo(rt.db.SQL).CreateRun(ctx, &run, ids); err != nil {
		return "hosts: " + err.Error()
	}
	osUpdates.start(rt.db.SQL, run, (&sshHandlers{db: rt.db, configPath: rt.configPath}).scanRunner())
	return fmt.Sprintf("hosts: scan run #%d started over %d of %d", run.ID, len(ids), len(hosts))
}

// StartRoutines runs the daily routine until ctx is cancelled.
func StartRoutines(ctx context.Context, db *database.DB, configPath string) {
	rt := &routines{db: db, configPath: configPath}
	go func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				s := rt.settings(ctx)
				day := routineDue(now, s, s.LastDay)
				if day == "" {
					continue
				}
				claimed, err := store.NewAppSettingsRepo(db.SQL).Claim(ctx, routinesDayKey, day)
				if err != nil {
					log.Printf("[routines] claim %s: %v", day, err)
					continue
				}
				if claimed {
					rt.run(ctx, s)
				}
			}
		}
	}()
}

type routineHandlers struct {
	rt *routines
}

// handleGet godoc
//
//	@Summary		Daily routines
//	@Description	Admin. The daily routine's settings: on or off, the time of day (HH:MM) and its timezone (IANA), whether it syncs Coolify and scans DNS and hosts, and the day and outcome of its last run.
//	@Tags			settings
//	@Produce		json
//	@Success		200	{object}	RoutineSettings
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Router			/api/settings/routines [get]
func (h *routineHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, h.rt.settings(r.Context()))
}

// handleUpdate godoc
//
//	@Summary		Set the daily routines
//	@Description	Admin. Partial: an omitted field keeps its value. time must be HH:MM and timezone an IANA name (400 otherwise). Off by default.
//	@Tags			settings
//	@Accept			json
//	@Produce		json
//	@Param			body	body		RoutineSettings	true	"Settings"
//	@Success		200		{object}	RoutineSettings
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Router			/api/settings/routines [put]
func (h *routineHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	s := h.rt.settings(r.Context()) // decode over the current values: omitted fields keep them
	if err := decodeJSON(r, &s); err != nil {
		jsonBadRequest(w, r, "invalid JSON", err)
		return
	}
	s.Time, s.Timezone = strings.TrimSpace(s.Time), strings.TrimSpace(s.Timezone)
	if _, _, _, err := routineClock(s); err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	stored := s
	stored.LastDay, stored.LastResult = "", "" // read-only: kept under their own keys
	raw, _ := json.Marshal(stored)
	if err := store.NewAppSettingsRepo(h.rt.db.SQL).Set(r.Context(), routinesKey, string(raw)); err != nil {
		jsonServerError(w, r, "failed to save the routines", err)
		return
	}
	jsonOK(w, h.rt.settings(r.Context()))
}

// handleRunNow godoc
//
//	@Summary		Run the daily routine now
//	@Description	Admin. Runs what the routine is set to scan, in the background, whether or not it is on and without counting as today's run. Answers 202 at once; the outcome lands in last_result.
//	@Tags			settings
//	@Produce		json
//	@Success		202	{object}	StatusResponse
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Router			/api/settings/routines/run [post]
func (h *routineHandlers) handleRunNow(w http.ResponseWriter, r *http.Request) {
	s := h.rt.settings(r.Context())
	// Detached from the request: the DNS scan takes minutes.
	go h.rt.run(context.WithoutCancel(r.Context()), s)
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (h *routineHandlers) registerRoutes(rr routeRegistrar) {
	rr.role("admin", "GET /api/settings/routines", h.handleGet)
	rr.role("admin", "PUT /api/settings/routines", h.handleUpdate)
	rr.role("admin", "POST /api/settings/routines/run", h.handleRunNow)
}
