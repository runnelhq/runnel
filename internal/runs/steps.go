package runs

import (
	"errors"

	"github.com/runnelhq/runnel/internal/stepdata"
)

// ErrNoStepData is returned by StepData and Steps when no data is kept for the run: it
// was not the last run started in the editor, or it is a pipeline (E23a).
var ErrNoStepData = errors.New("no data kept for this run")

// Steps lists the actions with data of the last run started in the editor (E23a).
func (m *Manager) Steps(runID string) ([]stepdata.Summary, error) {
	rec := m.stepsOf(runID)
	if rec == nil {
		return nil, ErrNoStepData
	}
	return rec.Steps(), nil
}

// StepData returns the data of an action in the last run started in the editor (E23a):
// execution run (from 1; 0: the last) and entry of forEach (from 1; 0: the whole step).
// stepdata.ErrNoStep: no such action, execution or entry.
func (m *Manager) StepData(runID, actionID string, run, entry int) (stepdata.Data, error) {
	rec := m.stepsOf(runID)
	if rec == nil {
		return stepdata.Data{}, ErrNoStepData
	}
	d, err := rec.Step(actionID, run, entry)
	d.RunID = runID
	return d, err
}

// Links lists the links of the last run started in the editor with their result (E23d1).
func (m *Manager) Links(runID string) ([]stepdata.LinkData, error) {
	rec := m.stepsOf(runID)
	if rec == nil {
		return nil, ErrNoStepData
	}
	return rec.Links(), nil
}

// ExprContext returns the context of an expression in a field of the last run started in
// the editor (E25a). ErrNoStepData: the run has no data; stepdata.ErrNoStep: no such
// field, execution or entry.
func (m *Manager) ExprContext(runID string, f stepdata.ExprField) (stepdata.ExprContext, error) {
	rec := m.stepsOf(runID)
	if rec == nil {
		return stepdata.ExprContext{}, ErrNoStepData
	}
	return rec.ExprContext(f)
}

func (m *Manager) stepsOf(runID string) *stepdata.Recorder {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.steps == nil || m.stepsRun != runID {
		return nil
	}
	return m.steps
}
