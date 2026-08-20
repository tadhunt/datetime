package datetime

import (
	"fmt"
	"time"
)

// excelEpochDays is the day number of 1899-12-31, which Excel calls serial 0 in
// its 1900 date system, so that 1900-01-01 is serial 1.
var excelEpochDays = daysFromCivil(1899, 12, 31)

// excelLeapBugDays is the first day whose serial is inflated by Excel's phantom
// 29 February 1900. See ToExcel.
var excelLeapBugDays = daysFromCivil(1900, 3, 1)

// ToExcel returns d as an Excel serial date in the 1900 system.
//
// It requires the whole date. If any clock component is set, all four are
// required: a partial clock cannot produce an exact fraction of a day. The zone
// is not used and need not be known — an Excel serial is a civil day count, not
// an instant.
//
// Excel's 1900 system contains a 29 February 1900 that never existed, so every
// serial on or after 1 March 1900 is one greater than the true day count. That
// is reproduced here, because the point of the number is that Excel reads it.
//
// Dates before 1900-01-01 have no representation and return an error.
func (d DateTime) ToExcel() (float64, error) {
	if missing := d.Missing(FieldsDate); missing != 0 {
		return 0, fmt.Errorf("datetime: no Excel serial: %s unknown", missing)
	}
	if clock := d.fields & FieldsClock; clock != 0 && clock != FieldsClock {
		return 0, fmt.Errorf("datetime: no Excel serial: a partial clock cannot give an exact "+
			"fraction of a day (%s unknown)", d.Missing(FieldsClock))
	}

	civil := daysFromCivil(d.y, d.m, d.d)
	days := civil - excelEpochDays
	if days < 1 {
		return 0, fmt.Errorf("datetime: %s is before 1900-01-01, which Excel cannot represent",
			d.formatDate())
	}
	// Excel's phantom 29 February 1900 sits at serial 60.
	if civil >= excelLeapBugDays {
		days++
	}

	serial := float64(days)
	if d.fields&FieldsClock == FieldsClock {
		const nsPerDay = 24 * 60 * 60 * 1e9
		ns := float64(d.hh)*float64(time.Hour) +
			float64(d.mm)*float64(time.Minute) +
			float64(d.ss)*float64(time.Second) +
			float64(d.ns)
		serial += ns / nsPerDay
	}
	return serial, nil
}

// daysFromCivil returns the number of days from 0000-03-01 to the given civil
// date, using the proleptic Gregorian calendar. It is exact for any year and
// does not go through time.Time.
func daysFromCivil(y, m, d int) int {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 {
		era = (y - 399) / 400
	}
	yoe := y - era*400 // [0, 399]
	mp := (m + 9) % 12 // March = 0
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe
}
