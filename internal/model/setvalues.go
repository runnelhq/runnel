package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/vars"
)

// Named values of core.set (S133a): with.values is a list like the outputs of a workflow
// (name, type, description, value). The value of an entry may use the values above it
// (root values); the action evaluates them in order. Later actions read the values as
// results.<id>.output.<name>, which is checked against the names here.

// setValues checks with.values of a core.set action at path (…with.values): names,
// types and the expressions of the values, which may use roots and the values above.
// It returns the names of the entries, for the check of results.<id>.output.<name>;
// a list that is not one is reported by the action (DecodeConfig).
func (c *workflowCheck) setValues(path, label string, v any, roots []string) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	all := setNames(list)
	roots = append(slices.Clone(roots), expr.ValuesRoot)
	seen := map[string]bool{}
	var above []string
	for i, item := range list {
		at := fmt.Sprintf("%s[%d]", path, i)
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		switch {
		case name == "":
			// Missing: reported by the action (missing required field "name").
		case !vars.ValidName(name):
			c.add(at+".name", "%s: invalid value name %q (letters, digits and _, not starting with a digit)", label, name)
		case seen[name]:
			c.add(at+".name", "%s: duplicate value %q", label, name)
		}
		seen[name] = true
		if t, ok := m["type"].(string); ok && !ValueType(t).Valid() {
			c.add(at+".type", "%s: value %q: invalid type %q (expected %s)", label, name, t, typeNames())
		}
		if text, ok := m["value"].(string); ok {
			c.setValue(at+".value", fmt.Sprintf("%s: value %q", label, name), text, roots, above, all)
		}
		for k, x := range m {
			if k != "value" {
				c.checkWith(at+"."+k, label, x, roots[:len(roots)-1])
			}
		}
		if name != "" {
			above = append(above, name)
		}
	}
	return all
}

// setNames returns the names of the entries of with.values.
func setNames(list []any) []string {
	var names []string
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if name, _ := m["name"].(string); name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

// setValue checks the value of an entry: its expressions, and that values only names
// values above it.
func (c *workflowCheck) setValue(path, label, text string, roots, above, all []string) {
	if !expr.Contains(text) {
		return
	}
	t, err := expr.CompileChecked(text, roots)
	if err != nil {
		c.add(path, "%s: %v%s", label, err, c.roots.hint(err.Error()))
		return
	}
	for _, n := range t.Members(expr.ValuesRoot) {
		switch {
		case slices.Contains(above, n):
		case slices.Contains(all, n):
			c.add(path, "%s: values.%s is not set yet; only values above it can be used", label, n)
		default:
			c.add(path, "%s: values.%s is not set%s", label, n, Suggest(n, above))
		}
	}
}

// valuesHint explains values, which only the values of core.set have.
func valuesHint(msg string) string {
	if strings.HasSuffix(msg, "unknown name "+expr.ValuesRoot) {
		return "; values is only available in the value of an entry of with.values of " + SetType
	}
	return ""
}

// exprText is a text of a workflow or composite action that may hold expressions.
type exprText struct {
	path, label, text string
}

// actionTexts returns the texts of the actions and links that may hold expressions,
// without the fields with code (CodeFields).
func actionTexts(actions []Action, links []Link) []exprText {
	var out []exprText
	for i, a := range actions {
		path := fmt.Sprintf("$.actions[%d]", i)
		label := fmt.Sprintf("action %q", a.ID)
		if a.ForEach != "" {
			out = append(out, exprText{path + ".forEach", label + " forEach", a.ForEach})
		}
		with := a.With
		if fields, ok := CodeFields[a.Type]; ok && with != nil {
			with = maps.Clone(with)
			for _, field := range fields {
				delete(with, field)
			}
		}
		out = withTexts(out, path+".with", label, with)
	}
	for i, l := range links {
		if kind, _ := l.Condition(); kind == OnExpression {
			out = append(out, exprText{fmt.Sprintf("$.links[%d].when", i), fmt.Sprintf("link #%d", i+1), l.When})
		}
	}
	return out
}

func withTexts(out []exprText, path, label string, v any) []exprText {
	switch v := v.(type) {
	case string:
		if expr.Contains(v) {
			out = append(out, exprText{path, label, v})
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = withTexts(out, path+"."+k, label, v[k])
		}
	case []any:
		for i, e := range v {
			out = withTexts(out, fmt.Sprintf("%s[%d]", path, i), label, e)
		}
	}
	return out
}

// setRefs checks the names in results.<id>.output.<name> of the core.set actions and in
// results.<id>.output.values.<name> (also found and updated) of the core.get-state
// actions with values: each must be one of their values.
func (c *workflowCheck) setRefs(texts []exprText) {
	if len(c.sets) == 0 && len(c.states) == 0 {
		return
	}
	for _, x := range texts {
		t, err := expr.CompileChecked(x.text, anyRoots)
		if err != nil {
			continue // reported by the check of the text
		}
		for _, p := range t.MemberPaths("results") {
			if len(p) < 3 || p[1] != "output" {
				continue
			}
			if names, ok := c.sets[p[0]]; ok && len(p) == 3 {
				c.setRef(x, SetType, p, names)
			}
			if names, ok := c.states[p[0]]; ok {
				c.stateRef(x, p, names)
			}
		}
	}
}

// setRef reports the last part of the path p of a result unless it is one of names.
func (c *workflowCheck) setRef(x exprText, typ string, p, names []string) {
	if name := p[len(p)-1]; !slices.Contains(names, name) {
		c.add(x.path, "%s: results.%s: %s %q has no value %q%s", x.label, strings.Join(p, "."), typ, p[0], name, Suggest(name, names))
	}
}

func (c *workflowCheck) stateRef(x exprText, p, names []string) {
	switch {
	case p[2] == "value":
		c.add(x.path, "%s: results.%s: %s %q reads several values; use output.values.<name>", x.label, strings.Join(p, "."), GetStateType, p[0])
	case len(p) == 4 && slices.Contains([]string{"values", "found", "updated"}, p[2]):
		c.setRef(x, GetStateType, p, names)
	}
}

// anyRoots are the names any expression of a workflow or composite action may use; the
// check of results only looks at results and leaves the others to the check of the text.
var anyRoots = func() []string {
	var all []string
	for _, list := range [][]string{expr.RowRoots, expr.CompositeRowRoots, {expr.ConnectionRoot, expr.ValuesRoot}} {
		for _, r := range list {
			if !slices.Contains(all, r) {
				all = append(all, r)
			}
		}
	}
	return all
}()
