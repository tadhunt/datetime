# Design notes

Rationale that outlived the decision but does not fit in a doc comment. Doc
comments say what the code does; this file says why it does it that way, and
which alternatives were rejected.

Read it before "simplifying" anything it describes. Most entries exist because
the obvious simplification is wrong in a way that is invisible in ordinary
testing.

---

## Resolving a wall clock to an instant

`DateTime` stores civil fields — year, month, day, hour, minute, second,
nanosecond — plus a zone. Producing an instant from those means finding the
zone's UTC offset at that moment.

### The circularity

Go's API gives you the offset *at an instant*: `Time.Zone()`. But the instant is
what we are trying to compute:

    instant = wall clock - offset

To ask for the offset we need the instant; to compute the instant we need the
offset.

### Why `time.Date` does not solve it

`time.Date(y, m, d, hh, mm, ss, ns, loc)` resolves this internally, and its
documentation says:

> A daylight savings time transition skips or repeats times. […] In such cases,
> the choice of time zone, and therefore the time, is not guaranteed.

Two reasons not to depend on it.

**It is undefined.** Both DST rules this package guarantees — reject a
nonexistent wall time, return the earlier of a repeated one — would become
hostage to an implementation detail of the standard library. A change there
would silently move `Instant()` by an hour, or start accepting times that never
occurred, with nothing here to notice.

**Its normalization aliases.** For `America/Denver` on 2025-03-09, clocks jump
02:00 to 03:00, so 02:30 never occurred. `time.Date` maps it *backward* to
01:30 — the same instant it returns for an input of 01:30. Two distinct wall
times collapse to one value and the original is unrecoverable. That is worse
than a silent adjustment, and it is why the gap is rejected rather than
normalized.

### The algorithm

Never pass a `Location` to `time.Date`. Instead:

1. **Park the digits.** `w := time.Date(fields..., time.UTC)`. UTC has no
   transitions, so this step cannot be ambiguous. `w` is a container, not an
   answer, and need not be a real moment in the target zone.

2. **Collect the zone's offsets near `w`,** using `Time.ZoneBounds()` (Go 1.19+),
   which returns the start and end of the zone interval in effect at an instant.
   Neighbouring intervals are reached directly — `start.Add(-1).In(z).Zone()`
   and `end.In(z).Zone()` — with no sampling and no search. Walk outward until
   the intervals span `[w-26h, w+26h]` (see below).

   `ZoneBounds` returns a zero `Time` for a boundary that does not exist: a zone
   that began at the beginning of time, or runs forever. Treat that as "no
   further interval", not as an instant — a zero `time.Time` is year 1.

3. **Deduplicate the offsets.** Neighbouring intervals frequently share one —
   Denver is -7 both before and after a summer of -6 — and a duplicate produces
   a duplicate survivor, which corrupts the count in step 5. Deduplicating
   offsets and deduplicating instants are equivalent, since `c = w - o` is
   injective in `o`.

4. **Verify each candidate.** For each distinct offset `o`, form `c = w - o`,
   render it back with `c.In(z)`, and keep it if every field matches the input.
   This check is exact and needs no knowledge of transitions.

5. **Count the survivors.** The count *is* the classification:

   | survivors | meaning | behaviour |
   |---|---|---|
   | 0 | the wall time does not exist | gap; constructors and `Parse` reject it |
   | 1 | ordinary | that instant |
   | 2 or more | the wall time occurs repeatedly | fold; `Instant` returns the earliest |

   "2 or more" rather than "2" costs nothing and avoids depending on an exact
   count that two nearby transitions could break.

6. **Sort the survivors.** "Earliest" must be computed, not taken from iteration
   order. The natural way to hold distinct offsets is a map, and Go randomises
   map iteration, so an unsorted implementation returns either fold instant at
   random — failing a test occasionally rather than reliably.

### Why the window is ±26h

This bound is **structural, not measured.** The answer is `c = w - o`, so it lies
within the largest UTC offset any civil zone uses. Those run from -12 to +14,
and cannot go much further: a zone more than a day from UTC would mean a
country's calendar is a full day out, at which point it would change the date
instead. 26 hours covers that with margin, and the margin removes any need to
reason about pre-standardization Local Mean Time entries, which sit slightly
outside the modern range.

Because the bound follows from how civil timekeeping works rather than from the
contents of any particular tzdata release, it holds for whatever tzdata a
consumer ships.

### Why not a self-terminating walk

The walk could avoid a constant entirely. Express each interval in *wall* time:
for `[s, e)` with offset `o`, the candidate lands inside it exactly when
`s + o <= w < e + o`, so `[s+o, e+o)` is the interval's wall-clock span and the
test is "does `w` fall in it?" Walking outward, those spans advance, so you stop
once one begins after `w`.

