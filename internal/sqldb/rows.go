package sqldb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// Rows reads the rows of a query with the values of ADR 0007 (value). Next, Values and
// Err are used as those of sql.Rows; the caller closes it.
type Rows struct {
	rows *sql.Rows
	// conn is the name of the connection for messages; empty: errors stay as they are.
	conn   string
	names  []string
	kinds  []int // of the columns, see columnKind
	values []any
	ptrs   []any // to values, for Scan
}

// Query runs a statement on the database of the connection conn. Every column needs a
// name of its own, because the rows become records or objects.
func Query(ctx context.Context, db *sql.DB, conn, stmt string, args []any) (*Rows, error) {
	rows, err := db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("connection %s: %w", conn, err)
	}
	r := &Rows{rows: rows, conn: conn}
	if err := r.columns(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	for i, n := range r.names {
		if slices.Contains(r.names[:i], n) {
			_ = rows.Close()
			return nil, fmt.Errorf("the query returns the column %q twice; give one of them another name with AS", n)
		}
	}
	return r, nil
}

// QueryPrepared runs a prepared statement, e.g. for a lookup with many keys. Columns may
// repeat: the caller knows them by their position.
func QueryPrepared(ctx context.Context, stmt *sql.Stmt, args []any) (*Rows, error) {
	rows, err := stmt.QueryContext(ctx, args...)
	if err != nil {
		return nil, err
	}
	return &Rows{rows: rows}, nil
}

// columns reads the names and types of the columns.
func (r *Rows) columns() error {
	cols, err := r.rows.ColumnTypes()
	if err != nil {
		return err
	}
	r.names, r.kinds = make([]string, len(cols)), make([]int, len(cols))
	r.values, r.ptrs = make([]any, len(cols)), make([]any, len(cols))
	for i, c := range cols {
		r.names[i], r.kinds[i] = c.Name(), columnKind(c.DatabaseTypeName())
		r.ptrs[i] = &r.values[i]
	}
	return nil
}

// Names returns the names of the columns of a Query.
func (r *Rows) Names() []string { return r.names }

// Next moves to the next row; false at the end or after an error (Err).
func (r *Rows) Next() bool { return r.rows.Next() }

// Values returns the values of the row in the order of the columns. The slice is used
// again for the next row, its values are not.
func (r *Rows) Values() ([]any, error) {
	if r.ptrs == nil {
		// Only now for a prepared statement: a lookup without a row does not need them.
		if err := r.columns(); err != nil {
			return nil, err
		}
	}
	if err := r.rows.Scan(r.ptrs...); err != nil {
		return nil, err
	}
	for i, v := range r.values {
		r.values[i] = value(v, r.kinds[i])
	}
	return r.values, nil
}

// Err returns the error that ended Next, if any.
func (r *Rows) Err() error {
	err := r.rows.Err()
	if err != nil && r.conn != "" {
		return fmt.Errorf("connection %s: %w", r.conn, err)
	}
	return err
}

// Close ends the query.
func (r *Rows) Close() { _ = r.rows.Close() }
