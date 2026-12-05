package runs

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions"
)

// The helpers below are the same as in the tests of package prepare: the runs of these
// tests are prepared there.

// loginAction stands for an action with a password field (as later db.* or mail.send);
// it writes the password to its log and output, which the mask must hide.
type loginAction struct {
	User     string `json:"user" doc:"User name"`
	Password string `json:"password" doc:"Password of the user" schema:"format=runnel-secret"`
}

func (a *loginAction) Execute(_ context.Context, ec *action.ExecContext) (action.Result, error) {
	ec.Log(slog.LevelInfo, "login "+a.User+" with "+a.Password)
	if a.User == "fail" {
		return action.Result{}, errors.New("wrong password " + a.Password)
	}
	return action.Result{Output: map[string]any{"session": "s-" + a.Password}}, nil
}

func secretRegistry() *action.Registry {
	reg := actions.Builtin()
	reg.Register(action.Definition{
		Type: "test.login", Category: action.CategoryGeneral, Label: "Login", Description: "Logs in for a test",
		Config: loginAction{},
		New: func(with map[string]any) (action.Action, error) {
			a := &loginAction{}
			return a, action.DecodeConfig(with, a)
		},
	})
	return reg
}

const loginWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: login
actions:
  - id: start
    type: core.start
  - id: login
    type: test.login
    with:
      user: ${USER}
      password: ${secret:RUNNEL_TEST_PW}
outputs:
  - name: SESSION
    value: "{{ results.login.output.session }}"
links:
  - { from: start, to: login }
`

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
