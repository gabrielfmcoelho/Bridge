package auth

import (
	"context"
	"database/sql"
	"log"
	"sync"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

// DefaultTokenRateLimit is a token's per-minute request budget when it sets none.
const DefaultTokenRateLimit = 600

// tokenMeter rate-limits API tokens and counts their requests.
//
// ponytail: in-memory fixed 60s windows in this process. Fine while Bridge
// runs as one binary; if it ever runs replicated, move the window to
// Postgres (or Redis) or each replica grants the full budget.
type tokenMeter struct {
	mu      sync.Mutex
	windows map[int64]window
	pending map[int64]int64 // requests not yet flushed to api_token_usage
}

type window struct {
	start time.Time
	count int
}

var meter = &tokenMeter{windows: map[int64]window{}, pending: map[int64]int64{}}

// allow counts one request of token id and reports whether it fits its
// per-minute limit, plus the seconds until the window resets.
func (m *tokenMeter) allow(id int64, limit int, now time.Time) (bool, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id > 0 { // Keycloak tokens meter under a negative id: no api_tokens row to count on
		m.pending[id]++
	}
	w := m.windows[id]
	if now.Sub(w.start) >= time.Minute {
		w = window{start: now}
	}
	w.count++
	m.windows[id] = w
	retry := int(time.Minute-now.Sub(w.start))/int(time.Second) + 1
	return limit <= 0 || w.count <= limit, retry
}

// take hands the pending counts over (and forgets idle windows).
func (m *tokenMeter) take(now time.Time) map[int64]int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.pending
	m.pending = map[int64]int64{}
	for id, w := range m.windows {
		if now.Sub(w.start) > 2*time.Minute {
			delete(m.windows, id)
		}
	}
	return out
}

// FlushTokenUsage writes the counted requests to api_token_usage. Counts that
// fail to write are put back for the next flush.
func FlushTokenUsage(ctx context.Context, db *sql.DB) {
	counts := meter.take(time.Now())
	if len(counts) == 0 {
		return
	}
	if err := store.NewAPITokenRepo(db).AddUsage(ctx, counts); err != nil {
		log.Printf("[auth] flush token usage: %v", err)
		meter.mu.Lock()
		for id, n := range counts {
			meter.pending[id] += n
		}
		meter.mu.Unlock()
	}
}

// StartTokenUsageFlusher flushes usage every minute until ctx ends.
func StartTokenUsageFlusher(ctx context.Context, db *sql.DB) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				FlushTokenUsage(context.Background(), db)
				return
			case <-t.C:
				FlushTokenUsage(ctx, db)
			}
		}
	}()
}

// KeyMeter counts hits per key in fixed windows: the limiter of the public
// (anonymous) routes, keyed by caller IP or by share link. A nil meter counts
// nothing, so handlers built without one are unlimited.
//
// ponytail: in-memory like tokenMeter above, with the same limit if Bridge is
// ever replicated.
type KeyMeter struct {
	mu      sync.Mutex
	windows map[string]keyWindow
	swept   time.Time // when finished windows were last dropped
}

type keyWindow struct {
	start  time.Time
	period time.Duration
	count  int
}

func NewKeyMeter() *KeyMeter { return &KeyMeter{windows: map[string]keyWindow{}} }

// Hit counts one hit of key in its current window of length period and
// returns the window's count and the seconds until it resets.
func (m *KeyMeter) Hit(key string, period time.Duration) (count, retry int) {
	return m.at(key, period, time.Now(), 1)
}

// Count is Hit without counting.
func (m *KeyMeter) Count(key string, period time.Duration) (count, retry int) {
	return m.at(key, period, time.Now(), 0)
}

// Forgive takes one hit back: a hit reserved before its outcome was known,
// that turned out not to count.
func (m *KeyMeter) Forgive(key string, period time.Duration) {
	m.at(key, period, time.Now(), -1)
}

func (m *KeyMeter) at(key string, period time.Duration, now time.Time, add int) (int, int) {
	if m == nil {
		return 0, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Finished windows go once a minute, never per request: under a flood of
	// fresh keys a per-request scan of the map is itself the outage.
	if now.Sub(m.swept) >= time.Minute {
		m.swept = now
		for k, w := range m.windows {
			if now.Sub(w.start) >= w.period {
				delete(m.windows, k)
			}
		}
	}
	w := m.windows[key]
	if now.Sub(w.start) >= period {
		w = keyWindow{start: now, period: period}
	}
	w.count = max(w.count+add, 0)
	if w.count > 0 {
		m.windows[key] = w
	} else {
		delete(m.windows, key)
	}
	return w.count, int(period-now.Sub(w.start))/int(time.Second) + 1
}
