package system

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/runnelhq/runnel/internal/action"
)

// system.info tells which computer the run is on.
func infoDefinition(src source) action.Definition {
	return action.Definition{
		Type:        "system.info",
		Category:    action.CategoryGeneral,
		Reach:       action.Outside,
		Label:       "System Info",
		Description: "Tells the name of this computer, its system, the account of the run and when it was started",
		New: func(with map[string]any) (action.Action, error) {
			return infoAction{src}, action.DecodeConfig(with, &struct{}{})
		},
		Reference: action.Reference{
			Outputs: []action.OutputField{
				{Name: "output.hostname", Type: "string", Description: "Name of the computer"},
				{Name: "output.os", Type: "string", Description: "windows or linux"},
				{Name: "output.osVersion", Type: "string", Description: "Version of Windows, e.g. 10.0.26100, or of the Linux kernel"},
				{Name: "output.arch", Type: "string", Description: "Processor architecture, e.g. amd64 or arm64"},
				{Name: "output.user", Type: "string", Description: "Account the run uses, e.g. NT AUTHORITY\\LOCAL SERVICE for the Windows service"},
				{Name: "output.bootTime", Type: "datetime", Description: "When the computer was started; can differ by a second between two runs"},
				{Name: "output.uptime", Type: "integer", Description: "Seconds since the start"},
			},
			Errors: "Fails when the system does not give a value.",
			Limits: []string{
				"With the fast startup of Windows, shutting down and switching on does not count as a start, only a restart does.",
				"In a container, bootTime and uptime are those of the computer it runs on.",
			},
		},
	}
}

type infoAction struct{ src source }

func (a infoAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	i, err := a.src.Info()
	if err != nil {
		return action.Result{}, fmt.Errorf("cannot read the values of the system: %w", err)
	}
	up := i.Uptime.Truncate(time.Second)
	ec.Logf(slog.LevelInfo, "%s: %s %s, account %s, running for %s", i.Hostname, i.OS, i.OSVersion, i.User, up)
	return action.Result{Output: map[string]any{
		"hostname":  i.Hostname,
		"os":        i.OS,
		"osVersion": i.OSVersion,
		"arch":      i.Arch,
		"user":      i.User,
		"bootTime":  time.Now().Add(-i.Uptime).Truncate(time.Second),
		"uptime":    int64(up / time.Second),
	}}, nil
}
