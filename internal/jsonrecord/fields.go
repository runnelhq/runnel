package jsonrecord

import (
	"errors"
	"fmt"

	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/record"
)

// Field is an entry of fields:: its name in the record, where it comes from
// in the JSON object, and its type.
type Field struct {
	Name string `json:"name" doc:"Name of the field" schema:"required,format=runnel-new-field,example=amount"`
	// From is a path into nested objects, e.g. address.city.
	From   string `json:"from" doc:"Where the value is in the object, with dots for nested objects, e.g. address.city; empty: the key of the same name"`
	Type   string `json:"type" doc:"Type of the value; empty: as in the file (numbers, text, true/false, lists and objects)" schema:"enum=string|int|decimal|float|bool|date|datetime|json"`
	Format string `json:"format" doc:"For values given as text: number pattern like #.##0,00 or date pattern like dd.MM.yyyy" schema:"example=dd.MM.yyyy"`
}

// Fields are the checked fields of a transform; without any, records stay as they are.
type Fields struct {
	list   []Field
	codecs []format.Codec
}

// NewFields checks the fields of a configuration.
func NewFields(list []Field) (Fields, error) {
	out := Fields{list: list}
	seen := map[string]bool{}
	for _, f := range list {
		if f.Name == "" {
			return Fields{}, errors.New("fields: every field needs a name")
		}
		if seen[f.Name] {
			return Fields{}, fmt.Errorf("fields: the field %q is listed twice", f.Name)
		}
		seen[f.Name] = true
		typ := record.Type(f.Type)
		if f.Type == "" {
			typ = record.Unknown
		}
		c, err := format.New(typ, f.Format)
		if err != nil {
			return Fields{}, fmt.Errorf("field %q: %w", f.Name, err)
		}
		if f.Type == "" {
			c = format.Codec{} // keep the value as it is
		}
		out.codecs = append(out.codecs, c)
	}
	return out, nil
}

// Schema is closed with the types of the fields (as read when no type is given);
// without fields open, as the keys are only known when reading.
func (fs Fields) Schema() record.Schema {
	if len(fs.list) == 0 {
		return record.Schema{Open: true}
	}
	var s record.Schema
	for i, f := range fs.list {
		typ := record.Unknown
		if f.Type != "" {
			typ = fs.codecs[i].Type()
		}
		s = s.With(f.Name, typ)
	}
	return s
}

// Convert brings a value into the type of field i, e.g. a default.
func (fs Fields) Convert(i int, v any) (any, error) {
	if fs.list[i].Type == "" {
		return v, nil
	}
	return fs.codecs[i].Convert(v)
}

// Present reports for each field whether r has a value at its path, also an empty one.
func (fs Fields) Present(r record.Record) []bool {
	out := make([]bool, len(fs.list))
	for i, f := range fs.list {
		_, out[i] = lookup(r, f.path())
	}
	return out
}

func (f Field) path() string {
	if f.From == "" {
		return f.Name
	}
	return f.From
}

// Select keeps the fields, in their order and converted to their types; without fields
// the record stays as it is. An error comes with the name of its field.
func (fs Fields) Select(r record.Record) (record.Record, string, error) {
	if len(fs.list) == 0 {
		return r, "", nil
	}
	fields := make([]record.Field, len(fs.list))
	for i, f := range fs.list {
		v, _ := lookup(r, f.path())
		v, err := fs.Convert(i, v)
		if err != nil {
			return record.Record{}, f.Name, err
		}
		fields[i] = record.Field{Name: f.Name, Value: v}
	}
	return record.FromFields(fields), "", nil
}
