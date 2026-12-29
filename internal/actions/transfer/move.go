package transfer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/runnelhq/runnel/internal/fileops"

	"github.com/runnelhq/runnel/internal/action"
)

// transfer.move moves or renames files and folders on the server of a connection, like
// file.move: with wildcards several entries go into the target folder, a single one may get
// a new name. Existing files are replaced or skipped with ifExists; by default the action
// fails before anything is moved. The server renames (atomically with
// posix-rename@openssh.com where it can); nothing is copied, so the target has to be on the
// same file system of the server. Links are moved themselves. Output: the new paths.
var moveDefinition = action.Definition{
	Type:        "transfer.move",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Move Files on Server",
	Description: "Moves or renames files or folders on a server (SFTP, FTPS, FTP, SMB, S3, WebDAV, SharePoint or OneDrive); output: the new paths",
	Example:     "connection: partner-sftp\nsource: /outgoing/*.csv\ntarget: /outgoing/archive/\n",
	Config:      moveAction{},
	New:         newMove,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "New paths on the server, without skipped ones"}},
		Errors:  "Fails when nothing matches the source, the connection fails (host key, certificate or sign-in refused, no answer within timeout), the server cannot rename (e.g. to another file system), and with ifExists: fail (the default) when a file exists in the target, checked before anything is moved.",
		Limits: []string{
			"A path with wildcards may match at most 10,000 entries.",
			"timeout limits each file or folder (default 10m).",
		},
	},
}

type moveAction struct {
	Connection string `json:"connection" doc:"Connection of the server (the name of a file <name>.connection.yaml)" schema:"required,connection=sftp|ftps|ftp|m365|smb|s3|webdav|local,example=partner-sftp"`
	Source     string `json:"source" doc:"File or folder on the server, e.g. /outgoing/*.csv (relative: to the folder after the sign-in); wildcards are allowed in the name and match case-sensitively (with m365 ignoring case)" schema:"required,example=/outgoing/*.csv"`
	Target     string `json:"target" doc:"Folder on the same server, e.g. /outgoing/archive/; for a single file or folder also a new name" schema:"required,example=/outgoing/archive/"`
	IfExists   string `json:"ifExists" doc:"If a file exists in the target: replace it, skip it (the source stays and is not in the output), or fail before anything is moved" schema:"enum=replace|skip|fail,default=fail"`
	Timeout    string `json:"timeout" doc:"Longest time for each file or folder, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newMove(with map[string]any) (action.Action, error) {
	a := &moveAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	return a, checkIfExists(a.IfExists)
}

func (a *moveAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	timeout, err := timeoutOf(a.Timeout)
	if err != nil {
		return action.Result{}, err
	}
	if strings.TrimSpace(a.Target) == "" {
		return action.Result{}, errors.New("no target given")
	}
	s, err := open(ctx, ec, a.Connection)
	if err != nil {
		return action.Result{}, err
	}
	defer s.close()
	var pairs []fileops.MovePair
	err = s.within(ctx, timeout, "checking the files on the server", func() error {
		found, err := s.Find(a.Source, false, maxEntries)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return fmt.Errorf("nothing on the server matches %q", a.Source)
		}
		pairs, err = s.Targets(found, a.Source, a.Target, a.IfExists, "move")
		return err
	})
	if err != nil {
		return action.Result{}, err
	}
	var moved []string
	for _, p := range pairs {
		ec.Logf(slog.LevelDebug, "moving %s to %s", p.From, p.To)
		err := s.within(ctx, timeout, "moving "+p.From, func() error { return s.Move(p, a.IfExists) })
		if errors.Is(err, fileops.ErrSkipped) {
			continue
		}
		if err != nil {
			return action.Result{Output: fileops.List(moved)}, err
		}
		moved = append(moved, p.To)
	}
	ec.Logf(slog.LevelInfo, "moved %d %s to %s on %s", len(moved), fileops.Plural(len(moved), "item"), a.Target, s.addr)
	return action.Result{Output: fileops.List(moved)}, nil
}
