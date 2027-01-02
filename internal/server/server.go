// Package server implements "runnel serve": the HTTP API under /api/v1 that the
// editor uses to read and write project files, list the available actions, validate
// workflows, start and cancel runs and follow them live (docs/dev/API.md).
//
// The server only listens on the loopback interface. It rejects requests whose
// Host header is not a loopback address (protection against DNS rebinding) and
// requests from other origins (protection against cross-site requests from web pages).
package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/httpx"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/health"
	"github.com/runnelhq/runnel/internal/server/plugins"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/server/secrets"
	"github.com/runnelhq/runnel/internal/sysinfo"
	"github.com/runnelhq/runnel/internal/templates"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/triggers"
	"github.com/runnelhq/runnel/internal/version"
	"github.com/runnelhq/runnel/internal/webui"
)

// APIPrefix is the path prefix of all API endpoints.
const APIPrefix = "/api/v1"

// Options configure a server.
type Options struct {
	// Dir is the project directory (containing project.yaml).
	Dir string
	// Registry holds the available actions.
	Registry *action.Registry
	// Transforms holds the available transforms; nil means none.
	Transforms *transform.Registry
	// UI holds the editor files; nil uses the editor embedded into the binary.
	UI fs.FS
	// Log receives messages for the server log (e.g. runs started by triggers); nil: none.
	Log func(msg string)
	// Warn receives problems for the server log (e.g. trigger files with errors); nil: Log.
	Warn func(msg string)
	// TriggerListen is the address of the listener of http triggers (S38a); empty: none.
	TriggerListen string
	// TriggerTLS makes it serve HTTPS (S40a); nil: plain HTTP.
	TriggerTLS *tls.Config
	// Logger receives a line for each run that has ended and is kept (S71); nil: none.
	Logger *slog.Logger
	// HistoryDir is the folder with the run histories of projects (ADR 0026); the
	// project's history is in a subfolder of it. Empty: runs are kept in memory only.
	HistoryDir string
	// Secrets is the local secret store of ${secret:local/…} (ADR 0022) for runs,
	// triggers and the editor, e.g. that of the Windows service; nil: the store of the
	// user (secretstore.User).
	Secrets secretstore.Source
	// NoTriggers loads and lists the triggers without starting runs and without the
	// listener of http triggers (runnel serve --no-triggers, B1 of the threat model).
	NoTriggers bool
	// NoEditor serves only version, health and metrics: the Windows service without
	// --editor (B1 of the threat model).
	NoEditor bool
	// Service describes the Windows service for the page a browser gets on "/" with
	// NoEditor (mockup E37); nil answers with JSON only.
	Service *ServicePage
	// Services finds the Windows services of the project for the editor (S161); nil: the
	// system has none. It returns winsvc.ErrNotSupported on other systems.
	Services func(dir, project string) (Services, error)
	// Environment is the environment of this server (--environment, ADR 0031): it
	// replaces the default environment of the project for runs that name none, and
	// triggers of other environments are not active. Empty: none.
	Environment string
	// TemplatesURL is the address of the template catalog (ADR 0030): empty for
	// templates.DefaultURL, templates.Off for none.
	TemplatesURL string
}

// Server serves the API for one project.
type Server struct {
	// proj is the project folder: files, paths, loading in the environment of the server.
	proj       *project.Folder
	registry   *action.Registry
	transforms *transform.Registry
	ui         fs.FS
	runs       *runs.Manager
	// triggers starts the runs of the project's triggers (S37); see StartTriggers.
	triggers *triggers.Scheduler
	// stop is closed by Shutdown to end open event streams.
	stop     chan struct{}
	stopOnce sync.Once
	// history keeps the runs of the project (ADR 0026); nil: in memory only.
	history *history.Store
	warn    func(string)
	info    func(string) // messages for the server log, e.g. a plugin trusted in the editor
	// pruneStop ends the cleanup of the history (S26c); pruneDone is closed when it has.
	pruneStop, pruneDone chan struct{}
	pruneOnce            sync.Once
	// onError runs the error workflows of failed runs one at a time (ADR 0027).
	onError *runs.ErrorQueue

	// For GET /health (S43a): the start, the project name, the listener of http
	// triggers, why the history could not be opened, the folder whose disk is watched.
	started       time.Time
	projectName   string
	triggerListen string
	triggerTLS    *tls.Config
	historyErr    string
	stateDir      string // folder of the state (ADR 0036), that of the history; empty: none
	dataDir       string
	// secrets returns the local secret store (Options.Secrets; replaced by tests).
	secrets secretstore.Source
	// secretAPI and pluginAPI answer the requests for secrets and plugins.
	secretAPI *secrets.API
	pluginAPI *plugins.API
	fileAPI   *files.API
	editAPI   *editing.API
	// now and diskFree are replaced by tests.
	now      func() time.Time
	diskFree func(dir string) (free, total uint64, err error)
	// noEditor serves only the endpoints for monitoring (Options.NoEditor).
	noEditor bool
	// service describes the Windows service for its page (Options.Service).
	service *ServicePage
	// services finds the Windows services of the project (S161); nil: none.
	services func(dir, project string) (Services, error)
	// templates reads the template catalog (ADR 0030); nil without the editor.
	templates *templates.Catalog
}

