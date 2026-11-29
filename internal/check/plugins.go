package check

import (
	"context"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/plugin"
	"github.com/runnelhq/runnel/internal/transform"
)

// builtinConnectionTypes are the connection types built into Runnel (ADR 0022).
var builtinConnectionTypes = connections.Builtin()

// WithPlugins returns reg with the action types of the trusted plugins of the project in
// projectDir and hints for those that cannot be used (ADR 0019, S49b2); reg itself
// without a project, without plugins or without a configuration folder for approvals.
func WithPlugins(reg *action.Registry, projectDir string) *action.Registry {
	if reg == nil || projectDir == "" {
		return reg
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return reg
	}
	return plugin.Registry(context.Background(), reg, projectDir, store)
}

// WithPluginTransforms returns reg with the transform types of the trusted plugins of
// the project in projectDir and hints for those that cannot be used (S50a); reg itself
// without a project, without plugins or without a configuration folder for approvals.
func WithPluginTransforms(reg *transform.Registry, projectDir string) *transform.Registry {
	if reg == nil || projectDir == "" {
		return reg
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return reg
	}
	return plugin.Transforms(context.Background(), reg, projectDir, store)
}

// ConnectionTypes returns the built-in connection types with those of the trusted plugins
// of the project in projectDir and hints for plugins that cannot be used (S49c); only the
// built-in ones for projectDir "".
func ConnectionTypes(projectDir string) *connection.Registry {
	if projectDir == "" {
		return builtinConnectionTypes
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return builtinConnectionTypes
	}
	return plugin.ConnectionTypes(context.Background(), builtinConnectionTypes, projectDir, store)
}
