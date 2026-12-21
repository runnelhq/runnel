package record

import (
	"fmt"
	"slices"
	"testing"
)

func TestRename(t *testing.T) {
	tests := []struct {
		name     string
		in       []Field
		names    map[string]string
		want     []Field
		replaced bool
	}{
		{"keeps the place", []Field{{"a", 1}, {"b", 2}, {"c", 3}}, map[string]string{"b": "x"},
			[]Field{{"a", 1}, {"x", 2}, {"c", 3}}, false},
		{"swaps two names", []Field{{"a", 1}, {"b", 2}}, map[string]string{"a": "b", "b": "a"},
			[]Field{{"b", 1}, {"a", 2}}, false},
		{"a missing field is no error", []Field{{"a", 1}}, map[string]string{"z": "y"},
			[]Field{{"a", 1}}, false},
		{"replaces a field after it", []Field{{"a", 1}, {"b", 2}, {"c", 3}}, map[string]string{"a": "c"},
			[]Field{{"c", 1}, {"b", 2}}, true},
		{"replaces a field before it", []Field{{"c", 3}, {"b", 2}, {"a", 1}, {"d", 4}}, map[string]string{"a": "c", "d": "e"},
			[]Field{{"b", 2}, {"c", 1}, {"e", 4}}, true},
		{"nothing to rename", nil, map[string]string{"a": "b"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := FromFields(slices.Clone(tt.in))
			replaced := r.Rename(tt.names)
			if !slices.Equal(r.Fields(), tt.want) || replaced != tt.replaced {
				t.Errorf("got %v (replaced %v), want %v (replaced %v)", r.Fields(), replaced, tt.want, tt.replaced)
			}
		})
	}
}

// BenchmarkRename measures renaming two of ten fields per record, as a mapping does with
// input or output (ADR 0021, S56).
func BenchmarkRename(b *testing.B) {
	fields := make([]Field, 10)
	for i := range fields {
		fields[i] = Field{Name: fmt.Sprintf("field%d", i), Value: i}
	}
	there := map[string]string{"field2": "street", "field7": "city"}
	back := map[string]string{"street": "field2", "city": "field7"}
	r := FromFields(fields)
	b.ReportAllocs()
	for i := range b.N {
		if i%2 == 0 {
			r.Rename(there)
		} else {
			r.Rename(back)
		}
	}
}
