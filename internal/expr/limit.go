package expr

import (
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/vm/runtime"
	"github.com/shopspring/decimal"
)

// MaxText is the longest text an expression may create, in bytes (ADR 0006, Nachtrag
// 2026-11-29). The memory budget of expr-lang counts entries of lists, not the
// length of texts, so that a few operations could double a text again and again, e.g.
// reduce(1..30, #acc + #acc, 'x'). The operations that make a text longer than their
// arguments check the length before they allocate it: +, join, replace, replaceRegex,
// concat, toJSON, string, upper, lower, padLeft, padRight, formatDate and the text of
// a value with several parts. A text that is only passed on (e.g. a field of a record)
// is not limited. What one evaluation creates in total is limited by MaxTotal.
const MaxText = 16 << 20

var errTextTooLong = fmt.Errorf("text would be longer than %d bytes", MaxText)

// textLimits replace the built-in functions that can make a text or a list much longer
// than their arguments by ones with the limits; _cat is + on two texts (see dynamicOps).
var textLimits = concatOptions(
	limited("_cat", func(b *budget, p []any) (any, error) {
		x, okX := p[0].(string)
		y, okY := p[1].(string)
		if !okX || !okY {
			a, c := p[0], p[1]
			return safe("+", a, c, func() any { return add(b, a, c) })
		}
		if err := b.text(len(x) + len(y)); err != nil {
			return nil, err
		}
		return x + y, nil
	}, new(func(string, string) string)),
	limited("join", joinText, new(func([]any, string) string), new(func([]any) string),
		new(func([]string, string) string), new(func([]string) string)),
	limited("replace", replaceText,
		new(func(string, string, string) string), new(func(string, string, string, int) string)),
	limited("toJSON", func(b *budget, p []any) (any, error) {
		if textSize(p[0], 0, true, 0, MaxText) > MaxText {
			return nil, errTextTooLong
		}
		v, err := builtinToJSON(p...)
		return checked(b, v, err)
	}, new(func(any) string)),
	limited("string", func(b *budget, p []any) (any, error) {
		if textSize(p[0], 0, false, 0, MaxText) > MaxText {
			return nil, errTextTooLong
		}
		return checked(b, builtin.String(p[0]), nil)
	}, new(func(any) string)),
	limited("upper", func(b *budget, p []any) (any, error) { return changeCase(b, p[0].(string), true) },
		new(func(string) string)),
	limited("lower", func(b *budget, p []any) (any, error) { return changeCase(b, p[0].(string), false) },
		new(func(string) string)),
	limited("split", splitText, new(func(string, string) []string), new(func(string, string, int) []string)),
	limited("append", appendLists, new(func(any, any, ...any) []any)),
	limited("keys", func(b *budget, p []any) (any, error) {
		if len(p) == 1 {
			if v := reflect.ValueOf(p[0]); v.Kind() == reflect.Map {
				if err := b.use(v.Len() * entrySize); err != nil {
					return nil, err
				}
			}
		}
		return builtinKeys(p...)
	}, new(func(map[string]any) []any), new(func(any) []any)),
	limited("fromJSON", func(b *budget, p []any) (any, error) {
		s, _ := p[0].(string)
		if err := b.use(len(s) + jsonValues(s)*entrySize); err != nil {
			return nil, err
		}
		return builtinFromJSON(p...)
	}, new(func(string) any)),
	minMax("min"), minMax("max"),
)

