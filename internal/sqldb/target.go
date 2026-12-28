package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

// Target is a table that rows are written to: inserted, or with Keys inserted or updated.
type Target struct {
	DB      *sql.DB
	Dialect Dialect
	Table   string
	// Keys are the columns that identify a row for an upsert; none: insert only.
	Keys []string
	// Update are the columns an upsert changes in an existing row; none: all columns of
	// the row except the keys.
	Update []string
	// Timeout limits each transaction.
	Timeout time.Duration

	keys *Keys // set by Prepare
}

// deadlockTries is how often a transaction runs when the database undoes it because of a
// deadlock with another one.
const deadlockTries = 10

// Prepare checks the table before the first row of an upsert: the keys need a unique
// index where the database does not check that itself, or parallel runs could insert a
// row twice.
func (t *Target) Prepare(ctx context.Context) error {
	if len(t.Keys) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	if t.Dialect.unique != nil {
		indexes, err := t.Dialect.unique(ctx, t.DB, t.Dialect.Quote(t.Table))
		if err != nil {
			return fmt.Errorf("%s: %w", t.Table, err)
		}
		isKey := func(c string) bool {
			return slices.ContainsFunc(t.Keys, func(k string) bool { return strings.EqualFold(k, c) })
		}
		if !slices.ContainsFunc(indexes, func(columns []string) bool {
			return !slices.ContainsFunc(columns, func(c string) bool { return !isKey(c) })
		}) {
			return fmt.Errorf("%s has no unique index on the keys (%s); without one, parallel runs could insert a row twice", t.Table, strings.Join(t.Keys, ", "))
		}
	}
	var err error
	t.keys, err = t.Dialect.Keys(ctx, t.DB, t.Table, t.Keys)
	return err
}

// Row is a row to write: its columns and their values in the same order, as in a record.
// Write converts the values in place (Arg).
type Row struct {
	Columns []string
	Values  []any
}

// Write writes n rows in one transaction: all or none. row returns the i-th row when it
// is its turn; its error ends the transaction like one of the database. After a deadlock
// the transaction runs again, so row may be asked for a row more than once.
func (t *Target) Write(ctx context.Context, n int, row func(i int) (Row, error)) error {
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	err := t.write(ctx, n, row)
	for try := 1; try < deadlockTries && err != nil && t.Dialect.deadlock != nil && t.Dialect.deadlock(err); try++ {
		// A random pause, so that the same transactions do not meet again; short, so the
		// next write notices a cancelled run.
		time.Sleep(time.Duration(rand.Int64N(int64(try) * int64(20*time.Millisecond)))) //nolint:gosec // no secret
		err = t.write(ctx, n, row)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("writing to %s took longer than %s", t.Table, t.Timeout)
	}
	return fmt.Errorf("%s: %w", t.Table, err)
}

func (t *Target) write(ctx context.Context, n int, row func(i int) (Row, error)) (err error) {
	var opts sql.TxOptions
	if len(t.Keys) > 0 {
		opts.Isolation = t.Dialect.isolation
	}
	tx, err := t.DB.BeginTx(ctx, &opts)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	w := &txWriter{t: t, tx: tx, stmts: map[string]*sql.Stmt{}}
	for i := range n {
		r, err := row(i)
		if err != nil {
			return err
		}
		if err := w.writeRow(ctx, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// txWriter writes the rows of one transaction.
type txWriter struct {
	t  *Target
	tx *sql.Tx
	// stmts are the prepared statements by their text: rows with the same columns share one.
	stmts map[string]*sql.Stmt
}

func (w *txWriter) writeRow(ctx context.Context, r Row) error {
	args := r.Values
	for i, v := range args {
		a, err := Arg(v)
		if err != nil {
			return fmt.Errorf("field %s: %w", r.Columns[i], err)
		}
		args[i] = a
	}
	t, d := w.t, w.t.Dialect
	if len(t.Keys) == 0 {
		_, err := w.exec(ctx, d.Insert(t.Table, r.Columns), args)
		return err
	}
	update := t.Update
	if len(update) == 0 {
		for _, c := range r.Columns {
			if !slices.Contains(t.Keys, c) {
				update = append(update, c)
			}
		}
	}
	if !d.SplitUpsert() {
		_, err := w.exec(ctx, d.Upsert(t.Table, r.Columns, t.Keys, update), args)
		return err
	}
	return w.splitUpsert(ctx, r.Columns, args, update)
}

// splitUpsert changes the row; if there is none, it inserts it (SQL Server, MySQL).
func (w *txWriter) splitUpsert(ctx context.Context, columns []string, args []any, update []string) error {
	t, d := w.t, w.t.Dialect
	set := update
	if len(set) == 0 {
		set = t.Keys[:1] // as Dialect.Update
	}
	value := func(name string) any { // a column the row does not have is NULL
		if i := slices.Index(columns, name); i >= 0 {
			return args[i]
		}
		return nil
	}
	values := make([]any, 0, len(set)+len(t.Keys))
	for _, n := range set {
		values = append(values, value(n))
	}
	for i, k := range t.Keys {
		v, err := t.keys.Arg(i, value(k))
		if err != nil {
			return err
		}
		values = append(values, v)
	}
	change := func() (found bool, err error) {
		res, err := w.exec(ctx, d.Update(t.Table, t.Keys, update), values)
		if err != nil {
			return false, err
		}
		n, err := res.RowsAffected()
		return n > 0, err
	}
	if found, err := change(); err != nil || found {
		return err
	}
	_, err := w.exec(ctx, d.Insert(t.Table, columns), args)
	if err == nil || d.duplicate == nil || !d.duplicate(err) {
		return err
	}
	// Another run was faster and has inserted the row. If there is still none, the row
	// breaks another unique index.
	found, again := change()
	if again != nil {
		return again
	}
	if !found {
		return err
	}
	return nil
}

// exec runs a statement of the transaction, prepared on its first use.
func (w *txWriter) exec(ctx context.Context, text string, args []any) (sql.Result, error) {
	s := w.stmts[text]
	if s == nil {
		var err error
		if s, err = w.tx.PrepareContext(ctx, text); err != nil {
			return nil, err
		}
		w.stmts[text] = s
	}
	return s.ExecContext(ctx, args...)
}
