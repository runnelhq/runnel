package composite

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
)

// notAllowed are the action types no composite action may use, with the reason.
var notAllowed = map[string]string{
	"http.response": "the answer to the caller of an http trigger is given by the workflow itself",
}

// NotAllowed returns why no composite action may use the action type typ, or "".
func NotAllowed(typ string) string { return notAllowed[typ] }

// Source is where a composite action comes from (ADR 0034, section 6).
type Source int

// Sources of composite actions.
const (
	// InProject: a <name>.action.yaml in the project folder; fixed paths that leave the
	// project folder are warnings (decision of 2026-12-14, Nachtrag S127b2).
	InProject Source = iota
	// InPlugin: a composite action of a plugin; fixed paths that leave its folder are errors.
	InPlugin
)

// check checks the content of the composite action c from origin against the action types
// of reg: types no composite action may use, fields of format secret (they go only, as
// they are, into fields for secrets), fields of format connection (their connectionTypes
// must suit the inner field) and fixed paths. A composite action of a plugin may use only
// the built-in types and those of its plugin, and its code files stay in the plugin
// folder. Unknown types and configurations are reported by the engine (Load).
func check(c *model.CompositeAction, reg *action.Registry, origin Origin) model.Errors {
	k := &checker{c: c, reg: reg, src: origin.Source, ns: origin.Namespace}
	for i := range c.Actions {
		k.action(i, &c.Actions[i])
	}
	for i, l := range c.Links {
		k.noSecret(fmt.Sprintf("$.links[%d].when", i), fmt.Sprintf("link #%d", i+1), l.When)
	}
	for _, n := range c.OutputNames {
		k.noSecret(model.KeyPath("$.outputs", n)+".value", fmt.Sprintf("output %q", n), c.Outputs[n].Value)
	}
	k.literals()
	return k.errs
}

// literals checks the fields that are passed as written, like in a workflow (ADR 0022,
// 0023): SQL statements, the program of shell.run and scripts.
func (k *checker) literals() {
	has := func(format string) func(typ, field string) bool {
		return func(typ, field string) bool {
			d, ok := k.reg.Descriptor(typ)
			if !ok || d.Schema == nil {
				return false
			}
			prop, _ := d.Schema.Properties.Lookup(field)
			return prop != nil && prop.Format == format
		}
	}
	k.errs = append(k.errs, k.c.Content.CheckSQL(has(schema.FormatSQL))...)
	k.errs = append(k.errs, k.c.Content.CheckProgram(has(schema.FormatProgram))...)
	for _, e := range k.c.Content.CheckScript(has(schema.FormatScript)) {
		if !k.reported(e.Path) { // the code file in a plugin
			k.errs = append(k.errs, e)
		}
	}
}

func (k *checker) reported(path string) bool {
	return slices.ContainsFunc(k.errs, func(e *model.Error) bool { return e.Path == path })
}

type checker struct {
	c    *model.CompositeAction
	reg  *action.Registry
	src  Source
	ns   string // namespace of the composite action
	errs model.Errors
}

func (k *checker) add(path, format string, args ...any) {
	k.errs = append(k.errs, k.c.ErrorAt(path, format, args...))
}

func (k *checker) action(i int, a *model.Action) {
	path := fmt.Sprintf("$.actions[%d]", i)
	label := fmt.Sprintf("action %q", a.ID)
	if why, ok := notAllowed[a.Type]; ok {
		k.add(path+".type", "%s: type %s is not allowed in a composite action; %s", label, a.Type, why)
	}
	if k.src == InPlugin {
		if why := pluginTypeProblem(a.Type, k.ns); why != "" {
			k.add(path+".type", "%s: %s", label, why)
		}
	}
	k.noSecret(path+".forEach", label+" forEach", a.ForEach)
	var props schema.Properties
	d, ok := k.reg.Descriptor(a.Type)
	if ok && d.Schema != nil {
		props = d.Schema.Properties
	}
	// Composite actions of the project may use its internal ones; those of plugins
	// (S129a) only the internal ones of their plugin.
	if ok && d.Internal && model.TypeNamespace(a.Type) != k.ns {
		k.add(path+".type", "%s: %s", label, InternalUse(a.Type))
	}
	for _, name := range sortedKeys(a.With) {
		fpath := path + ".with." + name
		prop, _ := props.Lookup(name)
		switch {
		case prop != nil && prop.Format == schema.FormatSecret:
			k.secretField(fpath, label, a.With[name])
		case prop != nil && prop.Format == schema.FormatConnection:
			k.connectionField(fpath, label, prop, a.With[name])
		case prop != nil && prop.Format == schema.FormatScript && prop.Path && k.src == InPlugin:
			k.codeFile(fpath, label, name, a.With[name])
		default:
			if prop != nil && prop.Path {
				k.fixedPaths(fpath, label, name, a.With[name])
			}
			k.noSecretIn(fpath, label, a.With[name])
		}
	}
}

