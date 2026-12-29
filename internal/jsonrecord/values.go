// Package jsonrecord reads the objects of a JSON text as records and brings their values
// into the types of the configured fields; the transforms json.input and http.input
// share it, so that a file and an API give the same records.
package jsonrecord

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

// maxDepth limits how deep objects and lists are nested, as encoding/json does.
const maxDepth = 10000

// errTooDeep reports a value nested deeper than maxDepth.
var errTooDeep = fmt.Errorf("objects and lists are nested more than %d levels deep", maxDepth)

// next reads the next value of dec. Nested objects and lists are read token by token
// (not with Decode), so that a syntax error is reported where it is and a key that
// appears twice is found at every level.
func next(dec *stdjson.Decoder, depth int) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return rest(dec, tok, depth)
}

// rest reads the rest of a value whose first token was read already.
func rest(dec *stdjson.Decoder, tok stdjson.Token, depth int) (any, error) {
	d, ok := tok.(stdjson.Delim)
	if !ok {
		return value(tok)
	}
	if depth >= maxDepth {
		return nil, errTooDeep
	}
	var v any
	switch d {
	case '[':
		list := []any{}
		for dec.More() {
			e, err := next(dec, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, e)
		}
		v = list
	case '{':
		m := map[string]any{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := k.(string) // the decoder only accepts texts as keys
			if _, twice := m[key]; twice {
				return nil, StopError{Err: fmt.Errorf("the key %q appears twice in an object", key)}
			}
			if m[key], err = next(dec, depth+1); err != nil {
				return nil, err
			}
		}
		v = m
	default:
		return nil, fmt.Errorf("unexpected %v", d)
	}
	if _, err := dec.Token(); err != nil { // the closing ] or }
		return nil, err
	}
	return v, nil
}

// Skip reads over the next value of dec without keeping it (records: on the way to the
// array), token by token like next.
func Skip(dec *stdjson.Decoder) error {
	for depth := 0; ; {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(stdjson.Delim); ok {
			if d == '[' || d == '{' {
				depth++
			} else {
				depth--
			}
		}
		if depth == 0 {
			return nil
		}
		if depth > maxDepth {
			return errTooDeep
		}
	}
}

// ReadObject reads the next value of dec as a record: an object keeps the order of its
// keys; any other value becomes the field "value". Numbers become int or, with a
// fraction, an exact decimal; nested objects and lists stay as they are.
func ReadObject(dec *stdjson.Decoder) (record.Record, error) {
	tok, err := dec.Token()
	if err != nil {
		return record.Record{}, err
	}
	return objectFrom(dec, tok)
}

// ReadValue reads the value whose first token tok was read already: the entries of an
// array or one record, and passes each record to call.
func ReadValue(dec *stdjson.Decoder, tok stdjson.Token, call func(record.Record) error) error {
	if d, ok := tok.(stdjson.Delim); !ok || d != '[' {
		r, err := objectFrom(dec, tok)
		if err != nil {
			return err
		}
		return call(r)
	}
	for dec.More() {
		r, err := ReadObject(dec)
		if err != nil {
			return err
		}
		if err := call(r); err != nil {
			return err
		}
	}
	_, err := dec.Token()
	return err
}

// objectFrom reads a record whose first token was read already: an object keeps the
// order of its keys; any other value becomes the field "value".
func objectFrom(dec *stdjson.Decoder, tok stdjson.Token) (record.Record, error) {
	if d, ok := tok.(stdjson.Delim); ok && d == '{' {
		var fields []record.Field
		seen := map[string]bool{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return record.Record{}, err
			}
			key, _ := k.(string) // the decoder only accepts texts as keys
			v, err := next(dec, 1)
			if _, stop := errors.AsType[StopError](err); stop {
				return record.Record{}, err // a key twice in a nested object
			}
			if err != nil {
				return record.Record{}, fmt.Errorf("key %q: %w", key, err)
			}
			if seen[key] {
				return record.Record{}, StopError{Err: fmt.Errorf("the key %q appears twice in an object", key)}
			}
			seen[key] = true
			fields = append(fields, record.Field{Name: key, Value: v})
		}
		if _, err := dec.Token(); err != nil {
			return record.Record{}, err
		}
		return record.FromFields(fields), nil
	}
	v, err := rest(dec, tok, 0)
	if err != nil {
		return record.Record{}, err
	}
	return record.New(record.Field{Name: "value", Value: v}), nil
}

// StopError is an error in the text that does not concern its syntax, e.g. a key given
// twice; its message is passed on as it is.
type StopError struct{ Err error }

func (e StopError) Error() string { return e.Err.Error() }

// value converts a scalar token of the decoder (with json.Number) into a record value.
func value(v any) (any, error) {
	if n, ok := v.(stdjson.Number); ok {
		return number(n)
	}
	return record.Normalize(v)
}

// number keeps whole numbers as int and others exact, so that 19.99 stays 19.99.
func number(n stdjson.Number) (any, error) {
	if i, err := n.Int64(); err == nil {
		return i, nil
	}
	d, err := decimal.NewFromString(n.String())
	if err != nil {
		return nil, fmt.Errorf("%s is not a number", n)
	}
	return d, nil
}

// lookup returns the value at a path of keys in nested objects (address.city).
func lookup(r record.Record, path string) (any, bool) {
	first, more, nested := strings.Cut(path, ".")
	v, ok := r.Get(first)
	for ok && nested {
		m, isMap := v.(map[string]any)
		if !isMap {
			return nil, false
		}
		first, more, nested = strings.Cut(more, ".")
		v, ok = m[first]
	}
	return v, ok
}

// SyntaxMessage turns errors of the JSON decoder into a sentence without Go types; what is
// the text that was read: file or answer.
func SyntaxMessage(err error, what string) string {
	var se *stdjson.SyntaxError
	switch {
	case errors.As(err, &se):
		return se.Error()
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "the " + what + " ends in the middle of a value"
	}
	if ue, ok := errors.AsType[*stdjson.UnmarshalTypeError](err); ok {
		return "unexpected " + ue.Value
	}
	return err.Error()
}
