package textenc

import (
	"encoding/csv"
	"io"
	"strings"
)

// WriteCSVRow writes a row with cw, a writer on w. With UseCRLF, encoding/csv drops every
// carriage return of a value: right for one before a line feed, as \r\n is written then, but
// one on its own would be lost without notice. Such a row is written with all its characters.
// A row of one empty value is written as "": encoding/csv writes an empty line, which
// readers skip.
func WriteCSVRow(w io.Writer, cw *csv.Writer, row []string) error {
	if len(row) == 1 && row[0] == "" {
		cw.Flush()
		if err := cw.Error(); err != nil {
			return err
		}
		eol := "\n"
		if cw.UseCRLF {
			eol = "\r\n"
		}
		_, err := io.WriteString(w, `""`+eol)
		return err
	}
	if !cw.UseCRLF || !hasLoneCR(row) {
		return cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	fields := make([]string, len(row))
	for i, s := range row {
		// Line breaks as in every other row: \r\n.
		fields[i] = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	}
	var b strings.Builder
	line := csv.NewWriter(&b)
	line.Comma = cw.Comma
	if err := line.Write(fields); err != nil {
		return err
	}
	line.Flush()
	_, err := io.WriteString(w, strings.TrimSuffix(b.String(), "\n")+"\r\n")
	return err
}

// hasLoneCR reports whether a value has a carriage return without a line feed after it.
func hasLoneCR(row []string) bool {
	for _, s := range row {
		for i := strings.IndexByte(s, '\r'); i >= 0; {
			if i+1 == len(s) || s[i+1] != '\n' {
				return true
			}
			next := strings.IndexByte(s[i+1:], '\r')
			if next < 0 {
				break
			}
			i += 1 + next
		}
	}
	return false
}
