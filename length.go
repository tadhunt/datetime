package datetime

import (
	"fmt"
	"math/big"
	"strings"
	"time"
)

// How long a Range is.
//
// The accessors below report the span between the two ends. Each is a whole
// count of one unit across the entire span, truncated toward zero and signed:
// Days on a span of thirty hours is 1, and on a span running backwards it is -1.
// Parts reports every component at once instead, decomposed coarsest first.
//
// ZONES
//
// The ends are put on one calendar before anything is subtracted. Where they name
// different zones the end is converted into the start's, so the same instant
// written two ways has no length between it:
//
//	2026-01-01T10:00 US/Mountain .. 2026-01-02T04:00 Australia/Sydney
//
// is zero, not eighteen hours. Comparing the wall fields directly would make the
// length disagree with the order Compare sorts the same two values into, Compare
// having placed them chronologically all along.
//
// Which zone the pair is normalized into is a real choice and it is the start's.
// It matters only near a transition, where converting into the end's zone instead
// could differ by the length of that transition.
//
// A conversion is only possible when both ends carry a time of day. Two bare dates
// in different zones therefore have no length: which moment of a day stands for it
// decides what date it is elsewhere, and no value here says. That is In's rule and
// the reason InAt exists; see the note on it in DESIGN-NOTES.md.
//
// CALENDAR, NOT ELAPSED
//
// Normalizing is the only thing zones are used for. Once both ends are on one
// calendar the counting is by calendar position, so noon to noon is one day
// whether the clocks moved 23 hours that night or 25. Elapsed answers the other
// question, and is the only accessor here that does.
//
// That is the same distinction AddDays draws, from the other direction: one day
// after noon is noon.

// RangeParts describes the length of a Range by its components, decomposed
// coarsest first: the years, then whole months of what is left, and so on down to
// the finest component both ends carry.
//
// Every field takes the sign of the span, so a backwards range yields negative
// components throughout rather than a mixture.
//
// A nil field means the ends could not support that component, and so shows how
// far the decomposition reached: two dates carry years, months and days with a nil
// clock throughout. Zero is a legal count, which is why the fields are pointers.
//
// The components are not the whole-span totals. Between 2026-01-01 and 2026-02-15
// the decomposition is one month and fourteen days, where Days is 45.
type RangeParts struct {
	Years   *int
	Months  *int
	Days    *int
	Hours   *int
	Minutes *int
	Seconds *int
	Nsec    *int
}

// String renders the decomposition in calendar units — "1y", "1y 2mo 14d",
// "14d 3h" — leaving out components that are zero, along with those the ends
// could not support.
//
// A span of no length prints as a zero in the finest unit the ends did support,
// so "0d" and "0ns" say different things: how precisely the answer is known,
// which is why the fields are pointers. A RangeParts carrying nothing at all
// prints "unknown".
//
// The sign appears once, at the front: a month and fourteen days backwards is
// "-1mo 14d", not a minus on every component.
func (p RangeParts) String() string {
	units := []struct {
		v    *int
		name string
	}{
		{p.Years, "y"}, {p.Months, "mo"}, {p.Days, "d"},
		{p.Hours, "h"}, {p.Minutes, "m"}, {p.Seconds, "s"}, {p.Nsec, "ns"},
	}

	sign, finest := "", ""
	var written []string
	for _, u := range units {
		if u.v == nil {
			continue
		}
		finest = u.name
		v := *u.v
		if v == 0 {
			continue
		}
		if v < 0 {
			sign, v = "-", -v
		}
		written = append(written, fmt.Sprintf("%d%s", v, u.name))
	}

	switch {
	case len(written) > 0:
		return sign + strings.Join(written, " ")
	case finest != "":
		return "0" + finest
	}
	return "unknown"
}

// Years returns the whole years between the ends. It requires the year at both.
func (r Range) Years() (int, error) {
	start, end, err := r.measurable(FieldYear, "years")
	if err != nil {
		return 0, err
	}
	return int(wholeYears(start, end)), nil
}

