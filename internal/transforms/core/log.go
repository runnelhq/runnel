package core

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.log writes records, or a text per record (message), to the run log and passes
// them on unchanged.
var logDefinition = transform.Definition{
	Parallel:     true,
	Type:         "core.log",
	RecordErrors: true,
	Category:     transform.CategoryOutput,
	Reach:        action.Inside,
	Label:        "Log",
	Description:  "Writes records or a text per record to the run log and passes the records on",
	Example:      "message: \"Customer {{ record.kdnr }}: {{ record.name }}\"\nevery: 1000\n",
	Config:       logRecords{},
	New:          newLog,
	Reference: action.Reference{
		Records: "Passes all records on unchanged to all data links; writes every n-th of them (every) to the run log: the record (its fields) or, with message, the text.",
		Errors:  "A record whose message cannot be evaluated goes unchanged to the error link instead of the data links; without one, the pipeline stops. Stops the pipeline for an invalid level.",
	},
}

type logRecords struct {
	Message string   `json:"message" doc:"Text to write instead of the record, evaluated for every written record; may span several lines and contain expressions in {{ … }}, e.g. {{ record.name }}. Empty: the record is written (fields)" schema:"format=runnel-text,example=Customer {{ record.kdnr }}: {{ record.name }},expressions"`
	Level   string   `json:"level" doc:"Log level of the messages" schema:"enum=debug|info|warn|error,default=info"`
	Every   int64    `json:"every" doc:"Writes every n-th record, e.g. 1000 for large data" schema:"default=1"`
	Fields  []string `json:"fields" doc:"Fields to write, in this order; empty: all fields. No effect with message" schema:"format=runnel-field"`

	// msg is the expression of message; nil for a fixed text or without message.
	msg *transform.Expression
}

// Init checks the fields to write (or those message reads) against the incoming schema
// and passes it on.
func (t *logRecords) Init(ic *transform.InitContext) (record.Schema, error) {
	if t.Message != "" {
		if len(t.Fields) > 0 {
			ic.Warn("fields", "fields has no effect when message is set; the message is written instead of the record")
		}
		if t.msg != nil {
			for _, f := range t.msg.Fields() {
				ic.Use(f, "message")
			}
		}
		return ic.In, nil
	}
	for i, f := range t.Fields {
		ic.Use(f, fmt.Sprintf("fields[%d]", i))
	}
	return ic.In, nil
}

func newLog(with map[string]any) (transform.Transform, error) {
	t := &logRecords{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if t.Every < 0 {
		return nil, fmt.Errorf("every must be at least 1")
	}
	if _, err := level(t.Level); err != nil {
		return nil, err
	}
	// Block scalars (message: |) end with a line break; it would show as an empty log line.
	t.Message = strings.TrimRight(t.Message, "\r\n")
	if expr.Contains(t.Message) {
		e, err := transform.CompileExpression(t.Message)
		if err != nil {
			return nil, fmt.Errorf("message: %w", err)
		}
		t.msg = e
	}
	return t, nil
}

func level(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("invalid level %q (expected debug, info, warn or error)", s)
}

func (t *logRecords) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	lvl, _ := level(t.Level)
	every := max(t.Every, 1)
	var n int64
	for b := range in {
		for _, r := range b {
			n++
			if n%every == 0 {
				passed, err := t.write(ctx, out, lvl, n, r)
				if err != nil {
					return err
				}
				if !passed {
					continue
				}
			}
			if err := out.Emit(r); err != nil {
				return err
			}
		}
	}
	return nil
}

// write writes record n to the log: the message or the selected fields. A record whose
// message fails goes to the error link (passed false), or the error stops the pipeline.
func (t *logRecords) write(ctx context.Context, out *transform.Output, lvl slog.Level, n int64, r record.Record) (passed bool, err error) {
	switch {
	case t.Message == "":
		out.Logf(lvl, "#%d %s", n, Format(t.selected(r)))
	case t.msg == nil:
		out.Logf(lvl, "%s", t.Message)
	default:
		v, err := t.msg.Value(ctx, out, r)
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, out.Fail(r, "", fmt.Errorf("record %d: message: %w", n, err))
		}
		out.Logf(lvl, "%s", expr.Format(v))
	}
	return true, nil
}

// selected returns the configured fields of a record; missing ones are left out.
func (t *logRecords) selected(r record.Record) record.Record {
	if len(t.Fields) == 0 {
		return r
	}
	out := record.Make(len(t.Fields))
	for _, name := range t.Fields {
		if v, ok := r.Get(name); ok {
			out.Set(name, v)
		}
	}
	return out
}

// Format writes a record in one line: name: value, …; texts in quotes, dates in
// ISO 8601, decimals exactly, binary values as their length.
func Format(r record.Record) string {
	var b strings.Builder
	b.WriteString("{")
	for i, f := range r.Fields() {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(f.Name)
		b.WriteString(": ")
		b.WriteString(formatValue(f.Value))
	}
	b.WriteString("}")
	return b.String()
}

func formatValue(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(v)
	case decimal.Decimal:
		return v.String()
	case record.Date:
		return v.String()
	case []byte:
		return fmt.Sprintf("<%d bytes>", len(v))
	}
	return expr.Format(v)
}
