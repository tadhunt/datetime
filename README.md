# datetime

A Go library for managing dates, times and time ranges in which any
or all components may be unknown.  Supports parsing, comparing,
converting, and merging and narrowing of fields.
Emits canonical string and JSON forms which reparse losslessly, and a
sort key with which a database orders values the way `Compare` does.

| value | means |
|---|---|
| `2026-08-28T14:00:00.0 America/Denver` | A specific instant; every component known |
| `2026-08-28T14:00 America/Denver` | Some moment during that minute — second and nanosecond unknown |
| `2026-10` | October 2026, day unknown |
| `XXXX-08-28` | The 28th of August, year unknown |
| `2026-XX-28` | The 28th of some month in 2026 |
| `T14:00` | The minute 14:00, on an unknown day, in an unknown zone |
| `T14` | Some moment during the 2PM hour, likewise |
| `TBD` | Nothing known |
| `August TBD, 2026 \| 1:XX PM US/Eastern` | Some day in August 2026 in the US/Eastern timezone, at some minute during the 1PM hour |

The components are independent rather than a precision ladder, so a value can
carry a month and a time of day with no day in between: `August TBD, 2026 |
2:00PM - 3:30PM EST` is a settled time on an undecided day.

## The problem

`time.Time` is an instant, but things like bare dates and explicit
ranges denote periods, and are not representable by the standard
time library.

Store `2026-08-28` as midnight UTC, read it back in `America/Denver`,
and it is the 27th. If that date decides which month a commission
is earned in, or which quarter revenue lands in, the answer is now
wrong and nothing errored. The usual patches move the failure rather
than remove it: normalize to UTC, store the zone name and re-resolve,
pick noon instead of midnight.

The same loss runs the other way, at the point data arrives.
Scheduling data is full of values like `October TBD, 2026 | 2:00PM - 3:30PM EST`,
where the time of day is settled and the day of the
month is not.

This package solves the problem by storing what is known, and
refusing questions it cannot answer from that. In general the library
provides the minimal API necessary to implement the mechanics, while
policy is left to the caller.

```go
// One value in the form String emits, one as a person wrote it.
a, err := datetime.Parse("2026-10-15T09:00 America/Denver")
b, err := datetime.Parse("October TBD, 2026 America/New_York")

b.Month()   // time.October, true
b.Day()     // 0, false — unknown, not defaulted to the 1st
```

The day of `b` stays unknown until something sets it, and that does not stop it
being used. Values order against each other based on whatever each one knows:

```go
events := []datetime.DateTime{a, b}
slices.SortStableFunc(events, datetime.DateTime.Compare)
// b first: the earliest October could mean is the 1st, which precedes the 15th.
```

A time range parses the same way, through `ParseRange`:

```go
r, err := datetime.ParseRange("October TBD, 2026 | 2:00PM - 3:30PM America/New_York")

r.Start()   // 2026-10T14:00 America/New_York
r.End()     // 2026-10T15:30 America/New_York
```

Ranges have no `Compare` of their own, because which end orders a span is a
policy question: by start, by end, by duration. Order them by whichever end you
mean. Overlap is no obstacle, and neither is the wall clock disagreeing with the
timeline:

```go
syd, err := datetime.ParseRange("2026-10-15T09:00-17:00 Australia/Sydney")
den, err := datetime.ParseRange("2026-10-14T20:00-01:00 America/Denver")

spans := []datetime.Range{den, syd}
slices.SortStableFunc(spans, func(x, y datetime.Range) int {
    return x.Start().Compare(y.Start())
})
// syd sorts first, despite showing the later date. As UTC periods they
// interleave, each holding ground the other does not:
//
//   syd  2026-10-14T22:00Z ●────────────────────────● 2026-10-15T06:00Z
//   den              2026-10-15T02:00Z ●───────────────● 2026-10-15T07:00Z
```

## Rationale

A value carries eight components in any combination: year, month, day, hour,
minute, second, nanosecond, zone. A month with no year is a value, as is a day
with no time, a time with no date, or a month with a time of day but no day.

Keeping a value partly unknown is only useful if it survives what you do with dates.
Three operations are where it usually gets lost.

**Moving a bare date to another zone.** A booking date recorded in
`Australia/Sydney` has to be expressed in the finance team's zone to decide which
period it falls in. A date denotes a whole day, so there is no automatic answer:
which moment of that day stands for it is a business rule. The usual implicit
choice is midnight, which shifts the day backwards across most of the world.

