package transform

import (
	"log/slog"
	"slices"

	"github.com/runnelhq/runnel/internal/record"
)

// Unwritten reports the fields an output with columns (csv.output, excel.output) does not
// write: without fields in an open schema, the first record decides the columns. Each
// field is reported once per run.
type Unwritten map[string]bool

// Warn logs a warning for each field of r that is not one of cols and was not reported yet.
func (u Unwritten) Warn(out *Output, r record.Record, cols []string) {
	known := 0
	for i, name := range cols {
		// Records usually have the columns in this order: GetAt looks there first.
		if _, ok := r.GetAt(i, name); ok {
			known++
		}
	}
	if known == r.Len() {
		return
	}
	for _, name := range r.Names() {
		if !u[name] && !slices.Contains(cols, name) {
			u[name] = true
			out.Logf(slog.LevelWarn, "the field %q is not written: the first record has no such field; list the columns with fields:", name)
		}
	}
}
