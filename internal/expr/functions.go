package expr

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	exprlang "github.com/expr-lang/expr"

	"github.com/runnelhq/runnel/internal/record"
)

// The function library, part 1 (ADR 0006): dates, text, null and empty values. Of the
// built-in functions of expr-lang, only those in Functions are available (allow.go).
// The type declarations let compiling find wrong arguments.
var functions = []exprlang.Option{
	exprlang.Function("today", func(...any) (any, error) { return today(), nil }, new(func() time.Time)),
	dateFunc("addDays", func(t time.Time, n int) any { return record.AddDate(t, 0, n) }),
	dateFunc("addHours", func(t time.Time, n int) any { return t.Add(time.Duration(n) * time.Hour) }),
	dateFunc("addMonths", func(t time.Time, n int) any { return record.AddDate(t, n, 0) }),
	exprlang.Function("dayOfWeek", func(p ...any) (any, error) {
		t, err := toTime(p[0])
		if err != nil {
			return nil, err
		}
		return isoWeekday(t), nil
	}, new(func(time.Time) int), new(func(string) int)),
	exprlang.Function("diffDays", func(p ...any) (any, error) {
		a, err := toTime(p[0])
		if err != nil {
			return nil, err
		}
		b, err := toTime(p[1])
		if err != nil {
			return nil, err
		}
		return diffDays(a, b), nil
	}),
	exprlang.Function("coalesce", func(p ...any) (any, error) {
		for _, v := range p {
			if !isEmpty(v) {
				return v, nil
			}
		}
		return nil, nil
	}),
	exprlang.Function("isEmpty", func(p ...any) (any, error) {
		if len(p) != 1 {
			return nil, fmt.Errorf("isEmpty expects 1 argument, got %d", len(p))
		}
		return isEmpty(p[0]), nil
	}),
}

// textFunctions are the functions of the library with texts: they count what they
// create in the budget of the evaluation (limited, MaxTotal).
var textFunctions = concatOptions(
	limited("formatDate", func(b *budget, p []any) (any, error) {
		t, err := toTime(p[0])
		if err != nil {
			return nil, err
		}
		s, err := FormatDate(t, toString(b, p[1]))
		return checked(b, s, err)
	}, new(func(time.Time, string) string), new(func(string, string) string)),
	limited("parseDate", func(b *budget, p []any) (any, error) { return ParseDate(toString(b, p[0]), toString(b, p[1])) },
		new(func(string, string) time.Time)),

	limited("padLeft", func(b *budget, p []any) (any, error) { return pad(b, "padLeft", p, true) },
		new(func(string, int) string), new(func(string, int, string) string)),
	limited("padRight", func(b *budget, p []any) (any, error) { return pad(b, "padRight", p, false) },
		new(func(string, int) string), new(func(string, int, string) string)),
	// substr, left and right count in characters (runes) and return a part of the text.
	limited("substr", func(b *budget, p []any) (any, error) {
		s := toString(b, p[0])
		start, err := toInt(p[1])
		if err != nil {
			return nil, err
		}
		i := runeIndex(s, start)
		if len(p) > 2 {
			n, err := toInt(p[2])
			if err != nil {
				return nil, err
			}
			return s[i : i+runeIndex(s[i:], n)], nil
		}
		return s[i:], nil
	}, new(func(string, int) string), new(func(string, int, int) string)),
	limited("left", func(b *budget, p []any) (any, error) {
		s := toString(b, p[0])
		n, err := toInt(p[1])
		if err != nil {
			return nil, err
		}
		return s[:runeIndex(s, n)], nil
	}, new(func(string, int) string)),
	limited("right", func(b *budget, p []any) (any, error) {
		s := toString(b, p[0])
		n, err := toInt(p[1])
		if err != nil {
			return nil, err
		}
		count := utf8.RuneCountInString(s)
		return s[runeIndex(s, count-clamp(n, count)):], nil
	}, new(func(string, int) string)),
	limited("normalize", func(b *budget, p []any) (any, error) { return checked(b, normalize(toString(b, p[0])), nil) },
		new(func(string) string)),

	limited("concat", concat, new(func(string, ...any) string)),
	limited("replaceRegex", replaceRegex, new(func(string, string, string) string)),
	limited("matchRegex", matchRegex, new(func(string, string) map[string]any)),
	limited("matchAllRegex", matchAllRegex, new(func(string, string) []any)),

	// Paths (S64): / and \ both separate, as on Windows; nothing touches the disk.
	limited("basename", func(b *budget, p []any) (any, error) { return baseName(toString(b, p[0])), nil }, new(func(string) string)),
	limited("dirname", func(b *budget, p []any) (any, error) { return dirName(toString(b, p[0])), nil }, new(func(string) string)),
	limited("ext", func(b *budget, p []any) (any, error) { return extOf(toString(b, p[0])), nil }, new(func(string) string)),
)

