package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/runnelhq/runnel/internal/logfile"
	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/server"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// DefaultStopTimeout is the time running runs get to end when the service stops.
const DefaultStopTimeout = 30 * time.Second

func newServiceCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Install and control Runnel as a Windows service",
		Long: "Runs the server of a project (like \"runnel serve\") as a Windows service, so that its\n" +
			"triggers run without anyone logged on. Install, uninstall, start and stop need a console\n" +
			"started as administrator. Several services (one per project) are told apart by --name.\n" +
			"The service writes its log to " + `%ProgramData%\runnel\logs\<name>.log` + "; start, stop, warnings\n" +
			"and errors also go to the Event Viewer (Windows Logs > Application, source <name>).",
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if runtime.GOOS != "windows" {
				return winsvc.ErrNotSupported
			}
			return nil
		},
	}
	cmd.AddCommand(newServiceInstallCommand(), newServiceUninstallCommand(), newServiceStartCommand(),
		newServiceStopCommand(), newServiceStatusCommand(), newServiceRunCommand())
	return cmd
}

func nameFlag(cmd *cobra.Command, name *string) {
	cmd.Flags().StringVar(name, "name", winsvc.DefaultName, "name of the service")
}

// nameOpt is " --name x" for messages, empty for the default name.
func nameOpt(name string) string {
	if name == winsvc.DefaultName {
		return ""
	}
	return " --name " + name
}

// installOptions are the flags of "runnel service install".
type installOptions struct {
	name, account, start string
	listener             listenerOptions
	port                 int
	stopTimeout          time.Duration
	historyDir           string
	log                  logOptions
	// editor serves the editor API on the port; without it only health and metrics.
	editor bool
	// environment is the environment of the service (ADR 0031).
	environment string
	// noRestart, updatePassword and json: see installService (S85).
	noRestart, updatePassword, json bool
}

// serviceConfig checks the options and works out the service for the project in root,
// run by exe.
func serviceConfig(o installOptions, root, exe string) (winsvc.Config, error) {
	if err := winsvc.CheckName(o.name); err != nil {
		return winsvc.Config{}, err
	}
	if err := winsvc.CheckStart(o.start); err != nil {
		return winsvc.Config{}, err
	}
	if o.port < 1 || o.port > 65535 {
		return winsvc.Config{}, fmt.Errorf("invalid --port %d (expected 1–65535)", o.port)
	}
	if o.stopTimeout < 0 {
		return winsvc.Config{}, fmt.Errorf("invalid --stop-timeout %s (expected 0 or more, e.g. 30s)", o.stopTimeout)
	}
	if err := o.listener.check(); err != nil {
		return winsvc.Config{}, err
	}
	if _, _, err := o.log.check(); err != nil {
		return winsvc.Config{}, err
	}
	logFile := ""
	if o.log.file != "" {
		var err error
		if logFile, err = filepath.Abs(o.log.file); err != nil {
			return winsvc.Config{}, err
		}
	}
	listener, err := o.listener.absolute()
	if err != nil {
		return winsvc.Config{}, err
	}
	display := "Runnel"
	if o.name != winsvc.DefaultName {
		display += " (" + o.name + ")"
	}
	args := append([]string{"service", "run", "--name", o.name, "--port", strconv.Itoa(o.port),
		"--stop-timeout", o.stopTimeout.String()}, listener.args()...)
	historyDir := winsvc.HistoryDir()
	if o.historyDir != "" {
		if historyDir, err = filepath.Abs(o.historyDir); err != nil {
			return winsvc.Config{}, err
		}
		args = append(args, "--history-dir", historyDir)
	}
	if o.editor {
		args = append(args, "--editor")
	}
	if o.environment != "" {
		if err := checkEnvironment(root, o.environment); err != nil {
			return winsvc.Config{}, err
		}
		args = append(args, "--environment", o.environment)
	}
	args = append(args, o.log.serviceArgs(logFile)...)
	logDir := winsvc.LogDir()
	if logFile != "" {
		logDir = filepath.Dir(logFile)
	}
	c := winsvc.Config{
		Name:        o.name,
		DisplayName: display,
		Description: fmt.Sprintf("Runnel server for the project %s (http://127.0.0.1:%d)", root, o.port),
		Exe:         exe,
		Args:        append(args, root),
		Account:     winsvc.NormalizeAccount(o.account),
		Start:       o.start,
		LogDir:      logDir,
		HistoryDir:  historyDir,
		// The default folder is protected like the certificate; an own one may be shared
		// with runnel serve of a user (ADR 0026), so the account only gets write access.
		HistoryShared: o.historyDir != "",
		SecretsDir:    winsvc.SecretsDir(),
	}
	if listener.TLS == "auto" {
		c.TLSDir = winsvc.TLSDir()
	}
	return c, nil
}

