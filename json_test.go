package datetime

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
)

// TestJSONRefusesMalformedInput covers the failures on the way in. Both types
// accept two encodings — the canonical string and the flat object — so each has
// two decodes that can fail, plus whatever the value itself turns out to be.
func TestJSONRefusesMalformedInput(t *testing.T) {
	tests := []struct {
		name string
		in   string
		into func() interface{ UnmarshalJSON([]byte) error }
	}{
		{
			name: "DateTime from an unterminated string",
			in:   `"2026-08-28`,
			into: func() interface{ UnmarshalJSON([]byte) error } { return new(DateTime) },
		},
		{
			name: "DateTime from a string the grammar refuses",
			in:   `"Fall TBD"`,
			into: func() interface{ UnmarshalJSON([]byte) error } { return new(DateTime) },
		},
		{
			name: "DateTime from an object with a field of the wrong type",
			in:   `{"year": "twenty twenty six"}`,
			into: func() interface{ UnmarshalJSON([]byte) error } { return new(DateTime) },
		},
		{
			name: "Range from an unterminated string",
			in:   `"2026-08-28T14:00`,
			into: func() interface{ UnmarshalJSON([]byte) error } { return new(Range) },
		},
		{
			name: "Range from a string the grammar refuses",
			in:   `"Fall TBD"`,
			into: func() interface{ UnmarshalJSON([]byte) error } { return new(Range) },
		},
		{
			name: "Range from an object with a field of the wrong type",
			in:   `{"start": 7}`,
			into: func() interface{ UnmarshalJSON([]byte) error } { return new(Range) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.into().UnmarshalJSON([]byte(tc.in)); err == nil {
				t.Errorf("UnmarshalJSON accepted %s", tc.in)
			}
		})
	}
}

// TestDateTimeJSONShape pins the wire format itself, since it is the contract
// other systems are written against.
func TestDateTimeJSONShape(t *testing.T) {
	mt := mustZone(t, "US/Mountain")

	tests := []struct {
		name  string
		parts Parts
		want  string
	}{
		{
			// The example from the design: October 2025 at 15:00 Mountain with
			// the day unknown. Not the first of the month, and not a zeroed day.
			name:  "an unknown day is an absent key",
			parts: Parts{Year: ptr(2025), Month: ptr(10), Hour: ptr(15), Minute: ptr(0), Zone: mt},
			want:  `{"year":2025,"month":10,"hour":15,"minute":0,"zone":"US/Mountain"}`,
		},
		{
			name:  "nothing known is an empty object",
			parts: Parts{},
			want:  `{}`,
		},
		{
			name:  "a zone alone",
			parts: Parts{Zone: mt},
			want:  `{"zone":"US/Mountain"}`,
		},
		{
			// The distinction flat fields exist for: a known zero is not absence.
			name:  "a known zero second is written",
			parts: Parts{Hour: ptr(0), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0)},
			want:  `{"hour":0,"minute":0,"second":0,"nanosecond":0}`,
		},
		{
			name:  "every component",
			parts: Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(14), Minute: ptr(30), Second: ptr(45), Nsec: ptr(500000000), Zone: mt},
			want:  `{"year":2026,"month":8,"day":28,"hour":14,"minute":30,"second":45,"nanosecond":500000000,"zone":"US/Mountain"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustNew(t, tc.parts)
			got, err := json.Marshal(d)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("Marshal() = %s\n           want %s", got, tc.want)
			}

			var back DateTime
			if err := json.Unmarshal(got, &back); err != nil {
				t.Fatalf("Unmarshal(%s): %v", got, err)
			}
			if !back.Equal(d) {
				t.Errorf("round trip changed the value: %v -> %v", d.Fields(), back.Fields())
			}
		})
	}
}

// TestDateTimeJSONAbsenceMeansUnknown covers the rule that makes the format
// readable without knowing this package's elision rules.
func TestDateTimeJSONAbsenceMeansUnknown(t *testing.T) {
	var d DateTime
	if err := json.Unmarshal([]byte(`{"month":10,"year":2025}`), &d); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got, want := d.Fields(), FieldYear|FieldMonth; got != want {
		t.Errorf("Fields() = %v, want %v", got, want)
	}
	if _, ok := d.Zone(); ok {
		t.Errorf("a zone appeared from nowhere")
	}

	// An absent second and a zero second are different values.
	var absent, zero DateTime
	if err := json.Unmarshal([]byte(`{"hour":1,"minute":0}`), &absent); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"hour":1,"minute":0,"second":0}`), &zero); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if absent.Equal(zero) {
		t.Errorf("an absent second and a zero second decoded to the same value")
	}
}

