package datetime

import "strings"

// Range is a span between two DateTimes.
//
// The end may be unknown, which means the span carried a single time rather than
// two. End().IsZero() reports that.
//
// The two ends need not share a date: a span crossing midnight ends on the
// following day.
//
// Holding two DateTimes makes it not comparable either, so == and != are compile
// errors here too. Use Equal.
type Range struct {
	start, end DateTime
}

// NewRange returns the span from start to end. Pass Unknown() as end for a span
// with only a start.
func NewRange(start, end DateTime) Range {
	return Range{start: start, end: end}
}

// Start returns the beginning of the span.
func (r Range) Start() DateTime { return r.start }

// End returns the end of the span, which IsZero when there is only a start.
func (r Range) End() DateTime { return r.end }

// IsZero reports whether neither end carries anything.
func (r Range) IsZero() bool { return r.start.IsZero() && r.end.IsZero() }

// Equal reports whether both ends are Equal.
func (r Range) Equal(o Range) bool {
	return r.start.Equal(o.start) && r.end.Equal(o.end)
}

// String returns the canonical form of r.
//
// When both ends share a date and a zone, the shared parts are written once and
// the two clocks joined by a hyphen:
//
//	2026-08-28T14:00-15:30 America/New_York
//
// Otherwise each end is written in full, separated by " - ":
//
//	2026-08-28T23:00 America/New_York - 2026-08-29T01:00 America/New_York
//
// A span with no end is just its start.
func (r Range) String() string {
	if r.end.IsZero() {
		return r.start.String()
	}
	if !r.sharesContext() {
		return r.start.String() + " - " + r.end.String()
	}

	var b strings.Builder
	b.WriteString(r.start.formatDate())
	b.WriteString(r.start.formatClock())
	b.WriteByte('-')
	b.WriteString(strings.TrimPrefix(r.end.formatClock(), "T"))
	if z, ok := r.start.Zone(); ok {
		b.WriteByte(' ')
		b.WriteString(z.Name())
	}
	return b.String()
}

// sharesContext reports whether the two ends carry the same date and zone, and
// both carry a clock, so that the compact form can factor the shared parts out.
func (r Range) sharesContext() bool {
	if r.start.fields&FieldsClock == 0 || r.end.fields&FieldsClock == 0 {
		return false
	}
	if r.start.fields&(FieldsDate|FieldZone) != r.end.fields&(FieldsDate|FieldZone) {
		return false
	}
	return r.start.Only(FieldsDate | FieldZone).Equal(r.end.Only(FieldsDate | FieldZone))
}
