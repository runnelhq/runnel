package core

import "github.com/runnelhq/runnel/internal/action"

// core.dummy does nothing and always succeeds. It serves as a collection point in the
// design: several branches lead into the dummy (with the join mode of choice, e.g.
// join: all or first), and the following steps hang off the dummy only. When the
// branches change, the following steps keep their links (as known from Apache Hop).
var dummyDefinition = action.Definition{
	Type:        "core.dummy",
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Dummy",
	Description: "Does nothing; collects branches into one point",
	New:         newNoop("core.dummy"),
	Reference:   action.Reference{Errors: "Never fails."},
}