It was rejected because the spans are not *strictly* monotonic — at a fall-back
the next interval's wall span begins before the previous one ended, which is
precisely the fold — so the stop condition must continue one interval past the
first miss in each direction. That trades a constant justified in one sentence
for a stop rule justified in a paragraph. If the constant ever becomes
objectionable, this formulation is exact and is the replacement.

### Cost

At most two intervals per direction. Requiring a third would mean an interval
fitting entirely inside a 26-hour window; sweeping all 585 zones in the system
tzdata over 1700-2100 (42,689 intervals), the shortest is 166 hours —
`America/Cambridge_Bay`, Nunavut's one-week DST experiment beginning
2000-10-29 — followed by several at 167 hours in the Brazilian and Palestinian
zones. Nothing comes within 6x of the bound.

That measurement bounds *cost*, not correctness. A tzdata release with a
10-hour interval would make the loop iterate three times and still return the
right answer.

### Test cases that matter

Ordinary DST cases in `America/Denver` are not sufficient.

- **`America/Denver`, 1883-11-18** — the day US railroads adopted standard time.
  Denver left Local Mean Time (UTC-06:59:56) for Mountain Standard (UTC-07:00),
  so noon occurred twice, **four seconds apart**: `18:59:56Z` and `19:00:00Z`.
  A fold with no DST involved and a sub-minute offset difference. An
  implementation assuming whole-hour or whole-minute transitions passes every
  modern case and fails this one.
- **`Australia/Lord_Howe`** — a 30-minute DST shift.
- **`Australia/Sydney`** — southern hemisphere, so its fold is in April and its
  gap in October. Catches anything with a northern-hemisphere assumption baked
  in.
- **`America/Phoenix`, `UTC`** — no transitions at all, so the walk must
  terminate on the `IsZero()` boundary rather than running away.
- Assert the survivor **count**, not just the chosen instant. A resolver that
  forgets to deduplicate returns three survivors for a fold while still picking
  the right answer, so every outcome-only test passes.
- Assert the fold choice as a specific UTC instant, not "somewhere in that
  hour". Which of the two it is, is the whole point.

---

## Why impossible values are refused rather than normalized

`time.Date` normalizes fields outside their usual range. Its own documentation
gives October 32 as November 1, so February 30 is 2 March in a common year and
1 March in a leap year, and neither returns an error.

That is the same species of decision as the DST normalization above, and it is
rejected for the same reason plus one more.

The shared reason is silence. A bad field from an upstream system becomes a real,
plausible date, indistinguishable downstream from one somebody meant, and the day
it lands on varies with the year. Nothing later can recover the original or even
know there was one.

The additional reason is that normalization stops being a function once a
component can be unknown. `February 29` with no year has no normalized form:
March 1 if a common year is assumed, itself if a leap year is, and nothing in the
value chooses. `time.Date` avoids the question only because a `time.Time` always
knows its year.

So the rule is to reject what is impossible *given what is known*, which is why
`daysInMonth` answers 29 for February with an unknown year — 29 is possible in
some year, 30 in none. February 30 is refused whatever the year; February 29 with
no year is accepted, and is checked again if a year is later supplied through
`With`.

That rule governs what a caller **asserts**. Arithmetic reaches the same states by
a different route and is treated differently; see below.

## Where arithmetic parts company with construction

`AddMonths(1)` on January 31 is a request for "next month". It is not a claim that
February 31 exists. `AddDays(1)` onto 02:30 the day before a spring-forward is not
a claim about a wall time that never occurred. In both cases the caller supplied
something valid and the calendar or the zone refused to carry it, which is not the
same event as an upstream system handing over a date nobody meant.

Refusing them would also be unusable. Month-end arithmetic is most of what pay
periods and billing cycles do, and a transition arrives twice a year in most
zones; a library that errors on both forces a check at every call site, and the
check is hard to write because nothing here exports a "is this wall time real"
primitive.

So the line is: **refuse what the caller asserts and the calendar or the zone
denies; resolve by a defined rule what arithmetic reaches.** `Wall` still refuses
02:30 on a spring-forward day. `AddDays` moves it.

Two rules follow, and neither is invented here.

**A day past the end of the target month clamps to the last day of it.** January
31 plus one month is February 28, or 29 in a leap year.

**A wall time the clocks skipped resolves with the offset in force before the
transition**, which lands the value later by the length of the gap: 02:30 in
America/Denver on 2025-03-09 becomes 03:30.

The second is not a new policy. `Instant` already resolves a *fold* by returning
the earlier of the two occurrences — the one still on the pre-transition offset —
and says the opposite transition "needs no rule here, because a wall time that
never occurred cannot be constructed." Arithmetic is exactly what falsifies that
condition, so the rule it deferred came due. Stated once for both: read a wall
time the zone disturbs with the offset in force before the transition. At a fold
that picks the earlier occurrence; at a gap it lands past the end of it.

