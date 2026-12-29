package json

import (
	"bufio"
	"context"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/jsonrecord"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/textenc"
	"github.com/runnelhq/runnel/internal/transform"
)

// json.input reads the records of a JSON or NDJSON file: the entries of an array (also
// one inside the document, records:), single objects, or one object per line.
var inputDefinition = transform.Definition{
	Type:         "json.input",
	RecordErrors: true,
	Category:     transform.CategoryInput,
	Reach:        action.Outside,
	FileSource:   true,
	Label:        "JSON Input",
	Description:  "Reads the objects of a JSON or NDJSON file as records",
	Example:      "path: data/orders.json\nrecords: data.items\nfields:\n  - { name: id, type: int }\n  - { name: city, from: address.city }\n",
	Config:       input{},
	New:          newInput,
	DetectFields: detectFields,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "<fields[].name>", Type: "any", Description: "The value at from with the type of the field; without fields, every key with its value (whole numbers int, others decimal, objects and lists json)"}},
		Records: "Creates one record per object and passes it to all data links; it has no incoming links.",
		Errors:  "A broken line of NDJSON goes to the error link with its text in the field line, a value that does not fit its type with the record; without one, the pipeline stops. Broken JSON, a missing records path and a key that appears twice in an object stop the pipeline.",
		Limits:  []string{"The file is read as a stream; a line of NDJSON may be at most 64 MiB."},
	},
}

type input struct {
	Path     string             `json:"path" doc:"JSON or NDJSON file to read, relative to the project folder or absolute" schema:"required,example=data/orders.json"`
	Format   string             `json:"format" doc:"json: arrays and objects, also several one after another; ndjson: one object per line, a broken line goes to the error link; auto: ndjson for .ndjson and .jsonl, else json" schema:"enum=auto|json|ndjson,default=auto"`
	Records  string             `json:"records" doc:"Path to the array of records inside the document, with dots, e.g. data.items; empty: the document itself (json only)" schema:"example=data.items"`
	Encoding string             `json:"encoding" doc:"Encoding of the file; auto recognizes UTF-8 and UTF-16 by their byte order mark and reads UTF-8 otherwise" schema:"enum=auto|utf-8|windows-1252|utf-16,default=auto"`
	Fields   []jsonrecord.Field `json:"fields" doc:"Fields to read, with path and type; empty: all keys of the objects as they are"`

	fields jsonrecord.Fields
}

func newInput(with map[string]any) (transform.Transform, error) {
	t := &input{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	switch t.Format {
	case "", formatAuto, formatJSON, formatNDJSON:
	default:
		return nil, fmt.Errorf("invalid format %q (expected auto, json or ndjson)", t.Format)
	}
	if t.Format == formatNDJSON && t.Records != "" {
		return nil, errors.New("records: only for json; in ndjson every line is a record")
	}
	var err error
	if t.fields, err = jsonrecord.NewFields(t.Fields); err != nil {
		return nil, err
	}
	return t, nil
}

// Init reports the schema: with fields closed, with their types (as in the file when
// no type is given); without them open, as the keys are only known when reading.
func (t *input) Init(*transform.InitContext) (record.Schema, error) {
	return t.fields.Schema(), nil
}

// mode returns the format to read: ndjson for .ndjson and .jsonl with auto.
func (t *input) mode() string {
	if t.Format == "" || t.Format == formatAuto {
		switch strings.ToLower(filepath.Ext(t.Path)) {
		case ".ndjson", ".jsonl":
			return formatNDJSON
		}
		return formatJSON
	}
	return t.Format
}

// item is a record read, or a line that could not be read (ndjson).
type item struct {
	r    record.Record
	line int // ndjson: line of the record
	err  error
}

// read reads the records of the file and calls each for every one; each returning
// false ends reading.
func (t *input) read(ctx context.Context, each func(item) (bool, error)) error {
	file := paths.Resolve(ctx, t.Path)
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("cannot read %q: %w", t.Path, plain(err))
	}
	defer func() { _ = f.Close() }()
	text, err := textenc.Decoder(f, t.Encoding)
	if err != nil {
		return err
	}
	if t.mode() == formatNDJSON {
		return t.readLines(text, each)
	}
	dec := stdjson.NewDecoder(text)
	dec.UseNumber()
	err = t.readValues(dec, each)
	if err == nil || errors.Is(err, errStop) {
		return nil
	}
	if errors.Is(err, textenc.ErrNotUTF8) {
		return fmt.Errorf("%s: %w", t.Path, err)
	}
	if stop, ok := errors.AsType[jsonrecord.StopError](err); ok {
		return stop.Err
	}
	return fmt.Errorf("%s: %s", t.where(file, dec.InputOffset(), err), jsonrecord.SyntaxMessage(err, "file"))
}

// open opens the text of the file in its encoding; for where.
func (t *input) open(file string) (io.Reader, func(), error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	text, err := textenc.Decoder(f, t.Encoding)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return text, func() { _ = f.Close() }, nil
}

var errStop = errors.New("stop")

