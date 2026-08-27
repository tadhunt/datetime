package datetime

import (
	"fmt"
	"strings"
	"testing"
)

// showParts renders a decomposition so that a component the ends could not
// support reads differently from one that is present and zero, which is the whole
// point of the fields being pointers.
func showParts(p RangeParts) string {
	var b strings.Builder
	for _, c := range []struct {
		name string
		v    *int
	}{
		{"y", p.Years}, {"mo", p.Months}, {"d", p.Days},
		{"h", p.Hours}, {"mi", p.Minutes}, {"s", p.Seconds}, {"ns", p.Nsec},
	} {
		if c.v == nil {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s=%d", c.name, *c.v)
	}
	if b.Len() == 0 {
		return "(nothing)"
	}
	return b.String()
}

// TestRangeLengthNormalizesZones is the property the whole design rests on: the
// ends are put on one calendar before anything is subtracted, so one instant
// written two ways has no length between it.
//
// In January, US/Mountain is -07:00 and Australia/Sydney is +11:00, eighteen
// hours apart. Comparing the wall fields would answer eighteen hours.
func TestRangeLengthNormalizesZones(t *testing.T) {
	mtn := mustZone(t, "US/Mountain")
	syd := mustZone(t, "Australia/Sydney")

	here, err := Wall(2026, January, 1, 10, 0, 0, 0, mtn)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	there, err := Wall(2026, January, 2, 4, 0, 0, 0, syd)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}

	// Guard the premise: these must actually be the same moment.
	a, err := here.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	b, err := there.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	if !a.Equal(b) {
		t.Fatalf("the two ends are not the same instant: %s and %s", a, b)
	}

	r := NewRange(here, there)

	got, err := r.Parts()
	if err != nil {
		t.Fatalf("Parts: %v", err)
	}
	if want := "y=0 mo=0 d=0 h=0 mi=0 s=0 ns=0"; showParts(got) != want {
		t.Errorf("Parts() = %s, want %s", showParts(got), want)
	}

	for _, tc := range []struct {
		name string
		call func() (int, error)
	}{
		{"Years", r.Years}, {"Months", r.Months}, {"Days", r.Days},
	} {
		n, err := tc.call()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if n != 0 {
			t.Errorf("%s() = %d, want 0", tc.name, n)
		}
	}
	elapsed, err := r.Elapsed()
	if err != nil {
		t.Fatalf("Elapsed: %v", err)
	}
	if !elapsed.IsZero() {
		t.Errorf("Elapsed() = %s, want 0s", elapsed)
	}

	t.Run("and a real span across the same two zones", func(t *testing.T) {
		later, err := there.AddHours(3)
		if err != nil {
			t.Fatalf("AddHours: %v", err)
		}
		elapsed, err := NewRange(here, later).Elapsed()
		if err != nil {
			t.Fatalf("Elapsed: %v", err)
		}
		if h, rem := elapsed.Hours(); h != 3 || rem != 0 {
			t.Errorf("Elapsed().Hours() = (%d, %d), want (3, 0)", h, rem)
		}
	})
}

