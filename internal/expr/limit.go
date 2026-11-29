package expr

import (
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/vm/runtime"
)

// MaxText is the longest text an expression may create, in bytes (ADR 0006, Nachtrag
// 2026-11-29). The memory budget of expr-lang counts entries of lists, not the
// length of texts, so that a few operations could double a text again and again, e.g.
// reduce(1..30, #acc + #acc, 'x'). The operations that make a text longer than their
// arguments check the length before they allocate it: +, join, replace, replaceRegex,
// concat, toJSON, string and the text of a value with several parts. A text that is
// only passed on (e.g. a field of a record) is not limited.
const MaxText = 16 << 20

var errTextTooLong = fmt.Errorf("text would be longer than %d bytes", MaxText)

// textLimits replace the built-in functions that can make a text much longer than their
// arguments by ones with the limit; _cat is + on two texts (see dynamicOps).
var textLimits = []exprlang.Option{
	exprlang.Function("_cat", func(p ...any) (any, error) {
		x, okX := p[0].(string)
		y, okY := p[1].(string)
		if !okX || !okY {
			a, b := p[0], p[1]
			return safe("+", a, b, func() any { return add(a, b) })
		}
		if len(x)+len(y) > MaxText {
			return nil, errTextTooLong
		}
		return x + y, nil
	}, new(func(string, string) string)),
	exprlang.Function("join", joinText, new(func([]any, string) string), new(func([]any) string),
		new(func([]string, string) string), new(func([]string) string)),
	exprlang.Function("replace", replaceText,
		new(func(string, string, string) string), new(func(string, string, string, int) string)),
	exprlang.Function("toJSON", func(p ...any) (any, error) {
		if textSize(p[0], 0, true, 0) > MaxText {
			return nil, errTextTooLong
		}
		return checked(builtinToJSON(p...))
	}, new(func(any) string)),
	exprlang.Function("string", func(p ...any) (any, error) {
		if textSize(p[0], 0, false, 0) > MaxText {
			return nil, errTextTooLong
		}
		return checked(builtin.String(p[0]), nil)
	}, new(func(any) string)),
}

// add is + of expr-lang with the limit for two texts.
func add(a, b any) any {
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			if len(x)+len(y) > MaxText {
				panic(errTextTooLong)
			}
			return x + y
		}
	}
	return runtime.Add(a, b)
}

// stringType is the type of _cat for the checker of expr-lang.
var stringType = reflect.TypeFor[string]()

func isString(t reflect.Type) bool {
	return t != nil && t.Kind() == reflect.String
}

func builtinFunc(name string) func(...any) (any, error) {
	return builtin.Builtins[builtin.Index[name]].Func
}

// The built-in functions that the ones with the limit call.
var (
	builtinJoin    = builtinFunc("join")
	builtinReplace = builtinFunc("replace")
	builtinToJSON  = builtinFunc("toJSON")
)

// checked returns an error instead of a text that is too long (the result of a function
// whose length could not be known before, e.g. toJSON with escaped characters).
func checked(v any, err error) (any, error) {
	if s, ok := v.(string); ok && len(s) > MaxText {
		return nil, errTextTooLong
	}
	return v, err
}

// joinText is the built-in join with the limit.
func joinText(p ...any) (any, error) {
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
	return builtinJoin(p...)
}

// replaceText is the built-in replace with the limit: the length of the result is known
// from the number of replacements.
func replaceText(p ...any) (any, error) {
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
	return builtinReplace(p...)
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
		if textSize(v, 0, false, 0) > MaxText {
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
// as soon as the size is larger than MaxText.
func textSize(v any, depth int, indent bool, n int) int {
	if n > MaxText {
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
			if n += len(s) + sep; n > MaxText {
				return n
			}
		}
		return n + 2
	case []any:
		for _, e := range v {
			if n = textSize(e, depth+1, indent, n+sep); n > MaxText {
				return n
			}
		}
		return n + 2
	case map[string]any:
		for k, e := range v {
			if n = textSize(e, depth+1, indent, n+len(k)+sep+1); n > MaxText {
				return n
			}
		}
		return n + 2
	}
	return n + 1
}
