package model

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits of the notes of a file: they are shown on the canvas all at once.
const (
	MaxNotes     = 100
	MaxNoteText  = 4000
	MinNoteSize  = 40
	MaxNoteSize  = 4000
	NoteInfo     = "info"
	NoteWarning  = "warning"
	DefNoteWidth = 240
)

// NoteStyles are the values of the field style; without it a note is plain.
var NoteStyles = []string{NoteInfo, NoteWarning}

// Note explains something on the editor canvas (E41); it has no effect on execution.
type Note struct {
	X float64 `yaml:"x" json:"x" doc:"Position on the canvas in pixels: left edge"`
	Y float64 `yaml:"y" json:"y" doc:"Position on the canvas in pixels: top edge"`
	// Width and Height are in pixels.
	Width  float64 `yaml:"width,omitempty" json:"width,omitempty" doc:"Width in pixels; empty: 240"`
	Height float64 `yaml:"height,omitempty" json:"height,omitempty" doc:"Height in pixels; empty: as the text needs"`
	Style  string  `yaml:"style,omitempty" json:"style,omitempty" doc:"Look of the note; empty: plain" schema:"enum=info|warning"`
	Text   string  `yaml:"text" json:"text" doc:"Text in Markdown, without HTML"`
}

// CheckNote returns what is wrong with a note: the field and a message, or "" and "".
func CheckNote(n Note) (field, msg string) {
	size := func(v float64) bool { return v == 0 || (v >= MinNoteSize && v <= MaxNoteSize) }
	switch {
	case !size(n.Width):
		return "width", fmt.Sprintf("invalid width %v (%d to %d pixels)", n.Width, MinNoteSize, MaxNoteSize)
	case !size(n.Height):
		return "height", fmt.Sprintf("invalid height %v (%d to %d pixels)", n.Height, MinNoteSize, MaxNoteSize)
	case n.Style != "" && !slices.Contains(NoteStyles, n.Style):
		return "style", fmt.Sprintf("unknown style %q (expected %s)", n.Style, strings.Join(NoteStyles, ", "))
	case utf8.RuneCountInString(n.Text) > MaxNoteText:
		return "text", fmt.Sprintf("the text is too long (more than %d characters); put it into a document of the project and link to it", MaxNoteText)
	}
	return "", ""
}

// checkNotes checks the format of the notes of a file.
func checkNotes(s *source, notes []Note) Errors {
	var errs Errors
	if len(notes) > MaxNotes {
		errs = append(errs, s.errorf(fmt.Sprintf("$.notes[%d]", MaxNotes), "too many notes (more than %d)", MaxNotes))
	}
	for i, n := range notes {
		if field, msg := CheckNote(n); field != "" {
			errs = append(errs, s.errorf(fmt.Sprintf("$.notes[%d].%s", i, field), "note #%d: %s", i+1, msg))
		}
	}
	return errs
}
