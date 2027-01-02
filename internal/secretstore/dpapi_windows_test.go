package secretstore

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Goroutines that set the first secrets at once make one key file with DPAPI, and every
// value is readable with it.
func TestDPAPIKeyRace(t *testing.T) {
	t.Setenv(MasterKeyEnv, "")
	s := &Store{Dir: filepath.Join(t.TempDir(), "secrets")}
	const n = 8
	projects := make([]string, n)
	errs := make([]error, n)
	for i := range projects {
		projects[i] = t.TempDir()
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { errs[i] = s.Set(projects[i], "pw", "value", now) })
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if v, ok, err := s.Get(projects[i], "pw"); err != nil || !ok || v != "value" {
			t.Errorf("project %d: %q %v %v", i, v, ok, err)
		}
	}
}

// Without RUNNEL_MASTER_KEY, Windows protects a random key with DPAPI; it is made once and
// reused, and the store reads back what it wrote.
func TestDPAPI(t *testing.T) {
	t.Setenv(MasterKeyEnv, "")
	for _, machine := range []bool{false, true} {
		s := &Store{Dir: filepath.Join(t.TempDir(), "secrets"), Machine: machine}
		project := t.TempDir()
		if err := s.Set(project, "pw", "Pa55word!", now); err != nil {
			t.Fatal(err)
		}
		blob, err := os.ReadFile(filepath.Join(s.Dir, keyFile))
		if err != nil || len(blob) < 32 {
			t.Fatalf("key file: %v", err)
		}
		if err := s.Set(project, "other", "x", now); err != nil {
			t.Fatal(err)
		}
		again, _ := os.ReadFile(filepath.Join(s.Dir, keyFile))
		if !bytes.Equal(blob, again) {
			t.Error("the key was made again")
		}
		if v, ok, err := s.Get(project, "pw"); err != nil || !ok || v != "Pa55word!" {
			t.Errorf("machine %v: %q %v %v", machine, v, ok, err)
		}
		// A damaged key file is reported.
		_ = os.WriteFile(filepath.Join(s.Dir, keyFile), []byte("damaged"), 0o600)
		if _, _, err := s.Get(project, "pw"); err == nil {
			t.Error("damaged key file accepted")
		}
	}
}

// Key files that are no key: none is replaced by a new key, which would make the values
// unreadable for good.
func TestDPAPIBadKeyFile(t *testing.T) {
	t.Setenv(MasterKeyEnv, "")
	short, err := protect([]byte("short"), false)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"empty": {}, "not from DPAPI": []byte("damaged"), "not 32 bytes": short} {
		t.Run(name, func(t *testing.T) {
			s := &Store{Dir: t.TempDir()}
			path := filepath.Join(s.Dir, keyFile)
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := s.Set(t.TempDir(), "pw", "x", now); err == nil || !strings.Contains(err.Error(), "cannot decrypt the key of the local secret store") {
				t.Errorf("set: %v", err)
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, content) {
				t.Errorf("key file changed: %v", err)
			}
		})
	}
	// A folder in its place cannot be read.
	s := &Store{Dir: t.TempDir()}
	if err := os.Mkdir(filepath.Join(s.Dir, keyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(t.TempDir(), "pw", "x", now); err == nil || !strings.Contains(err.Error(), "cannot read the key") {
		t.Errorf("folder: %v", err)
	}
}

// Where the folder of the store cannot be made, no key and no value is stored.
func TestDPAPICannotStoreKey(t *testing.T) {
	t.Setenv(MasterKeyEnv, "")
	s := &Store{Dir: filepath.Join(t.TempDir(), "file")}
	if err := os.WriteFile(s.Dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(t.TempDir(), "pw", "x", now); err == nil {
		t.Error("no error")
	}
}

// Secrets without the key file: reading one makes no new key.
func TestDPAPIKeyLost(t *testing.T) {
	t.Setenv(MasterKeyEnv, "")
	s, project := &Store{Dir: filepath.Join(t.TempDir(), "secrets")}, t.TempDir()
	if err := s.Set(project, "pw", "x", now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Dir, keyFile)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(project, "pw"); err == nil || !strings.Contains(err.Error(), "cannot read the key") {
		t.Errorf("get: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("key made by reading: %v", err)
	}
}
