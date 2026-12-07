package project

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestWriteFileWhileRead saves a file again and again while other goroutines read it now and
// then, as the checks of the editor and the triggers of the server do with os.ReadFile. Under
// Windows, such a reader holds the file without allowing it to be replaced; saving must
// not fail because of it.
func TestWriteFileWhileRead(t *testing.T) {
	dir := t.TempDir()
	f, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := f.WriteFile("workflows/a.yaml", []byte("kind: Workflow\n")); err != nil {
		t.Fatal(err)
	}

	var stop atomic.Bool
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for !stop.Load() {
				_, _ = os.ReadFile(filepath.Join(dir, "workflows", "a.yaml"))
				time.Sleep(time.Millisecond)
			}
		})
	}
	defer func() {
		stop.Store(true)
		wg.Wait()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for i := 0; time.Now().Before(deadline); i++ {
		if err := f.WriteFile("workflows/a.yaml", []byte("kind: Workflow\n# "+time.Now().String()+"\n")); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("files left in the folder: %v", entries)
	}
}