// Months returns the whole months between the ends, carrying years into them: a
// span of thirteen months reports 13, not 1. It requires the year and month at
// both ends.
func (r Range) Months() (int, error) {
	start, end, err := r.measurable(FieldMonth, "months")
	if err != nil {
		return 0, err
	}
	return int(wholeMonths(start, end)), nil
}

// Days counts the days between the ends, not the days the span contains. It
// returns the whole days in end - start, and requires the whole date at both ends;
// a day counts only where a full one has passed, so 23:00 to 01:00 the next
// morning is 0.
//
//	start, _ := Parse("2026-02-09 America/Denver")
//	end, _ := Parse("2026-02-22 America/Denver")
//
//	NewRange(start, end).Days()   // 13
func (r Range) Days() (int, error) {
	start, end, err := r.measurable(FieldDay, "days")
	if err != nil {
		return 0, err
	}
	// Quo truncates toward zero, which is what a whole count of a signed span
	// means; Div would floor and report -1 where nothing whole has passed.
	return int(new(big.Int).Quo(totalNanos(start, end), big.NewInt(nsPerDay)).Int64()), nil
}

// Elapsed returns the time that passed between the ends.
//
// This is the one measurement that is not on the calendar, and across a
// transition it parts company with the ones that are. Noon to noon in
// America/Denver is one day by the calendar either way, and 23 hours of time in
// March against 25 in November. A pay period wants the first answer; hours worked
// on a timesheet want the second.
//
// It needs both ends to be whole instants, every component and a zone, because
// that is what an instant is; see Instant. The other accessors ask far less. The
// zones need not agree: elapsed time between two moments is the same quantity
// whatever they are named in.
func (r Range) Elapsed() (Duration, error) {
	if r.end.IsZero() {
		return Duration{}, fmt.Errorf("datetime: no elapsed time: the span has only a start")
	}
	if missing := r.start.Missing(FieldsAll); missing != 0 {
		return Duration{}, fmt.Errorf("datetime: no elapsed time: %s has no %s", r.start, missing)
	}
	if missing := r.end.Missing(FieldsAll); missing != 0 {
		return Duration{}, fmt.Errorf("datetime: no elapsed time: %s has no %s", r.end, missing)
	}

	from, err := r.start.Instant()
	if err != nil {
		return Duration{}, err
	}
	to, err := r.end.Instant()
	if err != nil {
		return Duration{}, err
	}

	// Not time.Time.Sub, which returns a time.Duration and so tops out two orders
	// of magnitude short of what these two ends can be apart.
	total := new(big.Int).Mul(big.NewInt(to.Unix()-from.Unix()), big.NewInt(int64(time.Second)))
	total.Add(total, big.NewInt(int64(to.Nanosecond())-int64(from.Nanosecond())))
	return durationOf(total), nil
}

