package datetime

import "testing"

// TestCorpus enumerates the language: an example of every shape grammar.peg
// accepts, paired with the canonical form it parses to. It is the reference
// listing for anyone implementing the grammar elsewhere, and it fails if the
// implementation drifts from the file.
//
// Everything goes through ParseRange, so a value with no end simply has none.
func TestCorpus(t *testing.T) {
	monthFirst := []Option{WithDateOrder(MonthFirst)}
	dayFirst := []Option{WithDateOrder(DayFirst)}

	tests := []struct {
		name  string // subtest name, defaulting to in
		in    string
		opts  []Option
		start string
		end   string
	}{
		// --- ISO date, the canonical form -------------------------------------
		{in: "2026", start: "2026"},
		{in: "2026-08", start: "2026-08"},
		{in: "2026-08-28", start: "2026-08-28"},
		{in: "XXXX-08-28", start: "XXXX-08-28"},
		{in: "2026-XX-28", start: "2026-XX-28"},
		{in: "XXXX-XX-28", start: "XXXX-XX-28"},
		{in: "XXXX-08", start: "XXXX-08"},
		// A trailing unknown may be written, but is elided on the way out.
		{in: "2026-08-XX", start: "2026-08"},
		// Every field unknown is the empty value, which is written TBD.
		{in: "XXXX", start: "TBD"},
		{in: "xxxx-08-28", start: "XXXX-08-28"},

		// --- Month-name date --------------------------------------------------
		{in: "April 11, 2026", start: "2026-04-11"},
		{in: "April 1, 2025", start: "2025-04-01"},
		{in: "June 30 2026", start: "2026-06-30"},
		{in: "March 20,2026", start: "2026-03-20"},
		{in: "October TBD, 2026", start: "2026-10"},
		{in: "October XX, 2026", start: "2026-10"},
		{in: "October 28, TBD", start: "XXXX-10-28"},
		{in: "October 28, XXXX", start: "XXXX-10-28"},
		{in: "october 28, 2026", start: "2026-10-28"},

		// --- Slash date, whose field order the caller decides ------------------
		//
		// Every shape is listed under both orders. The option is positional and
		// says nothing about what fills the slot, so an unknown changes which
		// component is unknown: XX/08/2024 is a known day in an unknown month
		// one way round and a known month with an unknown day the other.
		{in: "1/2/2024", opts: monthFirst, start: "2024-01-02"},
		{name: "1/2/2024, day first", in: "1/2/2024", opts: dayFirst, start: "2024-02-01"},
		{in: "01/08/2024", opts: monthFirst, start: "2024-01-08"},
		{name: "01/08/2024, day first", in: "01/08/2024", opts: dayFirst, start: "2024-08-01"},
		{in: "10/3/2024", opts: monthFirst, start: "2024-10-03"},
		{name: "10/3/2024, day first", in: "10/3/2024", opts: dayFirst, start: "2024-03-10"},
		{in: "XX/08/2024", opts: monthFirst, start: "2024-XX-08"},
		{name: "XX/08/2024, day first", in: "XX/08/2024", opts: dayFirst, start: "2024-08"},
		{in: "TBD/08/2024", opts: monthFirst, start: "2024-XX-08"},
		{name: "TBD/08/2024, day first", in: "TBD/08/2024", opts: dayFirst, start: "2024-08"},
		{in: "10/XX/2024", opts: monthFirst, start: "2024-10"},
		{name: "10/XX/2024, day first", in: "10/XX/2024", opts: dayFirst, start: "2024-XX-10"},
		{in: "10/03/XXXX", opts: monthFirst, start: "XXXX-10-03"},
		{name: "10/03/XXXX, day first", in: "10/03/XXXX", opts: dayFirst, start: "XXXX-03-10"},
		{in: "10/03/TBD", opts: monthFirst, start: "XXXX-10-03"},
		{name: "10/03/TBD, day first", in: "10/03/TBD", opts: dayFirst, start: "XXXX-03-10"},

		// --- A whole value, nothing known -------------------------------------
		{in: "TBD", start: "TBD"},
		{in: "tbd", start: "TBD"},

		// --- ISO clock: the T declares it 24-hour -----------------------------
		{in: "T14", start: "T14"},
		{in: "T14:30", start: "T14:30"},
		{in: "T14:30:45", start: "T14:30:45"},
		{in: "T14:30:45.5", start: "T14:30:45.5"},
		{in: "T14:30:45.123456789", start: "T14:30:45.123456789"},
		{in: "T14:30:45.500", start: "T14:30:45.5"},
		{in: "T14:30:45.0", start: "T14:30:45.0"},
		{in: "TXX:30", start: "TXX:30"},
		{in: "T14:XX:45", start: "T14:XX:45"},
		{in: "T14:30:XX.5", start: "T14:30:XX.5"},

		// --- Plain clock: something must settle 12 versus 24 -------------------
		{in: "2:00PM", start: "T14:00"},
		{in: "2:00 PM", start: "T14:00"},
		{in: "2:00pm", start: "T14:00"},
		{in: "2PM", start: "T14"},
		{in: "12:00 AM", start: "T00:00"},
		{in: "12:00 PM", start: "T12:00"},
		{in: "14:00", start: "T14:00"},
		{in: "0:30", start: "T00:30"},
		// The two the README cites when explaining the options.
		{in: "2 PM", start: "T14"},
		{in: "11 - 1 PM", start: "T11", end: "T13"},

		// --- Ranges -----------------------------------------------------------
		{in: "T14:30-15:30", start: "T14:30", end: "T15:30"},
		{in: "2:00PM-3:30PM", start: "T14:00", end: "T15:30"},
		{in: "2:00PM - 3:30PM", start: "T14:00", end: "T15:30"},
		{in: "2-4PM", start: "T14", end: "T16"},
		// The unmarked half takes its meridiem from the marked one.
		{in: "5:00-6:30PM", start: "T17:00", end: "T18:30"},
		{in: "11:00 PM - 1:00 AM", start: "T23:00", end: "T01:00"},
		{in: "1:30PM – 3:00PM", start: "T13:30", end: "T15:00"},
		{in: "1:30PM — 3:00PM", start: "T13:30", end: "T15:00"},

		// --- Date and time together -------------------------------------------
		{in: "2026-08-28T14:00", start: "2026-08-28T14:00"},
		{in: "2026-08-28 | T14:00", start: "2026-08-28T14:00"},
		{in: "2026-08-28|T14:00", start: "2026-08-28T14:00"},
		{in: "2026-08-28\t| T14:00", start: "2026-08-28T14:00"},
		{in: "2026-08-28  |  T14:00", start: "2026-08-28T14:00"},
		// The T is itself a separator, and the whitespace around it is as
		// insignificant as the whitespace around a pipe.
		{in: "2026-08-28 T14:00", start: "2026-08-28T14:00"},
		// The whole time of day undecided.
		{in: "2026-08-28 | TBD", start: "2026-08-28"},
		// An unknown day and an unknown minute in one value. The day takes the
		// word, the minute takes Xs: no clock slot accepts the word. This is the
		// example the README opens with, so it is pinned here.
		{in: "August TBD, 2026 | 1:XX PM US/Eastern", start: "2026-08T13 US/Eastern"},
		{in: "April 11, 2026 | 1:30PM - 3:00PM", start: "2026-04-11T13:30", end: "2026-04-11T15:00"},
		// The README's opening example, which takes no options at all.
		{in: "October TBD, 2026 | 2:00PM - 3:30PM America/New_York",
			start: "2026-10T14:00 America/New_York", end: "2026-10T15:30 America/New_York"},
		{in: "2024-10-31T17:00-18:30", start: "2024-10-31T17:00", end: "2024-10-31T18:30"},
		// With a whole date to work from, an inverted range rolls past midnight.
		{in: "April 23, 2025 | 11:00 PM - 1:00 AM", start: "2025-04-23T23:00", end: "2025-04-24T01:00"},

		// --- Two whole endpoints, the form Range.String writes when the ends
		// share no date or no zone. Nothing is inherited between them.
		{in: "2026-08-28 - 2026-08-29", start: "2026-08-28", end: "2026-08-29"},
		{in: "2026-08-28T23:00 - 2026-08-29T01:00", start: "2026-08-28T23:00", end: "2026-08-29T01:00"},
		{in: "2026-08-28T14:00 America/Denver - 2026-08-28T15:00 America/New_York",
			start: "2026-08-28T14:00 America/Denver", end: "2026-08-28T15:00 America/New_York"},
		{in: "TBD America/Denver - TBD America/New_York",
			start: "TBD America/Denver", end: "TBD America/New_York"},
		{in: "T14 - XXXX-08-28T14:30", start: "T14", end: "XXXX-08-28T14:30"},

		// --- Zone -------------------------------------------------------------
		{in: "2026-08-28 America/Denver", start: "2026-08-28 America/Denver"},
		{in: "T14:00 UTC", start: "T14:00 UTC"},
		{in: "TBD America/Denver", start: "TBD America/Denver"},
		{in: "2026-08-28T14:00 America/New_York", start: "2026-08-28T14:00 America/New_York"},
		// The README's first two rows: a complete clock is an instant, and the
		// same value without its seconds is not.
		{in: "2026-08-28T14:00:00.0 America/Denver", start: "2026-08-28T14:00:00.0 America/Denver"},
		// The canonical-form table in the README.
		{in: "2026-08-28T14:30:45.5 America/Denver", start: "2026-08-28T14:30:45.5 America/Denver"},
		{in: "2026-08-28T14:30:45.0", start: "2026-08-28T14:30:45.0"},
		{in: "2026-08-28T14:00 America/Denver", start: "2026-08-28T14:00 America/Denver"},
		// The caller's vocabulary, through WithZoneParser, including a name that
		// contains a space and a value with whitespace after it.
		{in: "April 11, 2026 | 2:00PM - 3:30PM EST", opts: usOpts(),
			start: "2026-04-11T14:00 US/Eastern", end: "2026-04-11T15:30 US/Eastern"},
		{in: "April 11, 2026 | 2:00PM - 3:30PM AZ MST", opts: usOpts(),
			start: "2026-04-11T14:00 US/Arizona", end: "2026-04-11T15:30 US/Arizona"},
		{in: "July 19, 2025 | 2:00PM CT ", opts: usOpts(), start: "2025-07-19T14:00 US/Central"},
	}

	for _, tc := range tests {
		name := tc.name
		if name == "" {
			name = tc.in
		}
		t.Run(name, func(t *testing.T) {
			r, err := ParseRange(tc.in, tc.opts...)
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

// TestCorpusRejects is the boundary of the listing above: shapes near something
// legal that the grammar nonetheless refuses.
func TestCorpusRejects(t *testing.T) {
	tests := []struct {
		name string
		in   string
		opts []Option
	}{
		// Whitespace is not a separator: only a pipe or the clock's T is.
		{"a date and a time with no separator", "8/14/2024\t2:00PM-3:30PM EST", usOpts()},
		{"the same with a space", "2026-08-28 2:00PM", nil},
		{"a slash date with no order given", "10/3/2024", nil},
		{"a season is not a month", "Fall TBD", nil},
		{"an abbreviated month", "Apr 11, 2026", nil},
		{"a two-digit year", "April 11, 26", nil},
		{"an hour of 1-12 with nothing to settle it", "5:00 - 6:30", nil},
		{"24-hour mixed with a meridiem", "13:00 - 3:00 PM", nil},
		{"more than two digits in an hour", "123-456PM", nil},
		{"a day that does not exist", "February 30, 2025", nil},
		{"a wall time the clocks skip", "March 9, 2025 | 2:30 AM MST", usOpts()},
		{"TBD in a canonical slot", "2026-TBD-28", nil},
		{"TBD in a clock slot, which no clock accepts", "August TBD, 2026 | 3:TBD PM", nil},
		{"an unknown fraction", "2026-08-28T14:30:45.XXX", nil},
		{"a zone written unknown", "2026-08-28 TBD", nil},
		// A dash is a range separator only with whitespace on both sides and a
		// whole endpoint after, so it cannot split a date or a zone name.
		{"a dash inside a date", "2026-08-TBD", nil},
		{"a dash with nothing after it", "2026-08-28 - ", nil},
		{"trailing text after the zone", "April 11, 2026 | 2:00PM EST and then some", usOpts()},
		{"nothing at all", "   ", nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseRange(tc.in, tc.opts...); err == nil {
				t.Errorf("ParseRange(%q) succeeded, want an error", tc.in)
			}
		})
	}
}
