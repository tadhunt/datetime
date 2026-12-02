package datetime

import "strings"

// Fields is a set of the components a DateTime may carry.
//
// Each component is known or unknown independently: a value may hold a month
// with no year, or an hour with no minute.
type Fields uint8

// There can be no more than eight fields. A ninth fits neither Fields nor the
// byte of a SortKey that records which fields a value has, one bit each (see
// specificity), and widening that byte changes the layout of every key already
// stored in a database.
const (
	FieldYear Fields = 1 << iota
	FieldMonth
	FieldDay
	FieldHour
	FieldMinute
	FieldSecond
	FieldNanosecond
	FieldZone
)

// Groups of related fields, for the common cases.
const (
	FieldsDate  = FieldYear | FieldMonth | FieldDay
	FieldsClock = FieldHour | FieldMinute | FieldSecond | FieldNanosecond
	FieldsAll   = FieldsDate | FieldsClock | FieldZone
)

// fieldNames is ordered coarsest to finest: the order Fields.String lists them
// in, and the order comparisons walk them in. It is an array so that its length
// is a constant, which sql.go checks.
var fieldNames = [...]struct {
	field Fields
	name  string
}{
	{FieldYear, "year"},
	{FieldMonth, "month"},
	{FieldDay, "day"},
	{FieldHour, "hour"},
	{FieldMinute, "minute"},
	{FieldSecond, "second"},
	{FieldNanosecond, "nanosecond"},
	{FieldZone, "zone"},
}

// Has reports whether every field in f is present in s.
func (s Fields) Has(f Fields) bool { return s&f == f }

// Missing returns the fields of f that are absent from s.
func (s Fields) Missing(f Fields) Fields { return f &^ s }

// String lists the set coarsest first, for error messages.
func (s Fields) String() string {
	if s == 0 {
		return "none"
	}
	names := make([]string, 0, 8)
	for _, fn := range fieldNames {
		if s&fn.field != 0 {
			names = append(names, fn.name)
		}
	}
	return strings.Join(names, ", ")
}
