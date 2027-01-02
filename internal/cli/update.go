package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/sysinfo"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/version"
)

// Exit codes of "runnel update" (ADR 0038, section 1) besides 0, 1 (the update failed) and
// exitUsage, which also stands for "not checked" and "not started".
const (
	updateExitRejected  = 3
	updateExitAvailable = 4
)

// unknownVersion stands for an installed program that does not name its version.
const unknownVersion = "unknown version"

// releaseSource reads the published versions and their archives (update.Source).
type releaseSource interface {
	Releases(ctx context.Context) ([]update.Release, error)
	Download(ctx context.Context, r update.Release) (*update.Archive, error)
}

// updater is what "runnel update" works with; tests replace parts of it.
type updater struct {
	installed string // version of this program
	source    releaseSource
	program   func() (string, error)
	services  serviceControl
	console   func(io.Reader) bool
	versionOf func(ctx context.Context, program string) (string, error)
	formatsOf func(ctx context.Context, program string) (update.Formats, error)
	check     func(ctx context.Context, program, dir, environment string) (update.ProjectCheck, error)
	diskFree  func(dir string) (free, total uint64, err error)
	startWait time.Duration // how long a service may take until it answers
}

type updateOptions struct {
	check, prerelease, rollback, json bool
	version, from                     string
}

// updateCheck is the JSON of "runnel update --check".
type updateCheck struct {
	Installed       string `json:"installed"`
	Latest          string `json:"latest,omitempty"` // missing if there is no such version
	UpdateAvailable bool   `json:"updateAvailable"`
	Prerelease      bool   `json:"prerelease"` // latest is a pre-release
	URL             string `json:"url,omitempty"`
}

// updateResult is the JSON of "runnel update" and "runnel update --rollback".
type updateResult struct {
	Updated   bool   `json:"updated"`
	Previous  string `json:"previous"`  // the version before
	Installed string `json:"installed"` // the version now
	Program   string `json:"program"`
	Kept      string `json:"kept,omitempty"` // the program before, for --rollback
	// Restarted are the Windows services that run the other version now.
	Restarted []string `json:"restarted,omitempty"`
}

func newUpdateCommand() *cobra.Command {
	return updateCommand(updater{installed: version.Version, source: update.GitHub(version.Version), program: ownProgram,
		services: windowsServices{}, console: isTerminal, versionOf: update.ProgramVersion, formatsOf: update.ProgramFormats,
		check: update.CheckProject, diskFree: sysinfo.Disk, startWait: serviceStartWait})
}

func updateCommand(u updater) *cobra.Command {
	var o updateOptions
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update Runnel to a newer version",
		Long: "Downloads the newest version of Runnel from GitHub, checks it against SHA256SUMS of the release, asks\n" +
			"and replaces this program. The previous one stays next to it (runnel-old.exe) for --rollback.\n" +
			"Only stable versions of the same major version count, with --prerelease also pre-releases\n" +
			"(-alpha, -beta, -rc); --version takes exactly the given one.\n\n" +
			"Without a console the command stops before it changes anything; --check works without one.\n" +
			"Windows services that run this program are stopped and started again; that needs a console\n" +
			"started as administrator. Before, the new version checks their projects. If a service does not\n" +
			"run with the new version, the previous one comes back.\n\n" +
			"Exit code: 0 updated or up to date, 1 the update failed, 2 not started (GitHub not reachable, no\n" +
			"permission, no console, answered with no, invalid command line), 3 the archive was rejected and\n" +
			"nothing was changed, 4 only with --check: a newer version is available.",
		Example: "  runnel update --check\n" +
			"  runnel update\n" +
			"  runnel update --version 1.3.0\n" +
			"  runnel update --from D:\\downloads\\runnel_1.3.0_windows_amd64.zip\n" +
			"  runnel update --rollback",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			for _, name := range []string{"version", "from"} {
				if f := cmd.Flags().Lookup(name); f.Changed && f.Value.String() == "" {
					return usageError{fmt.Errorf("--%s needs a value", name)}
				}
			}
			if o.check {
				return u.runCheck(cmd, o)
			}
			return u.runUpdate(cmd, o)
		},
	}
	cmd.Flags().BoolVar(&o.check, "check", false, "only look for a newer version, change nothing")
	cmd.Flags().BoolVar(&o.prerelease, "prerelease", false, "include pre-releases (-alpha, -beta, -rc)")
	cmd.Flags().StringVar(&o.version, "version", "", "take this version, e.g. 1.3.0; also an older one or another major version")
	cmd.Flags().StringVar(&o.from, "from", "", "take an archive of a release from this file; SHA256SUMS of the release is next to it")
	cmd.Flags().BoolVar(&o.rollback, "rollback", false, "return to the program before the last update (also as \"runnel-old update --rollback\")")
	cmd.Flags().BoolVar(&o.json, "json", false, "print the result as JSON (questions and messages go to stderr)")
	for _, pair := range [][2]string{{"check", "version"}, {"check", "from"}, {"check", "rollback"}, {"prerelease", "version"},
		{"prerelease", "from"}, {"prerelease", "rollback"}, {"version", "from"}, {"version", "rollback"}, {"from", "rollback"}} {
		cmd.MarkFlagsMutuallyExclusive(pair[0], pair[1])
	}
	return cmd
}

