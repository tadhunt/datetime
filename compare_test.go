package datetime

import (
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"
)

func mustNew(t *testing.T, p Parts) DateTime {
	t.Helper()
	d, err := New(p)
	if err != nil {
		t.Fatalf("New(%+v): %v", p, err)
	}
	return d
}

func TestCompare(t *testing.T) {
	den := mustZone(t, "America/Denver")
	syd := mustZone(t, "Australia/Sydney")

	tests := []struct {
		name string
		a, b Parts
		want int
	}{
		{
			// The case raw civil-field comparison gets backwards: Sydney 23:00
			// is 13:00Z, Denver 10:00 is 16:00Z.
			name: "chronological across zones, not wall clock",
			a:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Hour: ptr(23), Minute: ptr(0), Zone: syd},
			b:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Hour: ptr(10), Minute: ptr(0), Zone: den},
			want: -1,
		},
		{
			// A Sydney day begins before the previous evening in Denver.
			name: "a later local date can start earlier",
			a:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(24), Zone: syd},
			b:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Hour: ptr(20), Minute: ptr(0), Zone: den},
			want: -1,
		},
		{
			name: "unplaceable sorts first whatever the year",
			a:    Parts{Year: ptr(2030), Month: ptr(1), Day: ptr(1)}, // no zone
			b:    Parts{Year: ptr(1990), Month: ptr(1), Day: ptr(1), Zone: den},
			want: -1,
		},
		{
			name: "nothing known sorts before everything",
			a:    Parts{},
			b:    Parts{Year: ptr(1990), Zone: den},
			want: -1,
		},
		{
			name: "ordinary chronology in one zone",
			a:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Zone: den},
			b:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(24), Zone: den},
			want: -1,
		},
		{
			name: "equal values compare equal",
			a:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Zone: den},
			b:    Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Zone: den},
			want: 0,
		},
		{
			// Neither is placeable, so this is a raw field walk: an unset
			// component sorts before a set one.
			name: "unset field sorts first among unplaceable values",
			a:    Parts{Month: ptr(10)},
			b:    Parts{Month: ptr(10), Day: ptr(1)},
			want: -1,
		},
		{
			name: "unplaceable field walk continues past both-unset",
			a:    Parts{Month: ptr(10), Hour: ptr(9)},
			b:    Parts{Month: ptr(10), Hour: ptr(15)},
			want: -1,
		},
		{
			// Yearless, everything else equal, so the zone decides: a larger
			// offset puts the same wall clock earlier.
			name: "yearless values order by offset, larger first",
			a:    Parts{Hour: ptr(15), Zone: syd},
			b:    Parts{Hour: ptr(15), Zone: den},
			want: -1,
		},
		{
			name: "a value with no zone sorts before one with, among unplaceable",
			a:    Parts{Hour: ptr(15)},
			b:    Parts{Hour: ptr(15), Zone: den},
			want: -1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, b := mustNew(t, tc.a), mustNew(t, tc.b)
			if got := a.Compare(b); got != tc.want {
				t.Errorf("a.Compare(b) = %d, want %d\n  a = %s\n  b = %s", got, tc.want, a, b)
			}
			// Antisymmetry, on every pair.
			if got, want := b.Compare(a), -tc.want; got != want {
				t.Errorf("b.Compare(a) = %d, want %d (antisymmetry)", got, want)
			}
		})
	}
}

// TestCompareCoarseBeforeFine covers values that begin at the same instant. An
// implementation keyed on the instant alone returns them all as equal, which a
// stable sort then hides behind input order.
func TestCompareCoarseBeforeFine(t *testing.T) {
	den := mustZone(t, "America/Denver")

	ladder := []DateTime{
		mustNew(t, Parts{Year: ptr(2025), Month: ptr(10), Zone: den}),
		mustNew(t, Parts{Year: ptr(2025), Month: ptr(10), Day: ptr(1), Zone: den}),
		mustNew(t, Parts{Year: ptr(2025), Month: ptr(10), Day: ptr(1), Hour: ptr(0), Minute: ptr(0), Zone: den}),
		mustNew(t, Parts{
			Year: ptr(2025), Month: ptr(10), Day: ptr(1),
			Hour: ptr(0), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0), Zone: den,
		}),
	}

	// They all begin at the same instant; only specificity separates them.
	first := ladder[0].intervalStart()
	for i, d := range ladder {
		if got := d.intervalStart(); !got.Equal(first) {
			t.Fatalf("ladder[%d] starts at %s, want %s", i, got, first)
		}
	}
	for i := 0; i+1 < len(ladder); i++ {
		if got := ladder[i].Compare(ladder[i+1]); got != -1 {
			t.Errorf("ladder[%d].Compare(ladder[%d]) = %d, want -1\n  %s vs %s",
				i, i+1, got, ladder[i], ladder[i+1])
		}
	}
}

