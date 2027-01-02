// Package secrets serves the secrets of the project for the editor (S39d3): where the
// project uses which secret, its state per environment, and setting and deleting values
// in the local secret store (ADR 0022). Values never leave the store through it.
package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// Codes of error responses of the secret endpoints (S39g1), for the editor.
const (
	// CodeSecretsReadOnly: the editor may not set or delete values of this server.
	CodeSecretsReadOnly = "secrets_read_only"
	// CodeNotLocal: the environment reads the secret from another store than local.
	CodeNotLocal = "not_local"
	// CodeSecretKey: the local store has no usable key (RUNNEL_MASTER_KEY).
	CodeSecretKey = "secret_key"
	// CodeOtherKey: the secrets of the project were stored with another key.
	CodeOtherKey = "other_key"
)

// API answers the requests for secrets; create it with its fields set.
type API struct {
	Proj *project.Folder
	// Actions and Transforms are the built-in types: their schemas tell which fields of a
	// step name a connection.
	Actions    *action.Registry
	Transforms *transform.Registry
	// Store returns the local secret store (Options.Secrets of the server).
	Store secretstore.Source
	Now   func() time.Time
	// Info and Warn write to the server log.
	Info, Warn func(string)
	// mu serializes changes of the store; lastErr is the last error of reading it in
	// the server log, so that it is logged once.
	mu      sync.Mutex
	lastErr string
}

// Use is a place in a file of the project that names a secret.
type Use struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	// NeededBy are the workflows and pipelines whose run reaches this file, e.g. through a
	// connection of a step or a called pipeline; only for secrets without a value in the
	// local store.
	NeededBy []string `json:"neededBy,omitempty"`
}

// MaxBody limits the body of PUT /secrets/{name}: a value of secretstore.MaxValue
// as JSON, with room for escaped line breaks.
const MaxBody = 2*secretstore.MaxValue + 4096

// Overview answers GET /secrets (S39c1, S39g1): every ${secret:…} of the project with
// its uses and, per environment, the store it comes from and whether it is set – never a
// value. The editor shows it at fields for secrets and in the overview of project.yaml
// (mockup S39f).
type Overview struct {
	Environments []string `json:"environments"`
	Secrets      []Secret `json:"secrets"`
	// Available are the secrets that are set, under secrets: of an environment or of
	// project.yaml or in the local store, but that no file names as ${secret:NAME} yet:
	// the editor offers them at fields for secrets.
	Available []Secret `json:"available"`
	Truncated bool     `json:"truncated,omitempty"`
	Local     Local    `json:"local"`
}

// Secret is a secret the project uses: its uses and its state per environment.
type Secret struct {
	Name string `json:"name"`
	// Store is the store named in the reference (${secret:env/NAME}); empty for the
	// default store of each environment.
	Store string `json:"store,omitempty"`
	Uses  []Use  `json:"uses"`
	// Environments holds the state by environment; without environments under "".
	Environments map[string]State `json:"environments"`
}

// State tells where a secret comes from in an environment and whether it is set.
type State struct {
	Store string `json:"store"`
	// State is set, missing or unavailable (the store cannot be read).
	State string `json:"state"`
	// Updated is when a value of the local store was set (RFC 3339).
	Updated string `json:"updated,omitempty"`
}

// Local describes the local secret store this server reads and writes (S39g1).
type Local struct {
	// Store is "user" (the store of the account the server runs as) or "service" (the
	// store of the Windows service, %ProgramData%\runnel\secrets).
	Store string `json:"store"`
	// ReadOnly says why the editor cannot set or delete values: "service"; empty: it can.
	ReadOnly string `json:"readOnly,omitempty"`
	// Error says why the store cannot be read, without internal details (those are in
	// the server log).
	Error string `json:"error,omitempty"`
	// Unused are the values in the store that no file of the project reads from the
	// local store; empty when the store cannot be read or the files were truncated.
	Unused []LocalValue `json:"unused"`
}

// LocalValue is a value in the local store that the project does not use.
type LocalValue struct {
	Name    string `json:"name"`
	Updated string `json:"updated"`
}

