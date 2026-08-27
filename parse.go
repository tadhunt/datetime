package datetime

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tadhunt/datetime/internal/parser"
)

// Parse reads a single date, time or both from s.
//
// The text is a date, a time span, or both joined by "|", optionally followed by
// a zone. Any of these:
//
//	2026-08-28                       an ISO date, at reduced precision if you like
//	2026-08                          a month
//	August 15, 2026                  a month name; the comma is optional
//	4/23/2025                        a slash date, which needs WithDateOrder
//	2026-08-28T14:00 America/Denver  the canonical form String emits
//	T14:00                           a time with no date
//	August 15, 2026 | 2-4PM          a date and a span, read by ParseRange
//	2:00PM - 3:30PM                  a span with no date
//
// Any component may be unknown, written as X in a fixed-width slot or as the word
// TBD in the free-form date forms:
//
//	2026-XX-28                       the 28th of some month in 2026
//	October TBD, 2026                some day in October 2026
//	TBD                              nothing known at all
//
// Whatever follows the value is the zone, and the caller's ZoneParser resolves it.
// The default one takes IANA names such as America/Denver. Abbreviations like EST
// are a caller's vocabulary rather than this package's, and are supplied through
// WithZoneParser.
//
// Where a form is ambiguous the reading is an option rather than a guess: see
// WithDateOrder for slash dates, WithMeridiem for an AM or PM on one half of a
// span, and WithElidedClock for whether "2 PM" means the hour or 14:00:00.0.
//
// The forms above summarise grammar.peg at the root of this repository, which is
// the normative definition and the source this parser is generated from.
// Everything String emits parses back, the canonical form being a subset of it.
//
// It errors if s holds a time range; ParseRange reads those.
func Parse(s string, opts ...Option) (DateTime, error) {
	r, err := parseSpec(s, Zone{}, opts...)
	if err != nil {
		return DateTime{}, err
	}
	if !r.end.IsZero() {
		return DateTime{}, fmt.Errorf("datetime: %q is a range", s)
	}
	return r.start, nil
}

// ParseIn is Parse with a zone supplied for text that does not state one. Text
// that does state a zone keeps it.
func ParseIn(s string, z Zone, opts ...Option) (DateTime, error) {
	r, err := parseSpec(s, z, opts...)
	if err != nil {
		return DateTime{}, err
	}
	if !r.end.IsZero() {
		return DateTime{}, fmt.Errorf("datetime: %q is a range", s)
	}
	return r.start, nil
}

// ParseRange reads a date, a time range, or both. A span holding one time comes
// back with End().IsZero().
func ParseRange(s string, opts ...Option) (Range, error) {
	return parseSpec(s, Zone{}, opts...)
}

// ParseRangeIn is ParseRange with a zone supplied for text that does not state
// one.
func ParseRangeIn(s string, z Zone, opts ...Option) (Range, error) {
	return parseSpec(s, z, opts...)
}

// rawTime is a clock as written, before the 12- or 24-hour question is settled.
type rawTime struct {
	hh, mm, ss, ns int
	has            Fields // which of FieldHour..FieldNanosecond were written
	meridiem       byte   // 'A', 'P', or 0
	iso            bool   // introduced by T, so 24-hour and no meridiem allowed
}

// parseSpec runs the generated parser and hands the result to assemble. Every
// entry point is a thin wrapper over it.
func parseSpec(src string, fallbackZone Zone, opts ...Option) (Range, error) {
	cfg := newConfig(opts)

	if strings.TrimSpace(src) == "" {
		return Range{}, fmt.Errorf("datetime: empty input")
	}

	// The generated parser's own message is deliberately discarded. It names the
	// rules and character classes it expected — `"X"i`, `[ \t]`, `TBDWord` — which
	// are productions in grammar.peg and mean nothing to a caller who wrote a date.
	//
	// Its position is dropped with them, and that is the less obvious half. A PEG
	// reports the furthest point any alternative reached, which is not where the
	// mistake is: "8/14/2024\t2:00PM EST" is wrong at the tab, and the furthest
	// point is the zone at the end. Quoting a position there would send the reader
	// to the one part of their input that is correct. The whole input is short and
	// is quoted here, so it costs little to say only what is certain.
	got, err := parser.Parse("", []byte(src))
	if err != nil {
		return Range{}, fmt.Errorf("datetime: cannot parse %q", src)
	}
	spec, ok := got.(*parser.Spec)
	if !ok {
		return Range{}, fmt.Errorf("datetime: cannot parse %q", src)
	}

	start, err := endpointFrom(src, cfg, spec, fallbackZone)
	if err != nil {
		return Range{}, err
	}
	if spec.End == nil {
		return start, nil
	}

	// The two-endpoint form. Each end was written in full, so neither inherits
	// from the other and neither may itself be a range.
	end, err := endpointFrom(src, cfg, spec.End, fallbackZone)
	if err != nil {
		return Range{}, err
	}
	if !start.end.IsZero() || !end.end.IsZero() {
		return Range{}, fmt.Errorf("datetime: %q writes a range whose own ends are ranges", src)
	}
	return Range{start: start.start, end: end.start}, nil
}

