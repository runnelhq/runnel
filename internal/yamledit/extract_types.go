package yamledit

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

// Types of the fields and outputs found when moving a selection into a composite action
// (E45): from the parameters of the workflow, the outputs of the action types in the
// catalog, else the schema of the field that receives the value.

// Catalog is what ExtractWorkflow needs to know of the action types of the project.
type Catalog interface {
	// NotAllowed returns why a composite action cannot use a type, or "".
	NotAllowed(typ string) string
	// OutputType returns the type of a part of the output of a type by its path as in the
	// catalog (e.g. output, output.status or output[].path), one of the output types of
	// actions; "" if not known.
	OutputType(typ, path string) string
	// FieldType returns the JSON Schema type of a field of the configuration of a type
	// (e.g. string, integer, boolean); "" if not known.
	FieldType(typ, field string) string
}

// fieldType proposes the type of a field: string for a secret, that of a parameter or of
// the output of a step, else that of the field receiving it.
func (e *extraction) fieldType(v *ExtractValue) string {
	if v.Secret {
		return "string"
	}
	if name, ok := strings.CutPrefix(v.Key, "params."); ok {
		for _, p := range e.w.Parameters {
			if p.Name == name && slices.Contains(model.FieldTypes, string(p.Type)) {
				return string(p.Type)
			}
		}
	}
	if t := e.resultType(v.Key); slices.Contains(model.FieldTypes, t) {
		return t
	}
	if e.x.Catalog == nil {
		return ""
	}
	for _, u := range v.UsedBy {
		if t := e.x.Catalog.FieldType(e.stepType(u.Step), u.Field); slices.Contains(model.FieldTypes, t) {
			return t
		}
	}
	return ""
}

// outputType proposes the type of an output: that of the output of the step inside.
func (e *extraction) outputType(v *ExtractValue) string {
	if t := e.resultType(v.Key); slices.Contains(model.OutputTypes, t) {
		return t
	}
	return ""
}

// resultType returns the type of a reference to the output of a step as the catalog
// knows it, or "".
func (e *extraction) resultType(key string) string {
	if e.x.Catalog == nil || !strings.HasPrefix(key, "results") {
		return ""
	}
	found, _ := refs("{{ " + key + " }}")
	if len(found) != 1 || len(found[0].names) < 2 || found[0].names[1] != "output" {
		return ""
	}
	var path strings.Builder
	path.WriteString("output")
	for _, n := range found[0].names[2:] {
		if _, err := strconv.Atoi(n); err == nil {
			path.WriteString("[]")
		} else {
			path.WriteString("." + n)
		}
	}
	return e.x.Catalog.OutputType(e.stepType(found[0].names[0]), path.String())
}

func (e *extraction) stepType(id string) string {
	for _, a := range e.w.Actions {
		if a.ID == id {
			return a.Type
		}
	}
	return ""
}

// typeReasons are the types of selected actions that a composite action cannot use.
func (e *extraction) typeReasons() []Reason {
	if e.x.Catalog == nil {
		return nil
	}
	var out []Reason
	for _, a := range e.w.Actions {
		if why := e.x.Catalog.NotAllowed(a.Type); e.sel[a.ID] && why != "" {
			out = append(out, Reason{Text: fmt.Sprintf("%s uses %s, which a building block cannot use", a.ID, a.Type),
				Hint: "Leave it out of the selection: " + why + "."})
		}
	}
	return out
}

// valueReasons are the lists and objects taken from outside: no field under with: takes them.
func (e *extraction) valueReasons() []Reason {
	var out []Reason
	for _, v := range e.fields.order {
		if t := e.resultType(v.Key); t == "list" || t == "object" {
			out = append(out, Reason{Text: fmt.Sprintf("%s takes %s, %s %s, from outside", v.UsedBy[0].Step, v.Value, article(t), t),
				Hint: "Fields under with: are text, numbers or yes/no; pass single values instead."})
		}
	}
	return out
}

// article returns "a" or "an" for a word.
func article(w string) string {
	if strings.ContainsAny(w[:1], "aeiou") {
		return "an"
	}
	return "a"
}
