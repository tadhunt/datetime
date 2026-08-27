package datetime

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// ptr is the exported helper under a shorter name, the tests using it on almost
// every line. Aliasing rather than redefining keeps the tests exercising the
// function callers actually get.
var ptr = Ptr[int]

func mustZone(t *testing.T, name string) Zone {
	t.Helper()
	z, err := LoadZone(name)
	if err != nil {
		t.Fatalf("LoadZone(%q): %v", name, err)
	}
	return z
}

// mustFromInstant is FromInstant for the tests that supply a moment well inside
// the representable range, where its error cannot fire and checking it at every
// call would only obscure the assertion being made.
func mustFromInstant(t *testing.T, tm time.Time, z Zone) DateTime {
	t.Helper()
	d, err := FromInstant(tm, z)
	if err != nil {
		t.Fatalf("FromInstant(%s, %s): %v", tm, z, err)
	}
	return d
}

// mustWall is Wall for fixtures known to be real wall times, where checking the
// error at every call would only obscure the assertion being made.
func mustWall(t *testing.T, y int, m Month, d, hh, mm, ss, ns int, z Zone) DateTime {
	t.Helper()
	out, err := Wall(y, m, d, hh, mm, ss, ns, z)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	return out
}

func TestZeroValueKnowsNothing(t *testing.T) {
	for _, d := range []DateTime{{}, Unknown()} {
		if !d.IsZero() {
			t.Errorf("IsZero() = false, want true")
		}
		if got := d.Fields(); got != 0 {
			t.Errorf("Fields() = %v, want none", got)
		}
		if _, ok := d.Year(); ok {
			t.Errorf("Year() reported known on a zero value")
		}
		if _, err := d.Instant(); err == nil {
			t.Errorf("Instant() succeeded on a zero value")
		}
	}
}

func TestLoadZone(t *testing.T) {
	t.Run("rejects ambiguous names", func(t *testing.T) {
		for _, name := range []string{"", "   ", "Local", "local", "LOCAL", "Nowhere/Nothing"} {
			if _, err := LoadZone(name); err == nil {
				t.Errorf("LoadZone(%q) succeeded, want error", name)
			}
		}
	})

	t.Run("keeps the name verbatim", func(t *testing.T) {
		// US/Mountain is a tzdata link to America/Denver. This package does not
		// canonicalize: the name given is the name kept.
		for _, name := range []string{"US/Mountain", "America/Denver", "UTC"} {
			z := mustZone(t, name)
			if z.Name() != name {
				t.Errorf("LoadZone(%q).Name() = %q, want %q", name, z.Name(), name)
			}
		}
	})

	t.Run("zero zone is unknown", func(t *testing.T) {
		var z Zone
		if !z.IsZero() {
			t.Errorf("zero Zone reports IsZero() = false")
		}
		if z.Name() != "" || z.Location() != nil {
			t.Errorf("zero Zone has name %q / loc %v, want empty", z.Name(), z.Location())
		}
	})
}

