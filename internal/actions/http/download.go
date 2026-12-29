package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/atomicfile"
	"github.com/runnelhq/runnel/internal/httpapi"
)

// Values of ifExists with saveTo (S63d).
const (
	ifExistsReplace = "replace"
	ifExistsFail    = "fail"
	ifExistsSkip    = "skip"
)

// download saves a successful answer as the file target (saveTo, S63d): streamed into a
// temporary file next to it and renamed once complete, so that a failed or cancelled
// download leaves no half file. Error answers are read like without saveTo and are not
// saved. Output: status, headers, path and size instead of body.
func (c *call) download(ctx context.Context, u *url.URL, target string) (action.Result, error) {
	where := c.Where(u)
	_, err := os.Stat(target)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return action.Result{}, fmt.Errorf("saveTo: %w", err)
	}
	switch {
	case exists && c.a.IfExists == ifExistsSkip:
		c.ec.Logf(slog.LevelInfo, "%s: not requested, %s exists (ifExists: skip)", where, target)
		return action.Result{Output: map[string]any{"path": target, "skipped": true}}, nil
	case exists && c.a.IfExists == ifExistsFail:
		return action.Result{}, fmt.Errorf("saveTo: %s exists (ifExists: fail)", target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return action.Result{}, fmt.Errorf("saveTo: %w", err)
	}
	var (
		file *atomicfile.File
		size int64
	)
	maxFile := c.MaxSize
	c.MaxSize = min(maxFile, httpapi.DefaultMaxSize) // an error answer instead of the file
	c.Save = func(body io.Reader) (err error) {
		file, size, err = save(body, target, maxFile, c.a.MaxSize)
		return err
	}
	ans, err := c.Fetch(ctx, u)
	if err != nil {
		return action.Result{}, err
	}
	out := map[string]any{"status": int64(ans.Status), "headers": ans.Headers()}
	if !ans.Saved {
		// Not saved: an answer other than 2xx, e.g. 404; like without saveTo.
		out["body"] = ans.Value()
		c.ec.Logf(slog.LevelInfo, "%s: %s, nothing saved", where, ans.Text)
		if err := c.a.failed(where, ans); err != nil {
			return action.Result{Output: out}, err
		}
		return action.Result{Output: out}, nil
	}
	if err := file.Commit(); err != nil {
		return action.Result{}, fmt.Errorf("saveTo: %w", err)
	}
	out["path"] = target
	out["size"] = size
	c.ec.Logf(slog.LevelInfo, "%s: %s, saved %d bytes to %s in %s", where, ans.Text, size, target, ans.Duration.Round(time.Millisecond))
	return action.Result{Output: out}, nil
}

// save writes a body to the temporary file of the target, at most maxSize bytes (the
// option as given is for the message); on an error the file is removed.
func save(body io.Reader, target string, maxSize int64, option string) (*atomicfile.File, int64, error) {
	tmp, err := atomicfile.Create(target)
	if err != nil {
		return nil, 0, err
	}
	n, err := io.Copy(tmp, io.LimitReader(body, maxSize+1))
	if err == nil && n > maxSize {
		err = fmt.Errorf("the file is larger than %s; set maxSize if this is intended", fileSizeText(option))
	}
	if err != nil {
		tmp.Discard()
		return nil, 0, err
	}
	return tmp, n, nil
}

func fileSizeText(s string) string {
	if s == "" {
		return "1GB"
	}
	return s
}
