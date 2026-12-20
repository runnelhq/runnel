package csv

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

// BenchmarkInput reads 10,000 rows with four columns, once as text and once with
// typed fields.
func BenchmarkInput(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("id;name;amount;date\n")
	for i := range 10000 {
		fmt.Fprintf(&sb, "%d;Customer %d;%d.25;2026-11-%02d\n", i, i, i, i%28+1)
	}
	p := filepath.Join(b.TempDir(), "orders.csv")
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	for name, with := range map[string]map[string]any{
		"text": {"path": p, "delimiter": ";"},
		"fields": {"path": p, "delimiter": ";", "fields": []any{map[string]any{"name": "id", "type": "int"},
			map[string]any{"name": "name"}, map[string]any{"name": "amount", "type": "decimal"},
			map[string]any{"name": "date", "type": "date", "format": "yyyy-MM-dd"}}},
	} {
		b.Run(name, func(b *testing.B) {
			tr, err := newInput(with)
			if err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(sb.Len()))
			b.ReportAllocs()
			for b.Loop() {
				out, _, err := transformtest.Run(context.Background(), tr)
				if err != nil || len(out) != 10000 {
					b.Fatal(len(out), err)
				}
			}
		})
	}
}
