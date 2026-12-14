package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/plugin/plugintest"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// transcriptDir holds the transcripts of the plugin protocol as of v1.0.0 (ADR 0029,
// section 7), in the format of the SDKs and for their test plugin "golden": the SDKs test
// their side with the same files (docs/dev/PLUGINS.md). They change only with a new
// version of the protocol, never to make a test pass.
const transcriptDir = "testdata/protocol"

// transcript is a run of the test plugin in the mode "transcript": the host side of a
// test talks to it, and waitRead waits until the plugin has read a message of the host.
type transcript struct {
	t     *testing.T
	pr    *Process
	mu    sync.Mutex
	lines []string
}

func (tr *transcript) log(level slog.Level, msg string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.lines = append(tr.lines, level.String()+" "+msg)
}

func (tr *transcript) text() string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return strings.Join(tr.lines, "\n")
}

// waitRead waits until the plugin has read n messages of the host with the method, so
// that the next message of the host comes after them (the order of the transcript).
func (tr *transcript) waitRead(method string, n int) {
	tr.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(tr.text()+"\n", "golden: read "+method+"\n") < n {
		if time.Now().After(deadline) {
			tr.t.Fatalf("the plugin did not read %d× %s:\n%s", n, method, tr.text())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// transcriptSteps are what the host does in each transcript; the test plugin plays the
// other side and checks every message of the host.
var transcriptSteps = map[string]func(tr *transcript){
	"handshake.txt": func(tr *transcript) {
		d, err := tr.pr.Describe(context.Background())
		if err != nil {
			tr.t.Fatal(err)
		}
		if len(d.Actions) != 1 || d.Actions[0].Type != "golden.echo" || len(d.Transforms) != 1 || !d.Transforms[0].Init ||
			len(d.Connections) != 1 || !d.Connections[0].Test {
			tr.t.Errorf("describe %+v", d)
		}
	},
	"action.txt": func(tr *transcript) {
		ctx := context.Background()
		ec := ExecContext{RunID: "01RUN", ActionID: "echo", ProjectDir: tr.t.TempDir(), Environment: "prod"}
		server := map[string]any{"name": "srv", "type": "golden", "host": "example.org", "password": "x"}
		out, err := tr.pr.Execute(ctx, "golden.echo", map[string]any{"text": "ab", "times": 2, "server": server}, ec)
		if got, _ := json.Marshal(out); err != nil || string(got) != `{"host":"example.org","run":"01RUN","text":"abab"}` {
			tr.t.Errorf("output %s, %v", got, err)
		}
		ec.Environment = ""
		if _, err := tr.pr.Execute(ctx, "golden.echo", map[string]any{"text": "fail"}, ec); err == nil || err.Error() != "cannot echo" {
			tr.t.Errorf("fail: %v", err)
		}
		c := map[string]any{"name": "srv", "type": "golden", "host": "example.org"}
		if msg, err := tr.pr.TestConnection(ctx, c); err != nil || msg != "connected to example.org golden 1" {
			tr.t.Errorf("test: %q, %v", msg, err)
		}
		c["host"] = "down"
		if _, err := tr.pr.TestConnection(ctx, c); err == nil || err.Error() != "cannot reach down" {
			tr.t.Errorf("down: %v", err)
		}
	},
	"cancel.txt": func(tr *transcript) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		ec := ExecContext{RunID: "01RUN", ActionID: "echo", ProjectDir: tr.t.TempDir()}
		if _, err := tr.pr.Execute(ctx, "golden.echo", map[string]any{"text": "wait"}, ec); !errors.Is(err, context.DeadlineExceeded) {
			tr.t.Errorf("wait: %v", err)
		}
		tr.waitRead("$/cancelRequest", 1) // sent without waiting, before shutdown in the transcript
	},
	"stream.txt": func(tr *transcript) {
		at := func(s string) time.Time {
			v, err := time.Parse(time.RFC3339, s)
			if err != nil {
				tr.t.Fatal(err)
			}
			return v
		}
		rec := func(id int64, name string, when time.Time) record.Record {
			return record.New(record.Field{Name: "id", Value: id}, record.Field{Name: "name", Value: name}, record.Field{Name: "at", Value: when})
		}
		day := at("2026-11-24T10:30:00+01:00")
		in := make(chan transform.Batch)
		go func() {
			in <- transform.Batch{rec(1, "anna", day), rec(2, "bad", day), rec(3, "route", day)}
			tr.waitRead("$/ack", 3) // the host acknowledged the three emits
			in <- transform.Batch{rec(4, "ben", at("2026-11-25T08:00:00Z"))}
			tr.waitRead("$/ack", 4)
			close(in)
		}()
		var got []string
		keep := func(link string) func(record.Record) error {
			return func(r record.Record) error {
				data, _ := json.Marshal(encodeRow(r))
				got = append(got, link+" "+string(data))
				return nil
			}
		}
		// Two data links: to "next" (main) and to "rejected" (the target of the configuration).
		out := transform.NewOutput("up", keep("all"), nil).WithErrorLinks(keep("error")).WithTargetIDs([]string{"next", "rejected"}).
			WithTargets(func(target string, r record.Record) error { return keep(target)(r) })
		sc := StreamContext{RunID: "01RUN", TransformID: "up", ProjectDir: tr.t.TempDir()}
		config := map[string]any{"field": "name", "to": "rejected"}
		if err := tr.pr.Stream(context.Background(), "golden.upper", config, sc, in, out, []string{"rejected"}); err != nil {
			tr.t.Fatal(err)
		}
		want := []string{
			`next [1,"ANNA","2026-11-24T10:30:00+01:00"]`,
			`rejected [3,"route","2026-11-24T10:30:00+01:00"]`,
			`error [2,"bad","2026-11-24T10:30:00+01:00","invalid value bad","name","up"]`,
			`next [4,"BEN","2026-11-25T08:00:00Z"]`,
		}
		if !slices.Equal(got, want) {
			tr.t.Errorf("records\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	},
}

// TestTranscripts: the host sends what the transcripts of v1.0.0 expect, in their order,
// and understands the answers in them.
func TestTranscripts(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(transcriptDir, "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no transcripts in %s: %v", transcriptDir, err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		steps := transcriptSteps[name]
		if steps == nil {
			t.Errorf("%s: no steps of the host in transcriptSteps", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			path, err := filepath.Abs(file)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(plugintest.TranscriptEnv, path)
			p, o, _ := testPlugin(t, "transcript")
			p.Name, p.Namespace = "golden", "golden"
			tr := &transcript{t: t}
			o.Log = tr.log
			tr.pr, err = Start(context.Background(), p, o)
			if err != nil {
				t.Fatal(err)
			}
			steps(tr)
			_ = tr.pr.Close()
			if text := tr.text(); !strings.Contains(text, plugintest.TranscriptDone) || strings.Contains(text, "transcript:") {
				t.Errorf("the host does not follow %s:\n%s", file, text)
			}
		})
	}
}

// Match accepts new keys in a message of the host and refuses missing ones, other values
// and lists of another length.
func TestTranscriptMatch(t *testing.T) {
	want := `{"id":1,"method":"initialize","params":{"protocolVersion":1,"encodings":["json"],"runnel":{"version":"<any>"}}}`
	for got, msg := range map[string]string{
		`{"id":1,"method":"initialize","params":{"protocolVersion":1,"encodings":["json"],"runnel":{"version":"1.1.0"},"new":true}}`: "",
		`{"id":1,"method":"initialize","params":{"encodings":["json"],"runnel":{"version":"1.1.0"}}}`:                                "$.params.protocolVersion: missing",
		`{"id":1,"method":"initialize","params":{"protocolVersion":2,"encodings":["json"],"runnel":{"version":"1"}}}`:                "$.params.protocolVersion: want 1, got 2",
		`{"id":1,"method":"initialize","params":{"protocolVersion":1,"encodings":["json","cbor"],"runnel":{"version":"1"}}}`:         `$.params.encodings: want ["json"], got ["json","cbor"]`,
		`{"id":1,"method":"initialize","params":{"protocolVersion":1,"encodings":"json","runnel":{"version":"1"}}}`:                  `$.params.encodings: want ["json"], got "json"`,
	} {
		err := plugintest.Match(json.RawMessage(want), json.RawMessage(got))
		if msg == "" && err != nil || msg != "" && (err == nil || err.Error() != msg) {
			t.Errorf("%s: %v, want %q", got, err, msg)
		}
	}
	bad := filepath.Join(t.TempDir(), "bad.txt")
	if err := os.WriteFile(bad, []byte("# comment\n\n→ not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plugintest.ReadTranscript(bad); err == nil || !strings.Contains(err.Error(), "bad.txt:3: the message is not a JSON object") {
		t.Errorf("bad line: %v", err)
	}
}
