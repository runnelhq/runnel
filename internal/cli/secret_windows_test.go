package cli

import (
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
