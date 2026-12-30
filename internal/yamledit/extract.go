package yamledit

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// Moving a selection of a workflow into a composite action (E45, ADR 0034; mockup
// design/mockups/e45-extract.html): the selected actions become the content of a new
// <name>.action.yaml and one step of type project.<name> takes their place. What the
// selection takes from outside becomes a field under with: that the new step passes,
// what is used of it later becomes an output; links into and out of the selection hang
// on the new step. Nothing is written here: the caller gets both texts.

// Extract describes which actions to move and how to name what is found.
type Extract struct {
	// IDs are the selected actions.
	IDs []string `json:"ids"`
	// Notes are the indexes of the selected notes; they move with the actions (E41).
	Notes []int `json:"notes,omitempty"`
	// Name is the name of the building block (type project.<name>); Label and
	// Description go into its head.
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Step is the id of the new step; empty: Name.
	Step string `json:"step,omitempty"`
	// Fields and Outputs rename or type the values found, by their key (ExtractValue.Key).
	Fields  map[string]ValueName `json:"fields,omitempty"`
	Outputs map[string]ValueName `json:"outputs,omitempty"`
	// Catalog gives the types of the project; nil: types only from parameters.
	Catalog Catalog `json:"-"`
}

// ValueName is the name and type chosen for a field or an output; empty keeps the proposal.
type ValueName struct {
	Name string `json:"name,omitempty"`
	Type string `json:"type,omitempty"`
}

// Extracted is the result: the new composite action, the changed workflow and what
// was found.
type Extracted struct {
	Action   string `json:"action"`
	Workflow string `json:"workflow"`
	// Fields are the values from outside, Outputs what later steps, links and the
	// outputs of the workflow use of the selection, in the order found.
	Fields  []ExtractValue `json:"fields"`
	Outputs []ExtractValue `json:"outputs"`
	// Links are the links of the new step.
	Links []ExtractLink `json:"links"`
	// References is the number of expressions outside the selection that now read an
	// output of the new step.
	References int `json:"references"`
}

// ExtractValue is a field or an output found.
type ExtractValue struct {
	// Key is the reference as written, e.g. results.download.output.path, params.DAY or
	// ${DAY}.
	Key  string `json:"key"`
	Name string `json:"name"`
	// Type is the proposed or chosen type; empty: not known (fields are then string).
	Type   string `json:"type,omitempty"`
	Secret bool   `json:"secret,omitempty"`
	// Value is what the new step passes (fields) or the value inside (outputs).
	Value  string `json:"value"`
	UsedBy []Use  `json:"usedBy"`
}

// Use is where a value is used: a step and the field of its configuration, or "links"
// and "outputs" of the workflow.
type Use struct {
	Step  string `json:"step"`
	Field string `json:"field,omitempty"`
}

// ExtractLink is a link of the new step and the links it replaces.
type ExtractLink struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	When string   `json:"when,omitempty"`
	Was  []string `json:"was"`
}

// ExtractWorkflow moves actions of a workflow into a composite action. A selection that
// cannot be moved cleanly gives a *Refusal with all reasons found.
func ExtractWorkflow(name string, data []byte, x Extract) (Extracted, error) {
	crlf := strings.Contains(string(data), "\r\n")
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	d, w, err := workflowDoc(name, []byte(text))
	if d == nil {
		return Extracted{}, err
	}
	if err := x.check(w); err != nil {
		return Extracted{}, err
	}
	e := newExtraction(name, d, w, text, x)
	if r := e.reasons(); len(r) > 0 {
		return Extracted{}, &Refusal{Reasons: r}
	}
	res, err := e.run()
	if err != nil {
		return Extracted{}, err
	}
	if crlf {
		res.Action = strings.ReplaceAll(res.Action, "\n", "\r\n")
		res.Workflow = strings.ReplaceAll(res.Workflow, "\n", "\r\n")
	}
	return res, nil
}

