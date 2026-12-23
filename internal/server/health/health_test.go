package health

import (
	"fmt"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// The check "folder" warns before the project folder has too many files.
func TestFolder(t *testing.T) {
	for _, c := range []struct {
		size    model.FolderSize
		err     error
		status  string
		message string
	}{
		{model.FolderSize{Entries: 50_000, Largest: "archive", InLargest: 49_000}, nil, OK, "50000 files and folders in the project folder"},
		{model.FolderSize{Entries: 60_000, Largest: "archive", InLargest: 59_000}, nil, Degraded,
			"60000 files and folders in the project folder, 59000 of them in archive/; no run starts beyond 100000: move large data folders out of the project folder"},
		{model.FolderSize{}, fmt.Errorf("%w: more than 100000", model.ErrTooManyEntries), Degraded,
			"no run starts: too many files and folders in the project folder: more than 100000"},
	} {
		h := Build(State{SchedulerRunning: true, Folder: c.size, FolderErr: c.err,
			DiskFree: func(string) (uint64, uint64, error) { return 1 << 40, 1 << 41, nil }})
		var got Check
		for _, check := range h.Checks {
			if check.Name == "folder" {
				got = check
			}
		}
		if h.Status != c.status || got.Status != c.status || got.Message != c.message {
			t.Errorf("%+v, %v: %s, %+v", c.size, c.err, h.Status, got)
		}
	}
}
