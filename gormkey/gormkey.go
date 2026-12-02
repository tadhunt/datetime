// Package gormkey keeps a datetime.SortKey column in step with the column it is
// the key of, in a GORM model.
//
// A table that sorts or filters by a DateTime stores the value and its key side
// by side, and every write has to set both, since SQL cannot compute a key. In a
// GORM model, BeforeCreate sets the key from the value, and BeforeUpdate calls
// Update, which covers the updates that write only some columns:
//
//	type Event struct {
//		ID       int
//		Start    datetime.DateTime `gorm:"not null"`
//		StartKey datetime.SortKey  `gorm:"not null;index"`
//	}
//
//	func (e *Event) BeforeCreate(*gorm.DB) error {
//		e.StartKey = e.Start.SortKey()
//		return nil
//	}
//
//	func (e *Event) BeforeUpdate(tx *gorm.DB) error {
//		return gormkey.Update(tx.Statement, "Start", "StartKey")
//	}
//
// A model with several DateTime columns calls Update once for each. A nullable
// column is a sql.Null[DateTime] beside a sql.Null[SortKey], and Update writes
// NULL to the key where an update writes NULL to the value.
//
// A column of the caller's own type, such as one holding a Range, is kept by
// UpdateFunc instead, with a key the caller's type computes.
//
// It works through hooks, so whatever skips hooks skips it: UpdateColumn,
// UpdateColumns, a session with SkipHooks, and raw SQL. A writer there sets both
// columns itself.
//
// Which columns an update writes is decided by GORM's own rules, which Update
// mirrors as of GORM v1.31.0. Its tests pin that version, and fail if a later one
// decides differently for any form of update they cover.
package gormkey

