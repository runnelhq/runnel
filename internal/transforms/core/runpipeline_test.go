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

// fakeMapping stands in for the pipeline of a mapping: it passes the records of the
// stream on, as a pipeline from core.from-result straight to core.to-result would.
type fakeMapping struct {
	out record.Schema
	ok  bool
	// change changes each record inside the "pipeline".
	change func(*record.Record)
}

func (m fakeMapping) Output() (record.Schema, bool) { return m.out, m.ok }

func (m fakeMapping) Run(_ context.Context, s *transform.Stream) (*transform.MappingRun, error) {
	run := &transform.MappingRun{Pipeline: "clean", RunID: "inner", Status: "succeeded"}
	s.Log(slog.LevelInfo, "inner line")
	for b := range s.In {
		for i := range b {
			if s.Received != nil {
				s.Received(&b[i])
			}
			if m.change != nil {
				m.change(&b[i])
			}
			if err := s.Emit(b[i]); err != nil {
				return run, err
			}
		}
	}
	return run, nil
}

func schemaOf(open bool, names ...string) record.Schema {
	s := record.Schema{Open: open}
	for _, n := range names {
		s = s.With(n, record.String)
	}
	return s
}

func TestRunPipelineConfig(t *testing.T) {
	for _, tt := range []struct {
		with map[string]any
		want string
	}{
		{map[string]any{}, `missing required field "pipeline"`},
		{map[string]any{"pipeline": ""}, "no pipeline given"},
		{map[string]any{"pipeline": "${NAME}"}, "not ${…} or {{ … }}"},
		{map[string]any{"pipeline": "pipelines/a.pipeline.yaml"}, "name"},
		{map[string]any{"pipeline": "a", "params": map[string]any{"X": "{{ 1 }}"}}, "{{ … }} is not evaluated here"},
		{map[string]any{"pipeline": "a", "input": []any{map[string]any{"name": "a"}}}, `missing required field "input[0].as"`},
		{map[string]any{"pipeline": "a", "input": []any{map[string]any{"name": "", "as": "b"}}}, "every entry needs name and as"},
		{map[string]any{"pipeline": "a", "input": []any{map[string]any{"name": "a", "as": "b"}, map[string]any{"name": "a", "as": "c"}}}, `"a" is renamed twice`},
		{map[string]any{"pipeline": "a", "output": []any{map[string]any{"name": "a", "as": "c"}, map[string]any{"name": "b", "as": "c"}}}, `"c" would exist twice`},
	} {
		if _, err := runPipelineDefinition.New(tt.with); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: %v, want %q", tt.with, err, tt.want)
		}
	}
	if _, err := runPipelineDefinition.New(map[string]any{"pipeline": "clean", "params": map[string]any{"N": 3, "X": "${X}"}}); err != nil {
		t.Error(err)
	}
}

// initMapping runs Init with a mapping that returns out; call is what it was asked for.
func initMapping(t *testing.T, with map[string]any, in record.Schema, m transform.Mapping, mapErr error) (record.Schema, *transform.InitContext, transform.MappingCall) {
	t.Helper()
	tr := transformtest.New(t, runPipelineDefinition, with)
	var call transform.MappingCall
	ic := transform.NewInitContext(in)
	ic.Mappings = func(c transform.MappingCall) (transform.Mapping, error) { call = c; return m, mapErr }
	out, err := tr.(transform.Initializer).Init(ic)
	if err != nil {
		t.Fatal(err)
	}
	return out, ic, call
}

func problems(ic *transform.InitContext) string {
	var msgs []string
	for _, p := range ic.Problems() {
		msgs = append(msgs, p.Path+": "+p.Message)
	}
	return strings.Join(msgs, "\n")
}

