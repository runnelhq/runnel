package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/update"
)

type stubReleases struct {
	list []update.Release
	err  error
}

func (s stubReleases) Releases(context.Context) ([]update.Release, error) { return s.list, s.err }

// runUpdate runs "runnel update" of a build of version installed against the given versions.
func runUpdate(t *testing.T, installed string, source releaseLister, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := updateCommand(installed, source)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	if err == nil {
		return 0, out.String(), errOut.String()
	}
	if exit, ok := errors.AsType[errExitCode](err); ok {
		return int(exit), out.String(), errOut.String()
	}
	if exit, ok := errors.AsType[exitError](err); ok {
		return exit.code, out.String(), err.Error()
	}
	return -1, out.String(), err.Error()
}

func releases(t *testing.T, tags ...string) stubReleases {
	t.Helper()
	var s stubReleases
	for _, tag := range tags {
		r, ok := update.NewRelease(tag, false)
		if !ok {
			t.Fatalf("invalid version %s", tag)
		}
		s.list = append(s.list, r)
	}
	return s
}

func TestUpdateCheck(t *testing.T) {
	published := releases(t, "v1.4.0-rc.1", "v1.3.0", "v1.2.0")
	const page = "https://github.com/runnelhq/runnel/releases/tag/"
	for _, tc := range []struct {
		name, installed string
		source          releaseLister
		args            []string
		code            int
		out, err        string
	}{
		{"newer", "v1.2.0", published, nil, 4,
			"Installed: v1.2.0\nLatest:    v1.3.0\nA newer version is available: " + page + "v1.3.0\n", ""},
		{"newer pre-release", "v1.3.0", published, []string{"--prerelease"}, 4,
			"Installed: v1.3.0\nLatest:    v1.4.0-rc.1 (pre-release)\nA newer version is available: " + page + "v1.4.0-rc.1\n", ""},
		{"up to date", "v1.3.0", published, nil, 0, "Installed: v1.3.0\nLatest:    v1.3.0\nRunnel is up to date.\n", ""},
		{"installed is newer", "v1.4.0-rc.1", published, nil, 0,
			"Installed: v1.4.0-rc.1\nLatest:    v1.3.0\nThe installed version is newer.\n", ""},
		{"no stable version", "v2.0.0-alpha.1", releases(t, "v2.0.0-alpha.2", "v1.3.0"), nil, 0,
			"Installed: v2.0.0-alpha.1\nLatest:    none\nNo stable version 2.x has been published yet; --prerelease includes pre-releases.\n", ""},
		{"nothing published", "v3.0.0", published, []string{"--prerelease"}, 0,
			"Installed: v3.0.0\nLatest:    none\nNo version 3.x has been published yet.\n", ""},
		{"json", "v1.2.0", published, []string{"--json"}, 4,
			"{\n  \"installed\": \"v1.2.0\",\n  \"latest\": \"v1.3.0\",\n  \"updateAvailable\": true,\n  \"prerelease\": false,\n  \"url\": \"" + page + "v1.3.0\"\n}\n", ""},
		{"not reachable", "v1.2.0", stubReleases{err: errors.New("no route")}, nil, 2, "", "cannot read the published versions: no route"},
		{"development build", "dev", published, nil, 2, "", "this build (dev) is not a released version"},
		{"build between releases", "v1.2.0-5-g0fce864", published, nil, 2, "", "is not a released version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, err := runUpdate(t, tc.installed, tc.source, append([]string{"--check"}, tc.args...)...)
			if code != tc.code || out != tc.out || !strings.Contains(err, tc.err) {
				t.Errorf("exit code %d, want %d\n%s\nwant\n%s\nerror %q, want %q", code, tc.code, out, tc.out, err, tc.err)
			}
		})
	}
}

// Installing comes with the next steps; until then the command says so.
func TestUpdateWithoutCheck(t *testing.T) {
	for _, args := range [][]string{{"update"}, {"update", "--prerelease"}} {
		if code, _, errOut := run(t, args...); code != exitUsage || !strings.Contains(errOut, "not supported yet; use --check") {
			t.Errorf("runnel %v: exit code %d, %s", args, code, errOut)
		}
	}
}
