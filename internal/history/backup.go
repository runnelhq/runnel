package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/filelock"
	"github.com/runnelhq/runnel/internal/paths"
)

// FileFormat returns the version of the SQLite file at path (the history or the state) and
// does not change the file; 0 if there is none.
func FileFormat(ctx context.Context, path string) (int, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("mode", "ro")
	db, err := sql.Open("sqlite", paths.SQLite(path, q))
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	var format int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&format); err != nil {
		return 0, fmt.Errorf("cannot read %s: %w", path, err)
	}
	return format, nil
}

// Backup is a copy of a SQLite file (the history or the state) next to it, for the time of
// an update. It lies in the same folder, so that the same accounts can read it.
type Backup struct {
	Path   string // the file
	Copy   string
	format int // of the file when it was copied
}

// BackupFile copies the file at path, which no process should write meanwhile.
func BackupFile(ctx context.Context, path string) (*Backup, error) {
	b := &Backup{Path: path, Copy: path + ".before-update"}
	var err error
	if b.format, err = FileFormat(ctx, path); err != nil {
		return nil, err
	}
	if err := b.copy(ctx); err != nil {
		_ = b.Discard()
		return nil, fmt.Errorf("cannot back up %s: %w", path, err)
	}
	return b, nil
}

func (b *Backup) copy(ctx context.Context) error {
	info, err := os.Stat(b.Path)
	if err != nil {
		return err
	}
	if err := b.Discard(); err != nil { // of an update that was interrupted
		return err
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("mode", "rw") // never creates it
	db, err := sql.Open("sqlite", paths.SQLite(b.Path, q))
	if err != nil {
		return err
	}
	// Unlike a copy of the file, this includes what is still in its write-ahead log.
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", b.Copy)
	if err = errors.Join(err, db.Close()); err != nil {
		return err
	}
	return os.Chmod(b.Copy, info.Mode().Perm())
}

// Restore brings the copy back if the format of the file has changed since, and reports
// whether it did. If that fails, the copy stays.
func (b *Backup) Restore(ctx context.Context) (bool, error) {
	if format, err := FileFormat(ctx, b.Path); err == nil && format == b.format {
		return false, b.Discard()
	}
	// The write-ahead log belongs to the newer file; with the old one it would destroy it.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := remove(b.Path + suffix); err != nil {
			return false, b.failed(err)
		}
	}
	if err := filelock.Retry(func() error { return os.Rename(b.Copy, b.Path) }); err != nil {
		return false, b.failed(err)
	}
	return true, nil
}

func (b *Backup) failed(err error) error {
	return fmt.Errorf("cannot restore %s; its backup is %s: %w", b.Path, filepath.Base(b.Copy), err)
}

// Discard removes the copy.
func (b *Backup) Discard() error { return remove(b.Copy) }

func remove(path string) error {
	err := filelock.Retry(func() error { return os.Remove(path) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
