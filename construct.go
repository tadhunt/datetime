package datetime

import (
	"fmt"
	"time"
)

// Parts describes a DateTime by its components. A nil pointer means the
// component is unknown; the zero Zone means the zone is unknown.
//
// The numeric fields are pointers because zero is a legal year, hour, minute,
// second and nanosecond, so the zero value cannot stand for absence. Ptr fills
// one without a temporary: Parts{Year: Ptr(2026)}.
//
// Zone needs no such marker, since LoadZone never returns an empty name.
//
// Holding a Zone makes Parts not comparable, so == and != are compile errors.
// They were never useful here anyway: the numeric fields are pointers, which ==
// compares by address rather than by value.
type Parts struct {
	Year   *int
	Month  *int
	Day    *int
	Hour   *int
	Minute *int
	Second *int
	Nsec   *int
	Zone   Zone
}

// Ptr returns a pointer to v, for filling the optional fields of Parts. Go has
// no address-of for a literal, so Parts{Year: &2026} does not compile.
func Ptr[T any](v T) *T { return &v }

// New builds a DateTime from whichever components are present.
//
// It rejects values that are impossible given what is known, and only those:
// February 30 is rejected whatever the year, while February 29 with no year is
// accepted, because it cannot be disproved. Nothing is normalized.
func New(p Parts) (DateTime, error) {
	var d DateTime

	set := func(field Fields, dst *int, src *int) {
		if src != nil {
			*dst = *src
			d.fields |= field
		}
	}
	set(FieldYear, &d.y, p.Year)
	set(FieldMonth, &d.m, p.Month)
	set(FieldDay, &d.d, p.Day)
	set(FieldHour, &d.hh, p.Hour)
	set(FieldMinute, &d.mm, p.Minute)
	set(FieldSecond, &d.ss, p.Second)
	set(FieldNanosecond, &d.ns, p.Nsec)
	if !p.Zone.IsZero() {
		d.zone = p.Zone
		d.fields |= FieldZone
	}

	if err := d.validate(); err != nil {
		return DateTime{}, err
	}
	return d, nil
}

// Parts returns d's components, the inverse of New: New(d.Parts()) is Equal to
// d. Use the accessors to read one component and this to read them all.
func (d DateTime) Parts() Parts {
	p := Parts{}
	if d.fields&FieldYear != 0 {
		v := d.y
		p.Year = &v
	}
	if d.fields&FieldMonth != 0 {
		v := d.m
		p.Month = &v
	}
	if d.fields&FieldDay != 0 {
		v := d.d
		p.Day = &v
	}
	if d.fields&FieldHour != 0 {
		v := d.hh
		p.Hour = &v
	}
	if d.fields&FieldMinute != 0 {
		v := d.mm
		p.Minute = &v
	}
	if d.fields&FieldSecond != 0 {
		v := d.ss
		p.Second = &v
	}
	if d.fields&FieldNanosecond != 0 {
		v := d.ns
		p.Nsec = &v
	}
	if d.fields&FieldZone != 0 {
		p.Zone = d.zone
	}
	return p
}

// Day returns a calendar date with no time of day.
func Day(y int, m time.Month, day int, z Zone) (DateTime, error) {
	mi, di := int(m), day
	return New(Parts{Year: &y, Month: &mi, Day: &di, Zone: z})
}

// YearMonth returns a month with no day and no time of day.
func YearMonth(y int, m time.Month, z Zone) (DateTime, error) {
	mi := int(m)
	return New(Parts{Year: &y, Month: &mi, Zone: z})
}

// Wall returns a DateTime with every date and clock field set, in zone z.
//
// It returns an error if that wall time does not exist in z on that date. Clocks
// in America/Denver jump from 02:00 to 03:00 on 2025-03-09, so 02:30 that day
// never occurred and is rejected rather than adjusted.
//
// A wall time that occurs twice is not an error. See Instant.
func Wall(y int, m time.Month, day, hh, mm, ss, ns int, z Zone) (DateTime, error) {
	mi := int(m)
	return New(Parts{
		Year: &y, Month: &mi, Day: &day,
		Hour: &hh, Minute: &mm, Second: &ss, Nsec: &ns,
		Zone: z,
	})
}

// FromInstant expresses t in zone z, with every component known.
//
// It converts rather than relabels. A time.Time is an absolute instant and its
// Location is only a lens on it, so t's own zone does not affect the result: the
// components are the ones z would show for that moment.
//
// It errors on the zero Zone, since an instant has no components until something
// says where to read it, and on a year outside 0-9999, which a time.Time can hold
// and this type cannot: the canonical form writes exactly four year digits, so a
// wider one would not parse back. Both go through the same validate every other
// value does, rather than being checked here where they could drift from it.
//
// It does not survive a round trip through a daylight-saving fold. A wall clock
// that occurs twice is stored once, and Instant returns the earlier of the two,
// so an instant taken from the later occurrence does not come back. Hold on to
// the time.Time where the exact moment matters.
//
// This is the only function that accepts a time.Time. To drop components
// afterwards, narrow the result:
//
//	d, err := FromInstant(t, z)
//	if err != nil {
//		return err
//	}
//	date := d.Only(FieldsDate | FieldZone)
func FromInstant(t time.Time, z Zone) (DateTime, error) {
	if z.IsZero() {
		return DateTime{}, fmt.Errorf("datetime: cannot express an instant without a zone")
	}
	t = t.In(z.loc)
	out := DateTime{
		y: t.Year(), m: int(t.Month()), d: t.Day(),
		hh: t.Hour(), mm: t.Minute(), ss: t.Second(), ns: t.Nanosecond(),
		zone:   z,
		fields: FieldsAll,
	}
	if err := out.validate(); err != nil {
		return DateTime{}, err
	}
	return out, nil
}