```go
// A booking date means 09:00 in the seller's zone. The finance team's zone
// decides which commission period it counts toward.
booked, _ := datetime.Parse("2026-06-01 Australia/Sydney")
denver, _ := datetime.LoadZone("America/Denver")

bookedAt, err := booked.InAt(denver, datetime.TimeOfDay{Hour: 9})

bookedAt.String()   // "2026-05-31 America/Denver": the May period, not June
bookedAt.Hour()     // 0, false: the anchor decided which day, and is not kept
bookedAt.Fields()   // year, month, day, zone — exactly what booked carried
```

`In` converts a value that carries a time of day. `InAt` refuses to convert one
that does not until you supply the moment, so the rule is written down once
instead of being implied by whichever hour a previous conversion left behind. Get
it wrong on an invoice and a commission is paid in the wrong month.

**Ordering values that are not instants.** A list holding
`2026-08-28T14:00 America/Denver`, a month with no day, and a value with no zone
at all still has to render in some order; sorting is not optional because a third
of the rows are vague. `Compare` places what can be placed, chronologically in UTC
by the earliest instant each value could denote, and sorts the rest ahead of them
by what they know. It invents a position for nothing.

**Storing it and getting it back unchanged.** A wire format that holds only
instants forces a guess at write time. Here absence means unknown on the wire as
in memory, nothing is normalized to UTC, and no zone is rewritten, so the round
trip has nothing to lose. The text form reads back to a value equal in every field.

## Mechanism, never policy

Where an answer needs a business decision, the library refuses and names what is
missing rather than guessing:

```go
d, _ := datetime.Parse("2026-08-28")
_, err := d.Instant()
// datetime: no instant: hour, minute, second, nanosecond, zone unknown
```

A bare date has no instant. Which moment of that day you mean, and in which zone,
is your decision; you make it explicitly and the library does the arithmetic.

## Install

```
go get github.com/tadhunt/datetime
```

No dependencies. The parser is generated at build time from `grammar.peg`, but the
generated source is committed, so building this package needs nothing but Go.

GORM support is a module of its own, `github.com/tadhunt/datetime/gormkey`, so
that GORM stays out of this one's requirements. See [Databases](#databases).

Maintainers release through the Makefile, never by tagging by hand. Its
`CORE_VERSION` and `GORMKEY_VERSION` state the versions each commit is released
as: to release, change them, run `make tidy`, commit and push, then run `make
release`. That tags whichever version is not tagged yet, the core before
`gormkey`. The order matters because `gormkey/go.mod` builds against the core
beside it through a `replace` that consumers never see. What they get is the
core version its `require` names, which `make tidy` sets to `CORE_VERSION`.
Before it tags `gormkey`, `make release` builds and tests it against that
release, fetched as a consumer would fetch it.

## Building values

A zone is always named and always supplied. `Zone` wraps a `*time.Location`
together with the name it was loaded under, because that name is the value's
identity: it is what gets compared, stored and serialized, and a `*time.Location`
cannot supply it. `time.FixedZone` has no IANA name at all, and `loc.String()`
will hand back `"Local"`, which means whichever zone the machine is in and gives
different answers on a laptop and on a server. `LoadZone` rejects `"Local"` for
that reason.

So nothing here infers a zone, including from a `time.Time`:

```go
den, err := datetime.LoadZone("America/Denver")

d, err := datetime.Day(2026, time.August, 28, den)          // a date
d, err := datetime.YearMonth(2026, time.October, den)       // a month
d, err := datetime.Wall(2026, time.August, 28, 14, 0, 0, 0, den)
d, err := datetime.FromInstant(time.Now(), den)             // that moment, read in Denver
d, err := datetime.Now(den)                                 // the same, said once
d := datetime.Unknown()                                     // nothing known
```

`Now` is the only function here that reads the system clock, and the only ambient
dependency in the package — `LoadZone` refuses `"Local"` for the same reason it is
worth a moment's thought. Code whose behaviour at a boundary matters, a pay period
or a billing cut-off, should hold its own clock and call `FromInstant`, so that
the boundary can be tested.

`FromInstant` is the one bridge from `time.Time`. It converts rather than
relabels: a `time.Time` is an absolute instant and its own `Location` is only a
lens, so the zone it arrives in is irrelevant and the components come out as
Denver would show them. Every component is set, including the zone you named.

