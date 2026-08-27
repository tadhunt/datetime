package datetime

import (
	"fmt"
	"time"
)

// Arithmetic, which changes footing at the day.
//
// Days and up move the calendar. Fourteen days after March 1 is March 15 whether
// or not a transition falls between them, and one day after noon is noon; going
// through instants and adding 14×24h would get both wrong twice a year.
//
// Hours and down move through time. Adding an hour adds an hour, so 01:30 plus
// two hours across a spring-forward in America/Denver is 04:30 — the clock moved
// three while two hours passed.
//
// The line falls where a unit stops being a fixed quantity of time. An hour is
// one; a day is not, being 23 or 25 hours at a transition. It is the same line
// Range draws between its calendar accessors and Elapsed, and the same one
// java.time draws between plusDays and plusHours.
//
// WHAT EACH OPERATION REQUIRES
//
// AddX requires component X and every coarser component, because that is what a
// carry needs in order to have somewhere to go. AddHours on a value with no date
// would have to drop the day a rollover produces, so it is an error instead:
//
//	AddYears        year
//	AddMonths       year, month
//	AddDays         year, month, day
//	AddHours        year, month, day, hour
//	AddMinutes      ...and minute
//	AddSeconds      ...and second
//	AddNanoseconds  ...and nanosecond
//
// A zone is never required. Without one no transition can exist, so moving the
// fields and moving through time are the same operation and the clock units take
// the field path. That also keeps them available to values no instant can be
// taken from.
//
// WHAT THEY DO WITH A RESULT THE CALENDAR OR THE ZONE DISTURBS
//
// Two cases arise for the calendar operations, and neither is an error. The
// caller asked for "one month on" or "one day on"; they did not assert a date
// that cannot exist, which is what Wall refuses and what DESIGN-NOTES.md is about.
//
//   - A day past the end of the target month clamps to the last day of it.
//     January 31 plus one month is February 28, or 29 in a leap year.
//   - A wall time the clocks skipped resolves with the offset in force before the
//     transition, which lands the value later by the length of the gap. 02:30 on
//     a spring-forward day in America/Denver becomes 03:30.
//
// The clock operations meet neither, moving through time rather than onto a wall
// time that might not exist.
//
// Both match java.time, .NET, Temporal, Joda-Time and chrono; see DESIGN-NOTES.md
// for the comparison and for why Go's own AddDate does neither.
//
// WHAT IS STILL AN ERROR
//
// Only what the value cannot represent: a missing component the operation needs,
// a year outside 0-9999, and a gap that is not a whole number of the value's
// unit, which would need a component the value does not carry. The last is the
// same condition In reports when an offset difference is finer than the clock.

// nsPerDay is the length of a civil day, which is what the clock fields measure.
// A day of elapsed time is 23 or 25 hours across a transition; that is a
// different quantity and not the one used here.
const nsPerDay = 24 * 60 * 60 * int64(time.Second)

// The bounds of the representable calendar, as day numbers. Arithmetic is
// checked against these before the day number is converted back, so that a wild
// n cannot overflow the conversion on its way to being rejected.
var (
	firstDayNumber = daysFromCivil(0, 1, 1)
	lastDayNumber  = daysFromCivil(9999, 12, 31)
)

// AddYears returns d moved by n calendar years. It requires the year.
//
// February 29 in a leap year plus one year clamps to February 28, the target
// year having no 29th.
func (d DateTime) AddYears(n int) (DateTime, error) {
	if err := d.requireThrough(FieldYear, "add years"); err != nil {
		return DateTime{}, err
	}
	y := int64(d.y) + int64(n)
	if y < 0 || y > 9999 {
		return DateTime{}, errYearRange
	}
	return d.onDate(int(y), d.m, d.d)
}

