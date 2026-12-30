package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/server"
	"github.com/runnelhq/runnel/internal/templates"
	"github.com/runnelhq/runnel/internal/transforms"
	"github.com/runnelhq/runnel/internal/version"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// DefaultPort is the port of "runnel serve" unless --port is given.
const DefaultPort = 7300

func newServeCommand() *cobra.Command {
	var port int
	var stopTimeout time.Duration
	var listen listenerOptions
	var historyDir string
	var logOpts logOptions
	var noTriggers bool
	var environment string
	var templatesURL string
	cmd := &cobra.Command{
		Use:   "serve [project-dir]",
		Short: "Start the server for a project (API for the editor)",
		Long: "Starts the server for the project in project-dir (or the current directory), found by its\n" +
			"project.yaml in that directory or above. Without a project, the editor offers to create one\n" +
			"in project-dir, like \"runnel init\". The server listens on 127.0.0.1 only and serves the\n" +
			"API under " + server.APIPrefix + " (files, catalog, validation, runs, live events).\n" +
			"It starts the runs of the project's triggers (*" + model.TriggerEnding + ", in any folder) at their times; changed\n" +
			"trigger files are picked up while it runs. HTTP triggers get their own listener (--triggers),\n" +
			"opened once an http trigger is enabled. On the network it needs HTTPS: --triggers-tls auto creates\n" +
			"a certificate once (in " + userTLSDir() + "), --triggers-cert and --triggers-key use an own one.\n" +
			"With --no-triggers it starts no triggers and opens no listener: to edit a project while the\n" +
			"Windows service runs its triggers (use another --port than the service).\n" +
			"Stop it with Ctrl+C; running workflows are cancelled, after --stop-timeout if given.\n" +
			"To run it as a Windows service, see \"runnel service install\".",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			logger, err := newLogger(cmd.OutOrStdout(), logOpts, "15:04:05")
			if err != nil {
				return err
			}
			if historyDir == "" {
				if historyDir, err = history.DefaultBase(); err != nil {
					logger.Warn(fmt.Sprintf("the run history is off, runs are kept in memory only: %v", err))
				}
			}
			return runServer(cmd.Context(), serveConfig{Dir: dir, Port: port, StopTimeout: stopTimeout, Triggers: listen, TLSDir: userTLSDir(),
				HistoryDir: historyDir, Logger: logger, Log: func(m string) { logger.Info(m) }, Warn: func(m string) { logger.Warn(m) },
				Print: func(msg string) { cmd.Println(msg) }, StopHint: "; press Ctrl+C to stop", AllowNoProject: true, Secrets: userSecrets(),
				NoTriggers: noTriggers, Environment: environment, TemplatesURL: templatesURL})
		},
	}
	cmd.Flags().IntVar(&port, "port", DefaultPort, "TCP port on 127.0.0.1 (0 picks a free port)")
	listenerFlags(cmd, &listen)
	cmd.Flags().BoolVar(&noTriggers, "no-triggers", false, "start no triggers and open no listener, e.g. while the Windows service runs them")
	environmentFlag(cmd, &environment)
	cmd.Flags().DurationVar(&stopTimeout, "stop-timeout", 0, "time running runs get to end when stopping, before they are cancelled (e.g. 30s; 0: cancel at once)")
	historyDirFlag(cmd, &historyDir, defaultHistoryHint)
	cmd.Flags().StringVar(&templatesURL, "templates-url", "", "address of the template catalog of the editor, \""+templates.Off+"\" for none; empty: $"+
		templates.EnvURL+", else "+templates.DefaultURL)
	logFlags(cmd, &logOpts)
	return cmd
}

// serveConfig configures runServer, shared by "runnel serve" and the Windows service.
type serveConfig struct {
	Dir  string
	Port int
	// StopTimeout is the time running runs get to end when ctx is done, before they
	// are cancelled; no new runs are started in that time.
	StopTimeout time.Duration
	// Log and Warn receive the messages of the server log; Print the lines about the
	// server itself (project, address, stopped).
	Log, Warn, Print func(msg string)
	// StopHint follows the line with the address, e.g. "; press Ctrl+C to stop".
	StopHint string
	// Triggers configures the listener of http triggers; TLSDir is the folder of its
	// self-signed certificate.
	Triggers listenerOptions
	TLSDir   string
	// HistoryDir is the folder with the run histories of projects (ADR 0026).
	HistoryDir string
	// Logger gets a line per run that has ended (S71); nil: none.
	Logger *slog.Logger
	// AllowNoProject serves Dir without a project: the editor then offers to create one
	// there (R10, "runnel serve"; not the Windows service).
	AllowNoProject bool
	// Secrets is the local secret store of runs, triggers and the editor: that of the
	// user ("runnel serve") or of the Windows service.
	Secrets secretstore.Source
	// NoTriggers starts no triggers and no listener ("runnel serve --no-triggers").
	NoTriggers bool
	// NoEditor serves only version, health and metrics (the service without --editor).
	NoEditor bool
	// Service describes the Windows service for its page without the editor (E37).
	Service *server.ServicePage
	// Environment is the environment of the server (--environment, ADR 0031).
	Environment string
	// TemplatesURL is the address of the template catalog (--templates-url, ADR 0030);
	// empty: RUNNEL_TEMPLATES_URL, else the default.
	TemplatesURL string
}

