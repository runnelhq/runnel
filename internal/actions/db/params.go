package db

import (
	"maps"

	"github.com/runnelhq/runnel/internal/action"
)

// decodeParams decodes with into v and returns the values of params as they are. In the
// schema they are texts (a promise since 1.0), but a value that is one expression keeps
// its type, e.g. the number of {{ results.max.output.value }}; sqldb.Args takes them all.
func decodeParams(with map[string]any, v any) (map[string]any, error) {
	params, ok := with["params"].(map[string]any)
	if ok {
		texts := make(map[string]any, len(params))
		for name := range params {
			texts[name] = ""
		}
		with = maps.Clone(with)
		with["params"] = texts
	}
	return params, action.DecodeConfig(with, v)
}