// ownProgram returns the file of this program, without links.
func ownProgram() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// running returns the version of this program for a comparison.
func (u updater) running() (version.Number, error) {
	v, ok := version.ParseRelease(u.installed)
	if !ok {
		return v, fmt.Errorf("this build (%s) is not a released version, so there is nothing to compare", u.installed)
	}
	return v, nil
}

func (u updater) latest(ctx context.Context, running version.Number, prerelease bool) (*update.Release, error) {
	list, err := u.source.Releases(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read the published versions: %w", err)
	}
	return update.Latest(list, running, prerelease), nil
}

func (u updater) runCheck(cmd *cobra.Command, o updateOptions) error {
	running, err := u.running()
	if err != nil {
		return notChecked(err)
	}
	latest, err := u.latest(cmd.Context(), running, o.prerelease)
	if err != nil {
		return notChecked(err)
	}
	res := updateCheck{Installed: u.installed}
	if latest != nil {
		res.Latest, res.Prerelease, res.URL = latest.Version, latest.Prerelease, latest.Page()
		res.UpdateAvailable = latest.NewerThan(running)
	}
	if o.json {
		err = writeJSON(cmd.OutOrStdout(), res)
	} else {
		err = printUpdateCheck(cmd.OutOrStdout(), res, o.prerelease)
	}
	if err != nil {
		return notChecked(err)
	}
	if res.UpdateAvailable {
		return errExitCode(updateExitAvailable)
	}
	return nil
}

func printUpdateCheck(w io.Writer, res updateCheck, prerelease bool) error {
	latest, hint := res.Latest, "Runnel is up to date."
	if res.Prerelease {
		latest += " (pre-release)"
	}
	switch {
	case res.Latest == "":
		latest = "none"
		hint = noVersionHint(res.Installed, prerelease)
	case res.UpdateAvailable:
		hint = "A newer version is available: " + res.URL
	case res.Latest != res.Installed:
		hint = "The installed version is newer."
	}
	_, err := fmt.Fprintf(w, "Installed: %s\nLatest:    %s\n%s\n", res.Installed, latest, hint)
	return err
}

// noVersionHint explains that there is no published version with the major version of installed.
func noVersionHint(installed string, prerelease bool) string {
	running, _ := version.ParseRelease(installed)
	if prerelease {
		return fmt.Sprintf("No version %d.x has been published yet.", running.Major())
	}
	return fmt.Sprintf("No stable version %d.x has been published yet; --prerelease includes pre-releases.", running.Major())
}

// runUpdate installs another version or, with --rollback, the previous one.
func (u updater) runUpdate(cmd *cobra.Command, o updateOptions) error {
	out := cmd.OutOrStdout()
	if o.json {
		out = cmd.ErrOrStderr() // stdout is for the JSON
	}
	p := &printer{w: out}
	program, services, err := u.ready(cmd.Context(), cmd.InOrStdin(), o.rollback)
	if err != nil {
		return notChecked(err)
	}
	var res updateResult
	if o.rollback {
		res, err = u.goBack(cmd, p, program, services)
	} else {
		res, err = u.install(cmd, p, program, services, o)
	}
	if err != nil {
		if _, ok := errors.AsType[update.RejectedError](err); ok {
			return exitError{updateExitRejected, fmt.Errorf("%w; nothing was changed", err)}
		}
		return err
	}
	if o.json {
		return writeJSON(cmd.OutOrStdout(), res)
	}
	return nil // also if the last message could not be written: the update is done
}

