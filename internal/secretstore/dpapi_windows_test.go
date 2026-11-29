package secretstore

import (
	"bytes"
	"os"
	"path/filepath"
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
