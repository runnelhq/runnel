package project

import (
	"strings"
	"testing"
)

func TestFilePath(t *testing.T) {
	valid := []string{"workflows/a.workflow.yaml", "data/Kunden 2026.csv", "Ä/ü.yaml"}
	for _, p := range valid {
		if _, err := Path(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	invalid := map[string]string{
		"":                 "missing file path",
		`workflows\a.yaml`: `use "/" as separator`,
		"a/../b":           `"." or ".."`,
		"a//b":             `"." or ".."`,
		".git/config":      "hidden",
		"C:/x":             "must not contain",
		"a/b?.yaml":        "must not contain",
		"a/b. ":            "end with a space or a dot",
		"nul.txt":          "reserved Windows device name",
		"COM1":             "reserved Windows device name",
		"lpt9.csv":         "reserved Windows device name",
	}
	for p, want := range invalid {
		if _, err := Path(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want containing %q", p, err, want)
		}
	}
	for _, p := range []string{"COM", "COMX", "console.yaml", "nullable.yaml"} {
		if isReservedName(p) {
			t.Errorf("%q is not reserved", p)
		}
	}
}
