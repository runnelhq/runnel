package transforms

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
)

// outputs are the transforms that write a file, with an extension their path may have.
var outputs = []struct{ typ, ext string }{
	{"csv.output", ".csv"},
	{"excel.output", ".xlsx"},
	{"json.output", ".json"},
	{"xml.output", ".xml"},
}

// pathPipeline returns a pipeline that writes two records with the output typ to path.
func pathPipeline(t *testing.T, typ, path string) *model.Pipeline {
	t.Helper()
	body := fmt.Sprintf(`kind: Pipeline
apiVersion: runnel/v1
parameters:
  - { name: DIR, default: out }
  - { name: EMPTY, default: "" }
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "2", numberField: n } }
  - id: write
    type: %s
    with:
      path: %q
links:
  - { from: gen, to: write }
`, typ, path)
	p, err := model.ParsePipeline("test.pipeline.yaml", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if diags := p.Validate(); diags.HasErrors() {
		t.Fatal(diags)
	}
	return p
}

// runPath runs the pipeline of pathPipeline in dir as the project folder, started at a
// fixed time.
func runPath(t *testing.T, dir, typ, path string) pipeline.Result {
	t.Helper()
	p := pathPipeline(t, typ, path)
	started := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	r, err := pipeline.Prepare(p, pipeline.Options{Registry: Builtin(), BaseDir: dir, RunID: "R1",
		Scope: model.PipelineScope(p, nil, nil, nil, nil), Now: func() time.Time { return started }})
	if err != nil {
		t.Fatal(err)
	}
	return r.Run(context.Background())
}

// The path of an output evaluates {{ … }} once per run (S79), with ${…} resolved before.
func TestOutputPathExpressions(t *testing.T) {
	for _, o := range outputs {
		for _, tt := range []struct{ path, file string }{
			{"out/{{ transform.id }}" + o.ext, "out/write" + o.ext},
			{"${DIR}/{{ transform.type }}-{{ formatDate(run.startedAt, 'yyyy-MM-dd') }}" + o.ext, "out/" + o.typ + "-2026-11-30" + o.ext},
			{"{{ params.DIR + '/' + run.id }}" + o.ext, "out/R1" + o.ext},
			{"out/plain" + o.ext, "out/plain" + o.ext},
		} {
			t.Run(o.typ+" "+tt.path, func(t *testing.T) {
				dir := t.TempDir()
				if err := os.Mkdir(filepath.Join(dir, "out"), 0o755); err != nil {
					t.Fatal(err)
				}
				if res := runPath(t, dir, o.typ, tt.path); res.Status != pipeline.Succeeded {
					t.Fatalf("%s: %v", res.Status, res.Err)
				}
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(tt.file))); err != nil {
					t.Errorf("%s not written: %v", tt.file, err)
				}
			})
		}
	}
}

// Without a record, the path is checked when the pipeline is checked: record and unknown
// names are errors at the position of path.
func TestOutputPathCheck(t *testing.T) {
	for _, o := range outputs {
		for _, tt := range []struct{ path, want string }{
			{"out/{{ record.n }}" + o.ext, "record is not available in path; the path is evaluated once per run"},
			{"out/{{ record.n }}-${DIR}" + o.ext, "record is not available in path; the path is evaluated once per run"},
			{"out/{{ result.n }}" + o.ext, "path: expression {{ result.n }}: unknown name result"},
			{"out/{{ transform.id " + o.ext, `path: expression {{ transform.id ` + o.ext + ` }}: missing closing "}}"`},
		} {
			t.Run(o.typ+" "+tt.path, func(t *testing.T) {
				diags := pipeline.Check(pathPipeline(t, o.typ, tt.path), pipeline.Options{Registry: Builtin()})
				if len(diags) != 1 {
					t.Fatalf("got %v, want one error", diags)
				}
				d := diags[0]
				want := fmt.Sprintf("transform %q (%s): %s", "write", o.typ, tt.want)
				if d.Msg != want || d.Path != "$.transforms[1].with.path" || d.Pos.Line != 11 {
					t.Errorf("got %s at %s (%d:%d), want %q at $.transforms[1].with.path", d.Msg, d.Path, d.Pos.Line, d.Pos.Column, want)
				}
			})
		}
	}
	// ${…} and {{ … }} with the values of the run pass.
	for _, o := range outputs {
		p := pathPipeline(t, o.typ, "${DIR}/{{ transform.id }}-{{ run.id }}-{{ params.DIR }}"+o.ext)
		if diags := pipeline.Check(p, pipeline.Options{Registry: Builtin()}); len(diags) > 0 {
			t.Errorf("%s: %v", o.typ, diags)
		}
	}
}

// A path that cannot be evaluated, or gives an empty path or one with a line break,
// stops the run when it starts, before anything is written.
func TestOutputPathRunErrors(t *testing.T) {
	for _, o := range outputs {
		for _, tt := range []struct{ path, want string }{
			{"out/{{ fromJSON('x') }}" + o.ext, `transform "write": path: expression {{ fromJSON('x') }}: `},
			{"{{ params.EMPTY }}", `transform "write": path: "{{ params.EMPTY }}" gives an empty path`},
			{"out/{{ 'a\\nb' }}" + o.ext, `which contains a line break or another control character`},
		} {
			t.Run(o.typ+" "+tt.path, func(t *testing.T) {
				dir := t.TempDir()
				res := runPath(t, dir, o.typ, tt.path)
				if res.Status != pipeline.Failed || res.Err == nil || !strings.Contains(res.Err.Error(), tt.want) {
					t.Fatalf("%s: %v, want an error with %q", res.Status, res.Err, tt.want)
				}
				if entries, _ := os.ReadDir(dir); len(entries) > 0 {
					t.Errorf("written: %v", entries)
				}
			})
		}
	}
}

// TestOutputFolder checks that every output creates the missing folders of its path, and
// reports a folder it cannot create.
func TestOutputFolder(t *testing.T) {
	for _, o := range outputs {
		t.Run(o.typ, func(t *testing.T) {
			dir := t.TempDir()
			if r := runPath(t, dir, o.typ, "new/sub/data"+o.ext); r.Err != nil {
				t.Fatal(r.Err)
			}
			if info, err := os.Stat(filepath.Join(dir, "new", "sub", "data"+o.ext)); err != nil || info.Size() == 0 {
				t.Errorf("file: %v, %v", info, err)
			}
			if err := os.WriteFile(filepath.Join(dir, "taken"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if r := runPath(t, dir, o.typ, "taken/data"+o.ext); r.Err == nil || !strings.Contains(r.Err.Error(), `cannot write "taken/data`+o.ext+`"`) {
				t.Errorf("below a file: %v", r.Err)
			}
		})
	}
}
