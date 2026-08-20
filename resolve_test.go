package datetime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return loc
}

// TestResolve covers the three outcomes, in zones chosen to break the
// assumptions an implementation is most likely to make: that transitions are
// whole hours, that they happen in the northern hemisphere's spring, that DST
// is the only thing that moves a clock, and that every zone has transitions.
func TestResolve(t *testing.T) {
	tests := []struct {
		name       string
		zone       string
		y          int
		mo         time.Month
		d, hh, mm  int
		ss, ns     int
		wantCount  int
		wantEarlyZ string // UTC time of the earliest survivor
		wantLateZ  string // UTC time of the last, when there are two
	}{
		{
			name: "ordinary", zone: "America/Denver",
			y: 2025, mo: time.June, d: 15, hh: 12,
			wantCount: 1, wantEarlyZ: "2025-06-15T18:00:00Z",
		},
		{
			name: "fall-back fold", zone: "America/Denver",
			y: 2025, mo: time.November, d: 2, hh: 1, mm: 30,
			wantCount: 2, wantEarlyZ: "2025-11-02T07:30:00Z", wantLateZ: "2025-11-02T08:30:00Z",
		},
		{
			name: "spring-forward gap", zone: "America/Denver",
			y: 2025, mo: time.March, d: 9, hh: 2, mm: 30,
			wantCount: 0,
		},
		{
			// Southern hemisphere: the fold is in April and the gap in October,
			// reversed from the US.
			name: "southern fold", zone: "Australia/Sydney",
			y: 2025, mo: time.April, d: 6, hh: 2, mm: 30,
			wantCount: 2, wantEarlyZ: "2025-04-05T15:30:00Z", wantLateZ: "2025-04-05T16:30:00Z",
		},
		{
			name: "southern gap", zone: "Australia/Sydney",
			y: 2025, mo: time.October, d: 5, hh: 2, mm: 30,
			wantCount: 0,
		},
		{
			// A 30-minute DST shift, which anything assuming whole hours
			// mishandles.
			name: "half-hour shift gap", zone: "Australia/Lord_Howe",
			y: 2025, mo: time.October, d: 5, hh: 2, mm: 15,
			wantCount: 0,
		},
		{
			// The day US railroads adopted standard time. Denver left Local
			// Mean Time (UTC-06:59:56) for Mountain Standard (UTC-07:00), so
			// noon occurred twice, four seconds apart. A fold with no DST
			// involved and a sub-minute offset difference.
			name: "1883 standard time adoption", zone: "America/Denver",
			y: 1883, mo: time.November, d: 18, hh: 12,
			wantCount: 2, wantEarlyZ: "1883-11-18T18:59:56Z", wantLateZ: "1883-11-18T19:00:00Z",
		},
		{
			// No transitions at all: the walk must stop on the zero bound
			// rather than running away.
			name: "no DST", zone: "America/Phoenix",
			y: 2025, mo: time.June, d: 15, hh: 12,
			wantCount: 1, wantEarlyZ: "2025-06-15T19:00:00Z",
		},
		{
			name: "UTC", zone: "UTC",
			y: 2025, mo: time.June, d: 15, hh: 12,
			wantCount: 1, wantEarlyZ: "2025-06-15T12:00:00Z",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			loc := mustLoad(t, tc.zone)
			got := resolve(tc.y, tc.mo, tc.d, tc.hh, tc.mm, tc.ss, tc.ns, loc)

			// The count is the classification, so assert it directly rather
			// than only checking the chosen instant. An implementation that
			// forgets to deduplicate offsets returns three survivors for a fold
			// while still picking the right answer.
			if len(got) != tc.wantCount {
				t.Fatalf("got %d survivor(s), want %d: %v", len(got), tc.wantCount, got)
			}
			if tc.wantCount == 0 {
				return
			}
			if s := got[0].UTC().Format(time.RFC3339Nano); s != tc.wantEarlyZ {
				t.Errorf("earliest = %s, want %s", s, tc.wantEarlyZ)
			}
			if tc.wantCount > 1 {
				last := got[len(got)-1]
				if s := last.UTC().Format(time.RFC3339Nano); s != tc.wantLateZ {
					t.Errorf("latest = %s, want %s", s, tc.wantLateZ)
				}
				if !got[0].Before(last) {
					t.Errorf("survivors not sorted earliest-first: %v", got)
				}
			}
		})
	}
}

