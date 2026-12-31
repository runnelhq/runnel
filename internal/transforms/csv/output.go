package csv

import (
	"bytes"
	"cmp"
	"context"
	stdcsv "encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/atomicfile"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/textenc"
	"github.com/runnelhq/runnel/internal/transform"
)

// csv.output writes records to a CSV file and passes them on.
var outputDefinition = transform.Definition{
	Type:         "csv.output",
	RecordErrors: true,
	Category:     transform.CategoryOutput,
	Reach:        action.Outside,
	Label:        "CSV Output",
	Description:  "Writes records to a CSV file and passes them on",
	Example:      "path: out/orders.csv\nfields:\n  - { name: Datum, format: dd.MM.yyyy }\n  - { name: Betrag, format: \"#.##0,00\" }\n",
	Config:       output{},
	New:          newOutput,
	Reference: action.Reference{
		Records: "Passes every written record on unchanged to all data links.",
		Errors:  "A record with a value that cannot be written in its format or encoding goes to the error link and is not written; without one, the pipeline stops. With ifExists: fail, an existing file stops the pipeline before anything is written. Except with ifExists: append, the file is written to a temporary file first and replaces an existing one only once all records are written, so a failure leaves the old file.",
	},
}

type output struct {
	Path      string     `json:"path" doc:"CSV file to write, relative to the project folder or absolute; missing folders are created; may contain expressions in {{ … }}, evaluated once per run, e.g. out/{{ transform.id }}.csv" schema:"required,example=C:\\out\\orders.csv,expressions"`
	Delimiter string     `json:"delimiter" doc:"Character between the values, e.g. ; or \\t for tab; empty: comma" schema:"example=;"`
	Header    *bool      `json:"header" doc:"Whether the first row holds the names of the columns" schema:"default=true"`
	Encoding  string     `json:"encoding" doc:"Encoding of the file; utf-8-bom lets Excel recognize umlauts, utf-16 is little endian with byte order mark" schema:"enum=utf-8-bom|utf-8|windows-1252|utf-16,default=utf-8-bom"`
	IfExists  string     `json:"ifExists" doc:"If the file exists: replace it once all records are written, append to it, or fail" schema:"enum=replace|append|fail,default=replace"`
	Fields    []outField `json:"fields" doc:"Columns to write, in this order, with a format; empty: all fields of the records"`

	path   *transform.RunText // path with its expressions, evaluated when the run starts (S79)
	codecs []codec
	cols   []string // columns known before the run (fields or a closed schema)
	heads  []string // names in the header, with fields (as or name)

	breakLine bool // whether the file to append to ends within a line
}

// outField is a column of csv.output.
type outField struct {
	Name   string `json:"name" doc:"Name of the field to write" schema:"required,format=runnel-field,example=amount"`
	As     string `json:"as" doc:"Name of the column in the header; empty: the name of the field" schema:"example=Betrag"`
	Format string `json:"format" doc:"Number pattern like #.##0,00 or date pattern like dd.MM.yyyy; empty: 1234.5 and ISO dates" schema:"example=dd.MM.yyyy"`
}

