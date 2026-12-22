package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/plugintrust"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// within fails the test if f takes longer than a run may hang.
func within(t *testing.T, limit time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s did not end within %v", what, limit)
	}
}

// A plugin that does not read its input does not hold up the end of a run: neither the
// call nor closing the plugin waits for a message larger than the pipe.
func TestPluginThatDoesNotRead(t *testing.T) {
	p, o, _ := testPlugin(t, "deaf")
	pr, err := Start(context.Background(), p, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pr.tree.Kill)
	large := strings.Repeat("x", 1<<20)
	within(t, 5*time.Second, "action.execute", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if _, err := pr.Execute(ctx, "demo.echo", map[string]any{"text": large}, ExecContext{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("execute: %v", err)
		}
	})
	within(t, 5*time.Second, "transform.batch", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		s := newStream(1)
		s.credits.Store(1)
		in := make(chan transform.Batch, 1)
		in <- transform.Batch{record.FromFields([]record.Field{{Name: "a", Value: large}})}
		if err := pr.send(ctx, s, in, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("send: %v", err)
		}
	})
	within(t, ShutdownTimeout+5*time.Second, "Close", func() { _ = pr.Close() })
}

// A plain line on stdout breaks the protocol: the call fails with the line, although the
// process would go on.
func TestPluginThatPrints(t *testing.T) {
	p, o, _ := testPlugin(t, "normal")
	pr, err := Start(context.Background(), p, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pr.tree.Kill)
	within(t, 5*time.Second, "action.execute", func() {
		_, err := pr.Execute(context.Background(), "demo.echo", map[string]any{"text": "print"}, ExecContext{})
		if err == nil || !strings.Contains(err.Error(), "the plugin sent something invalid") || !strings.Contains(err.Error(), "debug: got it") {
			t.Errorf("execute: %v", err)
		}
	})
	within(t, 5*time.Second, "Close", func() { _ = pr.Close() })
}

// A run that ends while a plugin starts says nothing about the plugin: the next use
// starts it again, without a change of its files.
func TestStartCancelledIsNotKept(t *testing.T) {
	p, o, _ := testPlugin(t, "normal")
	store := plugintrust.Store{User: filepath.Join(t.TempDir(), "trust.json")}
	if err := os.WriteFile(filepath.Join(p.Dir, "demo.plugin.yaml"), []byte("name: demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, err := plugintrust.Hash(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Trust(o.ProjectDir, p.Name, "1.0.0", hash, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := lookup(ctx, o.ProjectDir, p, store); !errors.Is(e.err, context.Canceled) {
		t.Fatalf("cancelled: %q", e.hint)
	}
	if e := lookup(context.Background(), o.ProjectDir, p, store); e.hint != "" || len(e.defs) != 1 {
		t.Errorf("afterwards: %q, %d actions", e.hint, len(e.defs))
	}
}
