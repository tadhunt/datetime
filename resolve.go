package datetime

import (
	"sort"
	"time"
)

// resolveWindow bounds how far from the wall clock a matching instant can lie.
// It bounds UTC offsets, not transitions: the instant is wall-minus-offset, and
// civil zones span -12 to +14. See DESIGN-NOTES.md before changing it.
const resolveWindow = 26 * time.Hour

// resolve returns every instant at which the given wall clock occurs in loc,
// earliest first.
//
// The count classifies the wall time:
//
//	0    it does not exist there  (a spring-forward gap)
//	1    ordinary
//	2+   it occurs repeatedly     (a fall-back fold)
//
// loc is never passed to time.Date, which resolves both transitions itself and
// documents the result as "not guaranteed". Everything here is derived from
// tzdata through ZoneBounds. See DESIGN-NOTES.md.
func resolve(y int, mo Month, d, hh, mm, ss, ns int, loc *time.Location) []time.Time {
	// Park the digits in a time.Time. UTC has no transitions, so this cannot be
	// ambiguous. It is a container, not an answer, and need not be a real moment
	// in loc.
	w := time.Date(y, time.Month(mo), d, hh, mm, ss, ns, time.UTC)

	var out []time.Time
	for _, offset := range offsetsNear(w, loc) {
		// If the offset were this, the instant would be this.
		c := w.Add(-time.Duration(offset) * time.Second)

		// Keep it only if it renders back to the digits we started with.
		if b := c.In(loc); b.Year() == y && Month(b.Month()) == mo && b.Day() == d &&
			b.Hour() == hh && b.Minute() == mm &&
			b.Second() == ss && b.Nanosecond() == ns {
			out = append(out, c)
		}
	}

	// Candidates come out in walk order, which is not time order.
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

// offsetsNear returns the distinct UTC offsets, in seconds, that loc uses over
// [w-resolveWindow, w+resolveWindow].
//
// The offsets are distinct. Neighbouring intervals frequently share one, and a
// duplicate would produce a duplicate survivor, corrupting resolve's count.
func offsetsNear(w time.Time, loc *time.Location) []int {
	lo, hi := w.Add(-resolveWindow), w.Add(resolveWindow)

	seen := make(map[int]bool, 4)
	var out []int
	add := func(t time.Time) {
		if _, offset := t.Zone(); !seen[offset] {
			seen[offset] = true
			out = append(out, offset)
		}
	}

	// Walk back through zone intervals until they cover the window. A zero bound
	// means the interval extends to the beginning of time, not an instant to step
	// to.
	for t := w.In(loc); ; {
		add(t)
		start, _ := t.ZoneBounds()
		if start.IsZero() || start.Before(lo) {
			break
		}
		t = start.Add(-time.Nanosecond).In(loc)
	}

	// And forward, where a zero bound means the interval runs forever.
	for t := w.In(loc); ; {
		add(t)
		_, end := t.ZoneBounds()
		if end.IsZero() || end.After(hi) {
			break
		}
		t = end.In(loc)
	}

	return out
}
