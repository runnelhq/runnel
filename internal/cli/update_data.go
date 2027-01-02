package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/sysinfo"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// spaceLeft is what must stay free on a disk besides the backups.
const spaceLeft = 100 << 20

// dataPlan is what the other version does with the run histories and states of the
// services.
type dataPlan struct {
	// files change their format when the running services start with the other version.
	files []string
	// changed: a format changes, so that the installed version cannot read the file then.
	changed bool
}

// add compares the files of a service with the formats the other version writes.
func (d *dataPlan) add(ctx context.Context, s service, formats update.Formats, version string) error {
	base := s.Options["history-dir"]
	if base == "" {
		base = winsvc.HistoryDir()
	}
	dir, err := history.ProjectDir(base, s.Project)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name, what string
		format     int
	}{{history.FileName, "run history", formats.History}, {state.FileName, "state", formats.State}} {
		path := filepath.Join(dir, f.name)
		has, err := history.FileFormat(ctx, path)
		switch {
		case err != nil:
			return err
		case has > f.format:
			return fmt.Errorf("%s cannot read the %s of service %s, a newer version has written it: %s", version, f.what, s.Name, path)
		case has == 0 || has == f.format:
			continue
		}
		d.changed = true
		// Two services can share a project and its files.
		if !s.stopped() && !slices.Contains(d.files, path) {
			d.files = append(d.files, path)
		}
	}
	return nil
}

// checkSpace reports an error if the backups of files do not fit on their disks. All are
// counted for each disk: whether two folders share one is not always known.
func (u *updater) checkSpace(files []string) error {
	var need uint64
	for _, path := range files {
		for _, suffix := range []string{"", "-wal"} {
			info, err := os.Stat(path + suffix)
			if err == nil {
				need += uint64(max(info.Size(), 0)) //nolint:gosec // not negative
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	for _, path := range files {
		free, _, err := u.diskFree(filepath.Dir(path))
		if errors.Is(err, sysinfo.ErrNotAvailable) {
			continue // the backup itself fails if it does not fit
		}
		if err != nil {
			return err
		}
		if free < need+spaceLeft {
			return fmt.Errorf("not enough space to back up the run history and state in %s: %d MB free, %d MB needed",
				filepath.Dir(path), free>>20, (need+spaceLeft)>>20)
		}
	}
	return nil
}

// backUp copies files while the services are stopped. After an error it returns the copies
// made so far.
func backUp(ctx context.Context, p *printer, files []string) ([]*history.Backup, error) {
	var backups []*history.Backup
	for _, path := range files {
		p.printf("Backing up %s ...\n", path)
		b, err := history.BackupFile(ctx, path)
		if err != nil {
			return backups, err
		}
		backups = append(backups, b)
	}
	return backups, nil
}

// discard removes backups that are not needed any more; they hold data of runs.
func discard(p *printer, backups []*history.Backup) {
	for _, b := range backups {
		if err := b.Discard(); err != nil {
			p.printf("Cannot remove the backup %s, delete it: %v\n", b.Copy, err)
		}
	}
}

// restore brings back the files whose format the version to has changed.
func restore(ctx context.Context, p *printer, backups []*history.Backup, to string) error {
	var errs []error
	for _, b := range backups {
		restored, err := b.Restore(ctx)
		if err != nil {
			errs = append(errs, err)
		}
		if !restored {
			continue
		}
		if filepath.Base(b.Path) == state.FileName {
			p.printf("Restored %s: what runs have stored with %s is gone, so a run can process data again.\n", b.Path, to)
		} else {
			p.printf("Restored %s: runs with %s are missing in the run history.\n", b.Path, to)
		}
	}
	return errors.Join(errs...)
}

// backupNote names the backups that stay when the way back fails.
func backupNote(backups []*history.Backup) string {
	if len(backups) == 0 {
		return ""
	}
	names := make([]string, len(backups))
	for i, b := range backups {
		names[i] = b.Copy
	}
	return " (backups: " + strings.Join(names, ", ") + ")"
}