func newServiceInstallCommand() *cobra.Command {
	var o installOptions
	cmd := &cobra.Command{
		Use:   "install [project-dir]",
		Short: "Install the service for a project",
		Long: "Installs a Windows service that serves the project in project-dir (or the current directory)\n" +
			"like \"runnel serve\" and starts its triggers. The service runs this runnel.exe; after moving\n" +
			"it, install the service again.\n\n" +
			"Account: LocalService by default (few rights, no password; it reaches network shares only if\n" +
			"they allow anyone to read). Use --account for another one: NetworkService, LocalSystem,\n" +
			"DOMAIN\\user (asks for the password; the account needs the right \"Log on as a service\") or a\n" +
			"group managed service account DOMAIN\\name$ (no password). The account must be able to read\n" +
			"the project folder.\n\n" +
			"Windows restarts the service after a failure (after 10s, 1m and 5m). When it stops, running\n" +
			"runs get --stop-timeout to end before they are cancelled.\n\n" +
			"On --port the service serves health and metrics (runnel health); the editor only with --editor.\n" +
			"The editor has no login: anyone on this computer could change and start workflows with the\n" +
			"rights of the service account. To edit the project, use runnel serve --no-triggers --port <other>\n" +
			"in your own account instead.\n\n" +
			"With --environment, the service runs with that environment of the project: runs that name none\n" +
			"use it, and triggers of other environments are inactive (e.g. test and prod on two computers).\n\n" +
			"If the service is installed already, install changes it to the given options instead (for tools\n" +
			"like Ansible or DSC): it reports what changed, and restarts a running service only after a change\n" +
			"(not with --no-restart). The password of an account is asked for again only if the account\n" +
			"changes or with --update-password; in scripts it is read from stdin. --json prints the result.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			root, err := findProject(dir)
			if err != nil {
				return err
			}
			if root, err = filepath.Abs(root); err != nil {
				return err
			}
			exe, err := os.Executable()
			if err != nil {
				return fmt.Errorf("cannot find runnel.exe: %w", err)
			}
			if exe, err = filepath.EvalSymlinks(exe); err != nil {
				return fmt.Errorf("cannot find runnel.exe: %w", err)
			}
			c, err := serviceConfig(o, root, exe)
			if err != nil {
				return err
			}
			return installService(cmd, o, c)
		},
	}
	nameFlag(cmd, &o.name)
	cmd.Flags().IntVar(&o.port, "port", DefaultPort, "TCP port on 127.0.0.1 for health, metrics and (with --editor) the editor")
	cmd.Flags().BoolVar(&o.editor, "editor", false, "also serve the editor (no login: anyone on this computer can use it)")
	environmentFlag(cmd, &o.environment)
	listenerFlags(cmd, &o.listener)
	cmd.Flags().StringVar(&o.account, "account", "LocalService", "account the service runs as")
	cmd.Flags().StringVar(&o.start, "start", winsvc.StartDelayed, "start type: auto, delayed (auto, shortly after Windows has started) or manual")
	cmd.Flags().DurationVar(&o.stopTimeout, "stop-timeout", DefaultStopTimeout, "time running runs get to end when the service stops, before they are cancelled")
	historyDirFlag(cmd, &o.historyDir, `%ProgramData%\runnel\history`)
	logFlags(cmd, &o.log)
	logFileFlags(cmd, &o.log, `%ProgramData%\runnel\logs\<name>.log`)
	cmd.Flags().BoolVar(&o.noRestart, "no-restart", false, "after a change, do not restart a running service (it uses the change at its next start)")
	cmd.Flags().BoolVar(&o.updatePassword, "update-password", false, "ask for the password of the account again, e.g. after it was changed")
	cmd.Flags().BoolVar(&o.json, "json", false, "print the result as JSON (created, changed, changes, restarted)")
	return cmd
}

