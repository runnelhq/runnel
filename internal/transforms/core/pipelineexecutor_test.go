package core

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

func TestPipelineExecutorConfig(t *testing.T) {
	for _, tt := range []struct {
		with map[string]any
		want string
	}{
		{map[string]any{}, `missing required field "pipeline"`},
		{map[string]any{"pipeline": "${NAME}"}, "not ${…} or {{ … }}"},
		{map[string]any{"pipeline": "a", "params": map[string]any{"X": "{{ record. }}"}}, "unexpected end of expression"},
		{map[string]any{"pipeline": "a", "input": []any{map[string]any{"name": "a", "as": "b"}, map[string]any{"name": "a", "as": "c"}}}, `"a" is renamed twice`},
		{map[string]any{"pipeline": "a", "output": []any{map[string]any{"name": "a", "as": "c"}, map[string]any{"name": "b", "as": "c"}}}, `"c" would exist twice`},
	} {
		if _, err := pipelineExecutorDefinition.New(tt.with); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: %v, want %q", tt.with, err, tt.want)
		}
	}
}

// initExecutor runs Init with the targets sent, ok and the mapping m; calls are what
// the pipeline was asked for.
func initExecutor(t *testing.T, with map[string]any, in record.Schema, m transform.Mapping, mapErr error, calls *[]transform.MappingCall) (transform.Transform, *transform.InitContext) {
	t.Helper()
	tr := transformtest.New(t, pipelineExecutorDefinition, with)
	ic := transform.NewInitContext(in)
	ic.Targets = []string{"sent", "ok", "audit"}
	ic.Mappings = func(c transform.MappingCall) (transform.Mapping, error) {
		*calls = append(*calls, c)
		return m, mapErr
	}
	out, err := tr.(transform.Initializer).Init(ic)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(out.Names(), ",") != strings.Join(in.Names(), ",") || out.Open != in.Open {
		t.Errorf("schema of main %+v", out)
	}
	return tr, ic
}

func TestPipelineExecutorSchema(t *testing.T) {
	with := map[string]any{"pipeline": "letter", "rows": "sent",
		"params": map[string]any{"KDNR": "{{ record.kdnr }}", "OUT": "out"},
		"input":  []any{map[string]any{"name": "name", "as": "kunde"}},
		"output": []any{map[string]any{"name": "file", "as": "datei"}}}
	var calls []transform.MappingCall
	_, ic := initExecutor(t, with, schemaOf(false, "kdnr", "name"), fakeMapping{out: schemaOf(false, "kunde", "file"), ok: true}, nil, &calls)
	if p := problems(ic); p != "" {
		t.Errorf("problems: %s", p)
	}
	// Init only checks: the parameters from the record come later, the fixed ones now.
	if len(calls) != 1 || !calls[0].Check || strings.Join(calls[0].Later, ",") != "KDNR" || calls[0].Params["OUT"] != "out" ||
		calls[0].Params["KDNR"] != "" || strings.Join(calls[0].In.Names(), ",") != "kdnr,kunde" {
		t.Errorf("calls %+v", calls)
	}
	// rows gets the schema at core.to-result under the names of output.
	if s := ic.TargetSchemas()["sent"]; strings.Join(s.Names(), ",") != "kunde,datei" || len(ic.TargetSchemas()) != 1 {
		t.Errorf("targets %+v", ic.TargetSchemas())
	}

	for _, tt := range []struct {
		with map[string]any
		m    fakeMapping
		err  error
		want string
	}{
		{map[string]any{"pipeline": "letter", "rows": "snet"}, fakeMapping{ok: true, out: record.OpenSchema()}, nil, `rows: no data link leads to "snet" (did you mean "sent"?)`},
		{map[string]any{"pipeline": "letter", "rows": "sent"}, fakeMapping{}, nil, "rows: pipeline letter has no core.to-result"},
		{map[string]any{"pipeline": "letter", "output": []any{map[string]any{"name": "a", "as": "b"}}}, fakeMapping{}, nil, "output: pipeline letter has no core.to-result"},
		{map[string]any{"pipeline": "letter", "output": []any{map[string]any{"name": "fiel", "as": "b"}}}, fakeMapping{ok: true, out: schemaOf(false, "file")}, nil, `output[0].name: field "fiel" does not reach core.to-result of pipeline letter (did you mean "file"?)`},
		{map[string]any{"pipeline": "letter"}, fakeMapping{}, errors.New("pipeline letter is not in the project"), "pipeline: pipeline letter is not in the project"},
		{map[string]any{"pipeline": "letter", "params": map[string]any{"K": "{{ record.kdrn }}"}}, fakeMapping{}, nil, `params.K: field "kdrn" does not exist in the incoming records (did you mean "kdnr"?)`},
	} {
		var calls []transform.MappingCall
		_, ic := initExecutor(t, tt.with, schemaOf(false, "kdnr", "name"), tt.m, tt.err, &calls)
		if !strings.Contains(problems(ic), tt.want) {
			t.Errorf("%v: %q, want %q", tt.with, problems(ic), tt.want)
		}
	}
}

