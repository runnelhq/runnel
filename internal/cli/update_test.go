package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/update/updatetest"
	"github.com/runnelhq/runnel/internal/winsvc"
)

type stubReleases struct {
	list []update.Release
	err  error
}

func (s stubReleases) Releases(context.Context) ([]update.Release, error) { return s.list, s.err }

func (s stubReleases) Download(context.Context, update.Release) (*update.Archive, error) {
	return nil, errors.New("nothing to download")
}

// runUpdate runs "runnel update" with in as input.
func runUpdate(t *testing.T, u updater, in string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := updateCommand(u)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetIn(strings.NewReader(in))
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
	code = 1
	if exit, ok := errors.AsType[exitError](err); ok {
		code = exit.code
	}
	return code, out.String(), errOut.String() + err.Error()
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
		source          releaseSource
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
			code, out, err := runUpdate(t, updater{installed: tc.installed, source: tc.source}, "", append([]string{"--check"}, tc.args...)...)
			if code != tc.code || out != tc.out || !strings.Contains(err, tc.err) {
				t.Errorf("exit code %d, want %d\n%s\nwant\n%s\nerror %q, want %q", code, tc.code, out, tc.out, err, tc.err)
			}
		})
	}
}

// publishedFiles is a source whose downloads are files in a folder.
type publishedFiles struct {
	stubReleases
	dir string
}

func (p publishedFiles) Download(_ context.Context, r update.Release) (*update.Archive, error) {
	return update.Open(filepath.Join(p.dir, updatetest.ArchiveName(r.Version)))
}

// withProgram returns a folder with the program of v1.2.0 and a source with other versions, whose
// programs hold their version as text.
func withProgram(t *testing.T) (u updater, program, published string) {
	t.Helper()
	published = t.TempDir()
	tags := []string{"v2.0.0", "v1.4.0-rc.1", "v1.3.0", "v1.2.0", "v1.1.0"}
	for _, tag := range tags {
		updatetest.WriteArchive(t, published, tag, []byte(tag))
	}
	program = filepath.Join(t.TempDir(), "runnel")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if err := os.WriteFile(program, []byte("v1.2.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	return updater{
		installed: "v1.2.0", source: publishedFiles{releases(t, tags...), published},
		program:  func() (string, error) { return program, nil },
		services: &fakeServices{listErr: winsvc.ErrNotSupported},
		formatsOf: func(context.Context, string) (update.Formats, error) {
			return update.Formats{History: history.Format(), State: state.Format}, nil
		},
		check: func(context.Context, string, string, string) (update.ProjectCheck, error) {
			return update.ProjectCheck{}, nil
		},
		diskFree:  func(string) (uint64, uint64, error) { return 1 << 40, 1 << 40, nil },
		startWait: 100 * time.Millisecond,
		console:   func(io.Reader) bool { return true },
		versionOf: func(_ context.Context, program string) (string, error) {
			data, err := os.ReadFile(program)
			return string(data), err
		},
	}, program, published
}

// checkPrograms compares the installed and the kept program ("" for none) and that nothing
// else is left in the folder.
func checkPrograms(t *testing.T, program, want, kept string) {
	t.Helper()
	got, _ := os.ReadFile(program)
	gotKept, _ := os.ReadFile(update.Kept(program))
	if string(got) != want || string(gotKept) != kept {
		t.Errorf("installed %q, kept %q; want %q and %q", got, gotKept, want, kept)
	}
	files, err := os.ReadDir(filepath.Dir(program))
	n := 1
	if kept != "" {
		n = 2
	}
	if err != nil || len(files) != n {
		t.Errorf("files next to the program: %v, %v", files, err)
	}
}

func TestUpdate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		want    string
		outputs []string
	}{
		{"newest", nil, "v1.3.0", []string{"Installed: v1.2.0", "New:       v1.3.0", "has not been checked", "gh attestation verify runnel_1.3.0_",
			"Update to v1.3.0? [y/N]", "Updated Runnel from v1.2.0 to v1.3.0", "keeps the old version"}},
		{"pre-release", []string{"--prerelease"}, "v1.4.0-rc.1", []string{"v1.4.0-rc.1 is a pre-release"}},
		{"version", []string{"--version", "2.0.0"}, "v2.0.0", nil},
		{"older version", []string{"--version", "v1.1.0"}, "v1.1.0", []string{"v1.1.0 is older than the installed version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, program, _ := withProgram(t)
			code, out, errOut := runUpdate(t, u, "y\n", tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("exit code %d\n%s\n%s", code, out, errOut)
			}
			for _, want := range tc.outputs {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			checkPrograms(t, program, tc.want, "v1.2.0")
		})
	}
}