func newOutput(with map[string]any) (transform.Transform, error) {
	t := &output{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	path, err := transform.CompileRunText("path", t.Path)
	if err != nil {
		return nil, err
	}
	t.path = path
	seen, heads := map[string]bool{}, map[string]bool{}
	for _, f := range t.Fields {
		if f.Name == "" {
			return nil, errors.New("fields: every field needs a name")
		}
		if seen[f.Name] {
			return nil, fmt.Errorf("fields: the field %q is listed twice", f.Name)
		}
		seen[f.Name] = true
		c, err := outputCodec(f)
		if err != nil {
			return nil, err
		}
		t.codecs = append(t.codecs, c)
		t.cols = append(t.cols, f.Name)
		head := cmp.Or(f.As, f.Name)
		if heads[head] {
			return nil, fmt.Errorf("fields: field %q: the column %q is written twice; choose another as", f.Name, head)
		}
		heads[head] = true
		t.heads = append(t.heads, head)
	}
	if !hasVar(t.Delimiter) {
		if _, err := delimiter(t.Delimiter); err != nil {
			return nil, err
		}
	}
	if !hasVar(t.Encoding) {
		if _, _, err := encoder(io.Discard, t.Encoding, false); err != nil {
			return nil, err
		}
	}
	if !hasVar(t.IfExists) {
		if err := checkIfExists(t.IfExists); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// outputCodec writes the values of a column with a number or date pattern.
func outputCodec(f outField) (codec, error) {
	c, err := format.ForText(f.Format)
	if err != nil {
		return c, fmt.Errorf("field %q: %w", f.Name, err)
	}
	return c, nil
}

func checkIfExists(s string) error {
	switch s {
	case "", "replace", "append", "fail":
		return nil
	}
	return fmt.Errorf("invalid ifExists %q (expected replace, append or fail)", s)
}

// Init checks the fields to write against the incoming schema. Without fields: the
// columns are the fields of a closed schema, or else those of the first record.
func (t *output) Init(ic *transform.InitContext) (record.Schema, error) {
	for i, f := range t.Fields {
		ic.Use(f.Name, fmt.Sprintf("fields[%d].name", i))
	}
	if len(t.Fields) == 0 && !ic.In.Open {
		t.cols = ic.In.Names()
	}
	return ic.In, nil
}

func (t *output) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	comma, err := delimiter(t.Delimiter)
	if err != nil {
		return err
	}
	if err := checkIfExists(t.IfExists); err != nil {
		return err
	}
	// From here on, Path is the path of this run (S79); messages name it.
	if t.Path, err = t.path.Eval(ctx, out.Values()); err != nil {
		return err
	}
	file := paths.Resolve(ctx, t.Path)
	appending, err := t.prepare(file)
	if err != nil {
		return err
	}
	var n int64
	if appending {
		n, err = t.appendTo(ctx, file, comma, in, out)
	} else {
		n, err = t.replace(ctx, file, comma, in, out)
	}
	if err != nil {
		return err
	}
	out.Logf(levelInfo, "wrote %d %s to %s", n, transform.Plural(n, "row"), t.Path)
	return nil
}

// appendTo writes the records at the end of file.
func (t *output) appendTo(ctx context.Context, file string, comma rune, in <-chan transform.Batch, out *transform.Output) (int64, error) {
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return 0, fmt.Errorf("cannot write %q: %w", t.Path, plain(err))
	}
	n, err := t.write(ctx, f, true, comma, in, out)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("cannot write %q: %w", t.Path, plain(cerr))
	}
	return n, err
}

// replace writes file as a whole: it is complete, or it is not written at all.
func (t *output) replace(ctx context.Context, file string, comma rune, in <-chan transform.Batch, out *transform.Output) (int64, error) {
	if err := transform.MakeFolder(file); err != nil {
		return 0, fmt.Errorf("cannot write %q: %w", t.Path, plain(err))
	}
	f, err := atomicfile.Create(file)
	if err != nil {
		return 0, fmt.Errorf("cannot write %q: %w", t.Path, plain(err))
	}
	defer f.Discard()
	n, err := t.write(ctx, f, false, comma, in, out)
	if err != nil {
		return n, err
	}
	if err := f.Commit(); err != nil {
		return n, fmt.Errorf("cannot write %q: %w", t.Path, plainLink(err))
	}
	return n, nil
}

