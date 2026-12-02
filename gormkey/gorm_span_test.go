package gormkey_test

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tadhunt/datetime"
	"github.com/tadhunt/datetime/gormkey"
	"gorm.io/gorm"
)

// The two layouts the README gives a span, which has no key of its own because
// which end orders it is the caller's choice: its two ends, each a value and a
// key, the end nullable; and the span whole in one column of the caller's own
// type, keyed by the ends the caller chooses.

// gormBooking is the first, the README's bookings table.
type gormBooking struct {
	ID       int                         `gorm:"primaryKey;autoIncrement:false"`
	Start    datetime.DateTime           `gorm:"not null"`
	StartKey datetime.SortKey            `gorm:"not null"`
	Ends     sql.Null[datetime.DateTime] `gorm:"type:text"`
	EndsKey  sql.Null[datetime.SortKey]
}

func (b *gormBooking) BeforeCreate(*gorm.DB) error {
	b.StartKey = b.Start.SortKey()
	b.EndsKey = sql.Null[datetime.SortKey]{V: b.Ends.V.SortKey(), Valid: b.Ends.Valid}
	return nil
}

func (b *gormBooking) BeforeUpdate(tx *gorm.DB) error {
	if err := gormkey.Update(tx.Statement, "Start", "StartKey"); err != nil {
		return err
	}
	return gormkey.Update(tx.Statement, "Ends", "EndsKey")
}

func valid(d datetime.DateTime) sql.Null[datetime.DateTime] {
	return sql.Null[datetime.DateTime]{V: d, Valid: true}
}

// gormBooked opens a table holding one booking, id 1, from start to ends.
func gormBooked(t *testing.T, start datetime.DateTime, ends sql.Null[datetime.DateTime]) *gorm.DB {
	t.Helper()
	db := openGORM(t)
	if err := db.AutoMigrate(&gormBooking{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create(&gormBooking{ID: 1, Start: start, Ends: ends}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	return db
}

// checkEnds checks that booking 1 ends at ends, or is NULL where ends is, and
// that ends_key is its key, or NULL. Reading NULL into a sql.Null[SortKey]
// leaves it invalid, where an empty blob would read back valid.
func checkEnds(t *testing.T, db *gorm.DB, ends sql.Null[datetime.DateTime]) {
	t.Helper()
	var got gormBooking
	if err := db.First(&got, 1).Error; err != nil {
		t.Fatalf("first: %v", err)
	}
	if got.Ends.Valid != ends.Valid || ends.Valid && !got.Ends.V.Equal(ends.V) {
		t.Errorf("ends is %s (valid %t), want %s (valid %t)", got.Ends.V, got.Ends.Valid, ends.V, ends.Valid)
	}
	switch {
	case !ends.Valid && got.EndsKey.Valid:
		t.Errorf("ends_key is %x, want NULL", got.EndsKey.V)
	case ends.Valid && (!got.EndsKey.Valid || !bytes.Equal(got.EndsKey.V, ends.V.SortKey())):
		t.Errorf("ends_key is %x (valid %t), want %x, the key of %s", got.EndsKey.V, got.EndsKey.Valid, ends.V.SortKey(), ends.V)
	}
}

// TestGORMNullableKeySchema checks that a sql.Null[SortKey] needs no type tag.
// GORM looks inside it for a column type, as it does inside sql.Null[DateTime],
// and here finds a SortKey's bytes.
func TestGORMNullableKeySchema(t *testing.T) {
	db := openGORM(t)
	if err := db.AutoMigrate(&gormBooking{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	cols, err := db.Migrator().ColumnTypes(&gormBooking{})
	if err != nil {
		t.Fatalf("column types: %v", err)
	}
	for _, c := range cols {
		if c.Name() != "ends_key" {
			continue
		}
		if got := strings.ToUpper(c.DatabaseTypeName()); got != "BLOB" {
			t.Errorf("ends_key is %s, want BLOB", got)
		}
		if nullable, ok := c.Nullable(); ok && !nullable {
			t.Errorf("ends_key is NOT NULL")
		}
		return
	}
	t.Errorf("no column ends_key")
}

// TestGORMNullableUpdatesKeepTheKey runs each form of update that writes a
// value or NULL to ends, and checks that ends_key followed it.
func TestGORMNullableUpdatesKeepTheKey(t *testing.T) {
	den := mustZone(t, "America/Denver")
	start := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: den})
	old := mustNew(t, datetime.Parts{Year: ptr(2027), Zone: den})
	next := mustNew(t, datetime.Parts{Year: ptr(2028), Zone: den})
	var null sql.Null[datetime.DateTime]

	tests := []struct {
		name   string
		from   sql.Null[datetime.DateTime]
		update func(db *gorm.DB) error
		want   sql.Null[datetime.DateTime]
	}{
		{"Update to a DateTime", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", next).Error
		}, valid(next)},
		{"Update from NULL to a DateTime", null, func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", next).Error
		}, valid(next)},
		{"Update to a sql.Null", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", valid(next)).Error
		}, valid(next)},
		{"Update from a pointer to a sql.Null", valid(old), func(db *gorm.DB) error {
			n := valid(next)
			return db.Model(&gormBooking{ID: 1}).Update("ends", &n).Error
		}, valid(next)},
		{"Update to nil", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", nil).Error
		}, null},
		{"Update to a nil pointer", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", (*datetime.DateTime)(nil)).Error
		}, null},
		{"Update to an invalid sql.Null", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", null).Error
		}, null},
		{"Updates with a map holding the wrong key", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Updates(map[string]any{"ends": nil, "ends_key": old.SortKey()}).Error
		}, null},
		{"Updates with a struct", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Updates(gormBooking{Ends: valid(next)}).Error
		}, valid(next)},
		{"Updates with a struct holding an invalid sql.Null with a V", valid(old), func(db *gorm.DB) error {
			// Not zero, so GORM writes it, as NULL; a zero NULL key it would
			// leave out, keeping old's key.
			return db.Model(&gormBooking{ID: 1}).Updates(gormBooking{Ends: sql.Null[datetime.DateTime]{V: next}}).Error
		}, null},
		{"Updates selecting a NULL end", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Select("ends", "ends_key").Updates(gormBooking{}).Error
		}, null},
		{"Updates with a struct not writing ends", valid(old), func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Updates(gormBooking{Start: next}).Error
		}, valid(old)},
		{"Save with no end", valid(old), func(db *gorm.DB) error {
			var b gormBooking
			if err := db.First(&b, 1).Error; err != nil {
				return err
			}
			b.Ends = null
			return db.Save(&b).Error
		}, null},
		{"Save with an end", null, func(db *gorm.DB) error {
			var b gormBooking
			if err := db.First(&b, 1).Error; err != nil {
				return err
			}
			b.Ends = valid(next)
			return db.Save(&b).Error
		}, valid(next)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := gormBooked(t, start, tc.from)
			if err := tc.update(db); err != nil {
				t.Fatalf("update: %v", err)
			}
			checkEnds(t, db, tc.want)
		})
	}
}

