package datetime

import (
	"math/big"
	"testing"
	"time"
)

// ns builds a Duration from an exact nanosecond count, which is the only way one
// is made inside the package.
func ns(t *testing.T, v string) Duration {
	t.Helper()
	n, ok := new(big.Int).SetString(v, 10)
	if !ok {
		t.Fatalf("bad nanosecond literal %q", v)
	}
	return durationOf(n)
}

// TestDurationAccessorsAreExact covers the shape that replaced time.Duration's
// float64: a whole count and the nanoseconds left over, which together lose
// nothing at any magnitude.
func TestDurationAccessorsAreExact(t *testing.T) {
	// 1h30m0.25s, which has a remainder in every unit down to nanoseconds.
	d := ns(t, "5400250000000")

	for _, tc := range []struct {
		name        string
		call        func() (int64, int64)
		whole, rest int64
	}{
		{"Hours", d.Hours, 1, 1800250000000},
		{"Minutes", d.Minutes, 90, 250000000},
		{"Seconds", d.Seconds, 5400, 250000000},
		{"Milliseconds", d.Milliseconds, 5400250, 0},
		{"Microseconds", d.Microseconds, 5400250000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			whole, rest := tc.call()
			if whole != tc.whole || rest != tc.rest {
				t.Errorf("%s() = (%d, %d), want (%d, %d)", tc.name, whole, rest, tc.whole, tc.rest)
			}
			// The pair has to reconstruct the whole, or the remainder is not one.
			if tc.name == "Hours" && whole*int64(time.Hour)+rest != 5400250000000 {
				t.Errorf("(%d, %d) does not add back up", whole, rest)
			}
		})
	}

	if got := d.Nanoseconds(); got.String() != "5400250000000" {
		t.Errorf("Nanoseconds() = %s, want 5400250000000", got)
	}
}

// TestDurationSignsAgree pins the rule that keeps a negative span readable: both
// halves carry the sign, so nothing reads as a positive remainder against a
// negative whole.
func TestDurationSignsAgree(t *testing.T) {
	d := ns(t, "-5400250000000")

	for _, tc := range []struct {
		name string
		call func() (int64, int64)
	}{
		{"Hours", d.Hours}, {"Minutes", d.Minutes}, {"Seconds", d.Seconds},
		{"Milliseconds", d.Milliseconds}, {"Microseconds", d.Microseconds},
	} {
		whole, rest := tc.call()
		if whole > 0 || rest > 0 {
			t.Errorf("%s() = (%d, %d); both should be at or below zero", tc.name, whole, rest)
		}
	}
	if d.Sign() != -1 {
		t.Errorf("Sign() = %d, want -1", d.Sign())
	}
	if d.IsZero() {
		t.Error("IsZero() = true for a non-zero span")
	}
}

func TestDurationString(t *testing.T) {
	tests := []struct {
		in   string // nanoseconds
		want string
	}{
		{"0", "0s"},
		{"1", "1ns"},
		{"999", "999ns"},
		{"1500", "1.5µs"},
		{"1500000", "1.5ms"},
		{"1500000000", "1.5s"},
		{"61000000000", "1m1s"},
		{"3600000000000", "1h0m0s"},
		{"5400000000000", "1h30m0s"},
		{"86400000000000", "24h0m0s"},
		{"82800000000000", "23h0m0s"},
		{"-1500000000", "-1.5s"},
		{"-5400000000000", "-1h30m0s"},
		// Wider than time.Duration can hold at all: about 10,000 years.
		{"315569520000000000000", "87658200h0m0s"},
	}

	for _, tc := range tests {
		if got := ns(t, tc.in).String(); got != tc.want {
			t.Errorf("Duration(%sns).String() = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestDurationIsComparable is the counterpart to DateTime being deliberately not
// comparable. There is no pointer here and the representation is normalized, so
// == answers exactly and needs no Equal to stand in for it.
func TestDurationIsComparable(t *testing.T) {
	a := ns(t, "5400250000000")
	b := ns(t, "5400250000000")
	c := ns(t, "5400250000001")

	if a != b {
		t.Error("two Durations built from the same nanoseconds compare unequal")
	}
	if a == c {
		t.Error("two Durations a nanosecond apart compare equal")
	}
	if (Duration{}) != ns(t, "0") {
		t.Error("the zero Duration differs from one built from zero nanoseconds")
	}
}

// TestDurationExceedsTimeDuration is why the type exists rather than time.Duration
// being returned: the span this package can express is about thirty-four times
// what an int64 of nanoseconds holds.
func TestDurationExceedsTimeDuration(t *testing.T) {
	widest := ns(t, "315569520000000000000")

	if widest.Nanoseconds().IsInt64() {
		t.Error("the widest span fits an int64; time.Duration would have held it")
	}
	// Everything coarser still fits, which is why only Nanoseconds is wide.
	if micros, rem := widest.Microseconds(); micros != 315569520000000000 || rem != 0 {
		t.Errorf("Microseconds() = (%d, %d), want (315569520000000000, 0)", micros, rem)
	}
	if hours, rem := widest.Hours(); hours != 87658200 || rem != 0 {
		t.Errorf("Hours() = (%d, %d), want (87658200, 0)", hours, rem)
	}
}