// TestWeekday covers the accessor that exists so nobody has to invent a noon to
// ask what day of the week a date is.
//
// The bulk of it is a property against the standard library: for every date in a
// long stretch, the answer has to match what time.Time reports for the same
// calendar date. That checks the epoch offset and the arithmetic together, over
// leap years, century boundaries and the whole weekday cycle, without a table of
// hand-computed answers to get wrong.
func TestWeekday(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("agrees with time.Time across a long stretch", func(t *testing.T) {
		at := time.Date(1995, time.January, 1, 0, 0, 0, 0, time.UTC)
		stop := time.Date(2045, time.January, 1, 0, 0, 0, 0, time.UTC)
		for ; at.Before(stop); at = at.AddDate(0, 0, 1) {
			d, err := Day(at.Year(), Month(at.Month()), at.Day(), den)
			if err != nil {
				t.Fatalf("Day: %v", err)
			}
			got, ok := d.Weekday()
			if !ok {
				t.Fatalf("%s: Weekday reports the date unknown", d)
			}
			if want := Weekday(at.Weekday()); got != want {
				t.Fatalf("%s: Weekday() = %s, want %s", d, got, want)
			}
		}
	})

	// The two dates the pay-period settings turn on, stated outright.
	t.Run("named days", func(t *testing.T) {
		for _, tc := range []struct {
			y    int
			m    Month
			d    int
			want Weekday
		}{
			{2026, February, 8, Sunday},
			{2026, February, 9, Monday},
			{1970, January, 1, Thursday},
			{2000, January, 1, Saturday},
			{2000, February, 29, Tuesday},
		} {
			d, err := Day(tc.y, tc.m, tc.d, den)
			if err != nil {
				t.Fatalf("Day: %v", err)
			}
			if got, _ := d.Weekday(); got != tc.want {
				t.Errorf("%s: Weekday() = %s, want %s", d, got, tc.want)
			}
		}
	})

	// The point of the accessor: neither a zone nor a clock is needed, and the
	// year is, since the same date falls on different days in different years.
	t.Run("what it does and does not need", func(t *testing.T) {
		bare, err := New(Parts{Year: ptr(2026), Month: ptr(2), Day: ptr(8)})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if got, ok := bare.Weekday(); !ok || got != Sunday {
			t.Errorf("Weekday() = %s, %v on a zoneless, clockless date; want Sunday, true", got, ok)
		}

		// The same date a year on is a different day, so the year cannot be spare.
		yearless, err := New(Parts{Month: ptr(2), Day: ptr(8), Zone: den})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, ok := yearless.Weekday(); ok {
			t.Error("Weekday answered without a year; 2026-02-08 is a Sunday and 2027-02-08 is not")
		}

		month, err := YearMonth(2026, February, den)
		if err != nil {
			t.Fatalf("YearMonth: %v", err)
		}
		if _, ok := month.Weekday(); ok {
			t.Error("Weekday answered for a month with no day")
		}
	})
}

func TestValidation(t *testing.T) {
	den := mustZone(t, "America/Denver")

	tests := []struct {
		name    string
		parts   Parts
		wantErr string // substring; empty means success expected
	}{
		{"month 13", Parts{Year: ptr(2025), Month: ptr(13)}, "month 13"},
		{"month 0", Parts{Year: ptr(2025), Month: ptr(0)}, "month 0"},
		{"day 32", Parts{Year: ptr(2025), Month: ptr(1), Day: ptr(32)}, "day 32"},
		{"hour 24", Parts{Hour: ptr(24)}, "hour 24"},
		{"minute 60", Parts{Minute: ptr(60)}, "minute 60"},
		{"second 60", Parts{Second: ptr(60)}, "second 60"},
		{"nanosecond too big", Parts{Nsec: ptr(1000000000)}, "nanosecond"},

		// Cross-component: impossible whatever the year.
		{"Feb 30", Parts{Month: ptr(2), Day: ptr(30)}, "no day 30"},
		{"Feb 30 with year", Parts{Year: ptr(2024), Month: ptr(2), Day: ptr(30)}, "no day 30"},

		// Feb 29 cannot be disproved without a year, so it is accepted.
		{"Feb 29 no year", Parts{Month: ptr(2), Day: ptr(29)}, ""},
		{"Feb 29 leap year", Parts{Year: ptr(2024), Month: ptr(2), Day: ptr(29)}, ""},
		{"Feb 29 common year", Parts{Year: ptr(2025), Month: ptr(2), Day: ptr(29)}, "no day 29"},
		{"Feb 29 in 1900", Parts{Year: ptr(1900), Month: ptr(2), Day: ptr(29)}, "no day 29"},
		{"Feb 29 in 2000", Parts{Year: ptr(2000), Month: ptr(2), Day: ptr(29)}, ""},

		// Holes are legal: the type holds them even though In/InAt refuse them.
		{"minute without hour", Parts{Minute: ptr(30)}, ""},
		{"day without month", Parts{Year: ptr(2025), Day: ptr(15)}, ""},
		{"zone only", Parts{Zone: den}, ""},
		{"nothing", Parts{}, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.parts)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("New: unexpected error: %v", err)
			case tc.wantErr != "" && err == nil:
				t.Fatalf("New: succeeded, want error containing %q", tc.wantErr)
			case tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr):
				t.Fatalf("New: error %q does not contain %q", err, tc.wantErr)
			}
		})
	}
}

