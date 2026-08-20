package datetime

import (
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
		got := FromInstant(moment.In(loc), den)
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

	a, b := FromInstant(first, den), FromInstant(second, den)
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
