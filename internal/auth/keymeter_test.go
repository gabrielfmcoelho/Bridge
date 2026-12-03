package auth

import (
	"strconv"
	"testing"
	"time"
)

func TestKeyMeter_CountsPerKeyAndWindow(t *testing.T) {
	m := NewKeyMeter()
	t0 := time.Unix(1_700_000_000, 0)
	for i := 1; i <= 3; i++ {
		if n, _ := m.at("ip:1", time.Minute, t0, 1); n != i {
			t.Fatalf("hit %d counted %d", i, n)
		}
	}
	if n, _ := m.at("ip:2", time.Minute, t0, 1); n != 1 {
		t.Fatalf("keys share a window: %d", n)
	}
	// Reading does not count, and says when the window resets.
	n, retry := m.at("ip:1", time.Minute, t0.Add(20*time.Second), 0)
	if n != 3 || retry < 40 || retry > 41 {
		t.Fatalf("count=%d retry=%d", n, retry)
	}
	// A new window starts once the period has passed.
	if n, _ := m.at("ip:1", time.Minute, t0.Add(61*time.Second), 1); n != 1 {
		t.Fatalf("window did not reset: %d", n)
	}
}

func TestKeyMeter_NilCountsNothing(t *testing.T) {
	var m *KeyMeter
	if n, _ := m.Hit("x", time.Minute); n != 0 {
		t.Fatalf("nil meter counted %d", n)
	}
	m.Forgive("x", time.Minute) // must not panic
}

// A reserved hit that turned out fine is given back, never below zero.
func TestKeyMeter_Forgive(t *testing.T) {
	m := NewKeyMeter()
	t0 := time.Unix(1_700_000_000, 0)
	m.at("k", time.Minute, t0, 1)
	m.at("k", time.Minute, t0, 1)
	if n, _ := m.at("k", time.Minute, t0, -1); n != 1 {
		t.Fatalf("after one forgiven: %d", n)
	}
	m.at("k", time.Minute, t0, -1)
	if n, _ := m.at("k", time.Minute, t0, -1); n != 0 {
		t.Fatalf("went below zero: %d", n)
	}
	if len(m.windows) != 0 {
		t.Fatalf("an empty window was kept: %v", m.windows)
	}
}

// Finished windows are dropped by their OWN period, on a sweep that runs at
// most once a minute: a flood of fresh keys must not make every call scan
// the map.
func TestKeyMeter_SweepsOnceAMinuteByPeriod(t *testing.T) {
	m := NewKeyMeter()
	t0 := time.Unix(1_700_000_000, 0)
	for i := 0; i < 500; i++ {
		m.at("short"+strconv.Itoa(i), time.Minute, t0, 1)
	}
	m.at("long", 15*time.Minute, t0, 1)
	// Within the same minute nothing is swept, however many keys there are.
	m.at("x", time.Minute, t0.Add(30*time.Second), 1)
	if len(m.windows) != 502 {
		t.Fatalf("swept early: %d windows", len(m.windows))
	}
	// Two minutes on, the one-minute windows are gone and the long one stays.
	m.at("y", time.Minute, t0.Add(2*time.Minute), 1)
	if _, ok := m.windows["long"]; !ok || len(m.windows) != 2 {
		t.Fatalf("after the sweep: %d windows, long kept = %v", len(m.windows), ok)
	}
}
