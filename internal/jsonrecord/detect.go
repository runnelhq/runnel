package jsonrecord

import (
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// sampleValues is the number of values per field shown with a proposal.
const sampleValues = 5

// Detector proposes fields from the first records (S46): their keys in the order they
// appear, with the type of their values: numbers, true/false, lists and objects as read,
// text with a type and format proposed by format.Propose (dates, numbers written as text).
type Detector struct {
	names  []string
	values map[string][]any
	lines  []int
}

// Add takes the next record as it was read; line is its line in the file, 0 without one.
func (d *Detector) Add(r record.Record, line int) {
	if d.values == nil {
		d.values = map[string][]any{}
	}
	for _, f := range r.Fields() {
		if _, ok := d.values[f.Name]; !ok {
			d.names = append(d.names, f.Name)
			d.values[f.Name] = make([]any, len(d.lines)) // empty in the records before
		}
	}
	d.lines = append(d.lines, line)
	for _, name := range d.names {
		v, _ := r.Get(name)
		d.values[name] = append(d.values[name], v)
	}
}

// Fields returns the proposals.
func (d *Detector) Fields() []transform.DetectedField {
	var out []transform.DetectedField
	for _, name := range d.names {
		out = append(out, propose(name, d.values[name], d.lines))
	}
	return out
}

// propose proposes the type of a key from its values.
func propose(name string, values []any, lines []int) transform.DetectedField {
	f := transform.DetectedField{Name: name}
	kinds := map[string]bool{}
	var texts []string
	var textLines []int
	for i, v := range values {
		if len(f.Values) < sampleValues {
			f.Values = append(f.Values, expr.Format(v))
		}
		switch v := v.(type) {
		case nil:
		case string:
			kinds["text"] = true
			texts = append(texts, v)
			if lines[i] > 0 {
				textLines = append(textLines, lines[i])
			}
		case int64:
			kinds["int"] = true
		case bool:
			kinds["bool"] = true
		case map[string]any, []any:
			kinds["json"] = true
		default:
			kinds["decimal"] = true
		}
	}
	switch {
	case len(kinds) == 0:
		f.Type = string(record.String)
		f.Note = "only empty values; kept as text"
	case len(kinds) == 1 && kinds["text"]:
		if len(textLines) != len(texts) {
			textLines = nil
		}
		p := format.Propose(texts, textLines)
		f.Type, f.Format, f.Note, f.Warning = string(p.Type), p.Format, p.Note, p.Warning
	case len(kinds) == 1 && kinds["int"]:
		f.Type = string(record.Int)
	case len(kinds) <= 2 && (kinds["int"] || kinds["decimal"]) && !kinds["text"] && !kinds["bool"] && !kinds["json"]:
		f.Type = string(record.Decimal)
	case len(kinds) == 1 && kinds["bool"]:
		f.Type = string(record.Bool)
	case len(kinds) == 1 && kinds["json"]:
		f.Type = string(record.JSON)
		f.Note = "lists or objects; read single values with from: and a path like address.city"
	default:
		f.Type = string(record.String)
		f.Note = "values of different kinds; kept as text"
		f.Warning = true
	}
	return f
}