`intervalStart` already walks the candidate offsets and keeps the earliest whose
local rendering is not before the wall time asked for. Inside a gap only the
pre-transition reading survives that test, so `Compare`'s question and this one
have a single answer and there is one walk, not two.

### The convergent design

None of this is idiosyncratic. Every mainstream civil-date library resolves rather
than refuses, and resolves the same way:

| library | Jan 31 + 1 month | skipped wall time | repeated wall time |
|---|---|---|---|
| this library | Feb 28 | later by the gap | earlier |
| `java.time` | Feb 28 | later by the gap | earlier |
| JS `Temporal` (defaults) | Feb 28 | later by the gap | earlier |
| .NET `DateTime.AddMonths` | Feb 28 | — | — |
| Joda-Time | Feb 28 | later by the gap | earlier |
| `dateutil.relativedelta`, Rails, Rust `chrono` | Feb 28 | — | — |
| Go `time.AddDate` | **Mar 3** | not guaranteed | not guaranteed |
| PHP `strtotime` | **Mar 3** | — | — |

`java.time`'s javadoc describes the clamp as this library implements it: add to
the month field, check whether the result is invalid, adjust the day to the last
valid day. Its `ZonedDateTime.ofLocal` adjusts a gap "to be later by the length of
the gap" and takes the earlier offset at an overlap. `Temporal` calls its default
disambiguation mode `compatible` precisely because it matches `java.time`.

Go is the outlier, and its own documentation gives the example: "adding one month
to October 31 yields December 1, the normalized form of November 31" — November
skipped entirely. That is coherent for `time.Time`, which is an instant with
normalizable fields, and it is the wrong model for a civil date. It is also not a
function on the values here: normalizing February 31 means adding three days to
February 28 or two to February 29, and `XXXX-01-31` does not know which. Clamping
stays total on the same input.

On the zone side Go is not wrong, only undefined: `time.Date` says of a skipped or
repeated wall time that "it does not guarantee which" of the two zones the result
lands in. This library guarantees it, and the guarantee is the behaviour Go
already exhibits.

### Why there is no multi-field Add

`AddDate(years, months, days)` invites one call where this package requires three,
so its absence needs a reason. The reason is that multi-field arithmetic is not
commutative, and no order is more correct than the other:

```
2026-01-10 .AddDays(25).AddMonths(1)  →  2026-02-04  →  2026-03-04
2026-01-10 .AddMonths(1).AddDays(25)  →  2026-02-10  →  2026-03-07
```

Both succeed; they are three days apart, because the months they cross have
different lengths. A single call would have to pick one order and document it,
leaving every caller to remember which. Separate operations put the order at the
call site, where it is visible in the code rather than in a doc comment.

Note that Go's `AddDate` does not escape this either: it adds all three fields and
normalizes once, so January 31 plus one month twice is April 3 while plus two
months at once is March 31. Clamping is non-associative in the same way — March 28
against March 31 — which is a property of calendars, not of a choice made here.

### Where the operations change footing

The `Add` family is not all one thing. **Days and up move the calendar; hours and
down move through time.** One day after noon is noon; two hours after 01:30 on a
spring-forward day in America/Denver is 04:30, the clock having moved three while
two hours passed.

The line falls where a unit stops being a fixed quantity of time. An hour is one.
A day is not — it is 23 or 25 hours at a transition — so "one day later" can only
mean a calendar position, while "one hour later" can only mean an hour of time.
Reading it the other way produces the absurdity that `AddHours(24)` adds 23 hours,
which is what a uniformly civil `Add` family did here before this was noticed.

It is the same line `Range` draws between its calendar accessors and `Elapsed`,
and having the two halves of the package disagree about where the boundary sits
was the argument that settled it.

`java.time` puts it in the same place and says so in both directions. `plusHours`:
*"This operates on the instant time-line, such that adding one hour will always be
a duration of one hour later… Note that this is a different approach to that used
by days, months and years."* `plusDays` says the converse. Run against OpenJDK 25:

```
2025-03-08T12:00 plusDays(1)   -> 2025-03-09T12:00-06:00   elapsed PT23H
2025-03-08T12:00 plusHours(24) -> 2025-03-09T13:00-06:00   elapsed PT24H
2025-03-09T01:30 plusHours(2)  -> 2025-03-09T04:30-06:00   elapsed PT2H
```

Three consequences worth stating.

**Without a zone the two coincide**, no transition being possible, so the clock
operations take the field path there. That keeps them working on values no instant
can be taken from.

**Partial precision is not disqualifying.** An hour-precision value crossing a
whole-hour transition maps one hour onto one hour: `2025-03-09T01` plus two hours
is `2025-03-09T04`, owing nothing below the hour. Only a transition finer than the
value's precision refuses, by the check `In` already uses for offsets finer than
the clock. What matters is the granularity of the transition against the value,
not whether the clock is complete.

