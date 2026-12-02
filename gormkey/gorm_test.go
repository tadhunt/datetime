package gormkey_test

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/tadhunt/datetime"
	"github.com/tadhunt/datetime/gormkey"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// gormEvent is the two-column form as a GORM model. Start and StartKey need no
// type tags: GORM takes a Valuer's column type from what its zero value writes,
// a string for a DateTime and bytes for a SortKey.
//
// StartKey is a SortKey rather than a []byte so that a cursor read from it binds
// as one value. See TestGORMExpandsAByteSliceCursor.
type gormEvent struct {
	ID       int                         `gorm:"primaryKey;autoIncrement:false;index:idx_gorm_events_start,priority:2"`
	Start    datetime.DateTime           `gorm:"not null"`
	StartKey datetime.SortKey            `gorm:"not null;index:idx_gorm_events_start,priority:1"`
	Ends     sql.Null[datetime.DateTime] `gorm:"type:text"`
}

// BeforeCreate sets the key. Create writes the struct it is given, so the key is
// the key of the value beside it.
func (e *gormEvent) BeforeCreate(*gorm.DB) error {
	e.StartKey = e.Start.SortKey()
	return nil
}

// BeforeUpdate keeps the key in step with the value on Save, Update and
// Updates.
func (e *gormEvent) BeforeUpdate(tx *gorm.DB) error {
	return gormkey.Update(tx.Statement, "Start", "StartKey")
}

