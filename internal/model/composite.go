package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/vars"
)

// Composite actions (ADR 0034): a file <name>.action.yaml with kind Action whose head is
// the descriptor of an action type and whose content is a workflow of inner actions.
// They are read here; the files are not found in a project yet (S127b).

// KindAction is the kind of the file of a composite action.
const KindAction = "Action"

// ActionEnding is the ending of the file of a composite action.
const ActionEnding = ".action.yaml"

// ActionCategories are the categories of the palette of actions (action.Categories).
var ActionCategories = []string{"general", "execution", "files", "network", "database"}

// CompositeAction is the content of a <name>.action.yaml file.
type CompositeAction struct {
	Kind       string `yaml:"kind" json:"kind"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	// Name comes from the file name; the type is project.<name> or <plugin>.<name>.
	Name        string `yaml:"-" json:"name"`
	Label       string `yaml:"label" json:"label"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Category    string `yaml:"category,omitempty" json:"category,omitempty"`
	// With are the fields of the call by name; FieldNames keeps their order.
	With map[string]CompositeField `yaml:"with,omitempty" json:"with,omitempty"`
	// Outputs are the parts of result.output by name; OutputNames keeps their order.
	Outputs  map[string]CompositeOutput `yaml:"outputs,omitempty" json:"outputs,omitempty"`
	Errors   string                     `yaml:"errors,omitempty" json:"errors,omitempty"`
	Limits   []string                   `yaml:"limits,omitempty" json:"limits,omitempty"`
	Example  string                     `yaml:"example,omitempty" json:"example,omitempty"`
	Internal bool                       `yaml:"internal,omitempty" json:"internal,omitempty"`
	Actions  []Action                   `yaml:"actions,omitempty" json:"actions,omitempty"`
	Links    []Link                     `yaml:"links,omitempty" json:"links,omitempty"`
	Layout   map[string]Point           `yaml:"layout,omitempty" json:"layout,omitempty"`
	Notes    []Note                     `yaml:"notes,omitempty" json:"notes,omitempty"`

	FieldNames  []string `yaml:"-" json:"fieldNames,omitempty"`
	OutputNames []string `yaml:"-" json:"outputNames,omitempty"`
	// Content is the workflow of the inner actions; its messages point into this file.
	Content *Workflow `yaml:"-" json:"-"`

	src *source
}

// CompositeField is a field under with: of a composite action, in the compact notation
// that the descriptor's JSON Schema is made from.
type CompositeField struct {
	// Type is string (default), integer, number or boolean.
	Type        string `yaml:"type,omitempty" json:"type,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
	Default     any    `yaml:"default,omitempty" json:"default,omitempty"`
	Enum        []any  `yaml:"enum,omitempty" json:"enum,omitempty"`
	// Format is connection, secret or text (FieldFormats).
	Format string `yaml:"format,omitempty" json:"format,omitempty"`
	// ConnectionTypes are the types of connections a field of format connection accepts.
	ConnectionTypes []string `yaml:"connectionTypes,omitempty" json:"connectionTypes,omitempty"`
	Example         any      `yaml:"example,omitempty" json:"example,omitempty"`
}

// CompositeOutput is a part of result.output of a composite action.
type CompositeOutput struct {
	// Type is one of OutputTypes (default any).
	Type        string `yaml:"type,omitempty" json:"type,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Value is the value, usually an expression on the results of the inner actions.
	Value string `yaml:"value" json:"value"`
}

// Field types and formats of composite actions.
var (
	FieldTypes   = []string{"string", "integer", "number", "boolean"}
	FieldFormats = []string{"connection", "secret", "text"}
	// OutputTypes are the types of action outputs (action.OutputTypes).
	OutputTypes = []string{"string", "integer", "number", "boolean", "datetime", "list", "object", "any"}
)

// compositeRoots are the names expressions of a composite action may use.
var compositeRoots = rootSet{expr.CompositeRoots, expr.CompositeActionRoots, expr.CompositeRowRoots, compositeHint}

// compositeHint explains names a composite action does not have.
func compositeHint(msg string) string {
	for _, n := range []string{"params", "vars", "env", "request", "trigger"} {
		if strings.HasSuffix(msg, "unknown name "+n) {
			return "; a composite action sees only the fields under with:, e.g. {{ with.name }}"
		}
	}
	if hint := valuesHint(msg); hint != "" {
		return hint
	}
	return connectionHint(msg)
}

// hints for fields a composite action does not have.
var compositeHints = map[string]string{
	"parameters": "a composite action takes its values as fields under with:",
	"settings":   "a composite action has no settings; set timeout, retry and continueOnError on the action that uses it",
	"transforms": "a pipeline as content of a composite action is not supported yet",
}

