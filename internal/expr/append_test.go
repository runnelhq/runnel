package expr

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

// appendEnv has the values as workflows pass them: results of actions are maps with an
// output of []any (file.list), parameters of type list are []any too.
func appendEnv() map[string]any {
	file := func(name string) map[string]any {
		return map[string]any{"name": name, "path": `C:\in\` + name, "size": int64(3), "modified": time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)}
	}
	return map[string]any{
		"vars":   map[string]any{"none": nil, "map": map[string]any{"a": 1}, "text": "a", "n": 2},
		"params": map[string]any{"list": []any{"x"}},
		"env":    map[string]any{}, "run": map[string]any{}, "request": map[string]any{},
		"results": map[string]any{
			"listCsv": map[string]any{"id": "listCsv", "output": []any{file("a.csv")}},
			"listTxt": map[string]any{"id": "listTxt", "output": []any{file("b.txt"), file("c.txt")}},
			"empty":   map[string]any{"id": "empty", "output": []any{}},
		},
		"result": map[string]any{"output": []any{file("d.txt")}},
	}
}

func TestAppend(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{"{{ append([1, 2], [3]) }}", []any{1, 2, 3}},
		{"{{ append(['a'], [], ['b', 'c'], ['d']) }}", []any{"a", "b", "c", "d"}},
		{"{{ append(split('a;b', ';'), ['c']) }}", []any{"a", "b", "c"}},
		{"{{ append(vars.none, nil, params.list) }}", []any{"x"}},
		{"{{ append(nil, nil) }}", []any{}},
		{"{{ append([[1]], [[2]]) }}", []any{[]any{1}, []any{2}}},
		{"{{ len(append(results.listCsv.output, results.listTxt.output)) }}", 3},
		{"{{ map(append(results.listCsv.output, results.listTxt.output, results.empty.output, result.output), .name) }}",
			[]any{"a.csv", "b.txt", "c.txt", "d.txt"}},
	} {
		tpl, err := Compile(tc.src, WorkflowRoots)
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		got, err := tpl.Eval(context.Background(), appendEnv())
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.src, got, tc.want)
		}
	}
}

// append makes a new list: the lists it was given stay as they are.
func TestAppendCopies(t *testing.T) {
	a := make([]any, 1, 10)
	a[0] = "a"
	env := appendEnv()
	env["params"] = map[string]any{"a": a}
	tpl, err := Compile("{{ append(params.a, ['b']) }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Eval(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if a[:2][1] != nil {
		t.Errorf("append wrote into the list it was given: %v", a[:2])
	}
}

func TestAppendErrors(t *testing.T) {
	for src, want := range map[string]string{
		"{{ append([1], vars.map) }}":             "append: argument 2 is a map, not a list",
		"{{ append(vars.text, [1]) }}":            "append: argument 1 is a text, not a list",
		"{{ append([1], [2], vars.n) }}":          "append: argument 3 is a number, not a list",
		"{{ append([1], results.listCsv) }}":      "append: argument 2 is a map, not a list",
		"{{ append([1], params.list, true) }}":    "append: argument 3 is true or false, not a list",
		"{{ append([1], [2], vars.text, nil) }}":  "append: argument 3 is a text, not a list",
		"{{ append(vars.map, results.missing) }}": "append: argument 1 is a map, not a list",
	} {
		tpl, err := Compile(src, WorkflowRoots)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		_, err = tpl.Eval(context.Background(), appendEnv())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
	// At least two lists: with one, append would do nothing.
	for _, src := range []string{"{{ append([1]) }}", "{{ append() }}"} {
		if _, err := Compile(src, WorkflowRoots); err == nil {
			t.Errorf("%s: compiled without error", src)
		}
	}
}

// The entries of the result count in the budget of the evaluation, like those of split.
func TestAppendLimit(t *testing.T) {
	big := make([]any, MaxTotal/entrySize/2+1)
	env := appendEnv()
	env["params"] = map[string]any{"big": big}
	tpl, err := Compile("{{ append(params.big, params.big) }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Eval(context.Background(), env); err == nil || !strings.Contains(err.Error(), "creates more than") {
		t.Fatalf("err = %v", err)
	}
	tpl, err = Compile("{{ len(append(params.big, [1])) }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := tpl.Eval(context.Background(), env); err != nil || v != len(big)+1 {
		t.Fatalf("v = %v, err = %v", v, err)
	}
	tpl, err = Compile("{{ map(1..100, append(params.big, [1])) }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Eval(context.Background(), env); err == nil || !strings.Contains(err.Error(), "creates more than") {
		t.Fatalf("repeated append: err = %v", err)
	}
}
