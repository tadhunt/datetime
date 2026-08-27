package datetime

import (
	"slices"
	"strings"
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

	if m, ok := b.Month(); !ok || m != October {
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
	if m, _ := bookedAt.Month(); m != May {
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

// biweeklyPeriod returns the fortnight containing d, given an anchor known to
// start one. It is the motivating use of Days and AddDays together, sketched here
// so that the pieces are shown to compose.
//
// The division has to floor rather than truncate. Go's / rounds toward zero, so a
// date one day before the anchor would give period 0 and place it in the anchor's
// own fortnight instead of the one before.
func biweeklyPeriod(anchor, d DateTime) (Range, error) {
	days, err := NewRange(anchor, d).Days()
	if err != nil {
		return Range{}, err
	}
	periods := days / 14
	if days%14 != 0 && days < 0 {
		periods-- // floor, so that a date before the anchor goes to the earlier fortnight
	}
	start, err := anchor.AddDays(periods * 14)
	if err != nil {
		return Range{}, err
	}
	end, err := start.AddDays(13)
	if err != nil {
		return Range{}, err
	}
	return NewRange(start, end), nil
}

func TestBiweeklyPeriodComposes(t *testing.T) {
	den := mustZone(t, "America/Denver")

	day := func(y int, m Month, d int) DateTime {
		t.Helper()
		out, err := Day(y, m, d, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		return out
	}

	anchor := day(2026, February, 9)

	for _, tc := range []struct {
		name  string
		d     DateTime
		start string
		end   string
	}{
		{"the anchor itself", anchor, "2026-02-09", "2026-02-22"},
		{"the last day of its fortnight", day(2026, February, 22), "2026-02-09", "2026-02-22"},
		{"the first day of the next", day(2026, February, 23), "2026-02-23", "2026-03-08"},
		{"well after", day(2026, June, 1), "2026-06-01", "2026-06-14"},
		// Before the anchor is where truncating division would put the date in the
		// wrong fortnight.
		{"the day before the anchor", day(2026, February, 8), "2026-01-26", "2026-02-08"},
		{"a fortnight before", day(2026, January, 26), "2026-01-26", "2026-02-08"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := biweeklyPeriod(anchor, tc.d)
			if err != nil {
				t.Fatalf("biweeklyPeriod: %v", err)
			}
			gotStart := r.Start().String()
			gotEnd := r.End().String()
			if gotStart != tc.start+" America/Denver" || gotEnd != tc.end+" America/Denver" {
				t.Errorf("period = %s .. %s, want %s .. %s", gotStart, gotEnd, tc.start, tc.end)
			}
			// Every period is a fortnight, inclusive of both ends.
			if n, err := r.Days(); err != nil || n != 13 {
				t.Errorf("Days() = %d (%v), want 13 between the ends of a fortnight", n, err)
			}
		})
	}

	// The settings from the running system: the anchor as configured, against a
	// date in it.
	t.Run("the configured anchor", func(t *testing.T) {
		mtn := mustZone(t, "US/Mountain")

		configured, err := Day(2026, February, 8, mtn)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		target, err := Day(2026, August, 27, mtn)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}

		r, err := biweeklyPeriod(configured, target)
		if err != nil {
			t.Fatalf("biweeklyPeriod: %v", err)
		}

		elapsed, err := NewRange(configured, target).Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		t.Logf("%s is %d days after the anchor %s, period %d",
			target, elapsed, configured, elapsed/14)
		t.Logf("period: %s .. %s", r.Start(), r.End())

		if got, want := r.Start().String(), "2026-08-23 US/Mountain"; got != want {
			t.Errorf("start = %s, want %s", got, want)
		}
		if got, want := r.End().String(), "2026-09-05 US/Mountain"; got != want {
			t.Errorf("end = %s, want %s", got, want)
		}
	})

	// Which the settings can be checked against: a start-day setting means nothing
	// unless the anchor falls on it, and the anchor is what the arithmetic obeys.
	t.Run("the anchor's own weekday", func(t *testing.T) {
		for _, tc := range []struct {
			day  int
			want Weekday
		}{
			{8, Sunday},
			{9, Monday},
		} {
			anchor, err := Day(2026, February, tc.day, den)
			if err != nil {
				t.Fatalf("Day: %v", err)
			}
			got, ok := anchor.Weekday()
			if !ok {
				t.Fatalf("%s: Weekday reports the date unknown", anchor)
			}
			if got != tc.want {
				t.Errorf("%s is a %s, want %s", anchor, got, tc.want)
			}
		}
	})
}

// TestReadmeMeasuringExamples pins every number the README's "Measuring a span"
// section prints in a comment. They are the section's whole argument — that the
// answers differ and that none of them substitutes for another — so a change to
// any of them has to be deliberate.
func TestReadmeMeasuringExamples(t *testing.T) {
	den := mustZone(t, "America/Denver")

	days := func(r Range) int {
		t.Helper()
		n, err := r.Days()
		if err != nil {
			t.Fatalf("Days: %v", err)
		}
		return n
	}
	parts := func(r Range) string {
		t.Helper()
		p, err := r.Parts()
		if err != nil {
			t.Fatalf("Parts: %v", err)
		}
		return p.String()
	}
	elapsed := func(r Range) string {
		t.Helper()
		d, err := r.Elapsed()
		if err != nil {
			t.Fatalf("Elapsed: %v", err)
		}
		return d.String()
	}

	t.Run("the total and the decomposition differ", func(t *testing.T) {
		jan1, err := Day(2026, January, 1, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		feb15, err := Day(2026, February, 15, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		r := NewRange(jan1, feb15)

		if got := days(r); got != 45 {
			t.Errorf("Days() = %d, want 45", got)
		}
		if got := parts(r); got != "1mo 14d" {
			t.Errorf("Parts() = %q, want %q", got, "1mo 14d")
		}
	})

	t.Run("one instant written two ways has no length", func(t *testing.T) {
		here, err := Wall(2026, January, 1, 10, 0, 0, 0, mustZone(t, "US/Mountain"))
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		there, err := Wall(2026, January, 2, 4, 0, 0, 0, mustZone(t, "Australia/Sydney"))
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		r := NewRange(here, there)

		if got := parts(r); got != "0ns" {
			t.Errorf("Parts() = %q, want %q", got, "0ns")
		}
		if got := elapsed(r); got != "0s" {
			t.Errorf("Elapsed() = %q, want %q", got, "0s")
		}
	})

	t.Run("across a spring-forward", func(t *testing.T) {
		from, err := Wall(2025, March, 8, 3, 0, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		to, err := Wall(2025, March, 9, 3, 0, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		r := NewRange(from, to)

		if got := days(r); got != 1 {
			t.Errorf("Days() = %d, want 1", got)
		}
		if got := elapsed(r); got != "23h0m0s" {
			t.Errorf("Elapsed() = %q, want %q", got, "23h0m0s")
		}
	})

	t.Run("ends known to different precision, and the narrowing that fixes it", func(t *testing.T) {
		from, err := Parse("2026-01-01T23:00 America/Denver")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		to, err := Parse("2026-01-05 America/Denver")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}

		_, err = NewRange(from, to).Days()
		if err == nil {
			t.Fatal("Days succeeded on ends known to different precision")
		}
		for _, want := range []string{"minute precision", "day precision"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err, want)
			}
		}

		if got := days(NewRange(from.Only(FieldsDate|FieldZone), to)); got != 4 {
			t.Errorf("Days() after narrowing = %d, want 4", got)
		}
	})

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

		if got := parts(r); got != "1y" {
			t.Errorf("Parts() = %q, want %q", got, "1y")
		}
		if got := days(r); got != 365 {
			t.Errorf("Days() = %d, want 365", got)
		}
	})
}