// runExecutor runs tr with the targets sent, ok and audit and an error link.
func runExecutor(t *testing.T, tr transform.Transform, input ...record.Record) (map[string][]record.Record, []transformtest.Logged, error) {
	t.Helper()
	in := make(chan transform.Batch, len(input))
	for _, r := range input {
		in <- transform.Batch{r}
	}
	close(in)
	out := map[string][]record.Record{}
	var logs []transformtest.Logged
	o := transform.NewOutput("t", func(r record.Record) error {
		out[""] = append(out[""], r)
		return nil
	}, func(l slog.Level, m string) { logs = append(logs, transformtest.Logged{Level: l, Msg: m}) }).WithTargets(func(target string, r record.Record) error {
		out[target] = append(out[target], r)
		return nil
	}).WithErrorLinks(func(r record.Record) error {
		out["error"] = append(out["error"], r)
		return nil
	})
	err := tr.Process(context.Background(), in, o)
	return out, logs, err
}

func TestPipelineExecutorProcess(t *testing.T) {
	with := map[string]any{"pipeline": "letter", "rows": "sent",
		"params": map[string]any{"KDNR": "{{ record.kdnr }}", "OUT": "out"},
		"input":  []any{map[string]any{"name": "name", "as": "kunde"}},
		"output": []any{map[string]any{"name": "kunde", "as": "an"}}}
	var calls []transform.MappingCall
	// The "pipeline" changes the record it gets and fails for customer 2.
	m := fakeMapping{ok: true, out: record.OpenSchema(), change: func(r *record.Record) {
		v, _ := r.Get("kunde")
		r.Set("kunde", strings.ToUpper(v.(string)))
	}}
	tr, _ := initExecutor(t, with, schemaOf(true), m, nil, &calls)
	failing := errors.New("pipeline letter failed")
	tr.(*pipelineExecutor).mappings = func(c transform.MappingCall) (transform.Mapping, error) {
		calls = append(calls, c)
		if c.Params["KDNR"] == "2" {
			return nil, failing
		}
		return m, nil
	}
	var in []record.Record
	for i, name := range []string{"a", "b", "c"} {
		in = append(in, record.New(record.Field{Name: "kdnr", Value: int64(i + 1)}, record.Field{Name: "name", Value: name}))
	}
	out, logs, err := runExecutor(t, tr, in...)
	if err != nil {
		t.Fatal(err)
	}
	// One run per record with its parameters; not a check.
	if len(calls) != 4 || calls[1].Check || calls[1].Params["KDNR"] != "1" || calls[1].Params["OUT"] != "out" || calls[3].Params["KDNR"] != "3" {
		t.Errorf("calls %+v", calls)
	}
	// rows gets what the pipeline returns, renamed; main gets the record as it came,
	// each link its own; the failed one goes to the error link.
	if got := formatAll(out["sent"]); got != `{kdnr: 1, an: "A"} {kdnr: 3, an: "C"}` {
		t.Errorf("sent %s", got)
	}
	for _, target := range []string{"ok", "audit"} {
		if got := formatAll(out[target]); got != `{kdnr: 1, name: "a"} {kdnr: 3, name: "c"}` {
			t.Errorf("%s %s", target, got)
		}
	}
	if &out["ok"][0] == &out["audit"][0] {
		t.Error("main targets share a record")
	}
	if len(out["error"]) != 1 || len(out[""]) != 0 {
		t.Fatalf("out %v", out)
	}
	if msg, _ := out["error"][0].Get("_error"); !strings.Contains(msg.(string), "record 2: pipeline letter failed") {
		t.Errorf("error %v", msg)
	}
	if last := logs[len(logs)-1].Msg; last != "3 runs of pipeline letter: 2 succeeded, 1 failed; 2 records for rows" {
		t.Errorf("logs %v", logs)
	}

	// Without an error link a failed run stops the transform.
	tr, _ = initExecutor(t, map[string]any{"pipeline": "letter"}, schemaOf(true), m, nil, &calls)
	tr.(*pipelineExecutor).mappings = func(transform.MappingCall) (transform.Mapping, error) { return nil, failing }
	if _, _, err := transformtest.Run(context.Background(), tr, in[0]); !errors.Is(err, failing) {
		t.Errorf("err %v", err)
	}
	// Without a prepared pipeline it cannot run.
	tr = transformtest.New(t, pipelineExecutorDefinition, map[string]any{"pipeline": "letter"})
	if _, _, err := transformtest.Run(context.Background(), tr); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("err %v", err)
	}
}

func formatAll(rs []record.Record) string {
	var s []string
	for _, r := range rs {
		s = append(s, Format(r))
	}
	return strings.Join(s, " ")
}