// AddMonths returns d moved by n calendar months, carrying into the year.
//
// It requires the year as well as the month, which is the general rule landing on
// a case that surprises: a month rolling past December carries into the year, and
// a value with no year has nowhere to put that carry. XXXX-01-31, a January 31 in
// an unspecified year, therefore cannot be moved by months at all, even though
// both components it would move are known.
//
// The day is moved along if there is one. A day the target month does not reach
// clamps to its last day, so January 31
// plus one month is February 28 rather than a date in March. That makes the
// operation non-associative — January 31 plus one month twice is March 28, plus
// two months at once is March 31 — which is true of every library that clamps,
// and of Go's AddDate, which does not.
func (d DateTime) AddMonths(n int) (DateTime, error) {
	if err := d.requireThrough(FieldMonth, "add months"); err != nil {
		return DateTime{}, err
	}
	total := int64(d.y)*12 + int64(d.m-1) + int64(n)
	y := floorDiv(total, 12)
	if y < 0 || y > 9999 {
		return DateTime{}, errYearRange
	}
	return d.onDate(int(y), int(total-y*12)+1, d.d)
}

// AddDays returns d moved by n days, carrying into the month and year. It
// requires the whole date, and n may be negative.
//
// The clock is carried along unchanged, so this is a calendar day rather than 24
// hours of elapsed time: the two differ across a transition, and it is the
// calendar one that keeps a fortnightly cycle landing on the same weekday.
func (d DateTime) AddDays(n int) (DateTime, error) {
	if err := d.requireThrough(FieldDay, "add days"); err != nil {
		return DateTime{}, err
	}
	return d.shift(int64(n), 0)
}

// AddHours returns d moved by n hours of elapsed time. It requires the whole date
// and the hour.
//
// It moves through time, not across the fields: across a spring-forward
// transition in America/Denver, 01:30 plus two hours is 04:30, the clock having
// moved three while two hours passed. AddDays and up move the calendar instead.
func (d DateTime) AddHours(n int) (DateTime, error) {
	return d.addElapsed(FieldHour, "add hours", int64(n), 3600, 0)
}

// AddMinutes returns d moved by n minutes of elapsed time. It requires the whole
// date, the hour and the minute.
func (d DateTime) AddMinutes(n int) (DateTime, error) {
	return d.addElapsed(FieldMinute, "add minutes", int64(n), 60, 0)
}

// AddSeconds returns d moved by n seconds of elapsed time. It requires the whole
// date and the clock down to the second.
func (d DateTime) AddSeconds(n int) (DateTime, error) {
	return d.addElapsed(FieldSecond, "add seconds", int64(n), 1, 0)
}

// AddNanoseconds returns d moved by n nanoseconds of elapsed time. It requires
// every date and clock component, the nanosecond being the finest there is.
func (d DateTime) AddNanoseconds(n int) (DateTime, error) {
	return d.addElapsed(FieldNanosecond, "add nanoseconds", int64(n)/int64(time.Second),
		1, int64(n)%int64(time.Second))
}

