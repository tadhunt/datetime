package datetime

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
)

// sqlCorpus returns values covering every comparison the sort key has to
// reproduce: random values across zones with unusual offsets and the ends of the
// year range, every field mask of instants that coincide across zones, and the
// transitions where an interval start is not the wall clock it fills to.
func sqlCorpus(t *testing.T) []DateTime {
	t.Helper()
	den := mustZone(t, "America/Denver")
	mtn := mustZone(t, "US/Mountain") // a link to den: equal instants, distinct values
	utc := mustZone(t, "UTC")
	lhi := mustZone(t, "Australia/Lord_Howe")
	zones := []Zone{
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

	var vals []DateTime

	rng := rand.New(rand.NewSource(20261201))
	for len(vals) < 300 {
		var p Parts
		mask := Fields(rng.Intn(int(FieldsAll) + 1))
		if mask&FieldYear != 0 {
			p.Year = ptr(years[rng.Intn(len(years))])
		}
		if mask&FieldMonth != 0 {
			p.Month = ptr(1 + rng.Intn(12))
		}
		if mask&FieldDay != 0 {
			p.Day = ptr(1 + rng.Intn(31))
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
			continue // a day the month lacks, or a skipped wall time
		}
		vals = append(vals, d)
	}

	// Every mask of three instants that coincide. Their placeable masks share
	// interval starts, so only specificity separates them; across den and mtn,
	// nothing does, and the keys must tie.
	// Their unplaceable masks hold zeros, which must stay distinct from unset.
	for _, anchor := range []DateTime{
		mustWall(t, 2025, January, 1, 0, 0, 0, 0, den),
		mustWall(t, 2025, January, 1, 0, 0, 0, 0, mtn),
		mustWall(t, 2025, January, 1, 7, 0, 0, 0, utc),
	} {
		for mask := Fields(0); ; mask++ {
			vals = append(vals, anchor.Only(mask))
			if mask == FieldsAll {
				break
			}
		}
	}

	for _, p := range []Parts{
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

// TestSortKeyIsCompare is the property the key exists for: comparing keys
// bytewise is Compare, exactly, ties included. bytes.Compare is memcmp, which is
// how bytea, BLOB and BINARY compare.
//
// Ties have to tie. A key that broke them, however consistently, would put a
// bound somewhere inside its group of ties instead of at its edge, and a range
// filter would drop rows that Compare places at the bound.
func TestSortKeyIsCompare(t *testing.T) {
	vals := sqlCorpus(t)
	keys := make([][]byte, len(vals))
	for i, d := range vals {
		keys[i] = d.SortKey()
		if len(keys[i]) != sortKeyLen {
			t.Fatalf("%s: SortKey is %d bytes, want %d", d, len(keys[i]), sortKeyLen)
		}
	}

	for i, a := range vals {
		for j, b := range vals {
			if got, want := bytes.Compare(keys[i], keys[j]), a.Compare(b); got != want {
				t.Fatalf("SortKey disagrees with Compare:\n  a = %s\n  b = %s\n"+
					"  Compare = %d, key order = %d\n  key a = %x\n  key b = %x",
					a, b, want, got, keys[i], keys[j])
			}
		}
	}
}

// TestSortKeyBoundsIncludeTies is the case that put the key in a column of its
// own. These three begin at the same instant and carry the same fields, so
// Compare ties them, and start_key >= lo.SortKey() must select all three
// whichever is lo.
func TestSortKeyBoundsIncludeTies(t *testing.T) {
	var keys [][]byte
	for _, name := range []string{"America/Denver", "America/Boise", "US/Mountain"} {
		d, err := YearMonth(2025, October, mustZone(t, name))
		if err != nil {
			t.Fatalf("YearMonth: %v", err)
		}
		keys = append(keys, d.SortKey())
	}
	for i := 1; i < len(keys); i++ {
		if !bytes.Equal(keys[0], keys[i]) {
			t.Errorf("tied values have different keys: %x and %x", keys[0], keys[i])
		}
	}
}

// TestValueRoundTrip reads back what Value wrote, directly, as a jsonb column
// returns it, and through sql.Null, which is how a nullable column holds one.
func TestValueRoundTrip(t *testing.T) {
	for _, d := range sqlCorpus(t) {
		v, err := d.Value()
		if err != nil {
			t.Fatalf("%s: Value: %v", d, err)
		}
		js, err := d.MarshalJSON()
		if err != nil {
			t.Fatalf("%s: MarshalJSON: %v", d, err)
		}
		if v != string(js) {
			t.Fatalf("%s: Value wrote %#v, want the JSON %s as a string", d, v, js)
		}

		// Drivers hand a column back as bytes or as a string; jsonb hands it
		// back with its keys reordered and spaces added.
		var obj map[string]any
		if err := json.Unmarshal(js, &obj); err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		reformatted, err := json.MarshalIndent(obj, "", " ")
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		for _, src := range []any{js, string(js), append([]byte(" \n"), append(reformatted, '\n')...)} {
			var got DateTime
			if err := got.Scan(src); err != nil {
				t.Fatalf("%s: Scan(%q): %v", d, src, err)
			}
			if !got.Equal(d) {
				t.Fatalf("Scan(%q) = %s, want %s", src, got, d)
			}
		}

		nv, err := sql.Null[DateTime]{V: d, Valid: true}.Value()
		if err != nil || nv != v {
			t.Fatalf("%s: sql.Null wrote %#v, %v; want %#v", d, nv, err, v)
		}
		var n sql.Null[DateTime]
		if err := n.Scan(js); err != nil || !n.Valid || !n.V.Equal(d) {
			t.Fatalf("sql.Null round trip: got %s (valid %t), %v; want %s", n.V, n.Valid, err, d)
		}
	}

	var n sql.Null[DateTime]
	if err := n.Scan(nil); err != nil || n.Valid {
		t.Errorf("sql.Null Scan(nil) = valid %t, %v; want invalid, nil", n.Valid, err)
	}
	if v, err := (sql.Null[DateTime]{}).Value(); v != nil || err != nil {
		t.Errorf("invalid sql.Null Value() = %v, %v; want nil, nil", v, err)
	}
}

// TestScanRefuses covers what is not the object Value writes. A text column
// holding the canonical form is the likely mistake.
func TestScanRefuses(t *testing.T) {
	tests := []struct {
		name string
		src  any
		want string
	}{
		{"NULL", nil, "sql.Null"},
		{"a type no driver returns for JSON", int64(20260828), "int64"},
		{"nothing", []byte{}, "not a JSON object"},
		{"the canonical form", []byte("2026-08-28T14:00 America/Denver"), "not a JSON object"},
		{"the canonical form, from a string", "2026-08-28T14:00:00.0 America/Denver", "not a JSON object"},
		{"JSON null", []byte("null"), "not a JSON object"},
		{"a JSON string", []byte(`"2026-08-28"`), "not a JSON object"},
		{"a sort key", []byte(Unknown().SortKey()), "not a JSON object"},
		{"JSON naming no zone", []byte(`{"zone":"Mars/Olympus_Mons"}`), "not recognized"},
		{"JSON for a day that does not exist", []byte(`{"month":2,"day":30}`), "no day 30"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustNew(t, Parts{Year: ptr(2026)})
			err := d.Scan(tc.src)
			if err == nil {
				t.Fatalf("Scan(%q) succeeded with %s", tc.src, d)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Scan error %q does not mention %q", err, tc.want)
			}
			if y, _ := d.Year(); y != 2026 || d.Fields() != FieldYear {
				t.Errorf("a failed Scan changed the value to %s", d)
			}
		})
	}
}

// TestSortKeyLayout pins the bytes. Stored keys sort by the layout they were
// written in, so a change here reorders every table that holds one and has to be
// a decision, not a side effect. The expected keys are derived by hand.
func TestSortKeyLayout(t *testing.T) {
	syd := mustZone(t, "Australia/Sydney")
	den := mustZone(t, "America/Denver")
	utc := mustZone(t, "UTC")

	tests := []struct {
		name string
		d    DateTime
		key  string // hex, spaced by field
	}{
		{
			name: "nothing known",
			d:    Unknown(),
			key:  "00 0000 00 00 00 00 00 00000000 00000000",
		},
		{
			// AEST is +10:00 by late April, so 09:00 local is 2025-04-22
			// 23:00Z: 20200 days and 23 hours after the epoch, 1745362800 s.
			// Year, month, day, hour, minute and zone set: 1111 1001.
			name: "placeable",
			d:    mustNew(t, Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Hour: ptr(9), Minute: ptr(0), Zone: syd}),
			key:  "01 8000000068081f70 00000000 f9 0000",
		},
		{
			// 1900-01-01T00:00Z is -2208988800 s, 0xffffffff7c558180 in two's
			// complement; flipping the sign bit puts it below every later
			// instant. Year and zone set: 1000 0001.
			name: "placeable before the epoch",
			d:    mustNew(t, Parts{Year: ptr(1900), Zone: utc}),
			key:  "01 7fffffff7c558180 00000000 81 0000",
		},
		{
			// Hour 14 and minute 30 are stored plus one. Denver was -07:00 at
			// the epoch, so the zone is 2^31 + 25200.
			name: "unplaceable",
			d:    mustNew(t, Parts{Hour: ptr(14), Minute: ptr(30), Zone: den}),
			key:  "00 0000 00 00 0f 1f 00 00000000 80006270",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want, err := hex.DecodeString(strings.ReplaceAll(tc.key, " ", ""))
			if err != nil {
				t.Fatalf("bad test key %q: %v", tc.key, err)
			}
			if got := tc.d.SortKey(); !bytes.Equal(got, want) {
				t.Errorf("SortKey(%s)\n  got  %x\n  want %x", tc.d, got, want)
			}
		})
	}
}

