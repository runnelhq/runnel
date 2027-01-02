package prepare

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/transforms"
)

// TestPreview runs examples/pipelines/pipelines/customers.pipeline.yaml up to "types"
// (S44): read and types run, the outputs after them do not; the records of the links of
// types and its output are kept.
func TestPreview(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	data, err := os.ReadFile(filepath.Join(root, "examples", "pipelines", "pipelines", "customers.pipeline.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// The pipeline reads data/customers.csv relative to the project folder (ADR 0020).
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	csv := filepath.Join(dir, "data", "customers.csv")
	if err := os.WriteFile(csv, []byte("kdnr;name;umsatz\n4711;A;1.000,50\n4712;B;k. A.\n4713;C;2,00\n4714;D;0,00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "project.yaml"), []byte("kind: Project\napiVersion: runnel/v1\nname: preview\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "path: data/customers.csv") {
		t.Fatal("the example no longer reads data/customers.csv")
	}
	// Outputs write into the folder; nothing may be written.
	text = strings.ReplaceAll(text, "${OUTPUT}", filepath.ToSlash(filepath.Join(dir, "out.csv")))
	text = strings.ReplaceAll(text, "${REJECTED}", filepath.ToSlash(filepath.Join(dir, "rejected.csv")))

	p, err := Pipeline(PipelineSpec{Start: Start{Name: "customers.pipeline.yaml", Data: []byte(text), ProjectDir: dir, Transforms: transforms.Builtin()},
		Preview: &PreviewSpec{UpTo: "types", Limit: 3}})
	if err != nil {
		t.Fatal(err)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	// Links of the preview, in the order of the file, and the output.
	links := p.Pipeline.Links
	var got []string
	for i, orig := range p.Preview.Links {
		name := "output"
		if orig >= 0 {
			name = links[orig].From + ">" + links[orig].To
		}
		got = append(got, fmt.Sprintf("%s:%d", name, len(res.Samples[i])))
	}
	if fmt.Sprint(got) != "[read>types:3 types>rejected:1 types>active:2 output:2]" || p.Preview.Output != 3 {
		t.Errorf("links %v, output %d", got, p.Preview.Output)
	}
	if c := res.Counts["read"]; c.Written != 3 {
		t.Errorf("read wrote %d records, want the limit 3", c.Written)
	}
	if _, ok := res.Counts["active"]; !ok {
		t.Error("the target of a link of types does not receive its records")
	}
	if _, ok := res.Counts["map"]; ok {
		t.Error("map runs, but is after types")
	}
	// Only the input is there; out.csv and rejected.csv were not written.
	if files, _ := filepath.Glob(filepath.Join(dir, "*.csv")); len(files) != 0 {
		t.Errorf("files written: %v", files)
	}
	if v, _ := res.Samples[p.Preview.Output][0].Get("kdnr"); v != int64(4711) {
		t.Errorf("output: kdnr %#v", v)
	}

	_, err = Pipeline(PipelineSpec{Start: Start{Name: "x.pipeline.yaml", Data: []byte(text), Transforms: transforms.Builtin()},
		Preview: &PreviewSpec{UpTo: "nope", Limit: 3}})
	if err == nil || !strings.Contains(err.Error(), `no transform "nope"`) {
		t.Errorf("unknown transform: %v", err)
	}
}

// TestPreviewOutputWithoutSecret: the preview replaces outputs, so their connections and
// secrets are not needed (S117a2).
func TestPreviewOutputWithoutSecret(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"project.yaml":        "kind: Project\napiVersion: runnel/v1\nname: preview\n",
		"crm.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ntype: postgres\nwith:\n  host: db.example.com\n  database: crm\n  user: app\n  password: ${secret:env/RUNNEL_TEST_MISSING_PASSWORD}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	text := "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: gen, type: core.generate-rows, with: { count: 2 } }\n" +
		"  - { id: save, type: db.table-output, with: { connection: crm, table: rows } }\nlinks:\n  - { from: gen, to: save }\n"
	p, err := Pipeline(PipelineSpec{Start: Start{Name: "load.pipeline.yaml", Data: []byte(text), ProjectDir: dir, Transforms: transforms.Builtin()},
		Preview: &PreviewSpec{UpTo: "gen", Limit: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(context.Background()); res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	if _, err := Pipeline(PipelineSpec{Start: Start{Name: "load.pipeline.yaml", Data: []byte(text), ProjectDir: dir, Transforms: transforms.Builtin()}}); err == nil ||
		!strings.Contains(err.Error(), "RUNNEL_TEST_MISSING_PASSWORD") {
		t.Errorf("a real run without the secret: %v", err)
	}
}
