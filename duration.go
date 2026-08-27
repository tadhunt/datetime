package datetime

import (
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Duration is an exact quantity of time.
//
// It holds any span this package can express, up to the full ten thousand years
// of the calendar. Nothing is approximated and nothing overflows.
//
// Each accessor returns a whole count of the unit asked for and the remainder in
// nanoseconds. Both carry the sign of the span: minus ninety minutes is
// (-1, -1.8e12), never a positive remainder against a negative whole. A caller
// wanting a fraction computes it and chooses where to round:
//
//	h, rem := d.Hours()
//	fractional := float64(h) + float64(rem)/float64(time.Hour)
//
// The zero Duration is no time at all, and == compares exactly.
//
// See DESIGN-NOTES.md for why this is not a time.Duration.
type Duration struct {
	sec  int64 // whole seconds
	nsec int32 // the same sign as sec, and always less than a second
}

// durationOf builds a Duration from an exact nanosecond count. QuoRem truncates
// toward zero, which is what gives the two fields a common sign.
func durationOf(ns *big.Int) Duration {
	q, r := new(big.Int).QuoRem(ns, big.NewInt(int64(time.Second)), new(big.Int))
	return Duration{sec: q.Int64(), nsec: int32(r.Int64())}
}

// Hours returns the whole hours in d and the nanoseconds left over.
func (d Duration) Hours() (hours, rem int64) {
	return d.sec / 3600, (d.sec%3600)*int64(time.Second) + int64(d.nsec)
}

// Minutes returns the whole minutes in d and the nanoseconds left over.
func (d Duration) Minutes() (minutes, rem int64) {
	return d.sec / 60, (d.sec%60)*int64(time.Second) + int64(d.nsec)
}

// Seconds returns the whole seconds in d and the nanoseconds left over.
func (d Duration) Seconds() (seconds, rem int64) {
	return d.sec, int64(d.nsec)
}

// Milliseconds returns the whole milliseconds in d and the nanoseconds left over.
func (d Duration) Milliseconds() (millis, rem int64) {
	ns := int64(d.nsec)
	return d.sec*1e3 + ns/1e6, ns % 1e6
}

// Microseconds returns the whole microseconds in d and the nanoseconds left over.
func (d Duration) Microseconds() (micros, rem int64) {
	ns := int64(d.nsec)
	return d.sec*1e6 + ns/1e3, ns % 1e3
}

// Nanoseconds returns the whole of d, exactly. It is the one accessor with no
// remainder, nanoseconds being the floor, and the one that needs a big.Int: the
// widest span is some 3.15e20 of them against an int64's 9.22e18.
func (d Duration) Nanoseconds() *big.Int {
	out := new(big.Int).Mul(big.NewInt(d.sec), big.NewInt(int64(time.Second)))
	return out.Add(out, big.NewInt(int64(d.nsec)))
}

// IsZero reports whether d is no time at all.
func (d Duration) IsZero() bool { return d.sec == 0 && d.nsec == 0 }

// Sign returns -1, 0 or 1 as d runs backwards, is zero, or runs forwards.
func (d Duration) Sign() int {
	switch {
	case d.sec < 0 || d.nsec < 0:
		return -1
	case d.sec > 0 || d.nsec > 0:
		return 1
	}
	return 0
}

// String writes d in the shape time.Duration uses — "1h30m0s", "1.5s", "500ms" —
// with hours as the largest unit. For days and above, see Range.Days and
// Range.Parts.
func (d Duration) String() string {
	if d.IsZero() {
		return "0s"
	}

	sec, nsec := d.sec, int64(d.nsec)
	var b strings.Builder
	if d.Sign() < 0 {
		b.WriteByte('-')
		sec, nsec = -sec, -nsec
	}

	// Below a second, the unit moves down to keep the number readable, as
	// time.Duration does.
	if sec == 0 {
		switch {
		case nsec < 1e3:
			fmt.Fprintf(&b, "%dns", nsec)
		case nsec < 1e6:
			fmt.Fprintf(&b, "%sµs", decimal(nsec/1e3, nsec%1e3, 3))
		default:
			fmt.Fprintf(&b, "%sms", decimal(nsec/1e6, nsec%1e6, 6))
		}
		return b.String()
	}

	h, m, s := sec/3600, (sec%3600)/60, sec%60
	if h != 0 {
		fmt.Fprintf(&b, "%dh%dm", h, m)
	} else if m != 0 {
		fmt.Fprintf(&b, "%dm", m)
	}
	fmt.Fprintf(&b, "%ss", decimal(s, nsec, 9))
	return b.String()
}

// decimal renders whole.frac with frac scaled to width digits and its trailing
// zeros dropped, so that an exact second prints as "1" rather than "1.000000000".
func decimal(whole, frac int64, width int) string {
	if frac == 0 {
		return fmt.Sprint(whole)
	}
	digits := strings.TrimRight(fmt.Sprintf("%0*d", width, frac), "0")
	return fmt.Sprintf("%d.%s", whole, digits)
}
