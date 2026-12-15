package transfer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
)

// transfer.mkdir creates a folder on the server of a connection with all missing parent
// folders, like file.mkdir; an existing folder is fine. Output: the path of the folder.
var mkdirDefinition = action.Definition{
	Type:        "transfer.mkdir",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Create Folder on Server",
	Description: "Creates a folder with its parent folders on a server (SFTP, FTPS, FTP, SharePoint or OneDrive); output: the path",
	Example:     "connection: partner-sftp\npath: \"/outgoing/archive/{{ formatDate(today(), 'yyyy-MM-dd') }}\"\n",
	Config:      mkdirAction{},
	New:         newMkdir,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "string", Description: "Path of the folder on the server"}},
		Errors:  "Fails when a file of that name exists, the folder cannot be created, or the connection fails (host key, certificate or sign-in refused, no answer within timeout); an existing folder is no error.",
		Limits:  []string{"timeout limits creating the folder (default 10m)."},
	},
}

type mkdirAction struct {
	Connection string `json:"connection" doc:"Connection of the server (the name of a file <name>.connection.yaml)" schema:"required,connection=sftp|ftps|ftp|m365,example=partner-sftp"`
	Path       string `json:"path" doc:"Folder to create on the server, e.g. /outgoing/archive (relative: to the folder after the sign-in)" schema:"required,example=/outgoing/archive"`
	Timeout    string `json:"timeout" doc:"Longest time to create the folder, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newMkdir(with map[string]any) (action.Action, error) {
	a := &mkdirAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *mkdirAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	timeout, err := timeoutOf(a.Timeout)
	if err != nil {
		return action.Result{}, err
	}
	if strings.TrimSpace(a.Path) == "" {
		return action.Result{}, errors.New("no path given")
	}
	folder := path.Clean(a.Path)
	s, err := open(ctx, ec, a.Connection)
	if err != nil {
		return action.Result{}, err
	}
	defer s.close()
	created := false
	err = s.within(ctx, timeout, "creating "+folder, func() error {
		info, err := s.stat(folder)
		switch {
		case err != nil:
			return err
		case info != nil && !info.IsDir():
			return fmt.Errorf("cannot create folder %q: a file with this name exists on the server", a.Path)
		case info != nil:
			return nil
		}
		if err := s.fs.MkdirAll(folder); err != nil {
			return fmt.Errorf("cannot create folder %q on the server: %w", a.Path, plain(err))
		}
		created = true
		return nil
	})
	if err != nil {
		return action.Result{}, err
	}
	if created {
		ec.Logf(slog.LevelDebug, "created folder %s on %s", folder, s.addr)
	} else {
		ec.Logf(slog.LevelDebug, "folder %s exists already on %s", folder, s.addr)
	}
	return action.Result{Output: folder}, nil
}
