package editing

import (
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// formEditRequest carries the text the editor shows; Set changes one field (form of
// S39c2a, E20a), without Set the text is only read.
type formEditRequest struct {
	Path    string              `json:"path"`
	Content string              `json:"content"`
	Set     *yamledit.FileField `json:"set,omitempty"`
}

// connectionForm is what the form of a connection shows: its fields as written.
type connectionForm struct {
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Description string         `json:"description,omitempty"`
	With        map[string]any `json:"with"`
}

// triggerForm is what the form of a trigger shows (E20a): its fields as written, and
// for cron the schedule in words with the next times.
type triggerForm struct {
	// Name is the file name (ADR 0032).
	Name        string `json:"name" yaml:"-"`
	Type        string `json:"type" yaml:"type"`
	Description string `json:"description,omitempty" yaml:"description"`
	// Workflow or Pipeline names what the trigger starts (ADR 0032).
	Workflow    string         `json:"workflow,omitempty" yaml:"workflow"`
	Pipeline    string         `json:"pipeline,omitempty" yaml:"pipeline"`
	Environment string         `json:"environment,omitempty" yaml:"environment"`
	Enabled     *bool          `json:"enabled,omitempty" yaml:"enabled"`
	Params      map[string]any `json:"params" yaml:"params"`
	With        map[string]any `json:"with" yaml:"with"`
	Schedule    *scheduleInfo  `json:"schedule,omitempty" yaml:"-"`
}

// scheduleInfo is a cron schedule in words ("" when it cannot be told plainly) and its
// next times in its time zone.
type scheduleInfo struct {
	Text string   `json:"text,omitempty"`
	Next []string `json:"next"`
}

// settingsForm is what the form of an environment or project.yaml shows (E20b): its
// fields as written, the secrets of secretStore: inline only by name.
type settingsForm struct {
	Name               string         `json:"name" yaml:"name"`
	Description        string         `json:"description,omitempty" yaml:"description"`
	DefaultEnvironment string         `json:"defaultEnvironment,omitempty" yaml:"defaultEnvironment"`
	Variables          map[string]any `json:"variables" yaml:"variables"`
	SecretStore        string         `json:"secretStore,omitempty" yaml:"secretStore"`
	Secrets            map[string]any `json:"-" yaml:"secrets"`
	SecretNames        []string       `json:"secrets" yaml:"-"`
	Settings           map[string]any `json:"settings,omitempty" yaml:"settings"`
}

// FormEditResponse is the text of a file for a form with its fields.
type FormEditResponse struct {
	Content     string          `json:"content"`
	Connection  *connectionForm `json:"connection,omitempty"`
	Trigger     *triggerForm    `json:"trigger,omitempty"`
	Environment *settingsForm   `json:"environment,omitempty"`
	Project     *settingsForm   `json:"project,omitempty"`
	// Removed names the fields under with: a new type of a trigger removed.
	Removed []string `json:"removed,omitempty"`
}

// formKinds are the file kinds the form edits, by the kind of the tree.
var formKinds = map[string]string{
	"connection": model.KindConnection, "trigger": model.KindTrigger,
	"environment": model.KindEnvironment, "project": model.KindProject,
}

// EditForm reads the text of a connection or trigger file for the form and applies
// a change of one field (S39c2a, E20a), like /workflows/edit for the canvas; nothing is
// saved.
func (api *API) EditForm(w http.ResponseWriter, r *http.Request) {
	var req formEditRequest
	if !reply.Decode(w, r, &req, project.MaxFileSize+64*1024) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	kind, ok := formKinds[files.Kind(name)]
	if !ok {
		reply.Error(w, http.StatusBadRequest, "only connection, trigger and environment files and project.yaml can be edited in the form")
		return
	}
	out := []byte(req.Content)
	var removed []string
	if req.Set != nil {
		if out, removed, err = yamledit.EditFile(kind, name, out, *req.Set); err != nil {
			reply.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	// The form shows a file that reads; without its fields it asks for the YAML view.
	res := FormEditResponse{Content: string(out), Removed: removed}
	switch kind {
	case model.KindTrigger:
		if res.Trigger = readTriggerForm(out, time.Now()); res.Trigger != nil {
			res.Trigger.Name = model.NameOf(name) // the name is the file name (ADR 0032)
		}
	case model.KindEnvironment:
		if res.Environment = readSettingsForm(out); res.Environment != nil {
			res.Environment.Name = model.NameOf(name)
		}
	case model.KindProject:
		res.Project = readSettingsForm(out)
	default:
		c, _ := model.ReadConnection(name, out)
		if c == nil {
			break
		}
		with := c.With
		if with == nil {
			with = map[string]any{}
		}
		res.Connection = &connectionForm{Name: c.Name, Type: c.Type, Description: c.Description, With: with}
	}
	reply.JSON(w, http.StatusOK, res)
}

// insertRequest carries the text the editor shows and the field to add to it.
type insertRequest struct {
	Path    string            `json:"path"`
	Content string            `json:"content"`
	Field   yamledit.NewField `json:"field"`
}

// InsertField adds a field of the reference (E18b) to the text of a file, for the user to
// fill in; nothing is saved.
func (api *API) InsertField(w http.ResponseWriter, r *http.Request) {
	var req insertRequest
	if !reply.Decode(w, r, &req, project.MaxFileSize+64*1024) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	if kind := files.Kind(name); formKinds[kind] == "" && kind != "test" {
		reply.Error(w, http.StatusBadRequest, "fields can only be inserted into connection, trigger, environment and test files and project.yaml")
		return
	}
	res, err := yamledit.InsertField(name, []byte(req.Content), req.Field)
	if err != nil {
		reply.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	reply.JSON(w, http.StatusOK, res)
}

// readTriggerForm reads the fields of a trigger as written, also when they do not pass
// the checks yet (e.g. a new type without its required fields); nil when the text is
// not a mapping of the expected shape.
func readTriggerForm(data []byte, now time.Time) *triggerForm {
	var t triggerForm
	if err := model.DecodeYAML(data, &t); err != nil {
		return nil
	}
	if t.Params == nil {
		t.Params = map[string]any{}
	}
	if t.With == nil {
		t.With = map[string]any{}
	}
	if spec, ok := t.With["schedule"].(string); ok && t.Type == model.TriggerCron {
		tz, _ := t.With["timezone"].(string)
		if times, err := model.ScheduleTimes(spec, tz, now, 3); err == nil {
			info := &scheduleInfo{Text: model.DescribeSchedule(spec), Next: []string{}}
			for _, at := range times {
				info.Next = append(info.Next, at.Format(time.RFC3339))
			}
			t.Schedule = info
		}
	}
	return &t
}

// readSettingsForm reads the fields of an environment or project.yaml as written; the
// values of secrets: stay out of the answer. nil when the text is not of that shape.
func readSettingsForm(data []byte) *settingsForm {
	var f settingsForm
	if err := model.DecodeYAML(data, &f); err != nil {
		return nil
	}
	if f.Variables == nil {
		f.Variables = map[string]any{}
	}
	f.SecretNames = slices.Sorted(maps.Keys(f.Secrets))
	if f.SecretNames == nil {
		f.SecretNames = []string{}
	}
	f.Secrets = nil
	return &f
}
