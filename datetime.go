// Package datetime represents dates and times whose components may be
// individually unknown.
//
// A DateTime holds civil fields — year, month, day, hour, minute, second,
// nanosecond — and a named time zone, each known or unknown independently. It is
// not an instant.
//
// The type does not invent missing components. Instant reports what is missing
// rather than assuming midnight; converting a date without a time between zones
// requires the caller to supply the assumed time of day; and a wall clock that
// does not exist in its zone is rejected rather than adjusted.
package datetime

import (
	"fmt"
	"time"
)

// DateTime is a civil date and time with independently known components.
//
// The zero value has no components set: it means "nothing known", not midnight
// on some default date. Fields reports what is present.
//
// Its fields are unexported, so every value comes through a constructor.
//
// It is deliberately not comparable: holding a Zone makes == and != compile
// errors. Use Equal, which explains why.
type DateTime struct {
	y, m, d        int
	hh, mm, ss, ns int
	zone           Zone
	fields         Fields
}

// Unknown returns a DateTime with nothing known. It is the zero value, named.
func Unknown() DateTime { return DateTime{} }

// Fields returns the set of components this value carries.
func (d DateTime) Fields() Fields { return d.fields }

// Has reports whether every field in f is set.
func (d DateTime) Has(f Fields) bool { return d.fields.Has(f) }

// Missing returns the fields of f that are not set. Errors about
// underspecified values should be built from it.
func (d DateTime) Missing(f Fields) Fields { return d.fields.Missing(f) }

// IsZero reports whether nothing is known.
func (d DateTime) IsZero() bool { return d.fields == 0 }

// Year returns the year, and whether it is known.
func (d DateTime) Year() (int, bool) { return d.y, d.fields&FieldYear != 0 }

// Month returns the month, and whether it is known.
func (d DateTime) Month() (time.Month, bool) {
	return time.Month(d.m), d.fields&FieldMonth != 0
}

// Day returns the day of the month, and whether it is known.
func (d DateTime) Day() (int, bool) { return d.d, d.fields&FieldDay != 0 }

// Hour returns the hour, and whether it is known.
func (d DateTime) Hour() (int, bool) { return d.hh, d.fields&FieldHour != 0 }

// Minute returns the minute, and whether it is known.
func (d DateTime) Minute() (int, bool) { return d.mm, d.fields&FieldMinute != 0 }

// Second returns the second, and whether it is known.
func (d DateTime) Second() (int, bool) { return d.ss, d.fields&FieldSecond != 0 }

// Nanosecond returns the nanosecond, and whether it is known. It is separate
// from Second: a value known only to the second must not claim a nanosecond.
func (d DateTime) Nanosecond() (int, bool) { return d.ns, d.fields&FieldNanosecond != 0 }

// Zone returns the time zone, and whether it is known.
func (d DateTime) Zone() (Zone, bool) { return d.zone, d.fields&FieldZone != 0 }

// Equal reports whether d and o carry the same fields with the same values.
//
// It is the only equality this type has, because == does not compile: a Zone is
// not comparable, and holding one makes the whole struct not comparable.
//
// A zone's identity is its name, but a Zone also carries the *time.Location that
// name resolved to, and time.LoadLocation returns a fresh Location on every call
// for every zone but UTC. == would compare that pointer too, so two values that
// Equal reports identical would compare unequal whenever their zones were loaded
// separately — while still agreeing with Equal on UTC, the zone the tests are
// written in. That is an operator that passes under test and is wrong in
// production, which is worse than one that never works at all.
func (d DateTime) Equal(o DateTime) bool {
	return d.fields == o.fields &&
		d.y == o.y && d.m == o.m && d.d == o.d &&
		d.hh == o.hh && d.mm == o.mm && d.ss == o.ss && d.ns == o.ns &&
		d.zone.name == o.zone.name
}

