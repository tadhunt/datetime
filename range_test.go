package datetime

import (
	"strings"
	"testing"
	"time"
)

func TestRange(t *testing.T) {
	ny := mustZone(t, "America/New_York")

	start := mustNew(t, Parts{
		Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(0), Zone: ny,
	})
	end := mustNew(t, Parts{
		Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(15), Minute: ptr(30), Zone: ny,
	})

	t.Run("compact form factors out the shared date and zone", func(t *testing.T) {
		r := NewRange(start, end)
		if got, want := r.String(), "2026-08-28T14:00-15:30 America/New_York"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("a span with no end is just its start", func(t *testing.T) {
		r := NewRange(start, Unknown())
		if !r.Start().Equal(start) {
			t.Errorf("Start() = %s, want %s", r.Start(), start)
		}
		if !r.End().IsZero() {
			t.Errorf("End() should be zero for a single-time span")
		}
		if got, want := r.String(), start.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("ends on different dates are written in full", func(t *testing.T) {
		// A span crossing midnight: the end rolls to the next day, so the two
		// ends no longer share a date and nothing can be factored out.
		lateStart := mustNew(t, Parts{
			Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(23), Minute: ptr(0), Zone: ny,
		})
		nextDay := mustNew(t, Parts{
			Year: ptr(2026), Month: ptr(8), Day: ptr(29), Hour: ptr(1), Minute: ptr(0), Zone: ny,
		})
		r := NewRange(lateStart, nextDay)
		got := r.String()
		if !strings.Contains(got, " - ") {
			t.Errorf("String() = %q, want both ends written in full", got)
		}
		if !strings.Contains(got, "2026-08-29") {
			t.Errorf("String() = %q, want the end's own date to appear", got)
		}
	})

	t.Run("a day-unknown span still factors", func(t *testing.T) {
		// August TBD, 2026 | 2:00PM - 3:30PM: the day is unknown on both ends,
		// which is still shared context.
		s := mustNew(t, Parts{
			Year: ptr(2026), Month: ptr(8), Hour: ptr(14), Minute: ptr(0), Zone: ny,
		})
		e := mustNew(t, Parts{
			Year: ptr(2026), Month: ptr(8), Hour: ptr(15), Minute: ptr(30), Zone: ny,
		})
		if got, want := NewRange(s, e).String(), "2026-08T14:00-15:30 America/New_York"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("Equal compares both ends", func(t *testing.T) {
		if !NewRange(start, end).Equal(NewRange(start, end)) {
			t.Errorf("Equal() = false for identical ranges")
		}
		if NewRange(start, end).Equal(NewRange(start, Unknown())) {
			t.Errorf("Equal() = true for ranges differing in their end")
		}
	})

	t.Run("IsZero only when both ends are empty", func(t *testing.T) {
		if !NewRange(Unknown(), Unknown()).IsZero() {
			t.Errorf("IsZero() = false for an empty range")
		}
		if NewRange(start, Unknown()).IsZero() {
			t.Errorf("IsZero() = true for a range with a start")
		}
	})
}

func TestToExcel(t *testing.T) {
	den := mustZone(t, "America/Denver")

	tests := []struct {
		name  string
		parts Parts
		want  float64
	}{
		// Excel's own serials, which anchor the arithmetic.
		{"epoch day", Parts{Year: ptr(1900), Month: ptr(1), Day: ptr(1)}, 1},
		{"before the phantom leap day", Parts{Year: ptr(1900), Month: ptr(2), Day: ptr(28)}, 59},
		{"after the phantom leap day", Parts{Year: ptr(1900), Month: ptr(3), Day: ptr(1)}, 61},
		{"modern date", Parts{Year: ptr(2024), Month: ptr(1), Day: ptr(1)}, 45292},
		{"leap day", Parts{Year: ptr(2024), Month: ptr(2), Day: ptr(29)}, 45351},

		// A zone is irrelevant: the serial is a civil day count.
		{"zone does not shift the serial",
			Parts{Year: ptr(2024), Month: ptr(1), Day: ptr(1), Zone: den}, 45292},

		// A full clock contributes a fraction of a day.
		{"noon", Parts{
			Year: ptr(2024), Month: ptr(1), Day: ptr(1),
			Hour: ptr(12), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0),
		}, 45292.5},
		{"quarter past midnight", Parts{
			Year: ptr(2024), Month: ptr(1), Day: ptr(1),
			Hour: ptr(6), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0),
		}, 45292.25},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustNew(t, tc.parts)
			got, err := d.ToExcel()
			if err != nil {
				t.Fatalf("ToExcel: %v", err)
			}
			if got != tc.want {
				t.Errorf("ToExcel() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestToExcelRefusesWhatItCannotCompute(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("needs a whole date", func(t *testing.T) {
		d := mustNew(t, Parts{Year: ptr(2024), Month: ptr(1), Zone: den})
		_, err := d.ToExcel()
		if err == nil {
			t.Fatalf("ToExcel succeeded without a day")
		}
		if !strings.Contains(err.Error(), "day") {
			t.Errorf("error %q does not name the missing day", err)
		}
	})

	t.Run("refuses a partial clock", func(t *testing.T) {
		d := mustNew(t, Parts{
			Year: ptr(2024), Month: ptr(1), Day: ptr(1), Hour: ptr(12), Zone: den,
		})
		if _, err := d.ToExcel(); err == nil {
			t.Errorf("ToExcel succeeded with an hour but no minute")
		}
	})

	t.Run("refuses dates Excel cannot represent", func(t *testing.T) {
		d := mustNew(t, Parts{Year: ptr(1899), Month: ptr(12), Day: ptr(31)})
		if _, err := d.ToExcel(); err == nil {
			t.Errorf("ToExcel succeeded for a date before 1900")
		}
	})
}

// TestToExcelIsZoneIndependent covers the bug in the previous implementation,
// which subtracted a UTC epoch from a zoned instant and so returned a fractional
// serial for a bare date west of UTC.
func TestToExcelIsZoneIndependent(t *testing.T) {
	zones := []string{"America/Denver", "Australia/Sydney", "Asia/Kathmandu", "UTC"}
	var first float64
	for i, name := range zones {
		z := mustZone(t, name)
		d, err := Day(2024, time.January, 1, z)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		got, err := d.ToExcel()
		if err != nil {
			t.Fatalf("ToExcel: %v", err)
		}
		if got != float64(int64(got)) {
			t.Errorf("%s: ToExcel() = %v, want a whole number for a date with no time", name, got)
		}
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Errorf("%s: ToExcel() = %v, want %v — the zone must not change a civil day count",
				name, got, first)
		}
	}
}

// TestDaysFromCivil checks the calendar arithmetic against known day counts,
// including a leap year, a century that is not a leap year, and one that is.
func TestDaysFromCivil(t *testing.T) {
	base := daysFromCivil(1970, 1, 1)
	tests := []struct {
		y, m, d int
		want    int // days after 1970-01-01
	}{
		{1970, 1, 1, 0},
		{1970, 1, 2, 1},
		{1971, 1, 1, 365},
		{1972, 3, 1, 790},   // 1972 is a leap year
		{2000, 3, 1, 11017}, // 2000 is a leap year
		{1900, 1, 1, -25567},
		{2024, 1, 1, 19723},
	}
	for _, tc := range tests {
		if got := daysFromCivil(tc.y, tc.m, tc.d) - base; got != tc.want {
			t.Errorf("daysFromCivil(%d-%02d-%02d) - epoch = %d, want %d",
				tc.y, tc.m, tc.d, got, tc.want)
		}
	}

	// And it must agree with the standard library across a long span.
	for y := 1800; y <= 2200; y += 7 {
		for _, m := range []int{1, 2, 3, 6, 12} {
			ref := time.Date(y, time.Month(m), 15, 0, 0, 0, 0, time.UTC)
			want := int(ref.Sub(time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
			if got := daysFromCivil(y, m, 15) - base; got != want {
				t.Fatalf("daysFromCivil(%d-%02d-15) = %d, want %d", y, m, got, want)
			}
		}
	}
}
