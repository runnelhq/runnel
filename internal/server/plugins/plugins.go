// Package plugins serves the plugins of the project for the editor (S52a): their state of
// approval, their types and uses, trusting and untrusting them on this computer and
// reloading them (ADR 0019).
package plugins

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/plugin"
	"github.com/runnelhq/runnel/internal/plugintrust"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// API answers the requests for plugins; create it with its fields set.
type API struct {
	Proj *project.Folder
	// Registry holds the built-in actions: their schemas tell which fields of the
	// composite actions of a plugin name a connection (nil: none known).
	Registry *action.Registry
	// Info and Warn write to the server log.
	Info, Warn func(string)
}

// States of a plugin for the editor (mockup S52).
const (
	StateTrusted    = "trusted"
	StateNotTrusted = "not-trusted"
	StateChanged    = "changed"
	StateError      = "error"
)

// Info describes a plugin of the project for the editor (S52a): its file, the
// state of its approval and – once trusted – its types; where the project uses it.
type Info struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Namespace   string   `json:"namespace"`
	Description string   `json:"description,omitempty"`
	Folder      string   `json:"folder"`
	Program     string   `json:"program,omitempty"`    // for this computer; empty: none
	Executable  any      `json:"executable,omitempty"` // nil: composite actions only (ADR 0034)
	Args        []string `json:"args,omitempty"`
	Files       int      `json:"files"`
	Bytes       int64    `json:"bytes"`
	// Hash is the SHA-256 of the folder now: what "trust" approves.
	Hash string `json:"hash,omitempty"`
	// State is trusted, not-trusted, changed (since trusted) or error (cannot be
	// checked or started); Message says why for error.
	State   string    `json:"state"`
	Message string    `json:"message,omitempty"`
	User    *Approval `json:"user,omitempty"`
	Service *Approval `json:"service,omitempty"`
	// Types are those of describe, only for a trusted plugin that started.
	Types *Types `json:"types,omitempty"`
	// Composite is what the composite actions of the plugin use, read from their
	// files in every state (S129b); absent without such actions.
	Composite *composite.Usage `json:"composite,omitempty"`
	Uses      []Use            `json:"uses"`
	// Truncated is set when not all files of the project were searched for uses.
	Truncated bool `json:"truncated,omitempty"`
}

// Approval is a stored approval; Current is false if the plugin changed since.
type Approval struct {
	Version string    `json:"version,omitempty"`
	Hash    string    `json:"hash"`
	Trusted time.Time `json:"trusted"`
	Current bool      `json:"current"`
}

// Types are the types a trusted plugin describes.
type Types struct {
	Actions         []Type `json:"actions"`
	Transforms      []Type `json:"transforms"`
	ConnectionTypes []Type `json:"connectionTypes"`
}

// Type is an action, transform or connection type of a plugin.
type Type struct {
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// File is the file of a composite action, relative to the project (S129d).
	File string `json:"file,omitempty"`
}

// Use is a step or connection of the project with a type of the plugin, found in
// the files without starting the plugin.
type Use struct {
	File string `json:"file"`
	Kind string `json:"kind"` // action, transform or connection
	ID   string `json:"id"`   // the id of the step or the name of the connection
	Type string `json:"type"`
}

// Response answers GET /plugins.
type Response struct {
	Plugins []Info `json:"plugins"`
	// ServiceApprovals is set where approvals for the Windows service exist (Windows).
	ServiceApprovals bool `json:"serviceApprovals"`
	// CanTrust is false where the editor cannot trust plugins, e.g. when Runnel runs as
	// the Windows service (an administrator trusts them with runnel plugins trust --service).
	CanTrust bool `json:"canTrust"`
}

// List lists the plugins of the project (S52a). Trusted plugins are started
// for describe unless their types are cached; others are not started.
func (a *API) List(w http.ResponseWriter, r *http.Request) {
	store, err := plugin.DefaultStore()
	if err != nil {
		reply.Error(w, http.StatusInternalServerError, "the approvals of plugins cannot be read")
		return
	}
	plugins, _ := model.LoadPlugins(a.Proj.Dir) // problems of the files are reported by validate
	uses := a.pluginUses()
	res := Response{Plugins: []Info{}, ServiceApprovals: store.Service != "", CanTrust: CanTrust()}
	for _, name := range slices.Sorted(maps.Keys(plugins)) {
		res.Plugins = append(res.Plugins, a.infoOf(r, plugins[name], store, uses))
	}
	reply.JSON(w, http.StatusOK, res)
}

