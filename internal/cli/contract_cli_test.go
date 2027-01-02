package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/server/health"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/testrun"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/version"
)

// The JSON outputs of the CLI (ADR 0029, section 7) as golden files: one per command with
// --json, built from the types the commands print with every field set, so that a key
// that disappears shows up. TestContractGoldens compares them with the baseline in
// testdata/contract (only keys and their JSON types, see contractValues).
func TestCLIOutputGoldens(t *testing.T) {
	at := func(minute int) *time.Time {
		v := time.Date(2026, 12, 15, 8, minute, 0, 0, time.UTC)
		return &v
	}
	run := runs.Run{
		ID: "01JFZ8Q4M2S7W3E5R6T7Y8U9I0", Path: "workflows/import.workflow.yaml", Kind: "workflow", Name: "import",
		Trigger: "http:orders", Client: "192.0.2.10", CatchUp: at(0), Parent: "01JFZ8Q4M2S7W3E5R6T7Y8U9I1",
		Environment: "prod", Params: map[string]string{"DAY": "2026-12-15"}, Status: workflow.Succeeded,
		StartedAt: *at(1), FinishedAt: at(2), DurationMs: 60000, Error: "action \"mail\" failed: timeout",
		Outputs: map[string]any{"rows": 500, "file": "out/orders.csv"}, LinkRows: []int64{500, 498},
	}
	detail := runs.Detail{Run: run,
		Actions: []*runs.ActionState{{ID: "read", Type: "csv.input", Status: workflow.Succeeded, StartedAt: at(1),
			FinishedAt: at(2), DurationMs: 1200, Error: "2 rows skipped", Runs: 1,
			Counts: &pipeline.Counts{Read: 500, Written: 498, Errors: 2, Info: 1}}},
		Log:          []runs.LogLine{{Time: *at(1), Level: "info", ActionID: "read", Message: "500 rows read"}},
		LogTruncated: true,
	}
	notStarted := notStartedResult("workflows/import.workflow.yaml", problemsError{diags: model.Errors{{
		File: "workflows/import.workflow.yaml", Pos: model.Position{Line: 4, Column: 9}, Path: "$.actions[0].with",
		Severity: model.SeverityError, Msg: "unknown field \"sorce\"",
	}}})

	report := health.Report{Status: health.Degraded, Version: "v1.0.0", UptimeSeconds: 7384, StartedAt: *at(0),
		Project: health.Project{Name: "flows", Dir: `D:\flows`},
		Checks:  []health.Check{{Name: "triggers", Status: health.Degraded, Message: "1 trigger file with errors"}},
		Listener: &health.Listener{Configured: "0.0.0.0:7443", Running: true, Address: "0.0.0.0:7443", TLS: true,
			NotAfter: at(3)},
	}
	report.Scheduler.Running, report.Scheduler.Off, report.Scheduler.Environment = true, true, "prod"
	report.Scheduler.Triggers, report.Scheduler.Active, report.Scheduler.Inactive = 3, 2, 1
	report.Scheduler.Problems = []project.Problem{{File: "triggers/bad.trigger.yaml", Line: 4, Column: 9,
		Path: "$.with", Severity: "error", Message: "workflow \"x\" does not exist"}}
	report.Runs.Running, report.Runs.OnErrorQueue = 1, 1
	report.Runs.LastFailed = &health.FailedRun{ID: "01JD", Time: *at(1), Path: "workflows/import.workflow.yaml",
		Trigger: "cron:nightly", Error: "boom"}
	report.History.Enabled, report.History.Path, report.History.Writable = true, `C:\ProgramData\runnel\history`, true
	report.History.SizeBytes, report.History.Error = 1024, "disk full"
	report.Disk.Path, report.Disk.FreeBytes, report.Disk.TotalBytes, report.Disk.Error = `C:\ProgramData`, 1, 2, "not readable"

	var copied bytes.Buffer
	err := printCopyResults(&copied, "demo", []secretstore.CopyResult{
		{Name: "ERP_PASSWORD", State: secretstore.Copied}, {Name: "SMTP_TOKEN", State: secretstore.Missing},
	}, secretCopyOptions{json: true})
	if !errors.Is(err, errExitCode(1)) { // a missing secret ends with exit code 1
		t.Fatalf("secret copy: %v", err)
	}

	stored := state.Value{Environment: "prod", Key: "orders.changed", Type: "datetime", Value: json.RawMessage(`"2026-12-01T08:30:00+01:00"`),
		Updated: *at(1), RunID: "01JD", Path: "workflows/import.workflow.yaml"}
	byHand := state.Value{Key: "orders.last-id", Type: "int", Value: json.RawMessage("4711"), Updated: *at(2)}

	for name, v := range map[string]any{
		// runnel run --json (a run that ended, as runnel runs --json <id>) and one that did not start.
		"cli-run.golden.json":             (&cliRun{detail: &detail}).result("workflows/import.workflow.yaml"),
		"cli-run-not-started.golden.json": notStarted,
		// runnel runs --json and runnel runs --json <id>.
		"cli-runs.golden.json":        map[string][]runs.Run{"runs": {run}},
		"cli-runs-detail.golden.json": detail,
		"cli-health.golden.json":      report,
		// runnel state list --json and runnel state get --json <key>.
		"cli-state.golden.json":     map[string][]state.Value{"values": {stored, byHand}},
		"cli-state-get.golden.json": stored,
		"cli-version.golden.json": versionInfo{version.Info{Version: "v1.0.0", Commit: "0123456789ab", Date: "2026-12-15T08:00:00Z",
			Modified: true, GoVersion: "go1.26.12", OS: "windows", Arch: "amd64"}, update.Formats{History: 1, State: 1}},
		// runnel plugins --json: a trusted plugin with a program and composite actions.
		"cli-plugins.golden.json": pluginList{[]pluginEntry{{Name: "graph", Version: "1.2.0", Namespace: "graph",
			Program: "bin/graph.exe", Status: "trusted", Error: "describe: timeout",
			Types: []pluginType{{Type: "graph.send", Kind: "action", Description: "Sends a message"}},
			Composite: &composite.Usage{Types: []string{"core.start", "http.request", "shell.run"},
				Highlighted: []string{"shell.run"}, Hosts: []string{"graph.microsoft.com"}, CallerHosts: true, Files: 2}}}},
		// runnel test --json: a test that failed with differences, one with problems in files and
		// one whose expectation --update wrote.
		"cli-test.golden.json": testReport{Tests: []testOutcome{
			{File: "tests/orders.test.yaml", Name: "orders", Target: &testTarget{Kind: "pipeline", Name: "orders"},
				Status: testrun.Failed, DurationMs: 120, Error: "the pipeline failed: transform \"write\" failed",
				Diffs:     []testrun.Diff{{Transform: "write", Row: 2, Kind: testrun.DiffValue, Field: "amount", Expected: 150, Got: 151}},
				DiffCount: 3},
			{File: "tests/bad.test.yaml", Status: testrun.Error, Error: "1 problem in files",
				Problems: []runProblem{{File: "tests/bad.test.yaml", Line: 4, Column: 3, Path: "$.inputs.read",
					Severity: "error", Message: "pipeline \"orders\" has no transform \"read\""}}},
			{File: "tests/large.test.yaml", Name: "large", Target: &testTarget{Kind: "pipeline", Name: "orders"},
				Status: testrun.Failed, DurationMs: 80,
				Diffs:     []testrun.Diff{{Transform: "write", Row: 1, Kind: testrun.DiffMissing, Expected: map[string]any{"nr": 1}}},
				DiffCount: 1, Updated: []testrun.Updated{{Transform: "write", File: "tests/data/large.csv"}}},
		}, Passed: 1, Failed: 2, Errors: 1, Updated: 1},
		"cli-update.golden.json": updateResult{Updated: true, Previous: "v1.2.0", Installed: "v1.3.0", Program: `C:\Runnel\runnel.exe`, Kept: `C:\Runnel\runnel-old.exe`, Restarted: []string{"runnel"}},
		"cli-update-check.golden.json": updateCheck{Installed: "v1.2.0", Latest: "v1.3.0-rc.1", UpdateAvailable: true, Prerelease: true,
			URL: "https://github.com/runnelhq/runnel/releases/tag/v1.3.0-rc.1"},
		"cli-service-install.golden.json": installResult{Name: "runnel", Project: `D:\flows`, Created: true, Changed: true,
			Changes: []string{"account"}, Restarted: true, State: "running"},
		"cli-service-status.golden.json": serviceStatus{Name: "runnel", DisplayName: "Runnel", Description: "Runnel triggers",
			State: "running", Start: "automatic", Account: `NT SERVICE\runnel`, Command: `"C:\Program Files\Runnel\runnel.exe" service run`,
			Program: `C:\Program Files\Runnel\runnel.exe`, Project: `D:\flows`, Options: map[string]string{"port": "7400"},
			Log: `C:\ProgramData\runnel\logs\runnel.log`},
	} {
		var b strings.Builder
		if err := writeJSON(&b, v); err != nil {
			t.Fatal(err)
		}
		compareGolden(t, name, b.String())
	}
	compareGolden(t, "cli-secret-copy.golden.json", copied.String())
}

