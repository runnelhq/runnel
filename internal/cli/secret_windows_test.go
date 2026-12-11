package cli

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/secretstore"
)

// TestSecretDPAPI (W72): without RUNNEL_MASTER_KEY the commands use a key that DPAPI
// protects for the user (key.dpapi); the file of the project holds no value in clear
// text; a run reads the secret; with RUNNEL_MASTER_KEY the store reports the other key.
func TestSecretDPAPI(t *testing.T) {
	dir := secretTestProject(t)
	t.Setenv(secretstore.MasterKeyEnv, "")
	appData := t.TempDir()
	t.Setenv("LOCALAPPDATA", appData)
	store := filepath.Join(appData, "runnel", "secrets")

	if code, out, _ := run(t, "secret", "missing", dir); code != 1 || !strings.Contains(out, "api-token  dev          local  missing") {
		t.Fatalf("missing: %d\n%s", code, out)
	}
	const value = "Dpapi-T0ken-Value"
	if code, out, errOut := runIn(t, value+"\r\n", "secret", "set", "api-token", dir); code != 0 || strings.Contains(out+errOut, value) {
		t.Fatalf("set: %d %q %q", code, out, errOut)
	}
	if code, out, _ := run(t, "secret", "list", dir); code != 0 || !strings.Contains(out, "api-token  20") || strings.Contains(out, value) {
		t.Errorf("list: %d\n%s", code, out)
	}
	if code, out, _ := run(t, "secret", "missing", dir); code != 1 || strings.Contains(out, "local") {
		t.Errorf("missing after set (only the environment ci with secretStore: env): %d\n%s", code, out)
	}

	// key.dpapi and one file for the project, without the value in clear text.
	if blob, err := os.ReadFile(filepath.Join(store, "key.dpapi")); err != nil || len(blob) < 32 {
		t.Errorf("key.dpapi: %d bytes, %v", len(blob), err)
	}
	files, _ := filepath.Glob(filepath.Join(store, filepath.Base(dir)+"-*.json"))
	if len(files) != 1 {
		t.Fatalf("files of the project in %s: %v", store, files)
	}
	if data, err := os.ReadFile(files[0]); err != nil || strings.Contains(string(data), value) || strings.Contains(string(data), base64.StdEncoding.EncodeToString([]byte(value))) {
		t.Errorf("file of the project holds the value or cannot be read: %v", err)
	}

	// A run reads the value and hides it in the log.
	if code, out, errOut := run(t, "run", "-v", "--history", "none", filepath.Join(dir, "workflows", "s.workflow.yaml")); code != 0 || !strings.Contains(out+errOut, "token ***") || strings.Contains(out+errOut, value) {
		t.Errorf("run: %d\n%s%s", code, out, errOut)
	}

	// With RUNNEL_MASTER_KEY the secrets of the project were stored with another key.
	t.Setenv(secretstore.MasterKeyEnv, base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789ABCDEF")))
	if code, _, errOut := runIn(t, "x", "secret", "set", "api-token", dir); code != 1 || !strings.Contains(errOut, "stored with another key") {
		t.Errorf("set with RUNNEL_MASTER_KEY: %d %q", code, errOut)
	}
}

// TestSecretCopyDPAPI (S122): without RUNNEL_MASTER_KEY a copy decrypts with the key of
// the user (DPAPI for the user) and encrypts anew with the key of the service store (DPAPI
// for the computer, as the Windows service reads it); missing --service then finds it.
func TestSecretCopyDPAPI(t *testing.T) {
	dir := secretTestProject(t)
	t.Setenv(secretstore.MasterKeyEnv, "")
	t.Setenv("LOCALAPPDATA", t.TempDir())
	const value = "Dpapi-Copy-Value"
	if code, _, errOut := runIn(t, value, "secret", "set", "api-token", dir); code != 0 {
		t.Fatalf("set: %s", errOut)
	}
	service := &secretstore.Store{Dir: filepath.Join(t.TempDir(), "service"), Machine: true}
	code, out, err := copyTest(t, service, dir, nil, secretCopyOptions{toService: true})
	if code != 0 || err != nil || !strings.Contains(out, "api-token  copied") {
		t.Fatalf("copy: %d %v\n%s", code, err, out)
	}
	if v, ok, err := service.Get(dir, "api-token"); err != nil || !ok || v != value {
		t.Errorf("service store: %q %v %v", v, ok, err)
	}
	user, _ := secretstore.User()
	userKey, _ := os.ReadFile(filepath.Join(user.Dir, "key.dpapi"))
	serviceKey, err := os.ReadFile(filepath.Join(service.Dir, "key.dpapi"))
	if err != nil || bytes.Equal(userKey, serviceKey) {
		t.Errorf("service store without its own key: %v", err)
	}
}