// ready checks what must be given before anything is downloaded and returns the program to
// replace and the services that run it. The kept program can only return to itself: a way back if the installed one does
// not start or has no "runnel update".
func (u *updater) ready(ctx context.Context, in io.Reader, rollback bool) (string, []service, error) {
	program, err := u.program()
	if err != nil {
		return "", nil, fmt.Errorf("cannot find the file of this program: %w", err)
	}
	if current, ok := update.Installed(program); ok {
		if !rollback {
			return "", nil, fmt.Errorf("%s is the program before an update and only takes --rollback; run the installed one instead", program)
		}
		program = current
		if u.installed, err = u.versionOf(ctx, program); err != nil {
			u.installed = unknownVersion
		}
	}
	if !u.console(in) {
		return "", nil, errors.New("an update needs a console to ask before it changes the program; without one, only --check works")
	}
	services, err := u.servicesOf(program)
	if err != nil {
		return "", nil, fmt.Errorf("cannot find out whether a Windows service runs %s: %w", program, err)
	}
	if len(services) > 0 {
		if err := u.services.CheckRights(); err != nil {
			return "", nil, fmt.Errorf("the Windows service %s runs %s: %w", strings.Join(namesOf(services), ", "), program, err)
		}
	}
	err = update.CheckFolder(program)
	if err == nil && !rollback {
		err = update.CheckKept(program)
	}
	if errors.Is(err, os.ErrPermission) {
		err = fmt.Errorf("%w (run the console as administrator)", err)
	}
	return program, services, err
}

// choose returns the archive to install, or nil if there is nothing to do.
func (u updater) choose(ctx context.Context, p *printer, o updateOptions) (*update.Archive, error) {
	running, err := u.running()
	if err != nil {
		return nil, err
	}
	if o.from != "" {
		return update.Open(o.from)
	}
	var r *update.Release
	if o.version != "" {
		given, ok := update.NewRelease("v"+strings.TrimPrefix(o.version, "v"), false)
		if !ok {
			return nil, usageError{fmt.Errorf("invalid --version %q (expected e.g. 1.3.0)", o.version)}
		}
		r = &given
	} else {
		if r, err = u.latest(ctx, running, o.prerelease); err != nil {
			return nil, err
		}
		if r == nil {
			p.printf("%s\n", noVersionHint(u.installed, o.prerelease))
			return nil, nil
		}
		if !r.NewerThan(running) {
			p.printf("Runnel is up to date: installed is %s, the newest version is %s.\n", u.installed, r.Version)
			return nil, nil
		}
	}
	if r.Version == u.installed {
		return nil, nil
	}
	p.printf("Downloading Runnel %s ...\n", r.Version)
	return u.source.Download(ctx, *r)
}

func (u updater) install(cmd *cobra.Command, p *printer, program string, services []service, o updateOptions) (updateResult, error) {
	ctx := cmd.Context()
	res := updateResult{Previous: u.installed, Installed: u.installed, Program: program}
	archive, err := u.choose(ctx, p, o)
	if err != nil {
		if _, ok := errors.AsType[update.RejectedError](err); ok {
			return res, err
		}
		return res, notChecked(err)
	}
	if archive == nil || archive.Version == u.installed {
		if o.version != "" || o.from != "" {
			p.printf("Runnel %s is already installed.\n", u.installed)
		}
		return res, nil
	}
	u.describe(p, archive, program)
	u.describeServices(ctx, p, services)
	if err := confirm(ctx, p, cmd.InOrStdin(), fmt.Sprintf("Update to %s?", archive.Version)); err != nil {
		return res, err
	}
	staged, err := archive.Stage(program)
	if err != nil {
		return res, fmt.Errorf("the update failed, %s is unchanged: %w", u.installed, err)
	}
	defer staged.Discard()
	got, err := u.versionOf(ctx, staged.Path())
	if err != nil {
		return res, fmt.Errorf("the update failed, %s is unchanged: the new program: %w", u.installed, err)
	}
	if got != archive.Version {
		return res, update.Rejected("the program in %s names version %q, expected %s", archive.Name, got, archive.Version)
	}
	data, err := u.checkServices(ctx, p, program, staged.Path(), archive.Version, services)
	if err != nil {
		return res, fmt.Errorf("the update failed, %s is unchanged: %w", u.installed, err)
	}
	res.Restarted, err = u.exchange(ctx, p, services, exchange{to: archive.Version, do: staged.Install, undo: func() error { return update.Undo(program) }, files: data.files})
	if err != nil {
		return res, fmt.Errorf("the update failed: %w", err)
	}
	res.Updated, res.Installed, res.Kept = true, archive.Version, update.Kept(program)
	back := "runnel"
	if running, err := u.running(); err == nil && archive.OlderThan(running) {
		back = filepath.Base(res.Kept) // the older version may not have "runnel update"
	}
	p.printf("Updated Runnel from %s to %s. The previous program is %s; ", res.Previous, res.Installed, res.Kept)
	if data.changed {
		p.printf("--rollback does not return to it,\nbecause it cannot read the run history or state that %s writes.\n", res.Installed)
	} else {
		p.printf("\"%s update --rollback\" returns to it.\n", back)
	}
	p.printf("A \"runnel serve\" or \"runnel run\" that is still running keeps the old version until it ends.\n")
	return res, nil
}

