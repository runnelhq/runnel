package stepdata

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/vars"
)

// Cutting is deterministic: lists and objects keep their first entries, texts their
// beginning (never in the middle of a character); secrets are masked first.
func TestLimitValue(t *testing.T) {
	mask := &vars.Mask{}
	mask.Add("Pa55word!")
	long := strings.Repeat("ä", 100)
	v := map[string]any{"b": []any{"x Pa55word!", long, "z"}, "a": 1, "first name": "ada"}
	got, n, cuts := limitValue(v, "output", 80, mask)
	again, _, _ := limitValue(v, "output", 80, mask)
	if !reflect.DeepEqual(got, again) {
		t.Errorf("not deterministic: %v / %v", got, again)
	}
	m := got.(map[string]any)
	b := m["b"].([]any)
	if m["a"] != 1 || b[0] != "x ***" || len(b) != 2 || n > 80 || n < 70 {
		t.Fatalf("%v (%d bytes)", got, n)
	}
	text := b[1].(string)
	if !strings.HasPrefix(long, text) || len(text)%2 != 0 || len(text) == 0 {
		t.Errorf("text cut to %q", text)
	}
	want := []Truncation{{Part: "output", Path: "b[1]", Kind: "text", Length: 200, Kept: len(text)},
		{Part: "output", Path: "b", Kind: "list", Length: 3, Kept: 2},
		{Part: "output", Kind: "object", Length: 3, Kept: 2}}
	if !reflect.DeepEqual(cuts, want) {
		t.Errorf("cuts %+v", cuts)
	}
	if p := keyPath("a", "first name"); p != `a["first name"]` {
		t.Errorf("path %s", p)
	}
	// Types other than texts, numbers, lists and maps as JSON.
	type point struct{ X int }
	if got, _, _ := limitValue([]map[string]any{{"p": point{1}}}, "output", 100, mask); !reflect.DeepEqual(got, []any{map[string]any{"p": map[string]any{"X": 1.0}}}) {
		t.Errorf("%#v", got)
	}
}

// Fields for secrets show their reference, or *** for a text without one; mappings
// value by value.
func TestSecretRef(t *testing.T) {
	got := secretRef(map[string]any{"TOKEN": "${secret:t}", "PLAIN": "abc", "N": 1})
	if !reflect.DeepEqual(got, map[string]any{"TOKEN": "${secret:t}", "PLAIN": "***", "N": "***"}) {
		t.Errorf("%v", got)
	}
}

// benchOutput is the output of a step like a page of an API: 2,000 objects.
func benchOutput() map[string]any {
	items := make([]any, 2000)
	for i := range items {
		items[i] = map[string]any{"id": int64(i), "customer": map[string]any{"name": fmt.Sprintf("Customer %d", i), "city": "Berlin"},
			"total": 19.99, "paid": i%2 == 0, "note": strings.Repeat("n", 200)}
	}
	return map[string]any{"items": items, "next": "https://api.example.com/v1/orders?page=2"}
}

// Copying, masking and cutting the output of a step (about 650 KB as JSON; with a
// limit of 64 KB it is cut).
func BenchmarkLimitValue(b *testing.B) {
	out := benchOutput()
	mask := &vars.Mask{}
	mask.Add("Pa55word!")
	for _, budget := range []int{MaxStepBytes, 64 << 10} {
		b.Run(fmt.Sprintf("budget=%dKB", budget>>10), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				limitValue(out, "output", budget, mask)
			}
		})
	}
}
