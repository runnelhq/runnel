package prepare

import (
	"maps"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// TriggerParamsLayer names the layer of the params of a trigger file in the scope of a run.
const TriggerParamsLayer = "trigger parameters"

// StartParams returns all parameter values of a start: those of the trigger file and
// the given ones, which take precedence; nil without any.
func StartParams(fixed, given map[string]string) map[string]string {
	if len(fixed) == 0 {
		return given
	}
	out := maps.Clone(fixed)
	maps.Copy(out, given)
	return out
}

// withTriggerParams adds the params of a trigger file to the scope of a run, just below
// the values given at start. Unlike those they were written by the author of the
// project, so ${…} in them is resolved (K22).
func withTriggerParams(scope *vars.Scope, fixed map[string]string) *vars.Scope {
	if len(fixed) == 0 {
		return scope
	}
	return scope.InsertBefore(model.ParametersLayer, vars.Layer{Name: TriggerParamsLayer, Values: fixed})
}
