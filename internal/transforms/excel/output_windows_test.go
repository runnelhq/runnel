package excel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/runnelhq/runnel/internal/record"
)

// TestOutputLockedByExcel (W64, in part): Excel keeps an open workbook locked against
// writing and deleting. Replacing it fails with a message the user understands, the
// workbook stays as it was and no temporary file is left.
func TestOutputLockedByExcel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orders.xlsx")
	one := record.New(record.Field{Name: "n", Value: int64(1)})
	if _, _, err := write(t, map[string]any{"path": path}, one); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Opened like Excel opens a workbook: others may read, but not write or delete.
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	two := record.New(record.Field{Name: "n", Value: int64(2)})
	_, _, err = write(t, map[string]any{"path": path}, two)
	if err == nil || !strings.Contains(err.Error(), "the file is open in another program, e.g. Excel; close it and run again") {
		t.Fatalf("got %v, want the message about the open file", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the open workbook was changed")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("files left: %v", entries)
	}
}
