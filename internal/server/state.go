package server

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/state"
)

// codeStateChanged: the value is not the one the editor has shown.
const codeStateChanged = "state_changed"

// maxListedText is how many characters of a value the list shows.
const maxListedText = 200

// maxStateBody leaves room for a value whose characters are all escaped in JSON.
const maxStateBody = 8 * state.MaxValueBytes

// stateValue is a value of the state for the editor (S104c2).
type stateValue struct {
	Environment string `json:"environment"`
	Key         string `json:"key"`
	Type        string `json:"type"`
	// Text is the value as "runnel state get" prints it, also a number, which JavaScript
	// could not read without loss.
	Text string `json:"text"`
	// Truncated: Text is only the beginning (in the list).
	Truncated bool      `json:"truncated,omitempty"`
	Updated   time.Time `json:"updated"`
	// Rev changes with every change of the value; PUT and DELETE name the one they mean.
	Rev int64 `json:"rev"`
	// RunID and Path are the run that stored the value; empty: it was changed by hand.
	RunID string `json:"runId,omitempty"`
	Path  string `json:"path,omitempty"`
}

func newStateValue(v state.Value) stateValue {
	return stateValue{Environment: v.Environment, Key: v.Key, Type: v.Type, Text: v.Text(), Updated: v.Updated, Rev: v.Rev, RunID: v.RunID, Path: v.Path}
}

// stateKey is a key that has a value or that a step names, and the steps that use it (S165).
type stateKey struct {
	Key string `json:"key"`
	// Type is the one a core.get-state step names; empty if none does.
	Type string        `json:"type,omitempty"`
	Uses []stateKeyUse `json:"uses"`
	Hint stateKeyHint  `json:"hint,omitempty"`
	// Suggestion is a similar key that a step sets (with hintNeverSet).
	Suggestion string `json:"suggestion,omitempty"`
}

type stateKeyUse struct {
	Path string `json:"path"`
	Step string `json:"step"`
	Set  bool   `json:"set,omitempty"`
	// Computed: the key of the step has ${…} or {{ … }}, this one fits.
	Computed bool `json:"computed,omitempty"`
}

type stateKeyHint string

const (
	// hintSetTwice: several files set the key, so they replace each other's value.
	hintSetTwice stateKeyHint = "set-twice"
	// hintNeverSet: the key is read, but no step sets it and it has no value.
	hintNeverSet stateKeyHint = "never-set"
)

// stateKeys joins the stored keys with those the steps of the project name.
func stateKeys(uses []check.StateUse, stored []stateValue) []stateKey {
	hasValue, names, set := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, v := range stored {
		hasValue[v.Key], names[v.Key] = true, true
	}
	for _, u := range uses {
		if !u.Computed {
			names[u.Key] = true
			set[u.Key] = set[u.Key] || u.Set
		}
	}
	targets := slices.DeleteFunc(slices.Sorted(maps.Keys(set)), func(k string) bool { return !set[k] })
	out := make([]stateKey, 0, len(names))
	for _, key := range slices.Sorted(maps.Keys(names)) {
		k := stateKey{Key: key, Uses: []stateKeyUse{}}
		read, isSet := false, false
		for _, u := range uses {
			if !u.Matches(key) {
				continue
			}
			k.Uses = append(k.Uses, stateKeyUse{Path: u.File, Step: u.Step, Set: u.Set, Computed: u.Computed})
			isSet = isSet || u.Set
			read = read || !u.Set && !u.Computed
			if k.Type == "" && !u.Computed {
				k.Type = u.Type
			}
		}
		switch {
		case len(check.StateSetters(uses, key)) > 1:
			k.Hint = hintSetTwice
		case read && !isSet && !hasValue[key]:
			k.Hint, k.Suggestion = hintNeverSet, model.Closest(key, targets)
		}
		out = append(out, k)
	}
	return out
}

// handleListState lists the values of all environments, by environment and key, and how
// the saved files of the project use the keys.
func (s *Server) handleListState(w http.ResponseWriter, r *http.Request) {
	list := []stateValue{}
	if s.stateDir != "" {
		values, err := state.List(r.Context(), s.stateDir, nil)
		if err != nil {
			reply.Err(w, err)
			return
		}
		for _, v := range values {
			e := newStateValue(v)
			if t := []rune(e.Text); len(t) > maxListedText {
				e.Text, e.Truncated = string(t[:maxListedText]), true
			}
			list = append(list, e)
		}
	}
	blocks, err := model.ScanProject(s.proj.Dir)
	if err != nil {
		reply.Err(w, err)
		return
	}
	uses := check.StateUses(blocks)
	reply.JSON(w, http.StatusOK, struct {
		Values []stateValue `json:"values"`
		Keys   []stateKey   `json:"keys"`
		// Used: a step reads or sets the state, also one with a computed key.
		Used bool `json:"used"`
	}{list, stateKeys(uses, list), len(uses) > 0})
}

// lookupState answers 400 for an invalid key and 404 for one without a value.
func (s *Server) lookupState(w http.ResponseWriter, r *http.Request) (v state.Value, ok bool) {
	key, environment := r.PathValue("key"), r.URL.Query().Get("environment")
	if err := state.CheckKey(key); err != nil {
		reply.Error(w, http.StatusBadRequest, err.Error())
		return v, false
	}
	var err error
	if s.stateDir != "" {
		v, ok, err = state.Lookup(r.Context(), s.stateDir, environment, key)
	}
	switch {
	case err != nil:
		reply.Err(w, err)
		return v, false
	case !ok:
		reply.Error(w, http.StatusNotFound, fmt.Sprintf("%s has no value", key))
	}
	return v, ok
}

func (s *Server) handleGetState(w http.ResponseWriter, r *http.Request) {
	if v, ok := s.lookupState(w, r); ok {
		reply.JSON(w, http.StatusOK, newStateValue(v))
	}
}

// handleSetState changes a value and keeps its type.
func (s *Server) handleSetState(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
		Rev  int64  `json:"rev"`
	}
	if !reply.Decode(w, r, &req, maxStateBody) {
		return
	}
	old, ok := s.lookupState(w, r)
	if !ok {
		return
	}
	value, err := model.ValueType(old.Type).Parse(req.Text)
	if err != nil {
		reply.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	v, err := state.NewValue(old.Environment, old.Key, value, s.now())
	if err != nil {
		reply.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := state.Replace(r.Context(), s.stateDir, v, req.Rev); err != nil {
		replyStateErr(w, err)
		return
	}
	s.info(fmt.Sprintf("state %s changed for environment %q (editor)", v.Key, v.Environment))
	s.handleGetState(w, r)
}

func (s *Server) handleDeleteState(w http.ResponseWriter, r *http.Request) {
	rev, err := strconv.ParseInt(r.URL.Query().Get("rev"), 10, 64)
	if err != nil {
		reply.Error(w, http.StatusBadRequest, "rev is missing or not a number")
		return
	}
	v, ok := s.lookupState(w, r)
	if !ok {
		return
	}
	if err := state.Remove(r.Context(), s.stateDir, v.Environment, v.Key, rev); err != nil {
		replyStateErr(w, err)
		return
	}
	s.info(fmt.Sprintf("state %s deleted for environment %q (editor)", v.Key, v.Environment))
	w.WriteHeader(http.StatusNoContent)
}

func replyStateErr(w http.ResponseWriter, err error) {
	if errors.Is(err, state.ErrChanged) {
		err = reply.Coded(http.StatusConflict, codeStateChanged, err.Error())
	}
	reply.Err(w, err)
}
