package yamledit

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// NoteEdit changes a note on the canvas (E41); each note at most once per edit.
type NoteEdit struct {
	// Op is add (at the end of the list), set or delete.
	Op string `json:"op"`
	// Index is the note in the list as it was before the edit (set, delete).
	Index int `json:"index"`
	// Fields are the fields of the new note or those to change: x, y, width, height,
	// style and text; null removes width, height or style.
	Fields map[string]any `json:"fields,omitempty"`
}

// noteFields are the fields of a note in the order of the format.
var noteFields = []string{"x", "y", "width", "height", "style", "text"}

// checkNotes checks the changes of notes and their number after the edit.
func (e *editor) checkNotes() error {
	seen, n := map[int]bool{}, len(e.d.notes)
	for _, ne := range e.edit.Notes {
		if ne.Op == "add" {
			n++
		} else {
			if ne.Index < 0 || ne.Index >= len(e.d.notes) || seen[ne.Index] {
				return fmt.Errorf("cannot change note #%d: it does not exist or is changed twice", ne.Index+1)
			}
			seen[ne.Index] = true
		}
		switch ne.Op {
		case "add", "set":
			if err := checkNoteFields(ne); err != nil {
				return err
			}
		case "delete":
			n--
		default:
			return fmt.Errorf("unknown change %q of a note (add, set or delete)", ne.Op)
		}
	}
	if n > model.MaxNotes && n > len(e.d.notes) {
		return fmt.Errorf("a file can have at most %d notes", model.MaxNotes)
	}
	return nil
}

// checkNoteFields checks the fields set; what is wrong elsewhere in the note stays as it is.
func checkNoteFields(ne NoteEdit) error {
	var n model.Note
	for _, f := range slices.Sorted(maps.Keys(ne.Fields)) {
		v := ne.Fields[f]
		if v == nil && ne.Op == "set" && (f == "width" || f == "height" || f == "style") {
			continue
		}
		num, isNum := v.(float64)
		text, isText := v.(string)
		ok := isNum
		switch f {
		case "x":
			n.X = num
		case "y":
			n.Y = num
		case "width":
			n.Width, ok = num, isNum && num != 0
		case "height":
			n.Height, ok = num, isNum && num != 0
		case "style":
			n.Style, ok = text, isText && text != ""
		case "text":
			n.Text, ok = text, isText
		default:
			return fmt.Errorf("a note has no field %q (%s)", f, strings.Join(noteFields, ", "))
		}
		if !ok {
			return fmt.Errorf("cannot change a note: invalid value for %s", f)
		}
	}
	if _, msg := model.CheckNote(n); msg != "" {
		return fmt.Errorf("cannot change a note: %s", msg)
	}
	return nil
}

// notes applies the changes of notes, after everything else: they stand at the end of the file.
func (e *editor) notes() error {
	if len(e.edit.Notes) == 0 {
		return nil
	}
	items := seqValues(valueOf(e.top, "notes"))
	var added [][]string
	deleted := 0
	for _, ne := range e.edit.Notes {
		switch ne.Op {
		case "add":
			lines, err := noteLines(ne.Fields)
			if err != nil {
				return err
			}
			added = append(added, lines)
		case "delete":
			deleted++
		case "set":
			if err := e.setNote(items[ne.Index], e.d.notes[ne.Index], ne.Fields); err != nil {
				return fmt.Errorf("cannot change note #%d: %w", ne.Index+1, err)
			}
		}
	}
	if deleted > 0 && deleted == len(items) {
		key := keyOf(e.top, "notes") // no empty "notes:" is left behind
		if len(added) == 0 {
			e.remove(key)
		} else {
			e.replace(key, append([]string{"notes:"}, itemLines("  ", added)...)...)
		}
		return nil
	}
	for _, ne := range e.edit.Notes {
		if ne.Op == "delete" {
			if err := e.removeItem(items[ne.Index], "note"); err != nil {
				return err
			}
		}
	}
	if len(added) == 0 {
		return nil
	}
	return e.appendItems("notes", added)
}

// setNote changes the fields of a note in place. A note in braces, or one whose first line
// goes away, is written anew.
func (e *editor) setNote(item ast.Node, old model.Note, fields map[string]any) error {
	start := minLine(item)
	line := e.lines[start-1]
	indent := leadingSpace(line)
	if !strings.HasPrefix(line[len(indent):], "- ") {
		return fmt.Errorf("it shares a line with others; change it in the YAML file")
	}
	es := entries(item)
	m, flow := item.(*ast.MappingNode)
	anew := flow && m.IsFlowStyle || len(es) == 0
	for f, v := range fields {
		anew = anew || v == nil && keyOf(es, f) == es[0]
	}
	if anew {
		lines, err := noteLines(merged(old, fields))
		if err != nil {
			return err
		}
		e.replace(item, itemLines(indent, [][]string{lines})...)
		return nil
	}
	// New fields stand before the text, which can be long.
	after := maxLine(item)
	if i := slices.IndexFunc(es, func(en *ast.MappingValueNode) bool { return en == keyOf(es, "text") }); i > 0 {
		after = maxLine(es[i-1])
	}
	column := strings.Repeat(" ", es[0].Key.GetToken().Position.Column-1)
	for _, f := range noteFields {
		v, ok := fields[f]
		if !ok {
			continue
		}
		if err := e.setEntry(keyOf(es, f), after, column, f, v); err != nil {
			return err
		}
	}
	return nil
}

// merged are the fields of a note after a change.
func merged(n model.Note, fields map[string]any) map[string]any {
	out := noteMap(n)
	maps.Copy(out, fields)
	return out
}

func noteMap(n model.Note) map[string]any {
	out := map[string]any{"x": n.X, "y": n.Y, "text": n.Text}
	if n.Width != 0 {
		out["width"] = n.Width
	}
	if n.Height != 0 {
		out["height"] = n.Height
	}
	if n.Style != "" {
		out["style"] = n.Style
	}
	return out
}

// noteLines writes a note as the lines of a list item without "- ".
func noteLines(fields map[string]any) ([]string, error) {
	var out []string
	for _, f := range noteFields {
		v := fields[f]
		switch {
		case v == nil && (f == "x" || f == "y"):
			v = 0.0
		case v == nil && f == "text":
			v = ""
		case v == nil:
			continue
		}
		lines, err := entryLines("", f, v)
		if err != nil {
			return nil, err
		}
		out = append(out, lines...)
	}
	return out, nil
}