// environmentFlag adds --environment of the server (ADR 0031) to "runnel serve" and
// the Windows service.
func environmentFlag(cmd *cobra.Command, env *string) {
	cmd.Flags().StringVar(env, "environment", "", "environment of this server: runs without one use it, triggers of other environments are inactive")
}

// findProject returns the project directory of dir: dir or the first directory above
// it with a project.yaml.
func findProject(dir string) (string, error) {
	root, found, err := model.FindProjectDir(dir)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no project (%s) found in %s or above", model.ProjectFile, dir)
	}
	return root, nil
}

// serveDir returns the folder to serve: the project directory of dir, or – with
// allowNone and no project in dir or above – dir itself, which must be a folder.
func serveDir(dir string, allowNone bool) (string, error) {
	if !allowNone {
		return findProject(dir)
	}
	root, found, err := model.FindProjectDir(dir)
	if err != nil || found {
		return root, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return "", fmt.Errorf("no project (%s) found, and %s is not a folder that exists", model.ProjectFile, dir)
	}
	return abs, nil
}

// runServer serves the project until ctx is done.
func runServer(ctx context.Context, c serveConfig) error {
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("invalid --port %d (expected 0–65535; 0 picks a free port)", c.Port)
	}
	if err := c.Triggers.check(); err != nil {
		return err
	}
	if c.StopTimeout < 0 {
		return fmt.Errorf("invalid --stop-timeout %s (expected 0 or more, e.g. 30s)", c.StopTimeout)
	}
	if c.TemplatesURL == "" {
		c.TemplatesURL = os.Getenv(templates.EnvURL)
	}
	if err := templates.CheckURL(c.TemplatesURL); err != nil {
		return err
	}
	root, err := serveDir(c.Dir, c.AllowNoProject)
	if err != nil {
		return err
	}
	if c.NoTriggers {
		c.Triggers = listenerOptions{}
	}
	tlsConfig, err := c.Triggers.tlsConfig(c.TLSDir, c.Log, c.Warn)
	if err != nil {
		return err
	}
	srv, err := server.Open(server.Options{Dir: root, Registry: actions.Builtin(), Transforms: transforms.Builtin(), Log: c.Log, Warn: c.Warn,
		TriggerListen: c.Triggers.Address, TriggerTLS: tlsConfig, HistoryDir: c.HistoryDir, Logger: c.Logger,
		Secrets: c.Secrets, NoTriggers: c.NoTriggers, NoEditor: c.NoEditor, Service: c.Service, Environment: c.Environment,
		Services:     projectServices(winsvc.List, c),
		TemplatesURL: c.TemplatesURL})
	if err != nil {
		return err
	}
	defer func() { _ = srv.Close() }()
	if c.Environment != "" && !srv.HasProject() {
		return fmt.Errorf("--environment %s needs a project, but there is none in %s", c.Environment, root)
	}

	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)))
	if err != nil {
		return fmt.Errorf("cannot listen on port %d (is another runnel serve or service running? use --port): %w", c.Port, err)
	}
	// IdleTimeout closes kept-alive connections nobody uses; no WriteTimeout, which would end
	// the event streams of the editor.
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		if n := srv.Running(); c.StopTimeout > 0 && n > 0 {
			c.Log(fmt.Sprintf("stopping: no new runs; waiting up to %s for %s to end", c.StopTimeout, plural(n, "running run")))
			drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.StopTimeout)
			err := srv.Drain(drain)
			cancel()
			if err != nil {
				c.Warn(fmt.Sprintf("stopping: cancelling %s still running after %s", plural(srv.Running(), "run"), c.StopTimeout))
			}
		}
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		// First cancel the runs and end the event streams, then stop the HTTP server.
		if err := srv.Shutdown(shutdown); err != nil {
			c.Warn("warning: not all runs ended in time")
		}
		_ = hs.Shutdown(shutdown)
	}()

	// The version first: after an update, the log shows which runnel.exe serves.
	c.Print("Starting " + version.Get().String())
	if srv.HasProject() {
		c.Print(fmt.Sprintf("Serving project %s%s", root, environmentNote(c.Environment)))
	} else {
		c.Print(fmt.Sprintf("No project in %s; open the editor to create one", root))
	}
	if c.NoEditor {
		c.Print(fmt.Sprintf("Listening on http://%s for health and metrics only, the editor is off (install with --editor to use it)%s", ln.Addr(), c.StopHint))
	} else {
		c.Print(fmt.Sprintf("Listening on http://%s (API under %s)%s", ln.Addr(), server.APIPrefix, c.StopHint))
	}
	if c.NoTriggers {
		c.Print("Triggers are off (--no-triggers): they start no runs here")
	}
	srv.StartTriggers(ctx)
	err = hs.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		<-stopped
		c.Print("Server stopped")
		return nil
	}
	return err
}

// defaultHistoryHint names the default folder of run histories in the help of serve.
const defaultHistoryHint = `%LOCALAPPDATA%\runnel\history on Windows, ~/.local/state/runnel/history elsewhere`

// historyDirFlag adds --history-dir: the folder with the run histories of projects
// (ADR 0026); the project's history is in a subfolder named after the project folder.
func historyDirFlag(cmd *cobra.Command, dir *string, def string) {
	cmd.Flags().StringVar(dir, "history-dir", "", "folder for the run histories of projects (each in a subfolder); empty: "+def)
}

// environmentNote names the environment of the server for the line about the project.
func environmentNote(env string) string {
	if env == "" {
		return ""
	}
	return " with environment " + env
}
