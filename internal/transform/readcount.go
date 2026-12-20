package transform

import (
	"fmt"
	"log/slog"

	"github.com/runnelhq/runnel/internal/record"
)

// ReadCount counts the records an input transform (e.g. csv.input) reads and those it
// passes to the error links, and reports them at the end in the same words for all.
type ReadCount struct {
	// Read is the number of records read so far, with errors or not.
	Read int64
	// Failed is the number of them passed to the error links.
	Failed int64
}

// Next counts the next record read and returns its number, starting at 1.
func (c *ReadCount) Next() int64 {
	c.Read++
	return c.Read
}

// Fail counts a record with errors and passes it to the error links (Output.Fail).
func (c *ReadCount) Fail(out *Output, r record.Record, field string, err error) error {
	c.Failed++
	return out.Fail(r, field, err)
}

// Log reports the records read, e.g. "read 3 rows from a.csv, 1 with errors"; unit is
// the word for one record (row, record).
func (c *ReadCount) Log(out *Output, unit, from string) {
	msg := fmt.Sprintf("read %d %s from %s", c.Read, Plural(c.Read, unit), from)
	if c.Failed > 0 {
		msg += fmt.Sprintf(", %d with errors", c.Failed)
	}
	out.Logf(slog.LevelInfo, "%s", msg)
}

// Plural returns word for one, else word with an s (row, rows).
func Plural(n int64, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
