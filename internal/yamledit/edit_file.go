package yamledit

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// FileField sets one field of a file with metadata in the form of the editor (S39c2a,
// E20a): a field of the file (e.g. description) or one level below (with.<name>,
// params.<NAME>); in triggers also the fields of a signature (with.auth.hmac.<name>,
// with.auth.hmac.timestamp.<name>, E24a) and of retry (with.retry.<name>, S102b). A nil value removes the field; Map sets a
// mapping instead (e.g. with.headers or with.auth), whose values may be mappings again,
// written as lists of key and value (with.auth: { hmac: { secret: … } }).
type FileField struct {
	Field string     `json:"field"`
	Value any        `json:"value"`
	Map   []KeyValue `json:"map,omitempty"`
}

// formFields are the fields of each kind the form sets, in the order a new one is
// inserted: a missing field goes after the last of the fields before it that exists.
// Fields with "." take a name below them.
// Connections, triggers and environments have no field name: their name is the file
// name (ADR 0032); that of the project is a field of project.yaml.
var formFields = map[string][]string{
	model.KindConnection:  {"description", "type", "with."},
	model.KindTrigger:     {"description", "type", "workflow", "pipeline", "environment", "params.", "enabled", "with."},
	model.KindEnvironment: {"description", "variables.", "secretStore", "secrets."},
	model.KindProject:     {"name", "description", "defaultEnvironment", "variables.", "secretStore", "secrets.", "settings."},
}

// targetFields name what a trigger starts (ADR 0032): one of them; setting one removes
// the other and the field target of the files before.
var targetFields = []string{"workflow", "pipeline"}

// removeOtherTargets removes the fields that name what a trigger starts but field.
func (e *editor) removeOtherTargets(field string) {
	for _, k := range []string{"workflow", "pipeline", "target"} {
		if kv := keyOf(e.top, k); k != field && kv != nil {
			e.remove(kv)
		}
	}
}

// sourceFields name the run an after trigger waits for (ADR 0035): one of them; setting
// one removes the other (S74d).
var sourceFields = []string{"with.workflow", "with.pipeline"}

// removeOtherSource removes the field of sourceFields under with: that is not field.
func (e *editor) removeOtherSource(field string) {
	other := sourceFields[0]
	if field == other {
		other = sourceFields[1]
	}
	if kv := keyOf(entries(valueOf(e.top, "with")), strings.TrimPrefix(other, "with.")); kv != nil {
		e.remove(kv)
	}
}

// retryFields are the fields of with.retry of a mail trigger (ADR 0037).
var retryFields = []string{"with.retry.attempts", "with.retry.backoff", "with.retry.strategy"}

// headFields start every file; a new field of the form goes after them (e.g. a new
// description after apiVersion), but the form does not set them.
var headFields = []string{"kind", "apiVersion"}

