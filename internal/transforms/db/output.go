package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/sqldb"
	"github.com/runnelhq/runnel/internal/transform"
)

// db.table-output inserts each record as a new row; db.upsert inserts it or, if a row
// with the same keys exists, updates that row. Both write in transactions of commitSize
// rows and pass the written records on.
var tableOutputDefinition = transform.Definition{
	Type:         "db.table-output",
	Category:     transform.CategoryOutput,
	Reach:        action.Outside,
	Label:        "Table Output",
	Description:  "Inserts each record as a new row into a database table",
	Example:      "connection: app-db\ntable: orders\nfields: [id, customer, amount]\ncommitSize: 1000\n",
	Config:       tableOutput{},
	New:          newTableOutput,
	RecordErrors: true,
	Reference: action.Reference{
		Records: "Passes every written record on unchanged to all data links, once its transaction is committed.",
		Errors:  "When a transaction fails, its rows are written again one by one with an error link, so that only the failing records go there; without one, the pipeline stops and the transactions committed before stay.",
		Limits:  []string{"commitSize rows per transaction (default 1000); timeout limits each transaction (default 5m)."},
	},
}

var upsertDefinition = transform.Definition{
	Type:         "db.upsert",
	Category:     transform.CategoryOutput,
	Reach:        action.Outside,
	Label:        "Insert or Update",
	Description:  "Updates the row with the same keys in a database table, or inserts the record as a new row",
	Example:      "connection: app-db\ntable: customers\nkeys: [id]\nfields: [id, name, email]\n",
	Config:       upsert{},
	New:          newUpsert,
	RecordErrors: true,
	Reference: action.Reference{
		Records: "Passes every written record on unchanged to all data links, once its transaction is committed.",
		Errors:  "When a transaction fails, its rows are written again one by one with an error link, so that only the failing records go there; without one, the pipeline stops and the transactions committed before stay.",
		Limits:  []string{"commitSize rows per transaction (default 1000); timeout limits each transaction (default 5m)."},
	},
}

type tableOutput struct {
	Connection string   `json:"connection" doc:"Connection of the database (the name of a file <name>.connection.yaml)" schema:"required,connection=sqlite|sqlserver|postgres|mysql,example=app-db"`
	Table      string   `json:"table" doc:"Table to write to, e.g. orders or sales.orders" schema:"required,example=orders"`
	Fields     []string `json:"fields" doc:"Fields to write, each into the column of the same name; empty: all fields (not those starting with _)" schema:"format=runnel-field"`
	CommitSize int      `json:"commitSize" doc:"Rows per transaction" schema:"default=1000"`
	Timeout    string   `json:"timeout" doc:"Longest time one transaction may take" schema:"format=runnel-duration,default=5m"`
}

type upsert struct {
	tableOutput
	Keys   []string `json:"keys" doc:"Fields that identify a row; SQLite, PostgreSQL and MySQL need a unique index on them" schema:"required,format=runnel-field"`
	Update []string `json:"update" doc:"Fields to change in an existing row; empty: all written fields except the keys" schema:"format=runnel-field"`
}

