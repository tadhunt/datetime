package datetime

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// zoneAbbrevs is the sort of alias table a caller supplies through
// WithZoneParser. The library itself resolves IANA names only; abbreviations like
// these are the caller's vocabulary, not the library's.
//
// It is also the worked example of a resolver that has to find its own end: one
// of its names contains a space, which no rule about IANA characters would find,
// so it matches its longest entry and reports that length. Anything it does not
// recognize falls through to the default resolver.
var zoneAbbrevs = map[string]string{
	"ET": "US/Eastern", "EDT": "US/Eastern", "EST": "US/Eastern",
	"CT": "US/Central", "CDT": "US/Central", "CST": "US/Central",
	"MT": "US/Mountain", "MDT": "US/Mountain", "MST": "US/Mountain",
	"PT": "US/Pacific", "PDT": "US/Pacific", "PST": "US/Pacific",
	"AZ": "US/Arizona", "AZT": "US/Arizona",
	"AZ-MST": "US/Arizona", "AZ MST": "US/Arizona",
}

func abbrevZones(s string) (Zone, int, error) {
	best, bestLen := "", 0
	for alias, name := range zoneAbbrevs {
		if len(alias) <= bestLen || len(alias) > len(s) {
			continue
		}
		if strings.EqualFold(s[:len(alias)], alias) {
			best, bestLen = name, len(alias)
		}
	}
	if bestLen > 0 {
		z, err := LoadZone(best)
		return z, bestLen, err
	}
	return LoadZonePrefix(s)
}

// usOpts is a caller with US conventions: its own zone vocabulary, and its dates
// month-first.
func usOpts() []Option {
	return []Option{WithZoneParser(abbrevZones), WithDateOrder(MonthFirst)}
}

// TestObservedFormats parses every shape the grammar was built to handle. These
// are real values from hand-written scheduling text rather than invented ones,
// which is what makes them evidence that the grammar covers input that exists.
func TestObservedFormats(t *testing.T) {
	tests := []struct {
		in    string
		start string // canonical form of the start
		end   string // canonical form of the end, "" when there is none
	}{
		// Axis 1: the date.
		{"April 11, 2026", "2026-04-11", ""},
		{"April 1, 2025", "2025-04-01", ""},
		{"June 30 2026", "2026-06-30", ""},   // no comma
		{"March 20,2026", "2026-03-20", ""},  // no space after comma
		{"October TBD, 2026", "2026-10", ""}, // day unknown
		{"1/2/2024", "2024-01-02", ""},
		{"1/10/2025", "2025-01-10", ""},
		{"01/08/2024", "2024-01-08", ""},
		{"10/3/2024", "2024-10-03", ""},
		{"February 29, 2024", "2024-02-29", ""}, // real leap day

		// Axis 2: the separator, whose whitespace is not authoritative.
		{"April 11, 2026 | 1:30PM - 3:00PM EST", "2026-04-11T13:30 US/Eastern", "2026-04-11T15:00 US/Eastern"},
		{"October 26, 2026| 4:00PM - 5:30PM CST", "2026-10-26T16:00 US/Central", "2026-10-26T17:30 US/Central"},
		{"January 25, 2024 |5:00PM-7:00PM EST", "2024-01-25T17:00 US/Eastern", "2024-01-25T19:00 US/Eastern"},
		{"March 26, 2025  | 6:00PM - 7:30PM EST", "2025-03-26T18:00 US/Eastern", "2025-03-26T19:30 US/Eastern"},
		{"January 23, 2024 |  5:00-6:30PM EST", "2024-01-23T17:00 US/Eastern", "2024-01-23T18:30 US/Eastern"},
		{"2/21/2024\t| 4:00PM-6:00PM EST", "2024-02-21T16:00 US/Eastern", "2024-02-21T18:00 US/Eastern"},

		// Axis 3: the time range.
		{"April 11, 2026 | 6:00PM-7:30PM EST", "2026-04-11T18:00 US/Eastern", "2026-04-11T19:30 US/Eastern"},
		{"April 11, 2026 | 3:00PM- 4:00PM EST", "2026-04-11T15:00 US/Eastern", "2026-04-11T16:00 US/Eastern"},
		{"April 11, 2026 | 4:00PM - 6:00 PM EST", "2026-04-11T16:00 US/Eastern", "2026-04-11T18:00 US/Eastern"},
		{"April 11, 2026 | 5:30 PM - 6:45 PM EST", "2026-04-11T17:30 US/Eastern", "2026-04-11T18:45 US/Eastern"},
		{"April 11, 2026 | 6:00 PM- 7:30 PM EST", "2026-04-11T18:00 US/Eastern", "2026-04-11T19:30 US/Eastern"},
		{"April 11, 2026 | 10:00 AM  - 11:30 AM EST", "2026-04-11T10:00 US/Eastern", "2026-04-11T11:30 US/Eastern"},

		// Meridiem on the end half only: 5:00 means 5 PM, not 5 AM.
		{"April 11, 2026 | 7:00 - 8:30PM EST", "2026-04-11T19:00 US/Eastern", "2026-04-11T20:30 US/Eastern"},
		{"April 11, 2026 | 5:00-6:30PM EST", "2026-04-11T17:00 US/Eastern", "2026-04-11T18:30 US/Eastern"},
		{"April 11, 2026 | 5:00 - 6:30 PM EST", "2026-04-11T17:00 US/Eastern", "2026-04-11T18:30 US/Eastern"},
		{"April 11, 2026 | 2:00-3:30 PM EST", "2026-04-11T14:00 US/Eastern", "2026-04-11T15:30 US/Eastern"},

		// No minutes at all.
		{"April 11, 2026 | 2-4PM EST", "2026-04-11T14 US/Eastern", "2026-04-11T16 US/Eastern"},
		{"April 11, 2026 | 4-6PM EST", "2026-04-11T16 US/Eastern", "2026-04-11T18 US/Eastern"},

		// Axis 4: the zone token, including one that contains a space and ones
		// with trailing whitespace.
		{"April 11, 2026 | 2:00PM - 3:30PM AZ-MST", "2026-04-11T14:00 US/Arizona", "2026-04-11T15:30 US/Arizona"},
		{"April 11, 2026 | 2:00PM - 3:30PM AZ MST", "2026-04-11T14:00 US/Arizona", "2026-04-11T15:30 US/Arizona"},
		{"July 19, 2025 | 2:00PM - 3:30PM CT ", "2025-07-19T14:00 US/Central", "2025-07-19T15:30 US/Central"},
		{"April 11, 2026 | 2:00PM - 3:30PM MDT", "2026-04-11T14:00 US/Mountain", "2026-04-11T15:30 US/Mountain"},

		// The complete TBD inventory.
		{"TBD", "TBD", ""},
		{"October TBD, 2026 ", "2026-10", ""},
		{"August TBD, 2026 | 2:00PM - 3:30PM EST", "2026-08T14:00 US/Eastern", "2026-08T15:30 US/Eastern"},
		{"November TBD, 2026 | 2:00PM - 3:30PM EST", "2026-11T14:00 US/Eastern", "2026-11T15:30 US/Eastern"},

		// Syntactically valid however implausible: a 13.5-hour programme.
		{"February 21, 2026 | 10:00AM - 11:30PM CDT", "2026-02-21T10:00 US/Central", "2026-02-21T23:30 US/Central"},

		// Booking dates: a bare US-format date with no zone and no time.
		{"4/23/2025", "2025-04-23", ""},
		{"5/22/2025", "2025-05-22", ""},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			opts := usOpts()
			// The bare dates carry no zone, so nothing is supplied for them.
			r, err := ParseRange(tc.in, opts...)
			if err != nil {
				t.Fatalf("ParseRange(%q): %v", tc.in, err)
			}
			if got := r.Start().String(); got != tc.start {
				t.Errorf("start = %q, want %q", got, tc.start)
			}
			switch {
			case tc.end == "":
				if !r.End().IsZero() {
					t.Errorf("end = %q, want none", r.End())
				}
			default:
				if got := r.End().String(); got != tc.end {
					t.Errorf("end = %q, want %q", got, tc.end)
				}
			}
		})
	}
}