**A fold loses which occurrence it landed on.** The wall time is right — 00:30
plus two hours is 01:30, as `java.time` agrees — but a `DateTime` carries no
offset, so the second occurrence of 01:30 is stored as 01:30 and `Instant` reads
it back as the first. `FromInstant` documents the same lossiness, and it is the
price of storing civil fields rather than an instant.

### What each operation requires

`AddX` requires component X and every coarser component, because that is what a
carry needs in order to have somewhere to land. It bites at both ends of the
value. `AddHours` on a bare `T23:00` would roll past midnight with no day to put
the rollover in. `AddMonths` on `XXXX-01-31` would roll past December with no year
to carry into — so a value can carry both components the operation names and still
be refused, which is the half of the rule that surprises.

That closes a loop with the section above. Arithmetic never meets an unknown-year
February: the year is required before a month can move, so the clamp always knows
whether February has 28 days or 29. `daysInMonth`'s answer of 29 for an unknown
year belongs to construction alone, where the question is whether a value can be
disproved rather than which day to land on.

A zone is never required: the fields are computed without it, and it is consulted
only to resolve the result, which is why the same arithmetic on the same fields
can differ between a zoned value and an unzoned one.

The one error the resolution rule can still produce is a gap that is not a whole
number of the value's unit — a minute-precision value moved across a gap of
fourteen minutes and forty-four seconds would land on a second it has no field
for. `In` reports the same condition when two zones' offsets differ more finely
than the clock, and the message is the same. Historical LMT transitions supply
real examples, so this is reachable rather than theoretical.

## Measuring a span, and the two things "how long" can mean

A `Range` can be asked how far apart its ends are, and the answers divide on a
line that is not arbitrary: **a month is not a quantity of time.** Thirty days is
one month or it is not, depending which month, and no count of nanoseconds knows
which. Years and months therefore have to be counted against a calendar, and
cannot be carried by a `Duration` at all.

Days sit on the calendar side too. A day is not a fixed quantity of time either —
a spring-forward day is 23 hours long and its clock never shows 02:00 at all —
but day boundaries are calendar facts, and days are what pay periods and billing
cycles are made of. Hours and everything below go to `Duration`, which reports
them exactly and with the remainder a whole count would discard.

Leap seconds never enter any of this, because the type cannot hold one: `validate`
caps seconds at 59, Go's `time` does not model them, and `Elapsed` goes through
POSIX seconds, which elide them by construction.

That leaves two questions on the calendar and one off it, and no answer
substitutes for another:

```
2026-01-01 .. 2026-02-15    Days()  = 45          how many whole days
                            Parts() = "1mo 14d"   how it is composed
```

`Days` and `Parts().Days` are different numbers whenever the span passes a month,
because January's 31 days were spent buying the month and cannot appear in both.
There are tests asserting they *disagree*, so that a later simplification of one
into the other fails.

### Why zones are resolved before anything is subtracted

The ends are put on one calendar first, converting the end into the start's zone.
Without that, one instant written two ways would have a length:

```
2026-01-01T10:00 US/Mountain .. 2026-01-02T04:00 Australia/Sydney
```

is the same moment twice, and comparing wall fields answers eighteen hours. It
would also disagree with `Compare`, which places values chronologically rather
than by wall clock, so the same two values would sort in an order the length
contradicts.

Which zone the pair normalizes into is a real choice and it is the start's. It
matters only near a transition, where converting into the end's zone instead could
differ by the length of that transition.

This is the only thing zones do to the counting. Once both ends are on one
calendar, the calendar accessors count positions and `Elapsed` counts time, which
is why they part company across a transition:

```
noon .. noon, America/Denver
Days()    = 1          either way
Elapsed() = 23h0m0s    across the March transition
          = 25h0m0s    across the November one
```

A pay period wants the first: a fortnight has to stay a fortnight and keep landing
on the same weekday, which is also why `AddDays` is calendar arithmetic. Hours
worked on a timesheet want the second. Neither is a correction of the other.

A conversion needs a time of day, so two bare dates in different zones have no
length. That is `In`'s rule and the reason `InAt` exists: which moment of a day
stands for it decides what date it is elsewhere, and nothing in a bare date says.

### Why both ends must be known to the same precision

```
2026-01-01T23:00 .. 2026-01-05
```

is three whole days or four. The end denotes a whole day, and which of the two it
is depends on a component it does not carry. Reading it as midnight would answer
by inventing one, which is what `Instant` and `In` refuse to do a few pages up.

The requirement is relational rather than fixed by the accessor. Both ends carry a
day, which is everything a count of days would seem to want; it is the *other*
end reaching to the minute that makes the day insufficient. So the error names
both values and their precisions rather than naming a missing component:

```
datetime: cannot measure from start 2026-01-01T23:00 America/Denver with minute
precision to end 2026-01-05 America/Denver with day precision
```

Equal precision is always enough, and is the ordinary case: two dates are two
positions on one grid and the distance between them is a single number. Coarser
than the unit asked for is already refused by the requirement rule — two months
cannot answer in days.