func newServiceUninstallCommand() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Stop and remove the service",
		Long:  "Stops the service if it runs and removes it and its event source. The log files are kept.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := winsvc.CheckName(name); err != nil {
				return err
			}
			if err := winsvc.Uninstall(name, func(msg string) { cmd.Println(msg) }); err != nil {
				return err
			}
			cmd.Printf("Removed service %s; the log files in %s are kept\n", name, winsvc.LogDir())
			return nil
		},
	}
	nameFlag(cmd, &name)
	return cmd
}

func newServiceStartCommand() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start the service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := winsvc.CheckName(name); err != nil {
				return err
			}
			if err := winsvc.Start(name); err != nil {
				return err
			}
			cmd.Printf("Started service %s; see its state with: runnel service status%s\n", name, nameOpt(name))
			return nil
		},
	}
	nameFlag(cmd, &name)
	return cmd
}

func newServiceStopCommand() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the service",
		Long:  "Stops the service: no new runs are started, running runs get the stop timeout of the service to end.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := winsvc.CheckName(name); err != nil {
				return err
			}
			if err := winsvc.Stop(name, winsvc.StopWait, func(msg string) { cmd.Println(msg) }); err != nil {
				return err
			}
			cmd.Printf("Service %s stopped\n", name)
			return nil
		},
	}
	nameFlag(cmd, &name)
	return cmd
}

func newServiceStatusCommand() *cobra.Command {
	var name string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the state of the service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := winsvc.CheckName(name); err != nil {
				return err
			}
			info, err := winsvc.Status(name)
			if err != nil {
				return err
			}
			st := statusOf(info, winsvc.LogDir())
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(st)
			}
			cmd.Printf("Service:  %s (%s)\n", st.Name, st.DisplayName)
			cmd.Printf("State:    %s\n", st.State)
			cmd.Printf("Start:    %s\n", st.Start)
			cmd.Printf("Account:  %s\n", st.Account)
			if st.Project != "" {
				cmd.Printf("Project:  %s%s\n", st.Project, environmentNote(st.Options["environment"]))
			}
			cmd.Printf("Command:  %s\n", st.Command)
			cmd.Printf("Log:      %s\n", st.Log)
			return nil
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the state and the options of the service as JSON")
	return cmd
}

