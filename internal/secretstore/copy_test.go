package secretstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/paths"
)

func TestCopy(t *testing.T) {
	user, project := newStore(t)
	service := &Store{Dir: filepath.Join(t.TempDir(), "service")}
	for name, value := range map[string]string{"erp-password": "s3cret", "sftp-key": "-----BEGIN KEY-----", "token": "t"} {
		if err := user.Set(project, name, value, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Set(project, "token", "service value", now); err != nil {
		t.Fatal(err)
	}

	// All secrets of the user: the one set in the service store is kept.
	res, err := Copy(user, service, project, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []CopyResult{{"erp-password", Copied}, {"sftp-key", Copied}, {"token", Skipped}}
	if !equalResults(res, want) {
		t.Errorf("results %v, want %v", res, want)
	}
	for name, value := range map[string]string{"erp-password": "s3cret", "sftp-key": "-----BEGIN KEY-----", "token": "service value"} {
		if got, ok, err := service.Get(project, name); err != nil || !ok || got != value {
			t.Errorf("%s in the service store: %q %v %v", name, got, ok, err)
		}
	}

	// Named secrets, with overwrite; a name the user has not set is missing.
	res, err = Copy(user, service, project, []string{"token", "nope"}, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := []CopyResult{{"token", Copied}, {"nope", Missing}}; !equalResults(res, want) {
		t.Errorf("results %v, want %v", res, want)
	}
	if got, _, _ := service.Get(project, "token"); got != "t" {
		t.Errorf("token not overwritten: %q", got)
	}
	if ok, _ := service.Has(project, "nope"); ok {
		t.Error("missing secret written")
	}

	// The copy is bound to the project: another project does not see it.
	if ok, _ := service.Has(t.TempDir(), "erp-password"); ok {
		t.Error("secret visible in another project")
	}
}

// The values are encrypted anew in the target store, bound to project and name: the
// file of the service store holds no value in plain text, and a value moved to another
// name cannot be read.
func TestCopyEncryptsAnew(t *testing.T) {
	user, project := newStore(t)
	service := &Store{Dir: filepath.Join(t.TempDir(), "service")}
	if err := user.Set(project, "a", "plain value 1234", now); err != nil {
		t.Fatal(err)
	}
	if err := user.Set(project, "b", "other", now); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(user, service, project, nil, false, now); err != nil {
		t.Fatal(err)
	}
	key, _ := paths.ProjectKey(project)
	data, err := os.ReadFile(service.path(key))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "plain value") {
		t.Fatal("value in plain text in the service store")
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	f.Secrets["b"] = f.Secrets["a"]
	data, _ = json.Marshal(f)
	if err := os.WriteFile(service.path(key), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.Get(project, "b"); err == nil {
		t.Error("value read under another name")
	}
}

func TestCopyEmptyAndErrors(t *testing.T) {
	user, project := newStore(t)
	service := &Store{Dir: filepath.Join(t.TempDir(), "service")}
	res, err := Copy(user, service, project, nil, false, now)
	if err != nil || len(res) != 0 {
		t.Errorf("empty store: %v %v", res, err)
	}
	if _, err := os.Stat(service.Dir); err == nil {
		t.Error("service store created without secrets")
	}
	// A source store with another key: the error names the secret, never its value.
	if err := user.Set(project, "ok", "value-xyz", now); err != nil {
		t.Fatal(err)
	}
	t.Setenv(MasterKeyEnv, "YW5vdGhlciBrZXkgb2YgMzIgYnl0ZXMgLi4uLi4uLi4=")
	_, err = Copy(user, service, project, nil, false, now)
	if err == nil || !strings.Contains(err.Error(), "secret ok:") || strings.Contains(err.Error(), "value-xyz") {
		t.Errorf("other key: %v", err)
	}
}

func TestSetNew(t *testing.T) {
	s, project := newStore(t)
	if ok, err := s.SetNew(project, "a", "1", now); !ok || err != nil {
		t.Fatalf("first: %v %v", ok, err)
	}
	if ok, err := s.SetNew(project, "a", "2", now); ok || err != nil {
		t.Fatalf("second: %v %v", ok, err)
	}
	if v, _, _ := s.Get(project, "a"); v != "1" {
		t.Errorf("value %q", v)
	}
}

func equalResults(a, b []CopyResult) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