One case has no precision to name. Two values that reach equally far down and
still carry different components can only arise from a gap, since components
running unbroken from the year always leave one value a strict subset of the
other. There the error reports the gap, which is the component unset while
something finer is known — the month in `2026-XX-15T10`, not its absent minute,
that being only where the value stops.

The caller says which reading they meant by narrowing, which needs no new API:

```go
NewRange(start.Only(FieldsDate|FieldZone), end).Days()
```

### Why there is a Duration type

`time.Duration` cannot hold what this package can express. It is an int64 of
nanoseconds and so reaches about 292 years, against a calendar of ten thousand:
the widest span here is some 3.15e20 nanoseconds, about thirty-four times what
fits.

Its accessors are the second reason. `Hours`, `Minutes` and `Seconds` return
`float64`, which carries 53 bits of mantissa and so stops being exact to the
nanosecond after about 104 days — silently, which is the objection rather than the
imprecision itself. So the accessors here return a whole count and the remainder
in nanoseconds, which is exact at every magnitude and leaves the caller to decide
where any rounding happens.

The differing shape earns its keep twice: a call written against `time.Duration`
does not compile against this one, so nothing ports across quietly and returns 1
where it used to return 1.5.

`Nanoseconds` is the single accessor returning a `big.Int`, and the only one that
needs to — milliseconds and microseconds still fit an int64 across the whole
range. Erroring there instead would refuse a question the package can answer
exactly, and how to bound the result is the caller's to decide.

`String` stops at hours, as `time.Duration` does, and that is not an omission: a
day is not a fixed quantity of time. A calendar year prints as `8760h0m0s` from a
`Duration` and as `1y` from `RangeParts`, and each is written in the vocabulary of
what it is.

## Ordering two clocks when components are unknown

The midnight roll moves a range's end to the following day when the end is
earlier than the start. Deciding "earlier" looked like arithmetic:

```go
func clockSeconds(d DateTime) int { return d.hh*3600 + d.mm*60 + d.ss }
```

That counts an *unknown* component as zero, which invents an order. For a start
of `T14:XX:45` and an end of `T14:XX:XX.5` it produces 50445 against 50400,
declares the span inverted, and refuses the value. Both minutes are unknown, so
the two cannot be ordered at all — neither is earlier.

`endsBefore` walks the clock coarsest first and stops at the first pair that
differ, so a component finer than the decision need not be known: 23:00 precedes
01:00 whatever the seconds. Where the walk reaches a component either side lacks,
the order is *undetermined* and the caller leaves the span alone.

Treating unset as zero is right whenever the two clocks carry the same components,
which is why the arithmetic looks correct until it is given a pair that do not.

## Why Compare reduces each value to a key

`Compare` does not compare two values against each other. It reduces each one
independently — a placeable value to the instant its interval begins at, an
unplaceable one to a walk of its own fields — and compares the results.

The direct approach is to ask "could `d` have happened before `o`?", which sounds
more honest and cannot be used. A comparator has to be a strict weak ordering or
sorting is undefined, and the overlap relation is not transitive: `2025-10` and
`2025-10-15` overlap, `2025-10-15` and `2025-10-20` overlap, but the first and
third have a definite order. A comparator that reports "equal" for the first two
pairs and "less" for the third is inconsistent, and Go's sort will produce an
arbitrary permutation rather than an error.

Reducing each value to a key alone makes transitivity structural: the comparison
is between two scalars, so it cannot be inconsistent whatever the inputs.

Two consequences fall out of the key being an *interval start* rather than a
midpoint or an end.

The start is the only one that is always computable. An end needs the length of an
unknown month, and a midpoint needs both. The start needs nothing beyond taking
each unset component at its minimum.

And a coarser value sorts before the finer ones inside it — `2025-10` before
`2025-10-01` — which is the order a reader expects and would not get from a
midpoint. Values whose keys tie are then separated by which fields they carry,
coarsest first, so the sequence is total rather than clumped.

Because the key is an interval start, the date a value sorts under is not always
the date it displays: 09:00 on 23 April in `Australia/Sydney` sorts under 22
April, because that is when it happens in UTC. That is the point of the exercise,
not a defect in it.

## Why the grammar has a form nobody writes

`FullRange` matches two whole specifications joined by ` - `. No hand-written
input contains it and no human would type it. It exists because `Range.String()` emits
it, and the contract is that everything `String` emits parses back to a value
equal in every field.

Without it, any range whose ends differ in date or zone — which is *every* range
crossing midnight — has a text form the parser rejects.

Two traps in it:

**The lookahead must not accept a bare clock.** `RangeTail` decides whether a
dash begins a second whole endpoint or is the internal separator of one time
span. Written as "does an `Endpoint` follow", it matches `3:30PM EST`, because a
bare clock plus a zone *is* a valid endpoint — and `2:00PM - 3:30PM EST` then
parses as two independent endpoints, the first with no date and no zone rather
than inheriting them. So the lookahead lists only what no second clock can begin
with: a four-digit year, a month name, a slash date, `TBD`, or the `T` of a
canonical clock.

