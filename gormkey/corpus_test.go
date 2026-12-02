package gormkey_test

import (
	"math/rand"
	"testing"

	"github.com/tadhunt/datetime"
)

// These helpers and this corpus repeat ones in the datetime package's own tests,
// which a test in another module cannot reach.

var ptr = datetime.Ptr[int]

func mustZone(t *testing.T, name string) datetime.Zone {
	t.Helper()
	z, err := datetime.LoadZone(name)
	if err != nil {
		t.Fatalf("LoadZone(%q): %v", name, err)
	}
	return z
}

func mustNew(t *testing.T, p datetime.Parts) datetime.DateTime {
	t.Helper()
	d, err := datetime.New(p)
	if err != nil {
		t.Fatalf("New(%+v): %v", p, err)
	}
	return d
}

func mustWall(t *testing.T, y int, m datetime.Month, d, hh, mm, ss, ns int, z datetime.Zone) datetime.DateTime {
	t.Helper()
	out, err := datetime.Wall(y, m, d, hh, mm, ss, ns, z)
	if err != nil {
		t.Fatalf("Wall: %v", err)
	}
	return out
}

// sqlCorpus returns values covering every comparison the sort key has to
// reproduce: random values across zones with unusual offsets and the ends of the
// year range, every field mask of instants that coincide across zones, and the
// transitions where an interval start is not the wall clock it fills to.
func sqlCorpus(t *testing.T) []datetime.DateTime {
	t.Helper()
	den := mustZone(t, "America/Denver")
	mtn := mustZone(t, "US/Mountain") // a link to den: equal instants, distinct values
	utc := mustZone(t, "UTC")
	lhi := mustZone(t, "Australia/Lord_Howe")
	zones := []datetime.Zone{
		den, mtn, utc, lhi,
		mustZone(t, "Australia/Sydney"),
		mustZone(t, "Asia/Kathmandu"),     // +05:45
		mustZone(t, "Pacific/Chatham"),    // +12:45, +13:45 in summer
		mustZone(t, "America/St_Johns"),   // -03:30
		mustZone(t, "Europe/London"),      // +01:00 at offsetReference, not 0
		mustZone(t, "Pacific/Kiritimati"), // +14:00
		mustZone(t, "Pacific/Pago_Pago"),  // -11:00
		{},                                // unknown: makes the value unplaceable
	}
	years := []int{0, 1, 1900, 1969, 1970, 2025, 2026, 9998, 9999}

	var vals []datetime.DateTime

	rng := rand.New(rand.NewSource(20261201))
	for len(vals) < 300 {
		var p datetime.Parts
		mask := datetime.Fields(rng.Intn(int(datetime.FieldsAll) + 1))
		if mask&datetime.FieldYear != 0 {
			p.Year = ptr(years[rng.Intn(len(years))])
		}
		if mask&datetime.FieldMonth != 0 {
			p.Month = ptr(1 + rng.Intn(12))
		}
		if mask&datetime.FieldDay != 0 {
			p.Day = ptr(1 + rng.Intn(31))
		}
		if mask&datetime.FieldHour != 0 {
			p.Hour = ptr(rng.Intn(24))
		}
		if mask&datetime.FieldMinute != 0 {
			p.Minute = ptr(rng.Intn(60))
		}
		if mask&datetime.FieldSecond != 0 {
			p.Second = ptr(rng.Intn(60))
		}
		if mask&datetime.FieldNanosecond != 0 {
			p.Nsec = ptr(rng.Intn(1000000000))
		}
		if mask&datetime.FieldZone != 0 {
			p.Zone = zones[rng.Intn(len(zones))]
		}
		d, err := datetime.New(p)
		if err != nil {
			continue // a day the month lacks, or a skipped wall time
		}
		vals = append(vals, d)
	}

	// Every mask of three instants that coincide. Their placeable masks share
	// interval starts, so only specificity separates them; across den and mtn,
	// nothing does, and the keys must tie.
	// Their unplaceable masks hold zeros, which must stay distinct from unset.
	for _, anchor := range []datetime.DateTime{
		mustWall(t, 2025, datetime.January, 1, 0, 0, 0, 0, den),
		mustWall(t, 2025, datetime.January, 1, 0, 0, 0, 0, mtn),
		mustWall(t, 2025, datetime.January, 1, 7, 0, 0, 0, utc),
	} {
		for mask := datetime.Fields(0); ; mask++ {
			vals = append(vals, anchor.Only(mask))
			if mask == datetime.FieldsAll {
				break
			}
		}
	}

	for _, p := range []datetime.Parts{
		// Lord Howe skips 02:00-02:30: the interval starts at the gap's end.
		{Year: ptr(2025), Month: ptr(10), Day: ptr(5), Hour: ptr(1), Zone: lhi},
		{Year: ptr(2025), Month: ptr(10), Day: ptr(5), Hour: ptr(2), Zone: lhi},
		{Year: ptr(2025), Month: ptr(10), Day: ptr(5), Hour: ptr(2), Minute: ptr(30), Zone: lhi},
		// Denver repeats 01:00-02:00: the interval starts at the first occurrence.
		{Year: ptr(2025), Month: ptr(11), Day: ptr(2), Hour: ptr(1), Zone: den},
		{Year: ptr(2025), Month: ptr(11), Day: ptr(2), Hour: ptr(1), Minute: ptr(30), Zone: den},
		{Year: ptr(2025), Month: ptr(11), Day: ptr(2), Hour: ptr(8), Minute: ptr(30), Zone: utc},
		// Instants outside years 0-9999, which the key must still order.
		{Year: ptr(0), Zone: zones[9]},
		{Year: ptr(9999), Month: ptr(12), Day: ptr(31), Hour: ptr(23), Minute: ptr(59),
			Second: ptr(59), Nsec: ptr(999999999), Zone: zones[10]},
		// The largest field values an unplaceable key holds.
		{Year: ptr(9999), Month: ptr(12), Day: ptr(31), Hour: ptr(23), Minute: ptr(59),
			Second: ptr(59), Nsec: ptr(999999999)},
	} {
		vals = append(vals, mustNew(t, p))
	}
	return vals
}