func TestUpdateFromFileAndBack(t *testing.T) {
	u, program, published := withProgram(t)
	code, out, errOut := runUpdate(t, u, "yes\n", "--json", "--from", filepath.Join(published, updatetest.ArchiveName("v1.3.0")))
	var res updateResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 0 {
		t.Fatalf("exit code %d, %v\n%s\n%s", code, err, out, errOut)
	}
	if want := (updateResult{Updated: true, Previous: "v1.2.0", Installed: "v1.3.0", Program: program, Kept: update.Kept(program)}); !reflect.DeepEqual(res, want) {
		t.Errorf("result %+v, want %+v", res, want)
	}
	checkPrograms(t, program, "v1.3.0", "v1.2.0")

	u.installed = "v1.3.0"
	if code, out, errOut := runUpdate(t, u, "y\n", "--rollback"); code != 0 || !strings.Contains(out, "Returned from v1.3.0 to v1.2.0") {
		t.Errorf("rollback: exit code %d\n%s\n%s", code, out, errOut)
	}
	checkPrograms(t, program, "v1.2.0", "v1.3.0")
}

// The kept program returns to itself, also if the installed one does not start.
func TestRollbackFromKept(t *testing.T) {
	u, program, _ := withProgram(t)
	code, out, errOut := runUpdate(t, u, "y\n", "--version", "1.1.0")
	if want := filepath.Base(update.Kept(program)) + " update --rollback"; code != 0 || !strings.Contains(out, want) {
		t.Fatalf("exit code %d, want the way back with %q\n%s\n%s", code, want, out, errOut)
	}
	versionOf := u.versionOf
	u.program = func() (string, error) { return update.Kept(program), nil }
	u.versionOf = func(ctx context.Context, path string) (string, error) {
		if path == program {
			return "", errors.New("does not start")
		}
		return versionOf(ctx, path)
	}
	if code, out, errOut := runUpdate(t, u, "y\n", "--rollback"); code != 0 || !strings.Contains(out, "Returned from unknown version to v1.2.0") {
		t.Errorf("exit code %d\n%s\n%s", code, out, errOut)
	}
	checkPrograms(t, program, "v1.2.0", "v1.1.0")
}

func TestUpdateNothingToDo(t *testing.T) {
	u, program, published := withProgram(t)
	u.installed = "v1.3.0"
	for _, args := range [][]string{nil, {"--version", "1.3.0"}, {"--from", filepath.Join(published, updatetest.ArchiveName("v1.3.0"))}} {
		code, out, errOut := runUpdate(t, u, "", args...)
		nothing := strings.Contains(out, "up to date") || strings.Contains(out, "already installed")
		if code != 0 || strings.Contains(out, "[y/N]") || !nothing {
			t.Errorf("%v: exit code %d\n%s\n%s", args, code, out, errOut)
		}
	}
	if code, out, _ := runUpdate(t, u, "", "--json"); code != 0 || !strings.Contains(out, `"updated": false`) {
		t.Errorf("--json: exit code %d\n%s", code, out)
	}
	checkPrograms(t, program, "v1.2.0", "")
}