// runeIndex is the byte position of character n of s, from 0 to len(s).
func runeIndex(s string, n int) int {
	if n <= 0 {
		return 0
	}
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}

// concat joins the values after the separator as text and leaves out empty ones (nothing,
// empty text or only spaces), so that no separator stands alone: concat(', ', ”, 'Köln')
// is "Köln". Lists count with their entries; numbers and dates are written as by Format.
func concat(b *budget, p []any) (any, error) {
	if len(p) == 0 {
		return nil, fmt.Errorf("concat expects a separator and values, e.g. concat(', ', a, b)")
	}
	sep, ok := p[0].(string)
	if !ok {
		return nil, fmt.Errorf("concat: the first argument is the separator (a text), got %s", brief(p[0]))
	}
	var parts []string
	// size counts the text so far and each entry of a list, so that a list that contains
	// the same list again and again ends with an error, not after a long time (MaxText).
	size := 0
	var add func(v any) error
	add = func(v any) error {
		if l, ok := v.([]any); ok {
			for _, e := range l {
				if size++; size > MaxText {
					return errTextTooLong
				}
				if err := add(e); err != nil {
					return err
				}
			}
			return nil
		}
		if isEmpty(v) {
			return nil
		}
		s, err := formatText(v)
		if len(parts) > 0 {
			size += len(sep)
		}
		if size += len(s); err == nil && size > MaxText {
			err = errTextTooLong
		}
		parts = append(parts, s)
		return err
	}
	for _, v := range p[1:] {
		if err := add(v); err != nil {
			return nil, err
		}
	}
	return checked(b, strings.Join(parts, sep), nil)
}

// dateFunc declares f(date, number) for a date given as date or text.
func dateFunc(name string, f func(time.Time, int) any) exprlang.Option {
	return exprlang.Function(name, func(p ...any) (any, error) {
		t, err := toTime(p[0])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		n, err := toInt(p[1])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return f(t, n), nil
	}, new(func(any, any) time.Time))
}

// toTime accepts a date or a text in ISO 8601 ("2026-11-19", "2026-11-19T14:30:00Z", "2026-11-19 14:30:00").
func toTime(v any) (time.Time, error) {
	switch v := v.(type) {
	case time.Time:
		return v, nil
	case string:
		for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := record.ParseLocal(l, v); err == nil {
				return t, nil
			}
		}
		return time.Time{}, fmt.Errorf("%q is not a date (expected e.g. 2026-11-19 or 2026-11-19T14:30:00)", brief(v))
	}
	return time.Time{}, fmt.Errorf("expected a date, got %s", brief(v))
}

// toInt accepts whole numbers of any type, also as float64 (numbers from YAML or JSON).
func toInt(v any) (int, error) {
	switch v := v.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case int32:
		return int(v), nil
	case float64:
		if v == float64(int(v)) {
			return int(v), nil
		}
	}
	return 0, fmt.Errorf("expected a whole number, got %s", brief(v))
}

// toString writes a value that is not a text as by Format and counts it in the budget; a
// text longer than MaxText ends the expression with an error (expr-lang turns the panic
// into one).
func toString(b *budget, v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	s, err := formatText(v)
	if err == nil {
		err = b.use(len(s))
	}
	if err != nil {
		panic(err)
	}
	return s
}

func today() time.Time {
	return record.DateOf(time.Now()).In(time.Local)
}

// isoWeekday returns 1 for Monday … 7 for Sunday.
func isoWeekday(t time.Time) int {
	if wd := t.Weekday(); wd != time.Sunday {
		return int(wd)
	}
	return 7
}

// diffDays counts the calendar days from a to b (negative if b is earlier).
func diffDays(a, b time.Time) int {
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(day(b).Sub(day(a)).Hours() / 24)
}

// MaxPadLength is the largest length padLeft and padRight fill up to, in characters
// (1 MiB). The memory budget of expr-lang does not count the text a function builds, so
// without a limit padLeft('x', 2000000000) would take gigabytes. Fixed-width lines of
// interfaces are a few thousand characters at most; the limit is far above that and
// keeps one call below a few MiB.
const MaxPadLength = 1 << 20

