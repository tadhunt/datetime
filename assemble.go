package datetime

import (
	"fmt"
	"time"
)

// assemble turns the parsed pieces into a Range: it settles whether the clock is
// 12- or 24-hour, applies meridiems, attaches the shared date and zone to each
// end, and rolls a span that crosses midnight.
func assemble(src string, cfg *config, date DateTime, hasDate bool,
	times []rawTime, zone Zone, hasZone bool) (Range, error) {

	if len(times) == 0 {
		start, err := build(date, hasDate, zone, hasZone, rawTime{})
		if err != nil {
			return Range{}, err
		}
		return Range{start: start}, nil
	}

	h24, err := determineClock(src, times)
	if err != nil {
		return Range{}, err
	}
	if !h24 {
		if err := applyMeridiems(src, cfg, times); err != nil {
			return Range{}, err
		}
	}

	for i := range times {
		applyElidedClock(cfg, &times[i])
	}

	start, err := build(date, hasDate, zone, hasZone, times[0])
	if err != nil {
		return Range{}, err
	}
	if len(times) == 1 {
		return Range{start: start}, nil
	}

	end, err := build(date, hasDate, zone, hasZone, times[1])
	if err != nil {
		return Range{}, err
	}

	end, err = rollAcrossMidnight(src, hasDate, start, end)
	if err != nil {
		return Range{}, err
	}
	return Range{start: start, end: end}, nil
}

// determineClock decides whether the span is on a 12- or 24-hour clock.
//
// An hour of 0 or 13 to 23 settles it as 24-hour, as does a T-introduced time. A
// meridiem settles it as 12-hour. Neither is an error: "5:00 - 6:30" could be
// either and nothing in the text decides.
func determineClock(src string, times []rawTime) (bool, error) {
	var forces24, anyMeridiem, anyHour bool
	for _, t := range times {
		if t.iso {
			forces24 = true
		}
		if t.meridiem != 0 {
			anyMeridiem = true
		}
		if t.has&FieldHour != 0 {
			anyHour = true
			if t.hh == 0 || t.hh > 12 {
				forces24 = true
			}
		}
	}

	switch {
	case forces24 && anyMeridiem:
		return false, fmt.Errorf("datetime: %q mixes a 24-hour time with AM or PM", src)
	case forces24:
		return true, nil
	case anyMeridiem:
		return false, nil
	case !anyHour:
		return true, nil
	}
	return false, fmt.Errorf("datetime: %q is ambiguous: every hour is 1-12 with no AM or PM, "+
		"so it could be a 12-hour time missing its meridiem or a 24-hour one", src)
}

// applyElidedClock marks the fields finer than the finest one written as known,
// their values already being zero. A field the writer left unknown rather than
// omitted keeps its place: "XX:30" fills the second and the nanosecond and leaves
// the hour alone, since the minute is the finest field written.
//
// A T-introduced clock is left as it is, and so is a time span that wrote no
// clock field at all.
func applyElidedClock(cfg *config, t *rawTime) {
	if cfg.elidedClock != ElidedClockZero || t.iso || t.has&FieldsClock == 0 {
		return
	}
	clockFields := [...]Fields{FieldHour, FieldMinute, FieldSecond, FieldNanosecond}
	finest := -1
	for i, f := range clockFields {
		if t.has&f != 0 {
			finest = i
		}
	}
	for i := finest + 1; i < len(clockFields); i++ {
		t.has |= clockFields[i]
	}
}

// applyMeridiems converts the written hours to 24-hour form, supplying a
// meridiem for an unmarked half when its partner has one.
func applyMeridiems(src string, cfg *config, times []rawTime) error {
	marked, unmarked := -1, -1
	for i, t := range times {
		if t.meridiem != 0 {
			marked = i
		} else if t.has&FieldHour != 0 {
			unmarked = i
		}
	}

	if unmarked >= 0 && marked >= 0 {
		switch cfg.meridiem {
		case MeridiemStrict:
			return fmt.Errorf("datetime: %q gives AM or PM for only one half of the range", src)
		case MeridiemBorrow:
			times[unmarked].meridiem = times[marked].meridiem
		case MeridiemCoerce:
			times[unmarked].meridiem = coerceMeridiem(times, marked, unmarked)
		}
	}

	for i := range times {
		if times[i].has&FieldHour != 0 {
			times[i].hh = to24(times[i].hh, times[i].meridiem)
		}
	}
	return nil
}