// Parts returns the length of r decomposed into components, coarsest first.
//
// It descends only as far as both ends can support: two dates give years, months
// and days, with the clock components nil rather than an error.
//
// Applying the components to the start in the order given, coarsest first, returns
// the end.
func (r Range) Parts() (RangeParts, error) {
	start, end, err := r.normalize()
	if err != nil {
		return RangeParts{}, err
	}

	// The finest component both ends carry, all coarser ones being present too.
	order := []Fields{FieldYear, FieldMonth, FieldDay, FieldHour, FieldMinute, FieldSecond, FieldNanosecond}
	depth := 0
	for _, f := range order {
		if start.fields&f == 0 || end.fields&f == 0 {
			break
		}
		depth++
	}
	if depth == 0 {
		return RangeParts{}, fmt.Errorf("datetime: no length: the ends share no components")
	}

	var out RangeParts
	cur := start

	// take records a component and moves cur past it, so that what remains is
	// always the span still to be accounted for.
	//
	// The move cannot fail in practice: cur begins at one representable value and
	// walks toward another, so it never leaves the year range and never carries a
	// clock the zone has removed. The error is returned rather than dropped
	// because that argument is about the callers of this function, not about
	// anything the compiler enforces here.
	take := func(dst **int, n int64, by func(DateTime, int) (DateTime, error)) error {
		v := int(n)
		*dst = &v
		if n == 0 {
			return nil
		}
		moved, err := by(cur, v)
		if err != nil {
			return err
		}
		cur = moved
		return nil
	}

	if err := take(&out.Years, wholeYears(cur, end), DateTime.AddYears); err != nil {
		return RangeParts{}, err
	}
	if depth == 1 {
		return out, nil
	}

	if err := take(&out.Months, wholeMonths(cur, end), DateTime.AddMonths); err != nil {
		return RangeParts{}, err
	}
	if depth == 2 {
		return out, nil
	}

	// What is left is under a month, so it fits an int64 of nanoseconds with room
	// to spare and the rest is plain division.
	rem := totalNanos(cur, end).Int64()
	split := []struct {
		unit int64
		into **int
	}{
		{nsPerDay, &out.Days},
		{int64(time.Hour), &out.Hours},
		{int64(time.Minute), &out.Minutes},
		{int64(time.Second), &out.Seconds},
		{1, &out.Nsec},
	}
	for i, s := range split {
		if 3+i > depth {
			break
		}
		v := int(rem / s.unit)
		*s.into = &v
		rem %= s.unit
	}
	return out, nil
}

// measurable normalizes the ends and checks that both carry unit and everything
// coarser, which is what makes a count of unit determined.
func (r Range) measurable(unit Fields, name string) (DateTime, DateTime, error) {
	start, end, err := r.normalize()
	if err != nil {
		return DateTime{}, DateTime{}, err
	}
	// normalize has established that the ends carry the same components, so one of
	// them answers for both.
	if missing := start.Missing(fieldsThrough(unit)); missing != 0 {
		return DateTime{}, DateTime{}, fmt.Errorf("datetime: no length in %s: %s has no %s",
			name, start, missing)
	}
	return start, end, nil
}

// normalize puts both ends on one calendar, converting the end into the start's
// zone where they differ. See the note at the top of this file.
func (r Range) normalize() (DateTime, DateTime, error) {
	if r.end.IsZero() {
		return DateTime{}, DateTime{}, fmt.Errorf("datetime: no length: the span has only a start")
	}

	startZoned := r.start.fields&FieldZone != 0
	endZoned := r.end.fields&FieldZone != 0
	switch {
	case startZoned != endZoned:
		// One end placed and the other not: there is no common calendar to put
		// them on, and inventing a zone for the unplaced one would decide the
		// answer.
		return DateTime{}, DateTime{}, fmt.Errorf(
			"datetime: no length: one end names a zone and the other does not")
	case !startZoned, r.start.zone.Equal(r.end.zone):
		// Already on one calendar.
		return r.start, r.end, samePrecision(r.start, r.end)
	}

	converted, err := r.end.In(r.start.zone)
	if err != nil {
		return DateTime{}, DateTime{}, fmt.Errorf("datetime: no length: %w", err)
	}
	return r.start, converted, samePrecision(r.start, converted)
}

// samePrecision reports whether each end carries what measuring it against the
// other needs.
//
// Two values that know the same amount are two positions on one grid, and the
// distance between them is a single number. One that knows more is a point inside
// a period the other only names: from noon on the 1st to some time on the 15th is
// thirteen whole days or fourteen, and the component that decides is one the
// second value does not carry. Reading it as midnight would answer by inventing
// one.
//
// What each end needs is therefore set by the other rather than by the unit
// asked for. Both ends of that span carry a day, which is all a count of days
// would seem to want.
func samePrecision(start, end DateTime) error {
	if start.fields == end.fields {
		return nil
	}
	sp, sok := precisionOf(start)
	ep, eok := precisionOf(end)
	if sok && eok && sp != ep {
		return fmt.Errorf("datetime: cannot measure from start %s with %s precision to end %s with %s precision",
			start, sp, end, ep)
	}
	// The two reach equally far down and still carry different components, which
	// only a gap can produce: components that run unbroken from the year always
	// leave one value finer than the other. Neither has a precision to name, so
	// the gap is what there is to report.
	side, missing := "start", gapsIn(start)
	if missing == 0 {
		side, missing = "end", gapsIn(end)
	}
	return fmt.Errorf("datetime: cannot measure from start %s to end %s: %s is missing %s",
		start, end, side, missing)
}

