package testrun

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
)

// Limits of test data (ADR 0033, section 6).
const (
	// MaxDataSize is the largest file of test data.
	MaxDataSize = 64 << 20
	// MaxRecords is the largest number of records in one entry of inputs or expect, and
	// of the records caught at one transform.
	MaxRecords = 100_000
)

// bom is the byte order mark of UTF-8, removed at the start of files.
var bom = []byte("\xef\xbb\xbf")

// errTooMany is returned when test data hold more than MaxRecords records.
var errTooMany = fmt.Errorf("more than %d records", MaxRecords)

// data is test data: the records in their order, the fields of each in the order of
// the file. Values of CSV files are texts; an empty cell is null.
type data struct {
	records []record.Record
	// fromCSV is set for data of a CSV file: their values are texts.
	fromCSV bool
}

// loadData reads the records of an entry of inputs or expect: from its file in the
// project folder, or from records in the test file.
func loadData(projectDir string, d model.TestData) (data, error) {
	if d.File == "" {
		return fromValues(d.Records)
	}
	raw, err := readProjectFile(projectDir, d.File)
	if err != nil {
		return data{}, err
	}
	var out data
	switch strings.ToLower(filepath.Ext(d.File)) {
	case ".csv":
		out, err = readCSV(raw)
	default: // .json, checked with the test file
		out, err = readJSON(raw)
	}
	if err != nil {
		return data{}, fmt.Errorf("%s: %w", d.File, err)
	}
	return out, nil
}

// readProjectFile reads a file of the project folder; the path must stay inside it,
// also through links (os.Root), and the file must not be larger than MaxDataSize.
func readProjectFile(projectDir, rel string) ([]byte, error) {
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		if pe, ok := errors.AsType[*os.PathError](err); ok {
			err = pe.Err // without the absolute path
		}
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, MaxDataSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	if len(raw) > MaxDataSize {
		return nil, fmt.Errorf("%s: the file is larger than %d MiB", rel, MaxDataSize>>20)
	}
	return raw, nil
}

// readCSV reads CSV in UTF-8 with a header line.
func readCSV(raw []byte) (data, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, bom)))
	r.FieldsPerRecord = 0
	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return data{fromCSV: true}, nil
	}
	if err != nil {
		return data{}, err
	}
	if i := duplicate(header); i >= 0 {
		return data{}, fmt.Errorf("column %q appears twice in the header", header[i])
	}
	out := data{fromCSV: true}
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return data{}, err
		}
		if len(out.records) == MaxRecords {
			return data{}, errTooMany
		}
		rec := record.Make(len(header))
		for i, name := range header {
			var v any
			if row[i] != "" {
				v = row[i]
			}
			rec.Set(name, v)
		}
		out.records = append(out.records, rec)
	}
}

// duplicate returns the index of the first name that appeared before; -1 if none.
func duplicate(names []string) int {
	for i, n := range names {
		if slices.Contains(names[:i], n) {
			return i
		}
	}
	return -1
}

// readJSON reads a JSON list of objects.
func readJSON(raw []byte) (data, error) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, bom)))
	dec.UseNumber()
	var list []map[string]any
	if err := dec.Decode(&list); err != nil {
		return data{}, fmt.Errorf("expected a JSON list of objects: %w", err)
	}
	return fromValues(list)
}

// fromValues turns objects (from the test file or JSON) into records; the fields are
// sorted by name, since objects have no order.
func fromValues(list []map[string]any) (data, error) {
	if len(list) > MaxRecords {
		return data{}, errTooMany
	}
	out := data{records: make([]record.Record, 0, len(list))}
	for i, m := range list {
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		slices.Sort(names)
		rec := record.Make(len(names))
		for _, k := range names {
			v, err := record.Normalize(m[k])
			if err != nil {
				return data{}, fmt.Errorf("record %d, field %s: %w", i+1, k, err)
			}
			rec.Set(k, v)
		}
		out.records = append(out.records, rec)
	}
	return out, nil
}