func TestRunPipelineSchema(t *testing.T) {
	with := map[string]any{"pipeline": "clean", "params": map[string]any{"COUNTRY": "DE"},
		"input":  []any{map[string]any{"name": "kdStrasse", "as": "street"}},
		"output": []any{map[string]any{"name": "street", "as": "kdStrasse"}, map[string]any{"name": "valid", "as": "ok"}}}
	inner := fakeMapping{out: schemaOf(false, "id", "street", "valid"), ok: true}
	out, ic, call := initMapping(t, with, schemaOf(false, "id", "kdStrasse"), inner, nil)
	if p := problems(ic); p != "" {
		t.Errorf("problems: %s", p)
	}
	// The pipeline gets the fields under their new names, in their places, and the
	// parameters; the schema after it has the names of output.
	if call.Name != "clean" || call.Params["COUNTRY"] != "DE" || strings.Join(call.In.Names(), ",") != "id,street" {
		t.Errorf("call %+v", call)
	}
	if strings.Join(out.Names(), ",") != "id,kdStrasse,ok" || out.Open {
		t.Errorf("out %+v", out)
	}

	// A field that does not reach core.to-result, a name that exists twice, a field
	// that is not in the incoming records.
	with = map[string]any{"pipeline": "clean",
		"input":  []any{map[string]any{"name": "kdStrase", "as": "street"}, map[string]any{"name": "id", "as": "nr"}},
		"output": []any{map[string]any{"name": "vaild", "as": "ok"}, map[string]any{"name": "street", "as": "id"}}}
	_, ic, _ = initMapping(t, with, schemaOf(false, "id", "kdStrasse", "nr2", "nr"), inner, nil)
	for _, want := range []string{
		`input[0].name: field "kdStrase" does not exist in the incoming records (did you mean "kdStrasse"?)`,
		`input[1].as: the field "nr" exists already in the incoming records and would exist twice`,
		`output[0].name: field "vaild" does not reach core.to-result of pipeline clean (did you mean "valid"?) (fields: id, street, valid)`,
		`output[1].as: the field "id" exists already in the records at core.to-result of pipeline clean`,
	} {
		if !strings.Contains(problems(ic), want) {
			t.Errorf("missing %q in\n%s", want, problems(ic))
		}
	}

	// In an open schema a renamed field it does not know may still come; a field of the
	// new name that is not renamed gives way to the renamed one.
	with = map[string]any{"pipeline": "clean", "input": []any{map[string]any{"name": "x", "as": "street"}, map[string]any{"name": "a", "as": "b"}}}
	_, ic, call = initMapping(t, with, schemaOf(true, "street", "a"), fakeMapping{out: record.OpenSchema(), ok: true}, nil)
	if got := strings.Join(call.In.Names(), ","); got != "b,street" || !call.In.Open {
		t.Errorf("in %v (%s)", call.In, problems(ic))
	}

	// Without core.to-result nothing comes back; renaming it is an error.
	out, ic, _ = initMapping(t, map[string]any{"pipeline": "write", "output": []any{map[string]any{"name": "a", "as": "b"}}},
		schemaOf(false, "a"), fakeMapping{}, nil)
	if len(out.Fields) != 0 || out.Open || !strings.Contains(problems(ic), "output: pipeline write has no core.to-result") {
		t.Errorf("out %+v, %s", out, problems(ic))
	}

	// A pipeline that cannot be prepared is an error at pipeline; its records are unknown.
	out, ic, _ = initMapping(t, map[string]any{"pipeline": "x"}, schemaOf(false, "a"), nil, errors.New("pipeline x calls itself (x → x)"))
	if !out.Open || problems(ic) != "pipeline: pipeline x calls itself (x → x)" {
		t.Errorf("out %+v, %s", out, problems(ic))
	}

	// Without Mappings (e.g. the schemas of a test) the records count as unknown.
	tr := transformtest.New(t, runPipelineDefinition, map[string]any{"pipeline": "x"})
	if out, err := tr.(transform.Initializer).Init(transform.NewInitContext(schemaOf(false, "a"))); err != nil || !out.Open {
		t.Errorf("%v %v", out, err)
	}
}

func TestRunPipelineProcess(t *testing.T) {
	with := map[string]any{"pipeline": "clean",
		"input":  []any{map[string]any{"name": "kdStrasse", "as": "street"}},
		"output": []any{map[string]any{"name": "street", "as": "kdStrasse"}, map[string]any{"name": "flag", "as": "id"}}}
	tr := transformtest.New(t, runPipelineDefinition, with)
	// The pipeline adds a field flag; renamed to id, it replaces the field id.
	ic := transform.NewInitContext(schemaOf(true))
	ic.Mappings = func(transform.MappingCall) (transform.Mapping, error) {
		return fakeMapping{ok: true, out: record.OpenSchema(), change: func(r *record.Record) {
			v, _ := r.Get("street")
			r.Set("street", strings.ToUpper(v.(string)))
			r.Set("flag", true)
		}}, nil
	}
	if _, err := tr.(transform.Initializer).Init(ic); err != nil {
		t.Fatal(err)
	}
	var in []record.Record
	for _, s := range []string{"a", "b"} {
		in = append(in, record.New(record.Field{Name: "id", Value: 1}, record.Field{Name: "kdStrasse", Value: s}))
	}
	out, logs, err := transformtest.Run(context.Background(), tr, in...)
	if err != nil || len(out) != 2 {
		t.Fatalf("%v %v", out, err)
	}
	if got := Format(out[1]); got != `{kdStrasse: "B", id: true}` {
		t.Errorf("record %s", got)
	}
	var warnings []string
	for _, l := range logs {
		if l.Level == slog.LevelWarn {
			warnings = append(warnings, l.Msg)
		}
	}
	// The log of the pipeline goes to that of the transform; a replaced field is told once.
	if len(logs) == 0 || logs[0].Msg != "inner line" || len(warnings) != 1 || !strings.Contains(warnings[0], "output: a renamed field replaced") {
		t.Errorf("logs %v", logs)
	}
	// What the pipeline reports of its run stays for the event of the transform (S56c2).
	if run := tr.(transform.Mapped).MappingRun(); run == nil || run.RunID != "inner" {
		t.Errorf("run %+v", run)
	}

	// Without a prepared pipeline it cannot run.
	tr = transformtest.New(t, runPipelineDefinition, map[string]any{"pipeline": "clean"})
	if _, _, err := transformtest.Run(context.Background(), tr); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("err %v", err)
	}
}
