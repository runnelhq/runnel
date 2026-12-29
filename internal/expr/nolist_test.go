package expr

import (
	"context"
	"strings"
	"testing"
)

// The list functions name a value that is no list like the types of records, e.g. the
// result of an action with forEach, which has its list in items.
func TestNoList(t *testing.T) {
	env := map[string]any{"vars": map[string]any{
		"map": map[string]any{"items": []any{1}}, "int": 5, "float": 1.5, "bool": true, "null": nil,
	}}
	for _, call := range []string{"map(X, #)", "filter(X, true)", "find(X, true)", "findLast(X, true)", "count(X)", "sum(X)", "groupBy(X, #)", "sortBy(X, #)"} {
		for name, want := range map[string]string{
			"map": "a map (a list in it is read by its name, e.g. .items)", "int": "int", "float": "float", "bool": "bool", "null": "null",
		} {
			code := strings.Replace(call, "X", "vars."+name, 1)
			tmpl, err := Compile("{{ "+code+" }}", []string{"vars"})
			if err != nil {
				t.Fatal(err)
			}
			want = "expression {{ " + code + " }}: expected a list, got " + want
			if _, err := tmpl.Eval(context.Background(), env); err == nil || err.Error() != want {
				t.Errorf("got  %v\nwant %s", err, want)
			}
		}
	}
}