// CanTrust reports whether this server may write approvals: not as the Windows service,
// whose approvals only administrators change.
func CanTrust() bool {
	service, err := winsvc.IsService()
	return err == nil && !service
}

func (a *API) infoOf(r *http.Request, p *model.Plugin, store plugintrust.Store, uses projectUses) Info {
	info := Info{Name: p.Name, Version: p.Version, Namespace: p.Namespace, Description: p.Description,
		Folder: a.Proj.Relative(p.Dir), Executable: p.Executable, Args: p.Args, Uses: []Use{}}
	info.Program, _ = p.ExecutableFor("")
	info.Truncated = uses.truncated
	info.Files, info.Bytes, _ = plugintrust.Size(p.Dir)
	if u, ok, err := plugin.Uses(p, a.Registry); err == nil && ok {
		info.Composite = &u
	}
	for _, u := range uses.list {
		if strings.HasPrefix(u.File, info.Folder+"/") {
			continue // its own composite actions are the plugin, no use of it
		}
		if u.Type == p.Namespace || strings.HasPrefix(u.Type, p.Namespace+".") || strings.HasPrefix(u.Type, p.Namespace+"-") {
			info.Uses = append(info.Uses, u)
		}
	}
	st, err := plugin.Check(a.Proj.Dir, p, store)
	if err != nil {
		info.State, info.Message = StateError, "the plugin cannot be checked: "+err.Error()
		return info
	}
	info.Hash = st.Hash
	user, service, err := store.Approvals(a.Proj.Dir, p.Name)
	if err == nil {
		info.User, info.Service = approval(user, st.Hash), approval(service, st.Hash)
	}
	switch st.State {
	case plugintrust.NotTrusted:
		info.State = StateNotTrusted
		return info
	case plugintrust.Changed:
		info.State = StateChanged
		return info
	}
	d, hint := plugin.Types(r.Context(), a.Proj.Dir, p, store)
	if hint != "" {
		info.State, info.Message = StateError, hint
		return info
	}
	info.State = StateTrusted
	info.Types = &Types{Actions: []Type{}, Transforms: []Type{}, ConnectionTypes: []Type{}}
	for _, a := range d.Actions {
		info.Types.Actions = append(info.Types.Actions, Type{Type: a.Type, Label: a.Label, Description: a.Description, File: a.File})
	}
	for _, t := range d.Transforms {
		info.Types.Transforms = append(info.Types.Transforms, Type{Type: t.Type, Label: t.Label, Description: t.Description})
	}
	for _, c := range d.Connections {
		info.Types.ConnectionTypes = append(info.Types.ConnectionTypes, Type{Type: c.Type, Label: c.Label, Description: c.Description})
	}
	return info
}

func approval(e *plugintrust.Entry, hash string) *Approval {
	if e == nil {
		return nil
	}
	return &Approval{Version: e.Version, Hash: e.Hash, Trusted: e.Trusted, Current: e.Hash == hash}
}

// projectUses are the steps and connections of the project; truncated: not all files were
// searched.
type projectUses struct {
	list      []Use
	truncated bool
}

// pluginUses returns the steps and connections of the project by their types, read from
// the files without starting any plugin.
func (a *API) pluginUses() projectUses {
	var uses []Use
	truncated, err := a.Proj.WalkYAML(func(p string, data []byte) {
		var doc struct {
			Kind    string `yaml:"kind"`
			Type    string `yaml:"type"`
			Actions []struct {
				ID   string `yaml:"id"`
				Type string `yaml:"type"`
			} `yaml:"actions"`
			Transforms []struct {
				ID   string `yaml:"id"`
				Type string `yaml:"type"`
			} `yaml:"transforms"`
		}
		if model.DecodeYAML(data, &doc) != nil {
			return
		}
		switch doc.Kind {
		case model.KindWorkflow, model.KindAction:
			for _, a := range doc.Actions {
				uses = append(uses, Use{File: p, Kind: "action", ID: a.ID, Type: a.Type})
			}
		case model.KindPipeline:
			for _, t := range doc.Transforms {
				uses = append(uses, Use{File: p, Kind: "transform", ID: t.ID, Type: t.Type})
			}
		case model.KindConnection:
			uses = append(uses, Use{File: p, Kind: "connection", ID: model.NameOf(p), Type: doc.Type})
		}
	})
	return projectUses{list: uses, truncated: truncated || err != nil}
}

