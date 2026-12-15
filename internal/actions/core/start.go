package core

import "github.com/runnelhq/runnel/internal/action"

// core.start: entry point of every workflow; it has no configuration and always succeeds.
var startDefinition = action.Definition{
	Type:        "core.start",
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Start",
	Description: "Entry point of the workflow",
	New:         newNoop("core.start"),
	Reference:   action.Reference{Errors: "Never fails."},
}
