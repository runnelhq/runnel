package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func triggerProject(t *testing.T, triggers map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"project.yaml":                "kind: Project\napiVersion: runnel/v1\nname: p\n",
		"workflows/job.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n",
	}
	for name, content := range triggers {
		files["triggers/"+name] = content
	}
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const cliTrigger = "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: job\nwith:\n  schedule: \"0 2 * * *\"\n  timezone: UTC\n"

func TestTriggersCommand(t *testing.T) {
	dir := triggerProject(t, map[string]string{
		"nightly.trigger.yaml": cliTrigger,
		"off.trigger.yaml":     cliTrigger + "enabled: false\n",
	})
	code, out, errOut := run(t, "triggers", dir)
	if code != 0 || errOut != "" {
		t.Fatalf("exit code %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"NAME", "nightly  cron  0 2 * * * (UTC)  workflow job  20", "off", "disabled"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	// Problems are reported like by validate, with exit code 1.
	dir = triggerProject(t, map[string]string{"bad.trigger.yaml": strings.Replace(cliTrigger, `"0 2 * * *"`, `"0 2 * *"`, 1)})
	code, out, _ = run(t, "triggers", dir)
	if code != 1 || !strings.Contains(out, `bad.trigger.yaml:6:13: error: invalid schedule "0 2 * *": expected exactly 5 fields, found 4`) || !strings.Contains(out, "No triggers") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
}

func TestValidateTriggers(t *testing.T) {
	dir := triggerProject(t, map[string]string{
		"ok.trigger.yaml":      cliTrigger,
		"missing.trigger.yaml": strings.Replace(cliTrigger, "workflow: job", "workflow: gone", 1),
		// Triggers in any folder are checked (ADR 0032); names are unique in the project.
		"sub/ok.trigger.yaml": cliTrigger,
		"notes.yaml":          cliTrigger, // not a trigger file
	})
	code, out, _ := run(t, "validate", dir)
	if code != 1 {
		t.Errorf("exit code %d", code)
	}
	for _, want := range []string{
		`missing.trigger.yaml:4:11: error: unknown workflow "gone"`,
		`triggers/ok.trigger.yaml: error: trigger name "ok" is also used by triggers/sub/ok.trigger.yaml`,
		`triggers/sub/ok.trigger.yaml: error: trigger name "ok" is also used by triggers/ok.trigger.yaml`,
		"1 workflow file and 3 trigger files checked: 3 errors, 0 warnings",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// TestTriggersNoProject: without a project nothing is listed; exit code 2 (R5a), not 1
// for problems in trigger files.
func TestTriggersNoProject(t *testing.T) {
	code, _, errOut := run(t, "triggers", t.TempDir())
	if code != exitUsage || !strings.Contains(errOut, "no project (project.yaml) found") {
		t.Errorf("exit code %d, stderr %q", code, errOut)
	}
}

// With --environment, triggers of other environments are shown as inactive (ADR 0031);
// an environment the project does not have is an error.
func TestTriggersEnvironment(t *testing.T) {
	dir := triggerProject(t, map[string]string{
		"nightly.trigger.yaml": cliTrigger + "environment: test\n",
		"any.trigger.yaml":     cliTrigger,
	})
	for _, env := range []string{"test", "prod"} {
		writeFile(t, filepath.Join(dir, "environments", env+".environment.yaml"), "kind: Environment\napiVersion: runnel/v1\n")
	}
	code, out, errOut := run(t, "triggers", "--environment", "prod", dir)
	if code != 0 || errOut != "" || !strings.Contains(out, "inactive (environment test)") || strings.Count(out, "inactive") != 1 {
		t.Errorf("exit code %d, stderr %q:\n%s", code, errOut, out)
	}
	if _, out, _ = run(t, "triggers", "--environment", "test", dir); strings.Contains(out, "inactive") {
		t.Errorf("test:\n%s", out)
	}
	code, _, errOut = run(t, "triggers", "--environment", "stage", dir)
	if code != 2 || !strings.Contains(errOut, `environment "stage" not found (available: prod, test)`) {
		t.Errorf("exit code %d, stderr %q", code, errOut)
	}
}

// Names of workflows are unique in the project (ADR 0032): validate names both files; an
// invalid name or a kind against the ending is reported at the file.
func TestValidateNamesFromFiles(t *testing.T) {
	const wf = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"
	dir := triggerProject(t, nil)
	writeFile(t, filepath.Join(dir, "crm", "job.workflow.yaml"), wf)
	writeFile(t, filepath.Join(dir, "crm", "Big.workflow.yaml"), wf)
	writeFile(t, filepath.Join(dir, "crm", "load.pipeline.yaml"), wf)
	writeFile(t, filepath.Join(dir, "crm", "old.workflow.yaml"), wf+"name: older\n")
	t.Chdir(dir)
	code, out, _ := run(t, "validate")
	if code != 1 {
		t.Errorf("exit code %d", code)
	}
	for _, want := range []string{
		`crm/job.workflow.yaml: error: workflow name "job" is also used by workflows/job.workflow.yaml; names must be unique per kind in the project`,
		`workflows/job.workflow.yaml: error: workflow name "job" is also used by crm/job.workflow.yaml`,
		`crm/Big.workflow.yaml: error: invalid workflow name "Big" in the file name (lowercase letters, digits and -, starting with a letter)`,
		`crm/load.pipeline.yaml:1:7: error: the file name ends with .pipeline.yaml (a pipeline), but the file is a workflow; rename it to load.workflow.yaml`,
		`crm/old.workflow.yaml:5:1: error: unknown field "name" (the name comes from the file name: old)`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// After triggers (ADR 0035) show the run they wait for and start no runs yet (S74a);
// validate reports cycles.
func TestTriggersAfter(t *testing.T) {
	const after = "kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: job\nwith:\n  workflow: other\n  status: [failed]\n"
	dir := triggerProject(t, map[string]string{"after.trigger.yaml": after})
	if err := os.WriteFile(filepath.Join(dir, "workflows", "other.workflow.yaml"), []byte("kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "triggers", dir)
	if code != 0 || !strings.Contains(out, "after  after  after workflow other (failed)  workflow job  not supported yet") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
	code, out, _ = run(t, "validate", dir)
	if code != 0 || !strings.Contains(out, "after.trigger.yaml:3:7: warning: triggers of type after start no runs yet") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
	back := strings.NewReplacer("workflow: job", "workflow: other", "workflow: other\n  status", "workflow: job\n  status").Replace(after)
	if err := os.WriteFile(filepath.Join(dir, "triggers", "back.trigger.yaml"), []byte(back), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run(t, "validate", dir)
	if code != 1 || !strings.Contains(out, "back.trigger.yaml:6:13: error: runs would start each other without end: workflow job → workflow other → workflow job") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
}