// openGORM opens an empty database in a file of its own, migrated for
// gormEvent.
func openGORM(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "events.db")),
		&gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&gormEvent{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// gormEvents stores the corpus with each value's index as its id, leaving the
// keys to BeforeCreate.
func gormEvents(t *testing.T) (*gorm.DB, []datetime.DateTime) {
	t.Helper()
	db := openGORM(t)
	vals := sqlCorpus(t)
	events := make([]gormEvent, len(vals))
	for i, d := range vals {
		events[i] = gormEvent{ID: i, Start: d}
	}
	if err := db.CreateInBatches(events, 200).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	return db, vals
}

func gormIDs(events []gormEvent) []int {
	ids := make([]int, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	return ids
}

// TestGORMSchema checks the column types AutoMigrate chose: the key must be a
// blob, which SQLite compares bytewise, and the values text.
func TestGORMSchema(t *testing.T) {
	db := openGORM(t)
	cols, err := db.Migrator().ColumnTypes(&gormEvent{})
	if err != nil {
		t.Fatalf("column types: %v", err)
	}
	want := map[string]string{"id": "INTEGER", "start": "TEXT", "start_key": "BLOB", "ends": "TEXT"}
	for _, c := range cols {
		if w, ok := want[c.Name()]; ok {
			if got := strings.ToUpper(c.DatabaseTypeName()); got != w {
				t.Errorf("column %s is %s, want %s", c.Name(), got, w)
			}
			delete(want, c.Name())
		}
	}
	for name := range want {
		t.Errorf("no column %s", name)
	}
}

// TestGORMOrderIsCompare checks Order("start_key, id") against a stable sort by
// Compare, and that BeforeCreate wrote every key.
func TestGORMOrderIsCompare(t *testing.T) {
	db, vals := gormEvents(t)
	var events []gormEvent
	if err := db.Order("start_key, id").Find(&events).Error; err != nil {
		t.Fatalf("find: %v", err)
	}
	for _, e := range events {
		if !e.Start.Equal(vals[e.ID]) {
			t.Fatalf("id %d reads back as %s, want %s", e.ID, e.Start, vals[e.ID])
		}
		if !bytes.Equal(e.StartKey, vals[e.ID].SortKey()) {
			t.Fatalf("id %d: key reads back as %x, want %x", e.ID, e.StartKey, vals[e.ID].SortKey())
		}
	}
	checkOrder(t, vals, gormIDs(events), stableOrder(vals))
}

// TestGORMKeysetPagination pages through the table seven rows at a time.
func TestGORMKeysetPagination(t *testing.T) {
	db, vals := gormEvents(t)
	checkPages(t, vals, func(key datetime.SortKey, id int) ([]int, []datetime.SortKey) {
		q := db.Order("start_key, id").Limit(7)
		if key != nil {
			q = q.Where("(start_key, id) > (?, ?)", key, id)
		}
		var page []gormEvent
		if err := q.Find(&page).Error; err != nil {
			t.Fatalf("find: %v", err)
		}
		keys := make([]datetime.SortKey, len(page))
		for i, e := range page {
			keys[i] = e.StartKey
		}
		return gormIDs(page), keys
	})
}

// TestGORMFiltersAreCompare checks every comparison operator on the key column
// against Compare, at bounds that tie with other rows.
func TestGORMFiltersAreCompare(t *testing.T) {
	db, vals := gormEvents(t)
	checkFilters(t, vals, func(op string, key datetime.SortKey) []int {
		var ids []int
		if err := db.Model(&gormEvent{}).Where("start_key "+op+" ?", key).Order("id").Pluck("id", &ids).Error; err != nil {
			t.Fatalf("pluck: %v", err)
		}
		return ids
	})
}

// TestGORMExpandsAByteSliceCursor is why SortKey is a type. GORM expands a slice
// argument whose placeholder directly follows a parenthesis into a list, for
// IN (?), so a []byte cursor becomes sixteen values and the row comparison is
// refused. A SortKey is a driver.Valuer, which GORM binds as one value.
func TestGORMExpandsAByteSliceCursor(t *testing.T) {
	db, _ := gormEvents(t)
	key := datetime.Unknown().SortKey()
	var page []gormEvent

	err := db.Where("(start_key, id) > (?, ?)", []byte(key), 0).Find(&page).Error
	if err == nil {
		t.Fatalf("GORM bound a []byte cursor as one value; SortKey may no longer need to be a Valuer")
	}
	if err := db.Where("(start_key, id) > (?, ?)", key, 0).Find(&page).Error; err != nil {
		t.Errorf("a SortKey cursor: %v", err)
	}
}

// TestGORMNullable stores NULL and a value in a nullable column.
//
// Ends carries a type tag because GORM cannot infer one for sql.Null[DateTime]:
// its zero value writes NULL, so GORM looks inside the struct instead, finds a
// DateTime, looks inside that, and finds the int holding the year.
func TestGORMNullable(t *testing.T) {
	db := openGORM(t)
	den := mustZone(t, "America/Denver")
	start := mustNew(t, datetime.Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(28), Zone: den})
	end := mustNew(t, datetime.Parts{Year: ptr(2026), Month: ptr(8), Day: ptr(29), Zone: den})
	if err := db.Create([]gormEvent{
		{ID: 1, Start: start},
		{ID: 2, Start: start, Ends: sql.Null[datetime.DateTime]{V: end, Valid: true}},
	}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}

	var events []gormEvent
	if err := db.Order("id").Find(&events).Error; err != nil {
		t.Fatalf("find: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("found %d events, want 2", len(events))
	}
	if events[0].Ends.Valid {
		t.Errorf("NULL reads back as %s", events[0].Ends.V)
	}
	if !events[1].Ends.Valid || !events[1].Ends.V.Equal(end) {
		t.Errorf("ends reads back as %s (valid %t), want %s", events[1].Ends.V, events[1].Ends.Valid, end)
	}

	var n int64
	if err := db.Model(&gormEvent{}).Where("ends IS NULL").Count(&n).Error; err != nil || n != 1 {
		t.Errorf("ends IS NULL counts %d, %v; want 1", n, err)
	}
}

// startOnly and endsOnly are update values of types other than the model's,
// which GORM matches to the model's columns by name.
type startOnly struct{ Start datetime.DateTime }
type endsOnly struct{ Ends sql.Null[datetime.DateTime] }

// gormKeyed opens a table holding one event, id 1, whose start is old.
func gormKeyed(t *testing.T, old datetime.DateTime) *gorm.DB {
	t.Helper()
	db := openGORM(t)
	if err := db.Create(&gormEvent{ID: 1, Start: old}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	return db
}

// checkRow checks that event 1 holds start and start's key.
func checkRow(t *testing.T, db *gorm.DB, start datetime.DateTime) {
	t.Helper()
	var got gormEvent
	if err := db.First(&got, 1).Error; err != nil {
		t.Fatalf("first: %v", err)
	}
	if !got.Start.Equal(start) {
		t.Errorf("start is %s, want %s", got.Start, start)
	}
	if !bytes.Equal(got.StartKey, start.SortKey()) {
		t.Errorf("start_key is %x, want %x, the key of %s", got.StartKey, start.SortKey(), start)
	}
}

// TestGORMUpdatesKeepTheKey runs each form of update that writes start, and
// checks that the key followed the value, with nothing said about the key by
// the caller, or something wrong said.
func TestGORMUpdatesKeepTheKey(t *testing.T) {
	den := mustZone(t, "America/Denver")
	old := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: den})
	next := mustNew(t, datetime.Parts{Year: ptr(2027), Zone: den})
	end := mustNew(t, datetime.Parts{Year: ptr(2028), Zone: den})

	tests := []struct {
		name   string
		update func(db *gorm.DB) error
		want   datetime.DateTime // start afterwards
	}{
		{"Save", func(db *gorm.DB) error {
			var ev gormEvent
			if err := db.First(&ev, 1).Error; err != nil {
				return err
			}
			ev.Start = next
			return db.Save(&ev).Error
		}, next},
		{"Update by column name", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("start", next).Error
		}, next},
		{"Update by field name", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("Start", next).Error
		}, next},
		{"Update from a pointer", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("start", &next).Error
		}, next},
		{"Updates with a map", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(map[string]any{"start": next}).Error
		}, next},
		{"Updates with a map holding the wrong key", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(map[string]any{"start": next, "start_key": old.SortKey()}).Error
		}, next},
		{"Updates with a struct", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(gormEvent{Start: next}).Error
		}, next},
		{"Updates with a struct pointer", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(&gormEvent{Start: next}).Error
		}, next},
		{"Updates selecting both columns", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Select("start", "start_key").Updates(gormEvent{Start: next}).Error
		}, next},
		{"Update of a model already holding the new value", func(db *gorm.DB) error {
			// The case Statement.Changed reports as no change.
			var ev gormEvent
			if err := db.First(&ev, 1).Error; err != nil {
				return err
			}
			ev.Start = next
			return db.Model(&ev).Update("start", next).Error
		}, next},
		{"Update of every row a condition matches", func(db *gorm.DB) error {
			return db.Model(&gormEvent{}).Where("id = ?", 1).Update("start", next).Error
		}, next},
		{"Updates with another struct type without start", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(endsOnly{Ends: sql.Null[datetime.DateTime]{V: end, Valid: true}}).Error
		}, old},
		{"Updates omitting start", func(db *gorm.DB) error {
			// start is in the map, but Omit keeps it from being written.
			return db.Model(&gormEvent{ID: 1}).Omit("start").Updates(map[string]any{"start": next, "ends": end}).Error
		}, old},
		{"Updates with a map not writing start", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(map[string]any{"ends": end}).Error
		}, old},
		{"Updates with a struct not writing start", func(db *gorm.DB) error {
			// Start is zero, so GORM leaves it out; a key for it must not go in.
			return db.Model(&gormEvent{ID: 1}).Updates(gormEvent{Ends: sql.Null[datetime.DateTime]{V: end, Valid: true}}).Error
		}, old},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := gormKeyed(t, old)
			if err := tc.update(db); err != nil {
				t.Fatalf("update: %v", err)
			}
			checkRow(t, db, tc.want)
		})
	}
}

