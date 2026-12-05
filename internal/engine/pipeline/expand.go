package pipeline

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// asText writes numbers and booleans as text where the schema of the transform expects
// text, e.g. "rows: 100" for a field that may also hold "${ROWS}" (like the workflow engine).
func asText(with map[string]any, reg *transform.Registry, typ string) map[string]any {
	d, ok := reg.Descriptor(typ)
	if !ok || d.Schema == nil || with == nil {
		return with
	}
	out := maps.Clone(with)
	for _, p := range d.Schema.Properties {
		switch v := out[p.Name].(type) {
		case string, nil, map[string]any, []any:
		default:
			if p.Schema.Type == "string" {
				out[p.Name] = expr.Format(v)
			}
		}
	}
	return out
}

// fieldsWith returns the fields of a transform type with one of the formats, e.g. the
// fields for secrets or SQL statements (ADR 0022).
func fieldsWith(reg *transform.Registry, typ string, formats ...string) map[string]bool {
	d, ok := reg.Descriptor(typ)
	if !ok || d.Schema == nil {
		return nil
	}
	var out map[string]bool
	for _, p := range d.Schema.Properties {
		if slices.Contains(formats, p.Schema.Format) {
			if out == nil {
				out = map[string]bool{}
			}
			out[p.Name] = true
		}
	}
	return out
}

// expandWith is expand with the fields for secrets resolved by ExpandSecret, the SQL
// statements and scripts (literal) passed as written – their values come as parameters
// – and the values for a script (params, ADR 0028): one with ${secret:…} like a field
// for a secret, the others like any value. The texts at the paths tmpl are evaluated as
// expressions by the transform; they are resolved by ExpandTemplate (K22).
func expandWith(v map[string]any, scope *vars.Scope, secret, literal, params map[string]bool, tmpl [][]string) (map[string]any, error) {
	if scope == nil || v == nil {
		return v, nil
	}
	rest := maps.Clone(v)
	resolved := map[string]any{}
	for k := range literal {
		if x, ok := v[k]; ok {
			resolved[k] = x
			delete(rest, k)
		}
	}
	for k := range secret {
		if s, ok := v[k].(string); ok {
			x, err := scope.ExpandSecret(s)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			resolved[k] = x
			delete(rest, k)
		}
	}
	for k := range params {
		m, ok := v[k].(map[string]any)
		if !ok {
			continue
		}
		e := make(map[string]any, len(m))
		for name, x := range m {
			var err error
			if s, isText := x.(string); isText && strings.Contains(s, "${secret:") {
				e[name], err = scope.ExpandSecret(s)
			} else {
				e[name], err = expandValue(x, scope, nil, nil)
			}
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", k, name, err)
			}
		}
		resolved[k] = e
		delete(rest, k)
	}
	out, err := expandValue(rest, scope, nil, tmpl)
	if err != nil {
		return nil, err
	}
	m := out.(map[string]any)
	maps.Copy(m, resolved)
	return m, nil
}

// expand resolves ${…} references in the configuration; without a scope it stays as it is.
func expand(v map[string]any, scope *vars.Scope) (map[string]any, error) {
	if scope == nil || v == nil {
		return v, nil
	}
	out, err := expandValue(v, scope, nil, nil)
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// expandValue resolves the ${…} references of v at path at; a text at one of the paths
// tmpl ("*" for every item of a list), or inside such a value (e.g. the value of
// core.constant), by ExpandTemplate.
func expandValue(v any, scope *vars.Scope, at []string, tmpl [][]string) (any, error) {
	return expandAt(v, scope, at, tmpl, false)
}

func expandAt(v any, scope *vars.Scope, at []string, tmpl [][]string, template bool) (any, error) {
	if !template && len(at) > 0 && slices.ContainsFunc(tmpl, func(p []string) bool { return slices.Equal(p, at) }) {
		template = true
	}
	switch v := v.(type) {
	case string:
		if template {
			return scope.ExpandTemplate(v)
		}
		return scope.Expand(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			x, err := expandAt(e, scope, append(slices.Clip(at), k), tmpl, template)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			out[k] = x
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			x, err := expandAt(e, scope, append(slices.Clip(at), "*"), tmpl, template)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out[i] = x
		}
		return out, nil
	}
	return v, nil
}

// expressionPaths returns the paths of the texts of a transform type that the transform
// evaluates as expressions (option expressions in its schema).
func expressionPaths(reg *transform.Registry, typ string) [][]string {
	d, ok := reg.Descriptor(typ)
	if !ok || d.Schema == nil {
		return nil
	}
	return d.Schema.ExpressionPaths()
}

// ExpandConfig resolves the ${…} references in the configuration of a transform as
// Prepare does, e.g. for "Detect fields" in the editor (S46).
func ExpandConfig(with map[string]any, scope *vars.Scope) (map[string]any, error) {
	return expand(with, scope)
}
