package check

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// joinWorkflow has two lists that both lead to pack; body is added to pack, links after
// the two links to pack.
func joinWorkflow(body, links string) string {
	return `kind: Workflow
apiVersion: runnel/v1
name: join
actions:
  - { id: start, type: core.start }
  - { id: listCsv, type: file.list, with: { folder: in, pattern: "*.csv" } }
  - { id: listTxt, type: file.list, with: { folder: in, pattern: "*.txt" } }
  - id: pack
    type: archive.create
` + body + `
  - { id: done, type: core.log, with: { message: "{{ result.output.path }}" } }
links:
  - { from: start, to: listCsv }
  - { from: start, to: listTxt }
  - { from: listCsv, to: pack }
  - { from: pack, to: done, when: "{{ result.success }}" }
` + links
}

func resultWarnings(t *testing.T, src string) []string {
	t.Helper()
	w, err := model.ParseWorkflow("join.workflow.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range ResultWithJoins(w) {
		out = append(out, d.Error())
	}
	return out
}

func TestResultWithJoins(t *testing.T) {
	const want = `action "pack" uses result, but it has links from 2 actions: result is the result of whichever finished last; use results.listCsv or results.listTxt instead`
	usesResult := `    forEach: "{{ result.output }}"
    with:
      source: "{{ row.path }}"
      target: "out/{{ len(result.output) }}.zip"
      ifExists: replace`
	got := resultWarnings(t, joinWorkflow(usesResult, "  - { from: listTxt, to: pack }\n"))
	if len(got) != 2 ||
		!strings.HasPrefix(got[0], "join.workflow.yaml:10:14: warning: ") || !strings.HasSuffix(got[0], want) ||
		!strings.HasPrefix(got[1], "join.workflow.yaml:13:15: warning: ") || !strings.HasSuffix(got[1], want) {
		t.Fatalf("warnings = %q", got)
	}

	for name, src := range map[string]string{
		// One incoming link: result is the action before.
		"one link": joinWorkflow(usesResult, ""),
		// Two links from the same action: result is that action either way.
		"same action": joinWorkflow(usesResult, "  - { from: listCsv, to: pack, when: failure }\n"),
		// A loop link starts a new iteration; disabled links do not fire.
		"loop":     joinWorkflow(usesResult, "  - { from: done, to: pack, loop: true }\n"),
		"disabled": joinWorkflow(usesResult, "  - { from: listTxt, to: pack, disabled: true }\n"),
		// With first and each, result is the action whose link started pack.
		"first": joinWorkflow("    join: first\n"+usesResult, "  - { from: listTxt, to: pack }\n"),
		"each":  joinWorkflow("    join: each\n"+usesResult, "  - { from: listTxt, to: pack }\n"),
		// results.<id> is fine; result in a link condition is the action the link starts from.
		"results": joinWorkflow(`    forEach: "{{ append(results.listCsv.output, results.listTxt.output) }}"
    with: { source: "{{ row.path }}", target: "out/{{ row.name }}.zip" }`,
			"  - { from: listTxt, to: pack, when: \"{{ result.success }}\" }\n"),
		// The code of a script is not an expression (ADR 0028).
		"script": strings.Replace(joinWorkflow(`    with: { source: a, target: b.zip }`, "  - { from: listTxt, to: pack }\n"),
			"type: archive.create\n    with: { source: a, target: b.zip }",
			"type: core.script\n    with: { script: \"const r = `{{ result.x }}`\" }", 1),
	} {
		if name == "script" && !strings.Contains(src, "core.script") {
			t.Fatal("script: the workflow has no script")
		}
		if got := resultWarnings(t, src); len(got) != 0 {
			t.Errorf("%s: warnings = %q", name, got)
		}
	}
}
