package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// ResultWithJoins warns about result in the configuration (with, forEach) of an action
// that waits for links from several actions (join all or allSucceeded): result is the
// result of the action whose link fired last, so it depends on which finished last
// (ADR 0006, Nachtrag). Loop links and disabled links do not count; with join first or
// each, result is the action whose link started the action, which is meant.
func ResultWithJoins(w *model.Workflow) model.Errors {
	sources := map[string][]string{}
	for _, l := range w.Links {
		if l.Loop || l.Disabled || slices.Contains(sources[l.To], l.From) {
			continue
		}
		sources[l.To] = append(sources[l.To], l.From)
	}
	var diags model.Errors
	for i, a := range w.Actions {
		from := sources[a.ID]
		if len(from) < 2 || !a.Join.Waits() {
			continue
		}
		path := fmt.Sprintf("$.actions[%d]", i)
		var uses []string
		if usesResult(a.ForEach) {
			uses = append(uses, path+".forEach")
		}
		with := a.With
		if fields, ok := model.CodeFields[a.Type]; ok && with != nil {
			with = maps.Clone(with)
			for _, field := range fields {
				delete(with, field) // code, not expressions (ADR 0028)
			}
		}
		uses = resultPaths(path+".with", with, uses)
		alternatives := "results." + strings.Join(from, " or results.")
		for _, at := range uses {
			diags = append(diags, w.WarningAt(at,
				"action %q uses result, but it has links from %d actions: result is the result of whichever finished last; use %s instead",
				a.ID, len(from), alternatives))
		}
	}
	return diags
}

// resultPaths adds to out the paths of the texts in v that use result.
func resultPaths(path string, v any, out []string) []string {
	switch v := v.(type) {
	case string:
		if usesResult(v) {
			out = append(out, path)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = resultPaths(path+"."+k, v[k], out)
		}
	case []any:
		for i, e := range v {
			out = resultPaths(fmt.Sprintf("%s[%d]", path, i), e, out)
		}
	}
	return out
}

func usesResult(text string) bool {
	if !expr.Contains(text) {
		return false
	}
	// values: the values above in with.values of core.set (S133a).
	t, err := expr.Compile(text, append(slices.Clone(expr.RowRoots), expr.ValuesRoot))
	return err == nil && t.Uses("result")
}