// TestResolveFoldIsEarlier pins which of the two fold instants is returned.
// Asserting "somewhere in that hour" would pass against either choice, and
// which one it is, is the whole point.
func TestResolveFoldIsEarlier(t *testing.T) {
	den := mustLoad(t, "America/Denver")
	got := resolve(2025, time.November, 2, 1, 30, 0, 0, den)
	if len(got) != 2 {
		t.Fatalf("got %d survivors, want 2", len(got))
	}
	// The earlier instant is still on the pre-transition offset, MDT (-6).
	if _, off := got[0].In(den).Zone(); off != -6*3600 {
		t.Errorf("earliest survivor has offset %d, want -21600 (MDT, pre-transition)", off)
	}
}

// TestOffsetsNearAreDistinct guards the deduplication directly. Denver is -7
// both before and after its -6 summer, so a walk that does not deduplicate
// reports three offsets where there are two.
func TestOffsetsNearAreDistinct(t *testing.T) {
	den := mustLoad(t, "America/Denver")
	w := time.Date(2025, time.November, 2, 1, 30, 0, 0, time.UTC)

	got := offsetsNear(w, den)
	seen := map[int]bool{}
	for _, o := range got {
		if seen[o] {
			t.Fatalf("duplicate offset %d in %v", o, got)
		}
		seen[o] = true
	}
	if len(got) != 2 {
		t.Errorf("got %d distinct offsets %v, want 2 (-25200 and -21600)", len(got), got)
	}
}

// TestZoneIntervalsExceedWindow is a canary, not a correctness test.
//
// resolve's cost claim is "at most two intervals per direction", which holds
// only while no zone interval fits inside resolveWindow. That is currently true
// with about 6x margin, but tzdata changes by political decision. If this fires,
// resolve is still correct — the walk handles it — but the documented cost is
// stale.
func TestZoneIntervalsExceedWindow(t *testing.T) {
	root, err := filepath.EvalSymlinks("/usr/share/zoneinfo")
	if err != nil {
		t.Skipf("no system tzdata: %v", err)
	}

	var names []string
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // unreadable entries are not this test's business
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		// Skip metadata files and the posix/right duplicate trees.
		if strings.ContainsAny(rel, ".+") ||
			strings.HasPrefix(rel, "posix/") || strings.HasPrefix(rel, "right/") ||
			rel == "leapseconds" {
			return nil
		}
		names = append(names, rel)
		return nil
	})
	if err != nil {
		t.Skipf("walking tzdata: %v", err)
	}
	if len(names) == 0 {
		t.Skip("no zones found")
	}

	begin := time.Date(1700, 1, 1, 0, 0, 0, 0, time.UTC)
	stop := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)

	shortest := time.Duration(1<<62 - 1)
	var shortestZone string
	var shortestAt time.Time
	checked := 0

	for _, name := range names {
		loc, err := time.LoadLocation(name)
		if err != nil {
			continue
		}
		for t := begin; t.Before(stop); {
			start, end := t.In(loc).ZoneBounds()
			if end.IsZero() {
				break
			}
			if !start.IsZero() {
				checked++
				if d := end.Sub(start); d > 0 && d < shortest {
					shortest, shortestZone, shortestAt = d, name, start
				}
			}
			if !end.After(t) { // bounds must advance
				break
			}
			t = end
		}
	}

	if checked == 0 {
		t.Skip("no zone intervals examined")
	}
	t.Logf("examined %d intervals across %d zones; shortest %v in %s starting %s",
		checked, len(names), shortest, shortestZone, shortestAt.UTC().Format(time.RFC3339))

	if shortest < resolveWindow {
		t.Errorf("zone interval %v in %s (starting %s) is shorter than resolveWindow %v; "+
			"resolve is still correct but may now walk more than two intervals per direction",
			shortest, shortestZone, shortestAt.UTC().Format(time.RFC3339), resolveWindow)
	}
}