func newTableOutput(with map[string]any) (transform.Transform, error) {
	t := &tableOutput{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if err := t.check(); err != nil {
		return nil, err
	}
	return &writer{cfg: t}, nil
}

func newUpsert(with map[string]any) (transform.Transform, error) {
	u := &upsert{}
	if err := transform.DecodeConfig(with, u); err != nil {
		return nil, err
	}
	if err := u.check(); err != nil {
		return nil, err
	}
	if len(u.Keys) == 0 {
		return nil, errors.New("keys: name at least one field that identifies a row")
	}
	for _, list := range [][]string{u.Keys, u.Update} {
		for _, f := range list {
			if err := sqldb.CheckColumn(f); err != nil {
				return nil, err
			}
			if len(u.Fields) > 0 && !slices.Contains(u.Fields, f) {
				return nil, fmt.Errorf("%s is not one of the fields to write (fields)", f)
			}
		}
	}
	return &writer{cfg: &u.tableOutput, keys: u.Keys, update: u.Update}, nil
}

func (t *tableOutput) check() error {
	if err := sqldb.CheckTable(t.Table); err != nil {
		return err
	}
	for _, f := range t.Fields {
		if err := sqldb.CheckColumn(f); err != nil {
			return err
		}
	}
	if t.CommitSize < 0 {
		return errors.New("commitSize must not be negative")
	}
	_, err := sqldb.Timeout(t.Timeout)
	return err
}

// writer writes records to a table: inserts only, or upserts with keys.
type writer struct {
	cfg    *tableOutput
	keys   []string // upsert: the keys; nil for db.table-output
	update []string
}

// Init passes the incoming schema on and checks that the named fields come in.
func (w *writer) Init(ic *transform.InitContext) (record.Schema, error) {
	for name, list := range map[string][]string{"fields": w.cfg.Fields, "keys": w.keys, "update": w.update} {
		for i, f := range list {
			ic.Use(f, fmt.Sprintf("%s[%d]", name, i))
		}
	}
	return ic.In, nil
}

func (w *writer) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	conn, err := out.Connection(ctx, w.cfg.Connection)
	if err != nil {
		return err
	}
	db, err := sqldb.Open(ctx, connections.Builtin(), conn)
	if err != nil {
		return err
	}
	size := w.cfg.CommitSize
	if size == 0 {
		size = 1000
	}
	timeout, _ := sqldb.Timeout(w.cfg.Timeout)
	run := &writeRun{w: w, out: out, target: &sqldb.Target{
		DB: db, Dialect: sqldb.DialectOf(conn.Type), Table: w.cfg.Table, Keys: w.keys, Update: w.update, Timeout: timeout,
	}}
	if err := run.target.Prepare(ctx); err != nil {
		return err
	}
	buf := make([]record.Record, 0, size)
	for b := range in {
		for _, r := range b {
			buf = append(buf, r)
			if len(buf) == size {
				if err := run.flush(ctx, buf); err != nil {
					return err
				}
				buf = buf[:0]
			}
		}
	}
	if err := run.flush(ctx, buf); err != nil {
		return err
	}
	msg := fmt.Sprintf("wrote %d %s to %s", run.written, rows(run.written), w.cfg.Table)
	if run.failed > 0 {
		msg += fmt.Sprintf(", %d failed", run.failed)
	}
	out.Logf(slog.LevelInfo, "%s", msg)
	return nil
}

// writeRun is a run of db.table-output or db.upsert: the table and the counts.
type writeRun struct {
	w               *writer
	out             *transform.Output
	target          *sqldb.Target
	written, failed int
}

// write writes records in one transaction.
func (run *writeRun) write(ctx context.Context, recs []record.Record) error {
	return run.target.Write(ctx, len(recs), func(i int) (sqldb.Row, error) { return run.w.row(recs[i]) })
}

// flush writes buf in one transaction and emits its records. If the transaction fails
// and there are error links, it writes the records once more row by row.
func (run *writeRun) flush(ctx context.Context, buf []record.Record) error {
	if len(buf) == 0 {
		return nil
	}
	err := run.write(ctx, buf)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return ctx.Err()
	case !run.out.HasErrorLinks():
		return err
	default:
		return run.rowByRow(ctx, buf)
	}
	for _, r := range buf {
		if err := run.out.Emit(r); err != nil {
			return err
		}
	}
	run.written += len(buf)
	return nil
}

// rowByRow writes the records of a transaction that was rolled back once more row by row,
// so that only the rows that fail go to the error link.
func (run *writeRun) rowByRow(ctx context.Context, buf []record.Record) error {
	for _, r := range buf {
		if err := run.write(ctx, []record.Record{r}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			run.failed++
			if err := run.out.Fail(r, "", err); err != nil {
				return err
			}
			continue
		}
		run.written++
		if err := run.out.Emit(r); err != nil {
			return err
		}
	}
	return nil
}

func rows(n int) string {
	if n == 1 {
		return "row"
	}
	return "rows"
}

// row returns what is written of a record: the named fields, or all that do not start
// with _.
func (w *writer) row(r record.Record) (sqldb.Row, error) {
	cols := w.cfg.Fields
	if len(cols) == 0 {
		names := r.Names()
		cols = make([]string, 0, len(names))
		for _, n := range names {
			if !strings.HasPrefix(n, "_") {
				cols = append(cols, n)
			}
		}
		for _, c := range cols {
			if err := sqldb.CheckColumn(c); err != nil {
				return sqldb.Row{}, err
			}
		}
	}
	values := make([]any, len(cols))
	for i, c := range cols {
		values[i], _ = r.Get(c)
	}
	return sqldb.Row{Columns: cols, Values: values}, nil
}
