// Package yamledit changes the files of a project for the editor line by line, so that
// comments, order and formatting stay: the canvas of workflows and pipelines, lists of
// entries, the forms of connections, triggers, environments and project.yaml, and
// copying and pasting nodes. The files are read with package model.
package yamledit

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// WorkflowEdit describes changes made on the editor's canvas (roadmap E6a, E6b).
type WorkflowEdit struct {
	// Move sets the canvas position of actions (layout block, pixels, top-left corner).
	Move map[string]model.Point `json:"move,omitempty"`
	// Delete removes actions together with their links and layout entries.
	Delete []string `json:"delete,omitempty"`
	// Add appends new actions (without configuration); Move can give their positions.
	Add []NewAction `json:"add,omitempty"`
	// Rename changes action ids (old → new) in the action, its links and the layout.
	// It cannot be combined with other changes.
	Rename map[string]string `json:"rename,omitempty"`
	// AddLinks appends links.
	AddLinks []model.Link `json:"addLinks,omitempty"`
	// DeleteLinks removes links by their index in the list of links.
	DeleteLinks []int `json:"deleteLinks,omitempty"`
	// UpdateLinks changes the condition of links.
	UpdateLinks []LinkUpdate `json:"updateLinks,omitempty"`
	// Set changes fields of actions (properties panel, E7a); at most one per action.
	Set []SetField `json:"set,omitempty"`
	// SetWorkflow changes a field of the workflow itself (E7b); at most one.
	SetWorkflow []WorkflowField `json:"setWorkflow,omitempty"`
	// Entries changes a parameter or an output (E7c); at most one.
	Entries []EntryEdit `json:"entries,omitempty"`
	// Notes changes the notes on the canvas (E41).
	Notes []NoteEdit `json:"notes,omitempty"`
}

// SetField sets a field of an action to a value; a nil value removes the field.
type SetField struct {
	ID string `json:"id"`
	// Field is one of description, timeout, continueOnError, join, joinTimeout,
	// retry.attempts, retry.backoff, retry.strategy, forEach, parallel, continueOnEntryError or
	// with.<name>.
	Field string `json:"field"`
	// Value is a text, a number or true/false.
	Value any `json:"value"`
	// Map sets a field of the configuration to a mapping of texts instead (e.g.
	// with.params), in this order; Value must then be nil.
	Map []KeyValue `json:"map,omitempty"`
	// List sets a field of the configuration to a list of mappings instead, each written
	// on one line, e.g. with.fields as "- { name: kdnr, type: int }" (S46); Value and
	// Map must then be nil.
	List [][]KeyValue `json:"list,omitempty"`
	// Texts sets a field of the configuration to a list of texts, written as
	// "[a, b]", e.g. groupBy of core.group-by (E14); Value, Map and List must then be nil.
	Texts []string `json:"texts,omitempty"`
}

