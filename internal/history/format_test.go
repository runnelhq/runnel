package history

import (
	"path/filepath"
	"testing"
)

func TestFileFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if got, err := FileFormat(t.Context(), path); err != nil || got != 0 {
		t.Errorf("without a file: %d, %v", got, err)
	}
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if got, err := FileFormat(t.Context(), path); err != nil || got != Format() { // also while it is open
		t.Errorf("format %d, %v; want %d", got, err, Format())
	}
}
