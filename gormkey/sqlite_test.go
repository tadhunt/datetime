package gormkey_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/tadhunt/datetime"
)

// These tests store the corpus in a real database, in the two-column form
// SortKey describes, and check that what SQL does with the key column is what
// Compare does with the values. The helpers are shared with the GORM tests, which
// make the same checks through an ORM.

// stableOrder returns the indexes of vals in the order slices.SortStableFunc
// with Compare puts them. A table whose ids are those indexes, ordered by its key
// and then its id, must come back in exactly this order: the key decides
// wherever Compare does, and the id breaks ties as a stable sort does, by input.
func stableOrder(vals []datetime.DateTime) []int {
	order := make([]int, len(vals))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int { return vals[i].Compare(vals[j]) })
	return order
}

// checkOrder reports the first place got departs from want, with the values
// there, rather than two slices of a thousand ids.
func checkOrder(t *testing.T, vals []datetime.DateTime, got, want []int) {
	t.Helper()
	for i := range min(len(got), len(want)) {
		if got[i] != want[i] {
			t.Fatalf("row %d is id %d (%s), want id %d (%s)",
				i, got[i], vals[got[i]], want[i], vals[want[i]])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
}

// checkPages walks a table page by page and checks that the pages, joined, are
// the whole table in order, nothing skipped and nothing repeated. next returns
// the ids and stored keys of the page after the cursor, or of the first page when
// the cursor key is nil.
func checkPages(t *testing.T, vals []datetime.DateTime, next func(key datetime.SortKey, id int) ([]int, []datetime.SortKey)) {
	t.Helper()
	var got []int
	var key datetime.SortKey
	id := 0
	for pages := 0; ; pages++ {
		if pages > len(vals) {
			t.Fatalf("still paging after %d pages", pages)
		}
		ids, keys := next(key, id)
		if len(ids) == 0 {
			break
		}
		got = append(got, ids...)
		// The cursor is the key stored in the last row, not one recomputed
		// from its value.
		key, id = keys[len(keys)-1], ids[len(ids)-1]
	}
	checkOrder(t, vals, got, stableOrder(vals))
}

// filterOps are the comparisons a range filter makes, each with what it means
// in terms of Compare(row, bound).
var filterOps = []struct {
	op   string
	want func(c int) bool
}{
	{"<", func(c int) bool { return c < 0 }},
	{"<=", func(c int) bool { return c <= 0 }},
	{"=", func(c int) bool { return c == 0 }},
	{">=", func(c int) bool { return c >= 0 }},
	{">", func(c int) bool { return c > 0 }},
}

// checkFilters compares the key column against a sample of the corpus as bounds,
// with every operator, and checks each selects exactly the rows Compare says it
// should. query returns the matching ids in ascending order.
//
// The sample has to include bounds that tie with rows other than themselves, or
// it cannot catch a key that breaks ties. The corpus has those, in its den and
// mtn anchors; the test fails if the sample misses them all.
func checkFilters(t *testing.T, vals []datetime.DateTime, query func(op string, key datetime.SortKey) []int) {
	t.Helper()
	tiedBounds := 0
	for b := 0; b < len(vals); b += 10 {
		bound := vals[b]
		ties := 0
		for _, f := range filterOps {
			var want []int
			for i, v := range vals {
				if f.want(v.Compare(bound)) {
					want = append(want, i)
				}
			}
			if f.op == "=" {
				ties = len(want)
			}
			if got := query(f.op, bound.SortKey()); !slices.Equal(got, want) {
				t.Fatalf("start_key %s key(%s): got %d rows, want %d\n  got  %v\n  want %v",
					f.op, bound, len(got), len(want), got, want)
			}
		}
		if ties > 1 {
			tiedBounds++
		}
	}
	if tiedBounds == 0 {
		t.Fatalf("no bound in the sample ties with any row but itself, so the test cannot catch a key that breaks ties")
	}
}

// openSQLite opens an empty database in a file of its own. A file, not
// :memory:, which gives each connection in the pool a separate empty database.
func openSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqlite.DriverName, filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// sqliteEvents stores the corpus with each value's index as its id.
func sqliteEvents(t *testing.T) (*sql.DB, []datetime.DateTime) {
	t.Helper()
	db := openSQLite(t)
	for _, stmt := range []string{
		`CREATE TABLE events (
			id        INTEGER PRIMARY KEY,
			start     TEXT NOT NULL,
			start_key BLOB NOT NULL
		)`,
		`CREATE INDEX events_start ON events (start_key, id)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	vals := sqlCorpus(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i, d := range vals {
		if _, err := tx.Exec(`INSERT INTO events (id, start, start_key) VALUES (?, ?, ?)`,
			i, d, d.SortKey()); err != nil {
			t.Fatalf("insert %s: %v", d, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return db, vals
}

// queryIDs runs a query whose first column is an id and returns the ids.
func queryIDs(t *testing.T, db *sql.DB, query string, args ...any) []int {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return ids
}

// TestSQLiteOrderIsCompare checks ORDER BY start_key, id against a stable sort
// by Compare, and that every value and key reads back as written.
func TestSQLiteOrderIsCompare(t *testing.T) {
	db, vals := sqliteEvents(t)

	rows, err := db.Query(`SELECT id, start, start_key FROM events ORDER BY start_key, id`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	var got []int
	for rows.Next() {
		var (
			id  int
			d   datetime.DateTime
			key []byte
		)
		if err := rows.Scan(&id, &d, &key); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if !d.Equal(vals[id]) {
			t.Fatalf("id %d reads back as %s, want %s", id, d, vals[id])
		}
		if !bytes.Equal(key, vals[id].SortKey()) {
			t.Fatalf("id %d: key reads back as %x, want %x", id, key, vals[id].SortKey())
		}
		got = append(got, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	checkOrder(t, vals, got, stableOrder(vals))
}

// TestSQLiteKeysetPagination pages through the table seven rows at a time,
// with the row-value cursor the README shows.
func TestSQLiteKeysetPagination(t *testing.T) {
	db, vals := sqliteEvents(t)
	checkPages(t, vals, func(key datetime.SortKey, id int) ([]int, []datetime.SortKey) {
		query := `SELECT id, start_key FROM events ORDER BY start_key, id LIMIT 7`
		var args []any
		if key != nil {
			query = `SELECT id, start_key FROM events WHERE (start_key, id) > (?, ?) ORDER BY start_key, id LIMIT 7`
			args = []any{key, id}
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		defer rows.Close()
		var ids []int
		var keys []datetime.SortKey
		for rows.Next() {
			var id int
			var key datetime.SortKey
			if err := rows.Scan(&id, &key); err != nil {
				t.Fatalf("scan: %v", err)
			}
			ids, keys = append(ids, id), append(keys, key)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("rows: %v", err)
		}
		return ids, keys
	})
}

// TestSQLiteFiltersAreCompare checks every comparison operator on the key
// column against Compare, at bounds that tie with other rows.
func TestSQLiteFiltersAreCompare(t *testing.T) {
	db, vals := sqliteEvents(t)
	checkFilters(t, vals, func(op string, key datetime.SortKey) []int {
		return queryIDs(t, db, fmt.Sprintf(`SELECT id FROM events WHERE start_key %s ? ORDER BY id`, op), key)
	})
}

// TestSQLiteJSONFunctions reads the value column with SQLite's own JSON
// functions, which see an unknown component as an absent key, and so as NULL.
func TestSQLiteJSONFunctions(t *testing.T) {
	db, vals := sqliteEvents(t)
	rows, err := db.Query(`SELECT id, json_extract(start, '$.day'), json_extract(start, '$.zone') FROM events`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var (
			id   int
			day  sql.NullInt64
			zone sql.NullString
		)
		if err := rows.Scan(&id, &day, &zone); err != nil {
			t.Fatalf("scan: %v", err)
		}
		d := vals[id]
		if want, ok := d.Day(); day.Valid != ok || int(day.Int64) != want {
			t.Fatalf("%s: json_extract day = %v, want %d (known %t)", d, day, want, ok)
		}
		if want, ok := d.Zone(); zone.Valid != ok || zone.String != want.Name() {
			t.Fatalf("%s: json_extract zone = %v, want %q (known %t)", d, zone, want.Name(), ok)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if n != len(vals) {
		t.Fatalf("read %d rows, want %d", n, len(vals))
	}
}

// TestSQLiteNullable stores NULL and a value in a nullable column through
// sql.Null, and checks that NULL refuses to scan into a bare DateTime.
func TestSQLiteNullable(t *testing.T) {
	db := openSQLite(t)
	if _, err := db.Exec(`CREATE TABLE spans (id INTEGER PRIMARY KEY, ends TEXT)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	end := mustNew(t, datetime.Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Zone: mustZone(t, "America/Denver")})
	for id, v := range []sql.Null[datetime.DateTime]{{}, {V: end, Valid: true}} {
		if _, err := db.Exec(`INSERT INTO spans (id, ends) VALUES (?, ?)`, id, v); err != nil {
			t.Fatalf("insert %v: %v", v, err)
		}
	}

	var null, set sql.Null[datetime.DateTime]
	if err := db.QueryRow(`SELECT ends FROM spans WHERE id = 0`).Scan(&null); err != nil || null.Valid {
		t.Errorf("NULL scans into sql.Null as valid %t, %v; want invalid", null.Valid, err)
	}
	if err := db.QueryRow(`SELECT ends FROM spans WHERE id = 1`).Scan(&set); err != nil || !set.Valid || !set.V.Equal(end) {
		t.Errorf("value scans into sql.Null as %s (valid %t), %v; want %s", set.V, set.Valid, err, end)
	}

	var d datetime.DateTime
	if err := db.QueryRow(`SELECT ends FROM spans WHERE id = 0`).Scan(&d); err == nil {
		t.Errorf("NULL scanned into a DateTime as %s; want an error", d)
	}
}

// TestSQLiteBucketsByMonth is the README's GROUP BY: months as New York counts
// them, built in Go as pairs of edges, joined against the key column. The values
// are the ones each wrong way of bucketing gets wrong. A value lands in the
// month its interval begins in, on the timeline.
func TestSQLiteBucketsByMonth(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	utc := mustZone(t, "UTC")
	syd := mustZone(t, "Australia/Sydney")

	rows := []struct {
		d     datetime.DateTime
		month string // "" for none
	}{
		// Bounded by a value's own key, December would lose these to November.
		{mustNew(t, datetime.Parts{Year: ptr(2027), Month: ptr(12), Zone: ny}), "2027-12"},
		{mustNew(t, datetime.Parts{Year: ptr(2027), Month: ptr(12), Day: ptr(1), Zone: ny}), "2027-12"},
		{mustWall(t, 2027, datetime.December, 1, 0, 0, 0, 0, ny), "2027-12"},
		// 00:00 UTC on January 1, which a UTC date would put in January.
		{mustWall(t, 2027, datetime.December, 31, 19, 0, 0, 0, ny), "2027-12"},
		{mustWall(t, 2027, datetime.November, 30, 23, 59, 59, 999999999, ny), "2027-11"},
		// December in Sydney begins on November 30 in New York.
		{mustNew(t, datetime.Parts{Year: ptr(2027), Month: ptr(12), Zone: syd}), "2027-11"},
		// A year counts once, in the month it begins in.
		{mustNew(t, datetime.Parts{Year: ptr(2028), Zone: ny}), "2028-01"},
		{mustNew(t, datetime.Parts{Year: ptr(2028), Hour: ptr(5), Zone: utc}), "2028-01"},
		// No place on the timeline, so no month.
		{mustNew(t, datetime.Parts{Year: ptr(2027), Month: ptr(12)}), ""},
		{mustNew(t, datetime.Parts{Month: ptr(12), Day: ptr(25), Zone: ny}), ""},
	}

	db := openSQLite(t)
	for _, stmt := range []string{
		`CREATE TABLE events (id INTEGER PRIMARY KEY, start TEXT NOT NULL, start_key BLOB NOT NULL)`,
		`CREATE TABLE buckets (lo BLOB NOT NULL, hi BLOB NOT NULL, label TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for i, r := range rows {
		if _, err := db.Exec(`INSERT INTO events (id, start, start_key) VALUES (?, ?, ?)`,
			i, r.d, r.d.SortKey()); err != nil {
			t.Fatalf("insert %s: %v", r.d, err)
		}
	}

	month, err := datetime.YearMonth(2027, datetime.November, ny)
	if err != nil {
		t.Fatalf("YearMonth: %v", err)
	}
	for range 3 {
		next, err := month.AddMonths(1)
		if err != nil {
			t.Fatalf("AddMonths: %v", err)
		}
		lo, err := month.EdgeKey()
		if err != nil {
			t.Fatalf("EdgeKey: %v", err)
		}
		hi, err := next.EdgeKey()
		if err != nil {
			t.Fatalf("EdgeKey: %v", err)
		}
		label := month.Only(datetime.FieldYear | datetime.FieldMonth).String()
		if _, err := db.Exec(`INSERT INTO buckets (lo, hi, label) VALUES (?, ?, ?)`, lo, hi, label); err != nil {
			t.Fatalf("insert bucket: %v", err)
		}
		month = next
	}

	// Each row's month.
	got, err := db.Query(`SELECT e.id, b.label FROM events e
		LEFT JOIN buckets b ON e.start_key >= b.lo AND e.start_key < b.hi
		ORDER BY e.id`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer got.Close()
	n := 0
	for got.Next() {
		var id int
		var label sql.NullString
		if err := got.Scan(&id, &label); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if label.String != rows[id].month {
			t.Errorf("%s is in %q, want %q", rows[id].d, label.String, rows[id].month)
		}
		n++
	}
	if err := got.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if n != len(rows) {
		t.Fatalf("read %d rows, want %d: a row matched more than one bucket, or none", n, len(rows))
	}

	// And the GROUP BY itself, empty months included.
	counts, err := db.Query(`SELECT b.label, count(e.id) FROM buckets b
		LEFT JOIN events e ON e.start_key >= b.lo AND e.start_key < b.hi
		GROUP BY b.lo, b.label
		ORDER BY b.lo`)
	if err != nil {
		t.Fatalf("group by: %v", err)
	}
	defer counts.Close()
	var summary []string
	for counts.Next() {
		var label string
		var c int
		if err := counts.Scan(&label, &c); err != nil {
			t.Fatalf("scan: %v", err)
		}
		summary = append(summary, fmt.Sprintf("%s:%d", label, c))
	}
	if err := counts.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if got, want := strings.Join(summary, " "), "2027-11:2 2027-12:4 2028-01:2"; got != want {
		t.Errorf("GROUP BY = %s, want %s", got, want)
	}
}
