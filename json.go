package datetime

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// jsonDateTime is the wire form: one optional field per Fields bit, named for its
// component.
//
// A key is present exactly when the component is known, so a reader recovers the
// mask by asking which keys exist. That is the reason for flat fields rather than
// a single string: the canonical form encodes the mask positionally, and reading
// it back means implementing segment-versus-component elision in every consumer,
// forever, whereas "day" in obj cannot drift from rules it does not depend on.
//
// omitempty on a pointer omits only nil, so a known zero survives: "second":0 and
// an absent second are different facts and stay different on the wire.
type jsonDateTime struct {
	Year       *int    `json:"year,omitempty"`
	Month      *int    `json:"month,omitempty"`
	Day        *int    `json:"day,omitempty"`
	Hour       *int    `json:"hour,omitempty"`
	Minute     *int    `json:"minute,omitempty"`
	Second     *int    `json:"second,omitempty"`
	Nanosecond *int    `json:"nanosecond,omitempty"`
	Zone       *string `json:"zone,omitempty"`
}

// MarshalJSON writes d as an object holding one field per known component.
// Absence means unknown, uniformly, including the zone.
//
//	{"year":2025,"month":10,"hour":15,"minute":0,"zone":"US/Mountain"}
//
// That value is October 2025 at 15:00 Mountain with the day unknown — not the
// first of the month, and not a zeroed day. A value with nothing known is {}.
//
// Nothing is normalized: no conversion to UTC, no rewriting of the zone. What was
// held is what is written.
func (d DateTime) MarshalJSON() ([]byte, error) {
	p := d.Parts()
	w := jsonDateTime{
		Year: p.Year, Month: p.Month, Day: p.Day,
		Hour: p.Hour, Minute: p.Minute, Second: p.Second, Nanosecond: p.Nsec,
	}
	if !p.Zone.IsZero() {
		name := p.Zone.Name()
		w.Zone = &name
	}
	return json.Marshal(w)
}

// UnmarshalJSON reads either the object MarshalJSON writes or a bare string in
// the canonical form — whatever String emits. Anything else is a decode error.
//
// The string case is deliberately the canonical form and not the whole grammar,
// because there is no way to pass options here: a slash date would need
// WithDateOrder and a zone abbreviation would need WithZoneParser. The
// option-free part of the grammar is exactly the canonical form, so text needing
// options has to arrive through Parse, where the caller can supply them.
//
// Values are checked as though built by New, so an impossible one is refused
// rather than stored.
func (d *DateTime) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		got, err := Parse(s)
		if err != nil {
			return err
		}
		*d = got
		return nil
	}

	got, err := fromJSONObject(b)
	if err != nil {
		return err
	}
	*d = got
	return nil
}

// fromJSONObject decodes the object MarshalJSON writes, and only that. The
// check on the first byte is what refuses null, which json.Unmarshal would
// otherwise take for an empty object.
func fromJSONObject(b []byte) (DateTime, error) {
	if len(b) == 0 || b[0] != '{' {
		return DateTime{}, fmt.Errorf("datetime: not a JSON object: %.20q", b)
	}
	var w jsonDateTime
	if err := json.Unmarshal(b, &w); err != nil {
		return DateTime{}, err
	}
	p := Parts{
		Year: w.Year, Month: w.Month, Day: w.Day,
		Hour: w.Hour, Minute: w.Minute, Second: w.Second, Nsec: w.Nanosecond,
	}
	if w.Zone != nil {
		z, err := LoadZone(*w.Zone)
		if err != nil {
			return DateTime{}, err
		}
		p.Zone = z
	}
	return New(p)
}

// jsonRange is the wire form of a span. Each end is an ordinary DateTime object
// and nothing is factored out, the two ends not always agreeing: a span crossing
// midnight ends on the following day.
type jsonRange struct {
	Start DateTime  `json:"start"`
	End   *DateTime `json:"end,omitempty"`
}

// MarshalJSON writes r as its two ends.
//
//	{"start":{"year":2026,"month":8,"day":28,"hour":23,"minute":0,"zone":"America/Denver"},
//	 "end":{"year":2026,"month":8,"day":29,"hour":1,"minute":0,"zone":"America/Denver"}}
//
// end is omitted when the span holds a single time, matching End().IsZero().
// start is always written, even when empty: an absent end carries meaning, while
// omitting an empty start would only make {} and {"start":{}} two spellings of
// one value.
func (r Range) MarshalJSON() ([]byte, error) {
	w := jsonRange{Start: r.start}
	if !r.end.IsZero() {
		end := r.end
		w.End = &end
	}
	return json.Marshal(w)
}

// UnmarshalJSON reads either the object MarshalJSON writes or a bare string in
// the form Range.String emits. An explicit "end":{} says what an absent end says
// and yields the same value.
func (r *Range) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		got, err := ParseRange(s)
		if err != nil {
			return err
		}
		*r = got
		return nil
	}

	var w jsonRange
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	out := Range{start: w.Start}
	if w.End != nil {
		out.end = *w.End
	}
	*r = out
	return nil
}
