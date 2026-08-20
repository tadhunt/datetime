package datetime

import (
	"slices"
	"testing"
	"time"
)

// TestReadmeOpeningExample pins the example the README opens with, so the two
// cannot drift.
func TestReadmeOpeningExample(t *testing.T) {
	// One value in the form String emits, one as a person wrote it.
	a, err := Parse("2026-10-15T09:00 America/Denver")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	b, err := Parse("October TBD, 2026 America/New_York")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if m, ok := b.Month(); !ok || m != time.October {
		t.Errorf("Month() = %v, %v; want October, true", m, ok)
	}
	if day, ok := b.Day(); ok {
		t.Errorf("Day() = %d, true; want unknown", day)
	}
	if got, want := b.String(), "2026-10 America/New_York"; got != want {
		t.Errorf("b.String() = %q, want %q", got, want)
	}

	// The month-only value sorts first: the earliest October could mean is the
	// 1st, which precedes the 15th.
	events := []DateTime{a, b}
	slices.SortStableFunc(events, DateTime.Compare)
	if !events[0].Equal(b) || !events[1].Equal(a) {
		t.Errorf("sorted to %v, %v; want the month-only value first", events[0], events[1])
	}
}

// TestReadmeBookingDateExample pins the InAt example. A booking taken on the 1st
// in Sydney falls on the previous month in Denver, which is the whole reason the
// anchor has to be stated.
func TestReadmeBookingDateExample(t *testing.T) {
	booked, err := Parse("2026-06-01 Australia/Sydney")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	denver, err := LoadZone("America/Denver")
	if err != nil {
		t.Fatalf("LoadZone: %v", err)
	}

	bookedAt, err := booked.InAt(denver, TimeOfDay{Hour: 9})
	if err != nil {
		t.Fatalf("InAt: %v", err)
	}
	if got, want := bookedAt.String(), "2026-05-31 America/Denver"; got != want {
		t.Errorf("InAt = %q, want %q", got, want)
	}
	if m, _ := bookedAt.Month(); m != time.May {
		t.Errorf("month = %v, want May: a June booking lands in the May period", m)
	}
	// The anchor's own hour is the one a reader expects to survive, and does not.
	if _, ok := bookedAt.Hour(); ok {
		t.Errorf("the anchor's hour stayed in the result")
	}
	if got, want := bookedAt.Fields(), FieldsDate|FieldZone; got != want {
		t.Errorf("Fields() = %v, want %v", got, want)
	}
}

// TestReadmeRangeSortExample pins the overlapping-spans example. Range has no
// Compare of its own, so the caller says which end orders a span; ordering by
// start is what the README shows.
func TestReadmeRangeSortExample(t *testing.T) {
	syd, err := ParseRange("2026-10-15T09:00-17:00 Australia/Sydney")
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}
	den, err := ParseRange("2026-10-14T20:00-01:00 America/Denver")
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}

	// The UTC periods the README prints, so the comment there cannot drift. The
	// clocks carry no seconds, so an instant is unavailable and the interval
	// start stands in, which is the same key Compare uses.
	for _, want := range []struct {
		name string
		got  time.Time
		utc  string
	}{
		{"syd start", syd.Start().intervalStart(), "2026-10-14T22:00:00Z"},
		{"syd end", syd.End().intervalStart(), "2026-10-15T06:00:00Z"},
		{"den start", den.Start().intervalStart(), "2026-10-15T02:00:00Z"},
		{"den end", den.End().intervalStart(), "2026-10-15T07:00:00Z"},
	} {
		if got := want.got.UTC().Format(time.RFC3339); got != want.utc {
			t.Errorf("%s = %s, want %s", want.name, got, want.utc)
		}
	}

	// The overlap has to be partial, with each span holding ground the other does
	// not. Containment would let a reader think the order came from nesting.
	if !den.Start().intervalStart().Before(syd.End().intervalStart()) {
		t.Fatalf("the spans do not overlap, so the example proves nothing")
	}
	if !syd.End().intervalStart().Before(den.End().intervalStart()) {
		t.Fatalf("syd does not end before den, so the overlap is containment")
	}

	spans := []Range{den, syd}
	slices.SortStableFunc(spans, func(x, y Range) int {
		return x.Start().Compare(y.Start())
	})
	if !spans[0].Equal(syd) {
		t.Errorf("sorted %v first; want Sydney, whose 09:00 on the 15th is 22:00 UTC on the 14th",
			spans[0])
	}
}
