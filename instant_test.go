package datetime

import (
	"strings"
	"testing"
)

// TestAnInstantNeedsTheWholeClock covers the distinction the README opens with,
// and the reason WithElidedClock cannot rescue it.
//
// A canonical clock states exactly the components it writes. "T14:00" leaves the
// second and the nanosecond unknown, so it denotes a minute rather than a moment
// and has no instant. Only the complete form does.
func TestAnInstantNeedsTheWholeClock(t *testing.T) {
	whole, err := Parse("2026-08-28T14:00:00.0 America/Denver")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, err := whole.Instant(); err != nil {
		t.Errorf("a complete clock has no instant: %v", err)
	}

	// The same value one component short, under every clock policy: the canonical
	// form is never filled in, because String writes T14:00 for a value whose
	// second is genuinely unknown and the round trip has to survive it.
	for _, opts := range [][]Option{
		nil,
		{WithElidedClock(ElidedClockUnknown)},
		{WithElidedClock(ElidedClockZero)},
	} {
		part, err := Parse("2026-08-28T14:00 America/Denver", opts...)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got, want := part.Fields(), FieldsDate|FieldHour|FieldMinute|FieldZone; got != want {
			t.Errorf("Fields() = %v, want %v", got, want)
		}
		_, err = part.Instant()
		if err == nil {
			t.Fatalf("Instant() succeeded with the second unknown")
		}
		if !strings.Contains(err.Error(), "second, nanosecond unknown") {
			t.Errorf("error %q does not name the missing components", err)
		}
	}

	// The option does reach a free-form clock, which is the whole of its job.
	filled, err := Parse("2026-08-28 | 2:00 PM America/Denver", WithElidedClock(ElidedClockZero))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, err := filled.Instant(); err != nil {
		t.Errorf("ElidedClockZero left a free-form clock incomplete: %v", err)
	}
}
