// Package editing serves the requests of the editor that read, check and change the
// content of files (runnel serve): the catalog and schemas, checking files, editing the
// canvas and forms, copying nodes, detecting fields, previewing pipelines, trying
// expressions and testing connections.
package editing

import (
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/transform"
)

// API answers the requests for checking and editing files of the project.
type API struct {
	Proj *project.Folder
	// Registry and Transforms are the built-in actions and transforms; nil leaves them out.
	Registry   *action.Registry
	Transforms *transform.Registry
	// Secrets is the local secret store of the project, for previews, detecting fields and
	// testing connections.
	Secrets secretstore.Source
	// Runs holds the runs of the editor, whose data the expressions can be tried on.
	Runs *runs.Manager
	// Testing holds the names of connections being tested (one test each at a time).
	Testing sync.Map
}
