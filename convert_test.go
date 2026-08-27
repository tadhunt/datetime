package datetime

import (
	"strings"
	"testing"
)

func TestStringCanonicalForms(t *testing.T) {
	den := mustZone(t, "America/Denver")

	tests := []struct {
		name  string
		parts Parts
		want  string
	}{
		{"full date", Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28)}, "2026-08-28"},
		{"year and month", Parts{Year: ptr(2026), Month: ptr(8)}, "2026-08"},
		{"year only", Parts{Year: ptr(2026)}, "2026"},
		{"month gap", Parts{Year: ptr(2026), Day: ptr(28)}, "2026-XX-28"},
		{"no year", Parts{Month: ptr(8), Day: ptr(28)}, "XXXX-08-28"},
		{"day only", Parts{Day: ptr(28)}, "XXXX-XX-28"},
		{"month only", Parts{Month: ptr(8)}, "XXXX-08"},

		{"date and clock", Parts{
			Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(0),
		}, "2026-08-28T14:00"},
		{"clock only", Parts{Hour: ptr(14), Minute: ptr(0)}, "T14:00"},
		{"hour only", Parts{Hour: ptr(14)}, "T14"},
		{"minute gap", Parts{Hour: ptr(14), Second: ptr(45)}, "T14:XX:45"},
		{"seconds", Parts{Hour: ptr(14), Minute: ptr(30), Second: ptr(45)}, "T14:30:45"},
		{"nanoseconds", Parts{
			Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(123456789),
		}, "T14:30:45.123456789"},
		{"nanoseconds trailing zeros", Parts{
			Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(100000000),
		}, "T14:30:45.1"},
		{"nanoseconds known zero", Parts{
			Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(0),
		}, "T14:30:45.0"},

		{"nothing", Parts{}, "TBD"},
		{"zone only", Parts{Zone: den}, "TBD America/Denver"},
		{"date and zone", Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Zone: den},
			"2026-08-28 America/Denver"},
		{"clock and zone", Parts{Hour: ptr(14), Minute: ptr(0), Zone: den},
			"T14:00 America/Denver"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, err := New(tc.parts)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if got := d.String(); got != tc.want {
				t.Errorf("String() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIn(t *testing.T) {
	syd := mustZone(t, "Australia/Sydney")
	den := mustZone(t, "America/Denver")
	ktm := mustZone(t, "Asia/Kathmandu")

	t.Run("converts and keeps the same fields", func(t *testing.T) {
		d, err := Wall(2025, April, 23, 23, 0, 0, 0, syd)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		got, err := d.In(den)
		if err != nil {
			t.Fatalf("In: %v", err)
		}
		if got.Fields() != d.Fields() {
			t.Errorf("Fields changed: %v -> %v", d.Fields(), got.Fields())
		}
		// 2025-04-23 23:00 +10:00 is 2025-04-23 07:00 in Denver.
		if want := "2025-04-23T07:00:00.0 America/Denver"; got.String() != want {
			t.Errorf("In() = %q, want %q", got.String(), want)
		}
	})

	t.Run("refuses a date with no time of day", func(t *testing.T) {
		d, err := Day(2025, April, 23, syd)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		_, err = d.In(den)
		if err == nil {
			t.Fatalf("In succeeded for a date with no time of day")
		}
		if !strings.Contains(err.Error(), "no time of day") {
			t.Errorf("error %q does not say what the value is missing", err)
		}
	})

	t.Run("refuses a clock with a gap", func(t *testing.T) {
		d, err := New(Parts{
			Year: ptr(2025), Month: ptr(4), Day: ptr(23),
			Hour: ptr(9), Second: ptr(30), Zone: syd,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, err := d.In(den); err == nil {
			t.Errorf("In succeeded for a clock with a gap")
		}
	})

	t.Run("refuses an offset finer than the value", func(t *testing.T) {
		// Sydney +10:00 to Kathmandu +05:45 lands on :45, which an
		// hour-precision value cannot express.
		d, err := New(Parts{
			Year: ptr(2025), Month: ptr(4), Day: ptr(23), Hour: ptr(9), Zone: syd,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, err := d.In(ktm); err == nil {
			t.Errorf("In succeeded converting hour precision into a :45 offset zone")
		}

		// With the minute known it converts.
		d2, err := New(Parts{
			Year: ptr(2025), Month: ptr(4), Day: ptr(23),
			Hour: ptr(9), Minute: ptr(0), Zone: syd,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		got, err := d2.In(ktm)
		if err != nil {
			t.Fatalf("In: %v", err)
		}
		if got.Fields() != d2.Fields() {
			t.Errorf("Fields changed: %v -> %v", d2.Fields(), got.Fields())
		}
		if want := "2025-04-23T04:45 Asia/Kathmandu"; got.String() != want {
			t.Errorf("In() = %q, want %q", got.String(), want)
		}
	})

	t.Run("same zone is a no-op", func(t *testing.T) {
		d, err := Day(2025, April, 23, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		// Even a date with no time converts to its own zone, and a separately
		// loaded Zone with the same name counts as the same zone.
		again := mustZone(t, "America/Denver")
		got, err := d.InAt(again, TimeOfDay{})
		if err != nil {
			t.Fatalf("InAt to the same zone: %v", err)
		}
		if !got.Equal(d) {
			t.Errorf("converting to the same zone changed the value")
		}
	})

	t.Run("a different spelling of the same zone is not the same zone", func(t *testing.T) {
		d, err := Day(2025, April, 23, mustZone(t, "US/Mountain"))
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		if _, err := d.In(den); err == nil {
			t.Errorf("In succeeded from US/Mountain to America/Denver for a bare date; " +
				"names are the identity and these differ")
		}
	})
}

func TestInAt(t *testing.T) {
	syd := mustZone(t, "Australia/Sydney")
	mtn := mustZone(t, "America/Denver")

	t.Run("the anchor decides the day", func(t *testing.T) {
		d, err := Day(2025, May, 1, syd)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		// Sydney is 16 hours ahead of Mountain on this date, so an early anchor
		// lands on the previous Mountain day and a late one does not. This is
		// the case that moves a booking into a different commission period.
		early, err := d.InAt(mtn, TimeOfDay{Hour: 9})
		if err != nil {
			t.Fatalf("InAt: %v", err)
		}
		late, err := d.InAt(mtn, TimeOfDay{Hour: 17})
		if err != nil {
			t.Fatalf("InAt: %v", err)
		}
		if got, want := early.String(), "2025-04-30 America/Denver"; got != want {
			t.Errorf("anchor 09:00 gave %q, want %q", got, want)
		}
		if got, want := late.String(), "2025-05-01 America/Denver"; got != want {
			t.Errorf("anchor 17:00 gave %q, want %q", got, want)
		}
		if em, _ := early.Month(); em != April {
			t.Errorf("early anchor should land in April, got %v", em)
		}
	})

	t.Run("the anchor never appears in the result", func(t *testing.T) {
		d, err := Day(2025, May, 1, syd)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		got, err := d.InAt(mtn, TimeOfDay{Hour: 9, Minute: 30})
		if err != nil {
			t.Fatalf("InAt: %v", err)
		}
		if got.Fields() != d.Fields() {
			t.Errorf("Fields changed: %v -> %v", d.Fields(), got.Fields())
		}
		if _, ok := got.Hour(); ok {
			t.Errorf("the assumed time of day leaked into the result")
		}
	})

	t.Run("refuses a value that already has a time", func(t *testing.T) {
		d, err := Wall(2025, May, 1, 9, 0, 0, 0, syd)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		_, err = d.InAt(mtn, TimeOfDay{Hour: 9})
		if err == nil {
			t.Fatalf("InAt succeeded for a value that already has a time")
		}
		if !strings.Contains(err.Error(), "already has a time of day") {
			t.Errorf("error %q does not point at In", err)
		}
	})

	t.Run("refuses an anchor that does not exist", func(t *testing.T) {
		den := mustZone(t, "America/Denver")
		syd2 := mustZone(t, "Australia/Sydney")
		// 2025-03-09 02:30 does not exist in Denver.
		d, err := Day(2025, March, 9, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		_, err = d.InAt(syd2, TimeOfDay{Hour: 2, Minute: 30})
		if err == nil {
			t.Fatalf("InAt accepted an anchor in the spring-forward gap")
		}
		if !strings.Contains(err.Error(), "does not exist") {
			t.Errorf("error %q does not say the anchor does not exist", err)
		}
	})

	t.Run("refuses a month-precision value", func(t *testing.T) {
		d, err := YearMonth(2025, October, syd)
		if err != nil {
			t.Fatalf("YearMonth: %v", err)
		}
		if _, err := d.InAt(mtn, TimeOfDay{Hour: 9}); err == nil {
			t.Errorf("InAt succeeded for a value with no day")
		}
	})
}

// TestInRefusesAndShortCircuits covers the guards In runs before it converts
// anything, and the one case where it converts nothing.
func TestInRefusesAndShortCircuits(t *testing.T) {
	den := mustZone(t, "America/Denver")
	syd := mustZone(t, "Australia/Sydney")

	t.Run("names what it needs and does not have", func(t *testing.T) {
		// A whole clock, but no date and no zone to convert from.
		clock, err := New(Parts{Hour: ptr(14), Minute: ptr(30)})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = clock.In(syd)
		if err == nil {
			t.Fatal("In succeeded on a value with no date and no zone")
		}
		for _, want := range []string{"year", "zone"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not name the missing %s", err, want)
			}
		}
	})

	t.Run("converting to the zone it is already in changes nothing", func(t *testing.T) {
		d, err := Wall(2026, August, 28, 14, 0, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		got, err := d.In(den)
		if err != nil {
			t.Fatalf("In: %v", err)
		}
		if !got.Equal(d) {
			t.Errorf("In(same zone) = %s, want %s unchanged", got, d)
		}
	})

	// Identity is the name, so two spellings of one tzdata zone are not the same
	// zone and the short circuit does not apply to them.
	t.Run("a linked spelling is not the same zone", func(t *testing.T) {
		mtn := mustZone(t, "US/Mountain")
		d, err := Wall(2026, August, 28, 14, 0, 0, 0, den)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		got, err := d.In(mtn)
		if err != nil {
			t.Fatalf("In: %v", err)
		}
		if z, _ := got.Zone(); z.Name() != "US/Mountain" {
			t.Errorf("Zone() = %s, want the spelling that was asked for", z)
		}
	})
}

// TestConvertOffTheEndOfTheRange covers the one way a conversion can leave what
// the type holds. Both paths build their result from a real instant, so every
// component is a real one; the year is the only field that can land outside its
// slot, and only at the very end of the range going far enough east.
//
// It is a narrow case, but it is the difference between an error and a value
// whose String is five digits wide and does not parse back.
func TestConvertOffTheEndOfTheRange(t *testing.T) {
	utc := mustZone(t, "UTC")
	// Kiritimati is +14, the furthest zone ahead of UTC.
	line := mustZone(t, "Pacific/Kiritimati")

	t.Run("In", func(t *testing.T) {
		last, err := Wall(9999, December, 31, 23, 0, 0, 0, utc)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		got, err := last.In(line)
		if err == nil {
			t.Fatalf("In produced %s, which is past the end of the year slot", got)
		}
		if !strings.Contains(err.Error(), "year") {
			t.Errorf("error %q does not name the year", err)
		}
	})

	t.Run("InAt", func(t *testing.T) {
		last, err := Day(9999, December, 31, utc)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		got, err := last.InAt(line, TimeOfDay{Hour: 23})
		if err == nil {
			t.Fatalf("InAt produced %s, which is past the end of the year slot", got)
		}
		if !strings.Contains(err.Error(), "year") {
			t.Errorf("error %q does not name the year", err)
		}
	})

	t.Run("a conversion that stays inside the range still works", func(t *testing.T) {
		d, err := Wall(9999, December, 31, 1, 0, 0, 0, utc)
		if err != nil {
			t.Fatalf("Wall: %v", err)
		}
		if _, err := d.In(line); err != nil {
			t.Errorf("In errored on a conversion that stays in range: %v", err)
		}
	})
}
