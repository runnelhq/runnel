package sqldb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Placeholders returns the names of the parameters @name in a statement, in order of
// their first use; @ in strings ('…'), quoted names ("…", […], `…`) and comments
// (-- … and /* … */) does not count, nor does @@ (system variables of SQL Server).
func Placeholders(stmt string) []string {
	var names []string
	for _, p := range placeholders(stmt) {
		if !slices.Contains(names, p.name) {
			names = append(names, p.name)
		}
	}
	return names
}

// placeholder is a parameter @name in a statement: its name and where it stands.
type placeholder struct {
	name       string
	start, end int
}

// placeholders returns every use of a parameter in a statement, see Placeholders.
func placeholders(stmt string) []placeholder {
	var out []placeholder
	for i := 0; i < len(stmt); i++ {
		switch c := stmt[i]; {
		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(stmt, i, c)
		case c == '[':
			i = skipQuoted(stmt, i, ']')
		case c == '-' && i+1 < len(stmt) && stmt[i+1] == '-':
			if j := strings.IndexByte(stmt[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(stmt)
			}
		case c == '/' && i+1 < len(stmt) && stmt[i+1] == '*':
			if j := strings.Index(stmt[i+2:], "*/"); j >= 0 {
				i += j + 3
			} else {
				i = len(stmt)
			}
		case c == '@' && i+1 < len(stmt) && stmt[i+1] == '@':
			i++
		case c == '@':
			j := i + 1
			for j < len(stmt) && (isLetter(stmt[j]) || (j > i+1 && stmt[j] >= '0' && stmt[j] <= '9')) {
				j++
			}
			if j > i+1 {
				out = append(out, placeholder{name: stmt[i+1 : j], start: i, end: j})
			}
			i = j - 1
		}
	}
	return out
}

func skipQuoted(s string, i int, end byte) int {
	for j := i + 1; j < len(s); j++ {
		if s[j] == end {
			if j+1 < len(s) && s[j+1] == end && end != ']' { // doubled quote inside
				j++
				continue
			}
			return j
		}
	}
	return len(s)
}

func isLetter(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// Args returns the values of the parameters of a statement as named arguments: every
// @name needs a value under params, and every value must be used. Texts, whole numbers,
// other numbers and booleans arrive as string, int64, float64 and bool, an empty value
// (null) as nil, the NULL of the database.
func Args[V any](stmt string, params map[string]V) ([]any, error) {
	used := Placeholders(stmt)
	var args []any
	for _, name := range used {
		v, ok := params[name]
		if !ok {
			return nil, fmt.Errorf("parameter @%s has no value under params", name)
		}
		value, err := paramValue(v)
		if err != nil {
			return nil, fmt.Errorf("params.%s: %w", name, err)
		}
		args = append(args, sql.Named(name, value))
	}
	for _, name := range slices.Sorted(maps.Keys(params)) {
		if !slices.Contains(used, name) {
			return nil, fmt.Errorf("params: %s is not used in the statement (write @%s where the value goes)", name, name)
		}
	}
	return args, nil
}

// maxExact is the largest whole number up to which a float64 holds each one exactly.
const maxExact = 1 << 53

// paramValue returns a value of the run as string, int64, float64, bool or nil. A number with
// a fraction of zero, e.g. of {{ 10 / 2 }}, is a whole number: SQLite writes 5.0 as text
// "5.0", which is not equal to "5". Exact decimals and dates are texts.
func paramValue(v any) (any, error) {
	switch v := v.(type) {
	case nil, string, bool, int64:
		return v, nil
	case time.Duration:
		return v.String(), nil
	case float64:
		if v == math.Trunc(v) && math.Abs(v) <= maxExact {
			return int64(v), nil
		}
		return v, nil
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32:
		return rv.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n := rv.Uint(); n <= math.MaxInt64 {
			return int64(n), nil
		}
		return strconv.FormatUint(rv.Uint(), 10), nil
	case reflect.Float32:
		return paramValue(rv.Float())
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var text string
	if json.Unmarshal(data, &text) != nil {
		return nil, fmt.Errorf("expected a text, a number or true/false, got %s", kindOf(data))
	}
	return text, nil
}

func kindOf(data []byte) string {
	if data[0] == '[' {
		return "a list"
	}
	return "an object"
}

// numbersAsText passes numbers and booleans as text to a database that reads a text as the
// type it needs in this place. The driver of PostgreSQL would refuse a number for a text
// column and cut 5.5 to 5 for a whole number; in MySQL the number 0 equals each text that
// does not begin with a digit. yes and no are the texts of true and false.
func numbersAsText(yes, no string) func(any) any {
	return func(v any) any {
		switch v := v.(type) {
		case int64:
			return strconv.FormatInt(v, 10)
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		case bool:
			if v {
				return yes
			}
			return no
		}
		return v
	}
}