// addElapsed moves d by n units of secondsPerUnit seconds, plus nsec nanoseconds,
// through time rather than across the fields.
//
// Where d has no zone the two are the same operation — nothing can shift the
// offset, so a second of clock is a second of time — and the field arithmetic
// runs, which also keeps the operation available to values no instant can be
// taken from.
func (d DateTime) addElapsed(unit Fields, op string, n, secondsPerUnit, nsec int64) (DateTime, error) {
	if err := d.requireThrough(unit, op); err != nil {
		return DateTime{}, err
	}

	// The whole calendar spans under 3.2e11 seconds, so a count past that leaves
	// it whatever the endpoints are, and stopping here keeps the multiplication
	// below from overflowing.
	const maxSpanSeconds = 400_000_000_000
	if n > maxSpanSeconds/secondsPerUnit || n < -maxSpanSeconds/secondsPerUnit {
		return DateTime{}, errYearRange
	}
	sec := n * secondsPerUnit

	if d.fields&FieldZone == 0 {
		// Both halves of the split truncate toward zero, so they carry the same
		// sign and shift's floorDiv is the one place any flooring happens. Taking
		// the days with floorDiv and the remainder with %, which round opposite
		// ways, borrows a day the remainder never repays.
		return d.shift(sec/86400, (sec%86400)*int64(time.Second)+nsec)
	}

	// A clock with a hole in it names no span to move: the components below the
	// hole are known while the ones above are not, so there is no moment to place.
	// In refuses the same value for the same reason.
	prefix, ok := d.clockPrefix()
	if !ok {
		return DateTime{}, fmt.Errorf("datetime: cannot %s to %s: a known component sits below "+
			"an unknown one", op, d)
	}

	// The value denotes a span; its earliest moment stands for it, which is the
	// same choice Instant makes at a fold and intervalStart makes for Compare.
	//
	// Not time.Time.Add, which takes a time.Duration and so tops out around 292
	// years, well short of what n can move a value across this calendar. Unix
	// seconds are the widest linear count time.Time exports. They are negative
	// before 1970 while Nanosecond never is, so the two are handed to time.Unix
	// together rather than combined here.
	at := d.intervalStart()
	moved := time.Unix(at.Unix()+sec, int64(at.Nanosecond())+nsec).In(d.zone.loc)

	out := d
	out.y, out.m, out.d = moved.Year(), int(moved.Month()), moved.Day()
	out.hh, out.mm, out.ss, out.ns = moved.Hour(), moved.Minute(), moved.Second(), moved.Nanosecond()

	// A transition finer than what d carries would land it on a component it has
	// no field for: an hour-precision value moved across a half-hour shift owes a
	// half hour it cannot write. In reports the same condition converting between
	// zones whose offsets differ more finely than the clock.
	rest := [4]int{out.hh, out.mm, out.ss, out.ns}
	for i := prefix; i < 4; i++ {
		if rest[i] != 0 {
			return DateTime{}, fmt.Errorf("datetime: cannot %s to %s: a transition between them is "+
				"finer than the value's precision", op, d)
		}
	}
	return out.Only(d.fields).resolved()
}

// errYearRange is shared by every operation that can walk off the calendar. The
// year is not named because the value that would name it is the one being
// refused.
var errYearRange = fmt.Errorf("datetime: the result is outside the year range 0-9999")

// requireThrough reports whether d carries f and every coarser component, naming
// what is missing in the same shape Instant uses.
func (d DateTime) requireThrough(f Fields, op string) error {
	if missing := d.Missing(fieldsThrough(f)); missing != 0 {
		return fmt.Errorf("datetime: cannot %s: %s unknown", op, missing)
	}
	return nil
}

// fieldsThrough is the set holding f and every coarser component: the components
// an operation on f needs in order to have somewhere to carry. The zone is never
// among them, arithmetic being civil.
func fieldsThrough(f Fields) Fields {
	var out Fields
	for _, fn := range fieldNames {
		if fn.field == FieldZone {
			break
		}
		out |= fn.field
		if fn.field == f {
			break
		}
	}
	return out
}

// shift moves d by whole days and by a sub-day amount, carrying between the two.
// Callers split their n so that the nanosecond part is always less than a day,
// which keeps the multiplication out of range of overflow.
func (d DateTime) shift(days, nanos int64) (DateTime, error) {
	// The clock as a nanosecond of the day. Components the value does not carry
	// are zero, and every caller adds a whole multiple of a unit at least as
	// coarse as the ones it does carry, so they are still zero afterwards: the
	// arithmetic never invents precision.
	within := int64(d.hh)*int64(time.Hour) + int64(d.mm)*int64(time.Minute) +
		int64(d.ss)*int64(time.Second) + int64(d.ns) + nanos
	carry := floorDiv(within, nsPerDay)
	within -= carry * nsPerDay

	day := int64(daysFromCivil(d.y, d.m, d.d)) + days + carry
	if day < int64(firstDayNumber) || day > int64(lastDayNumber) {
		return DateTime{}, errYearRange
	}

	out := d
	out.y, out.m, out.d = civilFromDays(int(day))
	out.hh = int(within / int64(time.Hour))
	out.mm = int(within / int64(time.Minute) % 60)
	out.ss = int(within / int64(time.Second) % 60)
	out.ns = int(within % int64(time.Second))
	return out.resolved()
}

