package datetime

import (
	"strings"
	"testing"
	"time"
)

// TestAddRequiresItsUnitAndCoarser covers the rule that decides what each
// operation needs: the component it moves and every coarser one, so that a carry
// always has somewhere to go. Without it AddHours on a bare clock would roll past
// midnight and drop the day it produced.
func TestAddRequiresItsUnitAndCoarser(t *testing.T) {
	den := mustZone(t, "America/Denver")

	full, err := Wall(2026, August, 28, 14, 30, 15, 0, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}

	add := map[string]func(DateTime, int) (DateTime, error){
		"AddYears":       DateTime.AddYears,
		"AddMonths":      DateTime.AddMonths,
		"AddDays":        DateTime.AddDays,
		"AddHours":       DateTime.AddHours,
		"AddMinutes":     DateTime.AddMinutes,
		"AddSeconds":     DateTime.AddSeconds,
		"AddNanoseconds": DateTime.AddNanoseconds,
	}

	// Each operation, the finest component it requires, and one it does not.
	tests := []struct {
		op       string
		needs    Fields
		notNeeds Fields
	}{
		{"AddYears", FieldYear, FieldMonth},
		{"AddMonths", FieldMonth, FieldDay},
		{"AddDays", FieldDay, FieldHour},
		{"AddHours", FieldHour, FieldMinute},
		{"AddMinutes", FieldMinute, FieldSecond},
		{"AddSeconds", FieldSecond, FieldNanosecond},
		{"AddNanoseconds", FieldNanosecond, FieldZone},
	}

	for _, tc := range tests {
		t.Run(tc.op+" needs "+tc.needs.String(), func(t *testing.T) {
			without := full.Only(FieldsAll &^ tc.needs)
			if _, err := add[tc.op](without, 1); err == nil {
				t.Fatalf("%s succeeded with no %s", tc.op, tc.needs)
			} else if !strings.Contains(err.Error(), tc.needs.String()) {
				t.Errorf("error %q does not name the missing %s", err, tc.needs)
			}
		})

		// Exactly its requirement and nothing finer, which is a prefix rather than
		// a value with a hole in it: dropping one component from the middle would
		// be a different refusal.
		t.Run(tc.op+" does not need "+tc.notNeeds.String(), func(t *testing.T) {
			exactly := full.Only((fieldsThrough(tc.needs) | FieldZone) &^ tc.notNeeds)
			if exactly.Has(tc.notNeeds) {
				t.Fatalf("narrowing to %s left %s behind", tc.needs, tc.notNeeds)
			}
			if _, err := add[tc.op](exactly, 1); err != nil {
				t.Errorf("%s required %s, which is finer than the component it moves: %v",
					tc.op, tc.notNeeds, err)
			}
		})
	}

	// The zone is the one component nothing requires. Arithmetic is civil, and a
	// value with no zone simply has no transition to land in.
	t.Run("no operation requires a zone", func(t *testing.T) {
		zoneless := full.Only(FieldsAll &^ FieldZone)
		for op, fn := range add {
			if _, err := fn(zoneless, 1); err != nil {
				t.Errorf("%s required a zone: %v", op, err)
			}
		}
	})
}

func TestAddDaysIsCalendarArithmetic(t *testing.T) {
	den := mustZone(t, "America/Denver")

	tests := []struct {
		name string
		y    int
		m    Month
		d    int
		n    int
		want string
	}{
		{"within a month", 2026, August, 10, 5, "2026-08-15"},
		{"over a month end", 2026, August, 28, 7, "2026-09-04"},
		{"over a year end", 2026, December, 30, 3, "2027-01-02"},
		{"backwards over a month start", 2026, September, 2, -5, "2026-08-28"},
		{"backwards over a year start", 2027, January, 2, -3, "2026-12-30"},
		{"through a leap day", 2028, February, 28, 1, "2028-02-29"},
		{"through a common February", 2026, February, 28, 1, "2026-03-01"},
		{"a fortnight, the pay-period step", 2026, March, 1, 14, "2026-03-15"},
		{"zero is identity", 2026, August, 28, 0, "2026-08-28"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, err := Day(tc.y, tc.m, tc.d, den)
			if err != nil {
				t.Fatalf("Day: %v", err)
			}
			got, err := start.AddDays(tc.n)
			if err != nil {
				t.Fatalf("AddDays(%d): %v", tc.n, err)
			}
			if want := tc.want + " America/Denver"; got.String() != want {
				t.Errorf("AddDays(%d) = %q, want %q", tc.n, got, want)
			}
		})
	}
}