// TestWallRejectsGapAcceptsFold asserts the asymmetry directly. Treating the two
// transitions alike, in either direction, is the likely implementation mistake.
func TestWallRejectsGapAcceptsFold(t *testing.T) {
	den := mustZone(t, "America/Denver")

	// Spring forward: 02:30 never occurred, so the value is impossible.
	if _, err := Wall(2025, March, 9, 2, 30, 0, 0, den); err == nil {
		t.Errorf("Wall accepted 2025-03-09 02:30 in Denver, which does not exist")
	} else if !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("gap error = %q, want it to say the time does not exist", err)
	}

	// The adjacent real times are fine.
	for _, hhmm := range [][2]int{{1, 30}, {3, 30}} {
		if _, err := Wall(2025, March, 9, hhmm[0], hhmm[1], 0, 0, den); err != nil {
			t.Errorf("Wall rejected real time %02d:%02d: %v", hhmm[0], hhmm[1], err)
		}
	}

	// Fall back: 01:30 occurred twice. Both are real, so the value is valid and
	// Instant picks the earlier.
	d, err := Wall(2025, November, 2, 1, 30, 0, 0, den)
	if err != nil {
		t.Fatalf("Wall rejected 2025-11-02 01:30, which occurs twice: %v", err)
	}
	got, err := d.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	if want := "2025-11-02T07:30:00Z"; got.UTC().Format(time.RFC3339) != want {
		t.Errorf("Instant() = %s, want %s (the earlier of the two)",
			got.UTC().Format(time.RFC3339), want)
	}
}