// onDate returns d on a different year, month and day, clamping the day to the
// length of the month it lands in.
//
// Clamping needs both the month and the day to be known. A value with no day has
// nothing to clamp, and one with no month has nothing to clamp against: AddYears
// on 2026-XX-28 moves the year and leaves the 28th alone, because which month it
// lands in is exactly what the value does not say.
func (d DateTime) onDate(y, m, day int) (DateTime, error) {
	out := d
	out.y, out.m = y, m
	if out.fields&(FieldMonth|FieldDay) == FieldMonth|FieldDay {
		if last := daysInMonth(Month(m), y, out.fields&FieldYear != 0); day > last {
			day = last
		}
	}
	out.d = day
	return out.resolved()
}

// resolved finishes every operation in this file: it moves a wall time the clocks
// skipped, then checks what is left against the same rules New enforces.
func (d DateTime) resolved() (DateTime, error) {
	out := d
	if out.spansNothing() {
		var err error
		if out, err = out.pastTheGap(); err != nil {
			return DateTime{}, err
		}
	}
	if err := out.validate(); err != nil {
		return DateTime{}, err
	}
	return out, nil
}

// pastTheGap moves a value the clocks skipped to where that wall time became.
//
// It reads the value with the offset in force before the transition, which is the
// rule Instant already follows at a fold, where the earlier of two occurrences is
// the one still on the pre-transition offset. A gap is the same rule applied to
// the other transition, and it lands the value later by the length of the gap.
//
// intervalStart already walks the candidate offsets and keeps the earliest whose
// local rendering is not before the wall time asked for. Inside a gap only the
// pre-transition reading survives that test, so the two questions have one answer
// and there is no second walk here.
func (d DateTime) pastTheGap() (DateTime, error) {
	// spansNothing has already established both of these.
	n, _ := d.clockPrefix()
	t := d.intervalStart().In(d.zone.loc)

	out := d
	out.y, out.m, out.d = t.Year(), int(t.Month()), t.Day()
	out.hh, out.mm, out.ss, out.ns = t.Hour(), t.Minute(), t.Second(), t.Nanosecond()

	// A gap need not be a whole number of the value's unit: an hour-precision
	// value moved across a gap of ninety minutes lands on a half hour it has no
	// field for. In has the same problem converting between zones whose offsets
	// differ more finely than the clock, and reports it the same way.
	rest := [4]int{out.hh, out.mm, out.ss, out.ns}
	for i := n; i < 4; i++ {
		if rest[i] != 0 {
			return DateTime{}, fmt.Errorf("datetime: cannot move %s past the gap in %s: the "+
				"transition is finer than the value's precision", d, d.zone.name)
		}
	}
	return out.Only(d.fields), nil
}

// civilFromDays is the inverse of daysFromCivil in excel.go, turning a day count
// from 0000-03-01 back into a proleptic Gregorian date.
func civilFromDays(z int) (int, int, int) {
	era := floorDiv(int64(z), 146097)
	doe := int64(z) - era*146097                           // [0, 146096]
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365 // [0, 399]
	doy := doe - (365*yoe + yoe/4 - yoe/100)               // [0, 365]
	mp := (5*doy + 2) / 153                                // [0, 11], March = 0
	day := doy - (153*mp+2)/5 + 1                          // [1, 31]

	month := mp + 3
	year := yoe + era*400
	if mp >= 10 {
		month, year = mp-9, year+1
	}
	return int(year), int(month), int(day)
}

// floorDiv divides rounding toward negative infinity, which is what carrying
// needs: Go's own division truncates toward zero, so -1/24 is 0 and an hour
// before midnight would fail to borrow a day.
func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}
