package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.calculate sets fields to the result of an expression for every record, e.g. a
// total from price and quantity. Fields are calculated in their order, so a later field
// can use an earlier one.
var calculateDefinition = transform.Definition{
	Parallel:     true,
	Type:         "core.calculate",
	RecordErrors: true,
	Category:     transform.CategoryTransform,
	Reach:        action.Inside,
	Label:        "Calculate",
	Description:  "Sets fields for every record: a copy of another field, a fixed value, a default or a calculated value",
	Example:      "fields:\n  - { name: total, value: \"{{ record.price * record.quantity }}\" }\n  - { name: label, value: \"{{ upper(record.name) }}: {{ record.total }}\" }\n",
	Config:       calculate{},
	New:          newCalculate,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "<fields[].name>", Type: "any", Description: "The result, with the type of the expression; text around {{ … }} gives text"}},
		Records: "Passes every record on with the fields set, in their order.",
		Errors:  "A record for which an expression cannot be evaluated goes unchanged to the error link; without one, the pipeline stops.",
	},
}

type calculate struct {
	Fields []calculateField `json:"fields" doc:"Fields to calculate, in this order: a later field can use an earlier one" schema:"required"`

	// exprs are the expressions of the fields; nil for a fixed value (in fixed).
	exprs []*transform.Expression
	fixed []any
}

type calculateField struct {
	Name  string `json:"name" doc:"Name of the field; an existing field of the same name gets the new value" schema:"required,format=runnel-new-field,example=total"`
	Value string `json:"value" doc:"Value of the field: an expression in {{ … }} evaluated for every record, e.g. {{ record.price * record.quantity }}; text around {{ … }} makes the result a text; without {{ … }} a fixed value (a number, true, false or a text)" schema:"required,format=runnel-text,example={{ record.price * record.quantity }},expressions"`
}

func newCalculate(with map[string]any) (transform.Transform, error) {
	t := &calculate{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if len(t.Fields) == 0 {
		return nil, errors.New("fields: list at least one field")
	}
	t.exprs = make([]*transform.Expression, len(t.Fields))
	t.fixed = make([]any, len(t.Fields))
	for i, f := range t.Fields {
		if f.Name == "" {
			return nil, fmt.Errorf("fields[%d]: every field needs a name", i)
		}
		if !expr.Contains(f.Value) {
			t.fixed[i] = fixedValue(f.Value)
			continue
		}
		e, err := transform.CompileExpression(f.Value)
		if err != nil {
			return nil, fmt.Errorf("fields[%d] (%s): %w", i, f.Name, err)
		}
		t.exprs[i] = e
	}
	return t, nil
}

// Init checks the fields the expressions read (except those calculated before) and adds
// the calculated fields with the type known before the run: that of a fixed value, a text
// for text around {{ … }}, the type of the field for a copy ({{ record.other }});
// otherwise the type is known only when the pipeline runs.
func (t *calculate) Init(ic *transform.InitContext) (record.Schema, error) {
	s := ic.In
	calculated := map[string]bool{}
	for i, f := range t.Fields {
		if t.exprs[i] == nil {
			if looksLikeExpression(f.Value) {
				ic.Warn(fmt.Sprintf("fields[%d].value", i), fmt.Sprintf("%q is a fixed text; write {{ %s }} to calculate it for every record", f.Value, strings.TrimSpace(f.Value)))
			}
			calculated[f.Name] = true
			s = s.With(f.Name, record.TypeOf(t.fixed[i]))
			continue
		}
		for _, name := range t.exprs[i].Fields() {
			if !calculated[name] {
				ic.Use(name, fmt.Sprintf("fields[%d].value", i))
			}
		}
		calculated[f.Name] = true
		s = s.With(f.Name, t.exprs[i].Type(s))
	}
	return s, nil
}

// previous is the value a field had before it was calculated, to restore the record when
// a later field fails: the error link gets the record as it came in.
type previous struct {
	value  any
	exists bool
}

func (t *calculate) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	var n, failed int64
	before := make([]previous, len(t.Fields))
	for b := range in {
		for _, r := range b {
			n++
			if field, err := t.apply(ctx, out, &r, before); err != nil {
				failed++
				if err := out.Fail(r, field, fmt.Errorf("record %d, field %q: %w", n, field, err)); err != nil {
					return err
				}
				continue
			}
			if err := out.Emit(r); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if failed > 0 {
		out.Logf(slog.LevelInfo, "calculated %d of %d records, %d with errors", n-failed, n, failed)
	}
	return nil
}

// apply calculates the fields of r in their order. If one fails, it returns its name and
// r as it came in; before keeps the earlier values for that.
func (t *calculate) apply(ctx context.Context, out *transform.Output, r *record.Record, before []previous) (string, error) {
	for i, f := range t.Fields {
		if t.exprs[i] == nil {
			before[i].value, before[i].exists = r.Get(f.Name)
			r.Set(f.Name, t.fixed[i])
			continue
		}
		v, err := t.exprs[i].Value(ctx, out, *r)
		if err == nil {
			v, err = record.Normalize(v)
		}
		if err != nil {
			t.restore(r, before[:i])
			return f.Name, err
		}
		before[i].value, before[i].exists = r.Get(f.Name)
		r.Set(f.Name, v)
	}
	return "", nil
}

// restore sets the fields calculated before back to their earlier values, the last first.
func (t *calculate) restore(r *record.Record, before []previous) {
	for j, b := range slices.Backward(before) {
		if b.exists {
			r.Set(t.Fields[j].Name, b.value)
		} else {
			r.Delete(t.Fields[j].Name)
		}
	}
}

// fixedValue is the value of a field without {{ … }}: a whole number, a decimal number
// with a dot, true or false, otherwise the text as written. Numbers with a leading zero
// (e.g. a postcode 01067) stay text.
func fixedValue(text string) any {
	s := strings.TrimSpace(text)
	switch {
	case s == "true":
		return true
	case s == "false":
		return false
	case s == "" || s != text || (len(s) > 1 && s[0] == '0' && s[1] != '.') || strings.HasPrefix(s, "-0") && len(s) > 2 && s[2] != '.':
		return text
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if d, err := decimal.NewFromString(s); err == nil && strings.Contains(s, ".") && !strings.ContainsAny(s, "eE") {
		return d
	}
	return text
}

// looksLikeExpression reports whether a fixed text would be a valid expression that
// reads a value, e.g. record.price * 2: until S65 such a value was calculated, so the
// file was probably written for that.
func looksLikeExpression(text string) bool {
	if _, ok := fixedValue(text).(string); !ok {
		return false
	}
	tpl, err := expr.Compile("{{ "+text+" }}", expr.RecordRoots)
	if err != nil {
		return false
	}
	for _, root := range expr.RecordRoots {
		if len(tpl.Members(root)) > 0 {
			return true
		}
	}
	return strings.Contains(text, "(")
}
