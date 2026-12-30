// Package state keeps values between the runs of a project (ADR 0036), e.g. up to which
// point in time rows were loaded: core.get-state reads them, core.set-state notes new
// ones, and all of them are stored together when the outer run has succeeded. A run that
// fails leaves the state as it was, so that data may be loaded again, but never missed.
package state

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/vars"
)

// Limits (ADR 0036): the state is for markers, not for records.
const (
	// MaxValueBytes is the largest value as stored.
	MaxValueBytes = 64 << 10
	// MaxKeys is the number of keys per project and environment.
	MaxKeys = 10000
	// MaxKeyLength is the longest key.
	MaxKeyLength = 200
)

// saveTimeout limits storing the values at the end of a run, also when it was cancelled
// at that moment.
const saveTimeout = 30 * time.Second

// maxShown is how many keys are named in the log when a run does not store them.
const maxShown = 10

// changed is the revision of a key that was changed while the run was reading it; it never
// matches the stored one.
const changed = -1

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// CheckKey checks the characters and the length of a key.
func CheckKey(key string) error {
	switch {
	case len(key) > MaxKeyLength:
		return fmt.Errorf("the key has %d characters, more than %d", len(key), MaxKeyLength)
	case !keyPattern.MatchString(key):
		return fmt.Errorf("invalid key %q (letters, digits, '.', '_' and '-')", key)
	}
	return nil
}

// Config says where the state of a project is and which runs change it.
type Config struct {
	// Dir is the folder of the project's run history, where the state is kept too; empty:
	// there is none, and both actions fail.
	Dir string
	// NoSave is why the run only reads the state, e.g. "run from the editor"; empty: a
	// successful run stores its values.
	NoSave string
	// Path is the file of the workflow or pipeline as the run history shows it; empty: as
	// it was given.
	Path string
	// Empty starts with an empty state and stores nothing (tests, ADR 0033; runs of the
	// editor on request, which then say so with NoSave).
	Empty bool
}

// Run is the outer run whose values are stored.
type Run struct {
	Environment string
	ID          string
	// Path is the file of the workflow or pipeline.
	Path string
}

// Entry is the value of a key.
type Entry struct {
	Value   any
	Updated time.Time
}

// State is what a run sees and changes of the state. A called workflow has its own one
// (Call), whose changes count for the caller only after Done. All methods but New may be
// called on a nil *State, that of a run without a project.
type State struct {
	*shared
	parent *State
	// pending are the values set, not stored yet; read is the revision of each key when it
	// was first read (0: it had no value). shared.mu protects both.
	pending map[string]Entry
	read    map[string]int64
}

// shared belongs to the outer run and all workflows it calls.
type shared struct {
	cfg     Config
	run     Run
	secrets vars.Mask // of the run and the workflows and pipelines it calls

	mu sync.Mutex
	// stored are the keys that have a value, to limit their number; nil: not read yet.
	stored map[string]bool
}

// New returns the state of an outer run.
func New(cfg Config, run Run) *State {
	return newState(&shared{cfg: cfg, run: run}, nil)
}

func newState(sh *shared, parent *State) *State {
	return &State{shared: sh, parent: parent, pending: map[string]Entry{}, read: map[string]int64{}}
}

// Secrets collects the secrets of the run, which must not get into the state.
func (s *State) Secrets() *vars.Mask {
	if s == nil {
		return nil
	}
	return &s.secrets
}

// Call returns the state for a workflow, pipeline or composite action called by the run.
func (s *State) Call() *State {
	if s == nil {
		return nil
	}
	return newState(s.shared, s)
}

// Done passes the changes of a call that has succeeded on to its caller. Without it, they
// are dropped.
func (s *State) Done() {
	if s == nil || s.parent == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.Copy(s.parent.pending, s.pending)
	for key, rev := range s.read {
		if known, ok := s.parent.read[key]; ok && known != rev {
			rev = changed // two parts of the run have seen different values
		}
		s.parent.read[key] = rev
	}
}

func (s *State) available(ctx context.Context) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case s == nil:
		return errors.New("there is no state here: the file belongs to no project")
	case s.cfg.Dir == "" && !s.cfg.Empty:
		return errors.New("there is no state here: the folder of the run history is not available")
	}
	return nil
}

// Get returns the value of a key: the one set in this run, else the stored one. ok is
// false if it has none.
func (s *State) Get(ctx context.Context, key string) (e Entry, ok bool, err error) {
	found, err := s.GetAll(ctx, []string{key})
	if err != nil {
		return Entry{}, false, err
	}
	e, ok = found[key]
	return e, ok, nil
}

