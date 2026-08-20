package datetime

import (
	"fmt"
	"strings"
)

// tbdToken is the standalone marker for a value with nothing known at all.
const tbdToken = "TBD"

// unknownSlot renders an unknown component as the same number of Xs as the
// digits it replaces. Fixed-width slots are what let the canonical form be read
// positionally, with no lexing.
func unknownSlot(width int) string { return strings.Repeat("X", width) }

// String returns the canonical form of d, which parses back to a value Equal to
// d for every value the type can hold.
//
// It is for logs, errors and tests, not for display.
//
// The form has three segments — date, clock, zone — and elides at two levels. A
// segment that is entirely unknown is dropped wherever it sits; within a segment,
// only trailing unknowns drop, and an interior gap is written as Xs, one per
// digit of the slot it replaces.
//
//	{y,m,d}         2026-08-28
//	{y,m}           2026-08
//	{y,d}           2026-XX-28
//	{y,m,d,h,mi}    2026-08-28T14:00
//	{h,mi}          T14:00
//	{h,s}           T14:XX:45
//	{}              TBD
//	{zone}          TBD America/New_York
//
// T introduces the clock whether or not a date precedes it, and declares it
// 24-hour: a meridiem is not part of this form.
//
// When both the date and the clock are absent, a bare TBD stands in.
func (d DateTime) String() string {
	var b strings.Builder

	date := d.formatDate()
	clock := d.formatClock()

	switch {
	case date == "" && clock == "":
		b.WriteString(tbdToken)
	default:
		b.WriteString(date)
		b.WriteString(clock)
	}

	if z, ok := d.Zone(); ok {
		b.WriteByte(' ')
		b.WriteString(z.Name())
	}
	return b.String()
}

// formatDate renders the date segment, or "" when no date component is known.
func (d DateTime) formatDate() string {
	const (
		iYear = iota
		iMonth
		iDay
	)
	present := [3]bool{
		d.fields&FieldYear != 0,
		d.fields&FieldMonth != 0,
		d.fields&FieldDay != 0,
	}
	last := -1
	for i, ok := range present {
		if ok {
			last = i
		}
	}
	if last < 0 {
		return ""
	}

	parts := make([]string, 0, 3)
	for i := 0; i <= last; i++ {
		switch {
		case !present[i]:
			if i == iYear {
				parts = append(parts, unknownSlot(4))
			} else {
				parts = append(parts, unknownSlot(2))
			}
		case i == iYear:
			parts = append(parts, fmt.Sprintf("%04d", d.y))
		case i == iMonth:
			parts = append(parts, fmt.Sprintf("%02d", d.m))
		case i == iDay:
			parts = append(parts, fmt.Sprintf("%02d", d.d))
		}
	}
	return strings.Join(parts, "-")
}

// formatClock renders the clock segment including its leading T, or "" when no
// clock component is known.
func (d DateTime) formatClock() string {
	present := [4]bool{
		d.fields&FieldHour != 0,
		d.fields&FieldMinute != 0,
		d.fields&FieldSecond != 0,
		d.fields&FieldNanosecond != 0,
	}
	last := -1
	for i, ok := range present {
		if ok {
			last = i
		}
	}
	if last < 0 {
		return ""
	}

	values := [3]int{d.hh, d.mm, d.ss}
	parts := make([]string, 0, 3)
	for i := 0; i <= last && i < 3; i++ {
		if !present[i] {
			parts = append(parts, unknownSlot(2))
			continue
		}
		parts = append(parts, fmt.Sprintf("%02d", values[i]))
	}

	out := "T" + strings.Join(parts, ":")
	if last == 3 { // nanosecond known
		// The loop above ran to i == 2, so the seconds slot the fraction hangs
		// off is already there, as digits or as Xs.
		out += "." + formatFraction(d.ns)
	}
	return out
}

// formatFraction renders a nanosecond count as a decimal fraction with trailing
// zeros removed, keeping at least one digit so a known zero remains visible.
func formatFraction(ns int) string {
	s := fmt.Sprintf("%09d", ns)
	s = strings.TrimRight(s, "0")
	if s == "" {
		s = "0"
	}
	return s
}
