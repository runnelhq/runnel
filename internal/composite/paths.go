package composite

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// fixedPaths reports fixed paths of a path field (schema option path; a text or a list
// of texts) that leave the project folder (ADR 0034): a composite action reads and
// writes in the project folder only, unless the caller passes the path under with: or
// it comes from an inner step.
func (k *checker) fixedPaths(path, label, field string, v any) {
	switch v := v.(type) {
	case string:
		problem := pathProblem(v)
		switch {
		case problem == "":
		case k.src == InProject:
			// In the project only a warning: it works there, but breaks in a plugin.
			e := k.c.ErrorAt(path, "%s: field %q: %s; this breaks when the action moves into a plugin, pass it as a field under with:, e.g. {{ with.folder }}",
				label, field, problem)
			e.Severity = model.SeverityWarning
			k.errs = append(k.errs, e)
		default:
			k.add(path, "%s: field %q: %s; pass it as a field under with:, e.g. {{ with.folder }}", label, field, problem)
		}
	case []any:
		for i, e := range v {
			k.fixedPaths(fmt.Sprintf("%s[%d]", path, i), label, field, e)
		}
	}
}

// placeholder stands for an expression in a path; it is no separator and no dot.
const placeholder = "\x00"

// pathProblem tells why the path p, as written in the file, may leave the project
// folder whatever the values of its expressions; "" if it stays inside:
//
//   - absolute, also C:\…, C:…, \\server\… and \… of Windows, on every system;
//   - .. above the project folder; a part with {{ … }} counts as one folder;
//   - starting with an expression that uses no value of the call or of an inner step
//     (with, result, results, action, row), e.g. {{ 'C:/temp' }}.
//
// An expression on such values may be absolute (a path of the caller or of an inner
// step); a fixed .. after it must not leave the folder it names. The check guards
// against mistakes; it does not evaluate.
func pathProblem(p string) string {
	if loc := expressions.FindStringIndex(p); loc != nil && loc[0] == 0 && !usesValues(p[:loc[1]]) {
		return fmt.Sprintf("path %q starts with an expression that uses no value of with: or of an inner step", p)
	}
	rest := expressions.ReplaceAllString(p, placeholder)
	if rest == "" {
		return ""
	}
	if rest[0] == '/' || rest[0] == '\\' || hasDrive(rest) {
		return fmt.Sprintf("fixed path %q leaves the project folder", p)
	}
	depth := 0
	for part := range strings.FieldsFuncSeq(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		switch part {
		case ".":
		case "..":
			if depth--; depth < 0 {
				return fmt.Sprintf("fixed path %q leaves the project folder", p)
			}
		default:
			depth++
		}
	}
	return ""
}

// valueRoots are the roots whose values come from the call or from inner steps.
var valueRoots = []string{"with", "result", "results", "action", "row"}

// usesValues reports whether the expression e ({{ … }}) uses one of valueRoots; an
// expression that does not compile is reported by the check of the file already.
func usesValues(e string) bool {
	t, err := expr.Compile(e, expr.CompositeRowRoots)
	return err != nil || slices.ContainsFunc(valueRoots, t.Uses)
}

// hasDrive reports a drive letter at the start, e.g. C:\data or C:data.
func hasDrive(p string) bool {
	c := p[0] | 0x20
	return len(p) >= 2 && p[1] == ':' && 'a' <= c && c <= 'z'
}