It errors on two inputs it cannot express: the zero `Zone`, since an instant has
no components until something says where to read it, and a year outside 0–9999,
which a `time.Time` holds happily and the four-digit year slot does not. Being
the one entry point for outside data, it is also the one most likely to be handed
either.

It is not reversible through a daylight-saving fold. When Denver clocks fall back,
01:30 happens twice; civil fields cannot distinguish the two, and `Instant`
returns the earlier. Keep the original `time.Time` if you need the exact moment
back.

`New` is the general case, taking whichever components you have. A nil field means
unknown. The fields are pointers because zero is a legal year, hour, minute, second
and nanosecond, so the default zero value can't stand for absence. `Ptr` exists
because Go has no address-of for a literal.

```go
d, err := datetime.New(datetime.Parts{
    Year: datetime.Ptr(2026), Month: datetime.Ptr(10), Zone: den,
})   // October 2026, day unknown
```

`Parts()` is the inverse, so `New(d.Parts())` returns the value it was given.

Impossible values are refused. February 30 is rejected whatever the year;
February 29 with *no* year is accepted, because it cannot be disproved.

## Where this differs from `time.Date`

`time.Date` normalizes where this package refuses, in two places.

**Fields outside their range roll over.** Its documentation gives October 32 as
November 1, so `time.Date(2025, time.February, 30, …)` is 2 March and the 2024
call is 1 March, neither returning an error. A bad field from upstream becomes a
real, plausible date, and which one depends on whether the year is a leap year.

Normalizing is also undefined once a component can be unknown: `February 29` with
no year is March 1 if you assume a common year and itself if you assume a leap
year, and nothing in the value says which. `time.Date` never faces that, because
a `time.Time` always knows its year. So the rule here is to reject what is
impossible *given what is known*.

**A wall clock the clocks skip moves backwards.** On a spring-forward day
`time.Date` maps 02:30 to 01:30, which is also what it returns for an input of
01:30 — two distinct wall times collapsed onto one instant, with no way back.
`Wall` and `Parse` reject the gap instead, and `Instant` resolves a repeated wall
time to the earlier of the two rather than choosing arbitrarily.

Both are written up in `DESIGN-NOTES.md`.

## Reading them

Every accessor reports whether the component is known:

```go
if day, ok := d.Day(); ok { ... }
d.Has(datetime.FieldsDate)          // year, month and day all known?
d.Missing(datetime.FieldsAll)       // what is not known
```

`Weekday` reads the same way and needs only the date — no zone, no clock, since
every zone agrees which day of the week a calendar date is:

```go
if wd, ok := d.Weekday(); ok { ... }   // time.Weekday
```

`Only` narrows and `With` merges:

```go
date := d.Only(datetime.FieldsDate | datetime.FieldZone)  // drop the clock
whole, err := date.With(clock)                            // errors on a conflict
```

## Comparing them

`==` does not compile on `DateTime`, `Zone` or `Range`. Use `Equal`:

```go
a.Equal(b)      // same fields with the same values, zone names included
r.Equal(s)      // both ends Equal
z.Equal(other)  // same zone name
```

A `Zone` carries its name, which is its identity, and the `*time.Location` that
name resolved to. `==` would compare the pointer alongside the name, and
`time.LoadLocation` returns a fresh `Location` on every call for every zone but
`UTC` — so `==` would report identical values as different everywhere except in
tests, which are written in `UTC`. `Zone` carries a zero-width `[0]func()` field
so that the compiler rejects `==` rather than leaving it to a code review, and
`DateTime`, `Range` and `Parts` inherit that by holding one.

It costs something: these types cannot be map keys, and neither can a struct that
holds one. Key by `z.Name()` instead, which is what a correct `==` would have
compared. Ordering is unaffected — see `Compare` above.

## Arithmetic

One component per call, and the operations change footing at the day:

```go
d, err := start.AddDays(14)      // AddYears, AddMonths, AddDays move the calendar
d, err := start.AddHours(2)      // AddHours and finer move through time
```

**Days and up move the calendar.** Fourteen days after March 1 is March 15
whether or not a transition falls between them, and one day after noon is noon.
Going through instants and adding 14×24h gets both wrong twice a year.

**Hours and down move through time.** Adding an hour adds an hour, so across a
spring-forward in `America/Denver`:

```go
noon.AddDays(1)      // 2025-03-09T12:00 — one day, 23 hours of it
noon.AddHours(24)    // 2025-03-09T13:00 — 24 hours, and the calendar has moved on
```

The line falls where a unit stops being a fixed quantity of time: an hour is one,
a day is not. It's the same line `Range` draws between its calendar accessors and
`Elapsed`, and the same one `java.time` draws between `plusDays` and `plusHours`.

Each operation requires the component it moves and every coarser one, so that a
carry always has somewhere to go — `AddHours` on a bare `T23:00` would produce a
day rollover with no day to put it in, and says so instead. A zone is never
required: without one there are no transitions, so both readings coincide.

There is no `EndOfMonth`, because it is two primitives and the library does not
ship the compositions — the same reason `Compare` has no `After`:

```go
first, err := datetime.Day(2026, time.February, 1, z)
next, err := first.AddMonths(1)
last, err := next.AddDays(-1)                    // 2026-02-28, leap years included
```

A result the calendar or the zone will not carry is **resolved, not refused**. A
day past the end of the target month clamps to the last day of it, so January 31
plus one month is February 28. A wall time the clocks skipped moves later by the
length of the gap, so 02:30 on a spring-forward day in `America/Denver` becomes
03:30. Both match `java.time`, `Temporal`, .NET and the rest; `DESIGN-NOTES.md`
has the comparison, and the reason `Wall` still refuses what arithmetic resolves.

What remains an error is only what the value cannot hold: a component the
operation needs, or a year outside 0–9999.

There is deliberately no multi-field `Add`. Month-then-day and day-then-month give
different answers — `2026-01-10` plus 25 days plus a month is March 4, the same
two in the other order is March 7 — so a single call would have to bury the choice
in a doc comment instead of leaving it at the call site.

## Measuring a span

A `Range` is two `DateTime`s, so it can say how far apart they are. Three
questions, three answers, and they are not interchangeable:

```go
r := datetime.NewRange(from, to)

r.Years()    // whole calendar units, signed  (int, error)
r.Months()
r.Days()

r.Parts()    // the decomposition             (RangeParts, error)

r.Elapsed()  // the time that passed          (Duration, error)
```

**Whole units** count how many of something fit in the span. **`Parts`** breaks it
down coarsest first, and prints in calendar units. Both are on the calendar.
**`Elapsed`** is the only one that is not: it reports time, which is a different
kind of thing — a month is not a quantity of time, and neither, across a
transition, is a day.

```go
// 2026-01-01 to 2026-02-15
r.Days()     // 45
r.Parts()    // "1mo 14d"
```

Those two are both right and neither substitutes for the other: January's 31 days
were spent buying the month, so they cannot appear in both.

### Zones are resolved before anything is subtracted

The ends go on one calendar first — the end is converted into the start's zone —
so the same instant written two ways has no length between it:

```go
// 2026-01-01T10:00 US/Mountain and 2026-01-02T04:00 Australia/Sydney
// are the same moment.
r.Parts()     // "0ns"
r.Elapsed()   // 0s
```

Comparing the wall fields directly would have answered eighteen hours, and would
have disagreed with the order `Compare` sorts the same two values into.

Two bare dates in different zones have no length at all, and say so. Converting a
date needs a time of day, which is `InAt`'s whole subject; the library will not
pick one.

### The calendar against the clock

Once both ends are on one calendar, zones do nothing further to the counting. So
a span crossing a transition still counts a calendar day, while the time that
passed is not a day at all:

```go
// noon to noon in America/Denver
r.Days()      // 1        either way
r.Elapsed()   // 23h0m0s  across the March transition
              // 25h0m0s  across the November one
```

Both are right. A pay period wants the first — a fortnight has to stay a
fortnight and keep landing on the same weekday. Hours worked on a timesheet want
the second; nobody was at their desk for the hour the clocks skipped.

`Elapsed` needs whole instants at both ends, since that is what an instant is.
The calendar accessors ask far less: two bare dates measure fine.

### Both ends must be known to the same precision

```go
from, _ := datetime.Parse("2026-01-01T23:00 America/Denver")
to,   _ := datetime.Parse("2026-01-05 America/Denver")
datetime.NewRange(from, to).Days()
// datetime: cannot measure from start 2026-01-01T23:00 America/Denver with
// minute precision to end 2026-01-05 America/Denver with day precision
```