// TestCompareWhichFieldsNotHowMany is the case a popcount tiebreak gets wrong
// while passing everything else: equal starts, equal numbers of set fields, but
// one spans a month and the other a second.
func TestCompareWhichFieldsNotHowMany(t *testing.T) {
	den := mustZone(t, "America/Denver")

	// 2025-10-01 00:00:00 with an unknown nanosecond: seven fields.
	fine := mustNew(t, Parts{
		Year: ptr(2025), Month: ptr(10), Day: ptr(1),
		Hour: ptr(0), Minute: ptr(0), Second: ptr(0), Zone: den,
	})
	// 2025-10, day unknown, 00:00:00.0: also seven fields, but a month wide.
	coarse := mustNew(t, Parts{
		Year: ptr(2025), Month: ptr(10),
		Hour: ptr(0), Minute: ptr(0), Second: ptr(0), Nsec: ptr(0), Zone: den,
	})

	if a, b := fine.Fields().String(), coarse.Fields().String(); a == b {
		t.Fatalf("test is not exercising the case: both masks are %s", a)
	}
	if !fine.intervalStart().Equal(coarse.intervalStart()) {
		t.Fatalf("the two values must begin at the same instant for this test to bite")
	}
	if got := coarse.Compare(fine); got != -1 {
		t.Errorf("coarse.Compare(fine) = %d, want -1 (the month-wide value sorts first)", got)
	}
}