// endpointFrom turns one specification into a Range. It is the whole of a parse
// for every form but the two-endpoint one, which calls it once per end.
func endpointFrom(src string, cfg *config, spec *parser.Spec, fallbackZone Zone) (Range, error) {
	date, hasDate, err := dateFrom(spec.Date, cfg)
	if err != nil {
		return Range{}, err
	}

	times, err := timesFrom(spec.Span)
	if err != nil {
		return Range{}, err
	}

	zone, hasZone, err := zoneFrom(spec.Zone, cfg, fallbackZone)
	if err != nil {
		return Range{}, err
	}

	return assemble(src, cfg, date, hasDate, times, zone, hasZone)
}

// dateFrom resolves the parsed date, applying the caller's field order to the
// slash form.
func dateFrom(d *parser.Date, cfg *config) (DateTime, bool, error) {
	if d == nil {
		return DateTime{}, false, nil
	}

	p := Parts{Year: d.Year, Month: d.Month, Day: d.Day}
	if d.Slash {
		if !cfg.dateOrderSet {
			return DateTime{}, false, fmt.Errorf(
				"datetime: a slash-separated date does not say which of its leading " +
					"fields is the month")
		}
		if cfg.dateOrder == MonthFirst {
			p.Month, p.Day = d.First, d.Second
		} else {
			p.Day, p.Month = d.First, d.Second
		}
	}

	// A date with nothing set at all is the bare TBD: a value, not an absent
	// date, but it carries no fields.
	if p.Year == nil && p.Month == nil && p.Day == nil {
		return DateTime{}, true, nil
	}

	out, err := New(p)
	if err != nil {
		return DateTime{}, false, err
	}
	return out, true, nil
}

// timesFrom converts the parsed clocks into the form assemble works on.
func timesFrom(s *parser.Span) ([]rawTime, error) {
	if s == nil || s.TBD {
		return nil, nil
	}

	var out []rawTime
	for _, c := range []*parser.Clock{s.First, s.Second} {
		if c == nil {
			continue
		}
		t := rawTime{iso: s.ISO, meridiem: c.Meridiem}
		if c.Hour != nil {
			t.hh, t.has = *c.Hour, t.has|FieldHour
		}
		if c.Minute != nil {
			t.mm, t.has = *c.Minute, t.has|FieldMinute
		}
		if c.Second != nil {
			t.ss, t.has = *c.Second, t.has|FieldSecond
		}
		if c.Nanosecond != nil {
			t.ns, t.has = *c.Nanosecond, t.has|FieldNanosecond
		}
		if t.meridiem != 0 && s.ISO {
			return nil, fmt.Errorf("datetime: a T-introduced time is 24-hour and cannot carry AM or PM")
		}
		out = append(out, t)
	}
	return out, nil
}

// zoneFrom resolves the trailing text, or falls back to the zone the caller
// supplied.
//
// The resolver reports how much of the text the zone occupied, and anything left
// over is an error against that text. Without the count the zone would be
// whatever followed the time, and a value with trailing junk would be reported as
// a bad timezone rather than as the junk it is.
func zoneFrom(text string, cfg *config, fallback Zone) (Zone, bool, error) {
	if text == "" {
		if fallback.IsZero() {
			return Zone{}, false, nil
		}
		return fallback, true, nil
	}
	if cfg.zoneParser == nil {
		return Zone{}, false, fmt.Errorf("datetime: no zone parser configured for %q", text)
	}
	z, n, err := cfg.zoneParser(text)
	if err != nil {
		return Zone{}, false, err
	}
	switch {
	case n <= 0:
		return Zone{}, false, fmt.Errorf("datetime: timezone not recognized: %q", text)
	case n > len(text):
		return Zone{}, false, fmt.Errorf("datetime: zone parser consumed %d bytes of %q, which is longer than the text",
			n, text)
	case n < len(text) && !utf8.RuneStart(text[n]):
		return Zone{}, false, fmt.Errorf("datetime: zone parser consumed %d bytes of %q, which splits a character",
			n, text)
	case n < len(text):
		return Zone{}, false, fmt.Errorf("datetime: unexpected text after the timezone %q: %q",
			text[:n], text[n:])
	}
	return z, true, nil
}

func ptrTo[T any](v T) *T { return &v }
