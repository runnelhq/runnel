package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/unicode"
)

// runnel state on a project with the environments dev (default) and prod (S104b).
func TestState(t *testing.T) {
	dir, hist := historyProject(t, "")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\ndefaultEnvironment: dev\n")
	for _, name := range []string{"dev", "prod"} {
		writeFile(t, filepath.Join(dir, name+".environment.yaml"), "kind: Environment\napiVersion: runnel/v1\n")
	}
	file := filepath.Join(dir, "workflows", "next.workflow.yaml")
	writeFile(t, file, `kind: Workflow
apiVersion: runnel/v1
outputs:
  - { name: N, type: int, value: "{{ results.get.output.value }}" }
actions:
  - { id: start, type: core.start }
  - { id: get, type: core.get-state, with: { key: n, type: int, default: 0 } }
  - { id: set, type: core.set-state, with: { key: n, value: "{{ results.get.output.value + 1 }}" } }
links:
  - { from: start, to: get }
  - { from: get, to: set }
`)
	exported := filepath.Join(t.TempDir(), "state.json")
	utf16 := filepath.Join(t.TempDir(), "utf16.json")
	other := filepath.Join(t.TempDir(), "other")
	writeFile(t, filepath.Join(other, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: other\n")

	for i, x := range []struct {
		args []string
		code int
		want string // in the output, or in stderr if the command fails
	}{
		{[]string{"list", dir}, 0, "No values in the state of"},
		{[]string{"list", "--json", dir}, 0, "\"values\": []"},
		{[]string{"get", "n", dir}, 1, "n has no value for the environment dev"},
		{[]string{"delete", "n", dir}, 1, "n has no value for the environment dev"},
		{[]string{"set", "n", "41", dir, "--type", "int"}, 0, "n is set to 41 (int) for the environment dev\n"},
		{[]string{"run"}, 0, "output N = 41"},
		{[]string{"get", "n", dir}, 0, "42\n"},
		{[]string{"list", dir}, 0, "workflows/next.workflow.yaml"},
		// The type stays without --type.
		{[]string{"set", "n", "x", dir}, 1, "present value has the type int"},
		{[]string{"set", "n", dir, "--", "-5"}, 1, "no project"},
		{[]string{"set", "n", "--", "-5", dir}, 0, "n is set to -5 (int)"},
		{[]string{"list", dir}, 0, "by hand"},
		{[]string{"set", "name", "Müller", dir, "--environment", "prod"}, 0, "name is set to Müller (string) for the environment prod"},
		{[]string{"list", dir, "--environment", "dev"}, 0, "n    int"},
		{[]string{"get", "name", dir, "--environment", "prod", "--json"}, 0, `"value": "Müller"`},
		{[]string{"set", "n", "1", dir, "--environment", "live"}, 1, `unknown environment "live" (available: dev, prod)`},
		{[]string{"set", "a b", "1", dir}, 2, "invalid key"},
		{[]string{"set", "n", "1", dir, "--type", "number"}, 2, "invalid --type"},
		{[]string{"set", "n", "null", dir, "--type", "json"}, 1, "no value (null)"},
		{[]string{"export", dir}, 0, `"version": 1`},
		{[]string{"export", dir, "--output", exported}, 0, "2 values written to"},
		{[]string{"delete", "n", dir}, 0, "n is deleted for the environment dev"},
		{[]string{"run"}, 0, "output N = 0"},
		{[]string{"import", exported, dir, "--environment", "prod"}, 0, "1 value imported"},
		{[]string{"get", "n", dir}, 0, "1\n"},
		{[]string{"import", exported, dir}, 0, "2 values imported"},
		{[]string{"get", "n", dir}, 0, "-5\n"},
		{[]string{"import", utf16, dir}, 0, "2 values imported"},
		{[]string{"import", exported, other}, 1, `unknown environment "dev" (the project has none); nothing was imported`},
		{[]string{"import", exported, dir, "--environment", "none"}, 1, "no values to import"},
		{[]string{"import", file, dir}, 1, "not a file of"},
	} {
		if x.args[0] == "import" && x.args[1] == utf16 {
			data, err := os.ReadFile(exported)
			if err != nil {
				t.Fatal(err)
			}
			text, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes(data)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, utf16, string(text))
		}
		args := []string{"state", x.args[0], "--history-dir", hist}
		args = append(args, x.args[1:]...)
		if x.args[0] == "run" {
			args = []string{"run", "--history-dir", hist, file}
		}
		code, out, errOut := run(t, args...)
		if x.code != 0 {
			out = errOut
		}
		if code != x.code || !strings.Contains(out, x.want) {
			t.Errorf("%d %q: %d\n%s%s, want %d %q", i, x.args, code, out, errOut, x.code, x.want)
		}
	}
}
