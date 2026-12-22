package testrun

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/textenc"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// Updated names an expectation that Update wrote: the transform and the file, a data
// file relative to the project folder or the test file.
type Updated struct {
	Transform string `json:"transform,omitempty"`
	// Output is the output of a workflow, in place of Transform.
	Output string `json:"output,omitempty"`
	File   string `json:"file"`
}

// Change is the new content of a file that Update writes.
type Change struct {
	// File is the path relative to the project folder, with slashes.
	File    string
	Content []byte
	// Updated are the expectations the new content holds.
	Updated []Updated
}

// Update writes the records that the transforms with differences passed on as their new
// expectation (runnel test --update, ADR 0033, section 5): into the file under file (CSV
// or JSON, as before) or into records of the test file, whose other lines stay. Values
// of secrets stay masked. A test that did not get to the comparison writes nothing;
// files are only written inside the project folder. testFile is the path of the test
// file as given to the command.
func Update(t *model.Test, res Result, projectDir, testFile string) ([]Updated, error) {
	changes, err := Changes(t, res, projectDir, testFile)
	var out []Updated
	for _, c := range changes {
		if werr := writeProjectFile(projectDir, c.File, c.Content); werr != nil {
			if len(c.Updated) == 1 && c.Updated[0].Transform != "" && c.File == c.Updated[0].File {
				werr = fmt.Errorf("expect of %q: %w", c.Updated[0].Transform, werr)
			}
			return out, werr
		}
		out = append(out, c.Updated...)
	}
	return out, err
}

// Changes returns the files Update writes with their new content, without writing them
// (for the editor, E46b). On an error, the changes before it are returned with it.
func Changes(t *model.Test, res Result, projectDir, testFile string) ([]Change, error) {
	if !res.Compared() {
		return nil, errors.New("the test did not get to the comparison; nothing was updated")
	}
	if res.workflow {
		c, err := outputChanges(res, projectDir, testFile)
		if c == nil {
			return nil, err
		}
		return []Change{*c}, err
	}
	var out []Change
	var yamlIDs []string
	for _, id := range res.changed {
		exp := t.ExpectRecords[id]
		if exp.File == "" {
			yamlIDs = append(yamlIDs, id)
			continue
		}
		raw, err := fileData(exp.File, res.maskedRecords(id), existing(projectDir, exp.File))
		if err != nil {
			return out, fmt.Errorf("expect of %q: %w", id, err)
		}
		out = append(out, Change{File: exp.File, Content: raw, Updated: []Updated{{Transform: id, File: exp.File}}})
	}
	if len(yamlIDs) == 0 {
		return out, nil
	}
	rel, src, err := testSource(projectDir, testFile)
	if err != nil {
		return out, err
	}
	c := Change{File: rel}
	for _, id := range yamlIDs {
		recs, err := yamlRecords(res.maskedRecords(id))
		if err == nil {
			src, err = yamledit.SetTestRecords(testFile, src, id, recs)
		}
		if err != nil {
			return out, fmt.Errorf("expect of %q: %w", id, err)
		}
		c.Updated = append(c.Updated, Updated{Transform: id, File: filepath.ToSlash(testFile)})
	}
	c.Content = src
	return append(out, c), nil
}

// testSource returns the path of the test file relative to the project folder and its
// content.
func testSource(projectDir, testFile string) (string, []byte, error) {
	rel, err := projectPath(projectDir, testFile)
	if err != nil {
		return "", nil, err
	}
	src, err := readProjectFile(projectDir, rel)
	return rel, src, err
}

// outputChanges sets the outputs of a workflow run with differences as fixed values
// under expect.outputs of the test file; conditions, status, ran and skipped stay. nil:
// nothing to write.
func outputChanges(res Result, projectDir, testFile string) (*Change, error) {
	if len(res.changed) == 0 || res.notUpdated != "" {
		return nil, nil
	}
	rel, src, err := testSource(projectDir, testFile)
	if err != nil {
		return nil, err
	}
	kvs := make([]yamledit.KeyValue, len(res.changed))
	for i, name := range res.changed {
		v, err := plain(res.outputs[name])
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", name, err)
		}
		kvs[i] = yamledit.KeyValue{Key: name, Value: v}
	}
	if src, err = yamledit.SetTestOutputs(testFile, src, kvs); err != nil {
		return nil, err
	}
	c := &Change{File: rel, Content: src, Updated: make([]Updated, len(res.changed))}
	for i, name := range res.changed {
		c.Updated[i] = Updated{Output: name, File: filepath.ToSlash(testFile)}
	}
	return c, nil
}

// maskedRecords returns the records caught at a transform with the values of secrets
// masked.
func (r Result) maskedRecords(id string) []record.Record {
	in := r.caught.get(id)
	out := make([]record.Record, len(in))
	for i, rec := range in {
		m := record.Make(rec.Len())
		for _, f := range rec.Fields() {
			m.Set(f.Name, r.mask.Value(f.Value))
		}
		out[i] = m
	}
	return out
}

// projectPath returns the path of a file relative to the project folder; it must be
// inside it.
func projectPath(projectDir, file string) (string, error) {
	absDir, err := filepath.Abs(projectDir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absDir, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%s is not in the project folder", file)
	}
	return filepath.ToSlash(rel), nil
}

// existing returns the content of a file of the project, or nil.
func existing(projectDir, rel string) []byte {
	raw, err := readProjectFile(projectDir, rel)
	if err != nil {
		return nil
	}
	return raw
}

