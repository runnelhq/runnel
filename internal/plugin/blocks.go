package plugin

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/plugintrust"
)

// Composite actions of plugins (ADR 0034, S129a): files <name>.action.yaml in the folder
// of a trusted plugin are the action types <namespace>.<name>, read without starting its
// program. They may use the built-in types and those of their plugin only.

// Actions returns base with the action types of the trusted plugins of the project in
// projectDir: those their programs describe and their composite actions; hints for the
// namespaces of plugins that cannot be used (not trusted, changed, failing to start).
// The problems are those of the files of the composite actions, for runnel validate.
// blocks are the building blocks of the project if known; nil: its folder is walked.
func Actions(ctx context.Context, base *action.Registry, projectDir string, blocks *model.Blocks, store plugintrust.Store) (*action.Registry, model.Errors) {
	if projectDir == "" {
		return base, nil
	}
	plugins := pluginsOf(projectDir, blocks)
	if len(plugins) == 0 {
		return base, nil
	}
	var defs []action.Definition
	hints := map[string]string{}
	entries := make([]entry, 0, len(plugins))
	names := slices.Sorted(mapKeys(plugins))
	for _, name := range names {
		e := lookup(ctx, projectDir, plugins[name], store)
		defs = append(defs, e.defs...)
		if e.hint != "" {
			hints[plugins[name].Namespace] = e.hint
		}
		entries = append(entries, e)
	}
	reg := base.With(defs, hints)
	var errs model.Errors
	for i, name := range names {
		var more model.Errors
		reg, more = withBlocks(reg, projectDir, plugins[name], entries[i])
		errs = append(errs, more...)
	}
	errs.Sort()
	return reg, errs
}

// pluginsOf returns the plugins of the project in projectDir, read from their files; blocks
// are its building blocks if known. Problems of the files are reported with the project.
func pluginsOf(projectDir string, blocks *model.Blocks) map[string]*model.Plugin {
	blocks, err := model.BlocksOf(projectDir, blocks)
	if err != nil {
		return nil
	}
	plugins, _ := blocks.Saved().LoadPlugins()
	return plugins
}

// Blocks returns base with the composite actions of the trusted plugins of the project in
// projectDir, without starting any plugin (runnel catalog); those using types of the
// program of their plugin cannot be checked here and fail when used.
func Blocks(base *action.Registry, projectDir string, store plugintrust.Store) *action.Registry {
	plugins := pluginsOf(projectDir, nil)
	reg := base
	for _, name := range slices.Sorted(mapKeys(plugins)) {
		p := plugins[name]
		if st, err := Check(projectDir, p, store); err != nil || st.State != plugintrust.Trusted {
			continue
		}
		var e entry
		readBlocks(projectDir, p, &e)
		reg, _ = withBlocks(reg, projectDir, p, e)
	}
	return reg
}

// withBlocks returns reg with the composite actions of the plugin p of the project in
// projectDir as read into e, and the problems of their files.
func withBlocks(reg *action.Registry, projectDir string, p *model.Plugin, e entry) (*action.Registry, model.Errors) {
	errs := slices.Clone(e.blockErrs)
	if len(e.blocks) == 0 {
		return reg, errs
	}
	reg, more := composite.LoadActions(reg, e.blocks, composite.Origin{
		Namespace: p.Namespace, Source: composite.InPlugin, Plugin: p.Name, Dir: p.Dir, Folder: folderOf(projectDir, p.Dir)})
	return reg, append(errs, more...)
}

// readBlocks reads the composite actions of the plugin p of the project in projectDir into
// e: their files, and their descriptors (with the file relative to the project) with the
// types of its program; the same type from the program and from a file is an error at
// the file, the type of the program stays.
func readBlocks(projectDir string, p *model.Plugin, e *entry) {
	origin := composite.Origin{Dir: p.Dir, Folder: folderOf(projectDir, p.Dir)}
	blocks, err := model.ScanPlugin(p.Dir)
	var cs []*model.CompositeAction
	if err == nil {
		cs, e.blockErrs, err = blocks.LoadCompositeActions()
	}
	if err != nil {
		e.hint = fmt.Sprintf("plugin %q: its composite actions cannot be read: %v", p.Name, err)
		return
	}
	program := map[string]bool{}
	for _, d := range e.desc.Actions {
		program[d.Type] = true
	}
	for _, c := range cs {
		typ := composite.Type(p.Namespace, c)
		if program[typ] {
			e.blockErrs = append(e.blockErrs, c.ErrorAt("$", "the program of plugin %q offers the action %s too; rename the file or the action of the program", p.Name, typ))
			continue
		}
		e.blocks = append(e.blocks, c)
		d := composite.Descriptor(c, typ)
		d.Plugin, d.File = p.Name, origin.FileOf(c)
		e.desc.Actions = append(e.desc.Actions, d)
	}
}

// Uses returns what the composite actions of the plugin p use (types, hosts), read from
// its files without loading them, so that it can be shown before p is trusted (ADR
// 0034); reg gives the schemas of the built-in types. ok is false without composite
// actions; files with errors are left out (they cannot run).
func Uses(p *model.Plugin, reg *action.Registry) (u composite.Usage, ok bool, err error) {
	blocks, err := model.ScanPlugin(p.Dir)
	if err != nil {
		return u, false, err
	}
	cs, _, err := blocks.LoadCompositeActions()
	if err != nil || len(cs) == 0 {
		return u, false, err
	}
	return composite.Uses(cs, reg), true, nil
}

// folderOf returns the folder dir of a plugin relative to the project in projectDir with
// "/", e.g. plugins/tax; "" if it is not below it.
func folderOf(projectDir, dir string) string {
	rel, err := filepath.Rel(projectDir, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}
