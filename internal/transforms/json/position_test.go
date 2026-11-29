package json

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

// TestInputErrorPosition (K17): a syntax error inside a nested value, inside a part
// skipped by records: and inside a text is reported where it is, not at the start of
// the value; columns count characters, not bytes.
func TestInputErrorPosition(t *testing.T) {
	for _, tt := range []struct {
		name, content, records, want string
	}{
		{"deep in a nested object", "[{\"a\": 1, \"b\": {\"c\": [1, 2,\n  {\"d\": 3,}]}}]", "",
			"in.json:2:11: invalid character '}' looking for beginning of object key string"},
		{"nested list", `[{"a": [1 tru]}]`, "", "in.json:1:11: invalid character 't' after array element"},
		{"inside a nested text", `[{"a": {"b": "x\q"}}]`, "", `in.json:1:17: invalid character 'q' in string escape code`},
		{"inside a text at the top", `["x\q"]`, "", `in.json:1:5: invalid character 'q' in string escape code`},
		{"inside a number", `[{"a": {"b": -x}}]`, "", `in.json:1:15: invalid character 'x' in numeric literal`},
		{"missing colon", `[{"a": {"b" 1}}]`, "", `in.json:1:13: invalid character '1' after object key`},
		{"characters, not bytes", `[{"ä€😀": 1, "b": 2,}]`, "", "in.json:1:20: invalid character '}'"},
		{"characters in a nested value", "[{\"name\": \"Jürgen € 😀\", \"x\": {\"y\": [1,]}}]", "",
			"in.json:1:39: invalid character ']' looking for beginning of value"},
		{"skipped part", "{\"meta\": {\"ä\": [1, 2 3]},\n \"data\": [{\"a\": 1}]}", "data",
			"in.json:1:22: invalid character '3' after array element"},
		{"ends inside a nested value", `[{"a": {"b": "xyz`, "", "in.json:1:18: the file ends in the middle of a value"},
		{"ends inside a skipped part", `{"meta": {"x": [1,`, "data", "in.json:1:19: the file ends in the middle of a value"},
		{"duplicate key in a nested object", `[{"a": {"b": 1, "b": 2}}]`, "", `the key "b" appears twice in an object`},
		{"duplicate key in a list", `[{"l": [{"k": 1, "k": 2}]}]`, "", `the key "k" appears twice in an object`},
		{"too deep", "[{\"a\": " + strings.Repeat("[", 20000), "", "nested more than 10000 levels deep"},
	} {
		with := map[string]any{"path": writeFile(t, "in.json", tt.content)}
		if tt.records != "" {
			with["records"] = tt.records
		}
		_, err := read(t, with)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
}

// TestInputErrorPositionUTF16: positions count characters of the text, also in UTF-16.
func TestInputErrorPositionUTF16(t *testing.T) {
	_, err := read(t, map[string]any{"path": writeFile(t, "in.json", utf16LE("[{\"ä\": {\"ö\": [1,,]}}]", true))})
	if err == nil || !strings.Contains(err.Error(), "in.json:1:17: invalid character ','") {
		t.Errorf("%v", err)
	}
}

// TestInputNestedDuplicateNDJSON: in ndjson a duplicate key in a nested object sends the
// line to the error link.
func TestInputNestedDuplicateNDJSON(t *testing.T) {
	p := writeFile(t, "in.ndjson", "{\"a\": {\"b\": 1}}\n{\"a\": {\"b\": 1, \"b\": 2}}\n")
	tr := transformtest.New(t, inputDefinition, map[string]any{"path": p})
	out, failed, _, err := transformtest.RunWithErrorLink(context.Background(), tr)
	if err != nil || len(out) != 1 || len(failed) != 1 {
		t.Fatalf("%d %d %v", len(out), len(failed), err)
	}
	if v, _ := failed[0].Get("_error"); !strings.Contains(fmt.Sprint(v), `in.ndjson:2: the key "b" appears twice in an object`) {
		t.Errorf("%v", v)
	}
}

// BenchmarkInputNested reads 1,000 records with a nested object and a list each.
func BenchmarkInputNested(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("[")
	for i := range 1000 {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"id": %d, "customer": {"name": "customer %d", "address": {"city": "Köln", "zip": "50667"}}, "items": [{"sku": "a", "qty": 2}, {"sku": "b", "qty": 1.5}]}`, i, i)
	}
	sb.WriteString("]")
	p := filepath.Join(b.TempDir(), "in.json")
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	tr, err := newInput(map[string]any{"path": p})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := transformtest.Run(context.Background(), tr); err != nil {
			b.Fatal(err)
		}
	}
}