// New opens the project directory. Close releases it.
func New(opts Options) (*Server, error) {
	if opts.NoTriggers {
		opts.TriggerListen, opts.TriggerTLS = "", nil
	}
	proj, err := project.Open(opts.Dir, opts.Environment)
	if err != nil {
		return nil, err
	}
	ui := opts.UI
	if ui == nil {
		ui = webui.FS()
	}
	warn := opts.Warn
	if warn == nil {
		warn = opts.Log
	}
	if warn == nil {
		warn = func(string) {}
	}
	s := &Server{proj: proj, registry: opts.Registry, transforms: opts.Transforms, ui: ui, runs: runs.NewManager(),
		stop: make(chan struct{}), warn: warn, info: opts.Log,
		started: time.Now(), triggerListen: opts.TriggerListen, triggerTLS: opts.TriggerTLS, now: time.Now, diskFree: sysinfo.Disk,
		secrets: opts.Secrets, noEditor: opts.NoEditor, service: opts.Service, services: opts.Services}
	if s.secrets == nil {
		s.secrets = secretstore.User
	}
	p, err := model.LoadProject(opts.Dir)
	if err == nil {
		s.projectName = p.Name
	}
	if opts.Environment != "" && (p == nil || p.Environments[opts.Environment] == nil) {
		_ = proj.Close()
		return nil, environmentError(opts.Environment, p)
	}
	if s.info == nil {
		s.info = func(string) {}
	}
	s.secretAPI = &secrets.API{Proj: proj, Actions: opts.Registry, Transforms: opts.Transforms, Store: s.secrets, Now: s.now, Info: s.info, Warn: s.warn}
	s.pluginAPI = &plugins.API{Proj: proj, Registry: opts.Registry, Info: s.info, Warn: s.warn}
	s.editAPI = &editing.API{Proj: proj, Registry: opts.Registry, Transforms: opts.Transforms, Secrets: s.secrets, Runs: s.runs,
		EvalTimeout: editing.DefaultEvalTimeout, EvalSlots: make(chan struct{}, editing.EvalConcurrency),
		ConnectionTestTimeout: editing.DefaultConnectionTestTimeout,
		TestTimeout:           editing.DefaultTestTimeout, TestSlots: make(chan struct{}, editing.TestConcurrency)}
	s.fileAPI = &files.API{Proj: proj, Registry: opts.Registry, Transforms: opts.Transforms}
	if !opts.NoEditor {
		if s.templates, err = templates.New(templates.Options{URL: opts.TemplatesURL, Dir: templatesDir(opts.HistoryDir),
			Version: version.Version, Warn: s.warn}); err != nil {
			_ = proj.Close()
			return nil, err
		}
	}
	if opts.HistoryDir != "" {
		s.openHistory(opts.HistoryDir, opts.Log)
	}
	s.dataDir = health.DataDir(opts.HistoryDir, opts.Dir)
	if opts.Logger != nil {
		s.runs.OnEnd(func(r runs.Run) { logRun(opts.Logger, r) })
	}
	s.onError = runs.NewErrorQueue(s.runOnError, s.warn)
	s.runs.OnFailed(s.onError.Add)
	s.triggers = triggers.New(triggers.Options{Dir: opts.Dir, Start: s.startTrigger, Running: s.running, Log: opts.Log, Warn: opts.Warn,
		Listen: opts.TriggerListen, TLS: opts.TriggerTLS, LastRun: s.lastTriggerRun, Secrets: s.secrets, Off: opts.NoTriggers,
		Environment: opts.Environment})
	s.runs.OnAfter(s.afterRun)
	return s, nil
}

// afterRun starts the after triggers that wait for an ended run of a trigger (ADR 0035).
func (s *Server) afterRun(r runs.Run, triggerRun map[string]any, chain []string) {
	s.triggers.RunEnded(triggers.Ended{ID: r.ID, Path: r.Path, Kind: r.Kind, Name: r.Name, Status: string(r.Status), Chain: chain, Data: triggerRun})
}

