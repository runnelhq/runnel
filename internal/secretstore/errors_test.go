package secretstore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A damaged or foreign file of a project is an error for every access; it is never taken
// for an empty store and never overwritten.
func TestBrokenFile(t *testing.T) {
	s, project := newStore(t)
	key, err := projectKey(project)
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
	key, err := projectKey(project)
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
	key, err := projectKey(project)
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
	key, err := projectKey(project)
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
