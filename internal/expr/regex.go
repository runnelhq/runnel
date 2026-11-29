package expr

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"sync"
)

// Regular expressions (S69): RE2 syntax of Go, matched in linear time (no catastrophic
// backtracking). Compiled patterns are kept, as a pattern usually stays the same for
// every record.

const (
	maxPatternLen = 4096 // characters of a pattern
	maxPatterns   = 256  // compiled patterns kept; then the cache starts anew
)

var patterns = struct {
	sync.Mutex
	m map[string]*regexp.Regexp
}{m: map[string]*regexp.Regexp{}}

// compilePattern returns the compiled pattern, from the cache if it was used before; name
// is the function or operator for messages.
func compilePattern(name, s string) (*regexp.Regexp, error) {
	patterns.Lock()
	re, ok := patterns.m[s]
	patterns.Unlock()
	if ok {
		return re, nil
	}
	if len(s) > maxPatternLen {
		return nil, fmt.Errorf("%s: the pattern is longer than %d characters", name, maxPatternLen)
	}
	for _, look := range []string{"(?=", "(?!", "(?<=", "(?<!"} {
		if strings.Contains(s, look) {
			return nil, fmt.Errorf("%s: invalid pattern %q: lookahead and lookbehind like %s…) are not supported; use a group and $1 instead", name, s, look)
		}
	}
	re, err := regexp.Compile(s)
	if err != nil {
		if se, ok := errors.AsType[*syntax.Error](err); ok {
			return nil, fmt.Errorf("%s: invalid pattern %q: %s", name, s, se.Code)
		}
		return nil, fmt.Errorf("%s: invalid pattern %q", name, s)
	}
	patterns.Lock()
	if len(patterns.m) >= maxPatterns {
		patterns.m = map[string]*regexp.Regexp{}
	}
	patterns.m[s] = re
	patterns.Unlock()
	return re, nil
}

// replaceRegex replaces every match of pattern in text; the replacement may name groups
// with $1 or ${name} ($$ for a $).
func replaceRegex(b *budget, p []any) (any, error) {
	re, err := compilePattern("replaceRegex", toString(b, p[1]))
	if err != nil {
		return nil, err
	}
	s, repl := toString(b, p[0]), toString(b, p[2])
	err = regexLimit(s, repl, func() (n, matched int) {
		re.ReplaceAllStringFunc(s, func(m string) string {
			n++
			matched += len(m)
			return ""
		})
		return n, matched
	})
	if err != nil {
		return nil, err
	}
	return checked(b, re.ReplaceAllString(s, repl), nil)
}

// matches is the operator matches with a pattern that is not written out (e.g. a field):
// expr-lang would compile the pattern for every evaluation, also a very long one.
func matches(_ *budget, p []any) (any, error) {
	if p[0] == nil || p[1] == nil {
		return false, nil
	}
	s, okS := p[0].(string)
	pattern, okP := p[1].(string)
	if !okS || !okP {
		return nil, fmt.Errorf("invalid operation: %s matches %s", typeName(p[0]), typeName(p[1]))
	}
	re, err := compilePattern("matches", pattern)
	if err != nil {
		return nil, err
	}
	return re.MatchString(s), nil
}