// newServiceRunCommand is the command line of the installed service; Windows starts it.
func newServiceRunCommand() *cobra.Command {
	var name string
	var listen listenerOptions
	var port int
	var stopTimeout time.Duration
	var historyDir string
	var logOpts logOptions
	var editor bool
	var environment string
	cmd := &cobra.Command{
		Use:    "run project-dir",
		Short:  "Run as the service (started by Windows)",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if ok, err := winsvc.IsService(); err != nil || !ok {
				return fmt.Errorf(`"runnel service run" is started by Windows for an installed service; to run the server in this console, use "runnel serve"`)
			}
			return winsvc.Run(name, stopTimeout, func(ctx context.Context, events winsvc.Logger) error {
				if historyDir == "" {
					historyDir = winsvc.HistoryDir()
				}
				return runService(ctx, events, serviceRun{name: name, dir: args[0], port: port, stopTimeout: stopTimeout, listen: listen,
					historyDir: historyDir, log: logOpts, editor: editor, environment: environment,
					page: servicePage(name, port, args[0], environment, cmd.Flags())})
			})
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().IntVar(&port, "port", DefaultPort, "TCP port on 127.0.0.1")
	cmd.Flags().BoolVar(&editor, "editor", false, "also serve the editor")
	environmentFlag(cmd, &environment)
	listenerFlags(cmd, &listen)
	cmd.Flags().DurationVar(&stopTimeout, "stop-timeout", DefaultStopTimeout, "time running runs get to end when stopping")
	historyDirFlag(cmd, &historyDir, `%ProgramData%\runnel\history`)
	logFlags(cmd, &logOpts)
	logFileFlags(cmd, &logOpts, `%ProgramData%\runnel\logs\<name>.log`)
	return cmd
}

// serviceLogFile returns the log file of a service: file, or <name>.log in the log folder.
func serviceLogFile(name, file string) string {
	if file != "" {
		if abs, err := filepath.Abs(file); err == nil {
			return abs
		}
		return file
	}
	return filepath.Join(winsvc.LogDir(), name+".log")
}

// editPort proposes a port for runnel serve next to a service on port.
func editPort(port int) int {
	if port+10 > 65535 {
		return port - 10
	}
	return port + 10
}

// servicePage builds the commands of the page of the service (mockup E37): editing the
// project next to it (with its environment, ADR 0031), and installing it again with
// --editor and the flags it runs with (those of its command line; --account and --start
// are not on it).
func servicePage(name string, port int, dir, environment string, flags *pflag.FlagSet) *server.ServicePage {
	install := []string{"runnel", "service", "install"}
	flags.Visit(func(f *pflag.Flag) {
		if f.Name == "editor" {
			return
		}
		if f.Value.Type() == "bool" {
			install = append(install, "--"+f.Name)
			return
		}
		install = append(install, "--"+f.Name, f.Value.String())
	})
	install = append(install, "--editor", dir)
	edit := []string{"runnel", "serve", "--no-triggers", "--port", strconv.Itoa(editPort(port))}
	if environment != "" {
		edit = append(edit, "--environment", environment)
	}
	return &server.ServicePage{
		Name:      name,
		Edit:      commandLine(append(edit, dir)...),
		Uninstall: "runnel service uninstall" + nameOpt(name),
		Install:   commandLine(install...),
	}
}

// commandLine joins args for a Windows console, quoting those with spaces.
func commandLine(args ...string) string {
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t") {
			args[i] = `"` + a + `"`
		}
	}
	return strings.Join(args, " ")
}

// serviceRun are the flags of "runnel service run".
type serviceRun struct {
	name, dir   string
	port        int
	stopTimeout time.Duration
	listen      listenerOptions
	historyDir  string
	log         logOptions
	editor      bool
	environment string
	// page describes the service for the page a browser gets without --editor (E37).
	page *server.ServicePage
}

// runService serves the project for the service: the whole log goes to the log file,
// start, stop, warnings and errors also to the Event Viewer.
func runService(ctx context.Context, events winsvc.Logger, o serviceRun) error {
	name, logOpts := o.name, o.log
	_, maxSize, err := logOpts.check()
	if err != nil {
		events.Error(err.Error())
		return err
	}
	path := serviceLogFile(name, logOpts.file)
	lf, err := logfile.Open(path, maxSize, logOpts.files)
	if err != nil {
		events.Error(fmt.Sprintf("%s: %v", path, err))
		return err
	}
	defer func() { _ = lf.Close() }()
	logger, err := newLogger(lf, logOpts, time.DateTime)
	if err != nil {
		return err
	}
	// ${secret:local/…} reads from the store of the service (runnel secret set --service).
	err = runServer(ctx, serveConfig{Dir: o.dir, Port: o.port, StopTimeout: o.stopTimeout, Triggers: o.listen, TLSDir: winsvc.TLSDir(),
		HistoryDir: o.historyDir, Logger: logger, NoEditor: !o.editor, Service: o.page, Environment: o.environment,
		Secrets: secretstore.Fixed(serviceSecrets()),
		Log:     func(msg string) { logger.Info(msg) },
		Warn:    func(msg string) { logger.Warn(msg); events.Warn(msg) },
		Print:   func(msg string) { logger.Info(msg); events.Info(msg) },
	})
	if err != nil {
		logger.Error(err.Error())
	}
	return err
}
