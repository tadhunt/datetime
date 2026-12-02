package datetime

import "time"

// offsetReference is the fixed instant at which a zone's offset is sampled when
// ordering two values that have no year. It must not be the current time, or the
// order would change as zones change their rules.
var offsetReference = time.Unix(0, 0)

// Compare returns -1 if d sorts before o, +1 if d sorts after o, and 0 if the
// two sort equally. It is a valid ordering for sort.SliceStable and
// slices.SortStableFunc over values of any precision in any zones.
//
// A value is PLACEABLE if it has both a year and a zone — enough to say when it
// happened. Otherwise it sits on no timeline, and Compare will not invent a
// position for it. Which comparison runs depends on the pair; the three cases
// are alternatives, not stages:
//
//	one placeable, one not   the unplaceable value sorts first
//	both placeable           compare the earliest instant each could denote
//	neither placeable        compare raw fields, coarsest to finest
//
// ONE PLACEABLE, ONE NOT. The unplaceable value sorts first. Classifying the
// pair reads which fields are set — a year and a zone — but past that, no
// field's value is compared, not even the years. The unplaceable value has no
// position on the timeline, so there is nothing to interleave it against.
//
//	{2030-01-01, no zone}  <  {1990-01-01, America/Denver}
//
// BOTH PLACEABLE. Each value is reduced to the instant its interval begins at:
// unset month, day, hour, minute, second and nanosecond take their minimum,
// resolved in the value's own zone, and the result compared as an absolute
// instant. Both values land in that one frame.
//
//	{2025-04-23 09:00, Australia/Sydney}  ->  2025-04-22 23:00 UTC
//	{2025-04-23,       Australia/Sydney}  ->  2025-04-22 14:00 UTC
//	{2025-10,          Australia/Sydney}  ->  2025-09-30 14:00 UTC
//
// Values that begin at the same instant are separated by walking each value's
// own fields, coarsest to finest, and taking the first position where one has
// the field set and the other does not; the value without it sorts first. Only
// set-ness is read there, so which zone a value is expressed in does not matter.
// In one zone:
//
//	{2025-10} < {2025-10-01} < {2025-10-01 00:00} < {2025-10-01 00:00:00.0}
//
// NEITHER PLACEABLE. No timeline exists for either value, so nothing here is
// chronological and none of it can be. Walk year, month, day, hour, minute,
// second, nanosecond, then zone. At each field: if exactly one value has it set,
// that value sorts second; if both have it set and they differ, they decide;
// otherwise move to the next field.
//
// Zone is reached only when both values are yearless and every other field
// matched. It compares by UTC offset, larger first, taken at a fixed reference
// instant.
//
// Values that no rule separates compare 0, and a stable sort leaves those in
// input order.
//
//	{2025-04-23 23:00, Australia/Sydney}  <  {2025-04-23 10:00, America/Denver}
//	    chronological, not wall clock: 13:00Z precedes 16:00Z
//
//	{2025-04-24, Australia/Sydney}        <  {2025-04-23 20:00, America/Denver}
//	    a Sydney day begins before the previous evening in Denver
//
// The key is an interval start, so the date a value sorts under is not always
// the date it displays: 09:00 on 23 April in Australia/Sydney sorts under
// 22 April, because that is when it happens in UTC.
//
// Compare is an ordering, not a claim that one value occurred before another.
//
// A database reproduces it by comparing the bytes SortKey returns.
func (d DateTime) Compare(o DateTime) int {
	dp, op := d.placeable(), o.placeable()

	switch {
	case dp && !op:
		return 1
	case !dp && op:
		return -1
	case dp && op:
		di, oi := d.intervalStart(), o.intervalStart()
		switch {
		case di.Before(oi):
			return -1
		case oi.Before(di):
			return 1
		}
		return compareSpecificity(d.fields, o.fields)
	}
	return compareUnplaceable(d, o)
}

// placeable reports whether d can be put on a timeline at all, which needs a
// year and a zone.
func (d DateTime) placeable() bool {
	return d.fields&FieldYear != 0 && d.fields&FieldZone != 0
}

// intervalStart returns the earliest instant d could denote: unset components
// take their minimum, resolved in d's own zone. d must be placeable.
//
// It is the earliest instant whose local rendering is at or after that minimum
// wall time. Where the clocks skip the minimum — {2025-03-09, hour 2,
// America/Denver} fills to 02:00, which does not occur — that is the instant the
// gap ends. Elsewhere every candidate renders exactly the minimum, so it is the
// earliest of them.
func (d DateTime) intervalStart() time.Time {
	m, day := 1, 1
	if d.fields&FieldMonth != 0 {
		m = d.m
	}
	if d.fields&FieldDay != 0 {
		day = d.d
	}
	// Unset clock components are already zero, which is their minimum.
	w := time.Date(d.y, time.Month(m), day, d.hh, d.mm, d.ss, d.ns, time.UTC)

	var best, earliest time.Time
	for _, offset := range offsetsNear(w, d.zone.loc) {
		c := w.Add(-time.Duration(offset) * time.Second)
		if earliest.IsZero() || c.Before(earliest) {
			earliest = c
		}
		if civilOf(c.In(d.zone.loc)).Before(w) {
			continue
		}
		if best.IsZero() || c.Before(best) {
			best = c
		}
	}
	if best.IsZero() {
		// No candidate reaches the target wall time.
		return earliest
	}
	return best
}

// civilOf reinterprets t's wall-clock fields as UTC, so that two wall clocks can
// be compared without their zones taking part.
func civilOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(),
		t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

// compareSpecificity orders two field sets by which components they carry,
// walking coarsest to finest and taking the first position where one has a field
// the other lacks; the one lacking it sorts first. It reads which fields are set,
// not how many.
func compareSpecificity(a, b Fields) int {
	for _, fn := range fieldNames {
		av, bv := a&fn.field != 0, b&fn.field != 0
		switch {
		case av == bv:
			continue
		case !av:
			return -1
		default:
			return 1
		}
	}
	return 0
}

// compareUnplaceable orders two values neither of which sits on a timeline.
func compareUnplaceable(d, o DateTime) int {
	for _, c := range []struct {
		field Fields
		a, b  int
	}{
		{FieldYear, d.y, o.y},
		{FieldMonth, d.m, o.m},
		{FieldDay, d.d, o.d},
		{FieldHour, d.hh, o.hh},
		{FieldMinute, d.mm, o.mm},
		{FieldSecond, d.ss, o.ss},
		{FieldNanosecond, d.ns, o.ns},
	} {
		ds, os := d.fields&c.field != 0, o.fields&c.field != 0
		switch {
		case ds && os:
			if c.a != c.b {
				if c.a < c.b {
					return -1
				}
				return 1
			}
		case ds != os:
			if !ds {
				return -1
			}
			return 1
		}
	}

	dz, oz := d.fields&FieldZone != 0, o.fields&FieldZone != 0
	switch {
	case dz && oz:
		da, ob := referenceOffset(d.zone), referenceOffset(o.zone)
		switch {
		case da > ob: // a larger offset puts the same wall clock earlier
			return -1
		case da < ob:
			return 1
		}
	case dz != oz:
		if !dz {
			return -1
		}
		return 1
	}
	return 0
}

// referenceOffset returns z's UTC offset in seconds at offsetReference, the
// offset by which yearless values are ordered.
func referenceOffset(z Zone) int {
	_, offset := offsetReference.In(z.loc).Zone()
	return offset
}
