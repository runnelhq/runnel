package expr

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
)

// BenchmarkEvalRecord measures typical expressions evaluated once per record, among
// them the ones whose text length is checked (MaxText).
func BenchmarkEvalRecord(b *testing.B) {
	env := map[string]any{"record": map[string]any{
		"first": "Anna", "last": "Schmidt", "id": 4711, "tags": "a,b,c",
		"amount": decimal.RequireFromString("120.50"), "city": "Köln",
	}}
	for _, c := range []struct{ name, src string }{
		{"dynamic", "{{ record.first + ' ' + record.last }}"},
		{"static", "{{ upper(record.first) + ' ' + lower(record.last) }}"},
		{"decimal", "{{ record.amount * 1.19 + 5 }}"},
		{"template", "{{ record.first }}-{{ record.id }}-{{ record.city }}"},
		{"join", "{{ join(split(record.tags, ','), ';') }}"},
		{"replace", "{{ replace(record.city, 'ö', 'oe') }}"},
		{"string", "{{ string(record.id) + '/' + string(record.first) }}"},
		{"concat", "{{ concat(', ', record.first, record.last, record.city) }}"},
		{"loop", "{{ any(split(record.tags, ','), # == 'b') }}"},
		{"in", "{{ record.tags in ['a', record.city] }}"},
		{"equal", "{{ record.first == 'Anna' && record.id != 7 }}"},
	} {
		b.Run(c.name, func(b *testing.B) {
			tpl, err := Compile(c.src, RecordRoots)
			if err != nil {
				b.Fatal(err)
			}
			e := tpl.Evaluator()
			b.ReportAllocs()
			for b.Loop() {
				if _, err := e.Eval(context.Background(), env); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