// TestAddMonthsClamps covers the decision to clamp rather than roll over, which
// is where this diverges from Go's AddDate and converges with java.time, .NET,
// Temporal and the rest.
func TestAddMonthsClamps(t *testing.T) {
	den := mustZone(t, "America/Denver")

	day := func(y int, m Month, d int) DateTime {
		t.Helper()
		out, err := Day(y, m, d, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		return out
	}

	t.Run("a day the target month does not reach", func(t *testing.T) {
		got, err := day(2026, January, 31).AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		// Go's AddDate answers March 3 here, having normalized February 31.
		if want := "2026-02-28 America/Denver"; got.String() != want {
			t.Errorf("AddMonths(1) = %q, want %q", got, want)
		}
	})

	t.Run("the same day into a leap February", func(t *testing.T) {
		got, err := day(2028, January, 31).AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		if want := "2028-02-29 America/Denver"; got.String() != want {
			t.Errorf("AddMonths(1) = %q, want %q", got, want)
		}
	})

	// Clamping costs associativity. This is documented rather than desirable, and
	// it is pinned here so that a change to it is deliberate.
	t.Run("clamping is not associative", func(t *testing.T) {
		once, err := day(2026, January, 31).AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		twice, err := once.AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		atOnce, err := day(2026, January, 31).AddMonths(2)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		if twice.Equal(atOnce) {
			t.Fatalf("one month twice and two months at once agree at %s; "+
				"the clamp should make them differ", twice)
		}
		if want := "2026-03-28 America/Denver"; twice.String() != want {
			t.Errorf("one month twice = %q, want %q", twice, want)
		}
		if want := "2026-03-31 America/Denver"; atOnce.String() != want {
			t.Errorf("two months at once = %q, want %q", atOnce, want)
		}
	})

	t.Run("carries into the year in both directions", func(t *testing.T) {
		fwd, err := day(2026, November, 15).AddMonths(3)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		if want := "2027-02-15 America/Denver"; fwd.String() != want {
			t.Errorf("AddMonths(3) = %q, want %q", fwd, want)
		}
		back, err := day(2026, February, 15).AddMonths(-3)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		if want := "2025-11-15 America/Denver"; back.String() != want {
			t.Errorf("AddMonths(-3) = %q, want %q", back, want)
		}
	})

	t.Run("a month with no day has nothing to clamp", func(t *testing.T) {
		start, err := YearMonth(2026, August, den)
		if err != nil {
			t.Fatalf("YearMonth: %v", err)
		}
		got, err := start.AddMonths(6)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		if want := "2027-02 America/Denver"; got.String() != want {
			t.Errorf("AddMonths(6) = %q, want %q", got, want)
		}
	})

	// The requirement rule and the clamp meet here: a day-and-month with no year
	// cannot be moved by months, because the carry out of the month has no year to
	// land in.
	t.Run("refuses a value with no year", func(t *testing.T) {
		start, err := New(Parts{Month: ptr(1), Day: ptr(31)})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, err := start.AddMonths(1); err == nil {
			t.Error("AddMonths succeeded on a value with no year")
		} else if !strings.Contains(err.Error(), "year") {
			t.Errorf("error %q does not name the year", err)
		}
	})
}

func TestAddYearsClamps(t *testing.T) {
	den := mustZone(t, "America/Denver")

	leapDay, err := Day(2028, February, 29, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}

	got, err := leapDay.AddYears(1)
	if err != nil {
		t.Fatalf("AddYears: %v", err)
	}
	if want := "2029-02-28 America/Denver"; got.String() != want {
		t.Errorf("AddYears(1) = %q, want %q", got, want)
	}

	back, err := leapDay.AddYears(4)
	if err != nil {
		t.Fatalf("AddYears: %v", err)
	}
	if want := "2032-02-29 America/Denver"; back.String() != want {
		t.Errorf("AddYears(4) = %q, want %q; 2032 is a leap year", back, want)
	}
}

// TestAddAcrossASpringForwardGap is the case that decided the design. Erroring
// here would make every caller check twice a year, so the value moves to where
// that wall time became: later by the length of the gap, which is what reading it
// with the pre-transition offset gives.
//
// Denver clocks jump 02:00 to 03:00 on 2025-03-09.
func TestAddAcrossASpringForwardGap(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("AddDays onto a wall time that never occurred", func(t *testing.T) {
		start, err := Wall(2025, March, 8, 2, 30, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		got, err := start.AddDays(1)
		if err != nil {
			t.Fatalf("AddDays: %v", err)
		}
		if want := "2025-03-09T03:30:00.0 America/Denver"; got.String() != want {
			t.Errorf("AddDays(1) = %q, want %q", got, want)
		}
	})

	t.Run("AddHours into the gap", func(t *testing.T) {
		start, err := Wall(2025, March, 9, 1, 30, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		got, err := start.AddHours(1)
		if err != nil {
			t.Fatalf("AddHours: %v", err)
		}
		if want := "2025-03-09T03:30:00.0 America/Denver"; got.String() != want {
			t.Errorf("AddHours(1) = %q, want %q", got, want)
		}
	})

	// The zone is the only thing that knows a transition happened, so the same
	// fields with no zone keep the wall time they were given. That is the rule,
	// not an oversight.
	t.Run("with no zone the same arithmetic keeps 02:30", func(t *testing.T) {
		start, err := New(Parts{
			Year: ptr(2025), Month: ptr(3), Day: ptr(8),
			Hour: ptr(2), Minute: ptr(30), Second: ptr(0), Nsec: ptr(0),
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		got, err := start.AddDays(1)
		if err != nil {
			t.Fatalf("AddDays: %v", err)
		}
		if want := "2025-03-09T02:30:00.0"; got.String() != want {
			t.Errorf("AddDays(1) = %q, want %q", got, want)
		}
	})

	t.Run("an hour-precision value moves by the whole hour", func(t *testing.T) {
		start, err := New(Parts{
			Year: ptr(2025), Month: ptr(3), Day: ptr(8), Hour: ptr(2), Zone: den,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		got, err := start.AddDays(1)
		if err != nil {
			t.Fatalf("AddDays: %v", err)
		}
		if want := "2025-03-09T03 America/Denver"; got.String() != want {
			t.Errorf("AddDays(1) = %q, want %q", got, want)
		}
	})
}

// TestAddDaysMatchesJavaTime pins the four cases against the library
// DESIGN-NOTES.md claims convergence with. The right-hand column is the output of
// ZonedDateTime.plusDays(1) on OpenJDK 25, run rather than read:
//
//	2025-03-08T12:00-07:00  ->  2025-03-09T12:00-06:00   elapsed PT23H
//	2025-03-08T02:30-07:00  ->  2025-03-09T03:30-06:00   elapsed PT24H
//	2025-11-01T01:30-06:00  ->  2025-11-02T01:30-06:00   elapsed PT24H
//	2025-11-01T12:00-06:00  ->  2025-11-02T12:00-07:00   elapsed PT25H
//
// The third is the one place the two designs differ without differing in outcome.
// A ZonedDateTime carries an offset and so retains -06:00, naming the first of the
// two occurrences; a DateTime stores civil fields and a zone, so the repeated wall
// time is stored once and Instant resolves it to the same first occurrence. The
// designs would part company only from the second occurrence, which this type
// cannot express.
func TestAddDaysMatchesJavaTime(t *testing.T) {
	den := mustZone(t, "America/Denver")

	for _, tc := range []struct {
		name      string
		from      [5]int // y, m, d, hh, mm
		want      string
		elapsedTo string
	}{
		{"ordinary, the day shortens", [5]int{2025, 3, 8, 12, 0},
			"2025-03-09T12:00:00.0 America/Denver", "23h0m0s"},
		{"into the spring-forward gap", [5]int{2025, 3, 8, 2, 30},
			"2025-03-09T03:30:00.0 America/Denver", "24h0m0s"},
		{"into the fall-back overlap", [5]int{2025, 11, 1, 1, 30},
			"2025-11-02T01:30:00.0 America/Denver", "24h0m0s"},
		{"ordinary, the day lengthens", [5]int{2025, 11, 1, 12, 0},
			"2025-11-02T12:00:00.0 America/Denver", "25h0m0s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, err := Wall(tc.from[0], Month(tc.from[1]), tc.from[2], tc.from[3], tc.from[4], 0, 0, den)
			if err != nil {
				t.Fatalf("Wall: %v", err)
			}
			got, err := from.AddDays(1)
			if err != nil {
				t.Fatalf("AddDays: %v", err)
			}
			if got.String() != tc.want {
				t.Errorf("AddDays(1) = %s, want %s", got, tc.want)
			}

			// And the same instant arithmetic java.time reports beside it.
			elapsed, err := NewRange(from, got).Elapsed()
			if err != nil {
				t.Fatalf("Elapsed: %v", err)
			}
			if elapsed.String() != tc.elapsedTo {
				t.Errorf("Elapsed() = %s, want %s", elapsed, tc.elapsedTo)
			}
		})
	}
}

// TestAddHoursIsElapsedTime covers where the Add operations change footing. Days
// and up move the calendar; hours and down move through time, so adding an hour
// adds an hour and the clock lands wherever the zone puts it.
//
// The expected values are ZonedDateTime.plusHours on OpenJDK 25, run rather than
// read:
//
//	2025-03-08T12:00 plusHours(24) -> 2025-03-09T13:00-06:00  elapsed PT24H
//	2025-03-09T01:30 plusHours(2)  -> 2025-03-09T04:30-06:00  elapsed PT2H
//	2025-11-02T00:30 plusHours(2)  -> 2025-11-02T01:30-07:00  elapsed PT2H
func TestAddHoursIsElapsedTime(t *testing.T) {
	den := mustZone(t, "America/Denver")

	at := func(m Month, d, hh, mm int) DateTime {
		t.Helper()
		out, err := Wall(2025, m, d, hh, mm, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		return out
	}

	t.Run("a day of hours is not a calendar day", func(t *testing.T) {
		from := at(March, 8, 12, 0)

		byHours, err := from.AddHours(24)
		if err != nil {
			t.Fatalf("AddHours: %v", err)
		}
		if want := "2025-03-09T13:00:00.0 America/Denver"; byHours.String() != want {
			t.Errorf("AddHours(24) = %s, want %s", byHours, want)
		}

		// The calendar answer is an hour earlier, and that is the whole point of
		// having both operations.
		byDays, err := from.AddDays(1)
		if err != nil {
			t.Fatalf("AddDays: %v", err)
		}
		if want := "2025-03-09T12:00:00.0 America/Denver"; byDays.String() != want {
			t.Errorf("AddDays(1) = %s, want %s", byDays, want)
		}

		elapsed, err := NewRange(from, byHours).Elapsed()
		if err != nil {
			t.Fatalf("Elapsed: %v", err)
		}
		if got := elapsed.String(); got != "24h0m0s" {
			t.Errorf("Elapsed() = %s after AddHours(24), want 24h0m0s", got)
		}
	})

	t.Run("across the gap the clock moves further than the hours", func(t *testing.T) {
		from := at(March, 9, 1, 30)
		got, err := from.AddHours(2)
		if err != nil {
			t.Fatalf("AddHours: %v", err)
		}
		if want := "2025-03-09T04:30:00.0 America/Denver"; got.String() != want {
			t.Errorf("AddHours(2) = %s, want %s: the clock moved three, two hours passed", got, want)
		}
	})

	// Hour precision is enough where the transition is a whole hour: the 01:00
	// hour maps entirely onto the 04:00 hour, so nothing below the hour is owed.
	t.Run("hour precision survives a whole-hour transition", func(t *testing.T) {
		from, err := New(Parts{
			Year: ptr(2025), Month: ptr(3), Day: ptr(9), Hour: ptr(1), Zone: den,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		got, err := from.AddHours(2)
		if err != nil {
			t.Fatalf("AddHours: %v", err)
		}
		if want := "2025-03-09T04 America/Denver"; got.String() != want {
			t.Errorf("AddHours(2) = %s, want %s", got, want)
		}
	})

	// The fall-back is where the type's own limit shows. The wall time is right,
	// and it is the second occurrence of 01:30 — which a value carrying no offset
	// cannot record, so Instant reads it back as the first. FromInstant documents
	// the same lossiness.
	t.Run("into the fold, the wall time is right and the occurrence is lost", func(t *testing.T) {
		from := at(November, 2, 0, 30)
		got, err := from.AddHours(2)
		if err != nil {
			t.Fatalf("AddHours: %v", err)
		}
		if want := "2025-11-02T01:30:00.0 America/Denver"; got.String() != want {
			t.Errorf("AddHours(2) = %s, want %s", got, want)
		}
		elapsed, err := NewRange(from, got).Elapsed()
		if err != nil {
			t.Fatalf("Elapsed: %v", err)
		}
		if elapsed.String() != "1h0m0s" {
			t.Errorf("Elapsed() = %s; the round trip is expected to lose the hour, "+
				"the earlier occurrence being the one Instant returns", elapsed)
		}
	})
}

// TestAddElapsedAcrossTheUnixEpoch covers the clock operations at the one
// discontinuity in their footing. They reach the timeline through Unix seconds,
// which are zero at 1970-01-01 and negative before it, while the nanoseconds Go
// reports alongside them are never negative — so the two halves have to be
// combined rather than added blind.
func TestAddElapsedAcrossTheUnixEpoch(t *testing.T) {
	utc := mustZone(t, "UTC")

	at := func(y int, m Month, d, hh, mm, ss, ns int) DateTime {
		t.Helper()
		out, err := Wall(y, m, d, hh, mm, ss, ns, utc)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		return out
	}

	for _, tc := range []struct {
		name string
		from DateTime
		add  func(DateTime) (DateTime, error)
		want string
	}{
		{
			name: "hours forward across the epoch",
			from: at(1969, December, 31, 23, 0, 0, 0),
			add:  func(d DateTime) (DateTime, error) { return d.AddHours(2) },
			want: "1970-01-01T01:00:00.0 UTC",
		},
		{
			name: "hours backward across the epoch",
			from: at(1970, January, 1, 1, 0, 0, 0),
			add:  func(d DateTime) (DateTime, error) { return d.AddHours(-2) },
			want: "1969-12-31T23:00:00.0 UTC",
		},
		{
			// Lands exactly on the epoch, where the seconds are zero and the
			// nanoseconds carry from a negative second.
			name: "nanoseconds onto the epoch itself",
			from: at(1969, December, 31, 23, 59, 59, 500000000),
			add:  func(d DateTime) (DateTime, error) { return d.AddNanoseconds(500000000) },
			want: "1970-01-01T00:00:00.0 UTC",
		},
		{
			name: "nanoseconds back off the epoch",
			from: at(1970, January, 1, 0, 0, 0, 0),
			add:  func(d DateTime) (DateTime, error) { return d.AddNanoseconds(-500000000) },
			want: "1969-12-31T23:59:59.5 UTC",
		},
		{
			name: "seconds wholly before the epoch",
			from: at(1900, January, 1, 0, 0, 0, 0),
			add:  func(d DateTime) (DateTime, error) { return d.AddSeconds(90) },
			want: "1900-01-01T00:01:30.0 UTC",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.add(tc.from)
			if err != nil {
				t.Fatalf("add: %v", err)
			}
			if got.String() != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// TestAddElapsedBackwardsWithoutAZone covers subtracting elapsed time from a
// value carrying no zone, which is the branch that splits the seconds itself
// rather than handing them to time.Unix.
//
// The split has to round both halves the same way. Taking the days with a
// flooring divide and the remainder with Go's truncating %, as this once did,
// borrows a day the remainder never repays, and every backward move that is not
// a whole number of days lands a day early.
//
// Noon leaves room to move either way without the correct answer crossing
// midnight, so a day-sized error cannot be mistaken for an ordinary rollover.
func TestAddElapsedBackwardsWithoutAZone(t *testing.T) {
	start, err := New(Parts{
		Year: ptr(2026), Month: ptr(1), Day: ptr(10),
		Hour: ptr(12), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	for _, tc := range []struct {
		name string
		move func(DateTime) (DateTime, error)
		want string
	}{
		{"minus one second", func(d DateTime) (DateTime, error) { return d.AddSeconds(-1) }, "2026-01-10T11:59:59.0"},
		{"minus one minute", func(d DateTime) (DateTime, error) { return d.AddMinutes(-1) }, "2026-01-10T11:59:00.0"},
		{"minus one hour", func(d DateTime) (DateTime, error) { return d.AddHours(-1) }, "2026-01-10T11:00:00.0"},
		{"minus 1.5 seconds", func(d DateTime) (DateTime, error) { return d.AddNanoseconds(-1_500_000_000) }, "2026-01-10T11:59:58.5"},

		// A whole multiple of a day divides exactly, so nothing is borrowed. These
		// bound the fault rather than demonstrate it.
		{"minus exactly one day", func(d DateTime) (DateTime, error) { return d.AddSeconds(-86400) }, "2026-01-09T12:00:00.0"},
		{"minus exactly two days", func(d DateTime) (DateTime, error) { return d.AddHours(-48) }, "2026-01-08T12:00:00.0"},

		// Forward motion never borrows, so it was correct either way.
		{"plus one second", func(d DateTime) (DateTime, error) { return d.AddSeconds(1) }, "2026-01-10T12:00:01.0"},
		{"plus one hour", func(d DateTime) (DateTime, error) { return d.AddHours(1) }, "2026-01-10T13:00:00.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.move(start)
			if err != nil {
				t.Fatalf("move: %v", err)
			}
			if got.String() != tc.want {
				t.Errorf("%s from %s = %s, want %s", tc.name, start, got, tc.want)
			}
		})
	}
}

// TestAddElapsedBackwardsAgreesWithAndWithoutAZone pins the two branches of
// addElapsed against each other.
//
// Whether a value carries a zone decides which arithmetic runs, but away from a
// transition the two must produce the same wall clock. January in America/Denver
// holds none, so any disagreement here is the split rather than the zone.
func TestAddElapsedBackwardsAgreesWithAndWithoutAZone(t *testing.T) {
	den := mustZone(t, "America/Denver")

	bare, err := New(Parts{
		Year: ptr(2026), Month: ptr(1), Day: ptr(10),
		Hour: ptr(12), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	zoned := mustWall(t, 2026, January, 10, 12, 0, 0, 0, den)

	for _, n := range []int{-1, -59, -3600, -86399, -86401, 1, 3600} {
		gotBare, err := bare.AddSeconds(n)
		if err != nil {
			t.Fatalf("bare.AddSeconds(%d): %v", n, err)
		}
		gotZoned, err := zoned.AddSeconds(n)
		if err != nil {
			t.Fatalf("zoned.AddSeconds(%d): %v", n, err)
		}
		// The zoned value carries a zone the bare one does not, so compare the
		// civil fields alone.
		if want := gotZoned.Only(FieldsDate | FieldsClock); !gotBare.Equal(want) {
			t.Errorf("AddSeconds(%d): no zone gives %s, zoned gives %s", n, gotBare, want)
		}
	}
}

// TestAddElapsedCarriesNegativesInBothFields covers the zoned branch when the
// second and the nanosecond are both negative.
//
// This package carries a negative into both fields — Duration does, and
// AddNanoseconds(-1_500_000_000) reaches addElapsed as sec -1, nsec -500000000 —
// so the question is whether handing that pair to time.Unix computes the right
// moment. It does, because time.Unix reads its two arguments as one sum rather
// than as a sign and a magnitude, and a sum is what the pair means here. The
// cases below make that a fact about the build rather than a reading of the
// standard library.
//
// The last two put a negative under a negative Unix second as well, so all three
// of the second, the nanosecond and the instant itself are on the far side of
// zero.
func TestAddElapsedCarriesNegativesInBothFields(t *testing.T) {
	den := mustZone(t, "America/Denver")
	utc := mustZone(t, "UTC")

	for _, tc := range []struct {
		name string
		from DateTime
		add  func(DateTime) (DateTime, error)
		want string
	}{
		{
			name: "after the epoch",
			from: mustWall(t, 2026, January, 10, 12, 0, 0, 0, den),
			add:  func(d DateTime) (DateTime, error) { return d.AddNanoseconds(-1_500_000_000) },
			want: "2026-01-10T11:59:58.5 America/Denver",
		},
		{
			// at.Unix() is -1 and at.Nanosecond() is +500000000 here, so the pair
			// being added is negative on both halves against a mixed-sign base.
			name: "before the epoch",
			from: mustWall(t, 1969, December, 31, 23, 59, 59, 500000000, utc),
			add:  func(d DateTime) (DateTime, error) { return d.AddNanoseconds(-1_500_000_000) },
			want: "1969-12-31T23:59:58.0 UTC",
		},
		{
			// The nanosecond alone is negative, and it has to borrow from a second
			// that is already negative.
			name: "borrowing under a negative second",
			from: mustWall(t, 1969, December, 31, 23, 59, 59, 0, utc),
			add:  func(d DateTime) (DateTime, error) { return d.AddNanoseconds(-500_000_000) },
			want: "1969-12-31T23:59:58.5 UTC",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.add(tc.from)
			if err != nil {
				t.Fatalf("add: %v", err)
			}
			if got.String() != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// TestAddAcrossAFoldIsUndisturbed covers the other transition. A repeated wall
// time exists, so there is nothing to move; the value stores it once and Instant
// decides which occurrence it means.
//
// Denver clocks fall back on 2025-11-02, repeating the 01:00 hour.
func TestAddAcrossAFoldIsUndisturbed(t *testing.T) {
	den := mustZone(t, "America/Denver")

	start, err := Wall(2025, November, 1, 1, 30, 0, 0, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	got, err := start.AddDays(1)
	if err != nil {
		t.Fatalf("AddDays: %v", err)
	}
	if want := "2025-11-02T01:30:00.0 America/Denver"; got.String() != want {
		t.Errorf("AddDays(1) = %q, want %q", got, want)
	}
}

func TestAddCarriesBetweenClockAndDate(t *testing.T) {
	den := mustZone(t, "America/Denver")

	tests := []struct {
		name string
		add  func(DateTime) (DateTime, error)
		want string
	}{
		{"hours past midnight", func(d DateTime) (DateTime, error) { return d.AddHours(2) },
			"2026-08-29T01:00:00.0 America/Denver"},
		{"hours back past midnight", func(d DateTime) (DateTime, error) { return d.AddHours(-24) },
			"2026-08-27T23:00:00.0 America/Denver"},
		{"minutes past the hour", func(d DateTime) (DateTime, error) { return d.AddMinutes(90) },
			"2026-08-29T00:30:00.0 America/Denver"},
		{"seconds past midnight", func(d DateTime) (DateTime, error) { return d.AddSeconds(3600) },
			"2026-08-29T00:00:00.0 America/Denver"},
		{"a whole day of hours", func(d DateTime) (DateTime, error) { return d.AddHours(24) },
			"2026-08-29T23:00:00.0 America/Denver"},
		{"nanoseconds rolling a second", func(d DateTime) (DateTime, error) {
			return d.AddNanoseconds(1_500_000_000)
		}, "2026-08-28T23:00:01.5 America/Denver"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, err := Wall(2026, August, 28, 23, 0, 0, 0, den)
			if err != nil {
				t.Fatalf("Wall: %v", err)
			}
			got, err := tc.add(start)
			if err != nil {
				t.Fatalf("add: %v", err)
			}
			if got.String() != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAddLeavesTheYearRange covers the one thing arithmetic still refuses beyond
// missing components. The year slot is four digits wide, so a result outside it
// would render wider than the canonical form and fail to parse back.
func TestAddLeavesTheYearRange(t *testing.T) {
	den := mustZone(t, "America/Denver")

	last, err := Day(9999, December, 31, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	first, err := Day(0, January, 1, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}

	tests := []struct {
		name string
		call func() (DateTime, error)
	}{
		{"a day past the end", func() (DateTime, error) { return last.AddDays(1) }},
		{"a day before the start", func() (DateTime, error) { return first.AddDays(-1) }},
		{"a month past the end", func() (DateTime, error) { return last.AddMonths(1) }},
		{"a year past the end", func() (DateTime, error) { return last.AddYears(1) }},
		{"a year before the start", func() (DateTime, error) { return first.AddYears(-1) }},
		{"an absurd number of days", func() (DateTime, error) { return last.AddDays(1 << 40) }},
		{"an absurd number of months", func() (DateTime, error) { return last.AddMonths(1 << 40) }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.call()
			if err == nil {
				t.Fatalf("produced %s, which is outside the representable years", got)
			}
			if !strings.Contains(err.Error(), "year") {
				t.Errorf("error %q does not mention the year range", err)
			}
		})
	}

	t.Run("the ends themselves are reachable", func(t *testing.T) {
		if _, err := last.AddDays(0); err != nil {
			t.Errorf("9999-12-31 rejected: %v", err)
		}
		if _, err := first.AddDays(0); err != nil {
			t.Errorf("0000-01-01 rejected: %v", err)
		}
	})
}

// TestCivilFromDaysRoundTrip checks the inverse pair the arithmetic rests on,
// across the whole representable range and the negative day numbers before the
// 0000-03-01 epoch that its first two months occupy.
func TestCivilFromDaysRoundTrip(t *testing.T) {
	for n := firstDayNumber; n <= lastDayNumber; n += 7 {
		y, m, d := civilFromDays(n)
		if back := daysFromCivil(y, m, d); back != n {
			t.Fatalf("day %d became %04d-%02d-%02d, which is day %d", n, y, m, d, back)
		}
	}

	// The named ends, exactly.
	for _, tc := range []struct {
		n       int
		y, m, d int
	}{
		{firstDayNumber, 0, 1, 1},
		{lastDayNumber, 9999, 12, 31},
		{daysFromCivil(1970, 1, 1), 1970, 1, 1},
		{daysFromCivil(2028, 2, 29), 2028, 2, 29},
	} {
		y, m, d := civilFromDays(tc.n)
		if y != tc.y || m != tc.m || d != tc.d {
			t.Errorf("civilFromDays(%d) = %04d-%02d-%02d, want %04d-%02d-%02d",
				tc.n, y, m, d, tc.y, tc.m, tc.d)
		}
	}
}

// TestReadmeArithmeticExamples pins the worked examples in README.md and
// DESIGN-NOTES.md. Both name specific dates, and both are load-bearing: one is
// the composition offered in place of an EndOfMonth, the other is the whole
// argument for having no multi-field Add.
func TestReadmeArithmeticExamples(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("the end-of-month composition", func(t *testing.T) {
		for _, tc := range []struct {
			year int
			want string
		}{
			{2026, "2026-02-28 America/Denver"},
			{2028, "2028-02-29 America/Denver"},
		} {
			first, err := Day(tc.year, February, 1, den)
			if err != nil {
				t.Fatalf("Day: %v", err)
			}
			next, err := first.AddMonths(1)
			if err != nil {
				t.Fatalf("AddMonths: %v", err)
			}
			last, err := next.AddDays(-1)
			if err != nil {
				t.Fatalf("AddDays: %v", err)
			}
			if last.String() != tc.want {
				t.Errorf("last day of February %d = %q, want %q", tc.year, last, tc.want)
			}
		}
	})

	t.Run("order changes the answer", func(t *testing.T) {
		start, err := Day(2026, January, 10, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}

		a, err := start.AddDays(25)
		if err != nil {
			t.Fatalf("AddDays: %v", err)
		}
		a, err = a.AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}

		b, err := start.AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		b, err = b.AddDays(25)
		if err != nil {
			t.Fatalf("AddDays: %v", err)
		}

		if want := "2026-03-04 America/Denver"; a.String() != want {
			t.Errorf("days then months = %q, want %q", a, want)
		}
		if want := "2026-03-07 America/Denver"; b.String() != want {
			t.Errorf("months then days = %q, want %q", b, want)
		}
	})
}

func TestNow(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("reads the clock in the zone given", func(t *testing.T) {
		before := time.Now()
		got, err := Now(den)
		if err != nil {
			t.Fatalf("Now: %v", err)
		}
		after := time.Now()

		if got.Fields() != FieldsAll {
			t.Errorf("Fields() = %v, want all", got.Fields())
		}
		at, err := got.Instant()
		if err != nil {
			t.Fatalf("Instant: %v", err)
		}
		// A fold can move the instant back an hour, which is FromInstant's
		// documented lossiness rather than anything Now does; allow for it.
		if at.Before(before.Add(-time.Hour)) || at.After(after) {
			t.Errorf("Now() = %s, outside the window [%s, %s]", at, before, after)
		}
		if z, _ := got.Zone(); !z.Equal(den) {
			t.Errorf("Zone() = %s, want %s", z, den)
		}
	})

	t.Run("refuses the zero Zone", func(t *testing.T) {
		if _, err := Now(Zone{}); err == nil {
			t.Error("Now accepted the zero Zone; there is nowhere to read the clock")
		}
	})
}

// TestAGapFinerThanTheValuePrecision covers the one error the resolution rule can
// still produce: a gap that is not a whole number of the value's unit would move
// it onto a component the value has no field for.
//
// Africa/Abidjan supplies a real one. It left an LMT offset for GMT in 1912, and
// the clocks skipped sixteen minutes and eight seconds: wide enough to swallow a
// whole minute, and not a whole number of minutes long. The transition is read
// out of tzdata rather than written down here, so a change to the data fails this
// test instead of being hidden behind a constant.
//
// Nothing here is skipped, and that is deliberate. This needs one named zone
// rather than an enumeration of them, so it runs wherever the library runs — and
// an environment that cannot load a zone at all fails in every other test in this
// package, mustZone being everywhere. A skip would only have hidden the branch
// going untested while DESIGN-NOTES.md still claimed it was reachable.
func TestAGapFinerThanTheValuePrecision(t *testing.T) {
	const name = "Africa/Abidjan"
	z := mustZone(t, name)

	// The transition that skips a non-whole number of minutes, and the wall time
	// the gap opens at. A gap of at least two minutes is required so that a whole
	// minute fits inside it.
	var gapOpensAt time.Time
	var width int
	for at := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC); at.Year() < 2100; {
		_, end := at.In(z.Location()).ZoneBounds()
		if end.IsZero() || !end.After(at) {
			break
		}
		_, before := end.Add(-time.Second).In(z.Location()).Zone()
		_, after := end.In(z.Location()).Zone()
		if w := after - before; w >= 120 && w%60 != 0 {
			gapOpensAt, width = end.UTC().Add(time.Duration(before)*time.Second), w
			break
		}
		at = end
	}
	if width == 0 {
		t.Fatalf("%s no longer skips a non-whole number of minutes, so the precision check "+
			"is unreachable through it while DESIGN-NOTES.md says it is reachable; either "+
			"pick another zone or revisit the claim", name)
	}
	t.Logf("%s skips %ds of wall clock from %s", name, width, gapOpensAt.Format("2006-01-02T15:04:05"))

	// A minute inside the gap. The value cannot be constructed there, so it is
	// reached by arithmetic from the day before, which is what a caller would hit.
	w := gapOpensAt.Add(time.Minute)
	prev := w.AddDate(0, 0, -1)
	start, err := New(Parts{
		Year: ptr(prev.Year()), Month: ptr(int(prev.Month())), Day: ptr(prev.Day()),
		Hour: ptr(prev.Hour()), Minute: ptr(prev.Minute()), Zone: z,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	got, err := start.AddDays(1)
	if err == nil {
		t.Fatalf("AddDays into a %ds gap produced %s; a minute-precision value cannot "+
			"express where that lands", width, got)
	}
	if !strings.Contains(err.Error(), "precision") {
		t.Errorf("error %q does not say the transition is finer than the value's precision", err)
	}
}
