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
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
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
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/triggers"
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
	// Environment is the environment of this server (--environment, ADR 0031): it
	// replaces the default environment of the project for runs that name none, and
	// triggers of other environments are not active. Empty: none.
	Environment string
}

// Server serves the API for one project.
type Server struct {
	dir        string
	root       *os.Root
	registry   *action.Registry
	transforms *transform.Registry
	ui         fs.FS
	// writeMu serializes changes to files, so that the ETag check and the write
	// happen atomically with respect to other requests of this server.
	writeMu sync.Mutex
	runs    *runs.Manager
	// triggers starts the runs of the project's triggers (S37); see StartTriggers.
	triggers *triggers.Scheduler
	// stop is closed by Shutdown to end open event streams.
	stop     chan struct{}
	stopOnce sync.Once
	// testing holds the names of connections being tested (one test each at a time).
	testing sync.Map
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
	dataDir       string
	// secrets returns the local secret store (Options.Secrets; replaced by tests).
	// secretMu serializes its changes; secretErr is the last error of reading it in the
	// server log, so that it is logged once.
	secrets   secretstore.Source
	secretMu  sync.Mutex
	secretErr string
	// now and diskFree are replaced by tests.
	now      func() time.Time
	diskFree func(dir string) (free, total uint64, err error)
	// noEditor serves only the endpoints for monitoring (Options.NoEditor).
	noEditor bool
	// service describes the Windows service for its page (Options.Service).
	service *ServicePage
	// environment is the environment of this server (Options.Environment).
	environment string
}

// New opens the project directory. Close releases it.
func New(opts Options) (*Server, error) {
	if opts.NoTriggers {
		opts.TriggerListen, opts.TriggerTLS = "", nil
	}
	root, err := os.OpenRoot(opts.Dir)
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
	s := &Server{dir: opts.Dir, root: root, registry: opts.Registry, transforms: opts.Transforms, ui: ui, runs: runs.NewManager(),
		stop: make(chan struct{}), warn: warn, info: opts.Log,
		started: time.Now(), triggerListen: opts.TriggerListen, triggerTLS: opts.TriggerTLS, now: time.Now, diskFree: diskFree,
		secrets: opts.Secrets, noEditor: opts.NoEditor, service: opts.Service, environment: opts.Environment}
	if s.secrets == nil {
		s.secrets = secretstore.User
	}
	p, err := model.LoadProject(opts.Dir)
	if err == nil {
		s.projectName = p.Name
	}
	if opts.Environment != "" && (p == nil || p.Environments[opts.Environment] == nil) {
		_ = root.Close()
		return nil, environmentError(opts.Environment, p)
	}
	if s.info == nil {
		s.info = func(string) {}
	}
	if opts.HistoryDir != "" {
		s.openHistory(opts.HistoryDir, opts.Log)
	}
	s.dataDir = dataDir(opts.HistoryDir, opts.Dir)
	if opts.Logger != nil {
		s.runs.OnEnd(func(r runs.Run) { logRun(opts.Logger, r) })
	}
	s.onError = runs.NewErrorQueue(s.runOnError, s.warn)
	s.runs.OnFailed(s.onError.Add)
	s.triggers = triggers.New(triggers.Options{Dir: opts.Dir, Start: s.startTrigger, Running: s.running, Log: opts.Log, Warn: opts.Warn,
		Listen: opts.TriggerListen, TLS: opts.TriggerTLS, LastRun: s.lastTriggerRun, Secrets: s.secrets, Off: opts.NoTriggers,
		Environment: opts.Environment})
	return s, nil
}

// environmentError explains an --environment the project does not have (ADR 0031).
func environmentError(env string, p *model.Project) error {
	if p == nil || len(p.Environments) == 0 {
		return fmt.Errorf("environment %q not found: the project has no environments (files in %s/)", env, model.EnvironmentsDir)
	}
	return fmt.Errorf("environment %q not found (available: %s)", env, strings.Join(p.EnvironmentNames(), ", "))
}

// loadProject loads the project as the editor and the runs of this server see it: the
// environment of the server replaces the default environment (ADR 0031).
func (s *Server) loadProject() (*model.Project, error) {
	p, err := model.LoadProject(s.dir)
	if p != nil && s.environment != "" {
		p.DefaultEnvironment = s.environment
	}
	return p, err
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
	return s.runs.Shutdown(ctx)
}

// Drain stops starting runs (triggers and the API get "the server is shutting down",
// 503) and waits until the running runs have ended or ctx is done, without cancelling
// them (S41). Call Shutdown afterwards for the rest.
func (s *Server) Drain(ctx context.Context) error {
	s.onError.Close() // waiting error workflows are dropped; a running one may end
	return s.runs.Drain(ctx)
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
	return s.root.Close()
}

