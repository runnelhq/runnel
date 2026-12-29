package system

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/paths"
)

// system.disk measures the free space of a drive, or of all local ones.
func diskDefinition(src source) action.Definition {
	return action.Definition{
		Type:        "system.disk",
		Category:    action.CategoryGeneral,
		Reach:       action.Outside,
		Label:       "Disk Space",
		Description: "Measures the free space of a drive, a folder or a share, or of all local drives",
		Example:     "path: D:\\\n",
		Config:      diskConfig{},
		New: func(with map[string]any) (action.Action, error) {
			a := &diskAction{src: src}
			return a, action.DecodeConfig(with, &a.diskConfig)
		},
		Reference: action.Reference{
			Outputs: []action.OutputField{
				{Name: "output.free", Type: "integer", Description: "Free bytes for the account of the run; without path the sum of all drives"},
				{Name: "output.total", Type: "integer", Description: "Size in bytes; without path the sum of all drives"},
				{Name: "output.percentFree", Type: "number", Description: "Free space in percent, to one decimal place; without path of all drives together"},
				{Name: "output.drives", Type: "list", Description: "The local drives, only without path"},
				{Name: "output.drives[].path", Type: "string", Description: "Drive, e.g. C:\\, or where it is mounted, e.g. /data"},
				{Name: "output.drives[].free", Type: "integer", Description: "Free bytes for the account of the run"},
				{Name: "output.drives[].total", Type: "integer", Description: "Size in bytes"},
				{Name: "output.drives[].percentFree", Type: "number", Description: "Free space in percent, to one decimal place"},
			},
			Errors: "Fails when the path does not exist or cannot be read, for a path like \\\\server\\share on Linux, and without path when no local drive can be read. A single drive that cannot be read, e.g. a locked one, is left out with a warning.",
			Limits: []string{
				"Local drives are those built in, without network drives, USB sticks, DVDs and, on Windows, drives without a letter.",
				"To check each drive use output.drives, as the sum hides a full one.",
			},
		},
	}
}

type diskConfig struct {
	Path string `json:"path" doc:"Drive, folder or share, e.g. D:\\ or \\\\server\\share (relative: to the project folder); empty: all local drives" schema:"path,example=D:\\"`
}

type diskAction struct {
	diskConfig
	src source
}

// space is the free space of a drive.
type space struct{ free, total uint64 }

func (s space) output() map[string]any {
	return map[string]any{"free": int64(s.free), "total": int64(s.total), "percentFree": s.percent()} //nolint:gosec // no drive has 8 EB
}

func (s space) percent() float64 { return round(100 * float64(s.free) / float64(s.total)) }

func (s space) String() string {
	return fmt.Sprintf("%.1f %% free (%.1f of %.1f GB)", s.percent(), gigabytes(s.free), gigabytes(s.total))
}

func (a *diskAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	if strings.TrimSpace(a.Path) != "" {
		s, err := a.measure(ctx, paths.Resolve(ctx, a.Path))
		if err != nil {
			if ctx.Err() != nil {
				return action.Result{}, ctx.Err()
			}
			return action.Result{}, fmt.Errorf("cannot measure the free space of %q: %w", a.Path, err)
		}
		ec.Logf(slog.LevelInfo, "%s: %s", a.Path, s)
		return action.Result{Output: s.output()}, nil
	}
	names, err := a.src.Drives()
	if err != nil {
		return action.Result{}, fmt.Errorf("cannot list the local drives: %w", err)
	}
	var sum space
	drives := []any{}
	for _, name := range names {
		s, err := a.measure(ctx, name)
		if ctx.Err() != nil {
			return action.Result{}, ctx.Err()
		}
		if err != nil {
			ec.Logf(slog.LevelWarn, "%s is left out: %v", name, err)
			continue
		}
		ec.Logf(slog.LevelInfo, "%s: %s", name, s)
		sum.free += s.free
		sum.total += s.total
		out := s.output()
		out["path"] = name
		drives = append(drives, out)
	}
	if len(drives) == 0 {
		return action.Result{}, errors.New("no local drive can be read")
	}
	out := sum.output()
	out["drives"] = drives
	return action.Result{Output: out}, nil
}

// measure reads the free space of the drive of a folder or file. A share that does not
// answer cannot be interrupted: when the run ends, the call is left to end by itself.
func (a *diskAction) measure(ctx context.Context, p string) (space, error) {
	if runtime.GOOS != "windows" && strings.HasPrefix(p, `\\`) {
		return space{}, errors.New(`paths like \\server\share exist only on Windows; mount the share and use its folder`)
	}
	type answer struct {
		space
		err error
	}
	done := make(chan answer, 1)
	go func() {
		var r answer
		r.free, r.total, r.err = a.src.Disk(p)
		if r.err != nil {
			// Windows measures folders only.
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				r.free, r.total, r.err = a.src.Disk(filepath.Dir(p))
			}
		}
		done <- r
	}()
	select {
	case r := <-done:
		switch {
		case errors.Is(r.err, fs.ErrNotExist):
			return space{}, errors.New("the path does not exist")
		case r.err != nil:
			return space{}, r.err
		case r.total == 0:
			return space{}, errors.New("its file system does not tell its size")
		}
		return r.space, nil
	case <-ctx.Done():
		return space{}, ctx.Err()
	}
}