// TestGORMNullableUpdatesTheKeyCannotFollow checks that the refusals hold for a
// nullable pair, leaving the row as it was.
func TestGORMNullableUpdatesTheKeyCannotFollow(t *testing.T) {
	den := mustZone(t, "America/Denver")
	start := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: den})
	old := mustNew(t, datetime.Parts{Year: ptr(2027), Zone: den})

	tests := []struct {
		name   string
		update func(db *gorm.DB) error
		want   string
	}{
		{"Updates selecting ends alone", func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Select("ends").Updates(map[string]any{"ends": nil}).Error
		}, "leaves out ends_key"},
		{"Update from raw JSON", func(db *gorm.DB) error {
			return db.Model(&gormBooking{ID: 1}).Update("ends", `{"year":2028,"zone":"America/Denver"}`).Error
		}, "cannot be computed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := gormBooked(t, start, valid(old))
			err := tc.update(db)
			if err == nil {
				t.Fatalf("the update was not refused")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
			checkEnds(t, db, valid(old))
		})
	}
}

// slot is a span of the caller's own, stored whole in one column as the JSON
// Range writes, through its own Value and Scan. Which end orders it is its own
// choice, made in its methods.
type slot struct{ span datetime.Range }

func (s slot) Value() (driver.Value, error) {
	b, err := json.Marshal(s.span)
	return string(b), err
}

func (s *slot) Scan(src any) error {
	switch v := src.(type) {
	case string:
		return json.Unmarshal([]byte(v), &s.span)
	case []byte:
		return json.Unmarshal(v, &s.span)
	}
	return fmt.Errorf("cannot scan %T into a slot", src)
}

func (s slot) startKey() datetime.SortKey { return s.span.Start().SortKey() }

// endKey is nil for a span with no end, which its key column holds as NULL.
func (s slot) endKey() datetime.SortKey {
	if s.span.End().IsZero() {
		return nil
	}
	return s.span.End().SortKey()
}

// gormShift keys one span column twice, by each of its ends.
type gormShift struct {
	ID       int              `gorm:"primaryKey;autoIncrement:false"`
	When     slot             `gorm:"not null"`
	StartKey datetime.SortKey `gorm:"not null"`
	EndKey   sql.Null[datetime.SortKey]
}

func (s *gormShift) BeforeCreate(*gorm.DB) error {
	s.StartKey = s.When.startKey()
	k := s.When.endKey()
	s.EndKey = sql.Null[datetime.SortKey]{V: k, Valid: k != nil}
	return nil
}

func (s *gormShift) BeforeUpdate(tx *gorm.DB) error {
	if err := gormkey.UpdateFunc(tx.Statement, "When", "StartKey", slot.startKey); err != nil {
		return err
	}
	return gormkey.UpdateFunc(tx.Statement, "When", "EndKey", slot.endKey)
}