// readValues reads one value after another: an array gives its entries, an object one
// record; records: first leads to the array inside the document.
func (t *input) readValues(dec *stdjson.Decoder, each func(item) (bool, error)) error {
	call := func(r record.Record) error {
		more, err := each(item{r: r})
		if err != nil {
			return jsonrecord.StopError{Err: err}
		}
		if !more {
			return errStop
		}
		return nil
	}
	for first := true; ; first = false {
		if first && t.Records != "" {
			if err := seek(dec, t.Records); err != nil {
				return err
			}
		}
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil // also an empty file: no records
		}
		if err != nil {
			return err
		}
		if err := jsonrecord.ReadValue(dec, tok, call); err != nil {
			return err
		}
		if t.Records != "" {
			return nil // the rest of the document is not read
		}
	}
}

// seek moves dec to the value at a path of keys (data.items) in the first document.
func seek(dec *stdjson.Decoder, path string) error {
	for key := range strings.SplitSeq(path, ".") {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(stdjson.Delim); !ok || d != '{' {
			return jsonrecord.StopError{Err: fmt.Errorf("records: %q is not inside an object", key)}
		}
		found := false
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return err
			}
			if k == key {
				found = true
				break
			}
			if err := jsonrecord.Skip(dec); err != nil {
				return err
			}
		}
		if !found {
			return jsonrecord.StopError{Err: fmt.Errorf("records: the document has no key %q on the path %q", key, path)}
		}
	}
	return nil
}

// readLines reads ndjson: one value per line; empty lines are skipped.
func (t *input) readLines(text io.Reader, each func(item) (bool, error)) error {
	sc := bufio.NewScanner(text)
	sc.Buffer(make([]byte, 64*1024), maxLine)
	for line := 1; sc.Scan(); line++ {
		s := strings.TrimSpace(sc.Text())
		if s == "" {
			continue
		}
		dec := stdjson.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		r, err := jsonrecord.ReadObject(dec)
		if err == nil && dec.More() {
			err = errors.New("more than one value in the line")
		}
		it := item{r: r, line: line}
		if err != nil {
			it = item{r: record.New(record.Field{Name: "line", Value: s}), line: line,
				err: fmt.Errorf("%s:%d: %s", t.Path, line, jsonrecord.SyntaxMessage(err, "file"))}
		}
		more, err := each(it)
		if err != nil || !more {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return fmt.Errorf("%s: a line is longer than %d MiB", t.Path, maxLine>>20)
		}
		return fmt.Errorf("%s: %w", t.Path, plain(err))
	}
	return nil
}

// maxLine limits a line of ndjson.
const maxLine = 64 << 20

// where names the place of an error that stopped the decoder at offset of the text:
// line and column in characters. At the end of the file it is the end; for an error
// inside a text or number it is the place inside (see inside).
func (t *input) where(file string, offset int64, cause error) string {
	if errors.Is(cause, io.EOF) || errors.Is(cause, io.ErrUnexpectedEOF) {
		offset = math.MaxInt64
	} else if se, ok := errors.AsType[*stdjson.SyntaxError](cause); ok {
		offset = t.inside(file, offset, se)
	}
	text, done, err := t.open(file)
	if err != nil {
		return t.Path
	}
	defer done()
	line, col := position(text, offset)
	return fmt.Sprintf("%s:%d:%d", t.Path, line, col)
}

// inside returns the place of a syntax error inside a single text or number. The
// decoder reads those with Decode, which leaves its offset at the start of the value
// and counts the offset of the error from where it started reading; a new decoder
// reading the value from its start finds the same error with its offset in the value.
// An error between the tokens (also before a value that is fine) stays at offset.
func (t *input) inside(file string, offset int64, se *stdjson.SyntaxError) int64 {
	text, done, err := t.open(file)
	if err != nil {
		return offset
	}
	defer done()
	if _, err := io.CopyN(io.Discard, text, offset); err != nil {
		return offset
	}
	dec := stdjson.NewDecoder(text)
	_, err = dec.Token()
	again, ok := errors.AsType[*stdjson.SyntaxError](err)
	if !ok || again.Error() != se.Error() || again.Offset <= dec.InputOffset() {
		return offset // not an error inside the value: the decoder points at it already
	}
	return offset + again.Offset - 1 // Offset counts the faulty byte
}

func (t *input) Process(ctx context.Context, _ <-chan transform.Batch, out *transform.Output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var count transform.ReadCount
	err := t.read(ctx, func(it item) (bool, error) {
		n := count.Next()
		if it.err != nil {
			return true, count.Fail(out, it.r, "", it.err)
		}
		r, badField, err := t.fields.Select(it.r)
		if err != nil {
			at := t.Path
			if it.line > 0 {
				at = fmt.Sprintf("%s:%d", t.Path, it.line)
			}
			return true, count.Fail(out, it.r, badField, fmt.Errorf("%s: record %d, field %q: %w", at, n, badField, err))
		}
		return true, out.Emit(r)
	})
	if err != nil {
		return err
	}
	count.Log(out, "record", t.Path)
	return nil
}

// position returns line and column (both from 1, the column in characters) of a byte
// offset in a text, read as a stream.
func position(text io.Reader, offset int64) (line, col int) {
	br := bufio.NewReader(text)
	line, col = 1, 1
	for range offset {
		b, err := br.ReadByte()
		if err != nil {
			break
		}
		switch {
		case b == '\n':
			line, col = line+1, 1
		case b&0xC0 != 0x80: // not a continuation byte of UTF-8: a new character
			col++
		}
	}
	return line, col
}
