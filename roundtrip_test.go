package datetime

import (
	"math/rand"
	"testing"
)

// TestRangeStringRoundTrip is the contract String owes: what it emits parses back
// to a value equal in every field, for every value the type can hold — including
// the two-endpoint form it writes when the ends share no date or no zone.
func TestRangeStringRoundTrip(t *testing.T) {
	den := mustZone(t, "America/Denver")
	ny := mustZone(t, "America/New_York")

	tests := []struct {
		name string
		r    Range
	}{
		{"a single time", NewRange(mustNew(t, Parts{
			Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(0), Zone: den,
		}), DateTime{})},
		{"a shared date and zone, written compactly", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(0), Zone: den}),
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(15), Minute: ptr(30), Zone: den}),
		)},
		{"ends on different days", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(23), Minute: ptr(0), Zone: den}),
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(29), Hour: ptr(1), Minute: ptr(0), Zone: den}),
		)},
		{"ends in different zones", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(0), Zone: den}),
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(15), Minute: ptr(0), Zone: ny}),
		)},
		{"ends with no zone at all", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(23), Minute: ptr(0)}),
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(29), Hour: ptr(1), Minute: ptr(0)}),
		)},
		{"one end has a clock and the other does not", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Zone: den}),
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(29), Zone: den}),
		)},
		{"unknown components on both ends", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Day: ptr(28), Hour: ptr(23), Zone: den}),
			mustNew(t, Parts{Month: ptr(8), Hour: ptr(1), Minute: ptr(30), Zone: ny}),
		)},
		{"a nanosecond on one end only", NewRange(
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(23), Minute: ptr(0), Second: ptr(0), Nsec: ptr(500000000), Zone: den}),
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(29), Hour: ptr(1), Minute: ptr(0), Zone: den}),
		)},
		{"an empty start with a real end", NewRange(
			DateTime{},
			mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(29), Zone: den}),
		)},
		{"nothing known on either end", NewRange(
			mustNew(t, Parts{Zone: den}),
			mustNew(t, Parts{Zone: ny}),
		)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.r.String()
			back, err := ParseRange(s)
			if err != nil {
				t.Fatalf("String() = %q\n  does not parse back: %v", s, err)
			}
			if !back.Equal(tc.r) {
				t.Errorf("String() = %q\n  round trip changed the value:\n"+
					"  start %v -> %v\n  end   %v -> %v",
					s, tc.r.Start(), back.Start(), tc.r.End(), back.End())
			}
		})
	}
}

// TestRangeStringRoundTripEveryShape sweeps the field masks rather than listing
// cases, so a combination nobody thought of still has to hold.
func TestRangeStringRoundTripEveryShape(t *testing.T) {
	zones := []Zone{{}, mustZone(t, "America/Denver"), mustZone(t, "America/New_York"), mustZone(t, "UTC")}
	rng := rand.New(rand.NewSource(1))

	build := func(mask Fields, z Zone) DateTime {
		var p Parts
		if mask&FieldYear != 0 {
			p.Year = ptr(2026)
		}
		if mask&FieldMonth != 0 {
			p.Month = ptr(8)
		}
		if mask&FieldDay != 0 {
			p.Day = ptr(28)
		}
		if mask&FieldHour != 0 {
			p.Hour = ptr(14)
		}
		if mask&FieldMinute != 0 {
			p.Minute = ptr(30)
		}
		if mask&FieldSecond != 0 {
			p.Second = ptr(45)
		}
		if mask&FieldNanosecond != 0 {
			p.Nsec = ptr(500000000)
		}
		if mask&FieldZone != 0 {
			p.Zone = z
		}
		d, err := New(p)
		if err != nil {
			t.Fatalf("New(%v): %v", mask, err)
		}
		return d
	}

	// Every mask against every mask is 65536 pairs; a random sample of the
	// second mask keeps it quick while still reaching every first mask.
	//
	// The counter is an int on purpose: Fields is a uint8 and FieldsAll is 255,
	// so a Fields-typed loop wraps to zero instead of ending.
	for m := 0; m <= int(FieldsAll); m++ {
		start := Fields(m)
		for i := 0; i < 4; i++ {
			end := Fields(rng.Intn(int(FieldsAll) + 1))
			r := NewRange(
				build(start, zones[rng.Intn(len(zones))]),
				build(end, zones[rng.Intn(len(zones))]),
			)
			s := r.String()
			back, err := ParseRange(s)
			if err != nil {
				t.Fatalf("start %v, end %v\n  String() = %q\n  does not parse back: %v",
					start, end, s, err)
			}
			if !back.Equal(r) {
				t.Fatalf("start %v, end %v\n  String() = %q\n  round trip changed the value:\n"+
					"  start %v -> %v\n  end   %v -> %v",
					start, end, s, r.Start(), back.Start(), r.End(), back.End())
			}
		}
	}
}
