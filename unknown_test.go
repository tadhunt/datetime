package datetime

import (
	"strings"
	"testing"
)

// canonicalKnown is every field the canonical base value carries. The base has
// no zone, so the zone is not part of it.
const canonicalKnown = FieldsDate | FieldsClock

// TestUnknownInEverySlotAsX walks the canonical form one slot at a time, writing
// that slot as Xs and leaving every other slot known, so a failure names the slot
// that broke.
//
// The canonical form parses back to the same value, but not always to the same
// text: a trailing unknown is elided rather than written as Xs, so the day row
// goes in as 2026-08-XX and comes out as 2026-08.
func TestUnknownInEverySlotAsX(t *testing.T) {
	tests := []struct {
		slot   string
		in     string // the canonical base with this one slot unknown
		fields Fields // what remains known
		canon  string // String(), which elides a trailing unknown
	}{
		{"year", "XXXX-08-28T14:30:45.5", canonicalKnown &^ FieldYear, "XXXX-08-28T14:30:45.5"},
		{"month", "2026-XX-28T14:30:45.5", canonicalKnown &^ FieldMonth, "2026-XX-28T14:30:45.5"},
		{"day", "2026-08-XXT14:30:45.5", canonicalKnown &^ FieldDay, "2026-08T14:30:45.5"},
		{"hour", "2026-08-28TXX:30:45.5", canonicalKnown &^ FieldHour, "2026-08-28TXX:30:45.5"},
		{"minute", "2026-08-28T14:XX:45.5", canonicalKnown &^ FieldMinute, "2026-08-28T14:XX:45.5"},
		{"second", "2026-08-28T14:30:XX.5", canonicalKnown &^ FieldSecond, "2026-08-28T14:30:XX.5"},
		// The fraction is the one slot with no X spelling: it has no fixed width,
		// so an unknown nanosecond is written by leaving it out.
		{"nanosecond", "2026-08-28T14:30:45", canonicalKnown &^ FieldNanosecond, "2026-08-28T14:30:45"},
	}

	for _, tc := range tests {
		t.Run(tc.slot, func(t *testing.T) {
			d, err := Parse(tc.in)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.in, err)
			}
			if got := d.Fields(); got != tc.fields {
				t.Errorf("Fields() = %v, want %v", got, tc.fields)
			}
			if got := d.String(); got != tc.canon {
				t.Errorf("String() = %q, want %q", got, tc.canon)
			}
			back, err := Parse(d.String())
			if err != nil {
				t.Fatalf("Parse(%q): %v", d.String(), err)
			}
			if !back.Equal(d) {
				t.Errorf("round trip through %q changed the value", d.String())
			}
		})
	}
}

// TestTBDIsNotACanonicalSlot walks the same slots with the word, all of which
// refuse it. A canonical value contains no words at all: the clock is introduced
// by the letter T and a word must end at a non-letter, so rather than carry that
// collision as an exception in two slots, no canonical slot takes the word.
func TestTBDIsNotACanonicalSlot(t *testing.T) {
	tests := []struct {
		slot string
		in   string
	}{
		{"year", "TBD-08-28"},
		{"month", "2026-TBD-28"},
		{"day", "2026-08-TBD"},
		{"day, before a clock", "2026-08-TBDT14:30"},
		{"day, separated from a clock", "2026-08-TBD | T14:30"},
		{"hour", "2026-08-28TTBD:30"},
		{"hour, separated from a clock", "2026-08-28 | TBD:30"},
		{"minute", "2026-08-28T14:TBD"},
		{"second", "2026-08-28T14:30:TBD"},
	}

	for _, tc := range tests {
		t.Run(tc.slot, func(t *testing.T) {
			if _, err := Parse(tc.in); err == nil {
				t.Errorf("Parse(%q) succeeded; a canonical slot takes digits or Xs", tc.in)
			}
		})
	}
}

