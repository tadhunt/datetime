package datetime

import (
	"strings"
	"testing"
	"time"
)

// TestAccessorsReportEveryComponent walks all eight accessors on a fully
// populated value and on an empty one. Each returns (value, ok) and the ok is
// the presence check, which is why reading a component never involves Fields.
func TestAccessorsReportEveryComponent(t *testing.T) {
	den := mustZone(t, "America/Denver")
	full, err := Wall(2026, time.August, 28, 14, 30, 45, 123456789, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}

	if y, ok := full.Year(); !ok || y != 2026 {
		t.Errorf("Year() = %d, %v; want 2026, true", y, ok)
	}
	if m, ok := full.Month(); !ok || m != time.August {
		t.Errorf("Month() = %v, %v; want August, true", m, ok)
	}
	if d, ok := full.Day(); !ok || d != 28 {
		t.Errorf("Day() = %d, %v; want 28, true", d, ok)
	}
	if hh, ok := full.Hour(); !ok || hh != 14 {
		t.Errorf("Hour() = %d, %v; want 14, true", hh, ok)
	}
	if mm, ok := full.Minute(); !ok || mm != 30 {
		t.Errorf("Minute() = %d, %v; want 30, true", mm, ok)
	}
	if ss, ok := full.Second(); !ok || ss != 45 {
		t.Errorf("Second() = %d, %v; want 45, true", ss, ok)
	}
	if ns, ok := full.Nanosecond(); !ok || ns != 123456789 {
		t.Errorf("Nanosecond() = %d, %v; want 123456789, true", ns, ok)
	}
	if z, ok := full.Zone(); !ok || z.Name() != "America/Denver" {
		t.Errorf("Zone() = %v, %v; want America/Denver, true", z, ok)
	}

	var empty DateTime
	for name, get := range map[string]func() (int, bool){
		"Year":       empty.Year,
		"Day":        empty.Day,
		"Hour":       empty.Hour,
		"Minute":     empty.Minute,
		"Second":     empty.Second,
		"Nanosecond": empty.Nanosecond,
	} {
		if v, ok := get(); ok || v != 0 {
			t.Errorf("%s() on empty = %d, %v; want 0, false", name, v, ok)
		}
	}
	if _, ok := empty.Month(); ok {
		t.Errorf("Month() on empty reported known")
	}
	if _, ok := empty.Zone(); ok {
		t.Errorf("Zone() on empty reported known")
	}
}

func TestDateTimeHasAndMissing(t *testing.T) {
	den := mustZone(t, "America/Denver")
	d, err := Day(2026, time.August, 28, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}

	// Has is all-of, not any-of.
	if !d.Has(FieldsDate) {
		t.Errorf("Has(FieldsDate) = false for a full date")
	}
	if !d.Has(FieldYear | FieldZone) {
		t.Errorf("Has(FieldYear|FieldZone) = false")
	}
	if d.Has(FieldsDate | FieldHour) {
		t.Errorf("Has reported true for a set including the absent hour")
	}
	if d.Has(FieldsAll) {
		t.Errorf("Has(FieldsAll) = true for a date with no clock")
	}

	if got, want := d.Missing(FieldsAll), FieldsClock; got != want {
		t.Errorf("Missing(FieldsAll) = %v, want %v", got, want)
	}
	if got := d.Missing(FieldsDate); got != 0 {
		t.Errorf("Missing(FieldsDate) = %v, want none", got)
	}
}