// Only returns d restricted to the fields in f.
//
// It is an intersection, not an assertion: asking for a field d does not have
// yields fewer fields rather than an error, so Only(FieldZone) on a value with no
// zone returns Unknown(). It never adds a field, and cannot fail.
//
// A mask that leaves a gap, such as keeping the minute while dropping the hour,
// is allowed: the type can hold it, though In and InAt refuse to convert it.
func (d DateTime) Only(f Fields) DateTime {
	out := DateTime{fields: d.fields & f}
	if out.fields&FieldYear != 0 {
		out.y = d.y
	}
	if out.fields&FieldMonth != 0 {
		out.m = d.m
	}
	if out.fields&FieldDay != 0 {
		out.d = d.d
	}
	if out.fields&FieldHour != 0 {
		out.hh = d.hh
	}
	if out.fields&FieldMinute != 0 {
		out.mm = d.mm
	}
	if out.fields&FieldSecond != 0 {
		out.ss = d.ss
	}
	if out.fields&FieldNanosecond != 0 {
		out.ns = d.ns
	}
	if out.fields&FieldZone != 0 {
		out.zone = d.zone
	}
	return out
}

// With returns d widened by the fields of o.
//
// It combines two partial descriptions of one value, and errors on any component
// set on both sides with different values, the zone included.
//
// It also errors where the combination cannot exist, even though each side can.
// February 29 with no year is legal until a year arrives to disprove it, so
// merging one with 2027 is an error rather than a value the type says is
// impossible.
//
// A caller that wants one side to win says so by narrowing first, which cannot
// error because it leaves nothing set on both sides:
//
//	d.With(o.Only(d.Missing(FieldsAll)))
func (d DateTime) With(o DateTime) (DateTime, error) {
	out := d
	for _, c := range []struct {
		field  Fields
		mine   *int
		theirs int
	}{
		{FieldYear, &out.y, o.y},
		{FieldMonth, &out.m, o.m},
		{FieldDay, &out.d, o.d},
		{FieldHour, &out.hh, o.hh},
		{FieldMinute, &out.mm, o.mm},
		{FieldSecond, &out.ss, o.ss},
		{FieldNanosecond, &out.ns, o.ns},
	} {
		if o.fields&c.field == 0 {
			continue
		}
		if d.fields&c.field != 0 {
			if *c.mine != c.theirs {
				return DateTime{}, fmt.Errorf("datetime: cannot merge: %s is %d on one side and %d on the other",
					c.field, *c.mine, c.theirs)
			}
			continue
		}
		*c.mine = c.theirs
		out.fields |= c.field
	}

	if o.fields&FieldZone != 0 {
		switch {
		case d.fields&FieldZone == 0:
			out.zone = o.zone
			out.fields |= FieldZone
		case d.zone.name != o.zone.name:
			return DateTime{}, fmt.Errorf("datetime: cannot merge: zone is %q on one side and %q on the other",
				d.zone.name, o.zone.name)
		}
	}

	// Two values that are each possible can combine into one that is not: a
	// February 29 with no year is legal until a year arrives to disprove it. This
	// is the only operation that can compose an impossible value out of possible
	// ones, Only being able to remove fields but never add them.
	if err := out.validate(); err != nil {
		return DateTime{}, err
	}
	return out, nil
}

// Instant returns the moment d denotes.
//
// It requires every field: the whole date, the whole clock including nanosecond,
// and a zone. With less than that the moment is not determined, and Instant
// reports what is missing. To resolve a date with no time of day, see InAt.
//
// When the wall time occurs twice, as 01:30 does on 2025-11-02 in America/Denver
// where a fall-back transition repeats the 01:00 hour, Instant returns the
// earlier of the two: the one still on the pre-transition offset.
//
// The opposite transition needs no rule here, because a wall time that never
// occurred cannot be constructed. See Wall.
func (d DateTime) Instant() (time.Time, error) {
	if missing := d.Missing(FieldsAll); missing != 0 {
		return time.Time{}, fmt.Errorf("datetime: no instant: %s unknown", missing)
	}
	got := resolve(d.y, time.Month(d.m), d.d, d.hh, d.mm, d.ss, d.ns, d.zone.loc)
	if len(got) == 0 {
		// Unreachable via the constructors, which reject nonexistent wall
		// times. Reachable only if tzdata changed under a stored value.
		return time.Time{}, fmt.Errorf("datetime: %04d-%02d-%02d %02d:%02d:%02d does not exist in %s",
			d.y, d.m, d.d, d.hh, d.mm, d.ss, d.zone.name)
	}
	return got[0], nil
}
