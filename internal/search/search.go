// Package search finds text in the files of a project for the editor (E28, mockup
// design/mockups/e28-search.html): plain text or a regular expression (RE2), optionally
// case-sensitive or as a whole word, in the text files of the project, with a filter of
// globs and limits for the size of a file, the matches, the files and the time.
package search

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/textenc"
)

// Options of a search.
type Options struct {
	// Query is the text or, with Regex, the regular expression.
	Query string
	// CaseSensitive compares letters exactly; otherwise upper and lower case are the same.
	CaseSensitive bool
	// Word finds the query only as a whole word.
	Word bool
	// Regex reads the query as a regular expression (RE2 syntax of Go).
	Regex bool
	// Files filters the files by globs, separated by commas; "!" excludes (see Filter).
	Files string
}

// Limits of a search; a search stops at the first one reached and reports Truncated.
type Limits struct {
	// FileSize is the largest file searched, in bytes; larger files are skipped.
	FileSize int64
	// Matches is the most matches returned.
	Matches int
	// Files is the most files with matches returned.
	Files int
	// LineLength is the most characters (UTF-16) of a line returned around its matches.
	LineLength int
}

// DefaultLimits are the limits of the editor (decision for mockup E28).
var DefaultLimits = Limits{FileSize: 1 << 20, Matches: 1000, Files: 200, LineLength: 240}

// MaxQuery is the longest query in bytes.
const MaxQuery = 1000

// Line is a line with matches. Text is the line or, for a long line, the part around
// its matches; Offset is the position of Text in the line. Positions count UTF-16 code
// units from 0, as strings in the browser do; Ranges are [from, to) within Text.
type Line struct {
	Line   int      `json:"line"`
	Text   string   `json:"text"`
	Offset int      `json:"offset,omitempty"`
	Ranges [][2]int `json:"ranges"`
}

// File is a file with matches.
type File struct {
	Path    string `json:"path"`
	Matches int    `json:"matches"`
	Lines   []Line `json:"lines"`
}

// Result of a search.
type Result struct {
	Files   []File `json:"files"`
	Matches int    `json:"matches"`
	// Searched counts the files searched.
	Searched int `json:"searched"`
	// Truncated tells that a limit stopped the search: more matches may exist.
	Truncated bool `json:"truncated,omitempty"`
}

// ErrQuery is a query that cannot be searched, e.g. an invalid regular expression;
// the message is for the user.
type ErrQuery struct{ Msg string }

func (e *ErrQuery) Error() string { return e.Msg }

// Compile turns the options into a regular expression.
func Compile(o Options) (*regexp.Regexp, error) {
	switch {
	case o.Query == "":
		return nil, &ErrQuery{"the search text is empty"}
	case len(o.Query) > MaxQuery:
		return nil, &ErrQuery{fmt.Sprintf("the search text is too long (at most %d characters)", MaxQuery)}
	case strings.ContainsAny(o.Query, "\n\r"):
		return nil, &ErrQuery{"the search text must be a single line"}
	}
	expr := o.Query
	if !o.Regex {
		expr = regexp.QuoteMeta(expr)
	}
	if o.Word {
		expr = `\b(?:` + expr + `)\b`
	}
	if !o.CaseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		if se, ok := errors.AsType[*syntax.Error](err); ok {
			return nil, &ErrQuery{fmt.Sprintf("invalid regular expression: %s", se.Code)}
		}
		return nil, &ErrQuery{"invalid regular expression"}
	}
	return re, nil
}