// describe says what the update does, before the question.
func (u updater) describe(p *printer, a *update.Archive, program string) {
	p.printf("\nInstalled: %s\nNew:       %s\nFrom:      %s\nReplaces:  %s (kept as %s)\n\n",
		u.installed, a.Version, a.From, program, filepath.Base(update.Kept(program)))
	if a.Prerelease {
		p.printf("%s is a pre-release; the promises about stability do not apply to it.\n", a.Version)
	}
	if running, err := u.running(); err == nil && a.OlderThan(running) {
		p.printf("%s is older than the installed version and may not read the run history and state written by it.\n", a.Version)
	}
	p.printf("The archive matches %s of the release. Where it comes from has not been checked. To check that, download\n"+
		"the archive, run the GitHub CLI and install the archive with --from:\n  gh attestation verify %s --repo runnelhq/runnel\n", "SHA256SUMS", a.Name)
}

// goBack returns to the program before the last update.
func (u updater) goBack(cmd *cobra.Command, p *printer, program string, services []service) (updateResult, error) {
	ctx, kept := cmd.Context(), update.Kept(program)
	res := updateResult{Previous: u.installed, Installed: u.installed, Program: program}
	if _, err := os.Stat(kept); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("there is no previous program (%s)", kept)
		}
		return res, notChecked(err)
	}
	before, err := u.versionOf(ctx, kept)
	if err != nil {
		return res, notChecked(err)
	}
	p.printf("Installed: %s\nPrevious:  %s\nReplaces:  %s (kept as %s)\n", u.installed, before, program, filepath.Base(kept))
	u.describeServices(ctx, p, services)
	if err := confirm(ctx, p, cmd.InOrStdin(), fmt.Sprintf("Return to %s?", before)); err != nil {
		return res, err
	}
	data, err := u.checkServices(ctx, p, program, kept, before, services)
	if err != nil {
		return res, fmt.Errorf("the rollback failed, %s is unchanged: %w", u.installed, err)
	}
	swap := func() error { return update.Exchange(program) }
	if res.Restarted, err = u.exchange(ctx, p, services, exchange{to: before, do: swap, undo: swap, files: data.files}); err != nil {
		return res, fmt.Errorf("the rollback failed: %w", err)
	}
	res.Updated, res.Installed, res.Kept = true, before, kept
	p.printf("Returned from %s to %s. %s is kept as %s.\n", res.Previous, res.Installed, res.Previous, kept)
	return res, nil
}

// confirm asks a question; every answer but yes ends the command with exit code 2, also
// Ctrl+C.
func confirm(ctx context.Context, p *printer, in io.Reader, question string) error {
	p.printf("%s [y/N] ", question)
	if p.err != nil {
		return notChecked(p.err)
	}
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n')
		answer <- strings.ToLower(strings.TrimSpace(line))
	}()
	select {
	case a := <-answer:
		if a == "y" || a == "yes" {
			return nil
		}
	case <-ctx.Done():
		p.printf("\n")
	}
	p.printf("Nothing was changed.\n")
	return errExitCode(exitUsage)
}