// TestJSONAcceptsTheCanonicalString covers the other input form, and the reason
// it is the canonical form rather than the whole grammar.
func TestJSONAcceptsTheCanonicalString(t *testing.T) {
	var d DateTime
	if err := json.Unmarshal([]byte(`"2026-08-28T14:00 America/Denver"`), &d); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got, want := d.String(), "2026-08-28T14:00 America/Denver"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	var r Range
	if err := json.Unmarshal([]byte(`"2026-08-28T23:00 America/Denver - 2026-08-29T01:00 America/Denver"`), &r); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got, want := r.End().String(), "2026-08-29T01:00 America/Denver"; got != want {
		t.Errorf("end = %q, want %q", got, want)
	}

	// Text needing options cannot arrive this way, there being no way to pass
	// them: a slash date wants WithDateOrder, an abbreviation wants a resolver.
	for _, in := range []string{`"10/3/2024"`, `"April 11, 2026 | 2:00PM AZ-MST"`} {
		var d DateTime
		if err := json.Unmarshal([]byte(in), &d); err == nil {
			t.Errorf("Unmarshal(%s) succeeded; it cannot receive options", in)
		}
	}
}

// TestSomeAbbreviationsAreRealZoneNames pins a trap in tzdata rather than in this
// package: EST, MST and HST are IANA names, so they resolve with no resolver
// supplied — as fixed offsets that never observe daylight saving. EST is not
// US/Eastern, and a caller who means the latter has to say so through
// WithZoneParser.
func TestSomeAbbreviationsAreRealZoneNames(t *testing.T) {
	d, err := Parse("2026-08-28T14:00:00.0 EST")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	z, _ := d.Zone()
	if z.Name() != "EST" {
		t.Fatalf("zone = %q, want EST kept verbatim", z.Name())
	}

	eastern, err := Parse("2026-08-28T14:00:00.0 US/Eastern")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// August, so US/Eastern is on daylight time and EST is not: the same wall
	// clock is a different instant.
	a, err := d.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	b, err := eastern.Instant()
	if err != nil {
		t.Fatalf("Instant: %v", err)
	}
	if a.Equal(b) {
		t.Errorf("EST and US/Eastern gave the same instant in August")
	}
}

// TestJSONRefusesWhatNewRefuses checks that decoding is not a way around the
// constructors.
func TestJSONRefusesWhatNewRefuses(t *testing.T) {
	for _, in := range []string{
		`{"month":13}`,
		`{"month":2,"day":30}`,
		`{"hour":24}`,
		`{"zone":"Local"}`,
		`{"zone":"Nowhere/Nothing"}`,
		`{"year":2025,"month":3,"day":9,"hour":2,"minute":30,"second":0,"nanosecond":0,"zone":"America/Denver"}`,
	} {
		var d DateTime
		if err := json.Unmarshal([]byte(in), &d); err == nil {
			t.Errorf("Unmarshal(%s) succeeded, want an error", in)
		}
	}
}

