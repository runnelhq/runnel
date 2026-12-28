package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
}

// Row is a row to write: its columns and their values in the same order, as in a record.
// Write converts the values in place (Arg).
type Row struct {
	Columns []string
	Values  []any
}

// Write writes n rows in one transaction: all or none. row returns the i-th row when it
// is its turn; its error ends the transaction like one of the database.
func (t *Target) Write(ctx context.Context, n int, row func(i int) (Row, error)) error {
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	err := t.write(ctx, n, row)
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("writing to %s took longer than %s", t.Table, t.Timeout)
	}
	return fmt.Errorf("%s: %w", t.Table, err)
}

func (t *Target) write(ctx context.Context, n int, row func(i int) (Row, error)) (err error) {
	tx, err := t.DB.BeginTx(ctx, nil)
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

// splitUpsert changes the row; if there is none, it inserts it (SQL Server).
func (w *txWriter) splitUpsert(ctx context.Context, columns []string, args []any, update []string) error {
	t, d := w.t, w.t.Dialect
	set := update
	if len(set) == 0 {
		set = t.Keys[:1] // as Dialect.Update
	}
	values := make([]any, 0, len(set)+len(t.Keys))
	for _, names := range [][]string{set, t.Keys} {
		for _, n := range names {
			var v any // a column the row does not have is NULL
			if i := slices.Index(columns, n); i >= 0 {
				v = args[i]
			}
			values = append(values, v)
		}
	}
	res, err := w.exec(ctx, d.Update(t.Table, t.Keys, update), values)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	_, err = w.exec(ctx, d.Insert(t.Table, columns), args)
	return err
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