// Search searches the text files of fsys, which is the project folder, in the order of
// fs.WalkDir. Hidden files and folders, symbolic links and binary files are left out.
// ctx ends the search early (e.g. a time limit); the result then counts as truncated.
func Search(ctx context.Context, fsys fs.FS, o Options, lim Limits) (Result, error) {
	re, err := Compile(o)
	if err != nil {
		return Result{}, err
	}
	filter, err := ParseFilter(o.Files)
	if err != nil {
		return Result{}, err
	}
	res := Result{Files: []File{}}
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // an unreadable folder is skipped
		}
		if ctx.Err() != nil {
			res.Truncated = true
			return fs.SkipAll
		}
		if p != "." && (strings.HasPrefix(d.Name(), ".") || d.Type()&fs.ModeSymlink != 0) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || binaryName(p) || !filter.Match(p) {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > lim.FileSize {
			return nil //nolint:nilerr // skipped: unreadable or too large
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil //nolint:nilerr // skipped, see above
		}
		text, ok := decode(data)
		if !ok {
			return nil
		}
		res.Searched++
		if f, full := searchFile(p, text, re, lim, lim.Matches-res.Matches); f.Matches > 0 {
			res.Files = append(res.Files, f)
			res.Matches += f.Matches
			if full || res.Matches >= lim.Matches || len(res.Files) >= lim.Files {
				res.Truncated = true
				return fs.SkipAll
			}
		}
		return nil
	})
	if errors.Is(err, fs.SkipAll) {
		err = nil
	}
	return res, err
}

// searchFile finds at most room matches in the text of one file; full tells that it
// stopped at room.
func searchFile(p, text string, re *regexp.Regexp, lim Limits, room int) (File, bool) {
	f := File{Path: p}
	no := 0
	for len(text) > 0 {
		no++
		line := text
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			line, text = text[:i], text[i+1:]
		} else {
			text = ""
		}
		line = strings.TrimSuffix(line, "\r")
		found := re.FindAllStringIndex(line, room-f.Matches)
		found = nonEmpty(found)
		if len(found) == 0 {
			continue
		}
		f.Lines = append(f.Lines, cut(no, line, found, lim.LineLength))
		f.Matches += len(found)
		if f.Matches >= room {
			return f, true
		}
	}
	return f, false
}

// nonEmpty drops empty matches, e.g. of "a*" between letters: they mark nothing.
func nonEmpty(found [][]int) [][]int {
	out := found[:0]
	for _, m := range found {
		if m[1] > m[0] {
			out = append(out, m)
		}
	}
	return out
}

// cut returns the line with its matches in UTF-16 positions; a long line is cut to
// about max characters, starting a little before the first match.
func cut(no int, line string, found [][]int, maxLen int) Line {
	// Byte offsets to UTF-16 positions.
	pos := func(b int) int { return utf16Len(line[:b]) }
	l := Line{Line: no, Text: line}
	from := 0
	total := utf16Len(line)
	if total > maxLen {
		first := pos(found[0][0])
		from = max(0, first-maxLen/6)
		l.Offset = from
		l.Text = sliceUTF16(line, from, from+maxLen)
	}
	end := from + utf16Len(l.Text)
	for _, m := range found {
		a, b := pos(m[0]), pos(m[1])
		if a >= end {
			break
		}
		l.Ranges = append(l.Ranges, [2]int{a - from, min(b, end) - from})
	}
	return l
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// sliceUTF16 returns the part of s from UTF-16 position a to b, without cutting a
// character in two.
func sliceUTF16(s string, a, b int) string {
	start, n := -1, 0
	for i, r := range s {
		if n >= a && start < 0 {
			start = i
		}
		if n >= b {
			return s[start:i]
		}
		n += utf16.RuneLen(r)
	}
	if start < 0 {
		return ""
	}
	return s[start:]
}

// binaryName are files that are never text (programs, archives, databases, office documents).
func binaryName(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".exe", ".dll", ".so", ".dylib", ".bin", ".msi", ".com", ".sys",
		".zip", ".7z", ".gz", ".tgz", ".tar", ".rar", ".jar", ".class", ".pyc",
		".db", ".sqlite", ".sqlite3", ".mdb", ".accdb",
		".xlsx", ".xls", ".xlsm", ".docx", ".doc", ".pptx", ".pdf",
		".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".bmp":
		return true
	}
	return false
}

// decode returns the text of a file as the editor reads it: UTF-8 with or without byte
// order mark, UTF-16 with byte order mark, otherwise Windows-1252. ok is false for
// binary content (a NUL byte).
func decode(data []byte) (string, bool) {
	enc := textenc.Auto
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
	case bytes.IndexByte(data, 0) >= 0:
		return "", false
	case !utf8.Valid(data):
		enc = textenc.Windows1252
	}
	r, err := textenc.Decoder(bytes.NewReader(data), enc)
	if err != nil {
		return "", false
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return "", false
	}
	return string(out), true
}
