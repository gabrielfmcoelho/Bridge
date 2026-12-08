package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// The routine runs once a day, from its set time (in its own timezone) until
// the catch-up window closes; a day already run, or a routine that is off,
// never runs.
func TestRoutineDue(t *testing.T) {
	on := RoutineSettings{Enabled: true, Time: "04:00", Timezone: "America/Fortaleza"}
	utc := func(s string) time.Time {
		t.Helper()
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		name    string
		now     string
		s       RoutineSettings
		lastDay string
		want    string
	}{
		// 04:00 in Fortaleza (UTC-3) is 07:00 UTC.
		{"before its time", "2026-12-04T06:59:30Z", on, "2026-12-03", ""},
		{"at its time", "2026-12-04T07:00:10Z", on, "2026-12-03", "2026-12-04"},
		{"inside the catch-up window", "2026-12-04T08:59:00Z", on, "2026-12-03", "2026-12-04"},
		{"window closed: wait for tomorrow", "2026-12-04T09:00:00Z", on, "2026-12-03", ""},
		{"already run today", "2026-12-04T07:30:00Z", on, "2026-12-04", ""},
		{"first run ever", "2026-12-04T07:30:00Z", on, "", "2026-12-04"},
		{"off", "2026-12-04T07:30:00Z", RoutineSettings{Time: "04:00", Timezone: "America/Fortaleza"}, "", ""},
		// The day is the routine's zone's, not UTC's: 23:30 on the 3rd in Fortaleza is already the 4th in UTC.
		{"late evening run", "2026-12-04T02:30:00Z", RoutineSettings{Enabled: true, Time: "23:00", Timezone: "America/Fortaleza"}, "2026-12-02", "2026-12-03"},
		{"unreadable time", "2026-12-04T07:30:00Z", RoutineSettings{Enabled: true, Time: "4h", Timezone: "America/Fortaleza"}, "", ""},
		{"unknown zone", "2026-12-04T07:30:00Z", RoutineSettings{Enabled: true, Time: "04:00", Timezone: "Piaui/Teresina"}, "", ""},
	} {
		if got := routineDue(utc(c.now), c.s, c.lastDay); got != c.want {
			t.Errorf("%s: routineDue = %q, want %q", c.name, got, c.want)
		}
	}
}

// Off with sane defaults until an admin says otherwise; a bad time or zone is
// refused and changes nothing; an omitted field keeps its value; of several
// instances claiming the same day exactly one runs it.
func TestRoutineSettings(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	h := &routineHandlers{rt: &routines{db: d}}
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.handleUpdate(rec, httptest.NewRequest(http.MethodPut, "/api/settings/routines", strings.NewReader(body)))
		return rec
	}
	get := func() RoutineSettings {
		rec := httptest.NewRecorder()
		h.handleGet(rec, httptest.NewRequest(http.MethodGet, "/api/settings/routines", nil))
		return decodeJSONAs[RoutineSettings](t, rec)
	}

	if s := get(); s.Enabled || s.Time != "04:00" || s.Timezone != "America/Fortaleza" || !s.SyncCoolify || !s.ScanDNS || !s.ScanHosts {
		t.Fatalf("defaults = %+v, want off at 04:00 America/Fortaleza doing all three", s)
	}
	for _, bad := range []string{`{"time":"25:00"}`, `{"time":"4"}`, `{"timezone":"Piaui/Teresina"}`} {
		if rec := put(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, rec.Code)
		}
	}
	if s := get(); s.Enabled || s.Time != "04:00" {
		t.Fatalf("after refused saves = %+v, want the defaults untouched", s)
	}
	if rec := put(`{"enabled":true,"time":"03:30","scan_hosts":false,"last_day":"2099-01-01"}`); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if s := get(); !s.Enabled || s.Time != "03:30" || s.Timezone != "America/Fortaleza" || !s.SyncCoolify || !s.ScanDNS || s.ScanHosts || s.LastDay != "" {
		t.Fatalf("saved = %+v, want on at 03:30, Coolify and DNS, zone kept, last_day not writable", s)
	}
	// Settings saved before sync_coolify existed keep it on.
	if err := store.NewAppSettingsRepo(d.SQL).Set(httptest.NewRequest(http.MethodGet, "/", nil).Context(), routinesKey,
		`{"enabled":true,"time":"04:00","timezone":"America/Fortaleza","scan_dns":true,"scan_hosts":true}`); err != nil {
		t.Fatal(err)
	}
	if s := get(); !s.SyncCoolify {
		t.Error("old settings: sync_coolify off, want on")
	}
	if rec := put(`{"sync_coolify":false}`); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if s := get(); s.SyncCoolify || !s.ScanDNS {
		t.Fatalf("after turning Coolify off = %+v", s)
	}

	// A run reports each part; a Coolify integration that isn't set up is said, not fatal.
	if res := h.rt.run(httptest.NewRequest(http.MethodGet, "/", nil).Context(), RoutineSettings{SyncCoolify: true}); !strings.Contains(res, "Coolify: ") {
		t.Errorf("run result %q, want a Coolify part", res)
	}
	if s := get(); !strings.Contains(s.LastResult, "Coolify: ") {
		t.Errorf("last_result %q, want the run stored", s.LastResult)
	}

	repo := store.NewAppSettingsRepo(d.SQL)
	ctx := httptest.NewRequest(http.MethodGet, "/", nil).Context()
	for i, want := range []bool{true, false, false} {
		if got, err := repo.Claim(ctx, routinesDayKey, "2026-12-04"); err != nil || got != want {
			t.Errorf("claim %d of the same day = %v, %v; want %v", i+1, got, err, want)
		}
	}
	if got, _ := repo.Claim(ctx, routinesDayKey, "2026-12-05"); !got {
		t.Error("the next day must be claimable")
	}
	if s := get(); s.LastDay != "2026-12-05" {
		t.Errorf("last_day = %q, want the claimed day", s.LastDay)
	}
}