// TestGORMUpdatesTheKeyCannotFollow runs updates that write start in a way the
// hook cannot key, and checks that each is refused and leaves the row as it was.
func TestGORMUpdatesTheKeyCannotFollow(t *testing.T) {
	den := mustZone(t, "America/Denver")
	old := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: den})
	next := mustNew(t, datetime.Parts{Year: ptr(2027), Zone: den})

	tests := []struct {
		name   string
		update func(db *gorm.DB) error
		want   string
	}{
		{"Update from an expression", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("start", gorm.Expr("json_set(start, '$.year', 2027)")).Error
		}, "cannot be computed"},
		{"Update from raw JSON", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("start", `{"year":2027,"zone":"America/Denver"}`).Error
		}, "cannot be computed"},
		{"Update to a nil pointer", func(db *gorm.DB) error {
			// NULL, whose key start_key, a SortKey, cannot hold.
			return db.Model(&gormEvent{ID: 1}).Update("start", (*datetime.DateTime)(nil)).Error
		}, "cannot hold"},
		{"Update to nil", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("start", nil).Error
		}, "cannot hold"},
		{"Update to an invalid sql.Null", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Update("start", sql.Null[datetime.DateTime]{}).Error
		}, "cannot hold"},
		{"Updates selecting start alone", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Select("start").Updates(map[string]any{"start": next}).Error
		}, "leaves out start_key"},
		{"Updates omitting the key", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Omit("start_key").Updates(gormEvent{Start: next}).Error
		}, "leaves out start_key"},
		{"Updates with another struct type holding start", func(db *gorm.DB) error {
			// GORM's SetColumn would panic adding the key to it.
			return db.Model(&gormEvent{ID: 1}).Updates(startOnly{Start: next}).Error
		}, "update with a gormkey_test.gormEvent or a map"},
		{"Updates with an anonymous struct holding start", func(db *gorm.DB) error {
			return db.Model(&gormEvent{ID: 1}).Updates(struct{ Start datetime.DateTime }{next}).Error
		}, "update with a gormkey_test.gormEvent or a map"},
		{"Updates with neither a map nor a struct", func(db *gorm.DB) error {
			// GORM refuses it; the hook must get out of the way, not panic.
			return db.Model(&gormEvent{ID: 1}).Updates(2027).Error
		}, "unsupported data"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := gormKeyed(t, old)
			err := tc.update(db)
			if err == nil {
				t.Fatalf("the update was not refused")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
			checkRow(t, db, old)
		})
	}
}