// trustRequest names the hash the user saw: the approval is only written if the plugin
// is still the same (a plugin that changed in between must be checked again).
type trustRequest struct {
	Hash string `json:"hash"`
}

// Trust trusts a plugin for the user that runs the server, like
// "runnel plugins trust" (S52a); the response is the plugin with its new state.
func (a *API) Trust(w http.ResponseWriter, r *http.Request) {
	p, store, ok := a.pluginFor(w, r, true)
	if !ok {
		return
	}
	var req trustRequest
	if !reply.DecodeOptional(w, r, &req, 4096) {
		return
	}
	if req.Hash == "" {
		reply.Error(w, http.StatusBadRequest, "hash is missing: trust the plugin as shown")
		return
	}
	st, err := store.Check(a.Proj.Dir, p.Name, p.Dir)
	if err != nil {
		reply.Error(w, http.StatusUnprocessableEntity, "the plugin cannot be checked: "+err.Error())
		return
	}
	if st.Hash != req.Hash {
		reply.Error(w, http.StatusConflict, fmt.Sprintf("plugin %s changed since it was shown; check it again", p.Name))
		return
	}
	if err := store.Trust(a.Proj.Dir, p.Name, p.Version, st.Hash, false, time.Now()); err != nil {
		reply.Error(w, http.StatusInternalServerError, "the approval cannot be saved")
		a.Warn(fmt.Sprintf("trust plugin %s: %v", p.Name, err))
		return
	}
	a.Info(fmt.Sprintf("plugin %s %s trusted (SHA-256 %s)", p.Name, p.Version, st.Hash))
	reply.JSON(w, http.StatusOK, a.infoOf(r, p, store, a.pluginUses()))
}

// Untrust removes the approval of the user for a plugin (S52a).
func (a *API) Untrust(w http.ResponseWriter, r *http.Request) {
	p, store, ok := a.pluginFor(w, r, true)
	if !ok {
		return
	}
	removed, err := store.Untrust(a.Proj.Dir, p.Name, false)
	if err != nil {
		reply.Error(w, http.StatusInternalServerError, "the approval cannot be removed")
		a.Warn(fmt.Sprintf("untrust plugin %s: %v", p.Name, err))
		return
	}
	if removed {
		a.Info(fmt.Sprintf("plugin %s no longer trusted", p.Name))
	}
	reply.JSON(w, http.StatusOK, a.infoOf(r, p, store, a.pluginUses()))
}

// Reload checks and describes a plugin again, e.g. after it failed to start.
func (a *API) Reload(w http.ResponseWriter, r *http.Request) {
	p, store, ok := a.pluginFor(w, r, false)
	if !ok {
		return
	}
	plugin.Forget(p)
	reply.JSON(w, http.StatusOK, a.infoOf(r, p, store, a.pluginUses()))
}

// pluginFor returns the plugin named in the path and the approvals; with change, it
// refuses where the editor cannot change approvals.
func (a *API) pluginFor(w http.ResponseWriter, r *http.Request, change bool) (*model.Plugin, plugintrust.Store, bool) {
	if change && !CanTrust() {
		reply.Error(w, http.StatusForbidden, "Runnel runs as the Windows service: an administrator trusts plugins with runnel plugins trust --service")
		return nil, plugintrust.Store{}, false
	}
	plugins, _ := model.LoadPlugins(a.Proj.Dir)
	p := plugins[r.PathValue("name")]
	if p == nil {
		reply.Error(w, http.StatusNotFound, fmt.Sprintf("plugin %q not found, or its file %s has errors (see Problems)", r.PathValue("name"), model.FileName(model.KindPlugin, r.PathValue("name"))))
		return nil, plugintrust.Store{}, false
	}
	store, err := plugin.DefaultStore()
	if err != nil {
		reply.Error(w, http.StatusInternalServerError, "the approvals of plugins cannot be read")
		return nil, plugintrust.Store{}, false
	}
	return p, store, true
}