// TestParseInRefusesARange covers the promise ParseIn shares with Parse: it
// returns one value, so text holding a span is an error rather than a truncation.
// ParseIn has its own copy of that check, and its own way to get it wrong.
func TestParseInRefusesARange(t *testing.T) {
	den := mustZone(t, "America/Denver")

	if _, err := ParseIn("2026-08-28T14:00-15:30", den); err == nil {
		t.Fatal("ParseIn accepted a range")
	} else if !strings.Contains(err.Error(), "is a range") {
		t.Errorf("error %q does not say what the text holds", err)
	}

	// And the same text through the entry point that promises to handle it.
	r, err := ParseRangeIn("2026-08-28T14:00-15:30", den)
	if err != nil {
		t.Fatalf("ParseRangeIn: %v", err)
	}
	if r.End().IsZero() {
		t.Error("ParseRangeIn dropped the end of the span")
	}
}

// TestZoneResolverContract covers the checks the grammar delegates to the host.
// grammar.peg promises that "text the resolver does not consume is an error
// against that text", which only holds if the reported length is checked; a
// resolver is caller-supplied, so these are reachable by any caller.
func TestZoneResolverContract(t *testing.T) {
	utc := mustZone(t, "UTC")

	tests := []struct {
		name   string
		in     string
		parser ZoneParser
		want   string
	}{
		{
			name: "consumes nothing",
			in:   "2026-08-28 UTC",
			// A resolver that recognizes the text but reports no length leaves the
			// zone unbounded, so the value would end in text nothing accounted for.
			parser: func(string) (Zone, int, error) { return utc, 0, nil },
			want:   "not recognized",
		},
		{
			name:   "consumes more than it was given",
			in:     "2026-08-28 UTC",
			parser: func(s string) (Zone, int, error) { return utc, len(s) + 1, nil },
			want:   "longer than the text",
		},
		{
			name: "stops in the middle of a character",
			in:   "2026-08-28 日本",
			// One byte into a three-byte rune.
			parser: func(string) (Zone, int, error) { return utc, 1, nil },
			want:   "splits a character",
		},
		{
			name:   "reports its own failure",
			in:     "2026-08-28 Nowhere",
			parser: func(string) (Zone, int, error) { return Zone{}, 0, errNoSuchZone },
			want:   "no such zone",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.in, WithZoneParser(tc.parser))
			if err == nil {
				t.Fatal("Parse accepted a resolver that broke the contract")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

var errNoSuchZone = errors.New("no such zone")

// TestCoerceMeridiemPrefersANonZeroSpan covers the tie-break when the unmarked
// half of a range could be read either way: the reading that collapses the span
// to nothing loses, whichever side of the comparison it turns up on.
func TestCoerceMeridiemPrefersANonZeroSpan(t *testing.T) {
	tests := []struct {
		name       string
		in         string
		start, end string
	}{
		{
			// Read as PM the unmarked half would equal the marked one, so it is
			// read as AM and the span is the morning.
			name:  "the collapsing reading is the second candidate",
			in:    "April 11, 2026 | 12:00 - 12:00 PM EST",
			start: "2026-04-11T00:00 US/Eastern",
			end:   "2026-04-11T12:00 US/Eastern",
		},
		{
			// Here it is the first candidate that collapses, so the other wins and
			// the span crosses midnight.
			name:  "the collapsing reading is the first candidate",
			in:    "April 11, 2026 | 12:00 - 12:00 AM EST",
			start: "2026-04-11T12:00 US/Eastern",
			end:   "2026-04-12T00:00 US/Eastern",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := ParseRange(tc.in, usOpts()...)
			if err != nil {
				t.Fatalf("ParseRange: %v", err)
			}
			if got := r.Start().String(); got != tc.start {
				t.Errorf("start = %q, want %q", got, tc.start)
			}
			if got := r.End().String(); got != tc.end {
				t.Errorf("end = %q, want %q", got, tc.end)
			}
		})
	}
}

// TestParseRefusalsBeyondTheGrammar covers the checks that run after the parse
// succeeds, where the text is well-formed and the value it describes is not.
func TestParseRefusalsBeyondTheGrammar(t *testing.T) {
	den := mustZone(t, "America/Denver")

	t.Run("ParseIn passes a parse failure through", func(t *testing.T) {
		if _, err := ParseIn("Fall TBD", den); err == nil {
			t.Error("ParseIn accepted text the grammar refuses")
		}
	})

	// The canonical clock is 24-hour by definition, T being what declares it, so
	// a meridiem on one is a contradiction rather than a redundancy.
	t.Run("a T-introduced clock cannot carry a meridiem", func(t *testing.T) {
		_, err := Parse("2026-08-28T02:00PM", WithZoneParser(abbrevZones))
		if err == nil {
			t.Fatal("Parse accepted a meridiem on a T-introduced clock")
		}
		if !strings.Contains(err.Error(), "24-hour") {
			t.Errorf("error %q does not say the clock is already 24-hour", err)
		}
	})

	t.Run("a zone with no resolver to read it", func(t *testing.T) {
		_, err := Parse("2026-08-28 America/Denver", WithZoneParser(nil))
		if err == nil {
			t.Fatal("Parse read a zone with no resolver configured")
		}
		if !strings.Contains(err.Error(), "no zone parser") {
			t.Errorf("error %q does not say a resolver is missing", err)
		}
	})

	// The two-endpoint form is what Range.String writes when the ends share no
	// date or zone. Each end is a whole specification and is checked as one.
	t.Run("the second endpoint is checked too", func(t *testing.T) {
		_, err := ParseRange("2026-08-28 EST - 2026-13-01 EST", usOpts()...)
		if err == nil {
			t.Fatal("ParseRange accepted a second endpoint with month 13")
		}
		if !strings.Contains(err.Error(), "month 13") {
			t.Errorf("error %q does not name the bad month", err)
		}
	})

	t.Run("neither endpoint may itself be a range", func(t *testing.T) {
		in := "2026-08-28T14:00-15:00 EST - 2026-08-29T14:00-15:00 EST"
		_, err := ParseRange(in, usOpts()...)
		if err == nil {
			t.Fatal("ParseRange accepted a range whose ends are themselves ranges")
		}
		if !strings.Contains(err.Error(), "ends are ranges") {
			t.Errorf("error %q does not say why", err)
		}
	})
}

// TestParseDocExamples pins every form the Parse doc comment lists, so the
// summary there cannot drift from what the grammar accepts.
func TestParseDocExamples(t *testing.T) {
	single := []struct {
		in   string
		opts []Option
		want string
	}{
		{in: "2026-08-28", want: "2026-08-28"},
		{in: "2026-08", want: "2026-08"},
		{in: "August 15, 2026", want: "2026-08-15"},
		{in: "4/23/2025", opts: []Option{WithDateOrder(MonthFirst)}, want: "2025-04-23"},
		{in: "2026-08-28T14:00 America/Denver", want: "2026-08-28T14:00 America/Denver"},
		{in: "T14:00", want: "T14:00"},
		{in: "2026-XX-28", want: "2026-XX-28"},
		{in: "October TBD, 2026", want: "2026-10"},
		{in: "TBD", want: "TBD"},
		{in: "2026-08-28 EST", opts: []Option{WithZoneParser(abbrevZones)}, want: "2026-08-28 US/Eastern"},
	}
	for _, tc := range single {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Parse(tc.in, tc.opts...)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.in, err)
			}
			if got.String() != tc.want {
				t.Errorf("Parse(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	spans := []struct {
		in         string
		opts       []Option
		start, end string
	}{
		{in: "August 15, 2026 | 2-4PM", start: "2026-08-15T14", end: "2026-08-15T16"},
		{in: "2:00PM - 3:30PM", start: "T14:00", end: "T15:30"},
	}
	for _, tc := range spans {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseRange(tc.in, tc.opts...)
			if err != nil {
				t.Fatalf("ParseRange(%q): %v", tc.in, err)
			}
			if got.Start().String() != tc.start || got.End().String() != tc.end {
				t.Errorf("ParseRange(%q) = %q .. %q, want %q .. %q",
					tc.in, got.Start(), got.End(), tc.start, tc.end)
			}
		})
	}
}

