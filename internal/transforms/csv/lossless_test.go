package csv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
)

// Rows appended to a file whose last line has no line break start on their own line.
func TestAppendWithoutLineBreak(t *testing.T) {
	row := record.New(record.Field{Name: "a", Value: "3"}, record.Field{Name: "b", Value: "4"})
	for _, c := range []struct{ name, encoding, before, want string }{
		{"missing", "utf-8", "a,b\r\n1,2", "a,b\r\n1,2\r\n3,4\r\n"},
		{"crlf", "utf-8", "a,b\r\n1,2\r\n", "a,b\r\n1,2\r\n3,4\r\n"},
		{"lf", "utf-8-bom", "a,b\n1,2\n", "a,b\n1,2\n3,4\r\n"},
		{"windows-1252", "windows-1252", "a", "a\r\n3,4\r\n"},
		{"only a byte order mark", "utf-8-bom", "\xEF\xBB\xBF", "\xEF\xBB\xBF3,4\r\n"},
		{"utf-16 missing", "utf-16", "\xFF\xFEa\x00", "\xFF\xFEa\x00\r\x00\n\x003\x00,\x004\x00\r\x00\n\x00"},
		{"utf-16 lf", "utf-16", "\xFF\xFEa\x00\n\x00", "\xFF\xFEa\x00\n\x003\x00,\x004\x00\r\x00\n\x00"},
	} {
		p := filepath.Join(t.TempDir(), "out.csv")
		if err := os.WriteFile(p, []byte(c.before), 0o600); err != nil {
			t.Fatal(err)
		}
		with := map[string]any{"path": p, "ifExists": "append", "encoding": c.encoding}
		if _, _, err := write(t, with); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(p); string(got) != c.before {
			t.Errorf("%s: changed without records: %q", c.name, got)
		}
		if _, _, err := write(t, with, row); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(p); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A record whose only column is empty is a row, not an empty line that readers skip.
func TestOutputSingleEmptyColumn(t *testing.T) {
	for _, encoding := range []string{"utf-8", "utf-16"} {
		p := filepath.Join(t.TempDir(), "out.csv")
		var in []record.Record
		for _, v := range []any{"x", nil, "y"} {
			in = append(in, record.New(record.Field{Name: "a", Value: v}))
		}
		if _, _, err := write(t, map[string]any{"path": p, "encoding": encoding}, in...); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(p); encoding == "utf-8" && string(got) != "a\r\nx\r\n\"\"\r\ny\r\n" {
			t.Errorf("%q", got)
		}
		out, err := read(t, map[string]any{"path": p, "encoding": encoding})
		if err != nil || len(out) != 3 {
			t.Errorf("%s: %d records read back, %v", encoding, len(out), err)
		}
	}
}

// A carriage return on its own stays in the text, in values and in the header.
func TestLoneCarriageReturn(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.csv")
	row := record.New(record.Field{Name: "a\rb", Value: "x\ry"}, record.Field{Name: "c", Value: "1\r\n2"})
	if _, _, err := write(t, map[string]any{"path": p, "encoding": "utf-8"}, row, row); err != nil {
		t.Fatal(err)
	}
	line := "\"x\ry\",\"1\r\n2\"\r\n"
	if got, _ := os.ReadFile(p); string(got) != "\"a\rb\",c\r\n"+line+line {
		t.Errorf("%q", got)
	}
}