// TestCompareIsStrictWeakOrdering is the property the whole design exists to
// guarantee, and the one an "instants when both have them" implementation
// silently violates. sort.Slice with an intransitive comparator produces
// arbitrary output rather than an error, so this cannot be caught by inspection.
// TestCompareSpecificityIsAntisymmetric covers both directions of the tie-break
// between two values neither of which can be placed on a timeline. Testing one
// direction leaves the other free to return the same sign, which would make the
// ordering inconsistent rather than merely wrong.
func TestCompareSpecificityIsAntisymmetric(t *testing.T) {
	coarse, err := New(Parts{Month: ptr(8)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fine, err := New(Parts{Month: ptr(8), Day: ptr(28)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if got := coarse.Compare(fine); got >= 0 {
		t.Errorf("coarse.Compare(fine) = %d, want negative: what knows less sorts first", got)
	}
	if got := fine.Compare(coarse); got <= 0 {
		t.Errorf("fine.Compare(coarse) = %d, want positive", got)
	}

	// The same rule breaks the tie between two values that can be placed and land
	// on the same instant: a date and that date's midnight begin together, so only
	// what each carries can separate them.
	t.Run("placed values that begin together", func(t *testing.T) {
		den := mustZone(t, "America/Denver")

		date, err := Day(2026, August, 28, den)
		if err != nil {
			t.Fatalf("Day: %v", err)
		}
		midnight, err := New(Parts{
			Year: ptr(2026), Month: ptr(8), Day: ptr(28), Hour: ptr(0), Zone: den,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if got := date.Compare(midnight); got >= 0 {
			t.Errorf("date.Compare(midnight) = %d, want negative", got)
		}
		if got := midnight.Compare(date); got <= 0 {
			t.Errorf("midnight.Compare(date) = %d, want positive", got)
		}
	})
}

func TestCompareIsStrictWeakOrdering(t *testing.T) {
	zones := []Zone{
		mustZone(t, "America/Denver"),
		mustZone(t, "Australia/Sydney"),
		mustZone(t, "Asia/Kathmandu"),
		mustZone(t, "UTC"),
		{}, // unknown zone: makes the value unplaceable
	}

	rng := rand.New(rand.NewSource(20260817))
	var vals []DateTime
	for len(vals) < 400 {
		var p Parts
		mask := Fields(rng.Intn(int(FieldsAll) + 1))
		if mask&FieldYear != 0 {
			p.Year = ptr(2024 + rng.Intn(3))
		}
		if mask&FieldMonth != 0 {
			p.Month = ptr(1 + rng.Intn(12))
		}
		if mask&FieldDay != 0 {
			p.Day = ptr(1 + rng.Intn(28))
		}
		if mask&FieldHour != 0 {
			p.Hour = ptr(rng.Intn(24))
		}
		if mask&FieldMinute != 0 {
			p.Minute = ptr(rng.Intn(60))
		}
		if mask&FieldSecond != 0 {
			p.Second = ptr(rng.Intn(60))
		}
		if mask&FieldNanosecond != 0 {
			p.Nsec = ptr(rng.Intn(1000000000))
		}
		if mask&FieldZone != 0 {
			p.Zone = zones[rng.Intn(len(zones))]
		}
		d, err := New(p)
		if err != nil {
			continue // a nonexistent wall time; try another
		}
		vals = append(vals, d)
	}

	// Antisymmetry.
	for i := range vals {
		for j := range vals {
			ij, ji := vals[i].Compare(vals[j]), vals[j].Compare(vals[i])
			if ij != -ji {
				t.Fatalf("antisymmetry violated:\n  a = %s\n  b = %s\n  a.Compare(b) = %d, b.Compare(a) = %d",
					vals[i], vals[j], ij, ji)
			}
		}
	}

	// Transitivity of the strict relation, over a sample of triples. All
	// 400^3 triples is 64M comparisons; a seeded sample covers the shapes
	// without the wall-clock cost.
	for n := 0; n < 200000; n++ {
		a, b, c := vals[rng.Intn(len(vals))], vals[rng.Intn(len(vals))], vals[rng.Intn(len(vals))]
		if a.Compare(b) < 0 && b.Compare(c) < 0 && !(a.Compare(c) < 0) {
			t.Fatalf("transitivity violated:\n  a = %s\n  b = %s\n  c = %s\n"+
				"  a<b = %d, b<c = %d, a<c = %d",
				a, b, c, a.Compare(b), b.Compare(c), a.Compare(c))
		}
		// Equivalence must be transitive too, or sort output depends on order.
		if a.Compare(b) == 0 && b.Compare(c) == 0 && a.Compare(c) != 0 {
			t.Fatalf("equivalence not transitive:\n  a = %s\n  b = %s\n  c = %s", a, b, c)
		}
	}

	// And it must actually be usable as a sort predicate.
	sorted := make([]DateTime, len(vals))
	copy(sorted, vals)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Compare(sorted[j]) < 0 })
	for i := 0; i+1 < len(sorted); i++ {
		if sorted[i].Compare(sorted[i+1]) > 0 {
			t.Fatalf("sorted output is out of order at %d:\n  %s\n  %s",
				i, sorted[i], sorted[i+1])
		}
	}
}

// TestCompareUnplaceableSortFirstAsAGroup checks the partition rather than
// individual pairs: every value lacking a year or a zone precedes every value
// that has both.
func TestCompareUnplaceableSortFirstAsAGroup(t *testing.T) {
	den := mustZone(t, "America/Denver")

	unplaceable := []DateTime{
		mustNew(t, Parts{}),
		mustNew(t, Parts{Year: ptr(2030), Month: ptr(1), Day: ptr(1)}), // no zone
		mustNew(t, Parts{Hour: ptr(12), Zone: den}),                    // no year
		mustNew(t, Parts{Month: ptr(6), Day: ptr(15)}),
	}
	placeable := []DateTime{
		mustNew(t, Parts{Year: ptr(1900), Zone: den}),
		mustNew(t, Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Zone: den}),
	}

	for _, u := range unplaceable {
		for _, p := range placeable {
			if got := u.Compare(p); got != -1 {
				t.Errorf("unplaceable %s did not sort before placeable %s (got %d)", u, p, got)
			}
		}
	}
}

// TestOffsetReferenceIsFixed guards against sampling the current instant, which
// would make the sort order of yearless values drift over time.
func TestOffsetReferenceIsFixed(t *testing.T) {
	if offsetReference.After(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("offsetReference = %s, which looks like a recent or current time; "+
			"it must be a fixed constant so ordering does not drift", offsetReference)
	}
}

// TestIntervalStartAtAGap covers a value whose filled minimum wall time is one
// the clocks skip, while the value itself remains constructible.
//
// Lord Howe's spring transition is 30 minutes, 02:00 to 02:30, so an hour of 2
// spans half a real hour: validation accepts it, but its minimum of 02:00 does
// not occur, and resolve reports no instant for it.
func TestIntervalStartAtAGap(t *testing.T) {
	lhi := mustZone(t, "Australia/Lord_Howe")

	if got := resolve(2025, October, 5, 2, 0, 0, 0, lhi.Location()); len(got) != 0 {
		t.Fatalf("premise failed: 02:00 resolves to %v in Lord Howe", got)
	}
	gapEnd := resolve(2025, October, 5, 2, 30, 0, 0, lhi.Location())
	if len(gapEnd) != 1 {
		t.Fatalf("premise failed: 02:30 resolves to %v", gapEnd)
	}

	gapped, err := New(Parts{
		Year: ptr(2025), Month: ptr(10), Day: ptr(5), Hour: ptr(2), Zone: lhi,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// The interval starts where the gap ends, not at the skipped 02:00.
	if got := gapped.intervalStart(); !got.Equal(gapEnd[0]) {
		t.Errorf("intervalStart() = %s, want %s", got, gapEnd[0])
	}

	before := mustNew(t, Parts{
		Year: ptr(2025), Month: ptr(10), Day: ptr(5), Hour: ptr(1), Zone: lhi,
	})
	if got := before.Compare(gapped); got != -1 {
		t.Errorf("01:00 vs the gapped 02:00 = %d, want -1", got)
	}
}

// TestWholeGapIsRejected is the other side of it: where the value's entire span
// is skipped, the value is impossible and never reaches ordering at all.
func TestWholeGapIsRejected(t *testing.T) {
	den := mustZone(t, "America/Denver")
	_, err := New(Parts{
		Year: ptr(2025), Month: ptr(3), Day: ptr(9), Hour: ptr(2), Zone: den,
	})
	if err == nil {
		t.Fatalf("New accepted hour 2 on a day where 02:00-03:00 does not exist")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("error %q does not say the time does not exist", err)
	}
}
