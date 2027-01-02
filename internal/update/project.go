package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// checkTimeout is how long a program may take to check a project.
const checkTimeout = 5 * time.Minute

// Formats are the versions of the files that a program of Runnel writes outside the
// project; "runnel version --json" names them. A program does not open a file with a
// higher format than its own.
type Formats struct {
	History int `json:"history"` // runs.db
	State   int `json:"state"`   // state.db
}

// firstFormats are those of every version that does not name them (up to 1.2).
var firstFormats = Formats{History: 1, State: 1}

// ProgramFormats starts a program and returns the formats it writes.
func ProgramFormats(ctx context.Context, program string) (Formats, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, program, "version", "--json").Output()
	if err != nil {
		return Formats{}, fmt.Errorf("%s does not start: %w", filepath.Base(program), err)
	}
	return parseFormats(out)
}

func parseFormats(out []byte) (Formats, error) {
	info := struct{ Formats Formats }{firstFormats}
	if err := json.Unmarshal(out, &info); err != nil {
		return Formats{}, fmt.Errorf("the output of version --json: %w", err)
	}
	return info.Formats, nil
}

// ProjectCheck is what a program says about a project ("runnel validate").
type ProjectCheck struct {
	Files   []string // with errors, each once
	Message string   // why it could not check the project, or empty
}

// CheckProject lets a program check the project in dir, for one environment if given.
func CheckProject(ctx context.Context, program, dir, environment string) (ProjectCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	args := []string{"validate"}
	if environment != "" {
		args = append(args, "--environment", environment)
	}
	cmd := exec.CommandContext(ctx, program, append(args, "--", dir)...) //nolint:gosec // the installed program or one that passed its checks, no shell
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		return ProjectCheck{}, fmt.Errorf("%s did not finish checking %s: %w", filepath.Base(program), dir, ctx.Err())
	}
	if err == nil {
		return ProjectCheck{}, nil
	}
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return ProjectCheck{}, fmt.Errorf("%s does not start: %w", filepath.Base(program), err)
	}
	return parseCheck(out.String(), errOut.String(), exit.ExitCode()), nil
}

// problemLine is a line of "runnel validate": file[:line:column]: error|warning: text.
var problemLine = regexp.MustCompile(`^(.+?)(?::\d+:\d+)?: (error|warning): `)

func parseCheck(out, errOut string, code int) ProjectCheck {
	var c ProjectCheck
	for line := range strings.Lines(out) {
		if m := problemLine.FindStringSubmatch(line); m != nil && m[2] == "error" && !slices.Contains(c.Files, m[1]) {
			c.Files = append(c.Files, m[1])
		}
	}
	if code != 1 || len(c.Files) == 0 {
		c.Message = strings.TrimSpace(errOut)
		if c.Message == "" {
			c.Message = fmt.Sprintf("exit code %d", code)
		}
	}
	return c
}

// NewProblems returns what c finds and before, the check of the installed program, does
// not: errors in files that had none, or that the project cannot be checked any more.
func (c ProjectCheck) NewProblems(before ProjectCheck) []string {
	if c.Message != "" {
		if before.Message != "" {
			return nil
		}
		return []string{c.Message}
	}
	if before.Message != "" {
		return nil // nothing to compare with
	}
	var added []string
	for _, f := range c.Files {
		if !slices.Contains(before.Files, f) {
			added = append(added, f)
		}
	}
	return added
}