// TestEdgeKeyBoundsByIntervalStart is the property an edge exists for: a value's
// key is above an edge exactly when the value can be placed and begins at or
// after the edge's instant, and never equal to it.
func TestEdgeKeyBoundsByIntervalStart(t *testing.T) {
	vals := sqlCorpus(t)
	keys := make([]SortKey, len(vals))
	for i, v := range vals {
		keys[i] = v.SortKey()
	}

	edges := 0
	for e := 0; e < len(vals); e += 3 {
		d := vals[e]
		edge, err := d.EdgeKey()
		if !d.placeable() {
			if err == nil {
				t.Fatalf("EdgeKey(%s) succeeded on a value with no place", d)
			}
			continue
		}
		if err != nil {
			t.Fatalf("EdgeKey(%s): %v", d, err)
		}
		edges++
		at := d.intervalStart()
		for i, v := range vals {
			c := bytes.Compare(keys[i], edge)
			if c == 0 {
				t.Fatalf("key of %s equals the edge of %s", v, d)
			}
			if want := v.placeable() && !v.intervalStart().Before(at); (c > 0) != want {
				t.Fatalf("%s is %s the edge of %s (%s), want %s",
					v, side(c > 0), d, at, side(want))
			}
		}
	}
	if edges < 50 {
		t.Fatalf("only %d edges tested", edges)
	}
}