// TestTBDSurvivesWhereItIsWritten covers the positions the word keeps: the slots
// of the free-form date forms, a whole span, and a whole value. Those are the
// shapes hand-written data actually contains.
func TestTBDSurvivesWhereItIsWritten(t *testing.T) {
	tests := []struct {
		in     string
		opts   []Option
		fields Fields
		canon  string
	}{
		{"TBD", nil, 0, "TBD"},
		{"October TBD, 2026", nil, FieldYear | FieldMonth, "2026-10"},
		{"October 28, TBD", nil, FieldMonth | FieldDay, "XXXX-10-28"},
		{"TBD/08/2024", []Option{WithDateOrder(MonthFirst)}, FieldYear | FieldDay, "2024-XX-08"},
		{"10/TBD/2024", []Option{WithDateOrder(MonthFirst)}, FieldYear | FieldMonth, "2024-10"},
		{"10/03/TBD", []Option{WithDateOrder(MonthFirst)}, FieldMonth | FieldDay, "XXXX-10-03"},
		// The whole clock undecided. Here TBD stands for the span, not for a slot
		// inside one, so an ISO date in front of it is no obstacle.
		{"2026-08-28 | TBD", nil, FieldsDate, "2026-08-28"},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			d, err := Parse(tc.in, tc.opts...)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.in, err)
			}
			if got := d.Fields(); got != tc.fields {
				t.Errorf("Fields() = %v, want %v", got, tc.fields)
			}
			if got := d.String(); got != tc.canon {
				t.Errorf("String() = %q, want %q", got, tc.canon)
			}
		})
	}
}

// TestUnknownInTheOtherDateForms covers the X spelling in the slots outside the
// canonical form: the three fields of a slash date and the day and year of a
// month-name date. The word spelling of the same slots is in
// TestTBDSurvivesWhereItIsWritten.
func TestUnknownInTheOtherDateForms(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		opts   []Option
		fields Fields
		canon  string
	}{
		{"slash month", "XX/08/2024", []Option{WithDateOrder(MonthFirst)},
			FieldYear | FieldDay, "2024-XX-08"},
		{"slash day", "10/XX/2024", []Option{WithDateOrder(MonthFirst)},
			FieldYear | FieldMonth, "2024-10"},
		{"slash year", "10/03/XXXX", []Option{WithDateOrder(MonthFirst)},
			FieldMonth | FieldDay, "XXXX-10-03"},
		// Day first, so the same text names the other component.
		{"slash day, day first", "XX/08/2024", []Option{WithDateOrder(DayFirst)},
			FieldYear | FieldMonth, "2024-08"},
		{"month-name day", "October XX, 2026", nil,
			FieldYear | FieldMonth, "2026-10"},
		{"month-name year", "October 28, XXXX", nil,
			FieldMonth | FieldDay, "XXXX-10-28"},
		{"month-name day and year both unknown", "October XX, XXXX", nil,
			FieldMonth, "XXXX-10"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, err := Parse(tc.in, tc.opts...)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.in, err)
			}
			if got := d.Fields(); got != tc.fields {
				t.Errorf("Fields() = %v, want %v", got, tc.fields)
			}
			if got := d.String(); got != tc.canon {
				t.Errorf("String() = %q, want %q", got, tc.canon)
			}
		})
	}

}

// TestUnknownFractionIsWrittenByOmission covers the one component with no marker.
// The fraction has no fixed width, so there is no run of Xs that stands for it;
// it is also last, so leaving it off says it is unknown and nothing more.
func TestUnknownFractionIsWrittenByOmission(t *testing.T) {
	d, err := Parse("2026-08-28T14:30:45")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got, want := d.Fields(), FieldsDate|FieldHour|FieldMinute|FieldSecond; got != want {
		t.Errorf("Fields() = %v, want %v", got, want)
	}
	for _, in := range []string{
		"2026-08-28T14:30:45.X",
		"2026-08-28T14:30:45.XXX",
		"2026-08-28T14:30:45.TBD",
	} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) succeeded; the fraction has no unknown spelling", in)
		}
	}
}

// TestUnknownHourIsNotAnAmbiguousClock separates the two questions an hour of
// 1-12 raises. "5:00" with no meridiem is refused because 5 could mean either
// hour; "XX:30" is not, because there is no hour to place and a meridiem would
// have nothing to move. The 12-versus-24 question is moot, not unanswered.
func TestUnknownHourIsNotAnAmbiguousClock(t *testing.T) {
	withT, err := Parse("2026-08-28TXX:30")
	if err != nil {
		t.Fatalf("Parse of an unknown hour under T: %v", err)
	}
	withPipe, err := Parse("2026-08-28 | XX:30")
	if err != nil {
		t.Fatalf("Parse of an unknown hour with no T: %v", err)
	}
	if !withPipe.Equal(withT) {
		t.Errorf("the two spellings disagree: %q vs %q", withPipe, withT)
	}
	if got, want := withT.Fields(), FieldsDate|FieldMinute; got != want {
		t.Errorf("Fields() = %v, want %v", got, want)
	}

	// A known hour of 1-12 in the same position still has to be settled.
	if _, err := Parse("2026-08-28 | 5:30"); err == nil {
		t.Errorf("a bare 5:30 was accepted; it could be either hour")
	} else if !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("error %q does not say the clock is ambiguous", err)
	}
}