// List answers GET /secrets: the secrets the project uses and their state.
func (a *API) List(w http.ResponseWriter, _ *http.Request) {
	info := Overview{Environments: []string{}, Secrets: []Secret{}, Available: []Secret{}, Local: Local{Store: "user", Unused: []LocalValue{}}}
	byRef, truncated, err := a.uses()
	if err != nil {
		reply.Err(w, err)
		return
	}
	info.Truncated = truncated
	st := a.states(&info.Local)
	if st.p != nil && len(st.p.Environments) > 0 {
		info.Environments = st.envs
	}
	used := map[string]bool{}
	for _, si := range byRef {
		if st.fill(si) {
			used[si.Name] = true
		}
		info.Secrets = append(info.Secrets, *si)
	}
	sortSecrets(info.Secrets)
	a.addNeededBy(info.Secrets)
	for _, name := range namesSet(st.p, st.local) {
		if byRef["/"+name] == nil {
			si := newSecret(name, "")
			st.fill(si)
			info.Available = append(info.Available, *si)
		}
	}
	if !truncated {
		info.Local.Unused = unused(st.local, used)
	}
	reply.JSON(w, http.StatusOK, info)
}

// States returns the state per environment of secrets the project does not use yet,
// as List does: for the preview of a template (E32a2). Uses stay empty.
func (a *API) States(refs []model.SecretUse) []Secret {
	out := []Secret{}
	if len(refs) == 0 {
		return out
	}
	st := a.states(&Local{})
	seen := map[string]bool{}
	for _, r := range refs {
		key := r.Store + "/" + r.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		si := newSecret(r.Name, r.Store)
		st.fill(si)
		out = append(out, *si)
	}
	sortSecrets(out)
	return out
}

func newSecret(name, store string) *Secret {
	return &Secret{Name: name, Store: store, Uses: []Use{}, Environments: map[string]State{}}
}

func sortSecrets(list []Secret) {
	slices.SortFunc(list, func(a, b Secret) int { return strings.Compare(a.Name+"/"+a.Store, b.Name+"/"+b.Store) })
}

// uses returns the secrets that files of the project name, with these places, by
// <store>/<name> as written.
func (a *API) uses() (byRef map[string]*Secret, truncated bool, err error) {
	byRef = map[string]*Secret{}
	truncated, err = a.Proj.WalkYAML(func(p string, data []byte) {
		uses, err := model.ScanSecrets(p, data)
		if err != nil {
			return // a broken file has no uses
		}
		for _, u := range uses {
			key := u.Store + "/" + u.Name
			si := byRef[key]
			if si == nil {
				si = newSecret(u.Name, u.Store)
				byRef[key] = si
			}
			si.Uses = append(si.Uses, Use{File: p, Line: u.Pos.Line, Column: u.Pos.Column})
		}
	})
	return byRef, truncated, err
}

// states finds the state of secrets per environment of the project.
type states struct {
	p     *model.Project // nil if it cannot be read
	envs  []string       // names of the environments; only "" without any
	local map[string]secretstore.Info
}

// states reads the project and the local store, described in info.
func (a *API) states(info *Local) *states {
	s := &states{envs: []string{""}, local: a.readLocal(info)}
	s.p, _ = model.LoadProject(a.Proj.Dir)
	if s.p != nil && len(s.p.Environments) > 0 {
		s.envs = s.p.EnvironmentNames()
	}
	return s
}

// fill sets the state of a secret per environment; fromLocal: one of them reads it from
// the local store.
func (s *states) fill(si *Secret) (fromLocal bool) {
	for _, name := range s.envs {
		var env *model.Environment
		if s.p != nil {
			env = s.p.Environments[name]
		}
		state := localState(s.p, env, si, s.local)
		si.Environments[name] = state
		fromLocal = fromLocal || state.Store == model.SecretStoreLocal
	}
	return fromLocal
}

