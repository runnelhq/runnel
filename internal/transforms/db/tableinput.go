package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/sqldb"
	"github.com/runnelhq/runnel/internal/transform"
)

// db.table-input reads the rows of a query as records: one field per column, in the
// order of the columns, with the types of ADR 0007 (sqldb.Value).
var tableInputDefinition = transform.Definition{
	Type:        "db.table-input",
	Category:    transform.CategoryInput,
	Reach:       action.Outside,
	Label:       "Table Input",
	Description: "Reads the rows of an SQL query as records, one field per column",
	Example:     "connection: app-db\nsql: SELECT id, name, amount FROM orders WHERE status = @status\nparams:\n  status: open\n",
	Config:      tableInput{},
	New:         newTableInput,
	Reference: action.Reference{
		Records: "Creates one record per row of the query, one field per column in their order with the type the database returns, and passes it to all data links; it has no incoming links.",
		Errors:  "Stops the pipeline when the connection cannot be opened, a parameter @name has no value, the database rejects the query, a column name appears twice, or reading all rows takes longer than timeout.",
		Limits:  []string{"timeout limits the query with reading all rows (default 5m); the rows are read as a stream."},
	},
}

type tableInput struct {
	Connection string            `json:"connection" doc:"Connection of the database (the name of a file <name>.connection.yaml)" schema:"required,connection=sqlite|sqlserver|postgres|mysql,example=app-db"`
	SQL        string            `json:"sql" doc:"The query; values as @name with the value under params, never written into the query" schema:"required,format=runnel-sql,example=SELECT * FROM customers"`
	Params     map[string]string `json:"params" doc:"Values of the parameters @name of the query; may use ${…}; null is the NULL of the database"`
	Timeout    string            `json:"timeout" doc:"Longest time the query may take, reading all rows included" schema:"format=runnel-duration,default=5m"`

	params map[string]any // Params with nil for null in the file, the NULL of the database
}

func newTableInput(with map[string]any) (transform.Transform, error) {
	t := &tableInput{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if _, err := sqldb.Timeout(t.Timeout); err != nil {
		return nil, err
	}
	given, _ := with["params"].(map[string]any)
	t.params = make(map[string]any, len(t.Params))
	for name, text := range t.Params {
		if v, ok := given[name]; ok && v == nil {
			t.params[name] = nil
			continue
		}
		t.params[name] = text
	}
	if _, err := sqldb.Args(t.SQL, t.params); err != nil {
		return nil, err
	}
	return t, nil
}

// Init reports an open schema: the columns are only known when the query runs, and
// checking a pipeline does not open the database.
func (t *tableInput) Init(*transform.InitContext) (record.Schema, error) {
	return record.OpenSchema(), nil
}

func (t *tableInput) Process(ctx context.Context, _ <-chan transform.Batch, out *transform.Output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	conn, err := out.Connection(ctx, t.Connection)
	if err != nil {
		return err
	}
	db, err := sqldb.Open(ctx, connections.Builtin(), conn)
	if err != nil {
		return err
	}
	stmt, args, err := sqldb.Statement(conn, t.SQL, t.params)
	if err != nil {
		return err
	}
	timeout, _ := sqldb.Timeout(t.Timeout)
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err = t.read(qctx, db, stmt, args, out)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err() // the pipeline was stopped
	case errors.Is(qctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("the query took longer than %s", timeout)
	}
	return err
}

func (t *tableInput) read(ctx context.Context, db *sql.DB, stmt string, args []any, out *transform.Output) error {
	rows, err := sqldb.Query(ctx, db, t.Connection, stmt, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	names := rows.Names()
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return err
		}
		fields := make([]record.Field, len(names))
		for i, n := range names {
			fields[i] = record.Field{Name: n, Value: values[i]}
		}
		if err := out.Emit(record.FromFields(fields)); err != nil {
			return err
		}
	}
	return rows.Err()
}
