package model

import (
	"testing"
)

// References by name (ADR 0032): paths, invalid and unknown names, names of the other
// kind and names used twice are refused with a hint.
func TestBlocksResolve(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"project.yaml":                     "",
		"workflows/import.workflow.yaml":   "",
		"crm/count.pipeline.yaml":          "",
		"sales/import.pipeline.yaml":       "", // a pipeline import too: another namespace
		"a/twice.workflow.yaml":            "",
		"b/twice.workflow.yaml":            "",
		"crm/erp.connection.yaml":          "",
		"workflows/report-2.workflow.yaml": "",
	})
	b, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ kind, name, want string }{
		{KindWorkflow, "import", "workflows/import.workflow.yaml"},
		{KindPipeline, "import", "sales/import.pipeline.yaml"},
		{KindPipeline, "count", "crm/count.pipeline.yaml"},
		{KindWorkflow, "workflows/import.workflow.yaml", `error: workflow "workflows/import.workflow.yaml" is a path; use the name: import`},
		{KindPipeline, `crm\count.pipeline.yaml`, `error: pipeline "crm\\count.pipeline.yaml" is a path; use the name: count`},
		{KindWorkflow, "import.yaml", `error: workflow "import.yaml" is a path; use the name: import`},
		{KindWorkflow, "x/Bad Name.workflow.yaml", `error: workflow "x/Bad Name.workflow.yaml" is a path; use the name of the workflow (its file name without .workflow.yaml)`},
		{KindWorkflow, "Import", `error: invalid workflow name "Import" (lowercase letters, digits and -, starting with a letter)`},
		{KindWorkflow, "imprt", `error: unknown workflow "imprt" (did you mean "import"?)`},
		{KindWorkflow, "count", `error: unknown workflow "count" (count is a pipeline)`},
		{KindPipeline, "report-2", `error: unknown pipeline "report-2" (report-2 is a workflow)`},
		{KindWorkflow, "twice", `error: unknown workflow "twice" (the name is used by more than one file: a/twice.workflow.yaml, b/twice.workflow.yaml)`},
		{KindWorkflow, "erp", `error: unknown workflow "erp"`},
	} {
		x, err := b.Resolve(c.kind, c.name)
		got := x.Path
		if err != nil {
			got = "error: " + err.Error()
		}
		if got != c.want {
			t.Errorf("%s %s: got %s, want %s", c.kind, c.name, got, c.want)
		}
	}
	var none *Blocks
	if _, err := none.Resolve(KindWorkflow, "import"); err == nil || err.Error() != `unknown workflow "import"` {
		t.Errorf("no blocks: %v", err)
	}
}

// A trigger names a workflow or a pipeline (ADR 0032) and finds its file.
func TestTriggerTarget(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"project.yaml":            "",
		"crm/sync.workflow.yaml":  "",
		"crm/count.pipeline.yaml": "",
	})
	b, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	head := "kind: Trigger\napiVersion: runnel/v1\ntype: interval\nwith: { every: 1m }\n"
	for src, want := range map[string]string{
		"workflow: sync":  "Workflow sync $.workflow workflow sync crm/sync.workflow.yaml",
		"pipeline: count": "Pipeline count $.pipeline pipeline count crm/count.pipeline.yaml",
		"workflow: count": `Workflow count $.workflow workflow count  t.trigger.yaml:5:11: unknown workflow "count" (count is a pipeline)`,
	} {
		tr, err := ParseTrigger("t.trigger.yaml", []byte(head+src+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		kind, name := tr.Target()
		got := kind + " " + name + " " + tr.TargetField() + " " + tr.TargetText() + " "
		if _, err := tr.ResolveTarget(b); err != nil {
			got += " " + err.Error()
		} else {
			got += tr.TargetFile()
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", src, got, want)
		}
	}
}