// gapsIn returns the components a value leaves unset while knowing finer ones.
//
// Those are the gap. Components unset below everything known are only where the
// value stops, which is ordinary; it is the ones with something known underneath
// them that leave it describing nothing a run of components from the year can.
func gapsIn(d DateTime) Fields {
	var gaps, unset Fields
	for _, fn := range fieldNames {
		if fn.field == FieldZone {
			break
		}
		if d.fields&fn.field == 0 {
			unset |= fn.field
			continue
		}
		gaps |= unset
		unset = 0
	}
	return gaps
}

// precisionOf names the finest component a value carries, which is how closely it
// pins down the moment it denotes.
func precisionOf(d DateTime) (Fields, bool) {
	var finest Fields
	for _, fn := range fieldNames {
		if fn.field == FieldZone {
			break
		}
		if d.fields&fn.field != 0 {
			finest = fn.field
		}
	}
	return finest, finest != 0
}

// wholeYears counts the years from a to b, a year being whole only where what
// follows it has come round again.
func wholeYears(a, b DateTime) int64 {
	n := int64(b.y - a.y)
	return adjust(n, cmpFiner(a, b, FieldYear))
}

// wholeMonths counts the months from a to b, years carried into them.
func wholeMonths(a, b DateTime) int64 {
	n := int64(b.y-a.y)*12 + int64(b.m-a.m)
	return adjust(n, cmpFiner(a, b, FieldMonth))
}

// adjust drops the last unit when what follows it has not come round yet: from
// January 31 to February 28 no whole month has passed, the day of the month being
// short of where it started.
func adjust(n int64, finer int) int64 {
	switch {
	case n > 0 && finer < 0:
		return n - 1
	case n < 0 && finer > 0:
		return n + 1
	}
	return n
}

// cmpFiner orders b against a on the components finer than f, coarsest first. It
// stops at the first component either side lacks, neither being ahead of the other
// in any determined way past that point.
func cmpFiner(a, b DateTime, f Fields) int {
	components := []struct {
		field  Fields
		av, bv int
	}{
		{FieldYear, a.y, b.y},
		{FieldMonth, a.m, b.m},
		{FieldDay, a.d, b.d},
		{FieldHour, a.hh, b.hh},
		{FieldMinute, a.mm, b.mm},
		{FieldSecond, a.ss, b.ss},
		{FieldNanosecond, a.ns, b.ns},
	}

	past := false
	for _, c := range components {
		if !past {
			past = c.field == f
			continue
		}
		if a.fields&c.field == 0 || b.fields&c.field == 0 {
			return 0
		}
		if c.bv != c.av {
			if c.bv < c.av {
				return -1
			}
			return 1
		}
	}
	return 0
}

// totalNanos is the civil nanoseconds from a to b, both being on one calendar
// already. Components neither carries are zero, which is what they hold.
func totalNanos(a, b DateTime) *big.Int {
	days := int64(daysFromCivil(b.y, b.m, b.d) - daysFromCivil(a.y, a.m, a.d))
	out := new(big.Int).Mul(big.NewInt(days), big.NewInt(nsPerDay))
	return out.Add(out, big.NewInt(b.nanosOfDay()-a.nanosOfDay()))
}

// nanosOfDay is the clock as a nanosecond offset into the day.
func (d DateTime) nanosOfDay() int64 {
	return int64(d.hh)*int64(time.Hour) + int64(d.mm)*int64(time.Minute) +
		int64(d.ss)*int64(time.Second) + int64(d.ns)
}