`2026-01-05` is a whole day, so that span is three days or four depending on a
component the value does not carry. Say which reading you meant and it measures:

```go
datetime.NewRange(from.Only(datetime.FieldsDate|datetime.FieldZone), to).Days()  // 4
```

### `Duration`

`Elapsed` returns a `datetime.Duration`, not a `time.Duration`, for two reasons. A
`time.Duration` is an int64 of nanoseconds and so reaches about 292 years, where
this calendar runs to ten thousand. And its `Hours`, `Minutes` and `Seconds`
return `float64`, which stops being exact to the nanosecond after about 104 days —
quietly.

So the accessors return a whole count and the remainder, and nothing is
approximated:

```go
h, rem := d.Hours()          // and Minutes, Seconds, Milliseconds, Microseconds
d.Nanoseconds()              // *big.Int — the one unit that leaves int64
d.String()                   // "23h0m0s"

fractional := float64(h) + float64(rem)/float64(time.Hour)   // if you want it
```

The different shape is deliberate twice over: a call written against
`time.Duration` will not compile against this, so nothing ports across silently
and returns 1 where it used to return 1.5.

`Duration.String` stops at hours, because a day is not a fixed quantity of time.
A calendar year prints as `8760h0m0s` there and as `1y` from `Parts`.

## Parsing

`grammar.peg` at the repository root is the normative definition of the accepted
text, and the parser is generated from it, so there is no second hand-written
description to drift. It is a PEG, so ordered choice makes it unambiguous by
construction, and a port to another language needs that file and nothing else.

```go
d,  err := datetime.Parse(s, opts...)            // one time; errors on a range
r,  err := datetime.ParseRange(s, opts...)       // one or two
d,  err := datetime.ParseIn(s, zone, opts...)    // supply a zone the text lacks
r,  err := datetime.ParseRangeIn(s, zone, opts...)
```

`Parse` and `ParseRange` accept the same text; they differ in what they promise to
return. `Parse` refuses a range rather than dropping its end. If you expected one
value and the data holds a span, that should be an error rather than a truncation.
`ParseRange` handles either, with `End().IsZero()` reporting that the text held a
single time.

Options exist where the text is ambiguous and the library will not choose for you:

| option | question it answers | default |
|---|---|---|
| `WithDateOrder` | is `10/3/2024` October 3rd or 10 March? | **none** — slash dates are a parse error without it |
| `WithZoneParser` | how do *your* zone tokens resolve? | `LoadZonePrefix`, IANA names only |
| `WithMeridiem` | `11 - 1 PM` — is the 11 AM or PM? | `MeridiemCoerce`, the shorter span |
| `WithElidedClock` | does `2 PM` mean the whole hour, or 14:00:00.0? | `ElidedClockUnknown`, the whole hour |

Only `WithDateOrder` has no default: the answer differs by country and nothing in
the string decides it, so the caller must. The rest default to the reading that
assumes least. The opening example passes none of them.

## The canonical form

`String()` writes a strict subset of the same grammar, and `Parse` reads it back.
There is one parser, not two:

```
YYYY-MM-DD THH:MM:SS.fff ZONE
```

Unknown components are `X`s, one per digit of the slot they replace. A trailing
unknown is dropped instead, along with everything after it, and an entirely
unknown segment vanishes:

| value | text |
|---|---|
| every component | `2026-08-28T14:30:45.5 America/Denver` |
| year, month, day | `2026-08-28` |
| year, month | `2026-08` |
| month, day | `XXXX-08-28` |
| year, day | `2026-XX-28` |
| date and clock | `2026-08-28T14:00` |
| clock only | `T14:00` |
| nothing | `TBD` |
| zone only | `TBD America/Denver` |

The fraction runs to as many digits as it needs, with trailing zeros trimmed and
never fewer than one digit, so a nanosecond known to be zero stays distinct from
one nobody has stated:

| value | text |
|---|---|
| nanosecond 500000000 | `2026-08-28T14:30:45.5` |
| nanosecond 0 | `2026-08-28T14:30:45.0` |
| nanosecond unknown | `2026-08-28T14:30:45` |
| second unknown, nanosecond 500000000 | `2026-08-28T14:30:XX.5` |