// ParseCompositeAction parses a composite action from YAML. name is used in messages;
// the returned error is of type Errors and lists all problems found.
func ParseCompositeAction(name string, data []byte) (*CompositeAction, error) {
	return parseFile(ReadCompositeAction(name, data))
}

// ReadCompositeAction parses a composite action like ParseCompositeAction, but also
// returns it when only fields are invalid (see ReadWorkflow).
func ReadCompositeAction(name string, data []byte) (*CompositeAction, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	c := &CompositeAction{src: src}
	if err := src.decodeBlock(c); err != nil {
		if es, ok := errors.AsType[Errors](err); ok {
			for field, hint := range compositeHints {
				src.hintUnknown(es, field, hint)
			}
			src.hintUnknown(es, "name", "the name comes from the file name: "+strings.TrimSuffix(baseName(name), ActionEnding))
		}
		return nil, err
	}
	return c, c.validate()
}

func (c *CompositeAction) validate() error {
	s := c.src
	errs := checkHeader(s, c.Kind, KindAction, c.APIVersion)
	c.Name = compositeName(s, &errs)
	top := entries(unwrap(s.body))
	c.FieldNames = keys(valueOf(top, "with"))
	c.OutputNames = keys(valueOf(top, "outputs"))
	c.Content = &Workflow{Kind: KindWorkflow, APIVersion: APIVersion, Name: c.Name, Description: c.Description,
		Actions: c.Actions, Links: c.Links, Layout: c.Layout, Notes: c.Notes, src: s}

	h := &workflowCheck{s: s, roots: compositeRoots}
	if strings.TrimSpace(c.Label) == "" {
		h.add("$", `missing required field "label" (the name shown in the editor, e.g. "Archive and Mail")`)
	}
	for _, n := range c.FieldNames {
		h.compositeField(n, c.With[n])
	}
	for _, n := range c.OutputNames {
		h.compositeOutput(n, c.Outputs[n])
	}
	for i := range c.Actions {
		h.action(i, &c.Actions[i])
		h.noVariables(i, &c.Actions[i])
	}
	for i, l := range c.Links {
		h.link(i, l)
		h.noVariablesIn(fmt.Sprintf("$.links[%d].when", i), fmt.Sprintf("link #%d", i+1), l.When)
	}
	texts := actionTexts(c.Actions, c.Links)
	for _, n := range c.OutputNames {
		texts = append(texts, exprText{keyPath("$.outputs", n) + ".value", fmt.Sprintf("output %q", n), c.Outputs[n].Value})
	}
	h.setRefs(h.sets, texts)
	errs = append(errs, h.errs...)
	errs = append(errs, checkNotes(s, c.Notes)...)
	return errs.errOrNil()
}

// compositeName returns the name of the composite action from its file name.
func compositeName(s *source, errs *Errors) string {
	base := baseName(s.name)
	name, ok := strings.CutSuffix(base, ActionEnding)
	if !ok || name == "" {
		return NameOf(base)
	}
	if !ValidName(name) {
		*errs = append(*errs, &Error{File: s.name, Msg: fmt.Sprintf("invalid action name %q in the file name (%s)", name, nameRule)})
	}
	return name
}

// keys returns the keys of a mapping in the order of the file.
func keys(n ast.Node) []string {
	var out []string
	for _, kv := range entries(unwrap(n)) {
		out = append(out, strings.TrimSpace(kv.Key.String()))
	}
	return out
}

func (c *workflowCheck) compositeField(name string, f CompositeField) {
	path := keyPath("$.with", name)
	label := fmt.Sprintf("field %q", name)
	if !vars.ValidName(name) {
		c.add(path, "invalid field name %q (letters, digits and _, not starting with a digit)", name)
	}
	typ := f.Type
	if typ == "" {
		typ = "string"
	}
	if !slices.Contains(FieldTypes, typ) {
		c.add(path+".type", "%s: invalid type %q (expected %s)", label, f.Type, strings.Join(FieldTypes, ", "))
		return
	}
	switch {
	case f.Format == "":
	case !slices.Contains(FieldFormats, f.Format):
		c.add(path+".format", "%s: invalid format %q (expected %s)", label, f.Format, strings.Join(FieldFormats, ", "))
	case typ != "string":
		c.add(path+".format", "%s: format %s needs type string", label, f.Format)
	}
	if len(f.ConnectionTypes) > 0 && f.Format != "connection" {
		c.add(path+".connectionTypes", "%s: connectionTypes needs format connection", label)
	}
	if f.Format == "secret" && f.Default != nil {
		c.add(path+".default", "%s: a field for a secret has no default value; the caller passes it, e.g. ${secret:NAME}", label)
	}
	if f.Default != nil && !fieldValueOK(typ, f.Default) {
		c.add(path+".default", "%s: default value %v is not of type %s", label, f.Default, typ)
	}
	for i, e := range f.Enum {
		if !fieldValueOK(typ, e) {
			c.add(fmt.Sprintf("%s.enum[%d]", path, i), "%s: allowed value %v is not of type %s", label, e, typ)
		}
	}
}

