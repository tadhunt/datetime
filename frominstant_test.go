package datetime

import (
	"strings"
	"testing"
	"time"
)

// TestFromInstantIgnoresTheSourceLocation covers the property the zone argument
// rests on: a time.Time is an absolute instant, and its own Location is only a
// lens. Whichever zone the caller's clock is in, the components come out as the
// named zone would show them.
func TestFromInstantIgnoresTheSourceLocation(t *testing.T) {
	den := mustZone(t, "America/Denver")
	moment := time.Date(2026, time.August, 28, 20, 0, 0, 0, time.UTC)

	lenses := []*time.Location{time.UTC, den.Location(), mustZone(t, "Asia/Tokyo").Location()}
	var want DateTime
	for i, loc := range lenses {
		got := mustFromInstant(t, moment.In(loc), den)
		if i == 0 {
			want = got
			continue
		}
		if !got.Equal(want) {
			t.Errorf("through %s: %v, want %v", loc, got, want)
		}
	}
	if got, str := want.String(), "2026-08-28T14:00:00.0 America/Denver"; got != str {
		t.Errorf("String() = %q, want %q", got, str)
	}
}

// TestFromInstantDoesNotRoundTripThroughAFold is the case that is genuinely
// lossy, and it has nothing to do with the source location.
//
// Storing civil fields cannot distinguish the two occurrences of a repeated wall
// clock. Instant returns the earlier, so an instant taken from the later one does
// not come back.
func TestFromInstantDoesNotRoundTripThroughAFold(t *testing.T) {
	den := mustZone(t, "America/Denver")

	// 2025-11-02 01:30 Denver happens twice, an hour apart.
	first := time.Date(2025, time.November, 2, 7, 30, 0, 0, time.UTC)
	second := time.Date(2025, time.November, 2, 8, 30, 0, 0, time.UTC)

	a, b := mustFromInstant(t, first, den), mustFromInstant(t, second, den)
	if !a.Equal(b) {
		t.Fatalf("the two occurrences stored differently: %v and %v", a, b)
	}

	back, err := a.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	if !back.Equal(first) {
		t.Errorf("Instant() = %v, want the earlier occurrence %v", back, first)
	}
	if back.Equal(second) {
		t.Errorf("Instant() returned the later occurrence")
	}
}

// TestFromInstantRefusesWhatItCannotHold covers the two ways its input exceeds
// what a DateTime can carry. Both go through validate rather than being checked
// in FromInstant, so neither can drift from what New enforces.
//
// A time.Time spans far more than years 0-9999, and it is the one input to this
// library that comes from arbitrary upstream data, so the bound is reachable
// without anyone doing anything strange.
func TestFromInstantRefusesWhatItCannotHold(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("a zone is required to read an instant at all", func(t *testing.T) {
		_, err := FromInstant(time.Date(2026, time.August, 28, 20, 0, 0, 0, time.UTC), Zone{})
		if err == nil {
			t.Fatal("FromInstant accepted the zero Zone; an instant has no components without one")
		}
		if !strings.Contains(err.Error(), "zone") {
			t.Errorf("error %q does not mention the zone", err)
		}
	})

	t.Run("years outside the slot", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			in   time.Time
		}{
			{"past the end", time.Date(10000, time.January, 1, 12, 0, 0, 0, time.UTC)},
			{"before the start", time.Date(-1, time.January, 1, 12, 0, 0, 0, time.UTC)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := FromInstant(tc.in, den)
				if err == nil {
					t.Fatalf("FromInstant produced %s, which the year slot cannot write", got)
				}
				if !strings.Contains(err.Error(), "year") {
					t.Errorf("error %q does not name the year", err)
				}
			})
		}
	})

	t.Run("the ends of the range are still accepted", func(t *testing.T) {
		for _, tc := range []time.Time{
			time.Date(1, time.January, 1, 12, 0, 0, 0, time.UTC),
			time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC),
		} {
			if _, err := FromInstant(tc, den); err != nil {
				t.Errorf("FromInstant(%s) errored inside the range: %v", tc, err)
			}
		}
	})
}