func pad(b *budget, name string, p []any, left bool) (any, error) {
	s := toString(b, p[0])
	n, err := toInt(p[1])
	if err != nil {
		return nil, err
	}
	if n > MaxPadLength {
		return nil, fmt.Errorf("%s: length %d is too large (at most %d)", name, n, MaxPadLength)
	}
	with := " "
	if len(p) > 2 {
		with = toString(b, p[2])
	}
	if with == "" {
		return nil, fmt.Errorf("the padding text must not be empty")
	}
	missing := n - utf8.RuneCountInString(s)
	if missing <= 0 {
		return s, nil
	}
	// The fill repeats the characters of with up to missing (a byte that is no UTF-8
	// becomes U+FFFD); its length is counted before the text is made. Whole repetitions
	// are copied in blocks: character by character, a fill of 1 Mi characters took long
	// enough to matter when an expression pads many texts (TestBudgetTotal).
	chars := []rune(with)
	unit, rest := string(chars), string(chars[:missing%len(chars)])
	times := missing / len(chars)
	size := len(s) + times*len(unit) + len(rest)
	if err := b.text(size); err != nil {
		return nil, err
	}
	var out strings.Builder
	out.Grow(size)
	if !left {
		out.WriteString(s)
	}
	// The repetitions double from the text already written (as strings.Repeat does, but
	// without a second text of the same size): Grow keeps the buffer in place.
	start, fill := out.Len(), times*len(unit)
	if times > 0 {
		out.WriteString(unit)
	}
	for done := len(unit); done < fill; {
		n := min(done, fill-done)
		out.WriteString(out.String()[start : start+n])
		done += n
	}
	out.WriteString(rest)
	if left {
		out.WriteString(s)
	}
	return out.String(), nil
}

func clamp(i, n int) int {
	return min(max(i, 0), n)
}

var umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")