func side(above bool) string {
	if above {
		return "above"
	}
	return "below"
}

// TestEdgeKeyHoldsCoarseValues buckets the values a bound made from a value's own
// key gets wrong, together with the ones a bucket by UTC date gets wrong, into
// December 2027 as New York counts months.
func TestEdgeKeyHoldsCoarseValues(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	utc := mustZone(t, "UTC")
	syd := mustZone(t, "Australia/Sydney")

	dec, err := YearMonth(2027, December, ny)
	if err != nil {
		t.Fatalf("YearMonth: %v", err)
	}
	jan, err := dec.AddMonths(1)
	if err != nil {
		t.Fatalf("AddMonths: %v", err)
	}
	lo, err := dec.EdgeKey()
	if err != nil {
		t.Fatalf("EdgeKey: %v", err)
	}
	hi, err := jan.EdgeKey()
	if err != nil {
		t.Fatalf("EdgeKey: %v", err)
	}
	inDecember := func(d DateTime) bool {
		k := d.SortKey()
		return bytes.Compare(k, lo) >= 0 && bytes.Compare(k, hi) < 0
	}

	// The premise: bounded by a value's own key, December loses December.
	midnight := mustWall(t, 2027, December, 1, 0, 0, 0, 0, ny)
	if bytes.Compare(dec.SortKey(), midnight.SortKey()) >= 0 {
		t.Fatalf("premise failed: 2027-12 does not sort below 2027-12-01T00:00:00.0")
	}

	for _, tc := range []struct {
		d    DateTime
		want bool
	}{
		{dec, true},
		{mustNew(t, Parts{Year: ptr(2027), Month: ptr(12), Day: ptr(1), Zone: ny}), true},
		{midnight, true},
		// 00:00 UTC on January 1: December in New York.
		{mustWall(t, 2027, December, 31, 19, 0, 0, 0, ny), true},
		{mustWall(t, 2027, November, 30, 23, 59, 59, 999999999, ny), false},
		// December in Sydney begins at 08:00 on November 30 in New York.
		{mustNew(t, Parts{Year: ptr(2027), Month: ptr(12), Zone: syd}), false},
		// 2028 begins at the January edge, as does a value in another zone
		// that begins at that instant with fewer fields.
		{mustNew(t, Parts{Year: ptr(2028), Zone: ny}), false},
		{mustNew(t, Parts{Year: ptr(2028), Hour: ptr(5), Zone: utc}), false},
		// No place on the timeline, so no period.
		{mustNew(t, Parts{Year: ptr(2027), Month: ptr(12)}), false},
	} {
		if got := inDecember(tc.d); got != tc.want {
			t.Errorf("%s in December 2027 (New York): %t, want %t", tc.d, got, tc.want)
		}
	}

	// And the two that begin at the January edge are in January.
	feb, err := jan.AddMonths(1)
	if err != nil {
		t.Fatalf("AddMonths: %v", err)
	}
	febKey, err := feb.EdgeKey()
	if err != nil {
		t.Fatalf("EdgeKey: %v", err)
	}
	for _, d := range []DateTime{
		mustNew(t, Parts{Year: ptr(2028), Zone: ny}),
		mustNew(t, Parts{Year: ptr(2028), Hour: ptr(5), Zone: utc}),
	} {
		if k := d.SortKey(); bytes.Compare(k, hi) < 0 || bytes.Compare(k, febKey) >= 0 {
			t.Errorf("%s is not in January 2028 (New York)", d)
		}
	}
}

