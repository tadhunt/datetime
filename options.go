package datetime

// DateOrder says which field of a slash-separated date is the month.
type DateOrder int

const (
	// MonthFirst reads 10/3/2024 as October 3.
	MonthFirst DateOrder = iota
	// DayFirst reads 10/3/2024 as 10 March.
	DayFirst
)

// MeridiemPolicy chooses what to do when one half of a time range carries AM or
// PM and the other does not.
type MeridiemPolicy int

const (
	// MeridiemCoerce gives the unmarked half whichever meridiem produces the
	// shorter span, allowing the range to cross midnight, and prefers a non-zero
	// span. "11 - 1 PM" is 11 AM to 1 PM; "9 PM - 1" is 9 PM to 1 AM.
	MeridiemCoerce MeridiemPolicy = iota
	// MeridiemBorrow copies the marked meridiem verbatim, so "11 - 1 PM" is
	// 11 PM to 1 PM.
	MeridiemBorrow
	// MeridiemStrict errors rather than choosing.
	MeridiemStrict
)

// ElidedClockPolicy chooses what an omitted trailing clock field means in a
// free-form time, where "2 PM" may be an hour whose minute nobody stated or a
// shorthand for 2:00:00.0.
type ElidedClockPolicy int

const (
	// ElidedClockUnknown leaves the omitted fields unknown, so "2 PM" carries an
	// hour and nothing finer, and denotes the whole of that hour.
	ElidedClockUnknown ElidedClockPolicy = iota
	// ElidedClockZero reads the omission as trailing zeros, so "2 PM" is
	// 14:00:00.0 and "1:30 PM" is 13:30:00.0, each a single moment.
	ElidedClockZero
)

// ZoneParser turns the text following a date or time into a Zone, and reports
// how many bytes of s the zone occupied.
//
// It receives the remainder whole and untokenized, so a zone name containing a
// space, such as "AZ MST", reaches it intact — and so deciding where the zone
// ends is its job, not the grammar's. The grammar cannot do it: zone names come
// from the caller at run time, and a grammar others implement in their own
// language cannot have terminals that vary at run time.
//
// Text it leaves unconsumed is a parse error naming that text. A resolver that
// reports a count shorter than what it recognized will reject valid input; one
// that reports a longer count will swallow whatever follows, which is the defect
// the count exists to prevent.
type ZoneParser func(s string) (Zone, int, error)

// Option configures a parse.
type Option func(*config)

type config struct {
	dateOrder    DateOrder
	dateOrderSet bool
	zoneParser   ZoneParser
	meridiem     MeridiemPolicy
	elidedClock  ElidedClockPolicy
}

func newConfig(opts []Option) *config {
	c := &config{
		zoneParser: LoadZonePrefix,
		meridiem:   MeridiemCoerce,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// WithDateOrder says which field of a slash-separated date is the month.
//
// There is no default. Without this option a slash-separated date is a parse
// error, because 10/3/2024 is October 3 in the United States and 10 March nearly
// everywhere else, and nothing in the string decides.
//
// It gates only that form. Month-name dates, ISO dates and bare TBD parse
// without it.
func WithDateOrder(o DateOrder) Option {
	return func(c *config) {
		c.dateOrder = o
		c.dateOrderSet = true
	}
}

// WithZoneParser supplies the resolver for the trailing zone text.
//
// The default is LoadZonePrefix, which accepts IANA names only. A caller whose
// input uses abbreviations such as EST or AZ-MST passes its own table here, and
// may fall back to LoadZonePrefix for anything the table misses.
func WithZoneParser(p ZoneParser) Option {
	return func(c *config) { c.zoneParser = p }
}

// WithMeridiem chooses how a time range with only one AM or PM is read.
func WithMeridiem(p MeridiemPolicy) Option {
	return func(c *config) { c.meridiem = p }
}

// WithElidedClock chooses what an omitted trailing clock field means.
//
// The default is ElidedClockUnknown, under which "2 PM" carries an hour alone and
// "1:30 PM" an hour and a minute. Neither yields an Instant, both denoting a span
// rather than a moment. ElidedClockZero fills the omitted fields with zero, so
// each is a single moment.
//
// It applies to free-form times only. The omitted fields of a T-introduced clock
// are always unknown, that being what the canonical form writes them as.
func WithElidedClock(p ElidedClockPolicy) Option {
	return func(c *config) { c.elidedClock = p }
}

// The separators between the two halves of a time range — hyphen, en dash and
// em dash — are fixed by grammar.peg and are not configurable. A grammar that
// others implement in their own language cannot have terminals that vary at run
// time.
