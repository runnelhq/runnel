package check

import (
	"context"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/plugin"
	"github.com/runnelhq/runnel/internal/transform"
)

// builtinConnectionTypes are the connection types built into Runnel (ADR 0022).
var builtinConnectionTypes = connections.Builtin()

// WithPlugins returns reg with the action types of the trusted plugins of the project in
// projectDir and hints for those that cannot be used (ADR 0019, S49b2); reg itself
// without a project, without plugins or without a configuration folder for approvals.
// blocks are the building blocks of the project if known; nil: its folder is walked.
func WithPlugins(reg *action.Registry, projectDir string, blocks *model.Blocks) *action.Registry {
	out, _ := withPlugins(reg, projectDir, blocks)
	return out
}

// withPlugins is WithPlugins with the problems of the composite actions of the trusted
// plugins (ADR 0034).
func withPlugins(reg *action.Registry, projectDir string, blocks *model.Blocks) (*action.Registry, model.Errors) {
	if reg != nil && projectDir != "" {
		if store, err := plugin.DefaultStore(); err == nil {
			return plugin.Actions(context.Background(), reg, projectDir, blocks, store)
		}
	}
	return reg, nil // without a configuration folder for approvals no plugin is usable
}

// ProjectActions returns reg with the action types of the project in projectDir: those of
// its trusted plugins (WithPlugins) and its composite actions project.<name> (ADR 0034).
// blocks are the building blocks of the project if known; nil: the folder is walked. The
// problems of the files of composite actions are reported when they are checked
// (CompositeActions); reg itself without a project.
func ProjectActions(reg *action.Registry, projectDir string, blocks *model.Blocks) *action.Registry {
	if reg == nil || projectDir == "" {
		return reg
	}
	blocks, err := model.BlocksOf(projectDir, blocks)
	if err != nil {
		return reg // reported with the project
	}
	reg = WithPlugins(reg, projectDir, blocks)
	out, _, err := composite.Load(reg, blocks)
	if err != nil {
		return reg // a file that cannot be read: reported when the project is checked
	}
	return out
}

// CompositeActions returns the problems of the composite actions of the project in
// projectDir and of its trusted plugins, by file (as named in the messages), on top of
// the action types of reg.
func CompositeActions(reg *action.Registry, projectDir string, blocks *model.Blocks) (model.Errors, error) {
	blocks, err := model.BlocksOf(projectDir, blocks)
	if err != nil {
		return nil, err
	}
	reg, errs := withPlugins(reg, projectDir, blocks)
	_, more, err := composite.Load(reg, blocks)
	errs = append(errs, more...)
	errs.Sort()
	return errs, err
}

// WithPluginTransforms returns reg with the transform types of the trusted plugins of
// the project in projectDir and hints for those that cannot be used (S50a); reg itself
// without a project, without plugins or without a configuration folder for approvals.
// blocks are the building blocks of the project if known; nil: its folder is walked.
func WithPluginTransforms(reg *transform.Registry, projectDir string, blocks *model.Blocks) *transform.Registry {
	if reg == nil || projectDir == "" {
		return reg
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return reg
	}
	return plugin.Transforms(context.Background(), reg, projectDir, blocks, store)
}

// ConnectionTypes returns the built-in connection types with those of the trusted plugins
// of the project in projectDir and hints for plugins that cannot be used (S49c); only the
// built-in ones for projectDir "". blocks: see WithPlugins.
func ConnectionTypes(projectDir string, blocks *model.Blocks) *connection.Registry {
	if projectDir == "" {
		return builtinConnectionTypes
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return builtinConnectionTypes
	}
	return plugin.ConnectionTypes(context.Background(), builtinConnectionTypes, projectDir, blocks, store)
}