// write writes the header and the records to f and passes the records on.
func (t *output) write(ctx context.Context, f io.Writer, appending bool, comma rune, in <-chan transform.Batch, out *transform.Output) (int64, error) {
	w, check, err := encoder(f, t.Encoding, !appending)
	if err != nil {
		return 0, err
	}
	s := t.newRowWriter(w, comma, check, appending, out)
	s.breakLine = t.breakLine
	for b := range in {
		for _, r := range b {
			if err := s.add(r); err != nil {
				return s.n, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return s.n, err
	}
	return s.n, s.finish(w, f)
}

// rowWriter writes the rows of one run.
type rowWriter struct {
	t         *output
	out       *transform.Output
	w         io.Writer // the encoder below cw
	cw        *stdcsv.Writer
	breakLine bool               // whether the file to append to ends within a line
	check     func(string) error // checks a value against the encoding; nil: any value
	codecs    map[string]codec   // by field
	cols      []string
	colCodecs []codec // by column, looked up once, not per field and record
	header    bool    // whether the header is still to be written
	unwritten transform.Unwritten
	row       []string
	n, seen   int64 // records written, records received
}

func (t *output) newRowWriter(w io.Writer, comma rune, check func(string) error, appending bool, out *transform.Output) *rowWriter {
	cw := stdcsv.NewWriter(w)
	cw.Comma = comma
	cw.UseCRLF = true // what Windows programs expect
	codecs := map[string]codec{}
	for i, f := range t.Fields {
		codecs[f.Name] = t.codecs[i]
	}
	return &rowWriter{t: t, out: out, w: w, cw: cw, check: check, codecs: codecs, cols: t.cols,
		header: (t.Header == nil || *t.Header) && !appending, unwritten: transform.Unwritten{}}
}

// add writes a record and passes it on, or sends it to an error link.
func (s *rowWriter) add(r record.Record) error {
	if s.cols == nil {
		s.cols = r.Names() // open schema without fields: the first record decides
	}
	if s.colCodecs == nil {
		s.colCodecs = make([]codec, len(s.cols))
		for i, c := range s.cols {
			s.colCodecs[i] = s.codecs[c]
		}
	}
	if err := s.writeHeader(); err != nil {
		return err
	}
	s.seen++
	if field, err := s.format(r); err != nil {
		// Not written: to an error link, or the pipeline stops.
		return s.out.Fail(r, field, err)
	}
	if len(s.t.Fields) == 0 {
		s.unwritten.Warn(s.out, r, s.cols)
	}
	if err := s.write(s.row); err != nil {
		return fmt.Errorf("cannot write %q: %w", s.t.Path, plain(err))
	}
	s.n++
	return s.out.Emit(r)
}

// write writes a row, below a last line without a line break.
func (s *rowWriter) write(row []string) error {
	if s.breakLine {
		s.breakLine = false
		if _, err := io.WriteString(s.w, "\r\n"); err != nil {
			return err
		}
	}
	return textenc.WriteCSVRow(s.w, s.cw, row)
}

// format puts the values of r into s.row; on error it returns the field that cannot be written.
func (s *rowWriter) format(r record.Record) (string, error) {
	s.row = s.row[:0]
	for i, c := range s.cols {
		// Records usually have the columns in this order: GetAt looks there first.
		v, _ := r.GetAt(i, c)
		str, err := s.colCodecs[i].Format(v)
		if err == nil && s.check != nil {
			err = s.check(str)
		}
		if err != nil {
			return c, fmt.Errorf("%s: record %d, field %q: %w", s.t.Path, s.seen, c, err)
		}
		s.row = append(s.row, str)
	}
	return "", nil
}

// writeHeader writes the header once, if there is one.
func (s *rowWriter) writeHeader() error {
	if !s.header {
		return nil
	}
	s.header = false
	heads := s.cols
	if s.t.heads != nil {
		heads = s.t.heads
	}
	if err := s.t.writeRow(s.w, s.cw, heads, s.check); err != nil {
		return fmt.Errorf("%s: header: %w", s.t.Path, err)
	}
	return nil
}

// finish writes the header of a file without records, if the columns are known, and
// flushes the rows and the encoder w (not the file f).
func (s *rowWriter) finish(w, f io.Writer) error {
	if s.cols != nil {
		if err := s.writeHeader(); err != nil {
			return err
		}
	}
	s.cw.Flush()
	if err := s.cw.Error(); err != nil {
		return fmt.Errorf("cannot write %q: %w", s.t.Path, plain(err))
	}
	if c, ok := w.(io.Closer); ok && w != f { // the encoder, not the file
		if err := c.Close(); err != nil {
			return fmt.Errorf("cannot write %q: %w", s.t.Path, plain(err))
		}
	}
	return nil
}

func (t *output) writeRow(w io.Writer, cw *stdcsv.Writer, row []string, check func(string) error) error {
	if check != nil {
		for _, s := range row {
			if err := check(s); err != nil {
				return err
			}
		}
	}
	return textenc.WriteCSVRow(w, cw, row)
}

// withinLine reports whether a file ends without a line break, as other programs may
// write it: a row appended there would become part of the last line.
func withinLine(file, encoding string) (bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	end := make([]byte, min(info.Size(), 3))
	if _, err := f.ReadAt(end, info.Size()-int64(len(end))); err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	if encoding == encUTF16 {
		return !bytes.HasSuffix(end, []byte{'\n', 0}) && !bytes.HasSuffix(end, []byte{'\r', 0}) && !bytes.Equal(end, []byte{0xFF, 0xFE}), nil
	}
	return !bytes.HasSuffix(end, []byte{'\n'}) && !bytes.HasSuffix(end, []byte{'\r'}) && !bytes.Equal(end, []byte{0xEF, 0xBB, 0xBF}), nil
}

// prepare checks file (t.Path resolved, ADR 0020) before it is written; appending: the
// records follow the content it has.
func (t *output) prepare(file string) (appending bool, err error) {
	if t.Path == "" {
		return false, errors.New("path: no file given")
	}
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("cannot write %q: %w", t.Path, plain(err))
	case info.IsDir():
		return false, fmt.Errorf("cannot write %q: it is a folder", t.Path)
	case t.IfExists == "fail":
		return false, fmt.Errorf("%q already exists (ifExists: fail)", t.Path)
	case t.IfExists != "append" || info.Size() == 0:
		return false, nil
	}
	if t.breakLine, err = withinLine(file, t.Encoding); err != nil {
		return false, fmt.Errorf("cannot write %q: %w", t.Path, plain(err))
	}
	return true, nil
}