func TestFieldsSetOperations(t *testing.T) {
	t.Run("Has is all-of", func(t *testing.T) {
		s := FieldYear | FieldMonth
		if !s.Has(FieldYear) {
			t.Errorf("Has(FieldYear) = false")
		}
		if !s.Has(FieldYear | FieldMonth) {
			t.Errorf("Has of the whole set = false")
		}
		if s.Has(FieldYear | FieldDay) {
			t.Errorf("Has reported true when only part of the set is present")
		}
		if !Fields(0).Has(0) {
			t.Errorf("the empty set should contain the empty set")
		}
	})

	t.Run("Missing subtracts", func(t *testing.T) {
		s := FieldYear | FieldMonth
		if got, want := s.Missing(FieldsDate), FieldDay; got != want {
			t.Errorf("Missing(FieldsDate) = %v, want %v", got, want)
		}
		if got := s.Missing(FieldYear); got != 0 {
			t.Errorf("Missing(FieldYear) = %v, want none", got)
		}
	})

	t.Run("String names the members coarsest first", func(t *testing.T) {
		if got, want := Fields(0).String(), "none"; got != want {
			t.Errorf("empty String() = %q, want %q", got, want)
		}
		// Order matters: errors read better coarsest-first, and it matches the
		// order comparisons walk.
		if got, want := FieldsAll.String(),
			"year, month, day, hour, minute, second, nanosecond, zone"; got != want {
			t.Errorf("FieldsAll.String() = %q, want %q", got, want)
		}
		if got, want := (FieldZone | FieldYear).String(), "year, zone"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})
}

func TestZoneString(t *testing.T) {
	if got, want := mustZone(t, "America/Denver").String(), "America/Denver"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	var z Zone
	if got, want := z.String(), "TBD"; got != want {
		t.Errorf("zero Zone String() = %q, want %q", got, want)
	}
}

// TestConvertRejectsUnknownDestination covers the branch where the caller passes
// a zero Zone as the destination, which is distinct from the value's own zone
// being unknown.
func TestConvertRejectsUnknownDestination(t *testing.T) {
	den := mustZone(t, "America/Denver")
	var nowhere Zone

	dated, err := Day(2026, time.August, 28, den)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	if _, err := dated.InAt(nowhere, TimeOfDay{Hour: 9}); err == nil {
		t.Errorf("InAt succeeded with an unknown destination zone")
	}

	timed, err := Wall(2026, time.August, 28, 14, 0, 0, 0, den)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	if _, err := timed.In(nowhere); err == nil {
		t.Errorf("In succeeded with an unknown destination zone")
	}
}

// TestConvertNamesMissingFields checks that a value too sparse to convert says
// which components it lacks, since that is what a caller branches on.
func TestConvertNamesMissingFields(t *testing.T) {
	den := mustZone(t, "America/Denver")
	syd := mustZone(t, "Australia/Sydney")

	noZone, err := New(Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = noZone.InAt(syd, TimeOfDay{Hour: 9})
	if err == nil {
		t.Fatalf("InAt succeeded without a source zone")
	}
	if !strings.Contains(err.Error(), "zone") {
		t.Errorf("error %q does not name the missing zone", err)
	}

	noDay, err := YearMonth(2026, time.August, den)
	if err != nil {
		t.Fatalf("YearMonth: %v", err)
	}
	_, err = noDay.InAt(syd, TimeOfDay{Hour: 9})
	if err == nil {
		t.Fatalf("InAt succeeded without a day")
	}
	if !strings.Contains(err.Error(), "day") {
		t.Errorf("error %q does not name the missing day", err)
	}
}

// TestDaysInMonth exercises the month-length table directly, including the
// 30-day months and the leap-year rules, since validate only reaches some of
// them through inputs that happen to be invalid for other reasons.
func TestDaysInMonth(t *testing.T) {
	tests := []struct {
		m         time.Month
		y         int
		yearKnown bool
		want      int
	}{
		{time.January, 2025, true, 31},
		{time.February, 2025, true, 28},
		{time.February, 2024, true, 29},
		{time.February, 1900, true, 28}, // divisible by 100, not 400
		{time.February, 2000, true, 29}, // divisible by 400
		{time.February, 0, false, 29},   // year unknown: 29 cannot be ruled out
		{time.March, 2025, true, 31},
		{time.April, 2025, true, 30},
		{time.June, 2025, true, 30},
		{time.September, 2025, true, 30},
		{time.November, 2025, true, 30},
		{time.December, 2025, true, 31},
	}
	for _, tc := range tests {
		if got := daysInMonth(tc.m, tc.y, tc.yearKnown); got != tc.want {
			t.Errorf("daysInMonth(%v, %d, %v) = %d, want %d",
				tc.m, tc.y, tc.yearKnown, got, tc.want)
		}
	}
}
