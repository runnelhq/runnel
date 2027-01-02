package secretstore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/paths"
)

// A damaged or foreign file of a project is an error for every access; it is never taken
// for an empty store and never overwritten.
func TestBrokenFile(t *testing.T) {
	s, project := newStore(t)
	key, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	path := s.path(key)
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkAllFail(t, s, project, "not a file of the local secret store")
	if data, _ := os.ReadFile(path); string(data) != "not json" {
		t.Errorf("file changed: %q", data)
	}
}

// A file larger than the limit is not read into memory.
func TestFileTooLarge(t *testing.T) {
	s, project := newStore(t)
	key, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(s.path(key))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxFile + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	checkAllFail(t, s, project, "is larger than 32 MB")
}

// The file of a project is a folder: an error, not an empty store.
func TestFileIsFolder(t *testing.T) {
	s, project := newStore(t)
	key, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.path(key), 0o700); err != nil {
		t.Fatal(err)
	}
	checkAllFail(t, s, project, "")
}

func checkAllFail(t *testing.T, s *Store, project, want string) {
	t.Helper()
	check := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	_, err := s.List(project)
	check("list", err)
	_, err = s.Has(project, "pw")
	check("has", err)
	_, _, err = s.Get(project, "pw")
	check("get", err)
	check("set", s.Set(project, "pw", "x", now))
	_, err = s.SetNew(project, "pw", "x", now)
	check("set new", err)
	_, err = s.Delete(project, "pw")
	check("delete", err)
}

// Names and deleting need no key: they work with another key and without any.
func TestDeleteWithoutKey(t *testing.T) {
	s, project := newStore(t)
	for _, name := range []string{"a", "b"} {
		if err := s.Set(project, name, "value", now); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(MasterKeyEnv, "")
	if !dpapiAvailable {
		// Reading a value needs the key.
		if _, _, err := s.Get(project, "a"); !errors.Is(err, ErrNoKey) {
			t.Errorf("get without key: %v", err)
		}
	}
	if ok, err := s.Delete(project, "a"); !ok || err != nil {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if list, err := s.List(project); err != nil || len(list) != 1 || list[0].Name != "b" {
		t.Errorf("list: %v %v", list, err)
	}
	if ok, err := s.Has(project, "b"); !ok || err != nil {
		t.Errorf("has: %v %v", ok, err)
	}
}

// Deleting what is not set makes no folder and no lock file.
func TestDeleteNothing(t *testing.T) {
	s, project := newStore(t)
	if ok, err := s.Delete(project, "pw"); ok || err != nil {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Errorf("folder made: %v", err)
	}
	// Nor does reading an empty store.
	if list, err := s.List(project); err != nil || len(list) != 0 {
		t.Errorf("list: %v %v", list, err)
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Errorf("folder made by list: %v", err)
	}
}

// Where the store or the lock cannot be made, Set fails and writes nothing.
func TestSetCannotWrite(t *testing.T) {
	// The folder of the store is a file.
	s, project := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(project, "pw", "x", now); err == nil {
		t.Error("set: no error with a file as folder")
	}

	// The lock file is a folder.
	s, project = newStore(t)
	key, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.path(key)+".lock", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(project, "pw", "x", now); err == nil {
		t.Error("set: no error with a folder as lock file")
	}
	if _, err := os.Stat(s.path(key)); !os.IsNotExist(err) {
		t.Errorf("file written without lock: %v", err)
	}
}

// The file of a project is named after its folder; a root has no name and gets "project".
func TestPathName(t *testing.T) {
	s := &Store{Dir: "store"}
	base := filepath.Join(string(filepath.Separator), "data", "Sales")
	p := s.path(base)
	if filepath.Dir(p) != "store" || !strings.HasPrefix(filepath.Base(p), "Sales-") || len(filepath.Base(p)) != len("Sales-")+16+len(".json") {
		t.Errorf("path %q", p)
	}
	// Two folders of the same name are two files.
	if s.path(filepath.Join(string(filepath.Separator), "other", "Sales")) == p {
		t.Error("same file for two projects")
	}
	if p := filepath.Base(s.path(string(filepath.Separator))); !strings.HasPrefix(p, "project-") {
		t.Errorf("root: %q", p)
	}
}

// Without a configuration folder, there is no store of the user.
func TestUserNoConfigDir(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("os.UserConfigDir fails differently per system")
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if s, err := User(); err == nil || !strings.Contains(err.Error(), "no folder for the local secret store") {
		t.Errorf("%+v %v", s, err)
	}
}

// On systems without DPAPI, protect and unprotect refuse.
func TestNoDPAPI(t *testing.T) {
	if dpapiAvailable {
		t.Skip("DPAPI is available")
	}
	if _, err := protect([]byte("k"), false); err == nil {
		t.Error("protect")
	}
	if _, err := unprotect([]byte("k"), true); err == nil {
		t.Error("unprotect")
	}
}

// A file the account may not read is an error, not an empty store.
func TestFileUnreadable(t *testing.T) {
	s, project := newStore(t)
	if err := s.Set(project, "pw", "x", now); err != nil {
		t.Fatal(err)
	}
	key, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.path(key), 0); err != nil {
		t.Fatal(err)
	}
	if fh, err := os.Open(s.path(key)); err == nil {
		_ = fh.Close()
		t.Skip("permissions do not keep this account from reading (root, Windows)")
	}
	checkAllFail(t, s, project, "permission denied")
}

// The file of another project, e.g. copied by hand, is refused and stays as it is.
func TestFileOfOtherProject(t *testing.T) {
	s, project := newStore(t)
	if err := s.Set(project, "pw", "x", now); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	from, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	to, err := paths.ProjectKey(other)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.path(from))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(to), data, 0o600); err != nil {
		t.Fatal(err)
	}
	checkAllFail(t, s, other, "belongs to the project")
	if again, _ := os.ReadFile(s.path(to)); string(again) != string(data) {
		t.Error("file changed")
	}
}

