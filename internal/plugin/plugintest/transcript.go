package plugintest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
)

// Transcripts of the plugin protocol (ADR 0019, ADR 0029 section 7), in the format of the
// SDKs: one message per line, "→ " before what the host sends, "← " before what the plugin
// sends; other lines (comments starting with "#") are skipped.
//
// The mode "transcript" plays the side of the plugin: it reads the file named in
// TranscriptEnv, writes the lines "← " as they are and checks every message of the host
// against its line "→ " with Match. After each message of the host it writes "read
// <method>" on stderr, so that a test can wait for it; a mismatch ends the plugin with
// "transcript: …" on stderr. At the end it writes TranscriptDone on stderr and reads stdin
// to its end.

// TranscriptEnv is the environment variable with the path of the transcript.
const TranscriptEnv = "RUNNEL_TEST_TRANSCRIPT"

// TranscriptDone is the line on stderr after the last line of a transcript.
const TranscriptDone = "transcript done"

// Any is the value of a host message in a transcript that may be anything, e.g. the
// version of Runnel or the project folder.
const Any = "<any>"

// Prefixes of the lines of a transcript.
const (
	FromHost   = "→ "
	FromPlugin = "← "
)

// Line is a message of a transcript and who sends it.
type Line struct {
	Number   int
	FromHost bool
	Message  json.RawMessage
}

// ReadTranscript reads the messages of a transcript; each must be one JSON object.
func ReadTranscript(path string) ([]Line, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a transcript of the tests, named by the test
	if err != nil {
		return nil, err
	}
	var lines []Line
	for i, text := range strings.Split(string(data), "\n") {
		text = strings.TrimRight(text, "\r")
		msg, host := strings.CutPrefix(text, FromHost)
		if !host {
			var ok bool
			if msg, ok = strings.CutPrefix(text, FromPlugin); !ok {
				continue
			}
		}
		var obj map[string]any
		if json.Unmarshal([]byte(msg), &obj) != nil {
			return nil, fmt.Errorf("%s:%d: the message is not a JSON object", path, i+1)
		}
		lines = append(lines, Line{Number: i + 1, FromHost: host, Message: json.RawMessage(msg)})
	}
	return lines, nil
}

// Match checks a message against the line of a transcript: every key of want must be
// in got with a matching value (new keys in got are allowed, missing ones are not),
// lists must have the same length and Any matches every value.
func Match(want, got json.RawMessage) error {
	var w, g any
	if err := json.Unmarshal(want, &w); err != nil {
		return err
	}
	if err := json.Unmarshal(got, &g); err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	return match("$", w, g)
}

func match(path string, want, got any) error {
	if want == Any {
		return nil
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: want an object, got %s", path, show(got))
		}
		keys := make([]string, 0, len(w))
		for k := range w {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			v, ok := g[k]
			if !ok {
				return fmt.Errorf("%s.%s: missing", path, k)
			}
			if err := match(path+"."+k, w[k], v); err != nil {
				return err
			}
		}
		return nil
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Errorf("%s: want %s, got %s", path, show(want), show(got))
		}
		for i := range w {
			if err := match(fmt.Sprintf("%s[%d]", path, i), w[i], g[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		if !reflect.DeepEqual(want, got) {
			return fmt.Errorf("%s: want %s, got %s", path, show(want), show(got))
		}
		return nil
	}
}

func show(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// replay plays the side of the plugin in a transcript.
func replay() {
	lines, err := ReadTranscript(os.Getenv(TranscriptEnv))
	if err != nil {
		quit(err)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64<<10), 16<<20)
	out := bufio.NewWriter(os.Stdout)
	for _, l := range lines {
		if !l.FromHost {
			_, _ = out.Write(append(l.Message, '\n'))
			_ = out.Flush()
			continue
		}
		if !in.Scan() {
			quit(fmt.Errorf("line %d: the host sent nothing more", l.Number))
		}
		if err := Match(l.Message, in.Bytes()); err != nil {
			quit(fmt.Errorf("line %d: %w\n  got: %s", l.Number, err, in.Bytes()))
		}
		var m struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(in.Bytes(), &m)
		fmt.Fprintln(os.Stderr, "read "+m.Method)
	}
	fmt.Fprintln(os.Stderr, TranscriptDone)
	for in.Scan() {
		fmt.Fprintf(os.Stderr, "transcript: after the end the host sent %s\n", in.Bytes())
	}
}

func quit(err error) {
	fmt.Fprintln(os.Stderr, "transcript: "+err.Error())
	os.Exit(1)
}
