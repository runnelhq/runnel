package prepare

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/transforms"
)

// cleanPipeline is the pipeline of a mapping: it upper-cases street and sets country.
const cleanPipeline = `kind: Pipeline
apiVersion: runnel/v1
parameters:
  - { name: COUNTRY, required: true }
transforms:
  - { id: in, type: core.from-result }
  - id: upper
    type: core.calculate
    with:
      fields:
        - { name: street, value: "{{ upper(record.street) }}" }
        - { name: country, value: "{{ params.COUNTRY }}" }
  - { id: out, type: core.to-result, with: { maxRecords: "1" } }
links:
  - { from: in, to: upper }
  - { from: upper, to: out }
`

// mainPipeline passes count records through the mapping (with) to core.to-result;
// small buffers make the records wait for each other (backpressure).
func mainPipeline(count int, with string) string {
	return fmt.Sprintf(`kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "%d", numberField: nr, fields: [ { name: kdStrasse, value: hauptstr } ] } }
  - id: clean
    type: core.run-pipeline
    with:
%s
  - { id: out, type: core.to-result, with: { maxRecords: "1000000" } }
links:
  - { from: gen, to: clean }
  - { from: clean, to: out }
settings: { batchSize: 10, bufferSize: 100 }
`, count, with)
}

const cleanWith = `      pipeline: clean
      params: { COUNTRY: AT }
      input: [ { name: kdStrasse, as: street } ]
      output: [ { name: street, as: kdStrasse } ]`

// pipelineLog collects the log of a pipeline run.
type pipelineLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *pipelineLog) observe(e pipeline.Event) {
	if e.Kind == pipeline.Log {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.lines = append(l.lines, e.Level.String()+" ["+e.TransformID+"] "+e.Message)
	}
}

func (l *pipelineLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// prepareMain prepares pipelines/main.pipeline.yaml of the project dir.
func prepareMain(t testing.TB, dir string) (*PreparedPipeline, *pipelineLog, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "pipelines", "main.pipeline.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	log := &pipelineLog{}
	p, err := Pipeline(PipelineSpec{Start: Start{Name: "pipelines/main.pipeline.yaml", File: filepath.Join(dir, "pipelines", "main.pipeline.yaml"), Data: data, ProjectDir: dir,
		Transforms: transforms.Builtin()}, Observer: log.observe})
	return p, log, err
}

func TestMapping(t *testing.T) {
	dir := project(t, map[string]string{
		"pipelines/clean.pipeline.yaml": cleanPipeline,
		"pipelines/main.pipeline.yaml":  mainPipeline(5000, cleanWith),
	})
	p, log, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	// The schema goes through the pipeline of the mapping, under the names of output.
	if s, _ := p.Runner.Schema("clean"); strings.Join(s.Names(), ",") != "nr,kdStrasse,country" || s.Open {
		t.Errorf("schema %+v", s)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v\n%s", res.Status, res.Err, log)
	}
	// All records come back, in their order, renamed back; maxRecords of the inner
	// core.to-result does not hold for a mapping.
	if len(res.Rows) != 5000 || res.Counts["clean"].Read != 5000 || res.Counts["clean"].Written != 5000 {
		t.Fatalf("%d rows, counts %+v", len(res.Rows), res.Counts["clean"])
	}
	if got := fmt.Sprint(res.Rows[4999].Map()); got != "map[country:AT kdStrasse:HAUPTSTR nr:5000]" {
		t.Errorf("record %s", got)
	}
	if v, _ := res.Rows[0].Get("nr"); v != int64(1) {
		t.Errorf("first record %v", res.Rows[0].Map())
	}
	// The log of the inner pipeline is that of the mapping, with its name before.
	for _, want := range []string{`DEBUG [clean] pipeline "clean" started, run `, "DEBUG [clean] clean/upper: read 5000, written 5000 in "} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("missing %q in log:\n%s", want, log)
		}
	}
}

func TestMappingWithoutToResult(t *testing.T) {
	dir := project(t, map[string]string{
		"pipelines/sink.pipeline.yaml": strings.NewReplacer("  - { id: out, type: core.to-result, with: { maxRecords: \"1\" } }\n", "",
			"  - { from: upper, to: out }\n", "").Replace(cleanPipeline),
		"pipelines/main.pipeline.yaml": mainPipeline(50, "      pipeline: sink\n      params: { COUNTRY: AT }\n      input: [ { name: kdStrasse, as: street } ]"),
	})
	p, log, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Succeeded || len(res.Rows) != 0 || res.Counts["clean"].Read != 50 {
		t.Errorf("%s %v: %d rows, counts %+v\n%s", res.Status, res.Err, len(res.Rows), res.Counts["clean"], log)
	}
}

