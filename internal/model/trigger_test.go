package model

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const triggerSource = `kind: Trigger
apiVersion: runnel/v1
type: cron
workflow: import
environment: prod
params:
  DAYS: 3
with:
  schedule: "0 2 * * 1-5"
  timezone: Europe/Berlin
`

func TestParseTrigger(t *testing.T) {
	tr, err := ParseTrigger("triggers/nightly.trigger.yaml", []byte(triggerSource))
	if err != nil {
		t.Fatal(err)
	}
	if !tr.IsEnabled() || tr.OverlapMode() != OverlapSkip || tr.Params["DAYS"] != uint64(3) {
		t.Errorf("trigger %+v", tr)
	}
	// Friday 23:00 in Berlin: the next time is Monday 02:00 in Berlin.
	berlin, _ := time.LoadLocation("Europe/Berlin")
	next := tr.Next(time.Date(2026, 11, 20, 23, 0, 0, 0, berlin).UTC())
	if want := time.Date(2026, 11, 23, 2, 0, 0, 0, berlin); !next.Equal(want) {
		t.Errorf("next %v, want %v", next, want)
	}
	// Daylight saving: 02:30 does not exist on 2027-03-28 in Berlin; the day is skipped.
	tr2, err := ParseTrigger("x.yaml", []byte(strings.Replace(triggerSource, `"0 2 * * 1-5"`, `"30 2 * * *"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	next = tr2.Next(time.Date(2027, 3, 27, 12, 0, 0, 0, berlin))
	if next.Day() != 29 || next.Hour() != 2 || next.Minute() != 30 {
		t.Errorf("over daylight saving: %v", next)
	}
	// Disabled triggers have no next time in the scheduler, but a schedule.
	tr3, err := ParseTrigger("x.yaml", []byte(triggerSource+"enabled: false\n"))
	if err != nil || tr3.IsEnabled() {
		t.Errorf("disabled: %v %v", tr3, err)
	}
}

func TestParseTriggerErrors(t *testing.T) {
	for _, c := range []struct {
		old, new, want string
	}{
		{"type: cron", "type: http", `missing required field "method"`},
		{"type: cron", "type: hourly", `unknown trigger type "hourly" (expected cron, interval, file, http or after)`},
		{"type: cron", "type: interval", "schedule is not used by interval triggers (fields: every, overlap, history)"},
		{"type: cron", "type: interval", `missing required field "every" (e.g. 15m)`},
		{"type: cron", "type: file", `missing required field "folder"`},
		{"type: cron", "type: file", `missing required field "param"`},
		{"type: cron\n", "", `missing required field "type"`},
		// A workflow or a pipeline, by name (ADR 0032).
		{"workflow: import", "target: data/in.csv", `triggers/nightly.trigger.yaml:4:1: unknown field "target" (name what to start with workflow: <name> or pipeline: <name>)`},
		{"workflow: import", "target: workflows/import.workflow.yaml", `unknown field "target" (name what to start by name instead of the path: workflow: import)`},
		{"workflow: import", "target: ./p/count.pipeline.yaml", `unknown field "target" (name what to start by name instead of the path: pipeline: count)`},
		{"workflow: import\n", "", `triggers/nightly.trigger.yaml:1:1: missing the workflow or pipeline to start: give workflow: <name> or pipeline: <name>`},
		{"workflow: import", "workflow: import\npipeline: count", `triggers/nightly.trigger.yaml:5:11: a trigger starts either a workflow or a pipeline, not both; remove workflow or pipeline`},
		{"workflow: import", "workflow: workflows/import.workflow.yaml", `triggers/nightly.trigger.yaml:4:11: workflow "workflows/import.workflow.yaml" is a path; use the name: import`},
		{"workflow: import", "pipeline: ../x.pipeline.yaml", `pipeline "../x.pipeline.yaml" is a path; use the name: x`},
		{"workflow: import", "workflow: Import", `invalid workflow name "Import" (lowercase letters, digits and -, starting with a letter)`},
		{"workflow: import", "workflow: ${FLOW}", `invalid workflow name "${FLOW}"`},
		{`"0 2 * * 1-5"`, `"0 25 * * *"`, `invalid schedule "0 25 * * *": end of range (25) above maximum (23)`},
		{`"0 2 * * 1-5"`, `"@every 5m"`, "@every is not a schedule; repeating at a fixed interval follows with type interval"},
		{`"0 2 * * 1-5"`, `"CRON_TZ=UTC 0 2 * * *"`, "set the time zone with timezone:"},
		{"  timezone: Europe/Berlin", "  timezone: Mars/Olympus", `unknown time zone "Mars/Olympus"`},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  overlap: queue", "overlap: queue is not supported yet"},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  overlap: never", `invalid overlap "never" (expected skip or allow)`},
		{"  DAYS: 3", "  DAYS: \"{{ 1 + 2 }}\"", "parameter DAYS: expressions {{ … }} are only supported in after triggers"},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  period: 5m", `unknown field "period"`},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  catchUp: all", `triggers/nightly.trigger.yaml:11:12: invalid catchUp "all" (expected none or latest)`},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  catchUpWithin: 2d", `triggers/nightly.trigger.yaml:11:18: catchUpWithin: invalid duration "2d"`},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  catchUpWithin: 169h", "triggers/nightly.trigger.yaml:11:18: catchUpWithin must be at most 168h (7 days)"},
		{"  timezone: Europe/Berlin", "  timezone: Europe/Berlin\n  catchUpWithin: 500ms", "catchUpWithin must be at least 1s"},
	} {
		src := strings.Replace(triggerSource, c.old, c.new, 1)
		_, err := ParseTrigger("triggers/nightly.trigger.yaml", []byte(src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q → %q: got %v, want %q", c.old, c.new, err, c.want)
		}
	}
	// The name comes from the file name (ADR 0032).
	for file, want := range map[string]string{
		"triggers/9-nightly.trigger.yaml": `triggers/9-nightly.trigger.yaml: invalid trigger name "9-nightly" in the file name`,
		"triggers/nightly.workflow.yaml":  `the file name ends with .workflow.yaml (a workflow), but the file is a trigger; rename it to nightly.trigger.yaml`,
		"triggers/x.trigger.yaml":         "",
	} {
		_, err := ParseTrigger(file, []byte(triggerSource))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: got %v, want %q", file, err, want)
		}
	}
	_, err := ParseTrigger("triggers/x.trigger.yaml", []byte(triggerSource+"name: nightly\n"))
	if want := `unknown field "name" (the name comes from the file name: x)`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("name: got %v, want %q", err, want)
	}
}

func TestLoadTriggers(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Triggers can live in any folder of the project (ADR 0032); names are unique.
	write("triggers/nightly.trigger.yaml", triggerSource)
	write("crm/nightly.trigger.yaml", triggerSource) // same name
	write("triggers/weekly.trigger.yaml", triggerSource)
	write("triggers/broken.trigger.yaml", "kind: [\n")
	write("crm/sub/hourly.trigger.yaml", triggerSource)
	write("triggers/notes.yaml", triggerSource) // not a trigger file
	write(".old/old.trigger.yaml", triggerSource)
	list, err := LoadTriggers(dir)
	var names []string
	for _, tr := range list {
		names = append(names, tr.Name+"="+TriggerFileName(dir, tr.File()))
	}
	if got := strings.Join(names, " "); got != "hourly=crm/sub/hourly.trigger.yaml weekly=triggers/weekly.trigger.yaml" {
		t.Errorf("triggers %s", got)
	}
	for _, want := range []string{
		`crm/nightly.trigger.yaml: trigger name "nightly" is also used by triggers/nightly.trigger.yaml`,
		`triggers/nightly.trigger.yaml: trigger name "nightly" is also used by crm/nightly.trigger.yaml`,
		"broken.trigger.yaml",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("problems %v, want %s", err, want)
		}
	}
	for rel, want := range map[string]bool{"triggers/a.trigger.yaml": true, "triggers/sub/a.trigger.yaml": true, "crm/a.trigger.yaml": true,
		"a.trigger.yaml": true, "workflows/a.yaml": false, "triggers/a.yaml": false, "triggers/.old/a.trigger.yaml": false,
		"triggers/a.txt": false, "triggers.yaml": false, ".trigger.yaml": false} {
		if IsTriggerFile(rel) != want {
			t.Errorf("IsTriggerFile(%s) = %v", rel, !want)
		}
	}
	if project, ok := TriggerProjectDir(filepath.Join(dir, "crm", "sub", "hourly.trigger.yaml")); ok {
		t.Errorf("without project.yaml: %s", project)
	}
	if _, ok := TriggerProjectDir(filepath.Join(dir, "crm", "sub", "hourly.yaml")); ok {
		t.Error("not a trigger file")
	}
	if err := os.WriteFile(filepath.Join(dir, ProjectFile), []byte("kind: Project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if project, ok := TriggerProjectDir(filepath.Join(dir, "crm", "sub", "hourly.trigger.yaml")); !ok || project != dir {
		t.Errorf("TriggerProjectDir = %s, %v", project, ok)
	}
	if empty, err := TriggerFiles(t.TempDir()); err != nil || len(empty) != 0 {
		t.Errorf("no triggers: %v, %v", empty, err)
	}
}

const intervalSource = `kind: Trigger
apiVersion: runnel/v1
type: interval
workflow: import
with:
  every: 15m
`

const fileSource = `kind: Trigger
apiVersion: runnel/v1
type: file
workflow: import
with:
  folder: data/in
  pattern: "*.CSV"
  param: FILE
`

func TestParseIntervalAndFileTriggers(t *testing.T) {
	tr, err := ParseTrigger("triggers/poll.trigger.yaml", []byte(intervalSource))
	if err != nil {
		t.Fatal(err)
	}
	if tr.EveryValue() != 15*time.Minute || tr.Describe() != "every 15m" || tr.OverlapMode() != OverlapSkip {
		t.Errorf("interval %+v", tr)
	}
	tr, err = ParseTrigger("triggers/inbox.trigger.yaml", []byte(fileSource))
	if err != nil {
		t.Fatal(err)
	}
	if tr.PollInterval() != DefaultFileInterval || tr.FileMode() != FileEach || tr.FilePattern() != "*.CSV" ||
		tr.Describe() != "new *.CSV in data/in" || tr.Folder("proj") != filepath.Join("proj", "data", "in") {
		t.Errorf("file %+v", tr)
	}
	abs := filepath.Join(t.TempDir(), "in")
	tr, err = ParseTrigger("x.yaml", []byte(strings.Replace(fileSource, "data/in", strings.ReplaceAll(abs, `\`, "/"), 1)))
	if err != nil || tr.Folder("proj") != abs {
		t.Errorf("absolute folder: %v %v", tr, err)
	}
	for _, c := range []struct {
		src, old, new, want string
	}{
		{intervalSource, "every: 15m", "every: 500ms", "every must be at least 1s"},
		{intervalSource, "every: 15m", "every: soon", "every:"},
		{intervalSource, "every: 15m", "every: 15m\n  schedule: \"* * * * *\"", "schedule is not used by interval triggers"},
		{fileSource, "param: FILE", "param: FILE\n  mode: all", `invalid mode "all" (expected each or batch)`},
		{fileSource, "param: FILE", "param: FILE\n  existing: skip", `invalid existing "skip" (expected process or ignore)`},
		{fileSource, `"*.CSV"`, `"[x"`, `invalid pattern "[x"`},
		{fileSource, `"*.CSV"`, `"in/*.csv"`, "matches file names only"},
		{fileSource, "param: FILE", "param: FILE\n  interval: 0s", "interval must be at least 1s"},
		{fileSource, "param: FILE", "param: FILE\n  every: 1m", "every is not used by file triggers"},
		{fileSource, "param: FILE", "param: FILE\n  overlap: queue", "overlap: queue is not supported yet"},
	} {
		src := strings.Replace(c.src, c.old, c.new, 1)
		_, err := ParseTrigger("triggers/t.trigger.yaml", []byte(src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q → %q: got %v, want %q", c.old, c.new, err, c.want)
		}
	}
}

// The folder of a file trigger is folder (R5a); the old name path is not used by file
// triggers. maxConcurrentRuns of an http trigger is 4 unless set; an explicit 0 is no limit.
func TestFileTriggerFolderAndHTTPLimit(t *testing.T) {
	_, err := ParseTrigger("triggers/inbox.trigger.yaml", []byte(strings.Replace(fileSource, "folder: data/in", "path: data/in", 1)))
	if err == nil || !strings.Contains(err.Error(), "triggers/inbox.trigger.yaml:6:9: path is not used by file triggers (fields: folder,") ||
		!strings.Contains(err.Error(), `missing required field "folder"`) {
		t.Errorf("old name: %v", err)
	}
	base := "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: import\nwith:\n  method: GET\n  path: /x\n  auth: none\n"
	for extra, want := range map[string]int{"": DefaultHTTPMaxConcurrent, "  maxConcurrentRuns: 0\n": 0, "  maxConcurrentRuns: 2\n": 2} {
		tr, err := ParseTrigger("triggers/api.trigger.yaml", []byte(base+extra))
		if err != nil {
			t.Fatal(err)
		}
		if got := tr.HTTPMaxConcurrent(); got != want {
			t.Errorf("%q: %d, want %d", extra, got, want)
		}
	}
	if _, err := ParseTrigger("triggers/api.trigger.yaml", []byte(base+"  maxConcurrentRuns: -1\n")); err == nil || !strings.Contains(err.Error(), "maxConcurrentRuns must not be negative") {
		t.Errorf("negative: %v", err)
	}
	// An explicit 0 is a value: other trigger types report it as unused.
	cron := "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: import\nwith:\n  schedule: \"@daily\"\n  maxConcurrentRuns: 0\n"
	if _, err := ParseTrigger("triggers/n.trigger.yaml", []byte(cron)); err == nil || !strings.Contains(err.Error(), "maxConcurrentRuns is not used by cron triggers") {
		t.Errorf("cron: %v", err)
	}
}

// maxConcurrent of an http trigger is maxConcurrentRuns since R5b; the old name is an
// unknown field.
func TestHTTPTriggerOldMaxConcurrent(t *testing.T) {
	src := "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: import\nwith:\n  method: GET\n  path: /x\n  auth: none\n  maxConcurrent: 2\n"
	_, err := ParseTrigger("triggers/api.trigger.yaml", []byte(src))
	if err == nil || !strings.Contains(err.Error(), `triggers/api.trigger.yaml:9:3: unknown field "maxConcurrent"`) {
		t.Errorf("old name: %v", err)
	}
}

// catchUp and catchUpWithin of a cron trigger (S37b): defaults and the values given.
func TestTriggerCatchUp(t *testing.T) {
	tr, err := ParseTrigger("x.yaml", []byte(triggerSource))
	if err != nil {
		t.Fatal(err)
	}
	if tr.CatchUpMode() != CatchUpNone || tr.CatchUpWindow() != DefaultCatchUpWithin {
		t.Errorf("defaults: %s %s", tr.CatchUpMode(), tr.CatchUpWindow())
	}
	tr, err = ParseTrigger("x.yaml", []byte(triggerSource+"  catchUp: latest\n  catchUpWithin: 168h\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tr.CatchUpMode() != CatchUpLatest || tr.CatchUpWindow() != MaxCatchUpWithin {
		t.Errorf("given: %s %s", tr.CatchUpMode(), tr.CatchUpWindow())
	}
	// Only cron triggers catch up.
	interval := "kind: Trigger\napiVersion: runnel/v1\ntype: interval\nworkflow: a\nwith:\n  every: 15m\n  catchUp: latest\n"
	_, err = ParseTrigger("i.yaml", []byte(interval))
	if want := "i.yaml:7:12: catchUp is not used by interval triggers (fields: every, overlap, history)"; err == nil || err.Error() != want {
		t.Errorf("interval: %v, want %s", err, want)
	}
}

// Every trigger type names its fields under with:, and only the types do.
func TestTriggerTypesHaveFields(t *testing.T) {
	if !slices.Equal(slices.Sorted(maps.Keys(fieldsOf)), slices.Sorted(slices.Values(TriggerTypes()))) {
		t.Errorf("fieldsOf has %v, types are %v", slices.Sorted(maps.Keys(fieldsOf)), TriggerTypes())
	}
	if triggerTypeList() != "cron, interval, file, http or after" {
		t.Errorf("list %q", triggerTypeList())
	}
}
