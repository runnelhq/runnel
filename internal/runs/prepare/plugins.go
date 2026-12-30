package prepare

import (
	"context"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/conntest"
	"github.com/runnelhq/runnel/internal/plugin"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// pluginStreams runs the transforms of plugins of a pipeline run; nil without a project.
func pluginStreams(projectDir, environment string, mask *vars.Mask) transform.PluginRunner {
	if s := newPluginSession(projectDir, environment, mask); s != nil {
		return s
	}
	return nil // not a typed nil in the interface
}

// pluginSession runs the actions of plugins of a run; nil without a project.
func pluginSession(projectDir, environment string, mask *vars.Mask) action.PluginRunner {
	if s := newPluginSession(projectDir, environment, mask); s != nil {
		return s
	}
	return nil
}

// newPluginSession starts the plugins of a run on demand; nil without a project or
// without the store of the trusted plugins.
func newPluginSession(projectDir, environment string, mask *vars.Mask) *plugin.Session {
	if projectDir == "" {
		return nil
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return nil
	}
	var m func(string) string
	if mask != nil {
		m = mask.String
	}
	return plugin.NewSession(projectDir, environment, store, m)
}

// TestConnection tests a resolved connection of the project in projectDir: built-in types
// with their own checks, types of plugins with connection.test of the plugin (S49c).
func TestConnection(ctx context.Context, projectDir string, c connection.Resolved, mask *vars.Mask) (string, error) {
	if _, ok := check.ConnectionTypes("", nil).Lookup(c.Type); ok || projectDir == "" {
		return conntest.Run(ctx, c)
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		return "", err
	}
	var m func(string) string
	if mask != nil {
		m = mask.String
	}
	return plugin.TestConnection(ctx, projectDir, store, c, m)
}
