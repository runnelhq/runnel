package state

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// Value is a stored value as "runnel state" shows, exports and imports it. In JSON,
// numbers keep all their digits, as they come from the text that is stored.
type Value struct {
	// Environment is empty for runs without one.
	Environment string `json:"environment"`
	Key         string `json:"key"`
	// Type is that of the value: string, int, decimal, float, bool, date, datetime or json.
	Type    string          `json:"type"`
	Value   json.RawMessage `json:"value"`
	Updated time.Time       `json:"updated"`
	// RunID and Path are the run that stored the value; empty: it was changed by hand.
	RunID string `json:"runId,omitempty"`
	Path  string `json:"path,omitempty"`
	// Rev is the revision of a stored value; every change gives it a new one.
	Rev int64 `json:"-"`
}

// NewValue returns a value changed by hand.
func NewValue(environment, key string, value any, updated time.Time) (Value, error) {
	if err := CheckKey(key); err != nil {
		return Value{}, err
	}
	typ, text, err := encodeWithin(value)
	if err != nil {
		return Value{}, err
	}
	raw, err := rawJSON(typ, text)
	return Value{Environment: environment, Key: key, Type: typ, Value: raw, Updated: updated}, err
}

// Text is the value as it is stored: a text without quotes, lists and objects as JSON.
func (v Value) Text() string {
	var s string
	if v.Type != typeJSON && json.Unmarshal(v.Value, &s) == nil {
		return s
	}
	return string(v.Value)
}

// rawJSON returns a stored text as JSON.
func rawJSON(typ, text string) (json.RawMessage, error) {
	switch typ {
	case typeString, typeDate, typeDateTime:
		return json.Marshal(text)
	}
	return json.RawMessage(text), nil
}

