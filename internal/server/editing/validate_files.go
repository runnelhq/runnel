package editing

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/triggers"
)

// validateText checks project.yaml, an environment or a trigger file from the text in the
// editor (E10), like "runnel validate": fields and, for a trigger, its target, environment
// and parameters against the project and its name against the other trigger files.
func (api *API) validateText(kind, name string, data []byte) (model.Errors, error) {
	var err error
	switch kind {
	case "project":
		exists := func(env string) bool {
			_, err := os.Stat(filepath.Join(api.Proj.Dir, model.EnvironmentsDir, env+".yaml"))
			return err == nil
		}
		var p *model.Project
		if p, err = model.ReadProject(name, data, exists); err == nil {
			diags := append(p.InlineSecretWarnings(), check.OnError(p.ErrorAt, p.WarningAt, p.Settings.OnError, api.Proj.Dir, "")...)
			diags.Sort()
			return diags, nil
		}
	case "environment":
		var env *model.Environment
		if env, err = model.ReadEnvironment(name, data); err == nil {
			return env.InlineSecretWarnings(), nil
		}
	case "connection":
		var c *model.Connection
		if c, err = model.ReadConnection(name, data); err == nil {
			p, _ := model.LoadProject(api.Proj.Dir)
			diags := check.Connection(c, p, "")
			diags.Sort()
			return diags, nil
		}
	case "plugin":
		_, err = model.ReadPlugin(name, data)
	case "trigger":
		var t *model.Trigger
		if t, err = model.ParseTrigger(name, data); err == nil {
			return api.checkTrigger(t, name), nil
		}
	}
	if diags, ok := errors.AsType[model.Errors](err); ok {
		diags.Sort()
		return diags, nil
	}
	return nil, err
}

// checkTrigger checks a trigger against the project (a project with errors is left out,
// as in the scheduler) and its name against the saved trigger files.
func (api *API) checkTrigger(t *model.Trigger, name string) model.Errors {
	p, _ := model.LoadProject(api.Proj.Dir)
	diags := triggers.CheckTrigger(t, p, api.Proj.Dir, api.Secrets, api.Proj.Environment)
	others, _ := model.LoadTriggers(api.Proj.Dir)
	for _, o := range others {
		if o.Name != t.Name {
			continue
		}
		if rel, err := filepath.Rel(api.Proj.Dir, o.File()); err == nil && filepath.ToSlash(rel) != name {
			diags = append(diags, t.ErrorAt("$.name", "trigger name %q is already used by %s", t.Name, model.TriggerFileName(api.Proj.Dir, o.File())))
			break
		}
	}
	diags.Sort()
	return diags
}
