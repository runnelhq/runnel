package check

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transforms"
)

// TestPipelineMappings: "runnel validate" checks a mapping like the run before it, also
// the fields through its pipeline (ADR 0021), without preparing it to run.
func TestPipelineMappings(t *testing.T) {
	inner := `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: in, type: core.from-result }
  - { id: pick, type: core.select-fields, with: { fields: [ { name: street } ] } }
  - { id: out, type: core.to-result }
links:
  - { from: in, to: pick }
  - { from: pick, to: out }
`
	main := func(with string) string {
		return `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "1", fields: [ { name: kdStrasse, value: x } ] } }
  - { id: clean, type: core.run-pipeline, with: ` + with + ` }
  - { id: use, type: core.select-fields, with: { fields: [ { name: kdStrasse } ] } }
links:
  - { from: gen, to: clean }
  - { from: clean, to: use }
`
	}
	for _, tt := range []struct{ with, want string }{
		{"{ pipeline: inner, input: [ { name: kdStrasse, as: street } ], output: [ { name: street, as: kdStrasse } ] }", ""},
		// Without renaming, the inner pipeline does not find its field; the outer one not its own.
		{"{ pipeline: inner }", `main.pipeline.yaml:5:61: transform "clean": pipeline inner cannot be started: pipelines/inner.pipeline.yaml:5:69: transform "pick": field "street" does not exist in the incoming records (fields: kdStrasse)`},
		{"{ pipeline: inner, input: [ { name: kdStrasse, as: street } ] }", `main.pipeline.yaml:6:68: transform "use": field "kdStrasse" does not exist in the incoming records (fields: street)`},
		{"{ pipeline: main }", `transform "clean": pipeline main calls itself (main → main)`},
	} {
		dir := project(t, map[string]string{"pipelines/inner.pipeline.yaml": inner, "pipelines/main.pipeline.yaml": main(tt.with)})
		file := filepath.Join(dir, "pipelines", "main.pipeline.yaml")
		p, err := model.LoadPipeline(file)
		if err != nil {
			t.Fatal(err)
		}
		project, err := model.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		got := Pipeline(p, p.Validate(), transforms.Builtin(), project, "", file)
		if tt.want == "" && got.HasErrors() || tt.want != "" && !strings.Contains(got.Error(), tt.want) {
			t.Errorf("%s:\n%v\nwant %q", tt.with, got, tt.want)
		}
	}
}

// TestMappedSchema: the schemas for the editor give a mapping the fields at core.to-result
// of its pipeline, before the renames of output (S56c1).
func TestMappedSchema(t *testing.T) {
	inner := `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: in, type: core.from-result }
  - { id: add, type: core.calculate, with: { fields: [ { name: valid, value: "{{ record.city != '' }}" } ] } }
  - { id: out, type: core.to-result }
links:
  - { from: in, to: add }
  - { from: add, to: out }
`
	main := `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "1", fields: [ { name: ort, value: x } ] } }
  - { id: city, type: core.run-pipeline, with: { pipeline: inner, input: [ { name: ort, as: city } ], output: [ { name: valid, as: hasCity } ] } }
  - { id: use, type: core.dummy }
links:
  - { from: gen, to: city }
  - { from: city, to: use }
`
	dir := project(t, map[string]string{"pipelines/inner.pipeline.yaml": inner, "pipelines/main.pipeline.yaml": main})
	file := filepath.Join(dir, "pipelines", "main.pipeline.yaml")
	p, err := model.LoadPipeline(file)
	if err != nil {
		t.Fatal(err)
	}
	reg := transforms.Builtin()
	s := pipeline.Schemas(p, pipeline.Options{Registry: reg, Mappings: Mappings(Blocks(dir, file), reg, CallerOf(file))})
	got := s["city"].Mapped
	if got == nil || strings.Join(got.Names(), ",") != "city,valid" {
		t.Fatalf("mapped = %+v, want city,valid", got)
	}
	if out := strings.Join(s["city"].Output.Names(), ","); out != "city,hasCity" {
		t.Errorf("output = %s, want city,hasCity", out)
	}
	if s["use"].Mapped != nil {
		t.Errorf("use: mapped = %+v, want none", s["use"].Mapped)
	}
}