// Every refusal leaves the program as it was.
func TestUpdateRefused(t *testing.T) {
	archive := updatetest.ArchiveName("v1.3.0")
	for _, tc := range []struct {
		name, in string
		args     []string
		change   func(t *testing.T, u *updater, program, published string)
		code     int
		want     string
	}{
		{"answered with no", "n\n", nil, nil, 2, "Nothing was changed."},
		{"no answer", "", nil, nil, 2, "Nothing was changed."},
		{"no console", "y\n", nil, func(_ *testing.T, u *updater, _, _ string) {
			u.console = func(io.Reader) bool { return false }
		}, 2, "needs a console"},
		{"service without administrator rights", "y\n", nil, func(_ *testing.T, u *updater, program, _ string) {
			u.services = &fakeServices{list: []winsvc.Info{{Name: "flows", Exe: program}}, rightsErr: errors.New("access denied")}
		}, 2, "the Windows service flows runs"},
		{"services not readable", "y\n", nil, func(_ *testing.T, u *updater, _, _ string) {
			u.services = &fakeServices{listErr: errors.New("no access")}
		}, 2, "no access"},
		{"run from the kept program", "y\n", nil, func(_ *testing.T, u *updater, program, _ string) {
			u.program = func() (string, error) { return update.Kept(program), nil }
		}, 2, "only takes --rollback"},
		{"development build", "y\n", nil, func(_ *testing.T, u *updater, _, _ string) { u.installed = "dev" }, 2, "not a released version"},
		{"not reachable", "y\n", nil, func(_ *testing.T, u *updater, _, _ string) { u.source = stubReleases{err: errors.New("no route")} }, 2, "no route"},
		{"invalid version", "y\n", []string{"--version", "latest"}, nil, 2, "invalid --version"},
		{"no archive", "y\n", []string{"--from", "runnel.zip"}, nil, 2, "not an archive of Runnel for this computer"},
		{"no previous program", "y\n", []string{"--rollback"}, nil, 2, "no previous program"},
		{"changed archive", "y\n", nil, func(t *testing.T, _ *updater, _, published string) {
			path := filepath.Join(published, archive)
			data, err := os.ReadFile(path)
			if err == nil {
				err = os.WriteFile(path, append(data, 'x'), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}, 3, "checksum of " + archive + " does not match"},
		{"no line in SHA256SUMS", "y\n", nil, func(t *testing.T, _ *updater, _, published string) {
			if err := os.WriteFile(filepath.Join(published, "SHA256SUMS"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, 3, "no line for " + archive},
		{"another version in the archive", "y\n", nil, func(t *testing.T, _ *updater, _, published string) {
			updatetest.WriteArchive(t, published, "v1.3.0", []byte("v1.1.0"))
		}, 3, `names version "v1.1.0", expected v1.3.0`},
		{"new program does not start", "y\n", nil, func(_ *testing.T, u *updater, _, _ string) {
			u.versionOf = func(context.Context, string) (string, error) { return "", errors.New("does not start") }
		}, 1, "v1.2.0 is unchanged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, program, published := withProgram(t)
			if tc.change != nil {
				tc.change(t, &u, program, published)
			}
			code, out, errOut := runUpdate(t, u, tc.in, tc.args...)
			if code != tc.code || !strings.Contains(out+errOut, tc.want) {
				t.Errorf("exit code %d, want %d and %q\n%s\n%s", code, tc.code, tc.want, out, errOut)
			}
			checkPrograms(t, program, "v1.2.0", "")
		})
	}
}

// The command line of the real command; nothing reaches the network.
func TestUpdateUsage(t *testing.T) {
	for _, args := range [][]string{{"--check", "--rollback"}, {"--prerelease", "--version", "1.3.0"}, {"--version", "1.3.0", "--from", "x.zip"},
		{"--version", ""}, {"extra"}, {}} {
		if code, _, errOut := run(t, append([]string{"update"}, args...)...); code != exitUsage || errOut == "" {
			t.Errorf("runnel update %v: exit code %d, %s", args, code, errOut)
		}
	}
}
