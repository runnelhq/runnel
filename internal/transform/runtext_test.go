package transform

import (
	"context"
	"errors"
	"testing"
)

func TestRunText(t *testing.T) {
	values := map[string]any{"params": map[string]any{"N": "7"}, "transform": map[string]any{"id": "out"}}
	for _, tt := range []struct{ text, want, err string }{
		{text: "out/a.csv", want: "out/a.csv"},
		{text: "out/{{ transform.id }}-{{ params.N }}.csv", want: "out/out-7.csv"},
		{text: "{{ 1 + 1 }}", want: "2"},
		{text: "{{ params.MISSING }}", err: `path: "{{ params.MISSING }}" gives an empty path`},
		{text: "a{{ '\\t' }}b", err: `path: "a{{ '\\t' }}b" gives "a\tb", which contains a line break or another control character`},
		{text: "{{ fromJSON('x') }}", err: `path: expression {{ fromJSON('x') }}: invalid character 'x' looking for beginning of value`},
	} {
		r, err := CompileRunText("path", tt.text)
		if err != nil {
			t.Fatalf("%s: %v", tt.text, err)
		}
		got, err := r.Eval(context.Background(), values)
		if tt.err != "" {
			if err == nil || err.Error() != tt.err {
				t.Errorf("%s: %q, %v; want error %q", tt.text, got, err, tt.err)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%s: %q, %v; want %q", tt.text, got, err, tt.want)
		}
	}
}

func TestRunTextCompileErrors(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"{{ record.a }}", "record is not available in path; the path is evaluated once per run"},
		{"${DIR}/{{ record.a }}", "record is not available in path; the path is evaluated once per run"},
		{"{{ nope }}", "path: expression {{ nope }}: unknown name nope"},
		{"{{ record.a + nope }}", "path: expression {{ record.a + nope }}: unknown name record"},
	} {
		_, err := CompileRunText("path", tt.text)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "path" || err.Error() != tt.want {
			t.Errorf("%s: %v, want field error %q", tt.text, err, tt.want)
		}
	}
	// ${…} not resolved: checked when compiled, an error when evaluated.
	r, err := CompileRunText("path", "${DIR}/{{ transform.id }}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Eval(context.Background(), nil); err == nil || err.Error() != "path: the value contains a variable ${…} that was not resolved" {
		t.Errorf("unresolved: %v", err)
	}
}