The last row is why the fraction has no `X` spelling of its own: it is always the
finest component, so leaving it off already says it is unknown. The seconds slot
above it can still be Xs, and has to be there for the fraction to hang from.

What `String` emits parses back to a value equal in **every field**, including a
range whose two ends fall on different days.

The slot widths bound what the type can hold: the year slot is four digits, so
years run 0–9999 and a wider one is refused at construction rather than stored and
then written in a form that will not read back.

## Zones

The name a zone was loaded under is kept **verbatim**. `US/Mountain` and
`America/Denver` are the same zone in tzdata but distinct identities here:
canonicalizing one to the other would rewrite what a caller chose, and the name is
what gets compared and serialized.

A caller whose data uses its own zone tokens (`HQ`, `WAREHOUSE-2`, a market code,
an abbreviation IANA has never heard of) supplies a resolver. It also reports
where the zone ends:

```go
datetime.WithZoneParser(func(s string) (datetime.Zone, int, error) {
    if name, n, ok := myTable.lookup(s); ok {
        z, err := datetime.LoadZone(name)
        return z, n, err
    }
    return datetime.LoadZonePrefix(s)   // the default: IANA names
})
```

Without the count, text trailing a value is absorbed into the zone name and
reported as a bad timezone.

> **Watch out:** `EST`, `MST` and `HST` are real IANA names: fixed offsets that
> never observe daylight saving. `EST` is not `US/Eastern`, and it resolves with
> no resolver supplied. If you mean the latter, say so in your table.

## Converting across zones

Two methods, with mutually exclusive preconditions:

```go
d.In(dest)              // needs a time of day; converts it
d.InAt(dest, anchor)    // needs a whole date and NO time of day; you supply the moment
```

The preconditions exclude each other: `In` errors on a value with no time of day,
and `InAt` errors on one that has it. Passing an anchor for a moment that already
exists would override it rather than convert it.

`InAt` never leaves the anchor in the result. It uses the anchor to find the
instant, then returns the components the source had, expressed in the destination.
A date goes in and a date comes out, on whichever day the anchor decided.

## Ordering

`Compare` is a valid ordering for `slices.SortStableFunc` over values of any
precision in any zones.

A value is *placeable* if it has both a year and a zone, which is enough to say
when it happened. Placeable values are ordered by the earliest instant each could
denote, compared in UTC. Unplaceable ones sort before all of them, and among
themselves by walking their fields coarsest to finest, a value lacking a field
sorting before one that has it.

One consequence: the date a value sorts under is not always the date it displays.
09:00 on 23 April in `Australia/Sydney` sorts under 22 April, because that is when
it happens in UTC.

## Serialization

JSON is one optional field per component, named for it. **Absence means unknown**,
uniformly, including the zone:

```json
{"year":2025,"month":10,"hour":15,"minute":0,"zone":"US/Mountain"}
```

October 2025 at 15:00 Mountain, day unknown. Nothing is normalized to UTC and no
zone is rewritten, so there is nothing to lose in the round trip. `UnmarshalJSON`
also accepts a bare string in the canonical form.

A `Range` is its two ends, with `end` omitted when the span holds a single time.
Both ends carry their own date, so a span crossing midnight keeps *both* days.

## Databases

SQL cannot run `Compare`, which needs the zone rules, so a table that sorts or
filters by a `DateTime` stores two columns: the value, and a sort key worked out
in Go whose bytewise order is `Compare`'s.

```sql
CREATE TABLE events (
    id         bigint PRIMARY KEY,
    start      jsonb  NOT NULL,   -- d, through Value and Scan
    start_key  bytea  NOT NULL    -- d.SortKey()
);
CREATE INDEX events_start ON events (start_key, id);

SELECT id, start, start_key FROM events
WHERE (start_key, id) > ($1, $2)   -- start_key and id of the previous page's last row
ORDER BY start_key, id
LIMIT 50;
```

`Value` and `Scan` carry the JSON, so the database's own JSON functions can read
the value too. `SortKey` returns 16 bytes, and comparing two keys is `Compare`
exactly, ties included, so every operator on the key column means what `Compare`
means: `start_key >= $1` with `lo.SortKey()` selects exactly the rows `Compare`
puts at or after `lo`. Rows that tie are ordered by the `id` after it, as a stable
sort orders them by input. A nullable column is `sql.Null[DateTime]`.