func (x *Extract) check(w *model.Workflow) error {
	if len(x.IDs) == 0 {
		return fmt.Errorf("nothing to move: select one or more actions")
	}
	for _, id := range x.IDs {
		if !slices.ContainsFunc(w.Actions, func(a model.Action) bool { return a.ID == id }) {
			return fmt.Errorf("cannot move action %q: it does not exist", id)
		}
	}
	for _, i := range x.Notes {
		if i < 0 || i >= len(w.Notes) {
			return fmt.Errorf("cannot move note #%d: it does not exist", i+1)
		}
	}
	if !model.ValidName(x.Name) {
		return fmt.Errorf("invalid name %q: lowercase letters, digits and -, starting with a letter", x.Name)
	}
	if strings.TrimSpace(x.Label) == "" {
		return fmt.Errorf("the building block needs a label")
	}
	if x.Step == "" {
		x.Step = x.Name
	}
	if err := checkID("action", x.Step); err != nil {
		return err
	}
	return checkNames(x.Fields, model.FieldTypes, "field", x.Outputs, model.OutputTypes)
}

func checkNames(fields map[string]ValueName, fieldTypes []string, noun string, outputs map[string]ValueName, outputTypes []string) error {
	for _, set := range []struct {
		m     map[string]ValueName
		types []string
		noun  string
	}{{fields, fieldTypes, noun}, {outputs, outputTypes, "output"}} {
		for _, k := range slices.Sorted(maps.Keys(set.m)) {
			v := set.m[k]
			if v.Name != "" && !vars.ValidName(v.Name) {
				return fmt.Errorf("invalid %s name %q (letters, digits and _, not starting with a digit)", set.noun, v.Name)
			}
			if v.Type != "" && !slices.Contains(set.types, v.Type) {
				return fmt.Errorf("invalid type %q of %s %q (expected %s)", v.Type, set.noun, k, strings.Join(set.types, ", "))
			}
		}
	}
	return nil
}

// extraction holds the state of one ExtractWorkflow.
type extraction struct {
	name  string
	d     *graphDoc
	w     *model.Workflow
	x     Extract
	lines []string
	top   []*ast.MappingValueNode
	sel   map[string]bool
	// steps and links are the line ranges of the items, by index; nil where an item
	// cannot be cut out (see itemRange).
	steps, links [][2]int
	fields       values
	outputs      values
	problems     []Reason
}

func newExtraction(name string, d *graphDoc, w *model.Workflow, text string, x Extract) *extraction {
	e := &extraction{name: name, d: d, w: w, x: x, top: entries(d.body),
		lines: strings.Split(text, "\n"), sel: map[string]bool{}}
	for _, id := range x.IDs {
		e.sel[id] = true
	}
	e.steps = e.ranges("actions")
	e.links = e.ranges("links")
	return e
}

func (e *extraction) ranges(key string) [][2]int {
	items := seqValues(valueOf(e.top, key))
	out := make([][2]int, len(items))
	for i := range items {
		if s, end, err := itemRange(e.lines, e.top, items, i); err == nil {
			out[i] = [2]int{s, end}
		}
	}
	return out
}

// run builds both files once the selection is known to be movable.
func (e *extraction) run() (Extracted, error) {
	inner, innerLinks := e.scanInside()
	e.scanOutside()
	e.problems = append(e.problems, e.valueReasons()...)
	if len(e.problems) > 0 {
		return Extracted{}, &Refusal{Reasons: e.problems}
	}
	if err := e.fields.name(e.x.Fields, e.fieldType, "field"); err != nil {
		return Extracted{}, err
	}
	if err := e.outputs.name(e.x.Outputs, e.outputType, "output"); err != nil {
		return Extracted{}, err
	}

	for i := range inner {
		inner[i] = e.inward(inner[i])
	}
	for i := range innerLinks {
		innerLinks[i] = e.inward(innerLinks[i])
	}
	action := e.actionText(inner, innerLinks)
	if _, err := model.ReadCompositeAction(model.FileName(model.KindAction, e.x.Name), []byte(action)); err != nil {
		return Extracted{}, fmt.Errorf("the building block would not be valid: %w", err)
	}
	workflow, links, refs, err := e.workflowText()
	if err != nil {
		return Extracted{}, err
	}
	return Extracted{Action: action, Workflow: workflow, Fields: e.fields.list(), Outputs: e.outputs.list(),
		Links: links, References: refs}, nil
}

