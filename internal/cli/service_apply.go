package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/runnelhq/runnel/internal/winsvc"
)

// installResult is what "runnel service install --json" prints (S85).
type installResult struct {
	Name    string `json:"name"`
	Project string `json:"project"`
	// Created: the service was not installed before. Changed: created, or its settings
	// changed (Changes names them).
	Created   bool     `json:"created"`
	Changed   bool     `json:"changed"`
	Changes   []string `json:"changes"`
	Restarted bool     `json:"restarted"`
	// State is the state of the service afterwards (running, stopped …).
	State string `json:"state"`
}

// planInstall works out what installing c does with the installed service cur (nil:
// none): the settings that change, and whether to ask for the password of the account.
func planInstall(cur *winsvc.Info, c winsvc.Config, updatePassword bool) (changes []string, askPassword bool, err error) {
	if cur == nil {
		return nil, winsvc.NeedsPassword(c.Account), nil
	}
	if !cur.IsRunnel() {
		return nil, false, fmt.Errorf("service %q is installed but does not run runnel (%s); choose another --name", c.Name, cur.Command)
	}
	changes = winsvc.Changes(*cur, c)
	if winsvc.NeedsPassword(c.Account) && (updatePassword || slices.Contains(changes, "account")) {
		askPassword = true
		if !slices.Contains(changes, "account") {
			changes = append(changes, "password")
		}
	}
	return changes, askPassword, nil
}

// installService installs the service c, or changes the installed one to c, and
// restarts it after a change if it runs (S85).
func installService(cmd *cobra.Command, o installOptions, c winsvc.Config) error {
	// Before asking for a password: reading the status works without these rights.
	if err := winsvc.CheckRights(); err != nil {
		return err
	}
	var cur *winsvc.Info
	switch info, err := winsvc.Status(c.Name); {
	case err == nil:
		cur = &info
	case !errors.Is(err, winsvc.ErrNotInstalled):
		return err
	}
	changes, askPassword, err := planInstall(cur, c, o.updatePassword)
	if err != nil {
		return err
	}
	// With --json, stdout carries only the result; prompts and progress go to stderr.
	msgs := cmd.OutOrStdout()
	if o.json {
		msgs = cmd.ErrOrStderr()
	}
	progress := func(m string) { _, _ = fmt.Fprintln(msgs, m) }
	if askPassword {
		if c.Password, err = winsvc.ReadPassword(msgs, cmd.InOrStdin(), fmt.Sprintf("Password for %s: ", c.Account)); err != nil {
			return err
		}
	}
	if err := winsvc.Install(c); err != nil {
		return err
	}
	res := installResult{Name: c.Name, Project: c.Args[len(c.Args)-1], Created: cur == nil, Changes: changes, State: "stopped"}
	if res.Changes == nil {
		res.Changes = []string{}
	}
	res.Changed = res.Created || len(changes) > 0
	if cur != nil {
		res.State = cur.State
		if needsRestart(changes) && cur.State == "running" && !o.noRestart {
			if err := restartService(c.Name, progress); err != nil {
				return err
			}
			res.Restarted = true
		}
	}
	if o.json {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	printInstall(cmd.OutOrStdout(), o, c, res)
	return nil
}

// needsRestart reports whether a running service must restart to use the changes:
// not for the display name, the description and the start type, which Windows reads
// from its settings.
func needsRestart(changes []string) bool {
	return slices.ContainsFunc(changes, func(c string) bool {
		return c == "program" || c == "options" || c == "account" || c == "password"
	})
}

// restartService stops and starts a running service, so that it uses its new settings.
func restartService(name string, progress func(string)) error {
	if err := winsvc.Stop(name, winsvc.StopWait, progress); err != nil {
		return err
	}
	if err := winsvc.Start(name); err != nil {
		return fmt.Errorf("the service was changed and stopped, but did not start again: %w", err)
	}
	return nil
}

// printInstall writes the result of "runnel service install" for people.
func printInstall(w io.Writer, o installOptions, c winsvc.Config, res installResult) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
	switch {
	case res.Created:
		p("Installed service %s for the project %s\n", o.name, res.Project)
	case !res.Changed:
		p("Service %s for the project %s is up to date, nothing changed\n", o.name, res.Project)
	default:
		p("Changed service %s for the project %s: %s\n", o.name, res.Project, strings.Join(res.Changes, ", "))
	}
	p("  account %s, start %s, http://127.0.0.1:%d, stop timeout %s\n", c.Account, o.start, o.port, o.stopTimeout)
	if o.environment != "" {
		p("  environment %s: triggers of other environments are inactive\n", o.environment)
	}
	if o.editor {
		p("  editor on (--editor): anyone on this computer can change and start workflows as %s\n", c.Account)
	} else {
		p("  editor off: health and metrics only; edit with runnel serve --no-triggers --port %d\n", editPort(o.port))
	}
	p("  log %s (%s, level %s)\n", serviceLogFile(o.name, o.log.file), o.log.format, o.log.level)
	p("  run history in %s\n", c.HistoryDir)
	p("  local secrets in %s (runnel secret set --service)\n", c.SecretsDir)
	switch {
	case res.Restarted:
		p("Restarted the service; it runs with the new settings\n")
	case needsRestart(res.Changes) && res.State == "running":
		p("The service still runs with the old settings (--no-restart); restart it with: runnel service stop%s, then start\n", nameOpt(o.name))
	case res.State != "running":
		p("Start it with: runnel service start%s\n", nameOpt(o.name))
	}
}

// serviceStatus is what "runnel service status --json" prints (S85).
type serviceStatus struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"`
	Start       string `json:"start"`
	Account     string `json:"account"`
	Command     string `json:"command"`
	Program     string `json:"program,omitempty"`
	// Project and Options come from the command line of a Runnel service: the project
	// folder and the options of "runnel service run" that are set, e.g. "port": "7400".
	Project string            `json:"project,omitempty"`
	Options map[string]string `json:"options,omitempty"`
	Log     string            `json:"log"`
}

// statusOf describes an installed service; logDir is the folder of its log file
// unless --log-file is set.
func statusOf(info winsvc.Info, logDir string) serviceStatus {
	st := serviceStatus{Name: info.Name, DisplayName: info.DisplayName, Description: info.Description, State: info.State,
		Start: info.Start, Account: info.Account, Command: info.Command, Program: info.Exe, Log: filepath.Join(logDir, info.Name+".log")}
	if !info.IsRunnel() {
		return st
	}
	// The project folder is the last argument (serviceConfig); options of a newer
	// runnel.exe are skipped.
	args := info.Args[2:]
	if n := len(args); n > 0 && !strings.HasPrefix(args[n-1], "-") {
		st.Project, args = args[n-1], args[:n-1]
	}
	flags := newServiceRunCommand().Flags()
	flags.ParseErrorsAllowlist.UnknownFlags = true
	_ = flags.Parse(args)
	st.Options = map[string]string{}
	flags.Visit(func(f *pflag.Flag) { st.Options[f.Name] = f.Value.String() })
	if file := st.Options["log-file"]; file != "" {
		st.Log = file
	}
	return st
}
