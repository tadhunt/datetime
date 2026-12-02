package datetime

import (
	"bytes"
	"database/sql/driver"
	"encoding/binary"
	"fmt"
)

// specificity needs a bit for each field, in one byte.
const _ = uint(8 - len(fieldNames))

// sortKeyLen is the width of every sort key. Both kinds of key are this wide, so
// a key fits a fixed-width column and no key is a prefix of another.
const sortKeyLen = 16

// The first byte of a key says which of Compare's cases produced it. Unplaceable
// values sort before placeable ones, so theirs is the smaller.
const (
	keyUnplaceable byte = 0x00
	keyPlaceable   byte = 0x01
)

// Value implements driver.Valuer, writing d as the JSON MarshalJSON writes. It
// is the value column of the pair described at SortKey: what Scan reads back,
// and what the database's own JSON functions can read.
//
// It is written as a string, which drivers accept for json, jsonb and text
// columns alike. Value never returns NULL; a nullable column writes
// sql.Null[DateTime].
func (d DateTime) Value() (driver.Value, error) {
	js, err := d.MarshalJSON()
	if err != nil {
		return nil, err
	}
	return string(js), nil
}

// Scan implements sql.Scanner, reading the JSON object Value writes, in any
// spacing and key order, since a jsonb column hands it back reformatted.
//
// NULL is an error, as it is for a string. A nullable column scans into
// sql.Null[DateTime].
func (d *DateTime) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	case nil:
		return fmt.Errorf("datetime: cannot scan NULL into a DateTime; scan a nullable column into sql.Null[DateTime]")
	default:
		return fmt.Errorf("datetime: cannot scan %T into a DateTime", src)
	}

	got, err := fromJSONObject(bytes.TrimSpace(b))
	if err != nil {
		return err
	}
	*d = got
	return nil
}

// SortKey is the key DateTime.SortKey returns.
//
// Its underlying type is []byte, and it converts and assigns as one. It is a
// type of its own to implement driver.Valuer, which tells a query builder that it
// is a single value. GORM expands a slice argument into a list, for IN (?),
// wherever its placeholder directly follows a parenthesis, unless the argument is
// a Valuer, so a plain []byte cursor in (start_key, id) > (?, ?) would be bound
// as sixteen values.
type SortKey []byte

// Value implements driver.Valuer, binding k as one bytes value.
func (k SortKey) Value() (driver.Value, error) { return []byte(k), nil }

// SortKey returns 16 bytes whose bytewise order is Compare's order: for any two
// values, bytes.Compare(a.SortKey(), b.SortKey()) == a.Compare(b), ties
// included.
//
// SQL cannot run Compare, which needs the zone rules, so a table that sorts or
// filters by a DateTime stores this key beside the value and queries the key:
//
//	start      jsonb  NOT NULL   -- d, through Value and Scan
//	start_key  bytea  NOT NULL   -- d.SortKey()
//
//	SELECT id, start, start_key FROM events
//	WHERE (start_key, id) > ($1, $2)   -- start_key and id of the previous page's last row
//	ORDER BY start_key, id
//	LIMIT 50
//
// Every comparison against a key is a comparison by Compare: start_key >= $1
// with lo.SortKey() selects exactly the rows for which Compare(row, lo) >= 0, and
// start_key = $1 selects the rows Compare holds equal to it. Rows that tie are
// ordered by whatever follows the key in the ORDER BY, as a stable sort orders
// them by input.
//
// The key column must compare bytewise: bytea in PostgreSQL, BLOB in SQLite,
// BINARY(16) in MySQL. A text column compares under a collation, which is not
// bytewise in general.
//
// A key is computed from the time zone rules this process loaded, as Compare is.
// But Compare reads them on every call, while a stored key keeps the rules in
// force when it was written. When tzdata changes a zone's rules, a placeable
// value in that zone keeps sorting under its old offset until its key is written
// again, so after a tzdata update, rewrite each key that differs from what
// SortKey now returns for the value beside it. It follows that every process
// writing a table should run on the same tzdata, and that a page cursor should be
// the key stored in the row rather than one recomputed from its value. A cursor
// read back into a SortKey, rather than a []byte, stays a single value when it
// is bound again.
func (d DateTime) SortKey() SortKey {
	k := d.sortKey()
	return k[:]
}