// TestGORMUpdateColumnSkipsTheHook is the gap a hook cannot close. UpdateColumn
// exists to skip hooks, so the key stays behind; so does it under UpdateColumns,
// a session with SkipHooks, and raw SQL. Only a writer that names both columns
// keeps them in step there.
func TestGORMUpdateColumnSkipsTheHook(t *testing.T) {
	den := mustZone(t, "America/Denver")
	old := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: den})
	next := mustNew(t, datetime.Parts{Year: ptr(2027), Zone: den})
	db := gormKeyed(t, old)

	if err := db.Model(&gormEvent{ID: 1}).UpdateColumn("start", next).Error; err != nil {
		t.Fatalf("update column: %v", err)
	}
	var got gormEvent
	if err := db.First(&got, 1).Error; err != nil {
		t.Fatalf("first: %v", err)
	}
	if !got.Start.Equal(next) || !bytes.Equal(got.StartKey, old.SortKey()) {
		t.Fatalf("UpdateColumn wrote start %s, key %x; this test documents that it keeps the old key %x",
			got.Start, got.StartKey, old.SortKey())
	}
}

// misnamedEvent's hook names a field it does not have, as a typo would.
type misnamedEvent struct {
	ID       int `gorm:"primaryKey"`
	Start    datetime.DateTime
	StartKey datetime.SortKey
}

func (e *misnamedEvent) BeforeUpdate(tx *gorm.DB) error {
	return gormkey.Update(tx.Statement, "Begin", "StartKey")
}

// TestGORMUpdateNamesAMissingField checks that a hook naming a field the model
// lacks refuses every update, rather than keeping nothing in step.
func TestGORMUpdateNamesAMissingField(t *testing.T) {
	db := openGORM(t)
	if err := db.AutoMigrate(&misnamedEvent{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	d := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: mustZone(t, "America/Denver")})
	if err := db.Create(&misnamedEvent{ID: 1, Start: d, StartKey: d.SortKey()}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	err := db.Model(&misnamedEvent{ID: 1}).Update("start", d).Error
	if err == nil || !strings.Contains(err.Error(), "no field Begin") {
		t.Errorf("update = %v, want an error naming Begin", err)
	}
}

// serializedEvent stores Start through GORM's JSON serializer, which hands a
// hook the serializer in place of the field's value.
type serializedEvent struct {
	ID       int               `gorm:"primaryKey"`
	Start    datetime.DateTime `gorm:"serializer:json"`
	StartKey datetime.SortKey
}

func (e *serializedEvent) BeforeUpdate(tx *gorm.DB) error {
	return gormkey.Update(tx.Statement, "Start", "StartKey")
}

// TestGORMUpdateRefusesASerializer checks that a value field with a serializer
// refuses every update, those it would key through a map included, rather than
// keying some forms of update and refusing others.
func TestGORMUpdateRefusesASerializer(t *testing.T) {
	db := openGORM(t)
	if err := db.AutoMigrate(&serializedEvent{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	d := mustNew(t, datetime.Parts{Year: ptr(2026), Zone: mustZone(t, "America/Denver")})
	if err := db.Create(&serializedEvent{ID: 1, Start: d, StartKey: d.SortKey()}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	for name, update := range map[string]func() error{
		"Save":   func() error { return db.Save(&serializedEvent{ID: 1, Start: d}).Error },
		"Update": func() error { return db.Model(&serializedEvent{ID: 1}).Update("start", d).Error },
	} {
		if err := update(); err == nil || !strings.Contains(err.Error(), "serializer") {
			t.Errorf("%s = %v, want an error naming the serializer", name, err)
		}
	}
}

// TestUpdateRefusesMisuse covers calls no hook on a working model makes: a
// statement with no model, and a key field the model lacks.
func TestUpdateRefusesMisuse(t *testing.T) {
	if err := gormkey.Update(&gorm.Statement{}, "Start", "StartKey"); err == nil || !strings.Contains(err.Error(), "no model") {
		t.Errorf("Update on a statement with no model = %v, want an error saying so", err)
	}

	db := openGORM(t)
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(&gormEvent{}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := gormkey.Update(stmt, "Start", "Key"); err == nil || !strings.Contains(err.Error(), "no field Key") {
		t.Errorf("Update naming a missing key field = %v, want an error naming Key", err)
	}
}
