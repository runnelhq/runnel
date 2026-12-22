package plugintrust

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The files of approvals lie in the configuration folder of the user; that of the
// service only where a folder for it is given.
func TestDefaultStore(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg) // Linux and other Unix systems
	t.Setenv("AppData", cfg)         // Windows
	t.Setenv("HOME", cfg)            // macOS: $HOME/Library/Application Support
	want, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	s, err := DefaultStore("")
	if err != nil {
		t.Fatal(err)
	}
	if s.User != filepath.Join(want, "runnel", "trusted-plugins.json") || s.Service != "" {
		t.Errorf("without service: %+v", s)
	}
	svc := filepath.Join(cfg, "trust")
	if s, err = DefaultStore(svc); err != nil || s.Service != filepath.Join(svc, "plugins.json") {
		t.Errorf("with service: %+v %v", s, err)
	}
}

// Without a configuration folder there is no place for approvals: an error, no store
// in the current folder.
func TestDefaultStoreNoConfigDir(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("os.UserConfigDir fails differently per system")
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if s, err := DefaultStore("x"); err == nil || !strings.Contains(err.Error(), "no configuration folder") {
		t.Errorf("%+v %v", s, err)
	}
}

// Approvals returns what is stored for the user and the service, independent of the
// files of the plugin now; nil where nothing is stored.
func TestApprovals(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "project")
	s := Store{User: filepath.Join(base, "user", "trusted-plugins.json"), Service: filepath.Join(base, "service", "plugins.json")}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.FixedZone("CET", 3600))

	if u, sv, err := s.Approvals(project, "iban"); u != nil || sv != nil || err != nil {
		t.Fatalf("none: %+v %+v %v", u, sv, err)
	}
	if err := s.Trust(project, "iban", "1.0.0", "sha256:aa", false, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Trust(project, "other", "2.0.0", "sha256:bb", true, now); err != nil {
		t.Fatal(err)
	}
	u, sv, err := s.Approvals(project, "iban")
	if err != nil || sv != nil || u == nil {
		t.Fatalf("user only: %+v %+v %v", u, sv, err)
	}
	abs, _ := filepath.Abs(project)
	if u.Plugin != "iban" || u.Version != "1.0.0" || u.Hash != "sha256:aa" || u.Project != abs || !u.Trusted.Equal(now) || u.Trusted.Location() != time.UTC {
		t.Errorf("user entry: %+v", u)
	}
	if err := s.Trust(project, "iban", "1.0.1", "sha256:cc", true, now); err != nil {
		t.Fatal(err)
	}
	if u, sv, _ = s.Approvals(project, "iban"); u == nil || sv == nil || sv.Hash != "sha256:cc" || u.Hash != "sha256:aa" {
		t.Errorf("both: %+v %+v", u, sv)
	}
	// Trusting again replaces the entry instead of adding a second one.
	if err := s.Trust(project, "iban", "1.0.2", "sha256:dd", false, now); err != nil {
		t.Fatal(err)
	}
	entries, err := read(s.User)
	if err != nil || len(entries) != 1 || entries[0].Hash != "sha256:dd" {
		t.Errorf("replaced: %+v %v", entries, err)
	}
	// Another project knows nothing of these approvals.
	if u, sv, _ := s.Approvals(filepath.Join(base, "else"), "iban"); u != nil || sv != nil {
		t.Errorf("other project: %+v %+v", u, sv)
	}
	// A broken file is an error, for the user as for the service.
	writeFile(t, s.Service, "[")
	if _, _, err := s.Approvals(project, "iban"); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("broken service file: %v", err)
	}
	writeFile(t, s.User, "not json")
	if _, _, err := s.Approvals(project, "iban"); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("broken user file: %v", err)
	}
}

// On Windows the project folder is the same whatever the case of its letters; elsewhere not.
func TestProjectCase(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "Project")
	s := Store{User: filepath.Join(base, "trusted-plugins.json")}
	if err := s.Trust(project, "iban", "1", "sha256:aa", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	u, _, err := s.Approvals(filepath.Join(base, "PROJECT"), "iban")
	if err != nil {
		t.Fatal(err)
	}
	if found := u != nil; found != (runtime.GOOS == "windows") {
		t.Errorf("other case found = %v on %s", found, runtime.GOOS)
	}
	ok, err := s.Untrust(filepath.Join(base, "project"), "iban", false)
	if err != nil || ok != (runtime.GOOS == "windows") {
		t.Errorf("untrust other case = %v %v on %s", ok, err, runtime.GOOS)
	}
}

