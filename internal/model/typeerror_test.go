package model

import (
	"errors"
	"testing"
)

// Type errors name the field concerned, in every kind of file (K5).
func TestTypeErrorsNameTheField(t *testing.T) {
	const (
		wf  = "kind: Workflow\napiVersion: runnel/v1\n"
		pl  = "kind: Pipeline\napiVersion: runnel/v1\n"
		prj = "kind: Project\napiVersion: runnel/v1\nname: x\n"
		env = "kind: Environment\napiVersion: runnel/v1\n"
		trg = "kind: Trigger\napiVersion: runnel/v1\n"
		con = "kind: Connection\napiVersion: runnel/v1\n"
	)
	readWorkflow := func(name string, data []byte) error { _, err := ReadWorkflow(name, data); return err }
	readPipeline := func(name string, data []byte) error { _, err := ReadPipeline(name, data); return err }
	readProject := func(name string, data []byte) error { _, err := ReadProject(name, data, nil); return err }
	readEnvironment := func(name string, data []byte) error { _, err := ReadEnvironment(name, data); return err }
	readTrigger := func(name string, data []byte) error { _, err := ParseTrigger(name, data); return err }
	readConnection := func(name string, data []byte) error { _, err := ReadConnection(name, data); return err }
	readPlugin := func(name string, data []byte) error { _, err := ReadPlugin(name, data); return err }

	tests := []struct {
		name string
		read func(string, []byte) error
		file string
		data string
		want string
	}{
		{"workflow setting", readWorkflow, "w.workflow.yaml",
			wf + "settings:\n  maxConcurrentRuns: many\n",
			"w.workflow.yaml:4:22: settings.maxConcurrentRuns: expected an integer, got a text"},
		{"workflow duration", readWorkflow, "w.workflow.yaml",
			wf + "settings:\n  timeout: [1m]\n",
			"w.workflow.yaml:4:12: settings.timeout: expected a duration (e.g. 30s, 5m), got a list"},
		{"action in list", readWorkflow, "w.workflow.yaml",
			wf + "actions:\n  - { id: start, type: core.start }\n  - id: wait\n    type: core.wait\n    retry:\n      attempts: often\n",
			"w.workflow.yaml:8:17: actions[1].retry.attempts: expected an integer, got a text"},
		{"action id as list", readWorkflow, "w.workflow.yaml",
			wf + "actions:\n  - id: [start]\n    type: core.start\n",
			"w.workflow.yaml:4:9: actions[0].id: expected a text, got a list"},
		{"actions as mapping", readWorkflow, "w.workflow.yaml",
			wf + "actions:\n  start:\n    type: core.start\n",
			"w.workflow.yaml:4:8: actions: expected a list, got a mapping"},
		{"action flag", readWorkflow, "w.workflow.yaml",
			wf + "actions:\n  - id: start\n    type: core.start\n    continueOnError: [x]\n",
			"w.workflow.yaml:6:22: actions[0].continueOnError: expected true or false, got a list"},
		{"parameter entry", readWorkflow, "w.workflow.yaml",
			wf + "parameters:\n  - name: A\n    enum: { a: 1 }\n",
			"w.workflow.yaml:5:11: parameters[0].enum: expected a list, got a mapping"},
		{"pipeline transform", readPipeline, "p.pipeline.yaml",
			pl + "transforms:\n  - id: a\n    type: core.generate\n    copies: two\n",
			"p.pipeline.yaml:6:13: transforms[0].copies: expected an integer, got a text"},
		{"pipeline setting", readPipeline, "p.pipeline.yaml",
			pl + "settings:\n  strict: [yes]\n",
			"p.pipeline.yaml:4:11: settings.strict: expected true or false, got a list"},
		{"pipeline limit", readPipeline, "p.pipeline.yaml",
			pl + "transforms:\n  - id: a\n    type: core.generate\n    maxErrors: { a: 1 }\n",
			"p.pipeline.yaml:6:16: transforms[0].maxErrors: expected a whole number of 0 or more, got a mapping"},
		{"number too large", readPipeline, "p.pipeline.yaml",
			pl + "settings:\n  bufferSize: 99999999999999999999\n",
			"p.pipeline.yaml:4:15: settings.bufferSize: 99999999999999999999 is out of range (expected an integer)"},
		{"project history", readProject, "runnel.yaml",
			prj + "settings:\n  history:\n    keepDays: a week\n",
			"runnel.yaml:6:15: settings.history.keepDays: expected an integer, got a text"},
		{"project variable", readProject, "runnel.yaml",
			prj + "variables:\n  DIR: [a, b]\n",
			"runnel.yaml:5:8: variables.DIR: expected a text, got a list"},
		{"environment variables", readEnvironment, "environments/dev.environment.yaml",
			env + "variables: [a]\n",
			"environments/dev.environment.yaml:3:12: variables: expected a mapping, got a list"},
		{"trigger enabled", readTrigger, "triggers/x.trigger.yaml",
			trg + "type: interval\ntarget: w.workflow.yaml\nenabled: [no]\nwith:\n  every: 1m\n",
			"triggers/x.trigger.yaml:5:10: enabled: expected true or false, got a list"},
		{"trigger with", readTrigger, "triggers/x.trigger.yaml",
			trg + "type: interval\ntarget: w.workflow.yaml\nwith:\n  every: { m: 1 }\n",
			"triggers/x.trigger.yaml:6:10: with.every: expected a duration (e.g. 30s, 5m), got a mapping"},
		{"connection type", readConnection, "connections/db.connection.yaml",
			con + "type: [sqlite]\n",
			"connections/db.connection.yaml:3:7: type: expected a text, got a list"},
		{"plugin args", readPlugin, "plugins/iban/iban.plugin.yaml",
			pluginHead + "namespace: iban\nexecutable: bin/iban\nargs:\n  - [a]\n",
			"plugins/iban/iban.plugin.yaml:7:5: args[0]: expected a text, got a list"},
		{"document is a list", readWorkflow, "w.workflow.yaml",
			"- a\n- b\n",
			"w.workflow.yaml:1:1: expected a mapping, got a list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.read(tt.file, []byte(tt.data))
			if err == nil {
				t.Fatal("no error")
			}
			if got := err.Error(); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// The error keeps the YAML path for the editor.
func TestTypeErrorPath(t *testing.T) {
	_, err := ReadWorkflow("w.workflow.yaml", []byte("kind: Workflow\napiVersion: runnel/v1\n"+
		"actions:\n  - id: start\n    type: core.start\n    retry: { attempts: x }\n"))
	errs, ok := errors.AsType[Errors](err)
	if !ok || len(errs) != 1 {
		t.Fatalf("got %v", err)
	}
	if errs[0].Path != "$.actions[0].retry.attempts" {
		t.Errorf("path %q", errs[0].Path)
	}
}