A key is a `SortKey`, a `[]byte` that implements `driver.Valuer`. That matters to
query builders that expand a slice argument into a list: GORM does, for `IN (?)`,
wherever a placeholder directly follows a parenthesis, so a plain `[]byte` cursor
in `(start_key, id) > (?, ?)` is bound as sixteen values. A key read back into a
`SortKey` is bound as one. With GORM, a `sql.Null[DateTime]` field also needs
`gorm:"type:text"` (or `jsonb`), since GORM cannot infer a column type for it and
settles on an integer.

The key column must compare bytewise: `bytea` in PostgreSQL, `BLOB` in SQLite,
`BINARY(16)` in MySQL. A text column compares under a collation, which is not
bytewise in general.

**Every write sets both columns.** The key is derived from the value and cannot
be computed in SQL, so an update that changes `start` and not `start_key` leaves
the row sorting where the old value did.

With GORM, `gormkey` carries this through the model's hooks:

```go
func (e *Event) BeforeCreate(*gorm.DB) error {
    e.StartKey = e.Start.SortKey()
    return nil
}

func (e *Event) BeforeUpdate(tx *gorm.DB) error {
    return gormkey.Update(tx.Statement, "Start", "StartKey")
}
```

`gormkey.Update` works out whether an update writes `Start` — on `Save`,
`Update`, or `Updates` with a map or a struct, narrowed by any `Select` or `Omit`
— and if so computes the key from the value written, replacing any key the
caller passed. A nullable pair, a `sql.Null[DateTime]` beside a
`sql.Null[SortKey]`, is kept the same way, and NULL written to the value, however
it is written, writes NULL to the key. It refuses an update whose key it cannot
compute or cannot add: `Start` written from a `gorm.Expr` or raw JSON, NULL
written where the key is a plain `SortKey`, a `Select` or `Omit` that leaves
`StartKey` out, or an `Updates` with a struct of a type other than the model's,
to which GORM's `SetColumn` cannot add a field; use the model's type or a map.
Whatever skips hooks skips it too: `UpdateColumn`, `UpdateColumns`, sessions with
`SkipHooks`, and raw SQL. It decides which columns an update writes by GORM's
own rules as of v1.31.0, which its tests pin.

**A key is only as current as the tzdata that wrote it.** `Compare` reads the
zone rules on every call, while a stored key keeps the rules in force when it was
written. When a zone's rules change, values already stored in that zone keep
sorting under the old offsets until their keys are written again. After a tzdata
update, rewrite each key that differs from what `SortKey` now returns for the
value beside it. It follows that every process writing a table should run on the
same tzdata, and that a page cursor should be the key stored in the row rather
than one recomputed from its value.

**Grouping by period.** To count or total by day, week or month, do not extract
a date. The JSON holds the date where the value was written, not where the
period is counted; and a date taken in UTC puts 19:00 on December 31 in New York
into January. Group by edges instead. Work out in Go where each period begins,
in the zone whose periods are meant, and take each edge's `EdgeKey`: a period is
then a half-open interval of keys, and a table of those intervals makes the
grouping a join.

```go
// The months of 2027, as New York counts them.
ny, _ := datetime.LoadZone("America/New_York")
month, _ := datetime.YearMonth(2027, datetime.January, ny)
for range 12 {
    next, _ := month.AddMonths(1)
    lo, _ := month.EdgeKey()
    hi, _ := next.EdgeKey()
    db.Exec(`INSERT INTO buckets (lo, hi, label) VALUES ($1, $2, $3)`, lo, hi, month.String())
    month = next
}
```

```sql
SELECT b.label, count(e.id)
FROM buckets b LEFT JOIN events e ON e.start_key >= b.lo AND e.start_key < b.hi
GROUP BY b.lo, b.label
ORDER BY b.lo;
```

The bounds must be edge keys, not the keys of the values that begin each period.
`Compare` puts a coarser value before a finer one that begins at the same
instant, so a bound taken from `2027-12-01T00:00:00.0` would leave `2027-12` in
November, and one taken from `2028-01` would leave `2028` in December. An edge
sorts below every value that begins at its instant, and no value's key equals
one.

Each value lands in the period its interval begins in, on the timeline, which is
where `Compare` places it. December in Sydney begins on November 30 in New York,
so it counts toward New York's November. A value coarser than the period counts
once, in the period it begins in: in a monthly view, `2028` counts toward
January. To leave such values out, filter them on the JSON, where an unknown
component is an absent key. A value with no year or no zone has no place on the
timeline, and lands in no period. Daylight saving costs nothing: an edge is the
instant its period begins, even where the clocks skip that midnight.