// TestParseRejects covers the shapes the grammar refuses, each for a stated
// reason rather than by accident.
func TestParseRejects(t *testing.T) {
	tests := []struct {
		name string
		in   string
		opts []Option
		want string // substring the error must contain
		deny string // substring the error must NOT contain
	}{
		{
			// Real input does this: a tab where the pipe should be. The easy
			// implementation hands the whole remainder to the zone lookup and
			// reports a bad timezone, which is what this test must NOT accept —
			// the input's fault is a missing separator, and blaming the zone
			// sends the reader after the wrong thing.
			name: "tab with no pipe",
			in:   "8/14/2024\t2:00PM-3:30PM EST",
			opts: usOpts(),
			want: "cannot parse",
			deny: "timezone",
		},
		{
			// The same shape with an unknown hour. A guard that tested for a
			// leading digit would let this through, since the leftovers begin
			// with X rather than a numeral.
			name: "tab with no pipe, unknown hour",
			in:   "8/14/2024\tXX:30 EST",
			opts: usOpts(),
			want: "cannot parse",
			deny: "timezone",
		},
		{
			name: "tab with no pipe, TBD span",
			in:   "8/14/2024\tTBD EST",
			opts: usOpts(),
			want: "cannot parse",
			deny: "timezone",
		},
		{
			name: "a season is not a date",
			in:   "Fall TBD",
			opts: usOpts(),
			want: "cannot parse",
		},
		{
			name: "slash dates need an explicit order",
			in:   "10/3/2024",
			opts: []Option{WithZoneParser(abbrevZones)},
			want: "which of its leading fields is the month",
		},
		{
			// Hours are at most two digits. Asserting only that an error occurs
			// would pass while the leftovers were being misread as a zone.
			name: "unbounded hours",
			in:   "April 11, 2026 | 123-456PM EST",
			opts: usOpts(),
			want: "cannot parse",
			deny: "timezone",
		},
		{
			// The separator present and the time after it not a time at all.
			// This is the mirror of the tab cases above and fails differently:
			// there the pipe is missing, here it is written and honoured, and
			// the text after it matches no clock. DateAndTime therefore fails
			// outright, and ordered choice falls through to DateOnly, which
			// would take "| NOT_A_TIME EST" as the zone and blame the pipe.
			//
			// The neighbouring "unbounded hours" case does not reach that path,
			// because 123-456PM does match a clock — the leading 12 — so
			// DateAndTime succeeds and Spec fails at EOF instead. A time that
			// matches nothing is the case that needs the guard.
			name: "pipe honoured, time is not a time",
			in:   "November 14, 2026 | NOT_A_TIME EST",
			opts: usOpts(),
			want: "cannot parse",
			deny: "timezone",
		},
		{
			// The same with no trailing zone, so nothing at all follows the
			// junk that a zone lookup could be blamed for.
			name: "pipe honoured, time is not a time, no zone",
			in:   "2026-11-14 | NOT_A_TIME",
			opts: usOpts(),
			want: "cannot parse",
			deny: "timezone",
		},
		{
			name: "ambiguous clock",
			in:   "April 11, 2026 | 5:00 - 6:30 EST",
			opts: usOpts(),
			want: "ambiguous",
		},
		{
			name: "bare 12:00 is ambiguous",
			in:   "April 11, 2026 | 12:00 EST",
			opts: usOpts(),
			want: "ambiguous",
		},
		{
			name: "24-hour mixed with a meridiem",
			in:   "April 11, 2026 | 13:00 - 3:00 PM EST",
			opts: usOpts(),
			want: "24-hour",
		},
		{
			name: "empty input",
			in:   "   ",
			opts: usOpts(),
			want: "empty",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseRange(tc.in, tc.opts...)
			if err == nil {
				t.Fatalf("ParseRange(%q) succeeded, want an error", tc.in)
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
			if tc.deny != "" && strings.Contains(err.Error(), tc.deny) {
				t.Errorf("error %q blames %q, which is not what is wrong with the input",
					err, tc.deny)
			}
		})
	}
}

