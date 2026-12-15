// Package editing serves the requests of the editor that read, check and change the
// content of files (runnel serve): the catalog and schemas, checking files, editing the
// canvas and forms, copying nodes, detecting fields, previewing pipelines, trying
// expressions and testing connections.
package editing

import (
	"sync"
	"time"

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

	// EvalTimeout is how long the server waits for an evaluation (DefaultEvalTimeout).
	EvalTimeout time.Duration
	// EvalSlots limits the evaluations at once (EvalConcurrency); required. A slot is
	// free only when its evaluation has ended: after EvalTimeout the evaluation stops at
	// its next check (a function, a round of a list function), soon after the answer.
	EvalSlots chan struct{}
	// ConnectionTestTimeout limits a test of a connection (ADR 0022, section 8;
	// DefaultConnectionTestTimeout).
	ConnectionTestTimeout time.Duration
	// TestTimeout ends a test run from the editor (DefaultTestTimeout); TestSlots limits
	// the tests at once (TestConcurrency); required.
	TestTimeout time.Duration
	TestSlots   chan struct{}
}

// Defaults of the limits of the API.
const (
	DefaultEvalTimeout           = time.Second
	EvalConcurrency              = 2
	DefaultConnectionTestTimeout = 15 * time.Second
)