// pluginTypeProblem tells why a composite action of the plugin with namespace own must
// not use the type typ (ADR 0034, section 6); "" if it may: built-in types and those of
// its own plugin, also of its program.
func pluginTypeProblem(typ, own string) string {
	ns := model.TypeNamespace(typ)
	switch {
	case typ == "core.run-workflow" || typ == "core.run-pipeline":
		return fmt.Sprintf("type %s is not allowed in a composite action of a plugin; its names mean files of a project, use a composite action of the plugin instead", typ)
	case typ == model.GetStateType || typ == model.SetStateType:
		return fmt.Sprintf("type %s is not allowed in a composite action of a plugin; the state belongs to the project, take the value as a field and return it as an output instead", typ)
	case ns == own || model.IsBuiltinNamespace(ns):
		return ""
	case ns == model.ProjectNamespace:
		return fmt.Sprintf("type %s is not allowed in a composite action of a plugin; a plugin does not depend on the project", typ)
	}
	return fmt.Sprintf("type %s is not allowed in a composite action of a plugin; it may use the built-in types and those of its own plugin (%s.*)", typ, own)
}

// codeFile checks a code file (file of core.script and shell.powershell) in a composite
// action of a plugin: a fixed path inside the folder of the plugin, against which it is
// resolved when it runs (ADR 0034).
func (k *checker) codeFile(path, label, field string, v any) {
	f, ok := v.(string)
	switch {
	case !ok || f == "":
	case expressions.MatchString(f):
		k.add(path, "%s: field %q: the code file of a composite action of a plugin must be fixed, without {{ … }}", label, field)
	case pathProblem(f) != "":
		k.add(path, "%s: field %q: code file %q leaves the folder of the plugin; code of a plugin stays in its folder", label, field, f)
	}
}

// secretField checks a field for a secret of an inner action: a fixed value, or a field
// of format secret as it is, {{ with.name }}; a mapping of secrets (e.g. env of
// shell.run) the same for each value.
func (k *checker) secretField(path, label string, v any) {
	if m, ok := v.(map[string]any); ok {
		for _, key := range sortedKeys(m) {
			k.secretField(path+"."+key, label, m[key])
		}
		return
	}
	s, ok := v.(string)
	if !ok || !strings.Contains(s, "{{") {
		return
	}
	name, whole := wholeField(s)
	switch f, known := k.c.With[name]; {
	case !whole:
		k.add(path, "%s: a field for a secret takes a field of format secret as it is, e.g. {{ with.password }}", label)
	case !known:
		return // an unknown name is reported by the check of the expressions
	case f.Format != "secret":
		k.add(path, "%s: field %q is not a secret; give it format: secret, so that the caller passes ${secret:NAME}", label, name)
	}
}

// connectionField checks a field of format connection that takes a field of the call:
// that field must be of format connection, and its connectionTypes must be accepted by
// the inner field.
func (k *checker) connectionField(path, label string, prop *schema.Schema, v any) {
	k.noSecretIn(path, label, v)
	s, _ := v.(string)
	name, whole := wholeField(s)
	f, known := k.c.With[name]
	if !whole || !known {
		return
	}
	if f.Format != "connection" {
		k.add(path, "%s: field %q is not a connection; give it format: connection and connectionTypes", label, name)
		return
	}
	if len(prop.Connection) == 0 {
		return
	}
	if len(f.ConnectionTypes) == 0 {
		k.add(model.KeyPath("$.with", name), "field %q: connectionTypes are missing; %s accepts %s", name, label, strings.Join(prop.Connection, ", "))
		return
	}
	for _, t := range f.ConnectionTypes {
		if !slices.Contains(prop.Connection, t) {
			k.add(model.KeyPath("$.with", name)+".connectionTypes", "field %q: %s does not accept connections of type %s (accepted: %s)",
				name, label, t, strings.Join(prop.Connection, ", "))
		}
	}
}

