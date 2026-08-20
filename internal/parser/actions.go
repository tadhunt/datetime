// Package parser holds the parser generated from grammar.peg, and the semantic
// actions that build its result.
//
// It exists as a separate package only because pigeon emits its own Parse and
// Option, which would collide with the ones the datetime package exports. Do not
// edit parser.go; run `make generate` after changing the grammar.
//
// The types here describe what was *written*. A nil component means unknown,
// whether it was written as X, as TBD, or simply omitted — those are the same
// fact. Turning this into a value, including the 12- versus 24-hour question,
// meridiem inheritance and the midnight roll, is the datetime package's job.
package parser

import (
	"strconv"
	"strings"
)

// Spec is a parsed specification: an optional date, an optional time span, and
// whatever text followed them.
//
// End is set only for the two-endpoint form, where the text wrote both ends of a
// range in full. It is itself a whole Spec, and nothing is shared between the two.
type Spec struct {
	Date *Date
	Span *Span
	Zone string

	End *Spec
}

// Date is a parsed date. For the slash form the two leading fields are recorded
// positionally, because which one is the month is the caller's decision.
type Date struct {
	Year, Month, Day *int

	Slash         bool
	First, Second *int
}

// Span is one clock or two.
type Span struct {
	First, Second *Clock
	ISO           bool // introduced by T, so the clock is 24-hour
	TBD           bool // the whole span was written TBD
}

// Clock is a written time of day. Meridiem is 'A', 'P', or zero.
type Clock struct {
	Hour, Minute, Second, Nanosecond *int
	Meridiem                         byte
}

type clockTail struct{ mm, ss, ns *int }
type secondsTail struct{ ss, ns *int }

func newSpec(d, t, z any) any {
	s := &Spec{Zone: asString(z)}
	if d != nil {
		s.Date = d.(*Date)
	}
	if t != nil {
		s.Span = t.(*Span)
	}
	return s
}

func newFullRange(a, b any) any {
	s := a.(*Spec)
	s.End = b.(*Spec)
	return s
}

func newDate(y, m, d any, _ bool) any {
	return &Date{Year: asIntPtr(y), Month: asIntPtr(m), Day: asIntPtr(d)}
}

func newSlashDate(y, a, b any) any {
	return &Date{Year: asIntPtr(y), Slash: true, First: asIntPtr(a), Second: asIntPtr(b)}
}

func newSpan(a, b any, iso bool) any {
	s := &Span{ISO: iso}
	if a == nil && b == nil {
		s.TBD = true
		return s
	}
	if a != nil {
		s.First = a.(*Clock)
	}
	if b != nil {
		s.Second = b.(*Clock)
	}
	return s
}

func newClock(h, rest, mer any) any {
	c := &Clock{Hour: asIntPtr(h)}
	if rest != nil {
		t := rest.(*clockTail)
		c.Minute, c.Second, c.Nanosecond = t.mm, t.ss, t.ns
	}
	if mer != nil {
		c.Meridiem = mer.(byte)
	}
	return c
}

func newClockTail(m, rest any) any {
	t := &clockTail{mm: asIntPtr(m)}
	if rest != nil {
		s := rest.(*secondsTail)
		t.ss, t.ns = s.ss, s.ns
	}
	return t
}

func newSecondsTail(s, f any) any {
	t := &secondsTail{ss: asIntPtr(s)}
	if f != nil {
		ns := fractionToNanos(asString(f))
		t.ns = &ns
	}
	return t
}

// meridiemOf reduces AM or PM to a single letter, in either case.
func meridiemOf(v any) any {
	s := asString(v)
	if s == "" {
		return byte(0)
	}
	if s[0] == 'a' || s[0] == 'A' {
		return byte('A')
	}
	return byte('P')
}

var monthOrder = []string{
	"january", "february", "march", "april", "may", "june",
	"july", "august", "september", "october", "november", "december",
}

// monthNumber turns a spelled-out month name into 1-12. The grammar guarantees
// the text is one of them.
func monthNumber(text []byte) any {
	name := strings.ToLower(string(text))
	for i, m := range monthOrder {
		if name == m {
			n := i + 1
			return &n
		}
	}
	return nil
}

// numberOf converts a run of digits, whose length the grammar has bounded.
func numberOf(text []byte) (any, error) {
	n, err := strconv.Atoi(string(text))
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// trimmed yields the zone text with surrounding whitespace removed. Internal
// whitespace is kept, so "AZ MST" survives.
func trimmed(text []byte) any {
	return strings.TrimSpace(string(text))
}

// fractionToNanos reads the digits after a decimal point as a fraction of a
// second, padding or truncating to nanosecond precision.
func fractionToNanos(digits string) int {
	if len(digits) > 9 {
		digits = digits[:9]
	}
	ns := 0
	for i := 0; i < 9; i++ {
		ns *= 10
		if i < len(digits) {
			ns += int(digits[i] - '0')
		}
	}
	return ns
}

func asIntPtr(v any) *int {
	if v == nil {
		return nil
	}
	if p, ok := v.(*int); ok {
		return p
	}
	return nil
}

func asString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	}
	return ""
}