// fileData writes records as CSV or JSON, by the extension of the file; the byte order
// mark and the line endings of the old content stay.
func fileData(file string, recs []record.Record, old []byte) ([]byte, error) {
	var (
		raw []byte
		err error
	)
	crlf := bytes.Contains(old, []byte("\r\n"))
	if strings.EqualFold(filepath.Ext(file), ".csv") {
		raw, err = csvData(recs, crlf)
	} else {
		raw, err = jsonData(recs, crlf)
	}
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(old, bom) {
		raw = append(bytes.Clone(bom), raw...)
	}
	return raw, nil
}

// csvData writes records as CSV with a header line of all fields in the order they
// appear; a value is written as text like csv.output writes it, null as an empty cell.
func csvData(recs []record.Record, crlf bool) ([]byte, error) {
	var header []string
	seen := map[string]bool{}
	for _, r := range recs {
		for _, f := range r.Fields() {
			if !seen[f.Name] {
				seen[f.Name] = true
				header = append(header, f.Name)
			}
		}
	}
	var buf bytes.Buffer
	if len(header) == 0 {
		return buf.Bytes(), nil
	}
	w := csv.NewWriter(&buf)
	w.UseCRLF = crlf
	_ = textenc.WriteCSVRow(&buf, w, header)
	row := make([]string, len(header))
	for i, r := range recs {
		for j, name := range header {
			v, _ := r.Get(name)
			s, err := text(v)
			if err != nil {
				return nil, fmt.Errorf("record %d, field %s: %w", i+1, name, err)
			}
			row[j] = s
		}
		_ = textenc.WriteCSVRow(&buf, w, row)
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// text writes a value as text: binary data as their bytes, lists and objects as JSON
// with numbers as numbers.
func text(v any) (string, error) {
	switch v := v.(type) {
	case []byte:
		return string(v), nil
	case map[string]any, []any:
		p, err := plain(v)
		if err != nil {
			return "", err
		}
		var buf bytes.Buffer
		err = encodeJSON(&buf, p)
		return buf.String(), err
	}
	return format.Codec{}.Format(v)
}

// jsonData writes records as a JSON list with one object per line, its fields in the
// order of the record.
func jsonData(recs []record.Record, crlf bool) ([]byte, error) {
	eol := "\n"
	if crlf {
		eol = "\r\n"
	}
	if len(recs) == 0 {
		return []byte("[]" + eol), nil
	}
	var buf bytes.Buffer
	buf.WriteString("[" + eol)
	for i, r := range recs {
		buf.WriteString("  {")
		for j, f := range r.Fields() {
			if j > 0 {
				buf.WriteString(", ")
			}
			v, err := plain(f.Value)
			if err == nil {
				err = encodeJSON(&buf, f.Name)
				buf.WriteString(": ")
			}
			if err == nil {
				err = encodeJSON(&buf, v)
			}
			if err != nil {
				return nil, fmt.Errorf("record %d, field %s: %w", i+1, f.Name, err)
			}
		}
		buf.WriteString("}")
		if i < len(recs)-1 {
			buf.WriteString(",")
		}
		buf.WriteString(eol)
	}
	buf.WriteString("]" + eol)
	return buf.Bytes(), nil
}

func encodeJSON(buf *bytes.Buffer, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	buf.Write(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	return nil
}

// yamlRecords turns records into the fields yamledit writes.
func yamlRecords(recs []record.Record) ([][]yamledit.KeyValue, error) {
	out := make([][]yamledit.KeyValue, len(recs))
	for i, r := range recs {
		kvs := make([]yamledit.KeyValue, 0, r.Len())
		for _, f := range r.Fields() {
			v, err := plain(f.Value)
			if err != nil {
				return nil, fmt.Errorf("record %d, field %s: %w", i+1, f.Name, err)
			}
			kvs = append(kvs, yamledit.KeyValue{Key: f.Name, Value: v})
		}
		out[i] = kvs
	}
	return out, nil
}

// plain turns a value of a record into one of JSON and YAML: numbers as json.Number
// (decimals that a float64 does not hold exactly as text, so that they read back the
// same), dates and times as text in ISO 8601, binary data as text.
func plain(v any) (any, error) {
	switch v := v.(type) {
	case nil, bool, string:
		return v, nil
	case int64:
		return json.Number(fmt.Sprint(v)), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Sprint(v), nil
		}
		return json.Number(fmt.Sprint(v)), nil
	case decimal.Decimal:
		if f, _ := v.Float64(); decimal.NewFromFloat(f).Equal(v) {
			return json.Number(v.String()), nil
		}
		return v.String(), nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			p, err := plain(e)
			if err != nil {
				return nil, err
			}
			out[k] = p
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			p, err := plain(e)
			if err != nil {
				return nil, err
			}
			out[i] = p
		}
		return out, nil
	}
	return text(v)
}

// writeProjectFile replaces a file of the project folder: first a temporary file next to
// it, then renamed; the path must stay inside the folder, also through links (os.Root).
func writeProjectFile(projectDir, rel string, raw []byte) error {
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := filepath.FromSlash(rel)
	tmp := name + ".runnel-update"
	err = root.WriteFile(tmp, raw, 0o644)
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
		if pe, ok := errors.AsType[*os.PathError](err); ok {
			err = pe.Err // without the absolute path
		} else if le, ok := errors.AsType[*os.LinkError](err); ok {
			err = le.Err
		}
		return fmt.Errorf("%s: %w", rel, err)
	}
	return nil
}