// TestZoneEndsWhereTheResolverSaysItDoes covers the count a ZoneParser reports.
// Without it the zone is whatever follows the time, so text the grammar cannot
// place gets handed to the zone lookup and reported as a bad timezone.
func TestZoneEndsWhereTheResolverSaysItDoes(t *testing.T) {
	t.Run("trailing text is named as itself", func(t *testing.T) {
		_, err := Parse("2026-08-28T14:00 America/Denver and then some")
		if err == nil {
			t.Fatalf("succeeded, want an error")
		}
		if !strings.Contains(err.Error(), "and then some") {
			t.Errorf("error %q does not name the text that has no place", err)
		}
		if strings.Contains(err.Error(), "not recognized") {
			t.Errorf("error %q blames the timezone, which is fine", err)
		}
	})

	t.Run("the default resolver stops at any Unicode space", func(t *testing.T) {
		// A separator between elements is a literal space or tab, but the end of
		// a zone is the resolver's business and it uses the host's fuller notion.
		for _, in := range []string{
			"America/Denver - 2026-08-29T01:00 America/Denver",
			"America/Denver\u00A0junk", // no-break space
			"America/Denver\u2003junk", // em space
			"America/Denver\rjunk",
			"America/Denver\njunk",
		} {
			z, n, err := LoadZonePrefix(in)
			if err != nil {
				t.Fatalf("LoadZonePrefix(%q): %v", in, err)
			}
			if want := len("America/Denver"); n != want {
				t.Errorf("LoadZonePrefix(%q) consumed %d bytes, want %d", in, n, want)
			}
			if z.Name() != "America/Denver" {
				t.Errorf("LoadZonePrefix(%q) zone = %q", in, z.Name())
			}
		}
	})

	t.Run("a no-break space does not separate elements", func(t *testing.T) {
		// The other half of the split: what ends a zone does not start one.
		if _, err := Parse("2026-08-28T14:00\u00A0America/Denver"); err == nil {
			t.Errorf("a no-break space acted as a separator")
		}
	})

	t.Run("nothing is assumed about the characters in a name", func(t *testing.T) {
		// Whitespace is the only delimiter. A name holding characters this
		// package has never heard of resolves if tzdata has it, and is reported
		// whole if it does not — there is no basis for splitting it.
		for _, in := range []string{"América/Dénver", "Zone.With+Odd~Bytes"} {
			_, _, err := LoadZonePrefix(in)
			if err == nil {
				t.Fatalf("LoadZonePrefix(%q) succeeded", in)
			}
			if !strings.Contains(err.Error(), in) {
				t.Errorf("error %q does not name the whole token %q", err, in)
			}
		}
	})

	t.Run("a resolver whose count splits a character is refused", func(t *testing.T) {
		// A count landing inside a multi-byte rune is a bug in the resolver. The
		// error says which, rather than printing the halves.
		oneByte := func(string) (Zone, int, error) {
			z, err := LoadZone("UTC")
			return z, 1, err
		}
		_, err := Parse("2026-08-28T14:00 –x", WithZoneParser(oneByte))
		if err == nil {
			t.Fatalf("succeeded, want an error")
		}
		if !strings.Contains(err.Error(), "splits a character") {
			t.Errorf("error %q does not name the fault", err)
		}
	})

	t.Run("names IANA characters cannot express survive", func(t *testing.T) {
		// The hyphen is an IANA character, the space is not, so one of these two
		// spellings needs the caller's resolver to find its own end.
		for _, tc := range []struct {
			in string
			n  int
		}{{"AZ-MST", 6}, {"AZ MST", 6}} {
			z, n, err := abbrevZones(tc.in)
			if err != nil {
				t.Fatalf("abbrevZones(%q): %v", tc.in, err)
			}
			if n != tc.n || z.Name() != "US/Arizona" {
				t.Errorf("abbrevZones(%q) = %q, %d bytes; want US/Arizona, %d", tc.in, z.Name(), n, tc.n)
			}
		}
	})

	t.Run("trailing text after a zone is still refused", func(t *testing.T) {
		// The dash is a range separator only when a whole endpoint follows it.
		// Anything else after the zone remains an error against that text.
		for _, in := range []string{
			"2026-08-28T14:00 America/Denver - and then some",
			"2026-08-28T14:00 America/Denver and then some",
		} {
			_, err := ParseRange(in)
			if err == nil {
				t.Errorf("ParseRange(%q) succeeded", in)
				continue
			}
			if strings.Contains(err.Error(), "not recognized") {
				t.Errorf("error %q blames the timezone", err)
			}
		}
	})
}