// noSecretIn reports fields of format secret used in v outside a field for secrets.
func (k *checker) noSecretIn(path, label string, v any) {
	switch v := v.(type) {
	case string:
		k.noSecret(path, label, v)
	case map[string]any:
		for _, key := range sortedKeys(v) {
			k.noSecretIn(path+"."+key, label, v[key])
		}
	case []any:
		for i, e := range v {
			k.noSecretIn(fmt.Sprintf("%s[%d]", path, i), label, e)
		}
	}
}

func (k *checker) noSecret(path, label, text string) {
	for _, name := range withRefs(text) {
		if name == "" {
			if k.hasSecrets() {
				k.add(path, "%s: with as a whole holds fields of format secret; name the fields you need, e.g. {{ with.folder }}", label)
			}
			return
		}
		if k.c.With[name].Format == "secret" {
			k.add(path, "%s: field %q is a secret; it may only go into a field for secrets, as {{ with.%s }}", label, name, name)
			return
		}
	}
}

func (k *checker) hasSecrets() bool {
	for _, f := range k.c.With {
		if f.Format == "secret" {
			return true
		}
	}
	return false
}

var (
	expressions = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)
	// withRef finds with, with.name and with["name"] in the code of an expression.
	withRef   = regexp.MustCompile(`\bwith\b(?:\s*\.\s*([A-Za-z_][A-Za-z0-9_]*)|\s*\[\s*["']([^"']*)["']\s*\])?`)
	wholeWith = regexp.MustCompile(`^\{\{\s*with\s*\.\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}$`)
)

// withRefs returns the fields of with named in the expressions of text; "" for with as
// a whole (or with an index that is not a name).
func withRefs(text string) []string {
	var out []string
	for _, e := range expressions.FindAllStringSubmatch(text, -1) {
		for _, m := range withRef.FindAllStringSubmatch(e[1], -1) {
			out = append(out, m[1]+m[2])
		}
	}
	return out
}

// wholeField returns the name of the field when text is exactly {{ with.name }}.
func wholeField(text string) (string, bool) {
	m := wholeWith.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Circles reports composite actions that call themselves, also over others (ADR 0034):
// types holds the composite actions by type name. Each circle is reported once, at the
// inner action of the first composite action of the circle (by type name) that starts it.
func Circles(types map[string]*model.CompositeAction) model.Errors {
	var errs model.Errors
	reported := map[string]bool{}
	for _, typ := range sortedKeys(types) {
		chain := circle(types, typ, []string{typ}, map[string]bool{})
		if chain == nil {
			continue
		}
		key := circleKey(chain)
		if reported[key] {
			continue
		}
		reported[key] = true
		c := types[typ]
		i := slices.IndexFunc(c.Actions, func(a model.Action) bool { return a.Type == chain[1] })
		errs = append(errs, c.ErrorAt(fmt.Sprintf("$.actions[%d].type", i), "%s calls itself: %s", typ, strings.Join(chain, " → ")))
	}
	return errs
}

// circle returns the chain from chain[0] back to itself, or nil.
func circle(types map[string]*model.CompositeAction, typ string, chain []string, seen map[string]bool) []string {
	seen[typ] = true
	for _, a := range types[typ].Actions {
		if a.Type == chain[0] {
			return append(slices.Clone(chain), a.Type)
		}
		if _, ok := types[a.Type]; ok && !seen[a.Type] {
			if c := circle(types, a.Type, append(chain, a.Type), seen); c != nil {
				return c
			}
		}
	}
	return nil
}

// circleKey identifies a circle independent of where it starts.
func circleKey(chain []string) string {
	members := slices.Clone(chain[:len(chain)-1])
	slices.Sort(members)
	return strings.Join(members, ",")
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}
