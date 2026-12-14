package composite

import (
	"fmt"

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
	l := &loader{types: map[string]*model.CompositeAction{}, broken: map[string]bool{}}
	for _, c := range cs {
		l.types[Type(model.ProjectNamespace, c)] = c
	}
	errs = append(errs, Circles(l.types)...)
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
	reg = base.With(l.definitions(), nil) // with the final state of broken
	errs.Sort()
	return reg, errs, nil
}

type loader struct {
	types  map[string]*model.CompositeAction
	broken map[string]bool
	reg    func() *action.Registry
}

// definitions returns the action types of the composite actions; those with errors (in
// broken) fail when used.
func (l *loader) definitions() []action.Definition {
	defs := make([]action.Definition, 0, len(l.types))
	for _, typ := range sortedKeys(l.types) {
		c := l.types[typ]
		d := Definition(c, typ, l.reg)
		if l.broken[typ] {
			d.New = func(map[string]any) (action.Action, error) {
				return nil, fmt.Errorf("the composite action %s cannot be used because of errors in %s", typ, c.File())
			}
		}
		defs = append(defs, d)
	}
	return defs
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
	own := append(Check(c, reg, InProject), workflow.Check(c.Content, workflow.Options{Registry: reg, Call: &workflow.Call{}})...)
	if own.HasErrors() {
		l.broken[typ] = true
	}
	return append(errs, own...)
}
