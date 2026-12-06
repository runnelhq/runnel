package model

import (
	"errors"
	"strings"
	"testing"
)

func setRunnelVersion(t *testing.T, v string) {
	t.Helper()
	old := runnelVersion
	runnelVersion = func() string { return v }
	t.Cleanup(func() { runnelVersion = old })
}

// requires: the oldest Runnel a plugin works with; an older Runnel refuses the plugin, a
// pre-release counts as its version, a development build only warns (ADR 0029, section 7).
func TestPluginRequires(t *testing.T) {
	file := "plugins/iban/plugin.yaml"
	body := func(requires string) []byte {
		return []byte(pluginHead + "namespace: iban\nexecutable: x\nrequires: \"" + requires + "\"\n")
	}
	for _, tt := range []struct {
		running, requires string
		want              string // "" = no problem
		warning           bool
	}{
		{"v1.2.0", ">=1.2", "", false},
		{"v1.3.1", ">=1.2.5", "", false},
		{"v2.0.0", ">=1.9", "", false},
		{"v1.2.0-rc.1", ">=1.2", "", false},
		{"v1.2.0-rc.1-12-g0fce864", ">=1.2.0", "", false},
		{"1.2.0", ">= 1.2", "", false},
		{"v1.1.9", ">=1.2", `plugin "iban" needs Runnel 1.2.0 or newer (this is v1.1.9)`, false},
		{"v1.2.4", ">=1.2.5", `plugin "iban" needs Runnel 1.2.5 or newer (this is v1.2.4)`, false},
		{"v0.9.0-alpha.3", ">=1.0", `needs Runnel 1.0.0 or newer (this is v0.9.0-alpha.3)`, false},
		{"dev", ">=1.2", `not checked, this is a development build (dev)`, true},
		{"v1.2.0", "1.2", `invalid requires "1.2"`, false},
		{"v1.2.0", ">=1", `invalid requires ">=1"`, false},
		{"v1.2.0", "^1.2", `invalid requires "^1.2"`, false},
		{"v1.2.0", ">=1.2 <2", `invalid requires ">=1.2 <2"`, false},
	} {
		setRunnelVersion(t, tt.running)
		p, err := ReadPlugin(file, body(tt.requires))
		switch {
		case tt.want == "" && err != nil:
			t.Errorf("%s %s: %v", tt.running, tt.requires, err)
		case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("%s %s: %v, want %q", tt.running, tt.requires, err, tt.want)
		case tt.want != "":
			es, _ := errors.AsType[Errors](err)
			if es.HasErrors() == tt.warning {
				t.Errorf("%s %s: errors %v, want warning only %v", tt.running, tt.requires, es.HasErrors(), tt.warning)
			}
			if !strings.Contains(err.Error(), "plugin.yaml:7:11:") {
				t.Errorf("%s %s: position missing: %v", tt.running, tt.requires, err)
			}
		}
		if p != nil && p.Requires != tt.requires {
			t.Errorf("requires %q", p.Requires)
		}
	}
	setRunnelVersion(t, "v0.1.0")
	if _, err := ReadPlugin(file, []byte(pluginHead+"namespace: iban\nexecutable: x\n")); err != nil {
		t.Errorf("without requires: %v", err)
	}
}

// A plugin that needs a newer Runnel does not load; the others do.
func TestLoadPluginsRequires(t *testing.T) {
	setRunnelVersion(t, "v1.0.3")
	dir := t.TempDir()
	plugin := func(name, requires string) string {
		return "kind: Plugin\napiVersion: runnel/v1\nname: " + name + "\nversion: 1.0.0\nnamespace: " + name + "\nexecutable: x\nrequires: \"" + requires + "\"\n"
	}
	writePlugin(t, dir, "old", plugin("old", ">=1.0"))
	writePlugin(t, dir, "msgraph", plugin("msgraph", ">=1.2"))
	plugins, err := LoadPlugins(dir)
	if err == nil || !strings.Contains(err.Error(), `plugin "msgraph" needs Runnel 1.2.0 or newer (this is v1.0.3)`) {
		t.Errorf("error %v", err)
	}
	if plugins["old"] == nil || plugins["msgraph"] != nil {
		t.Errorf("loaded %v", plugins)
	}
}
