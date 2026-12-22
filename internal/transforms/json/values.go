package json

import (
	"bufio"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

// field is a field of json.input (fields:): its name in the record, where it comes from
// in the JSON object, and its type.
type field struct {
	Name string `json:"name" doc:"Name of the field" schema:"required,format=runnel-new-field,example=amount"`
	// From is a path into nested objects, e.g. address.city.
	From   string `json:"from" doc:"Where the value is in the object, with dots for nested objects, e.g. address.city; empty: the key of the same name"`
	Type   string `json:"type" doc:"Type of the value; empty: as in the file (numbers, text, true/false, lists and objects)" schema:"enum=string|int|decimal|float|bool|date|datetime|json"`
	Format string `json:"format" doc:"For values given as text: number pattern like #.##0,00 or date pattern like dd.MM.yyyy" schema:"example=dd.MM.yyyy"`
}

// readObject reads the next value of dec as a record: an object keeps the order of its
// keys; any other value becomes the field "value". Numbers become int or, with a
// fraction, an exact decimal; nested objects and lists stay as they are.
func readObject(dec *stdjson.Decoder) (record.Record, error) {
	tok, err := dec.Token()
	if err != nil {
		return record.Record{}, err
	}
	return objectFrom(dec, tok)
}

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
				return nil, stopError{fmt.Errorf("the key %q appears twice in an object", key)}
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

// skip reads over the next value of dec without keeping it (records: on the way to the
// array), token by token like next.
func skip(dec *stdjson.Decoder) error {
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

// syntaxMessage turns errors of the JSON decoder into a sentence without Go types.
func syntaxMessage(err error) string {
	var se *stdjson.SyntaxError
	switch {
	case errors.As(err, &se):
		return se.Error()
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "the file ends in the middle of a value"
	}
	if ue, ok := errors.AsType[*stdjson.UnmarshalTypeError](err); ok {
		return "unexpected " + ue.Value
	}
	return err.Error()
}