**Nothing may be inherited between the two ends.** It is tempting to let an end
with no zone borrow the other's. That breaks the contract: `NewRange(zoneless,
zoned)` prints `TBD - 2026-08-29 America/Denver`, and an inherited zone would
come back as a different value than went in.

## Where a zone ends

`ZoneText` hands the parser's remainder to the caller's resolver, so something has
to say where the zone stops. A resolver that answers only "is this a zone?" cannot:
everything trailing a value is swallowed into the name and comes back as a bad
timezone, so a date and a time separated by a tab reports *"timezone not
recognized: 2:00PM-3:30PM EST"* and sends the reader after the wrong thing
entirely.

`ZoneParser` therefore reports how many bytes the zone occupied, and unconsumed
text is an error naming that text.

The extent cannot be decided by the grammar. Zone names come from the caller at
run time, and a grammar others implement in their own language cannot have
terminals that vary at run time — the same rule that keeps the range separators
fixed. This is the one place the grammar defers to the host.

Two rejected ways to find the end:

**A character class** — the longest run of `[A-Za-z0-9/_+-]`. That is a guess at
tzdata's naming convention, which also permits `.`, and the convention governs
*new* names rather than guaranteeing existing ones. `time.LoadLocation` will load
whatever a custom `ZONEINFO` holds, whatever it is called.

**Trying shorter prefixes.** Resolving `UTCx` by falling back to `UTC` and
complaining about a stray `x` is a worse error than saying `UTCx` is not a zone,
and it turns one lookup into a filesystem search.

What remains is whitespace, which assumes nothing about a name's characters and
is not a new assumption in any case: whitespace already separates the zone from
the time before it, so a name containing one could never reach the resolver.

### Two whitespace rules, on purpose

A separator between elements is a literal space or tab, fixed in `grammar.peg`,
so finding the structure needs no Unicode tables in any language. The end of a
zone is the resolver's business, so the host's fuller notion applies. A no-break
space therefore ends a zone but does not separate a date from a time. Collapsing
the two would either put a Unicode table in the grammar or make the format hostile
to text pasted from a word processor.

## Why a zone name is never canonicalized

tzdata records `US/Mountain` as a link to `America/Denver`. They are one zone with
one set of transitions, so canonicalizing the first to the second looks free.
`LoadZone` keeps whatever it was given, and `In` treats the two as different zones
worth converting between.

The name is the value's identity. It is what `Equal` compares, what `String`
writes, what JSON stores, and what comes back out of a database a year later.
Rewriting it means a caller does not get back what they put in.

Worse, it would not be stable. Go exposes no way to ask which name a link points
at — `time.LoadLocation` hands back a `Location` bearing the name you asked for —
so canonicalizing means shipping a link table and keeping it current. tzdata
revises those: names get added, and the direction of a link can change between
releases. A value's stored identity would then depend on which tzdata was
installed the day it was written, and two records meaning the same thing would
stop comparing equal after an upgrade.

Keeping the name verbatim costs one thing: `In` between two spellings of one zone
does real work rather than short-circuiting. It produces the same components and a
differently named zone, which is exactly what was asked for.

## Why == does not compile

The name is the identity, but a `Zone` also carries the `*time.Location` that name
resolved to, because something has to hold it. `==` on a struct compares every
field, so it compares that pointer as well — an operator that claims to answer
"are these the same zone?" and actually answers "are these the same zone, loaded
by the same call?".

`time.LoadLocation` returns a freshly allocated `Location` on every call. The one
exception is `UTC`, which is a package-level variable in `time` and so always the
same pointer. That exception is what makes the bug dangerous rather than merely
present. Tests are written in `UTC`, where `==` agrees with `Equal` on every input
and looks correct. Production data is in real zones, where two values built from
separately loaded zones compare unequal however identical they are. A wrong answer
that only appears outside the test suite is worse than one that appears
everywhere, because nothing catches it on the way in.

`Zone` therefore carries a `[0]func()` field, which is zero-width and makes the
struct non-comparable, so `==` and `!=` are compile errors. `DateTime`, `Range`
and `Parts` inherit the property by holding one, and carry no marker of their own.

That is not only economy. A type with its own marker reports `struct containing
[0]func() cannot be compared`, which names nothing a reader can look up. Inherited,
the compiler walks them down the chain instead: `Range` names `DateTime`,
`DateTime` names `Zone`, and `Zone` is the type whose doc comment explains the
rule and offers `Equal`. A redundant marker would replace that with the least
informative message available.

The field goes first in the struct: a zero-size field in final position makes Go
pad the struct by a word, to keep a pointer to it from pointing past the
allocation.

`Zone` gets the marker too, not just `DateTime`, and that is the part worth
arguing. A `Zone` is small, and comparing two of them is a reasonable thing to
want. But a compile error on `DateTime` teaches callers to compare component by
component, and every component compares correctly with `==` except the one that
comes back from `Zone()`. Stopping at `DateTime` would aim people directly at the
remaining trap, having just told them the type could not be trusted with `==`.

The cost is real and worth stating. Neither type can be a map key, and neither can
any struct holding one, which propagates to callers. The replacement is to key by
`Name()`, which is the identity and therefore what a correct `==` would have
compared anyway. `reflect.DeepEqual` still compiles and, as it happens, still
returns true for identical values, since it follows the pointer and compares the
`Location` contents. Nothing here relies on that.

The alternative was to make `==` correct instead of impossible: drop `loc` from
`Zone`, keep only the name, and resolve the `*time.Location` through a
process-wide cache that `LoadZone` populates. `Zone` would then be one string,
`==` would be exactly name equality, both types would stay comparable and usable
as map keys, and `Equal` would be redundant. It is a clean design and it was
rejected for what it gives up: a compile-time guarantee becomes a runtime lookup
on the path of every `Instant` and every `In`, and the type loses the ability to
hand a caller a `*time.Location` without consulting shared mutable state. The
hazard is worth a compiler error, not a cache.

## Why WithDateOrder has no default

`10/3/2024` is October 3rd in the United States and 10 March nearly everywhere
else. Nothing in the string decides, so `Parse` refuses the slash form until the
caller says which field is the month.

Every available default is wrong somewhere it matters:

**Either fixed order** is silently wrong for most of the world, or for the United
States, depending on which is chosen.

**The host locale** is the same ambient dependency as `time.Local`: the meaning of
stored data would depend on the machine that read it, and would change when that
machine did.

**A heuristic** — if one field exceeds 12 it must be the day — is worse than
either, because it works. It resolves `10/13/2024` correctly and gives no signal
at all on `1/2/2024`, where both readings are valid dates and one of them is
wrong. It converts a loud failure into a quiet one, on exactly the inputs where
the answer cannot be recovered afterwards.

The option gates only the slash form. ISO dates, month-name dates and a bare `TBD`
carry their own order and parse without it.

## Why TBD is not a canonical slot

Any component may be unknown, and there are two spellings: `X`, positional and as
wide as the digits it replaces, and the word `TBD`, which hand-written data uses.
`TBD` fills a slot in the free-form date forms only.

A word has to end at a non-letter, and the canonical clock is introduced by the
letter `T`, so a slot holding `TBD` cannot sit beside a clock: `2026-08-TBDT14:30`
and `2026-08-28TTBD:30` have no reading. Excluding the word from canonical slots
is cheaper than carrying that as an exception in two of them, and leaves the
canonical form with no words in it anywhere — except a bare `TBD` standing alone,
which is a whole value with nothing known and so has no slots to write.

## The year is bounded because its slot is

`validate` rejects a year outside 0–9999. That looks like an arbitrary
restriction and is not.

The canonical form writes a year as exactly four digits, and an unknown year as
exactly four Xs. `fmt`'s `%04d` is a *minimum* width, so year 10000 renders as
`10000-08-28` — and `Year4` matches exactly four digits, so parsing that back
yields year 1000 and then fails on the leftover `0`. A negative year is worse:
`%04d` of −5 is `-005`, which does not parse at all.

Without the check the type holds values `String` cannot write, which breaks the
contract that everything `String` emits parses back to an equal value.

Widening the format is the other repair, and it is the worse one. A variable-width
year destroys the property that every slot is fixed width — the property that lets
the canonical form be read without a lexer — and leaves `XXXX` standing for a year
of unknown *width* as well as unknown value.

## Why JSON is flat fields and not one string

`{"d":"2026-08-28T23:00 America/Denver"}` is half the bytes and legible at rest,
and it would collapse two round-trip properties into one.

The canonical form encodes the field mask *positionally*: recovering which
components are set from `2026-08` means implementing segment-versus-component
elision correctly in every consumer, forever. The mask is the entire point of the
type, so putting it on the wire as presence-of-key means no consumer can get it
wrong — `"day" in obj` cannot drift from rules it does not depend on.

`omitempty` on a pointer omits only nil, so `"second":0` and an absent `second`
stay different facts.

## Why a database needs two columns

A database cannot sort these by anything it computes for itself. Neither wire
form sorts as `Compare` does, as text or unpacked into columns:
`2025-04-23T09:00 Australia/Sydney` precedes `2025-04-23T01:00 America/Denver`,
and only the zone rules say so. So the ordering is computed in Go and stored, as
a key whose bytewise order is `Compare`'s.

**The key cannot share a column with the value.** One column holding the key
followed by the value was the first design, and it sorts correctly. But the value
has to come back out, so that column must tell apart values `Compare` ties:
`2025-10 America/Denver` and `2025-10 America/Boise` begin at the same instant
and carry the same fields. Whatever follows the key orders them, and a bound
written the same way then lands somewhere inside its group of ties rather than at
its edge, so `start >= $1` with the Denver value drops the Boise row though
`Compare` puts it at the bound. `ORDER BY` and keyset pagination survive that,
comparing rows only with rows; a range filter does not, and it fails only at
ties, silently. No choice of what follows the key repairs it. A key alone in its
column ties where `Compare` ties, so every operator against a key is a comparison
by `Compare`.

The cost is that every writer sets both columns, and nothing in SQL can check
that it did: `NOT NULL` catches an insert without a key, not an update of the
value that leaves the old key behind. An ORM's hooks can carry most of it, as
`gormkey` does for GORM, but only for writes that run hooks.

Binding a `DateTime` where a key belongs at least fails loudly. It is written as
JSON text, which lands outside every key: compared bytewise its leading `{` is
above every key's first byte, and SQLite orders all text before all blobs.
Either way the query is wrong for every row, or refused for its types, rather
than wrong at ties.

**Bytes, not text.** A text column compares under its collation, which is not
bytewise in general and changes with the locale and the library version. `bytea`,
`BLOB` and `BINARY` compare bytewise, which is the order the tests check with
`bytes.Compare`.

**Fixed width.** Both kinds of key are 16 bytes, the placeable kind padded, so
the key fits a fixed-width column and no key is a prefix of another.

**`SortKey` is a type, not a `[]byte`.** Only to implement `driver.Valuer`, which
is how a query builder tells a single value from a list. GORM expands a slice
argument into a list wherever its placeholder directly follows a parenthesis,
so that `IN (?)` works, and exempts only Valuers. A `[]byte` cursor in
`(start_key, id) > (?, ?)` therefore becomes sixteen values and the comparison is
refused. Returning `[]byte` would be simpler and would break the one query the
two columns exist for. `TestGORMExpandsAByteSliceCursor`, in `gormkey`, fails
if GORM stops doing this, at which point the type could go.

**JSON in the value column, not the canonical form.** The canonical form would
be half the length. But the column has readers besides `Scan`, whatever else
queries the table and the database's own JSON functions among them, and the case
for flat fields on the wire is a case about readers: the mask as presence of a
key is a thing no reader can get wrong.

**The key is derived data.** A key is a function of the value and of the tzdata
its writer had. Zone rules change, mostly for the future: a country drops
daylight saving, and every stored value in that zone dated after the change now
sorts an hour from where `Compare` puts it. Its value is still right and still
reads back, since nothing reads a key back. The repair for a stale key is to
compute it again from the value beside it.

**`Compare` is not implemented by the key.** It could be: `bytes.Compare` of two
keys is `Compare`, and the two would then agree by construction. They would also
change together, silently, under keys stored in the old order. As two
implementations held equal by a test, a change to `Compare`'s order fails
`TestSortKeyIsCompare` until the key is changed to match, and a change to the key
fails `TestSortKeyLayout`. Either failure is the reminder that stored keys need
rewriting.

**`gormkey` is a module of its own.** Keeping the key in step through GORM's
hooks means deciding, as GORM does, which columns each form of update writes,
and that is too easy to get wrong to leave to every user to copy. So it is a
package. But a package importing GORM inside this module would put GORM in this
module's requirements, where every consumer's module graph meets it, pinned
version and all, whether they use GORM or not. A nested module keeps this one's
requirements empty. It had to be settled before the first release of `gormkey`:
once the import path is public, moving the package breaks everyone importing it.

## Why a period's edge is not a value's key

Grouping rows by month means bounding each month by keys, and the obvious bound
is the key of the month's first moment, or of the month itself. Either misplaces
rows. `Compare` breaks a tie between values that begin at the same instant by
the fields they carry, coarser first, so a bound that is a value's key sits
above every coarser value beginning at its instant. Bounded by the key of
`2027-12-01T00:00:00.0`, December loses `2027-12` to November. Bounded by the key
of `2028-01`, January loses `2028` to December, and `2028T05 UTC`, which begins at
the same instant as New York's January.

Taking the coarsest value that begins at the edge does not escape it, because
there is not always one coarse enough. A placed value always has a year, and the
coarsest key at an instant belongs to the value with a year and a zone and
nothing else, which begins only where some zone's year does. The bound has to be
a key no value has: the instant, with no fields at all. `EdgeKey` is that key,
which sorts below every value at its instant and above everything earlier.

What it buckets by is where a value begins on the timeline, which is where
`Compare` puts it. December in Sydney is in New York's November, as it sorts
before New York's December, and a year in a monthly view counts once, in its
January. Extracting a date in SQL instead would bucket by where the value was
written, or, taken from an instant, by the UTC calendar, and neither is a
period anyone asked for.
