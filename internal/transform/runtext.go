package transform

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/runnelhq/runnel/internal/expr"
)

// RunText is a text of the configuration whose expressions {{ … }} are evaluated once per
// run, before the first record (S79), e.g. the path of an output transform. It may use
// the values of the run and of the transform (expr.TransformRoots), not record: there is
// one value for the whole run.
type RunText struct {
	field string
	text  string
	tpl   *expr.Template // nil: a fixed text, or one with ${…} that is only checked
}

// FieldError is a problem with one field of the configuration of a transform; the
// engine reports it at the position of the field (e.g. with.path) instead of with.
type FieldError struct {
	Field string
	Err   error
}

func (e *FieldError) Error() string { return e.Err.Error() }

func (e *FieldError) Unwrap() error { return e.Err }

// CompileRunText compiles the expressions of text, the value of field. A text that still
// contains ${…} (runnel validate checks the configuration before variables are resolved)
// is only checked. Errors are a *FieldError.
func CompileRunText(field, text string) (*RunText, error) {
	r := &RunText{field: field, text: text}
	if !expr.Contains(text) {
		return r, nil
	}
	var err error
	if varRef.MatchString(text) {
		err = expr.Check(text, expr.TransformRoots)
	} else {
		r.tpl, err = expr.Compile(text, expr.TransformRoots)
	}
	switch {
	case err == nil:
		return r, nil
	case expr.Check(text, expr.RecordRoots) == nil:
		// Only record is missing: say why instead of "unknown name record".
		err = fmt.Errorf("record is not available in %s; the %s is evaluated once per run", field, field)
	default:
		err = fmt.Errorf("%s: %w", field, err)
	}
	return nil, &FieldError{Field: field, Err: err}
}

// Eval returns the text with its expressions evaluated with values (Output.Values). The
// result must not be empty or contain line breaks or other control characters.
func (r *RunText) Eval(ctx context.Context, values map[string]any) (string, error) {
	if r.tpl == nil {
		if expr.Contains(r.text) {
			return "", fmt.Errorf("%s: the value contains a variable ${…} that was not resolved", r.field)
		}
		return r.text, nil
	}
	v, err := r.tpl.Eval(ctx, values)
	if err != nil {
		return "", fmt.Errorf("%s: %w", r.field, err)
	}
	s := expr.Format(v)
	switch {
	case strings.TrimSpace(s) == "":
		return "", fmt.Errorf("%s: %q gives an empty %s", r.field, r.text, r.field)
	case strings.ContainsFunc(s, unicode.IsControl):
		return "", fmt.Errorf("%s: %q gives %q, which contains a line break or another control character", r.field, r.text, s)
	}
	return s, nil
}
