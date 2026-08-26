package datetime

import (
	"fmt"
	"time"
)

// TimeOfDay is an assumed wall-clock time, supplied by the caller to InAt.
type TimeOfDay struct {
	Hour       int
	Minute     int
	Second     int
	Nanosecond int
}

// clockPrefix reports how many clock fields d carries and whether they form a
// prefix of hour, minute, second, nanosecond.
func (d DateTime) clockPrefix() (n int, ok bool) {
	order := []Fields{FieldHour, FieldMinute, FieldSecond, FieldNanosecond}
	for _, f := range order {
		if d.fields&f == 0 {
			break
		}
		n++
	}
	for _, f := range order[n:] {
		if d.fields&f != 0 {
			return n, false
		}
	}
	return n, true
}

// In converts d into dest.
//
// It requires the whole date, a zone, and at least the hour, and d's clock
// fields must form a prefix. It returns exactly d's fields: the conversion
// neither gains nor loses a component.
//
// It errors when the offset difference between the two zones is finer than d's
// clock: converting {2025-04-23, hour 9, Australia/Sydney} to Asia/Kathmandu
// would land on 04:45, which an hour-precision value cannot express.
//
// A date with no time of day cannot be converted at all. See InAt.
func (d DateTime) In(dest Zone) (DateTime, error) {
	if missing := d.Missing(FieldsDate | FieldZone); missing != 0 {
		return DateTime{}, fmt.Errorf("datetime: cannot convert: %s unknown", missing)
	}
	if d.fields&FieldHour == 0 {
		return DateTime{}, fmt.Errorf("datetime: %s has no time of day; use InAt with an assumed time", d)
	}
	n, ok := d.clockPrefix()
	if !ok {
		return DateTime{}, fmt.Errorf("datetime: %s has a gap in its clock; only hour, hour:minute, "+
			"hour:minute:second and a full clock can be converted", d)
	}
	if dest.IsZero() {
		return DateTime{}, fmt.Errorf("datetime: cannot convert to an unknown zone")
	}

	// Converting to the same zone is a no-op. Identity is the zone name, so two
	// spellings of one tzdata zone are distinct here.
	if d.zone.name == dest.name {
		return d, nil
	}

	// The unknown tail is already zero, which serves to obtain an instant; the
	// result is narrowed back to d's fields below.
	got := resolve(d.y, time.Month(d.m), d.d, d.hh, d.mm, d.ss, d.ns, d.zone.loc)
	if len(got) == 0 {
		return DateTime{}, fmt.Errorf("datetime: %s does not exist in %s", d, d.zone.name)
	}
	t := got[0].In(dest.loc)

	out := DateTime{
		y: t.Year(), m: int(t.Month()), d: t.Day(),
		hh: t.Hour(), mm: t.Minute(), ss: t.Second(), ns: t.Nanosecond(),
		zone:   dest,
		fields: FieldsAll,
	}

	// Components below d's precision must be zero in the result, or the offset
	// difference was finer than d could express.
	rest := [4]int{out.hh, out.mm, out.ss, out.ns}
	for i := n; i < 4; i++ {
		if rest[i] != 0 {
			return DateTime{}, fmt.Errorf("datetime: cannot convert %s to %s: the offset difference is "+
				"finer than the value's precision", d, dest.Name())
		}
	}

	// A conversion eastward across the end of the range leaves it: 9999-12-31
	// late in the day becomes year 10000 somewhere far enough east, and the year
	// slot cannot write that.
	res := out.Only(d.fields)
	if err := res.validate(); err != nil {
		return DateTime{}, err
	}
	return res, nil
}

// InAt converts d into dest, using anchor as the assumed time of day in d's own
// zone.
//
// It requires the whole date and a zone, and requires the clock to be entirely
// unknown: any clock field is an error, because a value that carries a time does
// not need an assumed one, and a value carrying part of a clock is a gap no
// source produces. Use In for those.
//
// The result carries exactly d's fields — the date, in dest, with no clock. The
// anchor determines which day that is and never appears in the output.
//
// anchor is supplied by the caller and has no default: at +10:00 against US
// Mountain, any anchor before 16:00 moves every value back a day.
//
// It must be a real time in d's zone on that date. On a spring-forward day an
// anchor of 02:30 never occurred, and InAt errors. An anchor that occurs twice
// resolves to the earlier, as Instant does.
func (d DateTime) InAt(dest Zone, anchor TimeOfDay) (DateTime, error) {
	if missing := d.Missing(FieldsDate | FieldZone); missing != 0 {
		return DateTime{}, fmt.Errorf("datetime: cannot convert: %s unknown", missing)
	}
	if d.fields&FieldsClock != 0 {
		return DateTime{}, fmt.Errorf("datetime: %s already has a time of day; use In", d)
	}
	if dest.IsZero() {
		return DateTime{}, fmt.Errorf("datetime: cannot convert to an unknown zone")
	}

	if d.zone.name == dest.name {
		return d, nil
	}

	got := resolve(d.y, time.Month(d.m), d.d,
		anchor.Hour, anchor.Minute, anchor.Second, anchor.Nanosecond, d.zone.loc)
	if len(got) == 0 {
		return DateTime{}, fmt.Errorf("datetime: the anchor %02d:%02d:%02d does not exist in %s on %s",
			anchor.Hour, anchor.Minute, anchor.Second, d.zone.name, d.formatDate())
	}
	t := got[0].In(dest.loc)

	out := DateTime{
		y: t.Year(), m: int(t.Month()), d: t.Day(),
		zone:   dest,
		fields: FieldsDate | FieldZone,
	}
	res := out.Only(d.fields)
	if err := res.validate(); err != nil {
		return DateTime{}, err
	}
	return res, nil
}