// scanInside collects the fields from the selected actions and the links between them
// and returns their lines, still as written.
func (e *extraction) scanInside() (steps, links []string) {
	for i, a := range e.w.Actions {
		if !e.sel[a.ID] {
			continue
		}
		raw, _ := itemText(e.lines, e.top, seqValues(valueOf(e.top, "actions")), i)
		for _, c := range e.lines[e.leading(i)-1 : e.steps[i][0]-1] {
			steps = append(steps, "  "+strings.TrimLeft(c, " \t"))
		}
		for _, l := range raw {
			e.collectInside(l, Use{Step: a.ID, Field: lineKey(l)})
		}
		steps = append(steps, raw...)
	}
	items := seqValues(valueOf(e.top, "links"))
	for i, l := range e.w.Links {
		if e.sel[l.From] && e.sel[l.To] && i < len(items) {
			raw, _ := itemText(e.lines, e.top, items, i)
			for _, line := range raw {
				e.collectInside(line, Use{Step: "links", Field: l.From + " → " + l.To})
			}
			links = append(links, raw...)
		}
	}
	return steps, links
}

// scanOutside collects the outputs: references to the selection from lines that stay.
func (e *extraction) scanOutside() {
	for i, l := range e.lines {
		if owner := e.owner(i + 1); owner != "" && !isComment(l) {
			e.collectOutside(l, Use{Step: owner, Field: lineKey(l)})
		}
	}
}

// leading returns the first line of the comments right above the action with index i
// (its own line if there are none): they move with it.
func (e *extraction) leading(i int) int {
	start := e.steps[i][0]
	indent := leadingSpace(e.lines[start-1])
	for start > 1 && isComment(e.lines[start-2]) && leadingSpace(e.lines[start-2]) == indent {
		start--
	}
	return start
}

// owner returns the step or top-level key that the line (1-based) belongs to, or "" for
// lines that move into the building block or are removed, and for notes: their texts only
// explain.
func (e *extraction) owner(line int) string {
	for i, r := range e.steps {
		if line >= r[0] && line <= r[1] {
			if e.sel[e.w.Actions[i].ID] {
				return ""
			}
			return e.w.Actions[i].ID
		}
	}
	for i, r := range e.links {
		if line >= r[0] && line <= r[1] && i < len(e.w.Links) {
			if l := e.w.Links[i]; e.sel[l.From] && e.sel[l.To] {
				return ""
			}
			return "links"
		}
	}
	key := ""
	for _, en := range e.top {
		if en.Key.GetToken().Position.Line <= line {
			key = en.Key.GetToken().Value
		}
	}
	if key == "notes" {
		return ""
	}
	return key
}

func isComment(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "#") }

// lineKey returns the key of a line "key: value", or "".
func lineKey(l string) string {
	if m := keyValue.FindStringSubmatch(l); m != nil {
		return m[1]
	}
	return ""
}

// Refusal tells why a selection cannot be moved.
type Refusal struct {
	Reasons []Reason `json:"reasons"`
}

// Reason is one reason of a Refusal: a text, a hint what to do and the actions whose
// selection would resolve it.
type Reason struct {
	Text   string   `json:"text"`
	Hint   string   `json:"hint,omitempty"`
	Select []string `json:"select,omitempty"`
}

func (r *Refusal) Error() string {
	texts := make([]string, len(r.Reasons))
	for i, x := range r.Reasons {
		texts[i] = x.Text
	}
	return "cannot move the selection: " + strings.Join(texts, "; ")
}
