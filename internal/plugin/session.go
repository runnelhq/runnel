package plugin

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/plugintrust"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
	"github.com/runnelhq/runnel/internal/version"
)

// Session runs the actions of plugins for one run (action.PluginRunner): one process per
// plugin, started on first use after checking its approval again, ended by Close.
type Session struct {
	projectDir  string
	environment string
	store       plugintrust.Store
	mask        *vars.Mask

	mu     sync.Mutex
	procs  map[string]*Process
	dead   []*Process // ended unexpectedly; released with the session
	failed map[string]error

	logMu   sync.Mutex
	current func(slog.Level, string) // the log of the action that called the plugin last
}

// NewSession prepares the plugins of a project for a run in an environment; mask (may be
// nil) hides the secrets of the run in everything that comes back from a plugin.
func NewSession(projectDir, environment string, store plugintrust.Store, mask *vars.Mask) *Session {
	return &Session{projectDir: projectDir, environment: environment, store: store, mask: mask,
		procs: map[string]*Process{}, failed: map[string]error{}}
}

// Execute runs an action of a plugin in its process for this run.
func (s *Session) Execute(ctx context.Context, plugin, typ string, config map[string]any, ec *action.ExecContext) (any, error) {
	pr, err := s.process(ctx, plugin, ec.Log)
	if err != nil {
		return nil, err
	}
	return pr.Execute(ctx, typ, config, ExecContext{RunID: ec.RunID, ActionID: ec.ActionID, ProjectDir: s.projectDir, Environment: s.environment})
}

// Stream runs a transform of a plugin in its process for this run (S50a).
func (s *Session) Stream(ctx context.Context, plugin, typ string, config map[string]any, targets []string, in <-chan transform.Batch, out *transform.Output) error {
	pr, err := s.process(ctx, plugin, func(level slog.Level, msg string) { out.Logf(level, "%s", msg) })
	if err != nil {
		return err
	}
	sc := StreamContext{TransformID: out.TransformID(), ProjectDir: s.projectDir, Environment: s.environment}
	if run, ok := out.Values()["run"].(map[string]any); ok {
		sc.RunID, _ = run["id"].(string)
	}
	return pr.Stream(ctx, typ, config, sc, in, out, targets)
}

// process returns the process of a plugin for the run, starting it on first use. Lines
// on stderr go to the log of the step that called the plugin last.
func (s *Session) process(ctx context.Context, name string, logf func(slog.Level, string)) (*Process, error) {
	s.logMu.Lock()
	s.current = logf
	s.logMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if pr := s.procs[name]; pr != nil {
		select {
		case <-pr.conn.Done():
			// It crashed or broke the protocol: a retry or the next step gets a new one.
			s.dead = append(s.dead, pr)
			delete(s.procs, name)
		default:
			return pr, nil
		}
	}
	if err := s.failed[name]; err != nil {
		return nil, err
	}
	err := s.start(ctx, name)
	if err != nil && !timedOut(err) { // a retry of the step may start it in time
		s.failed[name] = err
	}
	return s.procs[name], err
}

func (s *Session) start(ctx context.Context, name string) error {
	// Read again, maybe long after the start of the run: the file and approval of the
	// plugin and the variables with the secrets of the triggers as they are now.
	blocks, err := model.ScanProject(s.projectDir)
	if err != nil {
		return err
	}
	p := pluginsOf(s.projectDir, blocks)[name]
	if p == nil {
		return fmt.Errorf("plugin %q cannot be loaded; check its file %s with runnel validate", name, model.FileName(model.KindPlugin, name))
	}
	if err := trusted(ctx, s.projectDir, p, s.store); err != nil {
		return err
	}
	pr, err := Start(ctx, p, Options{ProjectDir: s.projectDir, RunnelVersion: version.Version, Env: environOf(blocks),
		Mask: s.mask, Log: s.log})
	if err != nil {
		return err
	}
	s.procs[name] = pr
	return nil
}

func (s *Session) log(level slog.Level, msg string) {
	s.logMu.Lock()
	logf := s.current
	s.logMu.Unlock()
	if logf != nil {
		logf(level, msg)
	}
}

// Close ends the processes of the run.
func (s *Session) Close() {
	s.mu.Lock()
	procs := append(slices.Collect(maps.Values(s.procs)), s.dead...)
	s.procs, s.dead = map[string]*Process{}, nil
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, pr := range procs {
		wg.Go(func() { _ = pr.Close() })
	}
	wg.Wait()
}

// environ is the environment of Runnel without the variables that hold the tokens and
// HMAC secrets of the http triggers of the project (ADR 0019): plugins get secrets only
// in their config.
func environ(projectDir string) []string {
	blocks, _ := model.ScanProject(projectDir)
	return environOf(blocks)
}

// environOf is environ with the building blocks of the project, just read.
func environOf(blocks *model.Blocks) []string {
	triggers, _ := blocks.LoadTriggers()
	var drop []string
	for _, t := range triggers {
		if v := t.SecretVariable(); v != "" {
			drop = append(drop, v)
		}
	}
	env := os.Environ()
	if len(drop) == 0 {
		return env
	}
	return slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(drop, func(d string) bool { return strings.EqualFold(d, name) })
	})
}