// List returns the stored values of all environments, or of the one given, by environment
// and key.
func List(ctx context.Context, dir string, environment *string) ([]Value, error) {
	out := []Value{}
	err := read(ctx, dir, func(db *sql.DB) error {
		query, args := "SELECT environment, key, type, value, updated, run_id, path, rev FROM state", []any{}
		if environment != nil {
			query, args = query+" WHERE environment = ?", append(args, *environment)
		}
		rows, err := db.QueryContext(ctx, query+" ORDER BY environment, key", args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var v Value
			var text, updated string
			if err := rows.Scan(&v.Environment, &v.Key, &v.Type, &text, &updated, &v.RunID, &v.Path, &v.Rev); err != nil {
				return err
			}
			if v.Value, err = rawJSON(v.Type, text); err != nil {
				return err
			}
			if v.Updated, err = time.Parse(time.RFC3339Nano, updated); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

// Lookup returns the stored value of a key.
func Lookup(ctx context.Context, dir, environment, key string) (Value, bool, error) {
	list, err := List(ctx, dir, &environment)
	if err != nil {
		return Value{}, false, err
	}
	i, ok := slices.BinarySearchFunc(list, key, func(v Value, key string) int { return cmp.Compare(v.Key, key) })
	if !ok {
		return Value{}, false, nil
	}
	return list[i], true, nil
}

// Put stores values changed by hand, all or none. A run that has read one of the keys and
// sets it fails, as when another run had changed it (ADR 0036, sections 4 and 7).
func Put(ctx context.Context, dir string, values []Value) error {
	return change(ctx, dir, func(tx *sql.Tx) error {
		environments := map[string]bool{}
		for _, v := range values {
			if err := insert(ctx, tx, v.Environment, v.Key, v.Type, v.Text(), v.Updated, Run{}); err != nil {
				return err
			}
			environments[v.Environment] = true
		}
		for e := range environments {
			if err := checkCount(ctx, tx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

// ErrChanged says that a value is no longer the one that was read.
var ErrChanged = errors.New("the value was changed or deleted in the meantime")

// Replace is Put for a value that is stored under the revision rev; else it fails with
// ErrChanged.
func Replace(ctx context.Context, dir string, v Value, rev int64) error {
	return change(ctx, dir, func(tx *sql.Tx) error {
		if err := remove(ctx, tx, v.Environment, v.Key, rev); err != nil {
			return err
		}
		return insert(ctx, tx, v.Environment, v.Key, v.Type, v.Text(), v.Updated, Run{})
	})
}

// Remove is Delete for a value that is stored under the revision rev; else it fails with
// ErrChanged.
func Remove(ctx context.Context, dir, environment, key string, rev int64) error {
	return change(ctx, dir, func(tx *sql.Tx) error { return remove(ctx, tx, environment, key, rev) })
}

func remove(ctx context.Context, tx *sql.Tx, environment, key string, rev int64) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM state WHERE environment = ? AND key = ? AND rev = ?", environment, key, rev)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrChanged)
	}
	return nil
}

// Delete removes the value of a key and reports whether it had one.
func Delete(ctx context.Context, dir, environment, key string) (bool, error) {
	var n int64
	err := read(ctx, dir, func(db *sql.DB) error {
		res, err := db.ExecContext(ctx, "DELETE FROM state WHERE environment = ? AND key = ?", environment, key)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n > 0, err
}

// MaxExportBytes is the largest file Import reads.
const MaxExportBytes = 64 << 20

// exportVersion is that of the file of Export.
const exportVersion = 1

type exportFile struct {
	Version int     `json:"version"`
	Values  []Value `json:"values"`
}

// Export writes values as a file for Import, without the runs that stored them.
func Export(w io.Writer, values []Value) error {
	f := exportFile{Version: exportVersion, Values: make([]Value, len(values))}
	for i, v := range values {
		v.RunID, v.Path = "", ""
		f.Values[i] = v
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(f)
}

// Import reads a file of Export and checks its values like those of core.set-state.
func Import(r io.Reader) ([]Value, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxExportBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxExportBytes {
		return nil, fmt.Errorf("the file is larger than %d MB; export the environments one by one", MaxExportBytes>>20)
	}
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("not a file of \"runnel state export\": %w", err)
	}
	switch {
	case head.Version > exportVersion:
		return nil, errors.New("the file was written by a newer runnel")
	case head.Version != exportVersion:
		return nil, errors.New("not a file of \"runnel state export\": version is missing")
	}
	var f exportFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("not a file of \"runnel state export\": %w", err)
	}
	type id struct{ environment, key string }
	seen := map[id]bool{}
	for i, v := range f.Values {
		if v, err = checked(v); err != nil {
			return nil, fmt.Errorf("value %d (%q): %w", i+1, shorten(f.Values[i].Key), err)
		}
		if seen[id{v.Environment, v.Key}] {
			return nil, fmt.Errorf("value %d: %q is there twice for the same environment", i+1, v.Key)
		}
		seen[id{v.Environment, v.Key}] = true
		f.Values[i] = v
	}
	return f.Values, nil
}

// checked returns an imported value as it is stored.
func checked(v Value) (Value, error) {
	raw := bytes.TrimSpace(v.Value)
	switch {
	case len(raw) == 0 || string(raw) == "null":
		return Value{}, errors.New("it has no value")
	case v.Updated.IsZero():
		return Value{}, errors.New("updated is missing")
	case v.Updated.UTC().Year() > 9999 || v.Updated.UTC().Year() < 1:
		return Value{}, errors.New("updated is out of range") // could not be read again
	case (v.Type == typeString || v.Type == typeDate || v.Type == typeDateTime) && raw[0] != '"':
		return Value{}, fmt.Errorf("a value of type %s must be a text in quotes", v.Type)
	}
	value, err := decode(v.Type, Value{Type: v.Type, Value: raw}.Text())
	if err != nil {
		return Value{}, err
	}
	out, err := NewValue(v.Environment, v.Key, value, v.Updated)
	if err == nil && out.Type != v.Type {
		return Value{}, fmt.Errorf("the value is not of type %s", v.Type)
	}
	return out, err
}

func shorten(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return strings.ToValidUTF8(s, "�")
}