// TestRangeLengthCountsCalendarDays covers the other half. Zones are used to put
// the ends on one calendar and for nothing else, so a span crossing a transition
// without changing zone still counts a calendar day, though the time that passed
// is an hour short of one.
func TestRangeLengthCountsCalendarDays(t *testing.T) {
	den := mustZone(t, "America/Denver")

	// Denver clocks jump 02:00 to 03:00 on 2025-03-09.
	start, err := Wall(2025, March, 8, 3, 0, 0, 0, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	end, err := Wall(2025, March, 9, 3, 0, 0, 0, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	r := NewRange(start, end)

	days, err := r.Days()
	if err != nil {
		t.Fatalf("Days: %v", err)
	}
	if days != 1 {
		t.Errorf("Days() = %d, want 1", days)
	}

	elapsed, err := r.Elapsed()
	if err != nil {
		t.Fatalf("Elapsed: %v", err)
	}
	if got := elapsed.String(); got != "23h0m0s" {
		t.Errorf("Elapsed() = %s, want 23h0m0s: an hour of it never happened", got)
	}
}

// TestElapsedAcrossBothTransitions pins the two answers that make elapsed time a
// separate question from the calendar. Noon to noon is one day either way, and
// the time that passes is not the same in the two directions.
//
// Denver clocks jump forward on 2025-03-09 and back on 2025-11-02.
func TestElapsedAcrossBothTransitions(t *testing.T) {
	den := mustZone(t, "America/Denver")

	noon := func(m Month, d int) DateTime {
		t.Helper()
		out, err := Wall(2025, m, d, 12, 0, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		return out
	}

	for _, tc := range []struct {
		name    string
		from    DateTime
		to      DateTime
		elapsed string
	}{
		{"forward, the short day", noon(March, 8), noon(March, 9), "23h0m0s"},
		{"back, the long day", noon(November, 1), noon(November, 2), "25h0m0s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRange(tc.from, tc.to)

			elapsed, err := r.Elapsed()
			if err != nil {
				t.Fatalf("Elapsed: %v", err)
			}
			days, err := r.Days()
			if err != nil {
				t.Fatalf("Days: %v", err)
			}
			t.Logf("%s .. %s\n\tDays=%d  Elapsed=%s", tc.from, tc.to, days, elapsed)

			if got := elapsed.String(); got != tc.elapsed {
				t.Errorf("Elapsed() = %s, want %s", got, tc.elapsed)
			}
			if days != 1 {
				t.Errorf("Days() = %d, want 1: noon to noon is one day either way", days)
			}
		})
	}
}

// TestElapsedAcrossTheUnixEpoch covers the one discontinuity in the arithmetic's
// footing. Elapsed reaches the timeline through Unix seconds, which are zero at
// 1970-01-01 and negative before it, so a span that crosses or precedes that
// instant exercises sign handling nothing else does.
func TestElapsedAcrossTheUnixEpoch(t *testing.T) {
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
		name     string
		from, to DateTime
		want     string
	}{
		{
			name: "forward across the epoch",
			from: at(1969, December, 31, 23, 0, 0, 0),
			to:   at(1970, January, 1, 1, 0, 0, 0),
			want: "2h0m0s",
		},
		{
			name: "backward across the epoch",
			from: at(1970, January, 1, 1, 0, 0, 0),
			to:   at(1969, December, 31, 23, 0, 0, 0),
			want: "-2h0m0s",
		},
		{
			name: "wholly before the epoch",
			from: at(1900, January, 1, 0, 0, 0, 0),
			to:   at(1900, January, 2, 0, 0, 0, 0),
			want: "24h0m0s",
		},
		{
			// The seconds are negative here while the nanoseconds Go reports are
			// not, so the two halves have to be combined rather than added blind.
			name: "a fraction of a second across the epoch",
			from: at(1969, December, 31, 23, 59, 59, 500000000),
			to:   at(1970, January, 1, 0, 0, 0, 500000000),
			want: "1s",
		},
		{
			name: "a fraction of a second wholly before the epoch",
			from: at(1969, December, 31, 23, 59, 58, 250000000),
			to:   at(1969, December, 31, 23, 59, 59, 750000000),
			want: "1.5s",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewRange(tc.from, tc.to).Elapsed()
			if err != nil {
				t.Fatalf("Elapsed: %v", err)
			}
			if got.String() != tc.want {
				t.Errorf("Elapsed() = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestDaysDocExample pins the snippet on Range.Days, the two dates being far
// enough apart to read off the page.
func TestDaysDocExample(t *testing.T) {
	start, err := Parse("2026-02-09 America/Denver")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	end, err := Parse("2026-02-22 America/Denver")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	got, err := NewRange(start, end).Days()
	if err != nil {
		t.Fatalf("Days: %v", err)
	}
	if got != 13 {
		t.Errorf("Days() = %d, want 13", got)
	}
}

// TestRangeTotalsAreWholeUnits covers the counting rule: a unit is counted only
// where a whole one has passed, truncating toward zero so that a backwards span
// mirrors a forwards one.
func TestRangeTotalsAreWholeUnits(t *testing.T) {
	den := mustZone(t, "America/Denver")

	tests := []struct {
		name                string
		from, to            [7]int // y, m, d, hh, mm, ss, ns
		years, months, days int
	}{
		{
			name: "a fortnight",
			from: [7]int{2026, 3, 1, 0, 0, 0, 0}, to: [7]int{2026, 3, 15, 0, 0, 0, 0},
			days: 14,
		},
		{
			name: "two hours over midnight is no days",
			from: [7]int{2026, 1, 1, 23, 0, 0, 0}, to: [7]int{2026, 1, 2, 1, 0, 0, 0},
		},
		{
			name: "thirty hours is one day",
			from: [7]int{2026, 1, 1, 0, 0, 0, 0}, to: [7]int{2026, 1, 2, 6, 0, 0, 0},
			days: 1,
		},
		{
			name: "a month short by a day is no months",
			from: [7]int{2026, 1, 15, 0, 0, 0, 0}, to: [7]int{2026, 2, 14, 0, 0, 0, 0},
			days: 30,
		},
		{
			name: "backwards truncates toward zero",
			from: [7]int{2026, 1, 2, 6, 0, 0, 0}, to: [7]int{2026, 1, 1, 0, 0, 0, 0},
			days: -1,
		},
		{
			name: "a year and change",
			from: [7]int{2026, 1, 15, 0, 0, 0, 0}, to: [7]int{2027, 3, 20, 0, 0, 0, 0},
			years: 1, months: 14, days: 429,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, err := Wall(tc.from[0], Month(tc.from[1]), tc.from[2],
				tc.from[3], tc.from[4], tc.from[5], tc.from[6], den)
			if err != nil {
				t.Fatalf("Wall: %v", err)
			}
			end, err := Wall(tc.to[0], Month(tc.to[1]), tc.to[2],
				tc.to[3], tc.to[4], tc.to[5], tc.to[6], den)
			if err != nil {
				t.Fatalf("Wall: %v", err)
			}
			r := NewRange(start, end)

			for _, unit := range []struct {
				name string
				call func() (int, error)
				want int
			}{
				{"Years", r.Years, tc.years},
				{"Months", r.Months, tc.months},
				{"Days", r.Days, tc.days},
			} {
				got, err := unit.call()
				if err != nil {
					t.Fatalf("%s: %v", unit.name, err)
				}
				if got != unit.want {
					t.Errorf("%s() = %d, want %d", unit.name, got, unit.want)
				}
			}

		})
	}
}

// TestRangePartsDecomposes covers the decomposition, and in particular that it
// answers a different question from the totals. Both numbers are correct and
// neither substitutes for the other.
func TestRangePartsDecomposes(t *testing.T) {
	den := mustZone(t, "America/Denver")

	day := func(y int, m Month, d int) DateTime {
		t.Helper()
		out, err := Day(y, m, d, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		return out
	}

	t.Run("a month and a bit, against the total", func(t *testing.T) {
		r := NewRange(day(2026, January, 1), day(2026, February, 15))

		parts, err := r.Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if want := "y=0 mo=1 d=14"; showParts(parts) != want {
			t.Errorf("Parts() = %s, want %s", showParts(parts), want)
		}

		total, err := r.Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		if total != 45 {
			t.Errorf("Days() = %d, want 45", total)
		}
		if *parts.Days == total {
			t.Error("the decomposed days and the total agree; January's 31 days " +
				"were spent buying the month and should not appear in both")
		}
	})

	// The floor is readable from the decomposition itself: a component the ends
	// cannot support is nil rather than zero, so nothing has to probe the
	// accessors to discover how deep the answer goes.
	t.Run("stops at the precision the ends carry", func(t *testing.T) {
		parts, err := NewRange(day(2026, January, 1), day(2027, March, 20)).Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if want := "y=1 mo=2 d=19"; showParts(parts) != want {
			t.Errorf("Parts() = %s, want %s", showParts(parts), want)
		}
		if parts.Hours != nil {
			t.Errorf("Hours = %d on a span of two dates; it should be nil, since a "+
				"zero there would be indistinguishable from a whole number of days",
				*parts.Hours)
		}
		if parts.Days == nil || *parts.Days != 19 {
			t.Error("Days should be present and 19, the floor being the day")
		}
	})

	t.Run("down to the nanosecond when the ends go that far", func(t *testing.T) {
		start, err := Wall(2026, January, 1, 1, 2, 3, 4, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		end, err := Wall(2027, March, 20, 5, 7, 9, 11, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		parts, err := NewRange(start, end).Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if want := "y=1 mo=2 d=19 h=4 mi=5 s=6 ns=7"; showParts(parts) != want {
			t.Errorf("Parts() = %s, want %s", showParts(parts), want)
		}
	})

	t.Run("a backwards span is negative throughout", func(t *testing.T) {
		parts, err := NewRange(day(2026, February, 15), day(2026, January, 1)).Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if want := "y=0 mo=-1 d=-14"; showParts(parts) != want {
			t.Errorf("Parts() = %s, want %s", showParts(parts), want)
		}
	})
}

// TestRangeDaysNeedsTheYear covers why a count of days requires the year at both
// ends, when the month and day alone are enough to name the endpoints.
//
// February 1 to March 1 is 28 days or 29, and only the year decides. The
// requirement rule refuses the question rather than picking a February.
func TestRangeDaysNeedsTheYear(t *testing.T) {
	den := mustZone(t, "America/Denver")

	at := func(y *int, m, d, hh int) DateTime {
		t.Helper()
		out, err := New(Parts{Year: y, Month: ptr(m), Day: ptr(d), Hour: ptr(hh), Zone: den})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return out
	}

	t.Run("refused with no year", func(t *testing.T) {
		r := NewRange(at(nil, 2, 1, 23), at(nil, 3, 1, 22))
		if got, err := r.Days(); err == nil {
			t.Fatalf("Days = %d; February's length was never established", got)
		} else if !strings.Contains(err.Error(), "year") {
			t.Errorf("error %q does not name the year", err)
		}
	})

	// With a year the answer is determined, and it is not the same answer in a
	// leap year — which is what makes the refusal above worth having.
	for _, tc := range []struct {
		year int
		want int
	}{
		{2026, 27}, // February has 28 days, less the hour the clocks step back
		{2028, 28}, // and 29 in a leap year
	} {
		r := NewRange(at(ptr(tc.year), 2, 1, 23), at(ptr(tc.year), 3, 1, 22))
		got, err := r.Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		if got != tc.want {
			t.Errorf("February %d: Days() = %d, want %d", tc.year, got, tc.want)
		}
	}
}

// TestRangePartsString covers the rendering that Duration.String cannot do. A
// calendar year is 8760 hours as a quantity of time and "1y" as a calendar span,
// and the two types each print in their own vocabulary.
func TestRangePartsString(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("a calendar year", func(t *testing.T) {
		from, err := Day(2026, March, 1, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		to, err := Day(2027, March, 1, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		r := NewRange(from, to)

		parts, err := r.Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if got := parts.String(); got != "1y" {
			t.Errorf("Parts() = %q, want %q", got, "1y")
		}

		days, err := r.Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		if days != 365 {
			t.Errorf("Days() = %d, want 365", days)
		}
	})

	// Built directly, so the rendering is tested apart from the arithmetic that
	// usually produces it.
	tests := []struct {
		name string
		in   RangeParts
		want string
	}{
		{"nothing at all", RangeParts{}, "unknown"},
		{"zero at day precision", RangeParts{Years: ptr(0), Months: ptr(0), Days: ptr(0)}, "0d"},
		{
			name: "zero at nanosecond precision",
			in: RangeParts{Years: ptr(0), Months: ptr(0), Days: ptr(0), Hours: ptr(0),
				Minutes: ptr(0), Seconds: ptr(0), Nsec: ptr(0)},
			want: "0ns",
		},
		{
			name: "zero components are left out",
			in:   RangeParts{Years: ptr(1), Months: ptr(0), Days: ptr(14)},
			want: "1y 14d",
		},
		{
			name: "months and minutes are told apart",
			in:   RangeParts{Months: ptr(2), Minutes: ptr(3)},
			want: "2mo 3m",
		},
		{
			name: "the sign is written once",
			in:   RangeParts{Years: ptr(0), Months: ptr(-1), Days: ptr(-14)},
			want: "-1mo 14d",
		},
		{
			name: "every unit at once",
			in: RangeParts{Years: ptr(1), Months: ptr(2), Days: ptr(3), Hours: ptr(4),
				Minutes: ptr(5), Seconds: ptr(6), Nsec: ptr(7)},
			want: "1y 2mo 3d 4h 5m 6s 7ns",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.String(); got != tc.want {
				t.Errorf("String() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestRangePartsReapply is the property that justifies fixing the order of the
// decomposition rather than leaving it to the caller as the Add operations do:
// applied coarsest first, the components carry the start onto the end.
func TestRangePartsReapply(t *testing.T) {
	den := mustZone(t, "America/Denver")

	pairs := [][2][3]int{
		{{2026, 1, 1}, {2026, 2, 15}},
		{{2026, 1, 31}, {2026, 3, 1}},  // the clamping case
		{{2028, 2, 29}, {2029, 2, 28}}, // the leap-day case
		{{2026, 12, 31}, {2027, 1, 1}},
		{{2026, 3, 15}, {2026, 3, 1}}, // backwards
	}

	for _, p := range pairs {
		start, err := Day(p[0][0], Month(p[0][1]), p[0][2], den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		end, err := Day(p[1][0], Month(p[1][1]), p[1][2], den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}

		parts, err := NewRange(start, end).Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}

		cur := start
		for _, step := range []struct {
			n  *int
			by func(DateTime, int) (DateTime, error)
		}{
			{parts.Years, DateTime.AddYears},
			{parts.Months, DateTime.AddMonths},
			{parts.Days, DateTime.AddDays},
		} {
			if step.n == nil {
				t.Fatalf("%s: a span of two dates should carry every date component", showParts(parts))
			}
			cur, err = step.by(cur, *step.n)
			if err != nil {
				t.Fatalf("reapplying %s to %s: %v", showParts(parts), start, err)
			}
		}
		if !cur.Equal(end) {
			t.Errorf("%s + %s = %s, want %s", start, showParts(parts), cur, end)
		}
	}
}

func TestRangeLengthRefusals(t *testing.T) {
	mtn := mustZone(t, "US/Mountain")
	syd := mustZone(t, "Australia/Sydney")

	dateIn := func(z Zone, d int) DateTime {
		t.Helper()
		out, err := Day(2026, January, d, z)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		return out
	}
	monthIn := func(z Zone, m Month) DateTime {
		t.Helper()
		out, err := YearMonth(2026, m, z)
		if err != nil {
			t.Fatalf("YearMonth: %v", err)
		}
		return out
	}
	bare, err := New(Parts{Year: ptr(2026), Month: ptr(1), Day: ptr(5)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	tests := []struct {
		name string
		r    Range
		want string
		unit func(Range) (int, error)
	}{
		{
			name: "a span with only a start",
			r:    NewRange(dateIn(mtn, 1), Unknown()),
			want: "only a start",
			unit: Range.Days,
		},
		{
			name: "one end placed and the other not",
			r:    NewRange(dateIn(mtn, 1), bare),
			want: "one end names a zone",
			unit: Range.Days,
		},
		{
			// The conversion needs a time of day, and which moment of a day
			// stands for it decides what date it is elsewhere.
			name: "two bare dates in different zones",
			r:    NewRange(dateIn(mtn, 1), dateIn(syd, 5)),
			want: "time of day",
			unit: Range.Days,
		},
		{
			name: "a unit finer than the ends carry",
			r:    NewRange(monthIn(mtn, January), monthIn(mtn, March)),
			want: "day",
			unit: Range.Days,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.unit(tc.r)
			if err == nil {
				t.Fatalf("succeeded with %d", got)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}

	// Parts runs the same normalization as the totals and has its own copy of the
	// refusal to get wrong.
	t.Run("Parts refuses what the accessors refuse", func(t *testing.T) {
		got, err := NewRange(dateIn(mtn, 1), Unknown()).Parts()
		if err == nil {
			t.Fatalf("Parts succeeded with %s on a span that has only a start", showParts(got))
		}
		if !strings.Contains(err.Error(), "only a start") {
			t.Errorf("error %q does not say the span has no end", err)
		}
	})

	t.Run("same zone needs no conversion, so bare dates measure", func(t *testing.T) {
		n, err := NewRange(dateIn(mtn, 1), dateIn(mtn, 15)).Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		if n != 14 {
			t.Errorf("Days() = %d, want 14", n)
		}
	})

	t.Run("neither end zoned needs no normalizing", func(t *testing.T) {
		other, err := New(Parts{Year: ptr(2026), Month: ptr(1), Day: ptr(19)})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		n, err := NewRange(bare, other).Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		if n != 14 {
			t.Errorf("Days() = %d, want 14", n)
		}
	})
}

// TestRangePartsFloors covers how far the decomposition descends when the ends
// carry less than a whole date. It stops at the finest component both hold, and
// says so by leaving the rest nil rather than by erroring: reporting what is
// known is what the rest of the package does with a partial value.
func TestRangePartsFloors(t *testing.T) {
	mk := func(p Parts) DateTime {
		t.Helper()
		out, err := New(p)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return out
	}

	t.Run("years alone", func(t *testing.T) {
		r := NewRange(mk(Parts{Year: ptr(2026)}), mk(Parts{Year: ptr(2029)}))
		parts, err := r.Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if want := "y=3"; showParts(parts) != want {
			t.Errorf("Parts() = %s, want %s", showParts(parts), want)
		}
	})

	t.Run("years and months", func(t *testing.T) {
		r := NewRange(
			mk(Parts{Year: ptr(2026), Month: ptr(1)}),
			mk(Parts{Year: ptr(2027), Month: ptr(3)}),
		)
		parts, err := r.Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		if want := "y=1 mo=2"; showParts(parts) != want {
			t.Errorf("Parts() = %s, want %s", showParts(parts), want)
		}
	})

	// A clock with no date on either side. The two share no component at all, so
	// there is no coarsest unit to start a decomposition from.
	t.Run("no shared components", func(t *testing.T) {
		r := NewRange(mk(Parts{Hour: ptr(14)}), mk(Parts{Hour: ptr(16)}))
		got, err := r.Parts()
		if err == nil {
			t.Fatalf("Parts succeeded with %s", showParts(got))
		}
		if !strings.Contains(err.Error(), "share no components") {
			t.Errorf("error %q does not say the ends share nothing", err)
		}
	})
}

// TestRangeLengthNamesTheValueAtFault checks that a refusal names the value it is
// about rather than describing it, the two ends being far apart in a caller's
// code and often built somewhere else again.
func TestRangeLengthNamesTheValueAtFault(t *testing.T) {
	den := mustZone(t, "America/Denver")

	full, err := Wall(2026, January, 1, 12, 0, 0, 0, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	bare, err := Day(2026, January, 15, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}

	// Whichever end is short of an instant, the error names that value rather than
	// its position, so a caller can see which of the two to look at.
	for _, r := range []Range{NewRange(full, bare), NewRange(bare, full)} {
		got, err := r.Elapsed()
		if err == nil {
			t.Fatalf("Elapsed = %s with a bare date in the span", got)
		}
		if !strings.Contains(err.Error(), bare.String()) {
			t.Errorf("error %q does not name %s, the value that is not an instant", err, bare)
		}
	}

	// Ends that know different amounts have no single length: from 12:00 on the
	// 1st to some time on the 15th is thirteen days or fourteen, and which one
	// depends on a component the second value does not carry. Reading it as
	// midnight would answer by inventing one.
	if got, err := NewRange(full, bare).Parts(); err == nil {
		t.Errorf("Parts = %s on ends known to different precision", showParts(got))
	} else {
		for _, want := range []string{"nanosecond precision", "day precision", full.String(), bare.String()} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err, want)
			}
		}
	}
	if got, err := NewRange(full, bare).Days(); err == nil {
		t.Errorf("Days = %d on ends known to different precision", got)
	}

	// The one case with no precision to name: both reach the hour, but one has no
	// month, so neither is simply finer than the other. Only a gap does that, since
	// components running unbroken from the year always leave one value the finer.
	gapped, err := New(Parts{Year: ptr(2026), Day: ptr(15), Hour: ptr(10), Zone: den})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	whole, err := New(Parts{Year: ptr(2026), Month: ptr(3), Day: ptr(15), Hour: ptr(10), Zone: den})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got, err := NewRange(gapped, whole).Days(); err == nil {
		t.Errorf("Days = %d across a gap", got)
	} else {
		// The month, not the minute: what is unset below everything known is only
		// where the value stops, and is not what makes this undecidable.
		if want := "start is missing month"; !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	if _, err := NewRange(whole, gapped).Days(); err == nil {
		t.Error("Days succeeded across a gap at the end")
	} else if !strings.Contains(err.Error(), "end is missing month") {
		t.Errorf("error %q does not name the end as the gapped one", err)
	}

	// Narrowing the finer end says which reading was meant, and then it measures.
	asDate := full.Only(FieldsDate | FieldZone)
	if _, err := NewRange(asDate, bare).Days(); err != nil {
		t.Errorf("Days refused two dates: %v", err)
	}

	// Ends that agree on precision but are both too coarse for the unit asked for
	// name the value and the component, rather than saying "too coarse".
	month, err := YearMonth(2026, March, den)
	if err != nil {
		t.Fatalf("YearMonth: %v", err)
	}
	other, err := YearMonth(2026, June, den)
	if err != nil {
		t.Fatalf("YearMonth: %v", err)
	}
	if got, err := NewRange(month, other).Days(); err == nil {
		t.Errorf("Days = %d on two months, neither of which carries a day", got)
	} else {
		for _, want := range []string{"2026-03 America/Denver", "no day"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err, want)
			}
		}
	}

	// And Elapsed refuses a span with no end at all, which it checks before it
	// looks at either end's components.
	if _, err := NewRange(full, Unknown()).Elapsed(); err == nil {
		t.Error("Elapsed succeeded on a span with only a start")
	} else if !strings.Contains(err.Error(), "only a start") {
		t.Errorf("error %q does not say the span has no end", err)
	}
}

// TestRangeLengthRefusalsReachEveryUnit walks every accessor through a refusal,
// each having its own error path to get wrong.
func TestRangeLengthRefusalsReachEveryUnit(t *testing.T) {
	den := mustZone(t, "America/Denver")

	clockOnly, err := New(Parts{Hour: ptr(14)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	otherClock, err := New(Parts{Hour: ptr(16)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	dateOnly, err := Day(2026, January, 1, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	laterDate, err := Day(2026, March, 1, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}

	// A clock with no date cannot answer any calendar unit, and cannot be placed
	// well enough to say how much time passed.
	noDate := NewRange(clockOnly, otherClock)
	noClock := NewRange(dateOnly, laterDate)

	for _, tc := range []struct {
		name string
		call func() (int, error)
	}{
		{"Years", noDate.Years},
		{"Months", noDate.Months},
		{"Days", noDate.Days},
	} {
		if got, err := tc.call(); err == nil {
			t.Errorf("%s succeeded with %d", tc.name, got)
		}
	}

	if got, err := noDate.Parts(); err == nil {
		t.Errorf("Parts succeeded with %s on values carrying no date", showParts(got))
	}
	if got, err := noClock.Elapsed(); err == nil {
		t.Errorf("Elapsed succeeded with %s on values that are not instants", got)
	}
}

// TestRangeMonthsBackwards covers the half of the whole-unit adjustment that a
// forwards span never reaches: running backwards, a month is whole only once the
// day of the month has come round again in the other direction.
func TestRangeMonthsBackwards(t *testing.T) {
	den := mustZone(t, "America/Denver")

	from, err := Day(2026, March, 10, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}

	for _, tc := range []struct {
		day  int
		want int
	}{
		// Back to the 15th: two calendar months are crossed, but the second is
		// incomplete, the 15th being later in the month than the 10th.
		{15, -1},
		// Back to the 10th: both are whole.
		{10, -2},
		// Back to the 5th: both whole, and part of a third.
		{5, -2},
	} {
		to, err := Day(2026, January, tc.day, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		got, err := NewRange(from, to).Months()
		if err != nil {
			t.Fatalf("Months: %v", err)
		}
		if got != tc.want {
			t.Errorf("March 10 back to January %d = %d months, want %d", tc.day, got, tc.want)
		}
	}
}

// TestRangeNanosecondsExceedsInt64 covers why the exact total is a big.Int: the
// representable range holds more nanoseconds than an int64 can, so an int64
// return would have had to error on a span this library can express.
func TestRangeNanosecondsExceedsInt64(t *testing.T) {
	utc := mustZone(t, "UTC")

	start, err := Wall(0, January, 1, 0, 0, 0, 0, utc)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	end, err := Wall(9999, December, 31, 0, 0, 0, 0, utc)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}

	widest, err := NewRange(start, end).Elapsed()
	if err != nil {
		t.Fatalf("Elapsed: %v", err)
	}

	if ns := widest.Nanoseconds(); ns.IsInt64() {
		t.Errorf("Nanoseconds() = %s, which fits an int64; the widest span was "+
			"supposed to exceed it", ns)
	}

	// Every coarser accessor still fits an int64, which is why only that one is
	// wide. Microseconds is the tightest of them at about 3.15e17.
	micros, rem := widest.Microseconds()
	if micros <= 0 || rem != 0 {
		t.Errorf("Microseconds() = (%d, %d), want a positive whole count and no remainder",
			micros, rem)
	}
	if hours, rem := widest.Hours(); hours <= 0 || rem != 0 {
		t.Errorf("Hours() = (%d, %d), want a positive whole count and no remainder", hours, rem)
	}
}
