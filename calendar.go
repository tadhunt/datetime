package datetime

import "strconv"

// Month is a month of the year, January being 1.
type Month int

// The months, in order.
const (
	January Month = 1 + iota
	February
	March
	April
	May
	June
	July
	August
	September
	October
	November
	December
)

var monthNames = [...]string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

// String returns the English name of the month. A month outside January to
// December renders as its number, which is what New and Parse refuse.
func (m Month) String() string {
	if m < January || m > December {
		return "month " + strconv.Itoa(int(m))
	}
	return monthNames[m-January]
}

// Weekday is a day of the week, Sunday being 0.
type Weekday int

// The days of the week, in order.
const (
	Sunday Weekday = iota
	Monday
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
)

var weekdayNames = [...]string{
	"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday",
}

// String returns the English name of the day.
func (w Weekday) String() string {
	if w < Sunday || w > Saturday {
		return "weekday " + strconv.Itoa(int(w))
	}
	return weekdayNames[w]
}