// TestClockDetermination covers the rule that a span must settle whether it is
// 12- or 24-hour, since an hour of 13 or more does so where a meridiem is absent.
func TestClockDetermination(t *testing.T) {
	tests := []struct {
		in      string
		start   string
		end     string
		wantErr bool
	}{
		{in: "April 11, 2026 | 11-13:00 EST", start: "2026-04-11T11 US/Eastern", end: "2026-04-11T13:00 US/Eastern"},
		{in: "April 11, 2026 | 19:00 EST", start: "2026-04-11T19:00 US/Eastern"},
		{in: "April 11, 2026 | 0:30 EST", start: "2026-04-11T00:30 US/Eastern"},
		{in: "April 11, 2026 | 23:00 - 1:00 EST", start: "2026-04-11T23:00 US/Eastern", end: "2026-04-12T01:00 US/Eastern"},
		{in: "April 11, 2026 | 5:00 - 6:30 EST", wantErr: true},
		{in: "April 11, 2026 | 12:00 EST", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			r, err := ParseRange(tc.in, usOpts()...)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("succeeded, want an ambiguity error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseRange: %v", err)
			}
			if got := r.Start().String(); got != tc.start {
				t.Errorf("start = %q, want %q", got, tc.start)
			}
			if tc.end != "" {
				if got := r.End().String(); got != tc.end {
					t.Errorf("end = %q, want %q", got, tc.end)
				}
			}
		})
	}
}