// Every key of each output is filled in its golden file, so the baseline covers it: a
// field added to a type without a value here fails this test.
func TestCLIOutputGoldensComplete(t *testing.T) {
	for _, c := range []struct {
		file string
		v    any
	}{
		{"cli-runs-detail.golden.json", runs.Detail{}},
		{"cli-health.golden.json", health.Report{}},
		{"cli-state-get.golden.json", state.Value{}},
		{"cli-version.golden.json", versionInfo{}},
		{"cli-test.golden.json", testReport{}},
		{"cli-update.golden.json", updateResult{}},
		{"cli-update-check.golden.json", updateCheck{}},
		{"cli-service-install.golden.json", installResult{}},
		{"cli-service-status.golden.json", serviceStatus{}},
	} {
		golden := readJSON(t, "testdata/"+c.file).(map[string]any)
		for _, k := range jsonKeys(c.v) {
			if _, ok := golden[k]; !ok {
				t.Errorf("%s: key %q has no value; set it in TestCLIOutputGoldens", c.file, k)
			}
		}
	}
}

// jsonKeys lists the top-level JSON keys of a struct value, also of embedded structs.
func jsonKeys(v any) []string {
	var keys []string
	for f := range reflect.TypeOf(v).Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case name == "-" || !f.IsExported():
		case f.Anonymous && name == "":
			keys = append(keys, jsonKeys(reflect.Zero(f.Type).Interface())...)
		case name == "":
			keys = append(keys, f.Name)
		default:
			keys = append(keys, name)
		}
	}
	return keys
}
