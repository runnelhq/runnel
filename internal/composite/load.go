package composite

import (
	"fmt"
	"path"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
)

// Load returns base with the composite actions of the project of blocks as types
// project.<name> (ADR 0034), and the problems of their files: of reading, circles, the
// checks of Check (InProject) and of the engine for the content (types, configurations).
// A composite action with errors stays in the registry, so that the editor shows it and a
// caller gets a clear message: using it is an error that names its file. Without blocks
// or composite actions it returns base. err is for a file that cannot be read.
func Load(base *action.Registry, blocks *model.Blocks) (*action.Registry, model.Errors, error) {
	cs, errs, err := blocks.LoadCompositeActions()
	if err != nil || len(cs) == 0 {
		return base, errs, err
	}
	reg, more := LoadActions(base, cs, Origin{Namespace: model.ProjectNamespace, Source: InProject})
	errs = append(errs, more...)
	errs.Sort()
	return reg, errs, nil
}

// Origin is where composite actions come from: their namespace and source, and for a
// plugin its folder, against which their code files are resolved (ADR 0034).
type Origin struct {
	Namespace string
	Source    Source
	// Plugin and Dir are the name and folder of the plugin; "" in the project.
	Plugin, Dir string
	// Folder is the folder of the plugin relative to the project with "/", e.g.
	// plugins/msgraph: the descriptors name their files below it (Definition.File).
	Folder string
}

// LoadActions returns base with the composite actions cs from origin as types
// <namespace>.<name>, and their problems: circles, the checks of Check and of the engine
// for the content. Those with errors stay in the registry and fail when used (Load).
func LoadActions(base *action.Registry, cs []*model.CompositeAction, origin Origin) (*action.Registry, model.Errors) {
	l := &loader{types: map[string]*model.CompositeAction{}, broken: map[string]bool{}, origin: origin}
	for _, c := range cs {
		l.types[Type(origin.Namespace, c)] = c
	}
	errs := Circles(l.types)
	for typ := range l.types {
		if circle(l.types, typ, []string{typ}, map[string]bool{}) != nil {
			l.broken[typ] = true
		}
	}
	// Checked in the order of calls, callees first, so that a caller of a composite
	// action with errors is told so (circles are left out above).
	var reg *action.Registry
	l.reg = func() *action.Registry { return reg } // the registry of the run, for nesting
	done := map[string]bool{}
	for _, typ := range sortedKeys(l.types) {
		errs = append(errs, l.check(typ, base, done)...)
	}
	l.base = base
	reg = base.With(l.definitions(), nil) // with the final state of broken
	return reg, errs
}

type loader struct {
	types  map[string]*model.CompositeAction
	broken map[string]bool
	reg    func() *action.Registry
	origin Origin
	// base is the registry without the composite actions; set when they are checked, for
	// the reach of their content.
	base *action.Registry
}

// definitions returns the action types of the composite actions; those with errors (in
// broken) fail when used.
func (l *loader) definitions() []action.Definition {
	defs := make([]action.Definition, 0, len(l.types))
	for _, typ := range sortedKeys(l.types) {
		c := l.types[typ]
		d := Definition(c, typ, l.reg)
		if l.origin.Dir != "" {
			d = withCodeDir(d, l.origin.Dir)
		}
		d.Plugin = l.origin.Plugin
		d.Reach = l.reach(typ, map[string]bool{})
		d.File = l.origin.FileOf(c)
		if l.broken[typ] {
			d.New = func(map[string]any) (action.Action, error) {
				return nil, fmt.Errorf("the composite action %s cannot be used because of errors in %s", typ, c.File())
			}
		}
		defs = append(defs, d)
	}
	return defs
}

// reach is the reach of a composite action by its content (ADR 0033, section 3): inside
// the run if every step is, otherwise outside. Calls of workflows or pipelines in the
// content count as outside, as do types that are unknown or in a circle.
func (l *loader) reach(typ string, seen map[string]bool) action.Reach {
	if l.base == nil || l.broken[typ] || seen[typ] {
		return action.Outside
	}
	seen[typ] = true
	defer delete(seen, typ) // only the path is a circle, not a type used twice
	for _, a := range l.types[typ].Actions {
		if _, ok := l.types[a.Type]; ok {
			if l.reach(a.Type, seen) != action.Inside {
				return action.Outside
			}
			continue
		}
		if d, ok := l.base.Lookup(a.Type); !ok || d.Reach != action.Inside {
			return action.Outside
		}
	}
	return action.Inside
}

// FileOf returns the file of the composite action c of a plugin relative to the project
// with "/" (Folder); "" in the project or outside the plugin folder.
func (o Origin) FileOf(c *model.CompositeAction) string {
	if o.Folder == "" {
		return ""
	}
	rel, err := filepath.Rel(o.Dir, filepath.FromSlash(c.File()))
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return path.Join(o.Folder, filepath.ToSlash(rel))
}

// check checks the composite action typ after the composite actions it calls, against a
// registry with the state of broken so far.
func (l *loader) check(typ string, base *action.Registry, done map[string]bool) model.Errors {
	if done[typ] {
		return nil
	}
	done[typ] = true
	c := l.types[typ]
	var errs model.Errors
	for _, a := range c.Actions {
		if _, ok := l.types[a.Type]; ok && !l.broken[a.Type] {
			errs = append(errs, l.check(a.Type, base, done)...)
		}
	}
	if l.broken[typ] {
		return errs // in a circle, reported by Circles
	}
	reg := base.With(l.definitions(), nil)
	own := append(check(c, reg, l.origin), workflow.Check(c.Content, workflow.Options{Registry: reg, Call: &workflow.Call{}})...)
	if own.HasErrors() {
		l.broken[typ] = true
	}
	return append(errs, own...)
}
