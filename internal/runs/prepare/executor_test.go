package prepare

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
)

// executorPipeline runs clean once per record with COUNTRY from the record (ADR 0021,
// section 4): the records of core.to-result go to rows (out), the records themselves
// to done, the failed ones to failed.
func executorPipeline(count int, with string) string {
	return fmt.Sprintf(`kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "%d", numberField: nr, fields: [ { name: kdStrasse, value: hauptstr } ] } }
  - { id: land, type: core.calculate, with: { fields: [ { name: land, value: "{{ record.nr %% 3 == 0 ? '' : 'AT' }}" } ] } }
  - id: per
    type: core.pipeline-executor
    copies: 2
    with:
%s
  - { id: out, type: core.to-result, with: { maxRecords: "1000000" } }
  - { id: done, type: core.dummy }
  - { id: failed, type: core.dummy }
links:
  - { from: gen, to: land }
  - { from: land, to: per }
  - { from: per, to: out }
  - { from: per, to: done }
  - { from: per, to: failed, type: error }
`, count, with)
}

const executorWith = `      pipeline: clean
      params: { COUNTRY: "{{ record.land }}" }
      rows: out
      input: [ { name: kdStrasse, as: street } ]
      output: [ { name: street, as: kdStrasse } ]`

// cleanRequired is clean with a COUNTRY from a fixed list.
var cleanRequired = strings.Replace(cleanPipeline, "{ name: COUNTRY, required: true }", `{ name: COUNTRY, required: true, enum: [AT, DE] }`, 1)

func TestExecutor(t *testing.T) {
	dir := project(t, map[string]string{
		"pipelines/clean.pipeline.yaml": cleanRequired,
		"pipelines/main.pipeline.yaml":  executorPipeline(9, executorWith),
	})
	p, log, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	// rows get the schema at core.to-result under the names of output; the other links
	// the incoming records.
	if s, _ := p.Runner.Schema("out"); strings.Join(s.Names(), ",") != "nr,kdStrasse,land,country" {
		t.Errorf("rows schema %+v", s)
	}
	if s, _ := p.Runner.Schema("done"); strings.Join(s.Names(), ",") != "nr,kdStrasse,land" {
		t.Errorf("main schema %+v", s)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v\n%s", res.Status, res.Err, log)
	}
	// Every third record has no country: its run fails on the parameter, the record
	// goes to the error link; the others come back from the pipeline and pass on as
	// they came.
	if c := res.Counts; c["per"].Read != 9 || c["out"].Read != 6 || c["done"].Read != 6 || c["failed"].Read != 3 || c["per"].Errors != 3 {
		t.Fatalf("counts %+v\n%s", c, log)
	}
	for _, r := range res.Rows {
		if got := fmt.Sprint(r.Map()); !strings.Contains(got, "country:AT kdStrasse:HAUPTSTR land:AT") {
			t.Errorf("record %s", got)
		}
	}
	if strings.Contains(log.String(), "0 runs of pipeline") {
		t.Errorf("a copy without records logs its runs:\n%s", log)
	}
	for _, want := range []string{"runs of pipeline clean", `pipeline "clean" started, run `} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("missing %q in log:\n%s", want, log)
		}
	}
}

func TestExecutorChecks(t *testing.T) {
	for _, tt := range []struct{ with, want string }{
		// A parameter from the record counts as given; others are checked as for a mapping.
		{"      pipeline: clean\n      params: { NOPE: \"{{ record.nr }}\" }", "parameter NOPE is not declared by pipeline clean"},
		{"      pipeline: clean", "missing required parameter COUNTRY of pipeline clean"},
		{"      pipeline: clean\n      params: { COUNTRY: AT }\n      rows: outt", `no data link leads to "outt" (did you mean "out"?)`},
		{"      pipeline: clean\n      params: { COUNTRY: \"{{ record.lnd }}\" }", `field "lnd" does not exist in the incoming records (did you mean "land"?)`},
		{"      pipeline: main\n      params: { COUNTRY: AT }", "pipeline main calls itself"},
	} {
		dir := project(t, map[string]string{"pipelines/clean.pipeline.yaml": cleanRequired, "pipelines/main.pipeline.yaml": executorPipeline(1, tt.with)})
		if _, _, err := prepareMain(t, dir); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.with, err, tt.want)
		}
	}
}

// BenchmarkExecutor measures a run of the pipeline per record and per group of 100
// (S25d): each run prepares the pipeline with the parameters of its first record (ADR
// 0021, section 4).
func BenchmarkExecutor(b *testing.B) {
	const count = 1000
	for _, bb := range []struct{ name, with string }{{"record", ""}, {"group100", "\n      groupBy: size\n      groupSize: 100"}} {
		b.Run(bb.name, func(b *testing.B) {
			dir := project(b, map[string]string{"pipelines/clean.pipeline.yaml": cleanPipeline,
				"pipelines/main.pipeline.yaml": strings.Replace(executorPipeline(count, executorWith+bb.with), `'' : 'AT'`, `'DE' : 'AT'`, 1)})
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

// Groups of records with the same value run together; results gets a record per run
// with its parameters (S25d).
func TestExecutorGroups(t *testing.T) {
	main := strings.Replace(executorPipeline(9, `      pipeline: clean
      params: { COUNTRY: "{{ record.land }}" }
      rows: out
      results: runs
      groupBy: field
      groupField: land
      input: [ { name: kdStrasse, as: street } ]`), "copies: 2", "copies: 1", 1)
	main = strings.Replace(main, "  - { id: done, type: core.dummy }", "  - { id: done, type: core.dummy }\n  - { id: runs, type: core.dummy }", 1)
	main = strings.Replace(main, "  - { from: per, to: done }", "  - { from: per, to: done }\n  - { from: per, to: runs }", 1)
	// land: AT AT '' AT AT '' …: groups of two records with AT, one without a country.
	dir := project(t, map[string]string{"pipelines/clean.pipeline.yaml": cleanRequired, "pipelines/main.pipeline.yaml": main})
	p, log, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := p.Runner.Schema("runs"); strings.Join(s.Names(), ",") != "runId,status,rows,durationMs,error,COUNTRY" {
		t.Errorf("results schema %+v", s)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v\n%s", res.Status, res.Err, log)
	}
	if c := res.Counts; c["runs"].Read != 6 || c["out"].Read != 6 || c["done"].Read != 6 || c["failed"].Read != 3 {
		t.Fatalf("counts %+v\n%s", c, log)
	}
	if !strings.Contains(log.String(), "6 runs of pipeline clean: 3 succeeded, 3 failed; 6 records for rows") {
		t.Errorf("log:\n%s", log)
	}
}
