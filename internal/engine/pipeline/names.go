package pipeline

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// nameFormats are the formats of fields that name a field of the records (S83).
var nameFormats = []string{schema.FormatField, schema.FormatInfoField, schema.FormatNewField}

// nameValues returns what an expression in a field name sees (expr.NameRoots); nil without
// a scope (runnel validate), when the names are only checked.
func nameValues(p *model.Pipeline, scope *vars.Scope) map[string]any {
	if scope == nil {
		return nil
	}
	variables, params := model.ExprValues(scope, p.Parameters)
	return map[string]any{"vars": variables, "params": params, "env": model.Environ()}
}

// namePaths returns the paths of the fields of typ that name a field of the records, e.g.
// [fields * name] for core.calculate; "*" stands for every item of a list.
func namePaths(reg *transform.Registry, typ string) [][]string {
	d, ok := reg.Descriptor(typ)
	if !ok || d.Schema == nil {
		return nil
	}
	var out [][]string
	for _, f := range nameFormats {
		out = append(out, d.Schema.Paths(f)...)
	}
	return out
}

// expandNames evaluates the expressions {{ … }} in the fields that name a field of the
// records (S83) once, before the transforms are created: the names must be known before
// the schemas of the links are derived. They may use vars, params and env (values); with
// nil values (runnel validate, the editor) they are only checked and stay as they are.
// Only expressions written in the file (orig, before ${…} was resolved) are evaluated,
// and a name with {{ … }} must not contain ${…}: a value of a variable or parameter
// with {{ … }} stays text, so that a value from outside (e.g. a request) cannot read
// other values. with is not changed; a changed configuration is a copy.
func expandNames(with, orig map[string]any, paths [][]string, values map[string]any) (map[string]any, error) {
	out := with
	for _, p := range paths {
		v, _, err := expandNameAt(out, orig, p, "", values)
		if err != nil {
			return nil, err
		}
		out = v.(map[string]any)
	}
	return out, nil
}

// expandNameAt evaluates the names at path in v, orig is the same place in the file;
// field is the position of v, e.g. fields[0]. It returns v, or a copy where a name
// changed (changed).
func expandNameAt(v, orig any, path []string, field string, values map[string]any) (_ any, changed bool, _ error) {
	if len(path) == 0 {
		o, ok := orig.(string)
		if !ok || !expr.Contains(o) {
			return v, false, nil
		}
		name, err := evalName(field, o, values)
		if err != nil || values == nil {
			return v, false, err
		}
		return name, true, nil
	}
	switch x := v.(type) {
	case map[string]any:
		e, ok := x[path[0]]
		if !ok {
			return v, false, nil
		}
		o, _ := orig.(map[string]any)
		n, changed, err := expandNameAt(e, o[path[0]], path[1:], join(field, path[0]), values)
		if err != nil || !changed {
			return v, false, err
		}
		c := maps.Clone(x)
		c[path[0]] = n
		return c, true, nil
	case []any:
		if path[0] != "*" {
			return v, false, nil
		}
		o, _ := orig.([]any)
		return expandNamesIn(x, o, path[1:], field, values)
	}
	return v, false, nil
}

// expandNamesIn is expandNameAt for each entry of a list; path is that below the entries.
func expandNamesIn(list, orig []any, path []string, field string, values map[string]any) (_ any, changed bool, _ error) {
	out := list
	for i, e := range list {
		var oe any
		if i < len(orig) {
			oe = orig[i]
		}
		n, c, err := expandNameAt(e, oe, path, field+"["+strconv.Itoa(i)+"]", values)
		if err != nil {
			return list, false, err
		}
		if !c {
			continue
		}
		if !changed {
			out, changed = slices.Clone(list), true
		}
		out[i] = n
	}
	return out, changed, nil
}

func join(field, name string) string {
	if field == "" {
		return name
	}
	return field + "." + name
}

// evalName evaluates the name s of field as written in the file; with nil values it is
// only checked.
func evalName(field, s string, values map[string]any) (string, error) {
	fail := func(err error) (string, error) { return "", &transform.FieldError{Field: field, Err: err} }
	if strings.Contains(s, "${") {
		return fail(fmt.Errorf("%s: use either {{ … }} or ${…} in a field name; in an expression, write vars.NAME instead of ${NAME}", field))
	}
	tpl, err := expr.Compile(s, expr.NameRoots)
	if err != nil {
		return fail(nameError(field, s, err))
	}
	if values == nil {
		return s, nil
	}
	v, err := tpl.Eval(context.Background(), values)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", field, err))
	}
	name := expr.Format(v)
	switch {
	case strings.TrimSpace(name) == "":
		return fail(fmt.Errorf("%s: %q gives an empty name", field, s))
	case strings.ContainsFunc(name, unicode.IsControl):
		return fail(fmt.Errorf("%s: %q gives %q, which contains a line break or another control character", field, s, name))
	}
	return name, nil
}

// nameError explains an expression that uses a name other than vars, params and env.
func nameError(field, s string, err error) error {
	if expr.Check(s, expr.RecordRoots) == nil {
		return fmt.Errorf("%s: a field name is fixed before the run and cannot use record, run or transform; use params, vars or env", field)
	}
	return fmt.Errorf("%s: %w", field, err)
}
