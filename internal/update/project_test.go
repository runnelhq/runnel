package update

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseFormats(t *testing.T) {
	for out, want := range map[string]Formats{
		`{"version": "v1.2.0"}`: {1, 1},
		`{"version": "v1.3.0", "formats": {"history": 2, "state": 1}}`: {2, 1},
		`{"version": "v1.4.0", "formats": {"history": 3, "new": 7}}`:   {3, 1},
	} {
		if got, err := parseFormats([]byte(out)); err != nil || got != want {
			t.Errorf("%s: %+v, %v", out, got, err)
		}
	}
	if _, err := parseFormats([]byte("runnel v1.2.0")); err == nil {
		t.Error("no JSON: no error")
	}
}

func TestProjectCheck(t *testing.T) {
	out := `D:\flows\workflows\a.workflow.yaml:12:3: error: unknown type: error: x
D:/flows/workflows/a.workflow.yaml:14:3: warning: unused: error: y
D:/flows/project.yaml: error: no name
D:/flows/project.yaml:2:1: error: again
3 workflow files checked: 3 errors, 1 warning
`
	c := parseCheck(out, "", 1)
	if want := []string{`D:\flows\workflows\a.workflow.yaml`, "D:/flows/project.yaml"}; !reflect.DeepEqual(c.Files, want) || c.Message != "" {
		t.Errorf("check %+v", c)
	}
	nothing := parseCheck("", "Error: no files found\n", 2)
	for _, tc := range []struct {
		name          string
		before, after ProjectCheck
		want          string
	}{
		{"no errors", ProjectCheck{}, ProjectCheck{}, ""},
		{"same errors", c, c, ""},
		{"one is new", ProjectCheck{Files: c.Files[:1]}, c, "D:/flows/project.yaml"},
		{"fewer", c, ProjectCheck{}, ""},
		{"cannot be checked any more", c, nothing, "Error: no files found"},
		{"could not be checked before", nothing, c, ""},
		{"neither", nothing, nothing, ""},
	} {
		if got := strings.Join(tc.after.NewProblems(tc.before), ", "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The test binary answers "version --short" only, so it cannot check a project.
func TestCheckProject(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(helperEnv, "v1.3.0")
	if c, err := CheckProject(t.Context(), self, t.TempDir(), "prod"); err != nil || c.Message != "exit code 1" {
		t.Errorf("check %+v, %v", c, err)
	}
	if _, err := ProgramFormats(t.Context(), self); err == nil {
		t.Error("formats of a program that does not name them")
	}
	if _, err := CheckProject(t.Context(), programFile(t, []byte("no program")), t.TempDir(), ""); err == nil {
		t.Error("started a file that is no program")
	}
}