// Errors of the files of approvals are passed on, never taken for "no approval".
func TestStoreFileErrors(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "project")
	plugin := filepath.Join(project, "plugins", "iban")
	writeFile(t, filepath.Join(plugin, "plugin.yaml"), "name: iban\n")

	// The file of approvals is a folder: it cannot be read.
	dirFile := filepath.Join(base, "dir.json")
	if err := os.Mkdir(dirFile, 0o755); err != nil {
		t.Fatal(err)
	}
	s := Store{User: dirFile}
	if _, err := s.Check(project, "iban", plugin); err == nil {
		t.Error("check: no error for a folder")
	}
	if err := s.Trust(project, "iban", "1", "h", false, time.Now()); err == nil {
		t.Error("trust: no error for a folder")
	}
	if _, err := s.Untrust(project, "iban", false); err == nil {
		t.Error("untrust: no error for a folder")
	}
	if _, _, err := s.Approvals(project, "iban"); err == nil {
		t.Error("approvals: no error for a folder")
	}

	// The folder of the file is a file: nothing can be written there.
	blocker := filepath.Join(base, "blocker")
	writeFile(t, blocker, "x")
	s = Store{User: filepath.Join(blocker, "trusted-plugins.json")}
	if err := s.Trust(project, "iban", "1", "h", false, time.Now()); err == nil {
		t.Error("trust: no error for a file as folder")
	}
	if _, err := (Store{User: s.User}).Untrust(project, "iban", true); err == nil || !strings.Contains(err.Error(), "only on Windows") {
		t.Errorf("untrust service without file: %v", err)
	}

	// The folder of the plugin does not exist: no hash, no state.
	if st, err := (Store{}).Check(project, "iban", filepath.Join(base, "missing")); err == nil || st.State != "" {
		t.Errorf("missing plugin: %+v %v", st, err)
	}
	if _, err := Hash(filepath.Join(base, "missing")); err == nil {
		t.Error("hash of a missing folder")
	}
}

// Trusting leaves no temporary files next to the file of approvals, only its lock.
func TestWriteLeavesNoTemp(t *testing.T) {
	base := t.TempDir()
	s := Store{User: filepath.Join(base, "cfg", "trusted-plugins.json")}
	for i := range 3 {
		if err := s.Trust(filepath.Join(base, "p"), "iban", "1", "sha256:"+strings.Repeat("a", i+1), false, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	names, err := os.ReadDir(filepath.Dir(s.User))
	if err != nil || len(names) != 2 || names[0].Name() != "trusted-plugins.json" || names[1].Name() != "trusted-plugins.json.lock" {
		t.Errorf("files: %v %v", names, err)
	}
	data, _ := os.ReadFile(s.User)
	if !strings.HasPrefix(string(data), "{\n  \"version\": 1,") || !strings.HasSuffix(string(data), "}\n") {
		t.Errorf("format:\n%s", data)
	}
}

// Size counts files and bytes as Hash does; folders themselves do not count.
func TestSize(t *testing.T) {
	dir := t.TempDir()
	if n, b, err := Size(dir); n != 0 || b != 0 || err != nil {
		t.Errorf("empty: %d %d %v", n, b, err)
	}
	writeFile(t, filepath.Join(dir, "plugin.yaml"), "name: iban\n")
	writeFile(t, filepath.Join(dir, "bin", "iban.exe"), "binary")
	if err := os.MkdirAll(filepath.Join(dir, "empty", "deeper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if n, b, err := Size(dir); n != 2 || b != int64(len("name: iban\n")+len("binary")) || err != nil {
		t.Errorf("files: %d %d %v", n, b, err)
	}
	if _, _, err := Size(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing folder: no error")
	}
}

// A folder larger than MaxBytes is refused before its content is read.
func TestHashMaxBytes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file of 1 GB is not sparse on every Windows file system")
	}
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxBytes + 1); err != nil { // sparse: takes no space
		_ = f.Close()
		t.Skip("cannot create a sparse file:", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Hash(dir); err == nil || !strings.Contains(err.Error(), "larger than 1024 MB") {
		t.Errorf("bytes: %v", err)
	}
}
