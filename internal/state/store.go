package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the driver "sqlite", as for the run history (ADR 0026)

	"github.com/runnelhq/runnel/internal/paths"
)

// FileName is the name of the file with the state in the folder of a project.
const FileName = "state.db"

// Format is the version of the tables (PRAGMA user_version).
const Format = 1

// ErrNewer is returned for a file written by a newer runnel; it is not changed.
var ErrNewer = errors.New("the state was written by a newer runnel")

// rev grows with every change of a value and is never used again, so that a run notices
// that a value it has read was changed, deleted or replaced in the meantime.
const createTable = `CREATE TABLE state (
	rev         INTEGER PRIMARY KEY AUTOINCREMENT,
	environment TEXT NOT NULL,
	key         TEXT NOT NULL,
	type        TEXT NOT NULL,
	value       TEXT NOT NULL,
	updated     TEXT NOT NULL,
	run_id      TEXT NOT NULL,
	path        TEXT NOT NULL,
	UNIQUE (environment, key)
)`

// open opens the state in dir for one operation. The file is opened and closed each time:
// runs use it once or twice, and several processes may share it (service, runnel run). It
// keeps the journal of SQLite's default mode, so that the state is a single file to back up.
// db is nil if there is no file and create is false.
func open(dir string, create bool) (db *sql.DB, err error) {
	path := filepath.Join(dir, FileName)
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_txlock", "immediate") // reading and writing at the end of a run is one step
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("cannot create the folder of the state: %w", err)
		}
	} else {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		q.Add("mode", "rw")
	}
	if db, err = sql.Open("sqlite", paths.SQLite(path, q)); err != nil {
		return nil, fmt.Errorf("cannot open the state %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// tables reports whether the file has the tables yet.
func tables(ctx context.Context, q querier) (bool, error) {
	var v int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return false, err
	}
	if v > Format {
		return false, ErrNewer
	}
	return v > 0, nil
}

// read runs fn on the state in dir, unless there is none yet.
func read(ctx context.Context, dir string, fn func(db *sql.DB) error) error {
	db, err := open(dir, false)
	if err != nil || db == nil {
		return err
	}
	defer func() { _ = db.Close() }()
	ok, err := tables(ctx, db)
	if ok {
		err = fn(db)
	}
	if err != nil {
		return fmt.Errorf("cannot read the state %s: %w", filepath.Join(dir, FileName), err)
	}
	return nil
}

// load returns the stored values of keys and their revisions, read together; a key without
// a value is in neither.
func load(ctx context.Context, dir, environment string, keys []string) (map[string]Entry, map[string]int64, error) {
	entries, revs := map[string]Entry{}, map[string]int64{}
	err := read(ctx, dir, func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		for _, key := range keys {
			var rev int64
			var typ, text, updated string
			err := tx.QueryRowContext(ctx, "SELECT rev, type, value, updated FROM state WHERE environment = ? AND key = ?", environment, key).
				Scan(&rev, &typ, &text, &updated)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
			var e Entry
			if e.Value, err = decode(typ, text); err != nil {
				return err
			}
			if e.Updated, err = time.Parse(time.RFC3339Nano, updated); err != nil {
				return err
			}
			entries[key], revs[key] = e, rev
		}
		return nil
	})
	return entries, revs, err
}

// keys returns the keys of an environment that have a value.
func keys(ctx context.Context, dir, environment string) (map[string]bool, error) {
	out := map[string]bool{}
	err := read(ctx, dir, func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, "SELECT key FROM state WHERE environment = ?", environment)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				return err
			}
			out[key] = true
		}
		return rows.Err()
	})
	return out, err
}

// save stores values in one transaction, unless a key in read has another revision now.
func save(ctx context.Context, dir string, run Run, values map[string]Entry, read map[string]int64) error {
	return change(ctx, dir, func(tx *sql.Tx) error {
		for key, e := range values {
			if rev, ok := read[key]; ok {
				if err := unchanged(ctx, tx, run.Environment, key, rev); err != nil {
					return err
				}
			}
			typ, text, err := encode(e.Value)
			if err != nil {
				return err
			}
			if err := insert(ctx, tx, run.Environment, key, typ, text, e.Updated, run); err != nil {
				return err
			}
		}
		return checkCount(ctx, tx, run.Environment)
	})
}

// change runs fn on the state in dir in one transaction; without a file, it creates one.
func change(ctx context.Context, dir string, fn func(tx *sql.Tx) error) error {
	db, err := open(dir, true)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	switch ok, err := tables(ctx, tx); {
	case err != nil:
		return err
	case !ok:
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("%s; PRAGMA user_version = %d", createTable, Format)); err != nil {
			return err
		}
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// insert stores a value under a new revision; without a run, it was changed by hand.
func insert(ctx context.Context, tx *sql.Tx, environment, key, typ, text string, updated time.Time, by Run) error {
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO state (environment, key, type, value, updated, run_id, path) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		environment, key, typ, text, updated.UTC().Format(time.RFC3339Nano), by.ID, by.Path)
	return err
}

// checkCount fails if an environment has too many keys.
func checkCount(ctx context.Context, tx *sql.Tx, environment string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM state WHERE environment = ?", environment).Scan(&n); err != nil {
		return err
	}
	if n > MaxKeys {
		return errTooMany
	}
	return nil
}

// unchanged fails if the value of key is no longer the one with revision rev (0: none).
func unchanged(ctx context.Context, tx *sql.Tx, environment, key string, rev int64) error {
	var now int64
	var by string
	err := tx.QueryRowContext(ctx, "SELECT rev, run_id FROM state WHERE environment = ? AND key = ?", environment, key).Scan(&now, &by)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if rev != 0 {
			return fmt.Errorf("%q was deleted after this run had read it", key)
		}
		return nil
	case err != nil:
		return err
	case now != rev && by == "":
		return fmt.Errorf("%q was changed by hand after this run had read it", key)
	case now != rev:
		return fmt.Errorf("%q was changed by run %s after this run had read it", key, by)
	}
	return nil
}