**`Range` has no database form of its own.** The database form exists to carry
`Compare` into SQL, and `Range` has no `Compare` to carry: which end orders a span
is the caller's choice, as above. A key for a whole span would have to make that
choice once, for every query the table will ever see, and could serve a filter on
only one of the two ends. A span written whole as its JSON, with no key beside
it, would be worse: it reads back, but `ORDER BY` on it sorts JSON text, which
means nothing.

So store a span as its two ends, each a value and a key, and let each query pick
its end:

```sql
CREATE TABLE bookings (
    id         bigint PRIMARY KEY,
    start      jsonb  NOT NULL,   -- r.Start()
    start_key  bytea  NOT NULL,
    ends       jsonb,             -- r.End(); NULL when the span holds a single time
    ends_key   bytea
);

SELECT id FROM bookings ORDER BY start_key, id;                    -- by start
SELECT id FROM bookings WHERE ends_key <= $1 ORDER BY ends_key, id; -- ended by $1, by end
```

Write a missing end as NULL, through `sql.Null[DateTime]` and
`sql.Null[SortKey]`, and not as `Unknown()`. A span's zero end means it has no
end, which is why its JSON omits `end`. But `Unknown()` is an ordinary value to
`Compare`, and its key sorts before every other, so `ends_key < $1` would select
every span that has no end. NULL satisfies no comparison, so those spans drop out
of every filter on the end. Reading back, `NewRange(start, ends.V)` rebuilds the
span: a NULL leaves `ends.V` zero, which is what `NewRange` takes for no end.

With GORM, `gormkey.Update` keeps both pairs, NULL included:

```go
type Booking struct {
    ID       int
    Start    datetime.DateTime           `gorm:"not null"`
    StartKey datetime.SortKey            `gorm:"not null;index"`
    Ends     sql.Null[datetime.DateTime] `gorm:"type:text"`
    EndsKey  sql.Null[datetime.SortKey]  `gorm:"index"`
}

func (b *Booking) BeforeCreate(*gorm.DB) error {
    b.StartKey = b.Start.SortKey()
    b.EndsKey = sql.Null[datetime.SortKey]{V: b.Ends.V.SortKey(), Valid: b.Ends.Valid}
    return nil
}

func (b *Booking) BeforeUpdate(tx *gorm.DB) error {
    if err := gormkey.Update(tx.Statement, "Start", "StartKey"); err != nil {
        return err
    }
    return gormkey.Update(tx.Statement, "Ends", "EndsKey")
}
```

**A span can also be one column**: a type of your own that holds the `Range`,
stored whole through `Value` and `Scan` methods that write its JSON, beside a key
column for each end you query by. The choice of end is then the type's, made in a
method, and `gormkey.UpdateFunc` calls that method to keep the key in step:

```go
type Slot struct{ span datetime.Range }   // with Value and Scan

func (s Slot) StartKey() datetime.SortKey { return s.span.Start().SortKey() }

func (sh *Shift) BeforeCreate(*gorm.DB) error {
    sh.StartKey = sh.Slot.StartKey()
    return nil
}

func (sh *Shift) BeforeUpdate(tx *gorm.DB) error {
    return gormkey.UpdateFunc(tx.Statement, "Slot", "StartKey", Slot.StartKey)
}
```

A key for the other end is a second column and a second call. Its method returns
nil for a span with no end, which writes NULL, into a `sql.Null[SortKey]`. Give
the type its own `Value` and `Scan` rather than a GORM serializer: GORM hands a
hook the serializer in place of the value it holds, so `UpdateFunc` refuses such
a field.

## Excel

`ToExcel` returns a 1900-system serial number, phantom 29 February 1900 and all,
for values complete enough to have one.

## Further reading

- **`grammar.peg`** — the text format, normatively. Read this to implement it
  elsewhere.
- **`DESIGN-NOTES.md`** — why the design is what it is, and which simplifications
  are wrong. Read it before changing the DST resolver, the zone boundary rule, or
  the range grammar.
- **`corpus_test.go`** — every shape the parser accepts, with the canonical form
  each one yields, and the boundary of what it refuses.

## License

BSD 2-Clause.