// EditFile sets a field in the text of a connection, trigger, environment or project
// file (formFields) and returns the new
// text. Like EditWorkflow, only the lines concerned change: comments, order and
// formatting of the rest stay. The file must be readable YAML with a mapping at the top.
//
// A new type of a trigger also removes the fields under with: the new type does not
// use; removed names them. After "read" of a mail trigger removes moveTo, which only
// "move" uses.
func EditFile(kind, name string, data []byte, f FileField) (out []byte, removed []string, err error) {
	if err := checkFileField(kind, f); err != nil {
		return nil, nil, err
	}
	m, err := nestedMaps(f.Map)
	if err != nil {
		return nil, nil, err
	}
	if err := checkRemoveField(kind, f); err != nil {
		return nil, nil, err
	}
	text := string(data)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if err := checkLineEnds(text); err != nil {
		return nil, nil, err
	}
	body, err := model.ParseYAML(name, []byte(text))
	if err != nil {
		return nil, nil, err
	}
	top := entries(body)
	if len(top) == 0 {
		return nil, nil, errors.New("the file has no fields; change it in the YAML view")
	}
	e := &editor{top: top, lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n")}
	value := f.Value
	if len(m) > 0 {
		existing := top
		for k := range strings.SplitSeq(f.Field, ".") {
			existing = entries(valueOf(existing, k))
		}
		value = inFileOrder(m, existing)
	}
	field, _, _ := strings.Cut(f.Field, ".")
	if err := e.setField(top, e.insertAfter(append(slices.Clone(headFields), formFields[kind]...), field), "", f.Field, value); err != nil {
		return nil, nil, err
	}
	if kind == model.KindTrigger {
		if removed, err = e.removeReplaced(f, value != nil); err != nil {
			return nil, nil, err
		}
	}
	res := strings.Join(applyLineEdits(e.lines, e.edits), eol)
	if strings.HasSuffix(text, "\n") || e.atEnd {
		res += eol
	}
	if _, err := model.ParseYAML(name, []byte(strings.ReplaceAll(res, "\r\n", "\n"))); err != nil {
		return nil, nil, fmt.Errorf("the edit could not be applied to %s: %w", name, err)
	}
	return []byte(res), removed, nil
}

// checkFileField checks that the form of a file of this kind has the field.
func checkFileField(kind string, f FileField) error {
	field, sub, nested := strings.Cut(f.Field, ".")
	if nested {
		field += "."
	}
	deep := kind == model.KindTrigger && (model.HMACPath(f.Field) || slices.Contains(retryFields, f.Field))
	if !slices.Contains(formFields[kind], field) || nested && !configKeyPattern.MatchString(sub) && !deep {
		return fmt.Errorf("field %q cannot be set in the form", f.Field)
	}
	return nil
}

// checkRemoveField refuses to remove a field that the file needs.
func checkRemoveField(kind string, f FileField) error {
	if f.Value != nil || len(f.Map) > 0 {
		return nil
	}
	field, _, _ := strings.Cut(f.Field, ".")
	if field == "type" || field == "name" {
		return fmt.Errorf("the %s of a %s cannot be removed", field, strings.ToLower(kind))
	}
	if kind == model.KindTrigger && slices.Contains(targetFields, field) {
		return fmt.Errorf("the %s of a trigger cannot be removed; set the workflow or pipeline to start instead", field)
	}
	return nil
}

// removeReplaced removes the fields of a trigger that the changed field f replaces or that
// no longer have a use; set: f got a value. removed names those of an earlier type.
func (e *editor) removeReplaced(f FileField, set bool) (removed []string, err error) {
	field, _, _ := strings.Cut(f.Field, ".")
	if field == "type" {
		var from string
		if v := valueOf(e.top, "type"); v != nil {
			from = v.GetToken().Value
		}
		if removed, err = e.removeUnused(from, fmt.Sprint(f.Value)); err != nil {
			return nil, err
		}
	}
	if slices.Contains(targetFields, field) {
		e.removeOtherTargets(field)
	}
	if set && slices.Contains(sourceFields, f.Field) {
		e.removeOtherSource(f.Field)
	}
	if f.Field == "with.after" && f.Value == model.MailRead {
		if kv := keyOf(entries(valueOf(e.top, "with")), "moveTo"); kv != nil {
			e.remove(kv)
		}
	}
	return removed, nil
}

// insertAfter returns the line after which a missing field goes: after the nearest
// existing field before it in order; the last field of the order (with:) and a field
// without one before it go to the end of the file.
func (e *editor) insertAfter(order []string, field string) int {
	i := slices.IndexFunc(order, func(k string) bool { return strings.TrimSuffix(k, ".") == field })
	after := len(e.lines)
	for j := i - 1; j >= 0 && i < len(order)-1; j-- {
		if k := keyOf(e.top, strings.TrimSuffix(order[j], ".")); k != nil {
			after = maxLine(k)
			break
		}
	}
	if after == len(e.lines) {
		e.atEnd = true
	}
	return after
}

// removeUnused removes the fields under with: a trigger of the given type does not use
// (TriggerFields), and with: itself when none is left. Between file and mail, folder goes
// too: a folder of the project is none of a mailbox.
func (e *editor) removeUnused(from, typ string) ([]string, error) {
	w := keyOf(e.top, "with")
	if w == nil {
		return nil, nil
	}
	var removed []string
	var keep int
	for _, c := range entries(w.Value) {
		if k := c.Key.GetToken().Value; slices.Contains(model.TriggerFields(typ), k) && (k != "folder" || from == typ) {
			keep++
		} else {
			removed = append(removed, k)
		}
	}
	switch {
	case len(removed) == 0:
		return nil, nil
	case keep == 0:
		return removed, e.setEntry(w, 0, "", "with", nil)
	}
	if m, ok := w.Value.(*ast.MappingNode); ok && m.IsFlowStyle {
		return nil, errors.New(`"with" is written in flow style ({ … }); write it as a block to change the type in the form`)
	}
	for _, k := range removed {
		e.remove(keyOf(entries(w.Value), k))
	}
	return removed, nil
}

// nestedMaps returns the entries of a mapping with the values that are lists of
// {"key", "value"} (a mapping in the mapping, as JSON sends it) as entries again.
func nestedMaps(m []KeyValue) ([]KeyValue, error) {
	out := slices.Clone(m)
	for i, kv := range out {
		items, ok := kv.Value.([]any)
		if !ok {
			continue
		}
		sub := make([]KeyValue, 0, len(items))
		for _, item := range items {
			o, _ := item.(map[string]any)
			k, _ := o["key"].(string)
			if _, hasValue := o["value"]; len(o) != 2 || !hasValue || !configKeyPattern.MatchString(k) {
				return nil, fmt.Errorf("invalid entry in %q: expected a key and a value", kv.Key)
			}
			sub = append(sub, KeyValue{Key: k, Value: o["value"]})
		}
		var err error
		if out[i].Value, err = nestedMaps(sub); err != nil {
			return nil, err
		}
	}
	return out, nil
}