// TestMeridiemPolicies covers the three readings of a range with only one AM or
// PM, including the inverted one a naive implementation produces.
func TestMeridiemPolicies(t *testing.T) {
	const eleven = "April 11, 2026 | 11 - 1 PM EST"
	const nine = "April 11, 2026 | 9PM - 1 EST"

	t.Run("coerce picks the shorter span", func(t *testing.T) {
		r, err := ParseRange(eleven, usOpts()...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		// 11 AM to 1 PM, not the inverted 11 PM to 1 PM.
		if got, want := r.Start().String(), "2026-04-11T11 US/Eastern"; got != want {
			t.Errorf("start = %q, want %q", got, want)
		}
		if got, want := r.End().String(), "2026-04-11T13 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})

	t.Run("coerce crosses midnight when that is shorter", func(t *testing.T) {
		r, err := ParseRange(nine, usOpts()...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		if got, want := r.Start().String(), "2026-04-11T21 US/Eastern"; got != want {
			t.Errorf("start = %q, want %q", got, want)
		}
		// 1 AM the next day, not 1 PM the same day.
		if got, want := r.End().String(), "2026-04-12T01 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})

	t.Run("borrow copies the meridiem verbatim", func(t *testing.T) {
		opts := append(usOpts(), WithMeridiem(MeridiemBorrow))
		r, err := ParseRange(eleven, opts...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		// 11 PM to 1 PM: inverted, so the end rolls to the next day.
		if got, want := r.Start().String(), "2026-04-11T23 US/Eastern"; got != want {
			t.Errorf("start = %q, want %q", got, want)
		}
		if got, want := r.End().String(), "2026-04-12T13 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})

	t.Run("strict refuses to choose", func(t *testing.T) {
		opts := append(usOpts(), WithMeridiem(MeridiemStrict))
		if _, err := ParseRange(eleven, opts...); err == nil {
			t.Errorf("MeridiemStrict accepted a half-marked range")
		}
	})
}

// TestElidedClockPolicies covers what an omitted trailing clock field means. The
// default leaves it unknown; ElidedClockZero reads "2-4PM" the way its writer
// meant it, as two o'clock exactly.
func TestElidedClockPolicies(t *testing.T) {
	zero := append(usOpts(), WithElidedClock(ElidedClockZero))

	t.Run("by default the omitted fields stay unknown", func(t *testing.T) {
		r, err := ParseRange("April 11, 2026 | 2-4PM EST", usOpts()...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		if got, want := r.Start().String(), "2026-04-11T14 US/Eastern"; got != want {
			t.Errorf("start = %q, want %q", got, want)
		}
		if _, err := r.Start().Instant(); err == nil {
			t.Errorf("Instant() succeeded for a value with no minute")
		}
	})

	t.Run("zero fills every field finer than the finest written", func(t *testing.T) {
		r, err := ParseRange("April 11, 2026 | 2-4PM EST", zero...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		if got, want := r.Start().String(), "2026-04-11T14:00:00.0 US/Eastern"; got != want {
			t.Errorf("start = %q, want %q", got, want)
		}
		if got, want := r.End().String(), "2026-04-11T16:00:00.0 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
		// The point of the option: an ordinary written time becomes a moment.
		if _, err := r.Start().Instant(); err != nil {
			t.Errorf("Instant(): %v", err)
		}
	})

	t.Run("a written minute is filled below, not replaced", func(t *testing.T) {
		d, err := Parse("April 11, 2026 | 1:30PM EST", zero...)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got, want := d.String(), "2026-04-11T13:30:00.0 US/Eastern"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("an unknown field is not an omitted one", func(t *testing.T) {
		d, err := Parse("2026-08-28 | XX:30", WithElidedClock(ElidedClockZero))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		// The minute is the finest field written, so the second and the
		// nanosecond fill and the hour stays unknown.
		if got, want := d.String(), "2026-08-28TXX:30:00.0"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("a canonical clock is untouched", func(t *testing.T) {
		d, err := Parse("2026-08-28T14", WithElidedClock(ElidedClockZero))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got, want := d.String(), "2026-08-28T14"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("the date is untouched", func(t *testing.T) {
		d, err := Parse("2026-08 | 2PM", WithElidedClock(ElidedClockZero))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		// An omitted day is not the first of the month: a clock has a natural
		// zero and a calendar does not.
		if got, want := d.String(), "2026-08T14:00:00.0"; got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})

	t.Run("a clock with no field written gains nothing", func(t *testing.T) {
		// Filling below the finest written field needs one to have been written.
		// None of these has one, so none of them becomes midnight.
		for _, in := range []string{
			"2026-08-28",       // no time at all
			"2026-08-28 | TBD", // the whole span undecided
			"2026-08-28 | XX",  // an hour written, and written unknown
		} {
			d, err := Parse(in, WithElidedClock(ElidedClockZero))
			if err != nil {
				t.Fatalf("Parse(%q): %v", in, err)
			}
			if got, want := d.String(), "2026-08-28"; got != want {
				t.Errorf("Parse(%q).String() = %q, want %q", in, got, want)
			}
		}
	})
}

// TestMidnightRoll covers the end moving to the following day, and the guard
// that refuses when the date is too incomplete to move.
func TestMidnightRoll(t *testing.T) {
	t.Run("the end rolls forward", func(t *testing.T) {
		r, err := ParseRange("April 23, 2025 | 11:00 PM - 1:00 AM EST", usOpts()...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		if got, want := r.End().String(), "2025-04-24T01:00 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})

	t.Run("rolling crosses a month boundary", func(t *testing.T) {
		r, err := ParseRange("April 30, 2025 | 11:00 PM - 1:00 AM EST", usOpts()...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		if got, want := r.End().String(), "2025-05-01T01:00 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})

	t.Run("an incomplete date cannot roll", func(t *testing.T) {
		_, err := ParseRange("November TBD, 2026 | 11:00 PM - 1:00 AM EST", usOpts()...)
		if err == nil {
			t.Fatalf("succeeded, want an error: there is no day to move")
		}
		if !strings.Contains(err.Error(), "day") {
			t.Errorf("error %q does not say which component is missing", err)
		}
	})

	t.Run("with no date at all nothing rolls", func(t *testing.T) {
		r, err := ParseRange("11:00 PM - 1:00 AM EST", usOpts()...)
		if err != nil {
			t.Fatalf("ParseRange: %v", err)
		}
		if got, want := r.End().String(), "T01:00 US/Eastern"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})
}

func TestParseVsParseRange(t *testing.T) {
	t.Run("Parse refuses a range", func(t *testing.T) {
		_, err := Parse("April 11, 2026 | 1:30PM - 3:00PM EST", usOpts()...)
		if err == nil {
			t.Fatalf("Parse accepted a range")
		}
		if !strings.Contains(err.Error(), "is a range") {
			t.Errorf("error %q does not say what the text holds", err)
		}
	})

	t.Run("Parse accepts a single time", func(t *testing.T) {
		d, err := Parse("April 11, 2026 | 4:00PM EST", usOpts()...)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got, want := d.String(), "2026-04-11T16:00 US/Eastern"; got != want {
			t.Errorf("Parse() = %q, want %q", got, want)
		}
	})

	t.Run("ParseIn supplies a zone the text lacks", func(t *testing.T) {
		den := mustZone(t, "America/Denver")
		d, err := ParseIn("4/23/2025", den, WithDateOrder(MonthFirst))
		if err != nil {
			t.Fatalf("ParseIn: %v", err)
		}
		if got, want := d.String(), "2025-04-23 America/Denver"; got != want {
			t.Errorf("ParseIn() = %q, want %q", got, want)
		}
	})

	t.Run("ParseRangeIn supplies a zone for a range", func(t *testing.T) {
		den := mustZone(t, "America/Denver")
		r, err := ParseRangeIn("April 11, 2026 | 1:30PM - 3:00PM", den)
		if err != nil {
			t.Fatalf("ParseRangeIn: %v", err)
		}
		if got, want := r.Start().String(), "2026-04-11T13:30 America/Denver"; got != want {
			t.Errorf("start = %q, want %q", got, want)
		}
		if got, want := r.End().String(), "2026-04-11T15:00 America/Denver"; got != want {
			t.Errorf("end = %q, want %q", got, want)
		}
	})

	t.Run("a stated zone beats the supplied one", func(t *testing.T) {
		den := mustZone(t, "America/Denver")
		d, err := ParseIn("April 11, 2026 EST", den, WithZoneParser(abbrevZones))
		if err != nil {
			t.Fatalf("ParseIn: %v", err)
		}
		if z, _ := d.Zone(); z.Name() != "US/Eastern" {
			t.Errorf("zone = %q, want US/Eastern", z.Name())
		}
	})
}

// TestCanonicalRoundTrip is the property String and Parse owe each other: what
// String emits parses back to a field-identical value.
func TestCanonicalRoundTrip(t *testing.T) {
	den := mustZone(t, "America/Denver")

	values := []Parts{
		{Year: ptr(2026), Month: ptr(8), Day: ptr(28)},
		{Year: ptr(2026), Month: ptr(8)},
		{Year: ptr(2026)},
		{Year: ptr(2026), Day: ptr(28)},
		{Month: ptr(8), Day: ptr(28)},
		{Day: ptr(28)},
		{Month: ptr(8)},
		{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(0)},
		{Hour: ptr(14), Minute: ptr(0)},
		{Hour: ptr(14)},
		{Hour: ptr(14), Second: ptr(45)},
		{Hour: ptr(14), Minute: ptr(30), Second: ptr(45)},
		{Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(123456789)},
		{Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(0)},
		{},
		{Zone: den},
		{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Zone: den},
		{Hour: ptr(3), Minute: ptr(30), Zone: den}, // 1-12 with no meridiem: T settles it
		{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(3), Minute: ptr(30), Zone: den},
	}

	for _, p := range values {
		d, err := New(p)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		s := d.String()
		back, err := Parse(s)
		if err != nil {
			t.Fatalf("Parse(%q): %v", s, err)
		}
		if !back.Equal(d) {
			t.Errorf("round trip changed the value:\n  wrote  %q\n  fields %v -> %v",
				s, d.Fields(), back.Fields())
		}
	}
}

// TestCanonicalUnknownMarkerIsPositional covers the shapes that broke the
// hand-written lexer. With the marker written as Xs, one per digit of the slot
// it replaces, nothing in the canonical form is a word, so there is no token
// boundary for a parser to get wrong.
func TestCanonicalUnknownMarkerIsPositional(t *testing.T) {
	ny := mustZone(t, "America/New_York")

	tests := []struct {
		parts Parts
		want  string
	}{
		// An unknown hour beside the T that introduces the clock. Written as
		// TBD this was "TTBD:30", one run of letters to any lexer.
		{Parts{Minute: ptr(30), Zone: ny}, "TXX:30 America/New_York"},
		// An unknown month between hyphens, followed by the clock's T.
		{Parts{Year: ptr(2026), Day: ptr(28), Hour: ptr(14), Minute: ptr(0), Zone: ny},
			"2026-XX-28T14:00 America/New_York"},
		// An unknown year, which is four Xs rather than three letters.
		{Parts{Month: ptr(8), Day: ptr(28), Zone: ny}, "XXXX-08-28 America/New_York"},
	}

	for _, tc := range tests {
		d := mustNew(t, tc.parts)
		if got := d.String(); got != tc.want {
			t.Fatalf("String() = %q, want %q", got, tc.want)
		}
		back, err := Parse(d.String())
		if err != nil {
			t.Fatalf("Parse(%q): %v", d.String(), err)
		}
		if !back.Equal(d) {
			t.Errorf("round trip changed %q", d.String())
		}
	}
}

// TestTBDStillAcceptedAsInput checks the other half of the marker decision: X is
// what String emits, TBD is what hand-written data uses, and in the free-form date
// forms both parse to the same value.
func TestTBDStillAcceptedAsInput(t *testing.T) {
	for _, pair := range [][2]string{
		{"October TBD, 2026", "October XX, 2026"},
		{"October 28, TBD", "October 28, XXXX"},
	} {
		fromTBD, err := Parse(pair[0])
		if err != nil {
			t.Fatalf("Parse(%q): %v", pair[0], err)
		}
		fromX, err := Parse(pair[1])
		if err != nil {
			t.Fatalf("Parse(%q): %v", pair[1], err)
		}
		if !fromTBD.Equal(fromX) {
			t.Errorf("%q and %q parsed differently", pair[0], pair[1])
		}
	}
}

// TestRangeSeparators covers the three separators the grammar fixes. They are
// deliberately not configurable: a grammar others implement in their own
// language cannot have terminals that vary at run time.
func TestRangeSeparators(t *testing.T) {
	for _, sep := range []string{"-", "–", "—"} {
		in := "April 11, 2026 | 1:30PM " + sep + " 3:00PM EST"
		r, err := ParseRange(in, usOpts()...)
		if err != nil {
			t.Errorf("ParseRange(%q): %v", in, err)
			continue
		}
		if got, want := r.End().String(), "2026-04-11T15:00 US/Eastern"; got != want {
			t.Errorf("%q: end = %q, want %q", in, got, want)
		}
	}
}

// TestISOHyphenIsNotARangeSeparator is the bug the split-based design had: with
// the range parsed as a production rather than by splitting on "-", the hyphens
// inside an ISO date are never candidates.
func TestISOHyphenIsNotARangeSeparator(t *testing.T) {
	r, err := ParseRange("2024-10-31T17:00-18:30 America/Denver")
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}
	if got, want := r.Start().String(), "2024-10-31T17:00 America/Denver"; got != want {
		t.Errorf("start = %q, want %q", got, want)
	}
	if got, want := r.End().String(), "2024-10-31T18:30 America/Denver"; got != want {
		t.Errorf("end = %q, want %q", got, want)
	}
}

func TestParseValidatesThroughNew(t *testing.T) {
	// February 30 is impossible whatever the year, and the parser must not be a
	// way around the constructors' checks.
	if _, err := Parse("February 30, 2025", usOpts()...); err == nil {
		t.Errorf("Parse accepted February 30")
	}
	// A wall time the clocks skip is rejected too, once the zone resolves.
	for _, in := range []string{
		"March 9, 2025 | 2:30 AM MST",      // hour and minute only
		"March 9, 2025 | 2:30:00.0 AM MST", // a complete clock
	} {
		_, err := Parse(in, usOpts()...)
		if err == nil {
			t.Errorf("Parse(%q) accepted a wall time in the spring-forward gap", in)
		} else if !strings.Contains(err.Error(), "does not exist") {
			t.Errorf("error %q does not say the time does not exist", err)
		}
	}
}

// TestZoneAbsentInEveryForm covers the zone being unknown across the whole
// grammar, not just after a bare date. A value with no zone must come back with
// FieldZone unset and no instant, whatever else it carries.
func TestZoneAbsentInEveryForm(t *testing.T) {
	tests := []struct {
		in     string
		fields Fields
	}{
		{"2026-08-28", FieldsDate},
		{"2026-08-28T14:00", FieldsDate | FieldHour | FieldMinute},
		{"T14:00", FieldHour | FieldMinute},
		{"TBD", 0},
		{"XXXX-08-28", FieldMonth | FieldDay},
		{"2026-08", FieldYear | FieldMonth},
		// The supported way to say the time of day is undecided: the separator
		// is still required.
		{"2026-08-28 | TBD", FieldsDate},
		{"April 11, 2026", FieldsDate},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			d, err := Parse(tc.in)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.in, err)
			}
			if z, ok := d.Zone(); ok {
				t.Errorf("zone reported known as %q, want unknown", z.Name())
			}
			if got := d.Fields(); got != tc.fields {
				t.Errorf("Fields() = %v, want %v", got, tc.fields)
			}
			if _, err := d.Instant(); err == nil {
				t.Errorf("Instant() succeeded without a zone")
			}
		})
	}
}

// TestZoneCannotBeWrittenUnknown pins the other half: the zone is unknown by
// being absent, not by being written TBD or X.
//
// Those are rejected for the same reason a tab-separated time is — a date
// followed by a time span with no separator between them. To say the time of day
// is undecided, write the separator: "2026-08-28 | TBD".
func TestZoneCannotBeWrittenUnknown(t *testing.T) {
	for _, in := range []string{
		"2026-08-28 TBD",
		"2026-08-28 XXX",
		"2026-08-28 XX",
		"2026-08-28T14:00 TBD",
		"TBD TBD",
	} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) succeeded; the zone is unknown by absence, not by marker", in)
		}
	}
}

func TestParseSingleDateHasNoZoneWhenNoneGiven(t *testing.T) {
	d, err := Parse("4/23/2025", WithDateOrder(MonthFirst))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := d.Zone(); ok {
		t.Errorf("a bare date acquired a zone from nowhere")
	}
	if got, want := d.Fields(), FieldsDate; got != want {
		t.Errorf("Fields() = %v, want %v", got, want)
	}
	if _, err := d.Instant(); err == nil {
		t.Errorf("Instant() succeeded for a bare date")
	}
	_ = time.Now
}
