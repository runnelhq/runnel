package transfer

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/runnelhq/runnel/internal/fileops"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions/file"
)

// transfer.wait waits until files exist on the server of a connection and, optionally,
// until their size has stopped changing, like file.wait. It looks every interval over one
// connection; if it drops (or a look takes longer than timeout), it connects again at the
// next look. A refused host key, certificate or sign-in ends the wait. Output: the
// matching paths.
var waitDefinition = action.Definition{
	Type:        "transfer.wait",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Wait for File on Server",
	Description: "Waits until files exist on a server (SFTP, FTPS, FTP, SMB, S3, WebDAV, SharePoint or OneDrive); output: the matching paths",
	Example:     "connection: partner-sftp\npath: /outgoing/*.csv\ninterval: 1m\nmaxWait: 2h\nstableFor: 30s\n",
	Config:      waitAction{},
	New:         newWait,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "Paths of the matching files on the server, sorted"}},
		Errors:  "Fails when no file matches after maxWait, or the files still change in size after maxWait (stableFor), and when the first connection fails or a host key, certificate or sign-in is refused. A dropped connection or a look longer than timeout is retried at the next look.",
		Limits: []string{
			"Looks every interval (default 5s, at least 10ms); maxWait limits the wait (default 1h; 0: until the timeout of the action or the end of the run).",
			"timeout limits each look (default 1m).",
			"A path with wildcards may match at most 10,000 entries.",
		},
	},
}

type waitAction struct {
	Connection string `json:"connection" doc:"Connection of the server (the name of a file <name>.connection.yaml)" schema:"required,connection=sftp|ftps|ftp|m365|smb|s3|webdav|local,example=partner-sftp"`
	Path       string `json:"path" doc:"File to wait for on the server, e.g. /outgoing/*.csv (relative: to the folder after the sign-in); wildcards are allowed in the name and match case-sensitively (with m365 ignoring case)" schema:"required,example=/outgoing/*.csv"`
	Interval   string `json:"interval" doc:"How often to look, e.g. 5s or 1m" schema:"format=runnel-duration,default=5s"`
	MaxWait    string `json:"maxWait" doc:"Give up and fail after this time; 0: wait until the action's timeout or the end of the run" schema:"format=runnel-duration,default=1h"`
	StableFor  string `json:"stableFor" doc:"The size of the files must not change for this time, e.g. 30s; empty: do not check" schema:"format=runnel-duration,example=30s"`
	Timeout    string `json:"timeout" doc:"Longest time for one look on the server, e.g. 30s; after it Runnel connects again" schema:"format=runnel-duration,default=1m"`
}

func newWait(with map[string]any) (action.Action, error) {
	a := &waitAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	return a, nil
}

// waitTimes are the times of transfer.wait from its fields.
type waitTimes struct {
	interval, maxWait, stableFor, timeout time.Duration
}

func (a *waitAction) times() (t waitTimes, err error) {
	if t.interval, err = durationOf("interval", a.Interval, 5*time.Second); err != nil {
		return t, err
	}
	if t.interval < 10*time.Millisecond {
		return t, fmt.Errorf("interval %s is too short (at least 10ms)", t.interval)
	}
	if t.maxWait, err = file.MaxWait(a.MaxWait); err != nil {
		return t, err
	}
	if t.stableFor, err = durationOf("stableFor", a.StableFor, 0); err != nil {
		return t, err
	}
	t.timeout, err = durationOf("timeout", a.Timeout, time.Minute)
	return t, err
}

func (a *waitAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	t, err := a.times()
	if err != nil {
		return action.Result{}, err
	}
	s, err := open(ctx, ec, a.Connection)
	if err != nil {
		return action.Result{}, err
	}
	w := &waiter{a: a, ec: ec, s: s}
	defer func() {
		if w.s != nil {
			w.s.close()
		}
	}()

	start := time.Now()
	var sizes map[string]int64 // sizes at the last look, for stableFor
	var stableSince time.Time
	ec.Logf(slog.LevelDebug, "waiting for %s on %s", a.Path, s.addr)
	for {
		found, err := w.look(ctx, t.timeout)
		if err != nil {
			return action.Result{}, err
		}
		if len(found) > 0 {
			if t.stableFor <= 0 {
				return action.Result{Output: fileops.List(slices.Sorted(maps.Keys(found)))}, nil
			}
			if !maps.Equal(found, sizes) {
				sizes, stableSince = found, time.Now()
			} else if time.Since(stableSince) >= t.stableFor {
				return action.Result{Output: fileops.List(slices.Sorted(maps.Keys(found)))}, nil
			}
		}
		if t.maxWait > 0 && time.Since(start) >= t.maxWait {
			return action.Result{}, w.gaveUp(len(found) > 0, t.maxWait)
		}
		timer := time.NewTimer(t.interval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return action.Result{}, ctx.Err()
		}
	}
}

// waiter keeps the connection of transfer.wait and connects again after it was lost.
type waiter struct {
	a  *waitAction
	ec *action.ExecContext
	s  *session // nil while the connection is gone
	// lost is why the last look failed while the connection is gone.
	lost error
}

// look connects again if needed and returns the files that match with their sizes; none
// while the connection is gone. An error ends the action.
func (w *waiter) look(ctx context.Context, timeout time.Duration) (map[string]int64, error) {
	if w.s == nil {
		s, err := open(ctx, w.ec, w.a.Connection)
		if err != nil {
			if ctx.Err() != nil || refused(err) {
				return nil, err
			}
			w.ec.Logf(slog.LevelDebug, "cannot connect again: %v", err)
			w.lost = err
			return nil, nil
		}
		w.s = s
		w.ec.Logf(slog.LevelInfo, "connected again to %s", s.addr)
	}
	var found map[string]int64
	s := w.s
	err := s.within(ctx, timeout, "looking for "+w.a.Path, func() (err error) {
		found, err = s.files(w.a.Path)
		return err
	})
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil && (s.closed() || s.fs.Lost(err)):
		// The connection dropped or the look took too long: connect again next time.
		w.ec.Logf(slog.LevelWarn, "lost the connection to %s while waiting for %s: %v", s.addr, w.a.Path, err)
		s.close()
		w.s, w.lost = nil, err
		return nil, nil
	case err != nil:
		return nil, err
	}
	w.lost = nil
	return found, nil
}

// gaveUp is the error after maxWait; changing: files were found but still changed.
func (w *waiter) gaveUp(changing bool, maxWait time.Duration) error {
	p := w.a.Path
	switch {
	case changing:
		return fmt.Errorf("files matching %q on the server still changed after %s", p, maxWait)
	case w.lost != nil:
		return fmt.Errorf("no file matching %q on the server after %s; the last look failed: %w", p, maxWait, w.lost)
	}
	return fmt.Errorf("no file matching %q on the server after %s", p, maxWait)
}

// files returns the files a path on the server stands for with their sizes.
func (s *session) files(p string) (map[string]int64, error) {
	found, err := s.Find(p, true, maxEntries)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(found))
	for _, e := range found {
		if !e.Info.IsDir() {
			out[e.Path] = e.Info.Size()
		}
	}
	return out, nil
}
