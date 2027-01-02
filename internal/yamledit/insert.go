package yamledit

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// NewField is a field the reference of the editor inserts into a file (E18b) for the user
// to fill in: at the top level or below Parent (e.g. with or with.auth.hmac).
type NewField struct {
	Parent string `json:"parent"`
	Key    string `json:"key"`
	// Text is the value as written in YAML, on one line; it may be empty.
	Text string `json:"text"`
	// Block is map or list for a field with entries below it instead of Text.
	Block string `json:"block,omitempty"`
}

// InsertedField is the text of a file with a new field and the part of it to select: the
// value, or the place to type the first entry. Line starts at 1, the columns From and To
// at 0; they count as the editor does (UTF-16).
type InsertedField struct {
	Content string `json:"content"`
	Line    int    `json:"line"`
	From    int    `json:"from"`
	To      int    `json:"to"`
}

// maxParents is how deep below the top level InsertField inserts.
const maxParents = 8

// InsertField adds a field to the text of a file: at the end of the file, or as the last
// entry of its parent, which is created if missing. Only the lines concerned change, as with
// EditFile. A field that is already there stays; its line is selected.
func InsertField(name string, data []byte, f NewField) (InsertedField, error) {
	path, err := f.path()
	if err != nil {
		return InsertedField{}, err
	}
	t, err := openText(name, data)
	if err != nil {
		return InsertedField{}, err
	}
	if len(t.top) == 0 && t.hasContent() {
		return InsertedField{}, errors.New("the file has no fields a new one could be added to")
	}
	ins, err := t.insertField(path, f)
	if err != nil {
		return InsertedField{}, err
	}
	if len(t.edits) == 0 {
		ins.Content = string(data)
		return ins, nil
	}
	out, err := t.text(name)
	ins.Content = string(out)
	return ins, err
}

// path returns the keys from the top level to the field.
func (f NewField) path() ([]string, error) {
	path := []string{f.Key}
	if f.Parent != "" {
		path = append(strings.Split(f.Parent, "."), f.Key)
	}
	if len(path) > maxParents+1 {
		return nil, fmt.Errorf("the field %q is too deep in the file", f.Key)
	}
	for _, k := range path {
		if !configKeyPattern.MatchString(k) {
			return nil, fmt.Errorf("invalid name of a field: %q", k)
		}
	}
	if strings.ContainsAny(f.Text, "\r\n") {
		return nil, fmt.Errorf("the value of %q must be on one line", f.Key)
	}
	if f.Block != "" && f.Block != "map" && f.Block != "list" {
		return nil, fmt.Errorf("unknown block %q: expected map or list", f.Block)
	}
	return path, nil
}

// insertField goes down the path as far as the file has it and adds the rest there.
func (e *editor) insertField(path []string, f NewField) (InsertedField, error) {
	es, indent := e.top, ""
	if len(es) > 0 {
		indent = indentOf(es[0])
	}
	after := len(e.lines)
	e.atEnd = true
	for i, k := range path {
		entry := keyOf(es, k)
		if entry == nil {
			return e.insertLines(after, indent, path[i:], f), nil
		}
		if i == len(path)-1 {
			line := minLine(entry)
			end := columns(e.lines[line-1])
			return InsertedField{Line: line, From: end, To: end}, nil
		}
		if m, ok := entry.Value.(*ast.MappingNode); ok && m.IsFlowStyle {
			if keyOf(m.Values, path[i+1]) == nil {
				return e.insertFlow(m, k, path[i+1:], f)
			}
		} else if _, empty := entry.Value.(*ast.NullNode); !empty && entry.Value != nil && len(entries(entry.Value)) == 0 {
			return InsertedField{}, fmt.Errorf("%q has a value; a field cannot be added below it", k)
		}
		es, indent, after = entries(entry.Value), indent+"  ", maxLine(entry)
		if len(es) > 0 {
			indent = indentOf(es[0])
		}
	}
	return InsertedField{}, nil // not reached: the last key returns above
}