// normalize replaces German umlauts and ß, and collapses white space (into one text,
// without a list of the words).
func normalize(s string) string {
	if strings.ContainsAny(s, "äöüÄÖÜß") {
		s = umlauts.Replace(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for word := range strings.FieldsFuncSeq(s, unicode.IsSpace) {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(word)
	}
	return b.String()
}

// isEmpty is true for nil, texts of only white space and empty lists or maps.
func isEmpty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map, reflect.Array:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// datePatterns are the pattern letters of formatDate and parseDate (as in Hop, Java and
// .NET) and their Go layouts; longer patterns first.
var datePatterns = []struct{ pattern, layout string }{
	{"yyyy", "2006"}, {"yy", "06"},
	{"MMMM", "January"}, {"MMM", "Jan"}, {"MM", "01"}, {"M", "1"},
	{"dd", "02"}, {"d", "2"},
	{"EEEE", "Monday"}, {"EEE", "Mon"},
	{"HH", "15"}, {"hh", "03"}, {"h", "3"},
	{"mm", "04"}, {"m", "4"},
	{"ss", "05"}, {"s", "5"},
	{"SSS", "000"},
	{"a", "PM"},
	{"XXX", "Z07:00"}, {"Z", "-0700"},
}

// maxDatePattern is the longest date pattern; real ones have a few dozen characters.
const maxDatePattern = 256

type dateToken struct {
	literal bool
	text    string // the literal text, or the Go layout of a pattern letter group
	letters string // the pattern letters, e.g. MM
}

// tokens splits a pattern like "dd.MM.yyyy 'at' HH:mm" into pattern letters (as Go
// layouts) and literal text. Text in single quotes is literal (” is a quote); letters
// outside quotes must be pattern letters, digits must be quoted. A pattern has at most
// maxDatePattern bytes: each character becomes a part, and a part like MMMM a longer text.
func tokens(pattern string) ([]dateToken, error) {
	if len(pattern) > maxDatePattern {
		return nil, fmt.Errorf("the date pattern is longer than %d characters", maxDatePattern)
	}
	var out []dateToken
	for i := 0; i < len(pattern); {
		c := pattern[i]
		switch {
		case c == '\'':
			end := strings.IndexByte(pattern[i+1:], '\'')
			if end < 0 {
				return nil, fmt.Errorf("date pattern %q: missing closing quote", pattern)
			}
			lit := pattern[i+1 : i+1+end]
			if end == 0 {
				lit = "'"
			}
			out = append(out, dateToken{literal: true, text: lit})
			i += end + 2
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			found := false
			for _, p := range datePatterns {
				if strings.HasPrefix(pattern[i:], p.pattern) {
					out = append(out, dateToken{text: p.layout, letters: p.pattern})
					i += len(p.pattern)
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("date pattern %q: unknown letter %q (use yyyy, MM, dd, HH, mm, ss …; text in 'quotes')", pattern, c)
			}
		case c >= '0' && c <= '9':
			return nil, fmt.Errorf("date pattern %q: digits must be in 'quotes'", pattern)
		default:
			out = append(out, dateToken{literal: true, text: string(c)})
			i++
		}
	}
	return out, nil
}

// DatePart is a part of a date pattern: pattern letters like MM, or literal text.
type DatePart struct {
	Letters string // e.g. yyyy, MM, HH; empty for literal text
	Text    string // the literal text
}

// DateParts splits a date pattern like "dd.MM.yyyy 'at' HH:mm" into its parts, with the
// rules of FormatDate (for excel.output, which translates them into Excel codes).
func DateParts(pattern string) ([]DatePart, error) {
	toks, err := tokens(pattern)
	if err != nil {
		return nil, err
	}
	parts := make([]DatePart, len(toks))
	for i, t := range toks {
		if t.literal {
			parts[i] = DatePart{Text: t.text}
		} else {
			parts[i] = DatePart{Letters: t.letters}
		}
	}
	return parts, nil
}

// FormatDate formats t with a pattern like "yyyy-MM-dd".
func FormatDate(t time.Time, pattern string) (string, error) {
	p, err := compileDatePattern(pattern)
	if err != nil {
		return "", err
	}
	b := make([]byte, 0, 64)
	for _, tok := range p.tokens {
		if tok.literal {
			b = append(b, tok.text...)
		} else {
			b = t.AppendFormat(b, tok.text)
		}
	}
	return string(b), nil
}

// datePattern is a pattern read once: its parts for FormatDate and, for ParseDate, the Go
// layout or the reason why it cannot be read back. It is shared and never changed.
type datePattern struct {
	tokens    []dateToken
	layout    string
	layoutErr error
}

// maxDatePatterns limits the patterns kept: a project uses a few, but an expression can
// build one from the data of each record.
const maxDatePatterns = 256

var compiledDates = struct {
	sync.RWMutex
	byPattern map[string]*datePattern
}{byPattern: map[string]*datePattern{}}

// compileDatePattern reads a pattern, or returns it from the last times: formatDate,
// parseDate and the formats of fields use the same few patterns for each record.
func compileDatePattern(pattern string) (*datePattern, error) {
	compiledDates.RLock()
	p := compiledDates.byPattern[pattern]
	compiledDates.RUnlock()
	if p != nil {
		return p, nil
	}
	toks, err := tokens(pattern)
	if err != nil {
		return nil, err
	}
	p = &datePattern{tokens: toks}
	p.layout, p.layoutErr = parseLayout(pattern, toks)
	compiledDates.Lock()
	defer compiledDates.Unlock()
	if len(compiledDates.byPattern) >= maxDatePatterns {
		clear(compiledDates.byPattern)
	}
	compiledDates.byPattern[strings.Clone(pattern)] = p
	return p, nil
}

// parseLayout is the Go layout that reads the parts of a pattern back.
func parseLayout(pattern string, toks []dateToken) (string, error) {
	var b strings.Builder
	for _, tok := range toks {
		if tok.literal {
			if strings.ContainsAny(tok.text, "0123456789") || slices.ContainsFunc(goLayoutWords, func(w string) bool { return strings.Contains(tok.text, w) }) {
				return "", fmt.Errorf("date pattern %q: the text %q cannot be read back", pattern, tok.text)
			}
		}
		b.WriteString(tok.text)
	}
	return b.String(), nil
}

// goLayoutWords are parts of Go layouts that literal text must not contain when parsing.
var goLayoutWords = []string{"Jan", "Mon", "MST", "PM", "pm", "_"}

// ParseDate reads s with a pattern like "dd.MM.yyyy"; without a time zone in the
// pattern, the local time zone applies.
func ParseDate(s, pattern string) (time.Time, error) {
	p, err := compileDatePattern(pattern)
	if err != nil {
		return time.Time{}, err
	}
	if p.layoutErr != nil {
		return time.Time{}, p.layoutErr
	}
	t, err := record.ParseLocal(p.layout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parseDate: %q does not match the pattern %q", brief(s), pattern)
	}
	return t, nil
}

// trimSeparators removes separators at the end, but keeps a root ("/", "\\", "C:\\").
func trimSeparators(p string) string {
	for len(p) > 1 && strings.ContainsRune(`/\`, rune(p[len(p)-1])) && (len(p) != 3 || p[1] != ':') {
		p = p[:len(p)-1]
	}
	return p
}

// baseName is the last part of a path: "orders.zip" for "Exports\\2026\\orders.zip" or
// "https://h/a/orders.zip".
func baseName(p string) string {
	p = trimSeparators(p)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 && len(p) > 1 {
		return p[i+1:]
	}
	return p
}

// dirName is the path without its last part, without a separator at the end, except for
// a root: "Exports" for "Exports/orders.zip", "/" for "/orders.zip", "" for "orders.zip".
func dirName(p string) string {
	p = trimSeparators(p)
	i := strings.LastIndexAny(p, `/\`)
	switch {
	case i < 0:
		return ""
	case i == 0:
		return p[:1]
	case i == 2 && p[1] == ':':
		return p[:3] // C:\
	}
	return trimSeparators(p[:i])
}

// extOf is the ending of the last part with its dot: ".zip"; "" without one and for names
// that only start with a dot (".env").
func extOf(p string) string {
	b := baseName(p)
	if i := strings.LastIndexByte(b, '.'); i > 0 {
		return b[i:]
	}
	return ""
}
