package transfer

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/runnelhq/runnel/internal/fileops"

	"github.com/runnelhq/runnel/internal/action"
)

// transfer.exists succeeds if a file or folder exists on the server of a connection and
// fails otherwise, like file.exists, so that the workflow can branch with success and
// failure links. Links count as what they point to. Output: the matching paths.
var existsDefinition = action.Definition{
	Type:        "transfer.exists",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "File Exists on Server",
	Description: "Checks whether files or folders exist on a server (SFTP, FTPS, FTP, SMB, S3, WebDAV, SharePoint or OneDrive); output: the matching paths",
	Example:     "connection: partner-sftp\npath: /outgoing/orders-*.csv\ninclude: files\n",
	Config:      existsAction{},
	New:         newExists,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "Paths of the matching files or folders on the server"}},
		Errors:  "Fails when nothing of the kind matches the path, so that success and failure links can branch, and when the connection fails (host key, certificate or sign-in refused, no answer within timeout).",
		Limits: []string{
			"A path with wildcards may match at most 10,000 entries.",
			"timeout limits the check (default 10m).",
		},
	},
}

type existsAction struct {
	Connection string `json:"connection" doc:"Connection of the server (the name of a file <name>.connection.yaml)" schema:"required,connection=sftp|ftps|ftp|m365|smb|s3|webdav|local,example=partner-sftp"`
	Path       string `json:"path" doc:"File or folder on the server, e.g. /outgoing/*.csv (relative: to the folder after the sign-in); wildcards are allowed in the name and match case-sensitively (with m365 ignoring case)" schema:"required,example=/outgoing/*.csv"`
	Include    string `json:"include" doc:"What has to exist: files, folders or all (both)" schema:"enum=all|files|folders,default=all"`
	Timeout    string `json:"timeout" doc:"Longest time for the check, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newExists(with map[string]any) (action.Action, error) {
	a := &existsAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	return a, checkChoice("include", a.Include, "all", "files", "folders")
}

func (a *existsAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	timeout, err := timeoutOf(a.Timeout)
	if err != nil {
		return action.Result{}, err
	}
	kind, err := fileops.KindOf(a.Include)
	if err != nil {
		return action.Result{}, err
	}
	s, err := open(ctx, ec, a.Connection)
	if err != nil {
		return action.Result{}, err
	}
	defer s.close()
	var found []string
	err = s.within(ctx, timeout, "checking "+a.Path, func() (err error) {
		found, err = s.MatchKind(a.Path, kind, maxEntries)
		return err
	})
	if err != nil {
		return action.Result{Output: []any{}}, err
	}
	if len(found) == 0 {
		return action.Result{Output: []any{}}, fmt.Errorf("no %s matches %q on the server", fileops.KindName(kind), a.Path)
	}
	ec.Logf(slog.LevelDebug, "found %d %s for %s on %s", len(found), fileops.KindNames(kind, len(found)), a.Path, s.addr)
	return action.Result{Output: fileops.List(found)}, nil
}