// Copying stops at the first secret that fails and returns what was copied before; the
// error names the secret, never its value.
func TestCopyFails(t *testing.T) {
	user, project := newStore(t)
	service := &Store{Dir: filepath.Join(t.TempDir(), "service")}
	for _, name := range []string{"a", "b", "c"} {
		if err := user.Set(project, name, "value of "+name, now); err != nil {
			t.Fatal(err)
		}
	}
	key, err := paths.ProjectKey(project)
	if err != nil {
		t.Fatal(err)
	}
	// The value of b is damaged.
	f, err := user.read(key)
	if err != nil {
		t.Fatal(err)
	}
	f.Secrets["b"].Value[0] ^= 1
	writeFile(t, user.path(key), f)
	res, err := Copy(user, service, project, nil, false, now)
	if err == nil || !strings.HasPrefix(err.Error(), "secret b: ") || strings.Contains(err.Error(), "value of") {
		t.Errorf("damaged value: %v", err)
	}
	if !equalResults(res, []CopyResult{{"a", Copied}}) {
		t.Errorf("results %v", res)
	}
	if ok, err := service.Has(project, "c"); ok || err != nil {
		t.Errorf("went on after the error: %v %v", ok, err)
	}

	// The store to copy to cannot be written.
	blocked := &Store{Dir: filepath.Join(t.TempDir(), "file")}
	if err := os.WriteFile(blocked.Dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, overwrite := range []bool{false, true} {
		res, err := Copy(user, blocked, project, []string{"a"}, overwrite, now)
		if err == nil || !strings.HasPrefix(err.Error(), "secret a: ") || len(res) != 0 {
			t.Errorf("overwrite %v: %v, %v", overwrite, res, err)
		}
	}

	// The store to copy from is damaged as a whole.
	if err := os.WriteFile(user.path(key), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := Copy(user, service, project, nil, false, now); err == nil || res != nil {
		t.Errorf("damaged store: %v, %v", res, err)
	}
}

// The file of the key is made under its lock: without the lock no key is made, and one
// that cannot be stored is not returned (values encrypted with it would be lost).
func TestCreateOnceFails(t *testing.T) {
	made := 0
	create := func() ([]byte, error) { made++; return []byte("key"), nil }
	dir := t.TempDir()
	path := filepath.Join(dir, "locked", keyFile)
	if err := os.MkdirAll(path+".lock", 0o700); err != nil { // a folder as lock file
		t.Fatal(err)
	}
	if data, err := createOnce(path, create); err == nil || data != nil || made != 0 {
		t.Errorf("without lock: %q, %v, made %d", data, err, made)
	}
	// The file is a folder: not taken for a missing key.
	path = filepath.Join(dir, "folder", keyFile)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if data, err := createOnce(path, create); err == nil || len(data) != 0 || made != 0 {
		t.Errorf("folder: %q, %v, made %d", data, err, made)
	}
	// Something takes the place of the file while the key is made.
	path = filepath.Join(dir, "late", keyFile)
	data, err := createOnce(path, func() ([]byte, error) { return []byte("key"), os.MkdirAll(filepath.Join(path, "x"), 0o700) })
	if err == nil || data != nil {
		t.Errorf("not stored: %q, %v", data, err)
	}
	if tmp, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*")); len(tmp) != 0 {
		t.Errorf("temporary files %v", tmp)
	}
}