func concatOptions(groups ...[]exprlang.Option) []exprlang.Option {
	var out []exprlang.Option
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// add is + of expr-lang with the limits for two texts.
func add(b *budget, x, y any) any {
	if s, ok := x.(string); ok {
		if t, ok := y.(string); ok {
			if err := b.text(len(s) + len(t)); err != nil {
				panic(err)
			}
			return s + t
		}
	}
	return runtime.Add(x, y)
}

// changeCase is upper or lower. A byte that is no UTF-8 becomes three (U+FFFD), so the
// length of a long result is counted before it is made.
func changeCase(b *budget, s string, up bool) (any, error) {
	to := unicode.ToLower
	if up {
		to = unicode.ToUpper
	}
	n := len(s)
	if 3*n > MaxText {
		n = 0
		for _, r := range s {
			n += utf8.RuneLen(to(r))
		}
	}
	if err := b.text(n); err != nil {
		return nil, err
	}
	if up {
		return strings.ToUpper(s), nil
	}
	return strings.ToLower(s), nil
}

// splitText is the built-in split; each part counts as an entry of a list.
func splitText(b *budget, p []any) (any, error) {
	s, sep := p[0].(string), p[1].(string)
	n := strings.Count(s, sep) + 1
	if sep == "" {
		n = utf8.RuneCountInString(s)
	}
	if len(p) == 3 {
		if limit := runtime.ToInt(p[2]); limit >= 0 && limit < n {
			n = limit
		}
	}
	if err := b.use(n * entrySize); err != nil {
		return nil, err
	}
	if len(p) == 3 {
		return strings.SplitN(s, sep, runtime.ToInt(p[2])), nil
	}
	return strings.Split(s, sep), nil
}

// appendLists is append(list, list2, …): a new list with the entries of the lists in
// order; nil counts as an empty list. Each entry counts in the budget like those of split.
func appendLists(b *budget, p []any) (any, error) {
	n := 0
	for i, v := range p {
		l, err := listLen(v)
		if err != nil {
			return nil, fmt.Errorf("append: argument %d %w", i+1, err)
		}
		n += l
	}
	if err := b.use(n * entrySize); err != nil {
		return nil, err
	}
	out := make([]any, 0, n)
	for _, v := range p {
		switch l := v.(type) {
		case nil:
		case []any:
			out = append(out, l...)
		default:
			rv := reflect.ValueOf(v)
			for i := range rv.Len() {
				out = append(out, rv.Index(i).Interface())
			}
		}
	}
	return out, nil
}

// listLen is the number of entries of a list (any slice or array, e.g. []string of
// split); nil is an empty list. Other values are an error that says what they are.
func listLen(v any) (int, error) {
	if v == nil {
		return 0, nil
	}
	if l, ok := v.([]any); ok {
		return len(l), nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		return rv.Len(), nil
	}
	return 0, fmt.Errorf("is %s, not a list", kindOf(v))
}

// kindOf names the type of a value for users, with an article: a map, a text, a number.
func kindOf(v any) string {
	switch v.(type) {
	case string:
		return "a text"
	case bool:
		return "true or false"
	case time.Time:
		return "a date"
	case decimal.Decimal:
		return "a number"
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.Map:
		return "a map"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "a number"
	}
	return "a value of another kind"
}

// jsonValues counts the values of a JSON text at most (commas and brackets outside of
// texts, plus one): they take far more memory than their text.
func jsonValues(s string) int {
	n, quoted, escaped := 1, false, false
	for i := range len(s) {
		switch c := s[i]; {
		case escaped:
			escaped = false
		case quoted:
			escaped, quoted = c == '\\', c != '"'
		case c == '"':
			quoted = true
		case c == ',' || c == '[' || c == '{':
			n++
		}
	}
	return n
}

// minMax is the built-in min or max, which looks into lists in lists: it refuses lists
// that contain the same lists again and again (see maxEntries).
func minMax(name string) []exprlang.Option {
	f := builtinFunc(name)
	return limited(name, func(_ *budget, p []any) (any, error) {
		if countEntries(p, maxEntries) > maxEntries {
			return nil, errTooLarge
		}
		return f(p...)
	})
}

// stringType is the type of _cat for the checker of expr-lang.
var stringType = reflect.TypeFor[string]()

func isString(t reflect.Type) bool {
	return t != nil && t.Kind() == reflect.String
}

// The built-in functions that the ones with the limit call.
var (
	builtinJoin     = builtinFunc("join")
	builtinReplace  = builtinFunc("replace")
	builtinToJSON   = builtinFunc("toJSON")
	builtinKeys     = builtinFunc("keys")
	builtinFromJSON = builtinFunc("fromJSON")
)

// checked counts a text the evaluation created (and returns an error instead of a text
// that is too long, e.g. toJSON with escaped characters).
func checked(b *budget, v any, err error) (any, error) {
	if s, ok := v.(string); ok && err == nil {
		if err := b.text(len(s)); err != nil {
			return nil, err
		}
	}
	return v, err
}

// joinText is the built-in join with the limits.
func joinText(b *budget, p []any) (any, error) {
	glue := ""
	if len(p) == 2 {
		glue, _ = p[1].(string)
	}
	n, count := 0, 0
	switch l := p[0].(type) {
	case []string:
		count = len(l)
		for _, s := range l {
			if n += len(s); n > MaxText {
				return nil, errTextTooLong
			}
		}
	case []any:
		count = len(l)
		for _, v := range l {
			if s, ok := v.(string); ok {
				if n += len(s); n > MaxText {
					return nil, errTextTooLong
				}
			}
		}
	}
	if count > 1 && len(glue) > 0 && count-1 > (MaxText-n)/len(glue) {
		return nil, errTextTooLong
	}
	if err := b.text(n + max(count-1, 0)*len(glue)); err != nil {
		return nil, err
	}
	return builtinJoin(p...)
}

// replaceText is the built-in replace with the limits: the length of the result is known
// from the number of replacements.
func replaceText(b *budget, p []any) (any, error) {
	s, okS := p[0].(string)
	old, okO := p[1].(string)
	repl, okR := p[2].(string)
	if okS && okO && okR && len(repl) > len(old) {
		grow := int64(len(repl) - len(old))
		if int64(len(s))+int64(len(s)+1)*grow > MaxText {
			count := strings.Count(s, old)
			if old == "" {
				count = utf8.RuneCountInString(s) + 1
			}
			if len(p) == 4 {
				if limit := runtime.ToInt(p[3]); limit >= 0 && limit < count {
					count = limit
				}
			}
			if int64(len(s))+int64(count)*grow > MaxText {
				return nil, errTextTooLong
			}
		}
	}
	v, err := builtinReplace(p...)
	return checked(b, v, err)
}

// regexLimit returns an error if replacing the matches of re in s by repl could give a
// text longer than MaxText. A group that repl names ($1, ${name}) is at most as long as
// the match, so the length is known without replacing; small texts need no counting.
func regexLimit(s, repl string, count func() (n, matched int)) error {
	refs := int64(strings.Count(repl, "$"))
	l, r := int64(len(s)), int64(len(repl))
	if l+(l+1)*r+refs*l <= MaxText {
		return nil
	}
	n, matched := count()
	if l-int64(matched)+int64(n)*r+refs*int64(matched) > MaxText {
		return errTextTooLong
	}
	return nil
}

// formatText is Format with the limit (the text of a value in a text with several parts,
// a value of concat).
func formatText(v any) (string, error) {
	switch v.(type) {
	case []any, []string, map[string]any:
		if textSize(v, 0, false, 0, MaxText) > MaxText {
			return "", errTextTooLong
		}
	}
	s := Format(v)
	if len(s) > MaxText {
		return "", errTextTooLong
	}
	return s, nil
}

// textSize adds to n at least the length that v has as text (JSON, or %v of Go); with
// indent also the indentation of toJSON. It counts at least one byte per entry, so that
// a list that contains the same list again and again is not walked without end: it stops
// as soon as the size is larger than limit.
func textSize(v any, depth int, indent bool, n, limit int) int {
	if n > limit {
		return n
	}
	sep := 1
	if indent {
		sep += 2 * (depth + 1)
	}
	switch v := v.(type) {
	case string:
		return n + len(v)
	case []string:
		for _, s := range v {
			if n += len(s) + sep; n > limit {
				return n
			}
		}
		return n + 2
	case []any:
		for _, e := range v {
			if n = textSize(e, depth+1, indent, n+sep, limit); n > limit {
				return n
			}
		}
		return n + 2
	case map[string]any:
		for k, e := range v {
			if n = textSize(e, depth+1, indent, n+len(k)+sep+1, limit); n > limit {
				return n
			}
		}
		return n + 2
	}
	return n + 1
}
