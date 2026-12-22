package testrun

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/record"
)

// toSchema converts test data for a replaced input into the schema of its output: the
// fields of the schema first, in its order, with values in their types; a field
// missing from a record is null. Other fields are an error in a closed schema and
// follow as they are in an open one.
func toSchema(d data, s record.Schema) ([]record.Record, error) {
	out := make([]record.Record, len(d.records))
	for i, in := range d.records {
		rec := record.Make(max(len(s.Fields), in.Len()))
		for _, f := range s.Fields {
			v, _ := in.Get(f.Name)
			c, err := convert(v, f.Type)
			if err != nil {
				return nil, fmt.Errorf("record %d, field %s: %w", i+1, f.Name, err)
			}
			rec.Set(f.Name, c)
		}
		for _, f := range in.Fields() {
			if _, known := s.Field(f.Name); known {
				continue
			}
			if !s.Open {
				return nil, fmt.Errorf("record %d: field %s is not in the output of the transform (fields: %v)", i+1, f.Name, s.Names())
			}
			rec.Set(f.Name, f.Value)
		}
		out[i] = rec
	}
	return out, nil
}

// convert converts a value of test data to a type of a schema; texts (from CSV) are
// read like core.convert reads them, JSON values from their text.
func convert(v any, typ record.Type) (any, error) {
	if v == nil || typ == record.Unknown || record.TypeOf(v) == typ {
		return v, nil
	}
	switch typ {
	case record.JSON:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected a list or an object, got %v", v)
		}
		var j any
		if err := json.Unmarshal([]byte(s), &j); err != nil {
			return nil, fmt.Errorf("expected JSON: %w", err)
		}
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber() // whole numbers keep all digits
		if err := dec.Decode(&j); err != nil {
			return nil, fmt.Errorf("expected JSON: %w", err)
		}
		return record.Normalize(j)
	case record.Binary:
		if s, ok := v.(string); ok {
			return []byte(s), nil
		}
		return nil, fmt.Errorf("expected a text for binary data, got %v", v)
	}
	c, err := format.New(typ, "")
	if err != nil {
		return nil, err
	}
	return c.Convert(v)
}
