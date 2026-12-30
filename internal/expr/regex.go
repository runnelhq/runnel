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
	maxPatternLen = 4096   // characters of a pattern
	maxPatterns   = 256    // compiled patterns kept; then the cache starts anew
	maxMatches    = 10_000 // matches of matchAllRegex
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
			hint := "use a group instead"
			if name == "replaceRegex" {
				hint = "use a group and $1 instead"
			}
			return nil, fmt.Errorf("%s: invalid pattern %q: lookahead and lookbehind like %s…) are not supported; %s", name, s, look, hint)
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

// The fields of a match besides its named groups.
const (
	matchField  = "match"
	groupsField = "groups"
)

// matchRegex returns the first match of pattern in text as a map (see matchValue), or nil.
func matchRegex(b *budget, p []any) (any, error) {
	found, err := findMatches(b, "matchRegex", p, 1)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

// matchAllRegex returns all matches of pattern in text, at most maxMatches; the list is
// empty without a match.
func matchAllRegex(b *budget, p []any) (any, error) {
	found, err := findMatches(b, "matchAllRegex", p, maxMatches+1)
	if err != nil {
		return nil, err
	}
	if len(found) > maxMatches {
		return nil, fmt.Errorf("matchAllRegex: the text has more than %d matches", maxMatches)
	}
	return found, nil
}

// findMatches returns up to limit matches of the pattern p[1] in the text p[0]. Without a
// text or a pattern (nil) nothing matches, as with the operator matches.
func findMatches(b *budget, name string, p []any, limit int) ([]any, error) {
	if p[0] == nil || p[1] == nil {
		return []any{}, nil
	}
	re, err := compilePattern(name, toString(b, p[1]))
	if err != nil {
		return nil, err
	}
	for _, g := range re.SubexpNames() {
		if g == matchField || g == groupsField {
			return nil, fmt.Errorf("%s: invalid pattern %q: a group cannot be named %s, a field of the result; choose another name", name, re, g)
		}
	}
	// The groups of all matches take far more memory than the text: no more matches are
	// looked for than the budget allows.
	size := matchSize + re.NumSubexp()*2*entrySize
	s := toString(b, p[0])
	found := re.FindAllStringSubmatchIndex(s, min(limit, MaxTotal/size+1))
	if err := b.use(len(found) * size); err != nil {
		return nil, err
	}
	out := make([]any, len(found))
	for i, at := range found {
		out[i] = matchValue(re, s, at)
	}
	return out, nil
}

// matchSize is what a match counts in the budget besides its groups: a small map.
const matchSize = 320

// matchValue is a match for expressions: match (the whole match), groups (the list of the
// groups from 1) and the named groups by their name. A group that took no part is nil.
func matchValue(re *regexp.Regexp, s string, at []int) map[string]any {
	groups := make([]any, re.NumSubexp())
	m := map[string]any{matchField: s[at[0]:at[1]], groupsField: groups}
	for i, name := range re.SubexpNames() {
		if i == 0 {
			continue
		}
		if at[2*i] >= 0 {
			groups[i-1] = s[at[2*i]:at[2*i+1]]
		}
		if name != "" {
			m[name] = groups[i-1]
		}
	}
	return m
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
		return nil, operatorError("matches", typeName(p[0]), typeName(p[1]))
	}
	re, err := compilePattern("matches", pattern)
	if err != nil {
		return nil, err
	}
	return re.MatchString(s), nil
}
