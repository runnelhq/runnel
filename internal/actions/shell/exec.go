package shell

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/httpx"
	"github.com/runnelhq/runnel/internal/proc"
)

// outputFields are the outputs of execute for the reference of an action: exitCode of
// what runs, stdout and stderr as described, and value as the JSON read with format: json.
func outputFields(runs, stdout, stderr, value string) []action.OutputField {
	return []action.OutputField{
		{Name: "output.exitCode", Type: "integer", Description: "Exit code of " + runs},
		{Name: "output.stdout", Type: "string", Description: stdout + "; values of env are hidden"},
		{Name: "output.stderr", Type: "string", Description: stderr + "; values of env are hidden"},
		{Name: "output.truncated", Type: "boolean", Description: "true if stdout or stderr was longer than maxOutput"},
		{Name: "output.durationMs", Type: "integer", Description: "Running time in milliseconds"},
		{Name: "output.value", Type: "any", Description: "With format: json, " + value},
	}
}

// limits are the limits of timeout and maxOutput for the reference of an action that
// runs what.
func limits(what string) []string {
	return []string{
		"timeout limits the " + what + " (default 10m).",
		"maxOutput limits stdout and stderr each (default 1MB, at most 1GB); more is dropped.",
	}
}

// execute runs a prepared command for an action of the namespace (ADR 0023): env is added
// to the environment and its values are hidden in the output; the output has exitCode,
// stdout, stderr, truncated, durationMs and, with readJSON, value.
func execute(ctx context.Context, ec *action.ExecContext, name string, cmd proc.Command, env map[string]string, okCodes []int, readJSON bool) (action.Result, error) {
	var secrets []string
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
			secrets = append(secrets, v)
		}
	}
	res, err := proc.Run(ctx, cmd)
	// Values of env (e.g. secrets) never leave in the output.
	res.Stdout, res.Stderr = hide(res.Stdout, secrets), hide(res.Stderr, secrets)
	switch {
	case errors.Is(err, proc.ErrTimeout):
		return action.Result{}, fmt.Errorf("%s took longer than %s and was ended with the processes it started", name, cmd.Timeout)
	case err != nil:
		return action.Result{}, err
	}
	if res.Truncated {
		ec.Log(slog.LevelWarn, fmt.Sprintf("the output of %s was longer than %d bytes; the rest was dropped", name, maxOutput(cmd.MaxOutput)))
	}
	out := map[string]any{"exitCode": int64(res.ExitCode), "stdout": res.Stdout, "stderr": res.Stderr,
		"truncated": res.Truncated, "durationMs": res.Duration.Milliseconds()}
	if !slices.Contains(okCodes, res.ExitCode) {
		return action.Result{Output: out}, fmt.Errorf("%s ended with exit code %d%s", name, res.ExitCode, lastLines(res.Stderr, 5))
	}
	if readJSON {
		v, err := lastJSON(res.Stdout)
		if err != nil {
			return action.Result{Output: out}, fmt.Errorf("the output of %s is not JSON: %w", name, err)
		}
		out["value"] = v
	}
	ec.Log(slog.LevelInfo, fmt.Sprintf("%s ended with exit code %d in %s", name, res.ExitCode, res.Duration.Round(time.Millisecond)))
	return action.Result{Output: out}, nil
}

// decode decodes the configuration of an action of the namespace and checks format:
// with json, stdout is read as JSON into output.value, like file.read with format: json.
func decode(with map[string]any, v any, format *string) error {
	if err := action.DecodeConfig(with, v); err != nil {
		return err
	}
	switch *format {
	case "", "text", "json":
		return nil
	}
	return fmt.Errorf("invalid format %q (expected text or json)", *format)
}

// checkEnvName reports a name that cannot be an environment variable.
func checkEnvName(name string) error {
	if name == "" || strings.ContainsAny(name, "=\x00") {
		return fmt.Errorf("env: invalid name %q", name)
	}
	return nil
}

// lastJSON reads the output as JSON: all of it, or else the last JSON value, which starts
// at a line beginning with { or [ (e.g. ConvertTo-Json after other output). Whole numbers
// keep all digits, as with file.read.
func lastJSON(text string) (any, error) {
	v, err := parseJSON(text)
	if err == nil {
		return v, nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range slices.Backward(lines) {
		if l := strings.TrimSpace(line); strings.HasPrefix(l, "{") || strings.HasPrefix(l, "[") {
			if v, err := parseJSON(strings.Join(lines[i:], "\n")); err == nil {
				return v, nil
			}
		}
	}
	return nil, err
}

func parseJSON(text string) (any, error) {
	if !json.Valid([]byte(text)) {
		var v any
		return nil, json.Unmarshal([]byte(text), &v) // says where and why
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return httpx.Numbers(v), nil
}

// outputLimit reads maxOutput, a size like 1MB (ADR 0025); empty is the default.
func outputLimit(text string) (int, error) {
	n, err := format.ParseSize("maxOutput", text, proc.DefaultMaxOutput)
	if err != nil {
		return 0, err
	}
	if n > 1<<30 {
		return 0, fmt.Errorf("maxOutput: %q is larger than 1GB", text)
	}
	return int(n), nil
}

func maxOutput(n int) int {
	if n <= 0 {
		return proc.DefaultMaxOutput
	}
	return n
}

// hide replaces the given values in a text, the longest first: a value can contain
// another one, whose replacement would leave the rest of it.
func hide(text string, values []string) string {
	for _, v := range slices.SortedFunc(slices.Values(values), func(a, b string) int { return cmp.Compare(len(b), len(a)) }) {
		if len(v) >= 3 {
			text = strings.ReplaceAll(text, v, "***")
		}
	}
	return text
}

// lastLines returns the last n lines of stderr for a message, ": …" or empty.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	s := strings.TrimSpace(strings.Join(lines, "\n"))
	if s == "" {
		return ""
	}
	return ": " + s
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