// environmentError explains an --environment the project does not have (ADR 0031).
func environmentError(env string, p *model.Project) error {
	if p == nil || len(p.Environments) == 0 {
		return fmt.Errorf("environment %q not found: the project has no environments (files *%s)", env, model.EnvironmentEnding)
	}
	return fmt.Errorf("environment %q not found (available: %s)", env, strings.Join(p.EnvironmentNames(), ", "))
}

// lastTriggerRun returns the start of the last run of a trigger in the run history
// (catchUp, S37b); zero without history or without a run.
func (s *Server) lastTriggerRun(t *model.Trigger) (time.Time, error) {
	if s.history == nil {
		return time.Time{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found, err := s.history.Find(ctx, history.Filter{Trigger: t.Type + ":" + t.Name, Limit: 1})
	if err != nil || len(found) == 0 {
		return time.Time{}, err
	}
	return found[0].Started, nil
}

// StartTriggers runs the scheduler of the project's triggers until ctx is done (S37).
func (s *Server) StartTriggers(ctx context.Context) {
	go s.triggers.Run(ctx)
}

// Shutdown ends open event streams, cancels running runs and waits until they have
// ended or ctx is done. Call it before shutting down the HTTP server, which otherwise
// waits for the event streams.
func (s *Server) Shutdown(ctx context.Context) error {
	s.stopOnce.Do(func() { close(s.stop) })
	s.onError.Close()
	s.triggers.StopMails(true)
	err := s.runs.Shutdown(ctx)
	s.triggers.SettleMails(ctx)
	return err
}

// Drain stops starting runs (triggers and the API get "the server is shutting down",
// 503) and waits until the running runs have ended or ctx is done, without cancelling
// them (S41). Call Shutdown afterwards for the rest.
func (s *Server) Drain(ctx context.Context) error {
	s.onError.Close() // waiting error workflows are dropped; a running one may end
	s.triggers.StopMails(false)
	err := s.runs.Drain(ctx)
	if err == nil {
		s.triggers.SettleMails(ctx)
	}
	return err
}

// Running returns the number of running runs.
func (s *Server) Running() int {
	return s.runs.Running()
}

// Close releases the project directory.
func (s *Server) Close() error {
	if s.pruneStop != nil {
		s.pruneOnce.Do(func() {
			close(s.pruneStop)
			<-s.pruneDone
		})
	}
	s.runs.CloseHistory()
	if s.history != nil {
		_ = s.history.Close()
	}
	return s.proj.Close()
}

// openHistory opens the project's run history in base. If it cannot be opened, the
// server runs without it (runs in memory only) and says so in the server log.
func (s *Server) openHistory(base string, log func(string)) {
	dir, err := history.ProjectDir(base, s.proj.Dir)
	if err == nil {
		s.stateDir = dir // also if the history cannot be opened
		s.history, err = history.Open(context.Background(), dir)
	}
	if err != nil {
		s.historyErr = err.Error()
		s.warn(fmt.Sprintf("the run history is off, runs are kept in memory only: %v", err))
		return
	}
	s.runs.SetHistory(s.history, s.warn)
	if log != nil {
		log("run history: " + s.history.Path())
	}
	s.pruneStop, s.pruneDone = make(chan struct{}), make(chan struct{})
	go s.pruneLoop(s.pruneStop, s.pruneDone, log)
}

// PruneEvery is how often the server removes old runs from the history (S26c).
const PruneEvery = time.Hour

// pruneLoop removes old runs from the history at the start and then every PruneEvery,
// with the limits of project.yaml as they are at that time.
func (s *Server) pruneLoop(stop <-chan struct{}, done chan<- struct{}, log func(string)) {
	defer close(done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-stop
		cancel()
	}()
	t := time.NewTicker(PruneEvery)
	defer t.Stop()
	for {
		s.prune(ctx, log)
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

// prune removes old runs once; problems go to the server log.
func (s *Server) prune(ctx context.Context, log func(string)) {
	var settings model.HistorySettings
	if p, err := model.LoadProject(s.proj.Dir); err == nil {
		settings = p.Settings.History
	}
	days, maxRuns := settings.Retention()
	n, err := s.history.Prune(ctx, days, maxRuns, time.Now())
	switch {
	case err != nil && ctx.Err() == nil:
		s.warn(fmt.Sprintf("cannot remove old runs from the run history: %v", err))
	case n > 0 && log != nil:
		log(fmt.Sprintf("run history: removed %d old runs (keepDays %d, maxRuns %d)", n, days, maxRuns))
	}
}

// Handler returns the HTTP handler with all endpoints, or only those for monitoring
// with Options.NoEditor.
func (s *Server) Handler() http.Handler {
	if s.noEditor {
		return guard(s.monitorHandler(), s.warn)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+APIPrefix+"/projects/current", s.fileAPI.Project)
	mux.HandleFunc("GET "+APIPrefix+"/projects/current/tree", s.fileAPI.Tree)
	mux.HandleFunc("GET "+APIPrefix+"/files/{path...}", s.fileAPI.Get)
	mux.HandleFunc("PUT "+APIPrefix+"/files/{path...}", s.fileAPI.Put)
	mux.HandleFunc("DELETE "+APIPrefix+"/files/{path...}", s.fileAPI.Delete)
	mux.HandleFunc("POST "+APIPrefix+"/folders", s.fileAPI.CreateFolder)
	mux.HandleFunc("DELETE "+APIPrefix+"/folders/{path...}", s.fileAPI.DeleteFolder)
	mux.HandleFunc("POST "+APIPrefix+"/rename", s.fileAPI.Rename)
	mux.HandleFunc("GET "+APIPrefix+"/references/{path...}", s.fileAPI.References)
	mux.HandleFunc("GET "+APIPrefix+"/search", s.fileAPI.Search)
	mux.HandleFunc("GET "+APIPrefix+"/catalog", s.editAPI.ServeCatalog)
	mux.HandleFunc("GET "+APIPrefix+"/schemas/{kind}", s.editAPI.Schema)
	mux.HandleFunc("GET "+APIPrefix+"/variables", s.fileAPI.Variables)
	mux.HandleFunc("GET "+APIPrefix+"/connections", s.editAPI.Connections)
	mux.HandleFunc("POST "+APIPrefix+"/connections/{name}/test", s.editAPI.TestConnection)
	mux.HandleFunc("POST "+APIPrefix+"/forms/edit", s.editAPI.EditForm)
	mux.HandleFunc("POST "+APIPrefix+"/forms/insert", s.editAPI.InsertField)
	mux.HandleFunc("GET "+APIPrefix+"/secrets", s.secretAPI.List)
	mux.HandleFunc("PUT "+APIPrefix+"/secrets/{name}", s.secretAPI.Set)
	mux.HandleFunc("DELETE "+APIPrefix+"/secrets/{name}", s.secretAPI.Delete)
	mux.HandleFunc("GET "+APIPrefix+"/expressions", s.editAPI.ServeExpressions)
	mux.HandleFunc("POST "+APIPrefix+"/expressions/eval", s.editAPI.Evaluate)
	mux.HandleFunc("POST "+APIPrefix+"/validate", s.editAPI.Validate)
	mux.HandleFunc("POST "+APIPrefix+"/workflows/edit", s.editAPI.EditWorkflow)
	mux.HandleFunc("POST "+APIPrefix+"/pipelines/edit", s.editAPI.EditPipeline)
	mux.HandleFunc("POST "+APIPrefix+"/actions/edit", s.editAPI.EditAction)
	mux.HandleFunc("POST "+APIPrefix+"/copy", s.editAPI.Copy)
	mux.HandleFunc("POST "+APIPrefix+"/extract", s.editAPI.Extract)
	mux.HandleFunc("POST "+APIPrefix+"/pipelines/fields", s.editAPI.DetectFields)
	mux.HandleFunc("GET "+APIPrefix+"/pipelines/callers", s.editAPI.Callers)
	mux.HandleFunc("POST "+APIPrefix+"/preview", s.editAPI.Preview)
	mux.HandleFunc("POST "+APIPrefix+"/tests/run", s.editAPI.RunTest)
	mux.HandleFunc("POST "+APIPrefix+"/runs", s.handleStartRun)
	mux.HandleFunc("GET "+APIPrefix+"/runs", s.handleListRuns)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}", s.handleGetRun)
	mux.HandleFunc("POST "+APIPrefix+"/runs/{id}/cancel", s.handleCancelRun)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}/steps", s.handleSteps)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}/steps/{action}", s.handleStep)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}/links", s.handleLinks)
	mux.HandleFunc("GET "+APIPrefix+"/events", s.handleEvents)
	mux.HandleFunc("GET "+APIPrefix+"/state", s.handleListState)
	mux.HandleFunc("GET "+APIPrefix+"/state/{key}", s.handleGetState)
	mux.HandleFunc("PUT "+APIPrefix+"/state/{key}", s.handleSetState)
	mux.HandleFunc("DELETE "+APIPrefix+"/state/{key}", s.handleDeleteState)
	mux.HandleFunc("GET "+APIPrefix+"/triggers", s.handleTriggers)
	mux.HandleFunc("GET "+APIPrefix+"/services", s.handleServices)
	mux.HandleFunc("GET "+APIPrefix+"/templates", s.handleTemplates)
	mux.HandleFunc("GET "+APIPrefix+"/templates/{id}", s.handleTemplate)
	mux.HandleFunc("POST "+APIPrefix+"/templates/{id}", s.handleCreateTemplate)
	mux.HandleFunc("GET "+APIPrefix+"/plugins", s.pluginAPI.List)
	mux.HandleFunc("POST "+APIPrefix+"/plugins/{name}/trust", s.pluginAPI.Trust)
	mux.HandleFunc("POST "+APIPrefix+"/plugins/{name}/untrust", s.pluginAPI.Untrust)
	mux.HandleFunc("POST "+APIPrefix+"/plugins/{name}/reload", s.pluginAPI.Reload)
	mux.HandleFunc("GET "+APIPrefix+"/version", handleVersion)
	mux.HandleFunc("GET "+APIPrefix+"/health", s.handleHealth)
	mux.HandleFunc("GET "+APIPrefix+"/metrics", s.handleMetrics)
	mux.HandleFunc("GET /metrics", s.handleMetrics) // the default path of Prometheus
	mux.HandleFunc("/", s.handleUI)
	mux.HandleFunc(APIPrefix+"/", func(w http.ResponseWriter, r *http.Request) {
		reply.Error(w, http.StatusNotFound, fmt.Sprintf("unknown endpoint %s %s", r.Method, r.URL.Path))
	})
	return guard(mux, s.warn)
}

