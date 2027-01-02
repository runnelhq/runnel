package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/version"
)

// Exit codes of "runnel update" (ADR 0038, section 1) besides 0 and exitUsage, which also
// stands for "not checked".
const updateExitAvailable = 4

// releaseLister reads the published versions (update.Source).
type releaseLister interface {
	Releases(ctx context.Context) ([]update.Release, error)
}

// updateCheck is the JSON of "runnel update --check".
type updateCheck struct {
	Installed       string `json:"installed"`
	Latest          string `json:"latest,omitempty"` // missing if there is no such version
	UpdateAvailable bool   `json:"updateAvailable"`
	Prerelease      bool   `json:"prerelease"` // latest is a pre-release
	URL             string `json:"url,omitempty"`
}

func newUpdateCommand() *cobra.Command {
	return updateCommand(version.Version, update.GitHub(version.Version))
}

func updateCommand(installed string, source releaseLister) *cobra.Command {
	var check, prerelease, asJSON bool
	cmd := &cobra.Command{
		Use:   "update --check",
		Short: "Look for a newer version of Runnel",
		Long: "Asks GitHub for the published versions of Runnel and names the installed and the newest one.\n" +
			"Nothing is downloaded or changed. Only stable versions of the same major version count,\n" +
			"with --prerelease also pre-releases (-alpha, -beta, -rc).\n\n" +
			"Installing the newer version is not supported yet; the README describes the steps.\n\n" +
			"Exit code: 0 up to date, 4 a newer version is available, 2 not checked (GitHub not reachable,\n" +
			"a build without a release version, invalid command line).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !check {
				return usageError{errors.New("installing an update is not supported yet; use --check to look for a newer version")}
			}
			res, err := checkUpdate(cmd.Context(), installed, source, prerelease)
			if err != nil {
				return notChecked(err)
			}
			if asJSON {
				err = writeJSON(cmd.OutOrStdout(), res)
			} else {
				err = printUpdateCheck(cmd.OutOrStdout(), res, prerelease)
			}
			if err != nil {
				return notChecked(err)
			}
			if res.UpdateAvailable {
				return errExitCode(updateExitAvailable)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only look for a newer version, change nothing")
	cmd.Flags().BoolVar(&prerelease, "prerelease", false, "include pre-releases (-alpha, -beta, -rc)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the result as JSON")
	return cmd
}

func checkUpdate(ctx context.Context, installed string, source releaseLister, prerelease bool) (updateCheck, error) {
	running, ok := version.ParseRelease(installed)
	if !ok {
		return updateCheck{}, fmt.Errorf("this build (%s) is not a released version, so there is nothing to compare", installed)
	}
	list, err := source.Releases(ctx)
	if err != nil {
		return updateCheck{}, fmt.Errorf("cannot read the published versions: %w", err)
	}
	res := updateCheck{Installed: installed}
	if latest := update.Latest(list, running, prerelease); latest != nil {
		res.Latest, res.Prerelease, res.URL = latest.Version, latest.Prerelease, latest.Page()
		res.UpdateAvailable = latest.NewerThan(running)
	}
	return res, nil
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
