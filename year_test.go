package datetime

import (
	"strings"
	"testing"
)

// TestYearIsBoundedByItsSlot covers the range the canonical form can express.
//
// The year slot is four digits wide, and its unknown marker is four Xs. A wider
// year would render wider than the slot — %04d is a minimum, not a maximum — and
// would not parse back, so New refuses it rather than producing a value String
// cannot write.
func TestYearIsBoundedByItsSlot(t *testing.T) {
	for _, tc := range []struct {
		year int
		text string
	}{
		{0, "0000"},
		{1, "0001"},
		{999, "0999"},
		{2026, "2026"},
		{9999, "9999"},
	} {
		d, err := New(Parts{Year: Ptr(tc.year)})
		if err != nil {
			t.Fatalf("New(year %d): %v", tc.year, err)
		}
		if got := d.String(); got != tc.text {
			t.Errorf("year %d: String() = %q, want %q", tc.year, got, tc.text)
		}
		back, err := Parse(tc.text)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.text, err)
		}
		if !back.Equal(d) {
			t.Errorf("year %d did not round trip through %q", tc.year, tc.text)
		}
	}

	for _, year := range []int{-1, -2026, 10000, 123456} {
		_, err := New(Parts{Year: Ptr(year)})
		if err == nil {
			t.Errorf("New(year %d) succeeded; the slot is four digits wide", year)
			continue
		}
		if !strings.Contains(err.Error(), "out of range") {
			t.Errorf("year %d: error %q does not say it is out of range", year, err)
		}
	}
}

// TestYearBoundsReachEveryConstructor checks the range is enforced where values
// are built rather than only in New, every path running through validate.
func TestYearBoundsReachEveryConstructor(t *testing.T) {
	den := mustZone(t, "America/Denver")

	if _, err := Day(10000, 8, 28, den); err == nil {
		t.Errorf("Day accepted year 10000")
	}
	if _, err := YearMonth(-1, 8, den); err == nil {
		t.Errorf("YearMonth accepted year -1")
	}
	if _, err := Wall(10000, 8, 28, 14, 0, 0, 0, den); err == nil {
		t.Errorf("Wall accepted year 10000")
	}

	// Decoding is not a way around it either.
	var d DateTime
	if err := d.UnmarshalJSON([]byte(`{"year":10000}`)); err == nil {
		t.Errorf("UnmarshalJSON accepted year 10000")
	}
}