// Now returns the present moment expressed in zone z, with every component known.
//
// It is the only function in this package that reads the system clock, and the
// only ambient dependency in it at all — LoadZone refuses "Local" for the same
// reason this one is worth thinking about before reaching for. Code whose
// behaviour at a boundary matters, a pay period or a billing cut-off, should hold
// its own clock and call FromInstant, so that the boundary can be tested.
//
// It errors on the zero Zone, there being no components to read without one.
//
// To keep only today's date:
//
//	d, err := Now(z)
//	if err != nil {
//		return err
//	}
//	today := d.Only(FieldsDate | FieldZone)
func Now(z Zone) (DateTime, error) {
	return FromInstant(time.Now(), z)
}

// daysInMonth returns the length of month m. With the year unknown, February
// returns 29, since a leap year cannot be ruled out.
func daysInMonth(m time.Month, y int, yearKnown bool) int {
	switch m {
	case time.January, time.March, time.May, time.July, time.August, time.October, time.December:
		return 31
	case time.April, time.June, time.September, time.November:
		return 30
	case time.February:
		if !yearKnown {
			return 29 // 29 is possible in some year; 30 never is
		}
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	}
	return 0 // caller has already rejected out-of-range months
}

// validate rejects what is impossible given what is known.
func (d DateTime) validate() error {
	has := func(f Fields) bool { return d.fields&f != 0 }

	// The canonical form writes a year as exactly four digits, and an unknown one
	// as exactly four Xs. A year outside this range would render wider than the
	// slot and fail to parse back, so the type does not hold one.
	if has(FieldYear) && (d.y < 0 || d.y > 9999) {
		return fmt.Errorf("datetime: year %d out of range (0-9999)", d.y)
	}
	if has(FieldMonth) && (d.m < 1 || d.m > 12) {
		return fmt.Errorf("datetime: month %d out of range (1-12)", d.m)
	}
	if has(FieldDay) && (d.d < 1 || d.d > 31) {
		return fmt.Errorf("datetime: day %d out of range (1-31)", d.d)
	}
	if has(FieldHour) && (d.hh < 0 || d.hh > 23) {
		return fmt.Errorf("datetime: hour %d out of range (0-23)", d.hh)
	}
	if has(FieldMinute) && (d.mm < 0 || d.mm > 59) {
		return fmt.Errorf("datetime: minute %d out of range (0-59)", d.mm)
	}
	if has(FieldSecond) && (d.ss < 0 || d.ss > 59) {
		return fmt.Errorf("datetime: second %d out of range (0-59)", d.ss)
	}
	if has(FieldNanosecond) && (d.ns < 0 || d.ns > 999999999) {
		return fmt.Errorf("datetime: nanosecond %d out of range (0-999999999)", d.ns)
	}

	// Cross-component checks only where both sides are known.
	if has(FieldDay) && has(FieldMonth) {
		if max := daysInMonth(time.Month(d.m), d.y, has(FieldYear)); d.d > max {
			return fmt.Errorf("datetime: %s has no day %d", time.Month(d.m), d.d)
		}
	}

	// A wall time that does not exist in its zone. With part of the clock
	// unknown the value denotes a span, so it is impossible only if every moment
	// in that span is skipped. A gap is contiguous, so testing the first and last
	// moment settles it.
	if d.spansNothing() {
		return fmt.Errorf("datetime: %s does not exist in %s: the clocks skip it",
			d.formatDate()+d.formatClock(), d.zone.name)
	}
	return nil
}

// spansNothing reports whether every moment the value denotes is skipped by a
// daylight-saving transition. It applies only where there is a date, a zone and
// at least an hour, and where the known clock components form a prefix.
func (d DateTime) spansNothing() bool {
	if d.Missing(FieldsDate|FieldZone|FieldHour) != 0 {
		return false
	}
	if _, ok := d.clockPrefix(); !ok {
		return false
	}

	lo := [4]int{d.hh, d.mm, d.ss, d.ns}
	hi := lo
	// Unknown tail components range over their whole span.
	if d.fields&FieldMinute == 0 {
		hi[1] = 59
	}
	if d.fields&FieldSecond == 0 {
		hi[2] = 59
	}
	if d.fields&FieldNanosecond == 0 {
		hi[3] = 999999999
	}

	first := resolve(d.y, time.Month(d.m), d.d, lo[0], lo[1], lo[2], lo[3], d.zone.loc)
	last := resolve(d.y, time.Month(d.m), d.d, hi[0], hi[1], hi[2], hi[3], d.zone.loc)
	return len(first) == 0 && len(last) == 0
}