// openHistory opens the project's run history in base. If it cannot be opened, the
// server runs without it (runs in memory only) and says so in the server log.
func (s *Server) openHistory(base string, log func(string)) {
	dir, err := history.ProjectDir(base, s.dir)
	if err == nil {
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
	if p, err := model.LoadProject(s.dir); err == nil {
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
		return guard(s.monitorHandler())
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+APIPrefix+"/projects/current", s.handleProject)
	mux.HandleFunc("GET "+APIPrefix+"/projects/current/tree", s.handleTree)
	mux.HandleFunc("GET "+APIPrefix+"/files/{path...}", s.handleGetFile)
	mux.HandleFunc("PUT "+APIPrefix+"/files/{path...}", s.handlePutFile)
	mux.HandleFunc("DELETE "+APIPrefix+"/files/{path...}", s.handleDeleteFile)
	mux.HandleFunc("POST "+APIPrefix+"/folders", s.handleCreateFolder)
	mux.HandleFunc("DELETE "+APIPrefix+"/folders/{path...}", s.handleDeleteFolder)
	mux.HandleFunc("POST "+APIPrefix+"/rename", s.handleRename)
	mux.HandleFunc("GET "+APIPrefix+"/references/{path...}", s.handleReferences)
	mux.HandleFunc("GET "+APIPrefix+"/catalog", s.handleCatalog)
	mux.HandleFunc("GET "+APIPrefix+"/schemas/{kind}", s.handleSchema)
	mux.HandleFunc("GET "+APIPrefix+"/variables", s.handleVariables)
	mux.HandleFunc("GET "+APIPrefix+"/connections", s.handleConnections)
	mux.HandleFunc("POST "+APIPrefix+"/connections/{name}/test", s.handleTestConnection)
	mux.HandleFunc("POST "+APIPrefix+"/forms/edit", s.handleEditForm)
	mux.HandleFunc("GET "+APIPrefix+"/secrets", s.handleSecrets)
	mux.HandleFunc("PUT "+APIPrefix+"/secrets/{name}", s.handleSetSecret)
	mux.HandleFunc("DELETE "+APIPrefix+"/secrets/{name}", s.handleDeleteSecret)
	mux.HandleFunc("GET "+APIPrefix+"/expressions", s.handleExpressions)
	mux.HandleFunc("POST "+APIPrefix+"/expressions/eval", s.handleEvaluate)
	mux.HandleFunc("POST "+APIPrefix+"/validate", s.handleValidate)
	mux.HandleFunc("POST "+APIPrefix+"/workflows/edit", s.handleEditWorkflow)
	mux.HandleFunc("POST "+APIPrefix+"/pipelines/edit", s.handleEditPipeline)
	mux.HandleFunc("POST "+APIPrefix+"/copy", s.handleCopy)
	mux.HandleFunc("POST "+APIPrefix+"/pipelines/fields", s.handleDetectFields)
	mux.HandleFunc("POST "+APIPrefix+"/preview", s.handlePreview)
	mux.HandleFunc("POST "+APIPrefix+"/runs", s.handleStartRun)
	mux.HandleFunc("GET "+APIPrefix+"/runs", s.handleListRuns)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}", s.handleGetRun)
	mux.HandleFunc("POST "+APIPrefix+"/runs/{id}/cancel", s.handleCancelRun)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}/steps", s.handleSteps)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}/steps/{action}", s.handleStep)
	mux.HandleFunc("GET "+APIPrefix+"/runs/{id}/links", s.handleLinks)
	mux.HandleFunc("GET "+APIPrefix+"/events", s.handleEvents)
	mux.HandleFunc("GET "+APIPrefix+"/triggers", s.handleTriggers)
	mux.HandleFunc("GET "+APIPrefix+"/plugins", s.handlePlugins)
	mux.HandleFunc("POST "+APIPrefix+"/plugins/{name}/trust", s.handleTrustPlugin)
	mux.HandleFunc("POST "+APIPrefix+"/plugins/{name}/untrust", s.handleUntrustPlugin)
	mux.HandleFunc("POST "+APIPrefix+"/plugins/{name}/reload", s.handleReloadPlugin)
	mux.HandleFunc("GET "+APIPrefix+"/version", handleVersion)
	mux.HandleFunc("GET "+APIPrefix+"/health", s.handleHealth)
	mux.HandleFunc("GET "+APIPrefix+"/metrics", s.handleMetrics)
	mux.HandleFunc("GET /metrics", s.handleMetrics) // the default path of Prometheus
	mux.HandleFunc("/", s.handleUI)
	mux.HandleFunc(APIPrefix+"/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown endpoint %s %s", r.Method, r.URL.Path))
	})
	return guard(mux)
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
		writeJSON(w, http.StatusNotFound, apiError{Error: EditorOffText, Code: CodeEditorOff})
	})
	return mux
}

// CodeEditorOff is the code of the answers of a service without the editor.
const CodeEditorOff = "editor_off"

// guard rejects requests that do not come from a local client of this server.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !httpx.IsLoopback(r.Host) {
			writeError(w, http.StatusForbidden, "requests must be addressed to localhost or 127.0.0.1")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			writeError(w, http.StatusForbidden, "requests from other origins are not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// apiError is the body of all error responses.
type apiError = httpx.ErrorBody

// writeJSON writes v as indented JSON (readable when the API is used by hand).
func writeJSON(w http.ResponseWriter, status int, v any) { httpx.WriteJSON(w, status, v, true) }

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// writeErr maps an error to a response; errors of type *httpError carry their status.
func writeErr(w http.ResponseWriter, err error) {
	if he, ok := errors.AsType[*httpError](err); ok {
		writeJSON(w, he.status, apiError{Error: he.msg, Code: he.code})
		return
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, "file not found")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

type httpError struct {
	status int
	// code is the code of the response for the editor; empty: none.
	code string
	msg  string
}

func (e *httpError) Error() string { return e.msg }

func errorf(status int, format string, args ...any) error {
	return &httpError{status: status, msg: fmt.Sprintf(format, args...)}
}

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