// EdgeKey returns the key of the instant at which d's interval begins: above the
// SortKey of every value that begins earlier or cannot be placed, and at or below
// the SortKey of every value that begins then or later. No value's SortKey equals
// it, so it makes no difference whether a comparison against it is strict.
//
// It is the bound for grouping by period. A period is the span between two
// edges, worked out in Go in the zone whose periods are meant, and the rows in it
// are a half-open key interval:
//
//	month, _ := datetime.YearMonth(2027, datetime.December, zone)
//	next, _ := month.AddMonths(1)
//	lo, _ := month.EdgeKey()
//	hi, _ := next.EdgeKey()
//	// WHERE start_key >= $1 AND start_key < $2, with lo and hi
//
// A value's own SortKey is the wrong bound. Compare puts a coarser value before a
// finer one that begins at the same instant, so the key of 2027-12-01T00:00:00.0
// sorts after the key of 2027-12, and a December bounded by it would leave
// December itself in November. An edge sorts below every value at its instant.
//
// Only the instant d begins at matters, so the month above and its first
// midnight give the same edge. Where the clocks skip that midnight, the edge is
// where the gap ends, the first instant of the day.
//
// It needs a year and a zone, as anything on a timeline does.
func (d DateTime) EdgeKey() (SortKey, error) {
	if !d.placeable() {
		return nil, fmt.Errorf("datetime: no edge: %s unknown", d.Missing(FieldYear|FieldZone))
	}
	k := d.sortKey()
	// Below every set of fields a placed value carries, each having a year.
	k[13] = 0
	return k[:], nil
}

// sortKey reduces d to bytes whose bytewise order is Compare's.
//
// The first byte says which of Compare's cases d falls in. The rest encode that
// case's comparison in the order Compare makes it, every number big-endian and
// unsigned, so that bytewise order is numeric order:
//
//	placeable     0x01
//	              intervalStart, Unix seconds    8 bytes, sign bit flipped
//	              intervalStart, nanoseconds     4 bytes
//	              which fields are set           1 byte, see specificity
//	              padding                        2 bytes, zero
//
//	unplaceable   0x00
//	              year                           2 bytes
//	              month, day, hour,              1 byte each
//	              minute, second
//	              nanosecond                     4 bytes
//	              zone                           4 bytes
//
// An unplaceable field is 0 when unset and its value plus one when set. Every
// value is at least zero, so unset sorts before every value, which is
// compareUnplaceable's rule. The zone is 2^31 minus its offset at
// offsetReference, so that the larger offset sorts first.
//
// The seconds and nanoseconds are kept apart because years 0-9999 do not fit in
// int64 nanoseconds since the epoch, which run out in 2262. Flipping the sign bit
// maps int64 order onto uint64 order, so instants before 1970 sort first.
//
// Changing this layout reorders every key already stored, and they would all
// need rewriting. TestSortKeyLayout pins it.
func (d DateTime) sortKey() [sortKeyLen]byte {
	var k [sortKeyLen]byte

	if d.placeable() {
		t := d.intervalStart()
		k[0] = keyPlaceable
		binary.BigEndian.PutUint64(k[1:9], uint64(t.Unix())^(1<<63))
		binary.BigEndian.PutUint32(k[9:13], uint32(t.Nanosecond()))
		k[13] = specificity(d.fields)
		return k
	}

	set := func(f Fields, v int) int {
		if d.fields&f == 0 {
			return 0
		}
		return v + 1
	}
	k[0] = keyUnplaceable
	binary.BigEndian.PutUint16(k[1:3], uint16(set(FieldYear, d.y)))
	k[3] = byte(set(FieldMonth, d.m))
	k[4] = byte(set(FieldDay, d.d))
	k[5] = byte(set(FieldHour, d.hh))
	k[6] = byte(set(FieldMinute, d.mm))
	k[7] = byte(set(FieldSecond, d.ss))
	binary.BigEndian.PutUint32(k[8:12], uint32(set(FieldNanosecond, d.ns)))
	if d.fields&FieldZone != 0 {
		// int64 throughout: 1<<31 overflows int where int is 32 bits.
		binary.BigEndian.PutUint32(k[12:16], uint32(int64(1)<<31-int64(referenceOffset(d.zone))))
	}
	return k
}

// specificity packs a field set into a byte whose numeric order is
// compareSpecificity's: the fields in fieldNames order, coarsest in the high bit,
// so the first field one set has and the other lacks decides, and lacking it
// sorts first.
//
// One bit per field means eight fields at most, and this fails to compile once
// fieldNames holds more.
func specificity(f Fields) byte {
	var b byte
	for i, fn := range fieldNames {
		if f&fn.field != 0 {
			b |= 0x80 >> i
		}
	}
	return b
}