func TestMappingFails(t *testing.T) {
	failing := strings.Replace(cleanPipeline, "  - { id: out,", `  - { id: boom, type: core.script, with: { script: "if (record.nr == 30) throw new Error('nr 30'); return record" } }
  - { id: out,`, 1)
	failing = strings.Replace(failing, "  - { from: upper, to: out }", "  - { from: upper, to: boom }\n  - { from: boom, to: out }", 1)
	dir := project(t, map[string]string{
		"pipelines/clean.pipeline.yaml": failing,
		"pipelines/main.pipeline.yaml":  mainPipeline(5000, cleanWith),
	})
	p, log, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Failed || !strings.Contains(fmt.Sprint(res.Err), `transform "clean": pipeline clean failed: transform "boom"`) ||
		!strings.Contains(fmt.Sprint(res.Err), "nr 30") {
		t.Errorf("%s: %v\n%s", res.Status, res.Err, log)
	}
}

func TestMappingCancelled(t *testing.T) {
	dir := project(t, map[string]string{
		"pipelines/clean.pipeline.yaml": cleanPipeline,
		"pipelines/main.pipeline.yaml":  mainPipeline(100_000_000, cleanWith),
	})
	p, _, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	done := make(chan pipeline.Result, 1)
	go func() { done <- p.Runner.Run(ctx) }()
	select {
	case res := <-done:
		if res.Status != pipeline.Cancelled {
			t.Errorf("%s: %v", res.Status, res.Err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not end after it was cancelled")
	}
}

func TestMappingChecks(t *testing.T) {
	files := map[string]string{
		"pipelines/clean.pipeline.yaml":  cleanPipeline,
		"pipelines/nofrom.pipeline.yaml": mainPipeline(1, "      pipeline: clean\n      params: { COUNTRY: AT }"),
		"pipelines/self.pipeline.yaml":   strings.Replace(mainPipeline(1, "      pipeline: self"), "  - { id: gen, type: core.generate-rows", "  - { id: in, type: core.from-result }\n  - { id: gen, type: core.generate-rows", 1),
		"pipelines/two.pipeline.yaml":    strings.Replace(cleanPipeline, "  - { id: in, type: core.from-result }", "  - { id: in, type: core.from-result }\n  - { id: in2, type: core.from-result }", 1),
	}
	// level0 → level1 → … → level11: each with core.from-result, calling the next one.
	for i := range 12 {
		files[fmt.Sprintf("pipelines/level%d.pipeline.yaml", i)] = `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: in, type: core.from-result }
  - { id: next, type: core.run-pipeline, with: { pipeline: ` + fmt.Sprintf("level%d", i+1) + ` } }
links:
  - { from: in, to: next }
`
	}
	files["pipelines/level12.pipeline.yaml"] = "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: in, type: core.from-result }\n"
	for _, tt := range []struct{ with, want string }{
		{"      pipeline: clean", "missing required parameter COUNTRY of pipeline clean"},
		{"      pipeline: clean\n      params: { COUNTRY: AT, X: 1 }", "parameter X is not declared by pipeline clean (declared: COUNTRY)"},
		{"      pipeline: missing", `unknown pipeline "missing"`},
		{"      pipeline: nofrom", "pipeline nofrom has no core.from-result to receive the records"},
		{"      pipeline: main", "pipeline main calls itself (main → main)"},
		{"      pipeline: self", "pipeline self calls itself (main → self → self)"},
		{"      pipeline: two", "pipeline two has 2 transforms core.from-result (in, in2); a mapping needs exactly one"},
		{"      pipeline: level0", "pipelines and workflows are nested more than 10 levels deep (main → level0 → level1 → level2 → level3 → level4 → level5 → level6 → level7 → level8 → level9 → level10)"},
		{cleanWith + "\n      extra: 1", `unknown field "extra"`},
	} {
		files["pipelines/main.pipeline.yaml"] = mainPipeline(1, tt.with)
		dir := project(t, files)
		if _, _, err := prepareMain(t, dir); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.with, err, tt.want)
		}
	}
}

// BenchmarkMapping measures records through a mapping with two renamed fields against
// the same transforms in the pipeline itself (ADR 0021, S56).
func BenchmarkMapping(b *testing.B) {
	const count = 100_000
	inline := strings.Replace(mainPipeline(count, ""), `  - id: clean
    type: core.run-pipeline
    with:
`, `  - { id: clean, type: core.calculate, with: { fields: [ { name: kdStrasse, value: "{{ upper(record.kdStrasse) }}" }, { name: country, value: AT } ] } }
`, 1)
	for _, tt := range []struct{ name, main string }{{"inline", inline}, {"mapping", mainPipeline(count, cleanWith)}} {
		b.Run(tt.name, func(b *testing.B) {
			dir := project(b, map[string]string{"pipelines/clean.pipeline.yaml": cleanPipeline, "pipelines/main.pipeline.yaml": tt.main})
			b.ReportAllocs()
			for range b.N {
				p, _, err := prepareMain(b, dir)
				if err != nil {
					b.Fatal(err)
				}
				if res := p.Runner.Run(context.Background()); res.Status != pipeline.Succeeded || len(res.Rows) != count {
					b.Fatalf("%s %v %d", res.Status, res.Err, len(res.Rows))
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*count), "ns/record")
		})
	}
}