// TestEdgeKeyAtASkippedMidnight covers a day whose first moment is not
// midnight. Havana springs forward at 00:00, so 2025-03-09 begins at 01:00.
func TestEdgeKeyAtASkippedMidnight(t *testing.T) {
	hav := mustZone(t, "America/Havana")
	if got := resolve(2025, March, 9, 0, 0, 0, 0, hav.Location()); len(got) != 0 {
		t.Fatalf("premise failed: midnight resolves to %v in Havana", got)
	}

	day, err := Day(2025, March, 9, hav)
	if err != nil {
		t.Fatalf("Day: %v", err)
	}
	edge, err := day.EdgeKey()
	if err != nil {
		t.Fatalf("EdgeKey: %v", err)
	}
	first := mustWall(t, 2025, March, 9, 1, 0, 0, 0, hav)
	last := mustWall(t, 2025, March, 8, 23, 59, 59, 999999999, hav)
	if bytes.Compare(first.SortKey(), edge) < 0 {
		t.Errorf("%s, the day's first moment, is below its edge", first)
	}
	if bytes.Compare(last.SortKey(), edge) > 0 {
		t.Errorf("%s, the day before's last moment, is above the edge", last)
	}
}

// TestEdgeKeyRefusesWhatCannotBePlaced names what is missing.
func TestEdgeKeyRefusesWhatCannotBePlaced(t *testing.T) {
	for _, tc := range []struct {
		p    Parts
		want string
	}{
		{Parts{Year: ptr(2027), Month: ptr(12)}, "zone"},
		{Parts{Month: ptr(12), Zone: mustZone(t, "America/Denver")}, "year"},
		{Parts{}, "year, zone"},
	} {
		d := mustNew(t, tc.p)
		if _, err := d.EdgeKey(); err == nil || !strings.Contains(err.Error(), tc.want+" unknown") {
			t.Errorf("EdgeKey(%s) = %v, want an error naming %s", d, err, tc.want)
		}
	}
}

// TestEdgeKeyLayout pins the bytes: an edge is its instant's key with no fields.
func TestEdgeKeyLayout(t *testing.T) {
	d := mustNew(t, Parts{Year: ptr(2025), Month: ptr(4), Day: ptr(23), Hour: ptr(9), Minute: ptr(0),
		Zone: mustZone(t, "Australia/Sydney")})
	want, _ := hex.DecodeString("01" + "8000000068081f70" + "00000000" + "00" + "0000")
	if got, err := d.EdgeKey(); err != nil || !bytes.Equal(got, want) {
		t.Errorf("EdgeKey(%s) = %x, %v; want %x", d, got, err, want)
	}
}

// TestSortKeyValue checks that a key binds as plain bytes. A driver need accept
// only the driver.Value types, and a SortKey is not one; []byte is.
func TestSortKeyValue(t *testing.T) {
	k := mustNew(t, Parts{Year: ptr(2026), Zone: mustZone(t, "America/Denver")}).SortKey()
	v, err := k.Value()
	if err != nil {
		t.Fatalf("Value: %v", err)
	}
	b, ok := v.([]byte)
	if !ok || !driver.IsValue(v) {
		t.Fatalf("Value() is a %T, want []byte", v)
	}
	if !bytes.Equal(b, k) {
		t.Errorf("Value() = %x, want %x", b, k)
	}
}