// coerceMeridiem picks the meridiem for the unmarked half that gives the shorter
// span, allowing the range to cross midnight, preferring a non-zero span.
func coerceMeridiem(times []rawTime, marked, unmarked int) byte {
	fixed := secondsOfDay(times[marked], times[marked].meridiem)

	var best byte
	bestSpan := -1
	for _, m := range []byte{'A', 'P'} {
		cand := secondsOfDay(times[unmarked], m)
		var span int
		if unmarked < marked {
			span = mod(fixed-cand, 86400)
		} else {
			span = mod(cand-fixed, 86400)
		}
		if bestSpan < 0 || better(span, bestSpan) {
			best, bestSpan = m, span
		}
	}
	return best
}

// better reports whether span a is preferred to span b: shorter wins, except
// that a zero-length span loses to any non-zero one.
func better(a, b int) bool {
	switch {
	case a == 0:
		return b == 0 && a < b
	case b == 0:
		return true
	}
	return a < b
}

func mod(a, m int) int { return ((a % m) + m) % m }

// secondsOfDay renders a written time as seconds past midnight, reading its hour
// through the given meridiem. Unset components count as zero.
func secondsOfDay(t rawTime, meridiem byte) int {
	hh := 0
	if t.has&FieldHour != 0 {
		hh = to24(t.hh, meridiem)
	}
	return hh*3600 + t.mm*60 + t.ss
}

// to24 converts a written hour to 24-hour form.
func to24(hh int, meridiem byte) int {
	switch {
	case meridiem == 'A' && hh == 12:
		return 0
	case meridiem == 'P' && hh < 12:
		return hh + 12
	}
	return hh
}

// build attaches the shared date and zone to one written time.
func build(date DateTime, hasDate bool, zone Zone, hasZone bool, t rawTime) (DateTime, error) {
	var p Parts
	if hasDate {
		p = date.Parts()
	}
	if hasZone {
		p.Zone = zone
	}
	if t.has&FieldHour != 0 {
		p.Hour = ptrTo(t.hh)
	}
	if t.has&FieldMinute != 0 {
		p.Minute = ptrTo(t.mm)
	}
	if t.has&FieldSecond != 0 {
		p.Second = ptrTo(t.ss)
	}
	if t.has&FieldNanosecond != 0 {
		p.Nsec = ptrTo(t.ns)
	}
	return New(p)
}

// rollAcrossMidnight moves the end onto the following day when the span runs
// past midnight.
//
// It needs the whole date to do so: rolling day 28 needs the month, since the
// next day is the 29th or the 1st depending on the month's length, and rolling
// 31 December needs the year. A partial date that cannot roll is an error rather
// than a span recorded backwards, because the two ends would then claim to be on
// the same unknown day when they are not.
func rollAcrossMidnight(src string, hasDate bool, start, end DateTime) (DateTime, error) {
	if before, ok := endsBefore(end, start); !ok || !before {
		return end, nil
	}
	if !hasDate {
		// Two times of day claim nothing about which days they fall on.
		return end, nil
	}
	if end.Missing(FieldsDate) != 0 {
		return DateTime{}, fmt.Errorf("datetime: %q ends before it starts and its date is incomplete "+
			"(%s unknown), so the end cannot be moved to the following day",
			src, end.Missing(FieldsDate))
	}

	next := time.Date(end.y, time.Month(end.m), end.d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	end.y, end.m, end.d = next.Year(), int(next.Month()), next.Day()
	return end, nil
}

// endsBefore reports whether a's time of day precedes b's, and whether that could
// be determined at all.
//
// It walks the clock coarsest first and stops at the first pair that differ, so a
// component finer than the decision need not be known. Where no such pair is
// reached because one side is unknown, the order is undetermined and the caller
// leaves the span alone: counting an unknown component as zero would invent an
// order, and "14:XX:45" is not later than "14:XX:XX.5" — the two cannot be
// compared at all.
func endsBefore(a, b DateTime) (before, determined bool) {
	clock := [...]Fields{FieldHour, FieldMinute, FieldSecond, FieldNanosecond}
	av := [...]int{a.hh, a.mm, a.ss, a.ns}
	bv := [...]int{b.hh, b.mm, b.ss, b.ns}

	for i, f := range clock {
		if a.fields&f == 0 || b.fields&f == 0 {
			return false, false
		}
		if av[i] != bv[i] {
			return av[i] < bv[i], true
		}
	}
	return false, true // equal
}
