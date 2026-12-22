package plugintrust

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Approvals given and withdrawn at the same time all count.
func TestParallelTrust(t *testing.T) {
	dir := t.TempDir()
	s := Store{User: filepath.Join(dir, "config", "trusted.json")}
	const n = 20
	each := func(f func(name string) error) {
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				if err := f(fmt.Sprintf("p%d", i)); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	each(func(name string) error { return s.Trust(dir, name, "1.0.0", "sha256:x", false, time.Now()) })
	if entries, err := read(s.User); err != nil || len(entries) != n {
		t.Fatalf("%d approvals, want %d: %v", len(entries), n, err)
	}
	each(func(name string) error {
		if ok, err := s.Untrust(dir, name, false); err != nil || !ok {
			return fmt.Errorf("%s: %v %w", name, ok, err)
		}
		return nil
	})
	if entries, err := read(s.User); err != nil || len(entries) != 0 {
		t.Errorf("%d approvals left: %v", len(entries), err)
	}
}
