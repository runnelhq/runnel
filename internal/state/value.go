package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

// Types of stored values: those of core.get-state, by the value itself.
const (
	typeString   = "string"
	typeInt      = "int"
	typeDecimal  = "decimal"
	typeFloat    = "float"
	typeBool     = "bool"
	typeDate     = "date"
	typeDateTime = "datetime"
	typeJSON     = "json"
)

// encodeWithin is encode with the limit for the size of a value.
func encodeWithin(value any) (typ, text string, err error) {
	if typ, text, err = encode(value); err == nil && len(text) > MaxValueBytes {
		return "", "", fmt.Errorf("the value has %d bytes, more than %d; the state is for markers, not for records", len(text), MaxValueBytes)
	}
	return typ, text, err
}

// encode returns a value as it is stored, without loss: numbers and points in time with
// all their digits, lists and objects as JSON.
func encode(value any) (typ, text string, err error) {
	switch value.(type) {
	case map[string]any, []any, []map[string]any:
		data, err := json.Marshal(record.JSONValue(value))
		if err != nil {
			return "", "", fmt.Errorf("the value cannot be stored: %w", err)
		}
		return typeJSON, string(data), nil
	}
	if value, err = record.Normalize(value); err != nil {
		return "", "", fmt.Errorf("the value cannot be stored: %w", err)
	}
	switch v := value.(type) {
	case nil:
		return "", "", errors.New("there is no value (null); an empty state would load everything again")
	case string:
		return typeString, v, nil
	case int64:
		return typeInt, strconv.FormatInt(v, 10), nil
	case decimal.Decimal:
		return typeDecimal, v.String(), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", "", fmt.Errorf("%v is not a value that can be stored", v)
		}
		return typeFloat, strconv.FormatFloat(v, 'g', -1, 64), nil
	case bool:
		return typeBool, strconv.FormatBool(v), nil
	case record.Date:
		return typeDate, v.String(), nil
	case time.Time:
		return typeDateTime, v.Format(time.RFC3339Nano), nil
	case []byte:
		return "", "", errors.New("binary data cannot be stored in the state")
	}
	return "", "", errors.New("a value of this kind cannot be stored in the state")
}

// decode returns a stored value.
func decode(typ, text string) (v any, err error) {
	switch typ {
	case typeString:
		return text, nil
	case typeInt:
		v, err = strconv.ParseInt(text, 10, 64)
	case typeDecimal:
		v, err = decimal.NewFromString(text)
	case typeFloat:
		v, err = strconv.ParseFloat(text, 64)
	case typeBool:
		v, err = strconv.ParseBool(text)
	case typeDate:
		var t time.Time
		t, err = time.Parse(time.DateOnly, text)
		v = record.DateOf(t)
	case typeDateTime:
		v, err = time.Parse(time.RFC3339Nano, text)
	case typeJSON:
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber()
		if err = dec.Decode(&v); err == nil {
			v = numbers(v)
			if dec.More() {
				err = errors.New("unexpected data after the value")
			}
		}
	default:
		err = fmt.Errorf("unknown type %q", typ)
	}
	if err != nil {
		return nil, fmt.Errorf("the stored value cannot be read: %w", err)
	}
	return v, nil
}

// numbers replaces the numbers in lists and objects: whole ones by int64, others by a
// decimal, which keeps every digit.
func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		if d, err := decimal.NewFromString(v.String()); err == nil {
			return d
		}
		return v.String()
	case map[string]any:
		for k, x := range v {
			v[k] = numbers(x)
		}
	case []any:
		for i, x := range v {
			v[i] = numbers(x)
		}
	}
	return v
}