// gormShifted opens a table holding one shift, id 1, over span.
func gormShifted(t *testing.T, span datetime.Range) *gorm.DB {
	t.Helper()
	db := openGORM(t)
	if err := db.AutoMigrate(&gormShift{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create(&gormShift{ID: 1, When: slot{span}}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	return db
}

// checkShift checks that shift 1 holds span and the key of each of its ends,
// NULL for an end it does not have.
func checkShift(t *testing.T, db *gorm.DB, span datetime.Range) {
	t.Helper()
	var got gormShift
	if err := db.First(&got, 1).Error; err != nil {
		t.Fatalf("first: %v", err)
	}
	if !got.When.span.Equal(span) {
		t.Errorf("when is %s, want %s", got.When.span, span)
	}
	if want := span.Start().SortKey(); !bytes.Equal(got.StartKey, want) {
		t.Errorf("start_key is %x, want %x, the key of %s", got.StartKey, want, span.Start())
	}
	switch end := span.End(); {
	case end.IsZero() && got.EndKey.Valid:
		t.Errorf("end_key is %x, want NULL", got.EndKey.V)
	case !end.IsZero() && (!got.EndKey.Valid || !bytes.Equal(got.EndKey.V, end.SortKey())):
		t.Errorf("end_key is %x (valid %t), want %x, the key of %s", got.EndKey.V, got.EndKey.Valid, end.SortKey(), end)
	}
}

// TestGORMUpdateFuncKeepsTheKeys runs each form of update that writes a span,
// and checks that both keys followed it.
func TestGORMUpdateFuncKeepsTheKeys(t *testing.T) {
	den := mustZone(t, "America/Denver")
	day := func(y, m, d int) datetime.DateTime {
		return mustNew(t, datetime.Parts{Year: ptr(y), Month: ptr(m), Day: ptr(d), Zone: den})
	}
	old := datetime.NewRange(day(2026, 8, 28), day(2026, 8, 29))
	next := datetime.NewRange(day(2027, 1, 4), day(2027, 1, 8))
	open := datetime.NewRange(day(2027, 3, 1), datetime.DateTime{})

	tests := []struct {
		name   string
		update func(db *gorm.DB) error
		want   datetime.Range
	}{
		{"Save", func(db *gorm.DB) error {
			var s gormShift
			if err := db.First(&s, 1).Error; err != nil {
				return err
			}
			s.When = slot{next}
			return db.Save(&s).Error
		}, next},
		{"Update", func(db *gorm.DB) error {
			return db.Model(&gormShift{ID: 1}).Update("when", slot{next}).Error
		}, next},
		{"Update from a pointer", func(db *gorm.DB) error {
			return db.Model(&gormShift{ID: 1}).Update("when", &slot{next}).Error
		}, next},
		{"Updates with a map", func(db *gorm.DB) error {
			return db.Model(&gormShift{ID: 1}).Updates(map[string]any{"when": slot{next}}).Error
		}, next},
		{"Updates with a struct", func(db *gorm.DB) error {
			return db.Model(&gormShift{ID: 1}).Updates(gormShift{When: slot{next}}).Error
		}, next},
		{"Update to a span with no end", func(db *gorm.DB) error {
			return db.Model(&gormShift{ID: 1}).Update("when", slot{open}).Error
		}, open},
		{"Updates with a struct to a span with no end", func(db *gorm.DB) error {
			// The span is not zero, so GORM writes it; a zero NULL key it would
			// leave out, keeping old's end key.
			return db.Model(&gormShift{ID: 1}).Updates(gormShift{When: slot{open}}).Error
		}, open},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := gormShifted(t, old)
			if err := tc.update(db); err != nil {
				t.Fatalf("update: %v", err)
			}
			checkShift(t, db, tc.want)
		})
	}
}

// TestGORMUpdateFuncRefuses checks that UpdateFunc refuses a value of a type
// other than its own, and NULL where a key cannot hold it, leaving the row as
// it was.
func TestGORMUpdateFuncRefuses(t *testing.T) {
	den := mustZone(t, "America/Denver")
	d := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: den})
	old := datetime.NewRange(d, datetime.DateTime{})

	tests := []struct {
		name   string
		update func(db *gorm.DB) error
		want   string
	}{
		{"Update from a DateTime", func(db *gorm.DB) error {
			return db.Model(&gormShift{ID: 1}).Update("when", d).Error
		}, "update it from a gormkey_test.slot"},
		{"Update to nil", func(db *gorm.DB) error {
			// NULL, whose key start_key, a SortKey, cannot hold.
			return db.Model(&gormShift{ID: 1}).Update("when", nil).Error
		}, "StartKey, a datetime.SortKey, cannot hold"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := gormShifted(t, old)
			err := tc.update(db)
			if err == nil {
				t.Fatalf("the update was not refused")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
			checkShift(t, db, old)
		})
	}
}