import (
	"database/sql"
	"fmt"
	"reflect"

	"github.com/tadhunt/datetime"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Update makes an update that writes the DateTime field named value write that
// value's key to the SortKey field named key as well, whatever form the update
// takes: Save, Update, or Updates with a map or a struct. It computes the key
// itself, so a key the caller passed is replaced rather than trusted. An update
// that does not write the value is left alone.
//
// The value may be written as a DateTime, a sql.Null[DateTime], or a pointer to
// either. An update that writes NULL to it, as an invalid sql.Null, a nil
// pointer or nil itself, writes NULL to the key, which is then a
// sql.Null[SortKey].
//
// It refuses the update, by returning an error for the hook to return, where it
// cannot do that: where the value written is none of those, as with gorm.Expr
// or raw JSON; where it is NULL and the key field is a SortKey, which cannot
// hold NULL; where Select or Omit leaves out the key column; and where the
// update is a struct of a type other than the model's. GORM's SetColumn writes
// through the model's field positions, so on another type it panics or sets the
// wrong field; such an update is written with the model's type or a map
// instead.
//
// Call it from BeforeUpdate, with the statement the hook is given.
func Update(stmt *gorm.Statement, value, key string) error {
	return UpdateFunc(stmt, value, key, datetime.DateTime.SortKey)
}

// UpdateFunc is Update for a field of the caller's own type T, whose key keyOf
// computes. A Range has no key, because which end orders a span is the caller's
// choice. A type holding one makes that choice in a method, and the hook names
// it:
//
//	type Slot struct{ span datetime.Range } // with Value and Scan
//
//	func (s Slot) StartKey() datetime.SortKey { return s.span.Start().SortKey() }
//
//	func (sh *Shift) BeforeUpdate(tx *gorm.DB) error {
//		return gormkey.UpdateFunc(tx.Statement, "Slot", "StartKey", Slot.StartKey)
//	}
//
// One field can be the value of several keys, one call each, such as a key for
// each end. keyOf returns nil for a value that has no key, such as a span with
// no end, and that key is written as NULL.
//
// The value may be written as a T, a sql.Null[T], or a pointer to either, and
// NULL written any way, nil included, has the key NULL. Otherwise UpdateFunc
// refuses what Update refuses; Update is UpdateFunc with DateTime.SortKey.
//
// T reaches its column through its own Value and Scan methods, as DateTime
// does. A field with a GORM serializer is refused on every update, since GORM
// hands the hook the serializer rather than the value it holds.
func UpdateFunc[T any](stmt *gorm.Statement, value, key string, keyOf func(T) datetime.SortKey) error {
	if stmt.Schema == nil {
		return fmt.Errorf("gormkey: the statement has no model")
	}
	valueField, keyField := stmt.Schema.LookUpField(value), stmt.Schema.LookUpField(key)
	switch {
	case valueField == nil:
		return fmt.Errorf("gormkey: %s has no field %s", stmt.Schema.Name, value)
	case keyField == nil:
		return fmt.Errorf("gormkey: %s has no field %s", stmt.Schema.Name, key)
	case valueField.Serializer != nil:
		return fmt.Errorf("gormkey: %s has a GORM serializer, which hides its value from the hook; give its type Value and Scan methods instead", value)
	}

	v, ok := updatedValue(stmt, valueField)
	if !ok {
		return nil
	}
	k, ok := keyOfWritten(v, keyOf)
	if !ok {
		return fmt.Errorf("gormkey: %s is updated from a %T, whose sort key cannot be computed; update it from a %s", value, v, reflect.TypeFor[T]())
	}
	nullable := keyField.FieldType == nullSortKey
	if k == nil && !nullable {
		return fmt.Errorf("gormkey: %s is updated to a value whose key is NULL, which %s, a %s, cannot hold", value, key, keyField.FieldType)
	}

	if allowed, _ := selectedForUpdate(stmt, keyField); !allowed {
		return fmt.Errorf("gormkey: %s is updated, but Select or Omit leaves out %s", value, keyField.DBName)
	}
	if m, ok := stmt.Dest.(map[string]any); ok {
		// One spelling only, or the column is assigned twice and the caller's
		// key, coming last, wins.
		delete(m, keyField.Name)
		delete(m, keyField.DBName)
	} else if t := reflect.Indirect(reflect.ValueOf(stmt.Dest)).Type(); t != stmt.Schema.ModelType {
		return fmt.Errorf("gormkey: %s is updated from a %s, to which the key cannot be added; update with a %s or a map",
			value, t, stmt.Schema.ModelType)
	}
	if nullable {
		n := sql.Null[datetime.SortKey]{V: k, Valid: k != nil}
		if k == nil {
			// Empty rather than nil, so that the field is not zero. An update
			// from a struct leaves out zero fields, and would keep the key this
			// NULL replaces wherever the value writing NULL is not zero itself:
			// an invalid sql.Null holding a V, or a span with no end.
			n.V = datetime.SortKey{}
		}
		stmt.SetColumn(keyField.Name, n)
	} else {
		stmt.SetColumn(keyField.Name, k)
	}
	return nil
}

var nullSortKey = reflect.TypeFor[sql.Null[datetime.SortKey]]()

// keyOfWritten returns the key of v, a value an update writes: keyOf's key for
// a T, and nil, for NULL, where v writes NULL. It reports false for a v of any
// other type.
func keyOfWritten[T any](v any, keyOf func(T) datetime.SortKey) (datetime.SortKey, bool) {
	switch v := v.(type) {
	case nil:
		return nil, true
	case T:
		return keyOf(v), true
	case *T:
		if v == nil {
			return nil, true
		}
		return keyOf(*v), true
	case sql.Null[T]:
		if !v.Valid {
			return nil, true
		}
		return keyOf(v.V), true
	case *sql.Null[T]:
		if v == nil || !v.Valid {
			return nil, true
		}
		return keyOf(v.V), true
	}
	return nil, false
}

// updatedValue returns the value an update writes to field, and whether it
// writes one at all, deciding as GORM's ConvertToAssignments does: a map writes
// the keys it holds, by field or by column name; a struct writes its non-zero
// fields and any Select names; Select and Omit narrow both. Save selects every
// field.
//
// It reads the update rather than calling ConvertToAssignments, which adds the
// WHERE clause and copies values onto the model as it goes, and would do both
// twice.
//
// It does not use Statement.Changed, which compares the update with the model
// passed to Model rather than with the row: a model already holding the new
// value reports no change though the update writes one.
func updatedValue(stmt *gorm.Statement, field *schema.Field) (any, bool) {
	allowed, explicit := selectedForUpdate(stmt, field)
	if !allowed {
		return nil, false
	}

	if m, ok := stmt.Dest.(map[string]any); ok {
		for _, k := range []string{field.Name, field.DBName} {
			if v, ok := m[k]; ok {
				return v, true
			}
		}
		return nil, false
	}

	dest := reflect.Indirect(reflect.ValueOf(stmt.Dest))
	if dest.Kind() != reflect.Struct {
		return nil, false
	}
	destSchema := stmt.Schema
	if ds := (&gorm.Statement{DB: stmt.DB}); ds.Parse(stmt.Dest) == nil {
		destSchema = ds.Schema
	}
	destField := destSchema.LookUpField(field.DBName)
	if destField == nil {
		return nil, false
	}
	v, zero := destField.ValueOf(stmt.Context, dest)
	if zero && !explicit {
		return nil, false
	}
	return v, true
}

// selectedForUpdate reports whether Select and Omit let an update write field,
// and whether Select names it.
func selectedForUpdate(stmt *gorm.Statement, field *schema.Field) (allowed, explicit bool) {
	cols, restricted := stmt.SelectAndOmitColumns(false, true)
	v, listed := cols[field.DBName]
	return (listed && v) || (!listed && !restricted), listed && v
}
