package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/secretstore"
)

// copyTest copies secrets of the project in dir from the store of the user (TestMain
// keeps it in a temporary folder) to service, a store in a temporary folder.
func copyTest(t *testing.T, service *secretstore.Store, dir string, names []string, o secretCopyOptions) (int, string, error) {
	t.Helper()
	var out bytes.Buffer
	err := copySecrets(&out, names, dir, o, secretstore.User, service, func() error { return nil }, time.Now())
	code := 0
	if c, ok := errors.AsType[errExitCode](err); ok {
		code, err = int(c), nil
	}
	return code, out.String(), err
}

func TestSecretCopy(t *testing.T) {
	dir := secretTestProject(t)
	service := &secretstore.Store{Dir: filepath.Join(t.TempDir(), "service")}

	// Nothing set for the user: nothing to copy, no store made.
	code, out, err := copyTest(t, service, dir, nil, secretCopyOptions{toService: true})
	if code != 0 || err != nil || !strings.Contains(out, "No secrets for the project") {
		t.Fatalf("empty: %d %v\n%s", code, err, out)
	}
	for name, value := range map[string]string{"api-token": "user token", "erp-password": "pw"} {
		if code, _, stderr := runIn(t, value, "secret", "set", name, dir); code != 0 {
			t.Fatalf("set %s: %s", name, stderr)
		}
	}
	if err := service.Set(dir, "erp-password", "service pw", time.Now()); err != nil {
		t.Fatal(err)
	}

	code, out, err = copyTest(t, service, dir, nil, secretCopyOptions{toService: true})
	if code != 0 || err != nil {
		t.Fatalf("copy: %d %v\n%s", code, err, out)
	}
	for _, want := range []string{"api-token     copied", "erp-password  skipped (already set for the service; --overwrite replaces it)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "user token") || strings.Contains(out, "pw\n") {
		t.Errorf("value shown:\n%s", out)
	}
	if v, ok, err := service.Get(dir, "api-token"); err != nil || !ok || v != "user token" {
		t.Errorf("api-token for the service: %q %v %v", v, ok, err)
	}
	if v, _, _ := service.Get(dir, "erp-password"); v != "service pw" {
		t.Errorf("erp-password overwritten without --overwrite: %q", v)
	}

	// Named, with --overwrite and --json; a name the user has not set: exit code 1.
	code, out, err = copyTest(t, service, dir, []string{"erp-password", "nope"}, secretCopyOptions{toService: true, overwrite: true, json: true})
	if code != 1 || err != nil {
		t.Fatalf("named: %d %v\n%s", code, err, out)
	}
	var res struct{ Secrets []secretstore.CopyResult }
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	want := []secretstore.CopyResult{{Name: "erp-password", State: "copied"}, {Name: "nope", State: "missing"}}
	if len(res.Secrets) != 2 || res.Secrets[0] != want[0] || res.Secrets[1] != want[1] {
		t.Errorf("json %+v, want %+v", res.Secrets, want)
	}
	if v, _, _ := service.Get(dir, "erp-password"); v != "pw" {
		t.Errorf("erp-password not overwritten: %q", v)
	}
}

func TestSecretCopyRejected(t *testing.T) {
	dir := secretTestProject(t)
	if code, _, stderr := runIn(t, "v", "secret", "set", "api-token", dir); code != 0 {
		t.Fatal(stderr)
	}
	service := &secretstore.Store{Dir: filepath.Join(t.TempDir(), "service")}

	// No rights for the folder of the service store.
	var out bytes.Buffer
	err := copySecrets(&out, nil, dir, secretCopyOptions{toService: true}, secretstore.User, service,
		func() error { return fs.ErrPermission }, time.Now())
	if err == nil || !strings.Contains(err.Error(), "run the console as administrator") {
		t.Errorf("no rights: %v", err)
	}
	if ok, _ := service.Has(dir, "api-token"); ok {
		t.Error("copied without rights")
	}
	if e, ok := errors.AsType[exitError](err); !ok || e.code != exitUsage {
		t.Errorf("exit code of %v", err)
	}

	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"secret", "copy", dir}, "--to-service is required"},
		{[]string{"secret", "copy", "--to-service", "bad name", dir}, `invalid secret name "bad name"`},
		{[]string{"secret", "copy", "--from-service", dir}, "unknown flag: --from-service"},
	} {
		code, _, stderr := run(t, tt.args...)
		if code != exitUsage || !strings.Contains(stderr, tt.want) {
			t.Errorf("%v: exit code %d, stderr %q", tt.args, code, stderr)
		}
	}
	if runtime.GOOS != "windows" {
		code, _, stderr := run(t, "secret", "copy", "--to-service", dir)
		if code != exitUsage || !strings.Contains(stderr, "exists only on Windows") {
			t.Errorf("not Windows: exit code %d, stderr %q", code, stderr)
		}
	}
}

func TestSecretCopyArgs(t *testing.T) {
	dir := t.TempDir()
	names, got, err := secretCopyArgs([]string{"a", "b", "a", dir})
	if err != nil || got != dir || strings.Join(names, ",") != "a,b" {
		t.Errorf("names %v, dir %q, error %v", names, got, err)
	}
	names, got, err = secretCopyArgs([]string{"a"})
	if err != nil || got != "." || strings.Join(names, ",") != "a" {
		t.Errorf("names %v, dir %q, error %v", names, got, err)
	}
	if names, got, err = secretCopyArgs(nil); err != nil || got != "." || names != nil {
		t.Errorf("no args: %v %q %v", names, got, err)
	}
}