// EditorOffText answers the requests of the editor when it is off.
const EditorOffText = "the editor is off for this service; install the service with --editor to use it, or edit the project with runnel serve --no-triggers"

// monitorHandler serves version, health and metrics; everything else gets 404 with
// EditorOffText.
func (s *Server) monitorHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+APIPrefix+"/version", handleVersion)
	mux.HandleFunc("GET "+APIPrefix+"/health", s.handleHealth)
	mux.HandleFunc("GET "+APIPrefix+"/metrics", s.handleMetrics)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case isPageFile(r):
			serveUI(s.ui, w, r)
			return
		case wantsPage(r) && s.servePage(w, r):
			return
		}
		reply.JSON(w, http.StatusNotFound, reply.Body{Error: EditorOffText, Code: CodeEditorOff})
	})
	return mux
}

// CodeEditorOff is the code of the answers of a service without the editor.
const CodeEditorOff = "editor_off"

// guard rejects requests that do not come from a local client of this server.
func guard(next http.Handler, warn func(string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w = logWriter{ResponseWriter: w, r: r, warn: warn}
		if !httpx.IsLoopback(r.Host) {
			reply.Error(w, http.StatusForbidden, "requests must be addressed to localhost or 127.0.0.1")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			reply.Error(w, http.StatusForbidden, "requests from other origins are not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// logWriter writes the details of unexpected errors that reply.Err answers with a
// general message to the server log, with the request they belong to.
type logWriter struct {
	http.ResponseWriter
	r    *http.Request
	warn func(string)
}

func (l logWriter) LogError(err error) {
	l.warn(fmt.Sprintf("%s %s: %v", l.r.Method, l.r.URL.Path, err))
}

// Unwrap gives http.ResponseController the writer of the server (Flush of event streams).
func (l logWriter) Unwrap() http.ResponseWriter { return l.ResponseWriter }

// logRun writes a line for a run that has ended to the server log (S71): succeeded and
// cancelled as info, failed as warning, with the fields tools filter on.
func logRun(l *slog.Logger, r runs.Run) {
	level := slog.LevelInfo
	if r.Status == workflow.Failed {
		level = slog.LevelWarn
	}
	attrs := []slog.Attr{slog.String("run", r.ID), slog.String("path", r.Path), slog.String("status", string(r.Status)),
		slog.Int64("durationMs", r.DurationMs)}
	if r.Trigger != "" {
		attrs = append(attrs, slog.String("trigger", r.Trigger))
	}
	if r.Error != "" {
		attrs = append(attrs, slog.String("error", r.Error))
	}
	l.LogAttrs(context.Background(), level, "run "+string(r.Status), attrs...)
}