// TestRangeJSONShape pins the span form, including when end is written.
func TestRangeJSONShape(t *testing.T) {
	den := mustZone(t, "America/Denver")

	single := NewRange(mustNew(t, Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Zone: den}), DateTime{})
	got, err := json.Marshal(single)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	const wantSingle = `{"start":{"year":2026,"month":8,"day":28,"zone":"America/Denver"}}`
	if string(got) != wantSingle {
		t.Errorf("Marshal() = %s\n           want %s", got, wantSingle)
	}

	// start is written even when empty: {} and {"start":{}} must not be two
	// spellings of one value.
	got, err = json.Marshal(Range{})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(got) != `{"start":{}}` {
		t.Errorf("Marshal(Range{}) = %s, want {\"start\":{}}", got)
	}

	// An explicit empty end says what an absent end says.
	var fromEmpty, fromAbsent Range
	if err := json.Unmarshal([]byte(`{"start":{"year":2026},"end":{}}`), &fromEmpty); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"start":{"year":2026}}`), &fromAbsent); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !fromEmpty.Equal(fromAbsent) {
		t.Errorf(`"end":{} and an absent end decoded differently`)
	}
	if !fromEmpty.End().IsZero() {
		t.Errorf("end is not zero")
	}
}

// TestRangeJSONKeepsTwoDates covers what a format factoring out a shared date
// would lose: a span crossing midnight ends on the following day, and both dates
// are stored.
func TestRangeJSONKeepsTwoDates(t *testing.T) {
	r, err := ParseRange("April 23, 2025 | 11:00 PM - 1:00 AM EST", usOpts()...)
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.Contains(string(b), `"day":24`) {
		t.Errorf("the end's own date is missing from %s", b)
	}
	var back Range
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !back.Equal(r) {
		t.Errorf("round trip changed the span")
	}
}

// TestJSONNullIsANoOp follows the convention Unmarshal itself sets.
func TestJSONNullIsANoOp(t *testing.T) {
	d := mustNew(t, Parts{Year: ptr(2026)})
	if err := json.Unmarshal([]byte("null"), &d); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got, want := d.Fields(), FieldYear; got != want {
		t.Errorf("null changed the value: Fields() = %v, want %v", got, want)
	}

	r := NewRange(d, DateTime{})
	if err := json.Unmarshal([]byte("null"), &r); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if r.IsZero() {
		t.Errorf("null emptied the span")
	}
}

// TestJSONRoundTripEveryShape sweeps the field masks, so a combination nobody
// listed still has to survive the wire.
func TestJSONRoundTripEveryShape(t *testing.T) {
	zones := []Zone{{}, mustZone(t, "America/Denver"), mustZone(t, "UTC")}
	rng := rand.New(rand.NewSource(1))

	// The counter is an int: Fields is a uint8 and FieldsAll is 255, so a
	// Fields-typed loop wraps to zero instead of ending.
	for m := 0; m <= int(FieldsAll); m++ {
		mask := Fields(m)
		var p Parts
		if mask&FieldYear != 0 {
			p.Year = ptr(2026)
		}
		if mask&FieldMonth != 0 {
			p.Month = ptr(8)
		}
		if mask&FieldDay != 0 {
			p.Day = ptr(28)
		}
		if mask&FieldHour != 0 {
			p.Hour = ptr(14)
		}
		if mask&FieldMinute != 0 {
			p.Minute = ptr(30)
		}
		if mask&FieldSecond != 0 {
			p.Second = ptr(45)
		}
		if mask&FieldNanosecond != 0 {
			p.Nsec = ptr(500000000)
		}
		if mask&FieldZone != 0 {
			p.Zone = zones[1+rng.Intn(len(zones)-1)]
		}
		d := mustNew(t, p)

		b, err := json.Marshal(d)
		if err != nil {
			t.Fatalf("mask %v: Marshal: %v", mask, err)
		}
		var back DateTime
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("mask %v: Unmarshal(%s): %v", mask, b, err)
		}
		if !back.Equal(d) {
			t.Fatalf("mask %v: round trip through %s changed the value", mask, b)
		}
		if back.Fields() != mask {
			t.Fatalf("mask %v: came back as %v", mask, back.Fields())
		}
	}
}