var (
	settableFields = map[string]bool{
		"description": true, "timeout": true, "continueOnError": true, "join": true, "joinTimeout": true,
		"retry.attempts": true, "retry.backoff": true, "retry.strategy": true,
		"forEach": true, "parallel": true, "continueOnEntryError": true,
	}
	configKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// NewAction is an action added on the canvas.
type NewAction struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// LinkUpdate changes the link with the given index; fields that are not given stay as they are.
type LinkUpdate struct {
	Index int `json:"index"`
	// When is "success", "failure", "always" or an expression "{{ … }}"; "success" removes the field.
	When *string `json:"when,omitempty"`
	// Loop marks a link back to an earlier action.
	Loop *bool `json:"loop,omitempty"`
	// Disabled keeps the link in the file but never follows it.
	Disabled *bool `json:"disabled,omitempty"`
}

// WorkflowField sets a field of the workflow itself; a nil value removes it.
type WorkflowField struct {
	// Field is one of name, description, settings.timeout or settings.maxConcurrentRuns.
	Field string `json:"field"`
	Value any    `json:"value"`
}

// EditWorkflow applies an edit to the text of a workflow file and returns the new text.
// Only the lines concerned are changed: comments, order, quoting and formatting of
// everything else stay as they are, so that a saved file gives a small Git diff.
// The workflow must be readable (no syntax errors, wrong types or unknown fields).
func EditWorkflow(name string, data []byte, edit WorkflowEdit) ([]byte, error) {
	return editText(name, data, func(text []byte) (*graphDoc, *graphEdit, error) {
		d, w, err := workflowDoc(name, text)
		if d == nil {
			return nil, nil, err
		}
		g, err := workflowEdit(edit, w.Links)
		return d, g, err
	})
}

// workflowEdit translates an edit of a workflow or of the content of a composite action
// with the links of the file.
func workflowEdit(edit WorkflowEdit, links []model.Link) (*graphEdit, error) {
	g := &graphEdit{Move: edit.Move, Delete: edit.Delete, Add: edit.Add, Rename: edit.Rename,
		DeleteLinks: edit.DeleteLinks, Set: edit.Set, SetDoc: edit.SetWorkflow, Entries: edit.Entries, Notes: edit.Notes}
	for _, l := range edit.AddLinks {
		if err := checkWhen(l.When); err != nil {
			return nil, fmt.Errorf("cannot add link from %q to %q: %w", l.From, l.To, err)
		}
		g.AddLinks = append(g.AddLinks, workflowLinkItem(l))
	}
	if len(edit.UpdateLinks) > 0 {
		g.UpdateLinks = map[int]linkItem{}
	}
	changed := map[int]model.Link{} // several updates of one link add up
	for _, u := range edit.UpdateLinks {
		if u.Index < 0 || u.Index >= len(links) {
			return nil, fmt.Errorf("cannot change link #%d: it does not exist", u.Index+1)
		}
		l, ok := changed[u.Index]
		if !ok {
			l = links[u.Index]
		}
		if u.When != nil {
			if err := checkWhen(*u.When); err != nil {
				return nil, fmt.Errorf("cannot change link #%d: %w", u.Index+1, err)
			}
			l.When = *u.When
		}
		if u.Loop != nil {
			l.Loop = *u.Loop
		}
		if u.Disabled != nil {
			l.Disabled = *u.Disabled
		}
		changed[u.Index] = l
		g.UpdateLinks[u.Index] = workflowLinkItem(l)
	}
	return g, nil
}

// workflowDoc reads a workflow for the line editor. Field errors (e.g. an invalid
// duration) do not prevent editing; they are fixed by editing.
func workflowDoc(name string, text []byte) (*graphDoc, *model.Workflow, error) {
	if err := checkLineEnds(string(text)); err != nil {
		return nil, nil, err
	}
	w, err := model.ReadWorkflow(name, text)
	if w == nil {
		return nil, nil, err
	}
	d := &graphDoc{noun: "action", docNoun: "workflow", stepsKey: "actions", body: w.Body(),
		stepFields: settableFields, docFields: workflowFields,
		lists:  map[string]int{"parameters": len(w.Parameters), "outputs": len(w.Outputs)},
		params: w.Parameters, outputs: w.Outputs, notes: w.Notes}
	for _, a := range w.Actions {
		d.steps = append(d.steps, a.ID)
	}
	for _, l := range w.Links {
		d.links = append(d.links, linkRef{l.From, l.To})
	}
	return d, w, nil
}

// workflowLinkItem writes a workflow link; "success" is the default and left out.
func workflowLinkItem(l model.Link) linkItem {
	item := linkItem{From: l.From, To: l.To}
	if l.When != "" && l.When != "success" {
		item.Fields = append(item.Fields, [2]string{"when", yamlScalar(l.When)})
	}
	if l.Loop {
		item.Fields = append(item.Fields, [2]string{"loop", "true"})
	}
	if l.Disabled {
		item.Fields = append(item.Fields, [2]string{"disabled", "true"})
	}
	return item
}

// graphDoc is what the line editor needs to know of a workflow or a pipeline: its
// steps (actions or transforms) and links in the order of the file.
type graphDoc struct {
	noun     string // "action" or "transform", for messages
	docNoun  string // "workflow" or "pipeline"
	stepsKey string // "actions" or "transforms"
	steps    []string
	links    []linkRef
	body     ast.Node
	// stepFields are the fields of a step that Set may change besides with.*; docFields
	// those of the document that SetDoc may change.
	stepFields, docFields map[string]bool
	// lists are the lists Entries may change, with their number of entries; params and
	// outputs are their entries as read.
	lists   map[string]int
	params  []model.Parameter
	outputs []model.Output
	notes   []model.Note
	// order is the order of the keys of the file for inserting a missing field of the
	// document (composite actions); action is the composite action as read, whose
	// lists with: and outputs: are mappings.
	order  []string
	action *model.CompositeAction
}

type linkRef struct{ From, To string }

// rawStep is a step as written: its id and its lines without "- " and without the
// indentation of the list.
type rawStep struct {
	ID    string
	Type  string
	Lines []string
}

// linkItem is a link as written: from, to and further fields with their YAML values.
type linkItem struct {
	From, To string
	Fields   [][2]string
}

// graphEdit is an edit of a workflow or pipeline, with links already in written form.
type graphEdit struct {
	Move   map[string]model.Point
	Delete []string
	Add    []NewAction
	// Insert appends steps as written (pasted, E16).
	Insert      []rawStep
	Rename      map[string]string
	AddLinks    []linkItem
	DeleteLinks []int
	// UpdateLinks are the links after the change, by index.
	UpdateLinks map[int]linkItem
	Set         []SetField
	SetDoc      []WorkflowField
	Entries     []EntryEdit
	Notes       []NoteEdit
	// Targets: see PipelineEdit.Targets.
	Targets func(typ string) [][]string
}

// editText applies an edit to the text of a file: read parses the text into the steps
// and links of the file and translates the edit.
func editText(name string, data []byte, read func([]byte) (*graphDoc, *graphEdit, error)) ([]byte, error) {
	text := string(data)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	// Line numbers of the parser refer to LF line endings; CRLF is restored when joining.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	d, edit, err := read([]byte(text))
	if err != nil {
		return nil, err
	}
	finalNewline := strings.HasSuffix(text, "\n")
	e := &editor{
		d:     d,
		edit:  *edit,
		top:   entries(d.body),
		lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n"),
	}
	if err := e.check(); err != nil {
		return nil, err
	}
	if len(edit.Rename) > 0 {
		err = e.rename()
	} else {
		err = e.apply()
	}
	if err != nil {
		return nil, err
	}

	lines := applyLineEdits(e.lines, e.edits)
	out := strings.Join(lines, eol)
	if finalNewline || e.atEnd {
		out += eol
	}
	if _, err := model.ParseYAML(name, []byte(strings.ReplaceAll(out, "\r\n", "\n"))); err != nil {
		return nil, fmt.Errorf("the edit could not be applied to %s: %w", name, err)
	}
	return []byte(out), nil
}

// editor collects the line edits for one edit.
type editor struct {
	d     *graphDoc
	edit  graphEdit
	top   []*ast.MappingValueNode
	lines []string
	edits []lineEdit
	// atEnd is set when lines are appended at the end of the file.
	atEnd bool
	// ids are the steps after the edit (existing minus deleted plus added).
	ids     map[string]bool
	deleted map[string]bool
}

// apply handles all changes except renaming.
func (e *editor) apply() error {
	edit, d := e.edit, e.d
	if err := e.applySteps(); err != nil {
		return err
	}
	if err := e.applyLinks(); err != nil {
		return err
	}
	for _, f := range edit.Set {
		if err := e.set(f); err != nil {
			return fmt.Errorf("cannot change %s %q: %w", d.noun, f.ID, err)
		}
	}
	for _, f := range edit.SetDoc {
		if err := e.setDoc(f); err != nil {
			return fmt.Errorf("cannot change the %s: %w", d.docNoun, err)
		}
	}
	if err := e.applyEntries(); err != nil {
		return err
	}

	e.layout()
	return e.notes()
}

// applySteps removes the deleted steps and appends the new ones.
func (e *editor) applySteps() error {
	edit, d := e.edit, e.d
	if seq, ok := valueOf(e.top, d.stepsKey).(*ast.SequenceNode); ok && len(e.deleted) > 0 {
		for i, item := range seq.Values {
			if i < len(d.steps) && e.deleted[d.steps[i]] {
				if err := e.removeItem(item, d.noun); err != nil {
					return err
				}
			}
		}
	}
	if len(edit.Add) == 0 && len(edit.Insert) == 0 {
		return nil
	}
	var items [][]string
	for _, a := range edit.Add {
		items = append(items, []string{"id: " + a.ID, "type: " + a.Type})
	}
	for _, r := range edit.Insert {
		items = append(items, r.Lines)
	}
	return e.appendItems(d.stepsKey, items, "links", "layout", "notes")
}

// applyLinks removes links on their own or with their steps, changes and appends links.
func (e *editor) applyLinks() error {
	edit := e.edit
	if seq, ok := valueOf(e.top, "links").(*ast.SequenceNode); ok {
		removed, err := e.removeLinks(seq)
		if err != nil {
			return err
		}
		for _, i := range slices.Sorted(maps.Keys(edit.UpdateLinks)) {
			if removed[i] || i >= len(seq.Values) {
				continue
			}
			if err := e.rewriteLink(seq.Values[i], edit.UpdateLinks[i]); err != nil {
				return err
			}
		}
	}
	if len(edit.AddLinks) == 0 {
		return nil
	}
	var items [][]string
	for _, l := range edit.AddLinks {
		items = append(items, []string{flowLink(l)})
	}
	return e.appendItems("links", items, "layout", "notes")
}

// removeLinks removes the deleted links and those of deleted steps and returns their
// indexes.
func (e *editor) removeLinks(seq *ast.SequenceNode) (map[int]bool, error) {
	removed := map[int]bool{}
	for _, i := range e.edit.DeleteLinks {
		removed[i] = true
	}
	for i, item := range seq.Values {
		if i >= len(e.d.links) {
			break
		}
		l := e.d.links[i]
		if removed[i] || e.deleted[l.From] || e.deleted[l.To] {
			if err := e.removeItem(item, "link"); err != nil {
				return nil, err
			}
			removed[i] = true
		}
	}
	return removed, nil
}
