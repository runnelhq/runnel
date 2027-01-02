package yamledit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

func (e *editor) check() error {
	edit := e.edit
	if len(edit.Rename) > 0 && (len(edit.Move) > 0 || len(edit.Delete) > 0 || len(edit.Add) > 0 || len(edit.Insert) > 0 ||
		len(edit.AddLinks) > 0 || len(edit.DeleteLinks) > 0 || len(edit.UpdateLinks) > 0 || len(edit.Set) > 0 || len(edit.SetDoc) > 0 ||
		len(edit.Entries) > 0 || len(edit.Notes) > 0) {
		return errors.New("renaming cannot be combined with other changes")
	}
	for _, check := range []func() error{e.checkDeleteAdd, e.checkMoveRename, e.checkSet, e.checkLinks, e.checkDoc, e.checkEntries, e.checkNotes} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// checkDeleteAdd checks the steps to delete and add and sets ids and deleted.
func (e *editor) checkDeleteAdd() error {
	edit, noun := e.edit, e.d.noun
	e.ids = map[string]bool{}
	for _, id := range e.d.steps {
		e.ids[id] = true
	}
	e.deleted = map[string]bool{}
	for _, id := range edit.Delete {
		if !e.ids[id] {
			return fmt.Errorf("cannot delete %s %q: it does not exist", noun, id)
		}
		e.deleted[id] = true
	}
	for id := range e.deleted {
		delete(e.ids, id)
	}
	for _, a := range edit.Add {
		if err := e.checkNewID(a.ID); err != nil {
			return err
		}
		if !model.ValidTypeName(a.Type) {
			return fmt.Errorf("cannot add %s %q: invalid %s type %q", noun, a.ID, noun, a.Type)
		}
		e.ids[a.ID] = true
	}
	for _, r := range edit.Insert {
		if err := e.checkNewID(r.ID); err != nil {
			return err
		}
		e.ids[r.ID] = true
	}
	return nil
}

// checkNewID checks the id of a step to add.
func (e *editor) checkNewID(id string) error {
	noun := e.d.noun
	if err := checkID(noun, id); err != nil {
		return fmt.Errorf("cannot add %s: %w", noun, err)
	}
	if e.ids[id] || e.deleted[id] {
		return fmt.Errorf("cannot add %s %q: the id is already used", noun, id)
	}
	return nil
}

// checkMoveRename checks the steps to move and rename and the ends of new links.
func (e *editor) checkMoveRename() error {
	edit, noun := e.edit, e.d.noun
	for id := range edit.Move {
		if !e.ids[id] {
			return fmt.Errorf("cannot move %s %q: it does not exist", noun, id)
		}
	}
	for old, id := range edit.Rename {
		if !e.ids[old] {
			return fmt.Errorf("cannot rename %s %q: it does not exist", noun, old)
		}
		if err := checkID(noun, id); err != nil {
			return fmt.Errorf("cannot rename %s %q: %w", noun, old, err)
		}
		if e.ids[id] {
			return fmt.Errorf("cannot rename %s %q to %q: the id is already used", noun, old, id)
		}
	}
	for _, l := range edit.AddLinks {
		for _, id := range []string{l.From, l.To} {
			if !e.ids[id] {
				return fmt.Errorf("cannot add link from %q to %q: %s %q does not exist", l.From, l.To, noun, id)
			}
		}
	}
	return nil
}

// checkSet checks the fields of steps to change: one per existing step.
func (e *editor) checkSet() error {
	noun := e.d.noun
	existing := map[string]bool{}
	for _, id := range e.d.steps {
		existing[id] = !e.deleted[id]
	}
	set := map[string]bool{}
	for _, f := range e.edit.Set {
		if !existing[f.ID] {
			return fmt.Errorf("cannot change %s %q: it does not exist", noun, f.ID)
		}
		if set[f.ID] {
			return fmt.Errorf("cannot change %s %q: only one field per %s can be changed at a time", noun, f.ID, noun)
		}
		set[f.ID] = true
		if err := checkSetField(f, e.d.stepFields); err != nil {
			return fmt.Errorf("cannot change %s %q: %w", noun, f.ID, err)
		}
	}
	return nil
}

// checkLinks checks the links to delete and change by their index.
func (e *editor) checkLinks() error {
	links := map[int]bool{}
	for _, i := range e.edit.DeleteLinks {
		if i < 0 || i >= len(e.d.links) {
			return fmt.Errorf("cannot delete link #%d: it does not exist", i+1)
		}
		links[i] = true
	}
	for i := range e.edit.UpdateLinks {
		if i < 0 || i >= len(e.d.links) || links[i] {
			return fmt.Errorf("cannot change link #%d: it does not exist", i+1)
		}
	}
	return nil
}

// checkDoc checks the field of the file itself to change (e.g. name).
func (e *editor) checkDoc() error {
	if len(e.edit.SetDoc) > 1 {
		return fmt.Errorf("only one field of the %s can be changed at a time", e.d.docNoun)
	}
	for _, f := range e.edit.SetDoc {
		if !e.d.docFields[f.Field] {
			return fmt.Errorf("field %q of the %s cannot be changed here", f.Field, e.d.docNoun)
		}
		if err := checkSetField(SetField{Field: "with.x", Value: f.Value}, nil); err != nil {
			return fmt.Errorf("%s: only a text, a number or true/false can be set here", f.Field)
		}
		if e.d.action != nil {
			if err := checkActionField(f); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkActionField checks a field of the head of a composite action: label is
// required, internal is true or false, the others are texts.
func checkActionField(f WorkflowField) error {
	switch v := f.Value.(type) {
	case nil:
		if f.Field == "label" {
			return errors.New("label: the field is required")
		}
		return nil
	case bool:
		if f.Field == "internal" {
			return nil
		}
	case string:
		if f.Field == "label" && strings.TrimSpace(v) == "" {
			return errors.New("label: the field is required")
		}
		if f.Field != "internal" {
			return nil
		}
	}
	if f.Field == "internal" {
		return errors.New("internal: expected true or false")
	}
	return fmt.Errorf("%s: expected a text", f.Field)
}

var workflowFields = map[string]bool{"description": true, "settings.timeout": true, "settings.maxConcurrentRuns": true,
	"settings.onError": true}

func checkID(noun, id string) error {
	if !model.ValidID(id) {
		return fmt.Errorf("invalid %s id %q (letters, digits, - and _, starting with a letter)", noun, id)
	}
	return nil
}

func checkSetField(f SetField, fields map[string]bool) error {
	name, config := strings.CutPrefix(f.Field, "with.")
	if (!config || !configKeyPattern.MatchString(name)) && !fields[f.Field] {
		return fmt.Errorf("field %q cannot be changed here", f.Field)
	}
	switch {
	case len(f.Texts) > 0:
		if !config || f.Value != nil || len(f.Map) > 0 || len(f.List) > 0 {
			return fmt.Errorf("%s: a list of texts can only be set for a field of the configuration", f.Field)
		}
		return nil
	case len(f.List) > 0:
		if !config || f.Value != nil || len(f.Map) > 0 {
			return fmt.Errorf("%s: a list can only be set for a field of the configuration", f.Field)
		}
		return checkSetList(f)
	case len(f.Map) > 0:
		if !config || f.Value != nil {
			return fmt.Errorf("%s: a mapping can only be set for a field of the configuration", f.Field)
		}
		return checkSetMap(f)
	case f.Value != nil && !isScalar(f.Value):
		return fmt.Errorf("%s: only a text, a number or true/false can be set here, not %T", f.Field, f.Value)
	}
	return nil
}

// isScalar reports values that are written in one line: a text, a number or true/false.
func isScalar(v any) bool {
	switch v.(type) {
	case string, bool, float64, int:
		return true
	}
	return false
}

// checkSetList checks the mappings of a list: their keys and that the values are scalars.
func checkSetList(f SetField) error {
	for _, item := range f.List {
		seen := map[string]bool{}
		for _, kv := range item {
			if err := checkSetKey(f.Field, kv.Key, seen); err != nil {
				return err
			}
			if !isScalar(kv.Value) {
				return fmt.Errorf("%s: %s: only a text, a number or true/false can be set here", f.Field, kv.Key)
			}
		}
	}
	return nil
}

// checkSetMap checks a mapping: its keys and that the values are texts.
func checkSetMap(f SetField) error {
	seen := map[string]bool{}
	for _, kv := range f.Map {
		if err := checkSetKey(f.Field, kv.Key, seen); err != nil {
			return err
		}
		if _, text := kv.Value.(string); !text {
			return fmt.Errorf("%s: %s: the values of a mapping are texts", f.Field, kv.Key)
		}
	}
	return nil
}

// checkSetKey checks a key and that it is not in seen, and adds it there.
func checkSetKey(field, key string, seen map[string]bool) error {
	if !configKeyPattern.MatchString(key) || seen[key] {
		return fmt.Errorf("%s: invalid or duplicate key %q", field, key)
	}
	seen[key] = true
	return nil
}

func checkWhen(when string) error {
	switch when {
	case "", "success", "failure", "always":
		return nil
	}
	// Expressions are checked like any other value of the file after the change.
	if t := strings.TrimSpace(when); strings.HasPrefix(t, "{{") && strings.HasSuffix(t, "}}") && !strings.ContainsAny(t, "\n\r") {
		return nil
	}
	return fmt.Errorf(`condition %q is not supported here (success, failure, always or an expression "{{ … }}")`, when)
}