// GetAll returns the values of several keys as Get does, by key and without those that
// have none. The stored ones are read together, so they are from the same runs.
func (s *State) GetAll(ctx context.Context, keys []string) (map[string]Entry, error) {
	if err := s.available(ctx); err != nil {
		return nil, err
	}
	out := map[string]Entry{}
	var stored []string // not set in this run
	for _, key := range keys {
		if err := CheckKey(key); err != nil {
			return nil, err
		}
		if e, ok := s.set(key); ok {
			out[key] = e
		} else {
			stored = append(stored, key)
		}
	}
	if s.cfg.Empty || len(stored) == 0 {
		return out, nil
	}
	found, revs, err := load(ctx, s.cfg.Dir, s.run.Environment, stored)
	if err != nil {
		return nil, err
	}
	maps.Copy(out, found)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range stored {
		if _, ok := s.read[key]; !ok {
			s.read[key] = revs[key]
		}
	}
	return out, nil
}

// set returns the value set in this run.
func (s *State) set(key string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for l := s; l != nil; l = l.parent {
		if e, ok := l.pending[key]; ok {
			return e, true
		}
	}
	return Entry{}, false
}

// Setting is a value to set.
type Setting struct {
	Key   string
	Value any
}

// Set notes the value of a key; it is stored when the outer run has succeeded.
func (s *State) Set(ctx context.Context, key string, value any) error {
	return s.SetAll(ctx, []Setting{{Key: key, Value: value}})
}

// SetAll notes several values as Set does: all or, if one of them cannot be stored, none.
func (s *State) SetAll(ctx context.Context, values []Setting) error {
	if err := s.available(ctx); err != nil {
		return err
	}
	checked := make([]any, len(values))
	keys := make([]string, len(values))
	for i, v := range values {
		var err error
		if checked[i], err = s.storable(v); err != nil {
			if len(values) > 1 {
				return fmt.Errorf("values[%d]: %w", i, err)
			}
			return err
		}
		keys[i] = v.Key
	}
	if err := s.room(ctx, keys); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, key := range keys {
		s.pending[key] = Entry{Value: checked[i], Updated: time.Now()}
	}
	return nil
}

// storable checks a value to set and returns it as it will be read after it was stored,
// so that a run sees the same value as the next.
func (s *State) storable(v Setting) (any, error) {
	if err := CheckKey(v.Key); err != nil {
		return nil, err
	}
	if s.secrets.Found(v.Key) {
		return nil, errors.New("the key contains a secret, which must not be stored in the state")
	}
	typ, text, err := encodeWithin(v.Value)
	if err != nil {
		return nil, err
	}
	value, err := decode(typ, text)
	if err != nil {
		return nil, err
	}
	if s.secrets.Found(value) || s.secrets.Found(text) {
		return nil, errors.New("the value contains a secret, which must not be stored in the state")
	}
	return value, nil
}

// room fails if there would be too many keys with the given ones.
func (s *State) room(ctx context.Context, set []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stored == nil {
		stored := map[string]bool{}
		if !s.cfg.Empty {
			var err error
			if stored, err = keys(ctx, s.cfg.Dir, s.run.Environment); err != nil {
				return err
			}
		}
		s.stored = stored
	}
	added := map[string]bool{}
	for _, key := range set {
		if !s.stored[key] {
			added[key] = true
		}
	}
	if len(added) == 0 {
		return nil
	}
	for l := s; l != nil; l = l.parent {
		for k := range l.pending {
			if !s.stored[k] {
				added[k] = true
			}
		}
	}
	if len(s.stored)+len(added) > MaxKeys {
		return errTooMany
	}
	return nil
}

var errTooMany = fmt.Errorf("the state has more than %d keys", MaxKeys)

// Start notes in the log of the outer run that it starts with an empty state on request;
// tests always do, without a note.
func (s *State) Start(log func(level slog.Level, msg string)) {
	if s != nil && s.cfg.Empty && s.cfg.NoSave != "" {
		log(slog.LevelInfo, "the run starts with an empty state")
	}
}

// Finish stores the values of the outer run once it has succeeded, all or none. An error
// means that the run has failed (ADR 0036, sections 3 and 4).
func (s *State) Finish(ctx context.Context, log func(level slog.Level, msg string)) error {
	if s == nil || s.cfg.Empty && s.cfg.NoSave == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(s.pending))
	if s.cfg.NoSave != "" {
		note(names, "not saved: "+s.cfg.NoSave, log)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	if err := save(ctx, s.cfg.Dir, s.run, s.pending, s.read); err != nil {
		return fmt.Errorf("the state was not saved: %w", err)
	}
	note(names, "saved", log)
	return nil
}

// note says in the log what became of the values of the keys, the first ones by name.
func note(keys []string, what string, log func(level slog.Level, msg string)) {
	for _, key := range keys[:min(len(keys), maxShown)] {
		log(slog.LevelInfo, fmt.Sprintf("state %q %s", key, what))
	}
	if more := len(keys) - maxShown; more > 0 {
		log(slog.LevelInfo, fmt.Sprintf("state of %d more keys %s", more, what))
	}
}