// insertLines writes the field and its missing parents (path) after the given line.
func (e *editor) insertLines(after int, indent string, path []string, f NewField) InsertedField {
	var lines []string
	for _, k := range path {
		lines = append(lines, indent+k+":")
		indent += "  "
	}
	from, to := 0, 0
	switch f.Block {
	case "":
		last := len(lines) - 1
		lines[last] += " "
		from, to = selection(lines[last], f.Text)
		lines[last] += f.Text
	case "list":
		indent += "- "
		fallthrough
	default:
		lines = append(lines, indent)
		from = columns(indent)
		to = from
	}
	e.insert(after+1, lines...)
	return InsertedField{Line: after + len(lines), From: from, To: to}
}

// insertFlow writes the field and its missing parents (path) before the closing bracket of
// the mapping m of key, e.g. with: { a: 1 }.
func (e *editor) insertFlow(m *ast.MappingNode, key string, path []string, f NewField) (InsertedField, error) {
	n := minLine(m)
	line := []rune(e.lines[n-1])
	end := -1
	if m.End != nil && m.End.Position != nil {
		end = m.End.Position.Column - 1
	}
	if maxLine(m) != n || end < 0 || end >= len(line) || line[end] != '}' {
		return InsertedField{}, fmt.Errorf("%q is written as { … } over several lines; add the field in the text", key)
	}
	before := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(string(line[:end]), " \t"), ","), " \t")
	if !strings.HasSuffix(before, "{") {
		before += ","
	}
	before += " " + strings.Join(path, ": { ") + ": "
	text := map[string]string{"": f.Text, "map": "{}", "list": "[]"}[f.Block]
	from, to := selection(before, text)
	closing := strings.Repeat(" }", len(path))
	e.edits = append(e.edits, lineEdit{start: n, end: n, lines: []string{before + text + closing + string(line[end+1:])}})
	return InsertedField{Line: n, From: from, To: to}, nil
}

// selection returns the columns of text written after before; for an empty text, map or
// list the place between its quotes or brackets.
func selection(before, text string) (from, to int) {
	from = columns(before)
	switch text {
	case `""`, "{}", "[]":
		return from + 1, from + 1
	}
	return from, from + columns(text)
}

// columns is the length of a text as the editor counts it.
func columns(s string) int { return len(utf16.Encode([]rune(s))) }

// indentOf is the indentation of the keys of a block mapping, by its first entry.
func indentOf(entry *ast.MappingValueNode) string {
	return strings.Repeat(" ", entry.Key.GetToken().Position.Column-1)
}

// fileText is the text of a file to edit, with its line ends.
type fileText struct {
	*editor
	eol string
	// newline says whether the text ends with a line end.
	newline bool
}

// openText reads the text of a file to edit its lines; it must be readable YAML.
func openText(name string, data []byte) (*fileText, error) {
	text := string(data)
	t := &fileText{eol: "\n"}
	if strings.Contains(text, "\r\n") {
		t.eol = "\r\n"
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if err := checkLineEnds(text); err != nil {
		return nil, err
	}
	t.newline = strings.HasSuffix(text, "\n")
	t.editor = &editor{}
	if text != "" {
		t.lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	if !t.hasContent() {
		return t, nil // nothing to read; InsertField can still add the first field
	}
	body, err := model.ParseYAML(name, []byte(text))
	if err != nil {
		return nil, err
	}
	t.top = entries(body)
	return t, nil
}

// hasContent says whether the text has more than comments and empty lines.
func (t *fileText) hasContent() bool {
	for _, l := range t.lines {
		if l = strings.TrimSpace(l); l != "" && l != "---" && !strings.HasPrefix(l, "#") {
			return true
		}
	}
	return false
}

// text returns the text with the edits applied, after checking that it still reads.
func (t *fileText) text(name string) ([]byte, error) {
	res := strings.Join(applyLineEdits(t.lines, t.edits), t.eol)
	if t.newline || t.atEnd {
		res += t.eol
	}
	if _, err := model.ParseYAML(name, []byte(strings.ReplaceAll(res, "\r\n", "\n"))); err != nil {
		return nil, fmt.Errorf("the edit could not be applied to %s: %w", name, err)
	}
	return []byte(res), nil
}