// unused returns the values of the local store that the project does not use.
func unused(local map[string]secretstore.Info, used map[string]bool) []LocalValue {
	out := []LocalValue{}
	for _, v := range local {
		if !used[v.Name] {
			out = append(out, LocalValue{Name: v.Name, Updated: stamp(v.Updated)})
		}
	}
	slices.SortFunc(out, func(a, b LocalValue) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// readLocal lists the values of the project in the local store and fills the description
// of the store; nil if it cannot be read (the details go to the server log once).
func (a *API) readLocal(info *Local) map[string]secretstore.Info {
	store, err := a.Store()
	var list []secretstore.Info
	if err == nil {
		if store.Machine {
			info.Store = "service"
		}
		info.ReadOnly = secretsReadOnly(store)
		list, err = store.List(a.Proj.Dir)
	}
	if err != nil {
		info.Error = "the local secret store cannot be read; details are in the server log"
		if errors.Is(err, fs.ErrPermission) {
			info.Error = "access to the file of the local secret store was denied; details are in the server log"
		}
		a.mu.Lock()
		if msg := err.Error(); msg != a.lastErr {
			a.lastErr = msg
			a.Warn("the local secret store cannot be read: " + msg)
		}
		a.mu.Unlock()
		return nil
	}
	m := make(map[string]secretstore.Info, len(list))
	for _, v := range list {
		m[v.Name] = v
	}
	return m
}

// namesSet returns the sorted names of the secrets that have a value under secrets: of
// project.yaml or of an environment or in the local store; names a reference
// ${secret:NAME} cannot hold are left out.
func namesSet(p *model.Project, local map[string]secretstore.Info) []string {
	names := slices.Collect(maps.Keys(local))
	if p != nil {
		names = slices.AppendSeq(names, maps.Keys(p.Secrets))
		for _, env := range p.Environments {
			names = slices.AppendSeq(names, maps.Keys(env.Secrets))
		}
	}
	names = slices.DeleteFunc(names, func(n string) bool { return !vars.ValidSecretName(n) })
	slices.Sort(names)
	return slices.Compact(names)
}

// localState is the state of a secret in an environment; values of the local store come
// from local (nil: the store cannot be read).
func localState(p *model.Project, env *model.Environment, si *Secret, local map[string]secretstore.Info) State {
	store := si.Store
	if store == "" {
		store = model.DefaultSecretStore(p, env)
	}
	if store != model.SecretStoreLocal {
		from, state := model.SecretStatus(p, env, si.Store, si.Name, nil) // not the store local
		return State{Store: from, State: state}
	}
	if p == nil || local == nil {
		return State{Store: store, State: model.SecretUnavailable}
	}
	if v, ok := local[si.Name]; ok {
		return State{Store: store, State: model.SecretSet, Updated: stamp(v.Updated)}
	}
	return State{Store: store, State: model.SecretMissing}
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// secretsReadOnly says why the editor may not change values of store: "service" for the
// store of the Windows service, which only administrators set in a console. S40b adds
// the network mode (off unless --allow-secret-changes).
func secretsReadOnly(store *secretstore.Store) string {
	if store.Machine {
		return "service"
	}
	return ""
}

// SetRequest is the body of PUT /secrets/{name}.
type SetRequest struct {
	// Environment selects the default store of an environment; empty: that of the
	// project (or local without environments).
	Environment string `json:"environment,omitempty"`
	// Store is the store named in the reference (${secret:local/NAME}); it takes
	// precedence over Environment.
	Store string `json:"store,omitempty"`
	Value string `json:"value"`
}

// SetResponse answers PUT /secrets/{name}.
type SetResponse struct {
	Name    string `json:"name"`
	Store   string `json:"store"`
	Updated string `json:"updated"`
}

// Set stores the value of a secret in the local store of the project
// (S39g1). The value is never logged or returned.
func (a *API) Set(w http.ResponseWriter, r *http.Request) {
	name, store, ok := a.secretFor(w, r)
	if !ok {
		return
	}
	var req SetRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			reply.Error(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the value is larger than %d MB", secretstore.MaxValue>>20))
			return
		}
		if errors.Is(err, io.EOF) {
			err = errors.New("no body")
		}
		reply.Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	switch {
	case len(req.Value) > secretstore.MaxValue:
		reply.Error(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the value is larger than %d MB", secretstore.MaxValue>>20))
		return
	case req.Value == "":
		reply.Error(w, http.StatusBadRequest, "the value is empty")
		return
	}
	if err := a.checkLocal(req.Environment, req.Store); err != nil {
		reply.Err(w, err)
		return
	}
	now := a.Now()
	a.mu.Lock()
	err := store.Set(a.Proj.Dir, name, req.Value, now)
	a.mu.Unlock()
	if err != nil {
		a.writeStoreErr(w, "the value was not stored", err)
		return
	}
	a.Info(fmt.Sprintf("secret %s set in the local secret store (editor)", name))
	reply.JSON(w, http.StatusOK, SetResponse{Name: name, Store: model.SecretStoreLocal, Updated: stamp(now)})
}

// Delete removes the value of a secret from the local store of the project.
func (a *API) Delete(w http.ResponseWriter, r *http.Request) {
	name, store, ok := a.secretFor(w, r)
	if !ok {
		return
	}
	a.mu.Lock()
	deleted, err := store.Delete(a.Proj.Dir, name)
	a.mu.Unlock()
	switch {
	case err != nil:
		a.writeStoreErr(w, "the value was not deleted", err)
		return
	case !deleted:
		reply.Error(w, http.StatusNotFound, fmt.Sprintf("secret %s is not set in the local secret store of this project", name))
		return
	}
	a.Info(fmt.Sprintf("secret %s deleted from the local secret store (editor)", name))
	w.WriteHeader(http.StatusNoContent)
}

// secretFor checks the name in the path and that the editor may change the local store.
func (a *API) secretFor(w http.ResponseWriter, r *http.Request) (string, *secretstore.Store, bool) {
	name := r.PathValue("name")
	if !vars.ValidSecretName(name) {
		reply.Error(w, http.StatusBadRequest, "invalid secret name (letters, digits, ., - and _)")
		return "", nil, false
	}
	store, err := a.Store()
	if err != nil {
		a.Warn("the local secret store cannot be found: " + err.Error())
		reply.Error(w, http.StatusInternalServerError, "the local secret store cannot be found; details are in the server log")
		return "", nil, false
	}
	if secretsReadOnly(store) == "service" {
		reply.JSON(w, http.StatusForbidden, reply.Body{Code: CodeSecretsReadOnly,
			Error: "Runnel runs as the Windows service: an administrator sets its secrets in a console with runnel secret set " + name + " --service"})
		return "", nil, false
	}
	return name, store, true
}

// checkLocal checks that a value set for the environment (or the store named in the
// reference) goes to the local store: Runnel only writes there (ADR 0022).
func (a *API) checkLocal(environment, store string) error {
	if store == "" {
		p, err := model.LoadProject(a.Proj.Dir)
		if err != nil {
			return reply.Errorf(http.StatusUnprocessableEntity, "%s has errors (see Problems)", model.ProjectFile)
		}
		var env *model.Environment
		if environment != "" {
			if env = p.Environments[environment]; env == nil {
				return reply.Errorf(http.StatusBadRequest, "unknown environment %q", environment)
			}
		}
		store = model.DefaultSecretStore(p, env)
	}
	if store == model.SecretStoreLocal {
		return nil
	}
	hint := ""
	switch store {
	case model.SecretStoreEnv:
		hint = ": set the environment variable for the account that runs Runnel, then restart Runnel"
	case model.SecretStoreInline:
		hint = ": the value is plain text under secrets: in the file of the environment or project.yaml"
	}
	return reply.Coded(http.StatusConflict, CodeNotLocal, fmt.Sprintf("the secret comes from the secret store %s, not local; the editor only sets values in the local store%s", store, hint))
}

// writeStoreErr answers an error of the local store: problems with the key as they are
// (they name no value or path), anything else only in the server log.
func (a *API) writeStoreErr(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, secretstore.ErrNoKey), errors.Is(err, secretstore.ErrInvalidKey):
		reply.JSON(w, http.StatusServiceUnavailable, reply.Body{Code: CodeSecretKey, Error: what + ". " + upperFirst(err.Error()) + ", then restart runnel serve"})
	case errors.Is(err, secretstore.ErrOtherKey):
		reply.JSON(w, http.StatusConflict, reply.Body{Code: CodeOtherKey, Error: what + ": " + err.Error()})
	default:
		a.Warn(fmt.Sprintf("%s in the local secret store: %v", what, err))
		reply.Error(w, http.StatusInternalServerError, what+": the local secret store cannot be written; details are in the server log")
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
