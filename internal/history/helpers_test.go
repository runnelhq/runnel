package history

import "context"

// Single changes and the list without filters, for the tests: the manager writes many
// changes in one transaction (Store.Update) and reads with filters (Store.Find).

// PutRun inserts or replaces a run; its sign of life is set to now.
func (s *Store) PutRun(ctx context.Context, r Run) error {
	return s.Update(ctx, func(tx *Tx) error { return tx.PutRun(ctx, r) })
}

// PutNode inserts or replaces the state of an action or transform of a run.
func (s *Store) PutNode(ctx context.Context, runID string, n Node) error {
	return s.Update(ctx, func(tx *Tx) error { return tx.PutNode(ctx, runID, n) })
}

// AddLog appends log lines of a run (see Tx.AddLog).
func (s *Store) AddLog(ctx context.Context, runID string, lines []LogLine) error {
	return s.Update(ctx, func(tx *Tx) error { return tx.AddLog(ctx, runID, lines) })
}

// Delete removes a run with its actions and log.
func (s *Store) Delete(ctx context.Context, id string) error {
	return s.Update(ctx, func(tx *Tx) error { return tx.Delete(ctx, id) })
}

// List returns the newest runs first, at most limit.
func (s *Store) List(ctx context.Context, limit int) ([]Run, error) {
	return s.Find(ctx, Filter{Limit: limit})
}