func TestInstantNamesWhatIsMissing(t *testing.T) {
	den := mustZone(t, "America/Denver")

	d, err := Day(2025, April, 23, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	_, err = d.Instant()
	if err == nil {
		t.Fatalf("Instant() succeeded for a date with no time of day")
	}
	for _, want := range []string{"hour", "minute", "second", "nanosecond"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention the missing %s", err, want)
		}
	}

	// Known to the second but not the nanosecond is still not an instant.
	d2, err := New(Parts{
		Year: ptr(2025), Month: ptr(4), Day: ptr(23),
		Hour: ptr(15), Minute: ptr(0), Second: ptr(0),
		Zone: den,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := d2.Instant(); err == nil {
		t.Errorf("Instant() succeeded with an unknown nanosecond")
	}
}

func TestFromInstantSetsEverything(t *testing.T) {
	den := mustZone(t, "America/Denver")
	t0 := time.Date(2025, time.June, 15, 18, 30, 45, 123456789, time.UTC)

	d := mustFromInstant(t, t0, den)
	if got := d.Fields(); got != FieldsAll {
		t.Fatalf("Fields() = %v, want all", got)
	}
	if hh, _ := d.Hour(); hh != 12 { // 18:30 UTC is 12:30 MDT
		t.Errorf("Hour() = %d, want 12", hh)
	}
	back, err := d.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	if !back.Equal(t0) {
		t.Errorf("Instant() = %s, want %s", back, t0)
	}
}

func TestOnlyIsIntersection(t *testing.T) {
	den := mustZone(t, "America/Denver")
	full := mustFromInstant(t, time.Date(2025, time.June, 15, 18, 30, 45, 123456789, time.UTC), den)

	t.Run("narrows to a date", func(t *testing.T) {
		got := full.Only(FieldsDate | FieldZone)
		if want := FieldsDate | FieldZone; got.Fields() != want {
			t.Errorf("Fields() = %v, want %v", got.Fields(), want)
		}
		if _, ok := got.Hour(); ok {
			t.Errorf("Hour() still known after narrowing it away")
		}
	})

	t.Run("truncates the nanosecond", func(t *testing.T) {
		got := full.Only(FieldsAll &^ FieldNanosecond)
		if _, ok := got.Nanosecond(); ok {
			t.Errorf("Nanosecond() still known after narrowing it away")
		}
		if _, ok := got.Second(); !ok {
			t.Errorf("Second() lost")
		}
	})

	t.Run("asking for an absent field yields fewer fields, not an error", func(t *testing.T) {
		dateOnly := full.Only(FieldsDate)
		got := dateOnly.Only(FieldZone)
		if !got.IsZero() {
			t.Errorf("Only(FieldZone) on a zoneless value = %v, want nothing known", got.Fields())
		}
	})

	t.Run("cleared components do not linger", func(t *testing.T) {
		// Equal compares every component, so a narrowed value must zero what it
		// dropped or it will not compare equal to one built without it.
		narrowed := full.Only(FieldsDate | FieldZone)
		built, err := Day(2025, June, 15, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		if !narrowed.Equal(built) {
			t.Errorf("narrowed %+v not Equal to freshly built %+v", narrowed.Parts(), built.Parts())
		}
	})
}

func TestWith(t *testing.T) {
	den := mustZone(t, "America/Denver")
	syd := mustZone(t, "Australia/Sydney")

	date, err := Day(2025, April, 23, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	clock, err := New(Parts{Hour: ptr(15), Minute: ptr(30)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("merges disjoint components", func(t *testing.T) {
		got, err := date.With(clock)
		if err != nil {
			t.Fatalf("With: %v", err)
		}
		if want := FieldsDate | FieldZone | FieldHour | FieldMinute; got.Fields() != want {
			t.Errorf("Fields() = %v, want %v", got.Fields(), want)
		}
	})

	// The mirror of the case above: the zone arrives from the other side. Every
	// other subtest merges into a value that already has one, so this is the
	// branch that actually adopts it.
	t.Run("takes a zone from the side that has one", func(t *testing.T) {
		got, err := clock.With(date)
		if err != nil {
			t.Fatalf("With: %v", err)
		}
		z, ok := got.Zone()
		if !ok {
			t.Fatalf("Zone() reports none after merging with a zoned value")
		}
		if !z.Equal(den) {
			t.Errorf("Zone() = %s, want %s", z, den)
		}
	})

	t.Run("errors on a conflicting component", func(t *testing.T) {
		other, err := Day(2025, April, 24, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		if _, err := date.With(other); err == nil {
			t.Errorf("With succeeded merging day 23 with day 24")
		}
	})

	t.Run("errors on a conflicting zone", func(t *testing.T) {
		elsewhere, err := Day(2025, April, 23, syd)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		_, err = date.With(elsewhere)
		if err == nil {
			t.Fatalf("With succeeded merging Denver with Sydney")
		}
		if !strings.Contains(err.Error(), "zone") {
			t.Errorf("error %q does not mention the zone", err)
		}
	})

	t.Run("agreeing components are not a conflict", func(t *testing.T) {
		same, err := Day(2025, April, 23, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		if _, err := date.With(same); err != nil {
			t.Errorf("With errored merging identical values: %v", err)
		}
	})

	t.Run("narrow-first makes one side win without error", func(t *testing.T) {
		other, err := Day(2025, April, 24, syd)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		// Take from other only what date lacks: nothing, here.
		got, err := date.With(other.Only(date.Missing(FieldsAll)))
		if err != nil {
			t.Fatalf("narrowed With errored: %v", err)
		}
		if !got.Equal(date) {
			t.Errorf("narrowed merge changed the value")
		}
	})

	// With is the only operation that can compose an impossible value out of two
	// possible ones, so it is the only one that has to validate the result. Every
	// subtest above merges components that were already compatible, which is why
	// this went unnoticed: the merge logic was covered and the check it owes was
	// not.
	t.Run("errors on a combination that cannot exist", func(t *testing.T) {
		leapDay, err := New(Parts{Month: ptr(2), Day: ptr(29)})
		if err != nil {
			t.Fatalf("New: February 29 with no year should be legal: %v", err)
		}
		common, err := New(Parts{Year: ptr(2027)})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		got, err := leapDay.With(common)
		if err == nil {
			t.Fatalf("With produced %s: February 29 does not exist in 2027", got)
		}
		if !strings.Contains(err.Error(), "29") {
			t.Errorf("error %q does not name the day that cannot exist", err)
		}

		// The same merge against a leap year is not an error, so the check is
		// testing the calendar rather than refusing every late-arriving year.
		leap, err := New(Parts{Year: ptr(2028)})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, err := leapDay.With(leap); err != nil {
			t.Errorf("With rejected February 29 in leap year 2028: %v", err)
		}
	})
}

// TestPartsRoundTripEveryMask is the total property: New(d.Parts()) is Equal to
// d, for every combination of set components.
func TestPartsRoundTripEveryMask(t *testing.T) {
	den := mustZone(t, "America/Denver")

	// Values chosen so that every one of the 256 combinations is valid: June 15
	// exists in every year, and 14:30:45 exists in Denver on that date.
	base := Parts{
		Year: ptr(2025), Month: ptr(6), Day: ptr(15),
		Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(123456789),
		Zone: den,
	}

	for mask := 0; mask <= int(FieldsAll); mask++ {
		f := Fields(mask)
		var p Parts
		if f&FieldYear != 0 {
			p.Year = base.Year
		}
		if f&FieldMonth != 0 {
			p.Month = base.Month
		}
		if f&FieldDay != 0 {
			p.Day = base.Day
		}
		if f&FieldHour != 0 {
			p.Hour = base.Hour
		}
		if f&FieldMinute != 0 {
			p.Minute = base.Minute
		}
		if f&FieldSecond != 0 {
			p.Second = base.Second
		}
		if f&FieldNanosecond != 0 {
			p.Nsec = base.Nsec
		}
		if f&FieldZone != 0 {
			p.Zone = base.Zone
		}

		d, err := New(p)
		if err != nil {
			t.Fatalf("mask %v: New: %v", f, err)
		}
		if d.Fields() != f {
			t.Fatalf("mask %v: Fields() = %v", f, d.Fields())
		}
		again, err := New(d.Parts())
		if err != nil {
			t.Fatalf("mask %v: New(d.Parts()): %v", f, err)
		}
		if !again.Equal(d) {
			t.Fatalf("mask %v: New(d.Parts()) not Equal to d", f)
		}
	}
}

// TestEqualNotPointerEquality guards the reason Equal exists: time.LoadLocation
// returns a fresh *time.Location on every call for every zone but UTC, so an
// equality that compared the pointer alongside the name would report identical
// values as different. TestNotComparable covers the other half, that == cannot
// be written at all.
func TestEqualNotPointerEquality(t *testing.T) {
	a := mustZone(t, "America/Denver")
	b := mustZone(t, "America/Denver")

	if a.Location() == b.Location() {
		t.Skip("this tzdata memoizes locations; the hazard Equal guards against is absent here")
	}

	da, err := Day(2025, April, 23, a)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	db, err := Day(2025, April, 23, b)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	if !da.Equal(db) {
		t.Errorf("Equal() = false for identical values built from separately loaded zones")
	}
	if !a.Equal(b) {
		t.Errorf("Zone.Equal() = false for one zone name loaded twice")
	}
}

// TestNotComparable checks that the types built on a Zone stay non-comparable,
// so == on them is a compile error rather than a comparison that silently
// includes the *time.Location. Only Zone carries the zero-width field that
// arranges this, and the rest inherit it by holding one, so dropping that single
// field while editing the struct would quietly restore == on all four.
func TestNotComparable(t *testing.T) {
	for _, tc := range []struct {
		name string
		typ  reflect.Type
	}{
		{"DateTime", reflect.TypeOf(DateTime{})},
		{"Zone", reflect.TypeOf(Zone{})},
		{"Range", reflect.TypeOf(Range{})},
		{"Parts", reflect.TypeOf(Parts{})},
	} {
		if tc.typ.Comparable() {
			t.Errorf("%s is comparable: == on it would compare the zone's *time.Location, not its name", tc.name)
		}
	}
}

// TestZoneEqualComparesNames pins Equal to the name rather than the zone the
// name resolves to. Two spellings of one tzdata zone are two identities, the
// same rule In follows.
func TestZoneEqualComparesNames(t *testing.T) {
	denver := mustZone(t, "America/Denver")
	mountain := mustZone(t, "US/Mountain")

	if denver.Equal(mountain) {
		t.Errorf("Equal() = true for %q and %q, which are distinct identities", denver, mountain)
	}
	if denver.Equal(Zone{}) || (Zone{}).Equal(denver) {
		t.Errorf("Equal() = true for a known zone and the unknown one")
	}
	if !(Zone{}).Equal(Zone{}) {
		t.Errorf("Equal() = false for two unknown zones")
	}
}