// fieldValueOK reports whether a value from the head (default, enum) fits the type.
func fieldValueOK(typ string, v any) bool {
	switch v := v.(type) {
	case string:
		return typ == "string"
	case bool:
		return typ == "boolean"
	case uint64, int64, int:
		return typ == "integer" || typ == "number"
	case float64:
		return typ == "number" || (typ == "integer" && v == float64(int64(v)))
	}
	return false
}

func (c *workflowCheck) compositeOutput(name string, o CompositeOutput) {
	path := keyPath("$.outputs", name)
	label := fmt.Sprintf("output %q", name)
	if !vars.ValidName(name) {
		c.add(path, "invalid output name %q (letters, digits and _, not starting with a digit)", name)
	}
	if o.Type != "" && !slices.Contains(OutputTypes, o.Type) {
		c.add(path+".type", "%s: invalid type %q (expected %s)", label, o.Type, strings.Join(OutputTypes, ", "))
	}
	if strings.TrimSpace(o.Value) == "" {
		c.add(path, `%s: missing required field "value"`, label)
		return
	}
	c.noVariablesIn(path+".value", label, o.Value)
	c.checkExprIn(path+".value", label, o.Value, expr.CompositeRoots)
}

// noVariables reports ${…} in an inner action: a composite action sees no variables,
// environment variables or secrets of the project, only its fields under with: (ADR 0034).
func (c *workflowCheck) noVariables(i int, a *Action) {
	path := fmt.Sprintf("$.actions[%d]", i)
	label := fmt.Sprintf("action %q", a.ID)
	for _, d := range []struct {
		field string
		value string
	}{{"timeout", string(a.Timeout)}, {"joinTimeout", string(a.JoinTimeout)}, {"forEach", a.ForEach}} {
		c.noVariablesIn(path+"."+d.field, label, d.value)
	}
	if a.Retry != nil {
		c.noVariablesIn(path+".retry.backoff", label, string(a.Retry.Backoff))
	}
	code := CodeFields[a.Type]
	for _, k := range sortedKeys(a.With) {
		if !slices.Contains(code, k) {
			c.noVariablesWith(path+".with."+k, label, a.With[k])
		}
	}
}

func (c *workflowCheck) noVariablesWith(path, label string, v any) {
	switch v := v.(type) {
	case string:
		c.noVariablesIn(path, label, v)
	case map[string]any:
		for _, k := range sortedKeys(v) {
			c.noVariablesWith(path+"."+k, label, v[k])
		}
	case []any:
		for i, e := range v {
			c.noVariablesWith(fmt.Sprintf("%s[%d]", path, i), label, e)
		}
	}
}

func (c *workflowCheck) noVariablesIn(path, label, text string) {
	if !strings.Contains(text, "${") {
		return
	}
	refs, err := vars.Parse(text)
	if err != nil || len(refs) == 0 {
		return // a malformed reference is reported where variables are allowed; here only real ones count
	}
	c.add(path, "%s: %s is not available in a composite action; pass the value as a field under with:, e.g. {{ with.name }}", label, refs[0])
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// Validate checks the links between the inner actions (see Workflow.Validate) and warns
// about a category Runnel does not know.
func (c *CompositeAction) Validate() Errors {
	errs := c.Content.Validate()
	if c.Category != "" && !slices.Contains(ActionCategories, c.Category) {
		errs = append(errs, c.src.warnf("$.category", "unknown category %q (known: %s); the action is shown in the group of its project or plugin",
			c.Category, strings.Join(ActionCategories, ", ")))
		errs.Sort()
	}
	return errs
}

// ErrorAt creates an error located at a YAML path of the file, e.g. "$.with.mail", for
// checks outside this package.
func (c *CompositeAction) ErrorAt(path, format string, args ...any) *Error {
	return c.src.errorf(path, format, args...)
}

// LoadCompositeActions reads the composite actions of the project (<name>.action.yaml, ADR
// 0034); those with errors are left out, their problems and those of the names are
// returned with them (warnings too).
func (b *Blocks) LoadCompositeActions() ([]*CompositeAction, Errors, error) {
	return readBlocks(b, KindAction, ReadCompositeAction)
}

// File returns the name of the file as given to ParseCompositeAction.
func (c *CompositeAction) File() string { return c.src.name }

// KeyPath appends a mapping key to a YAML path for ErrorAt, e.g. KeyPath("$.with", "mail").
func KeyPath(parent, key string) string { return keyPath(parent, key) }
