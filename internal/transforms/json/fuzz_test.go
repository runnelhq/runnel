package json

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

// FuzzInput checks that arbitrary file contents never make json.input or "Detect
// fields" panic: broken JSON, deep nesting, byte order marks, both formats, with and
// without records: data.
func FuzzInput(f *testing.F) {
	f.Add([]byte(`[{"a": 1, "b": {"c": [1, 2.5, null]}}]`), false, false)
	f.Add([]byte("{\"a\":1}\n{\"a\":\n"), true, false)
	f.Add([]byte("\xEF\xBB\xBF{\"data\": {\"items\": [{}]}}"), false, false)
	// K17: errors inside nested values, texts and skipped parts; characters of several bytes.
	f.Add([]byte("[{\"a\": 1, \"b\": {\"c\": [1, 2,\n  {\"d\": 3,}]}}]"), false, false)
	f.Add([]byte(`[{"ä€😀": {"b": "x\q"}, "c": -x}]`), false, false)
	f.Add([]byte("{\"meta\": {\"ä\": [1, 2 3]},\n \"data\": [{\"a\": 1}]}"), false, true)
	f.Add([]byte(`{"meta": {"x": [1, "ä", {"y": tru}]}, "data": [{"a": {"b": 1, "b": 2}}]}`), false, true)
	f.Add([]byte("{\"a\": {\"b\": 1, \"b\": 2}}\n{\"a\": [1 2]}\n"), true, false)
	f.Add([]byte("[{\"a\": "+strings.Repeat("[", 10001)), false, false)
	f.Fuzz(func(t *testing.T, data []byte, nd, records bool) {
		path := filepath.Join(t.TempDir(), "in.json")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		with := map[string]any{"path": path, "format": map[bool]string{true: "ndjson", false: "json"}[nd]}
		if records && !nd {
			with["records"] = "data"
		}
		tr := transformtest.New(t, inputDefinition, with)
		_, _, _, _ = transformtest.RunWithErrorLink(context.Background(), tr)
		_, _ = detectFields(context.Background(), with, 100)
	})
}
