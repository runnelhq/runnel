package system

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/sysinfo"
)

const (
	defaultCPUDuration = "5s"
	// minCPUDuration keeps the reading meaningful: Windows counts in steps of about 16 ms.
	minCPUDuration = 100 * time.Millisecond
	maxCPUDuration = time.Minute
)

// system.cpu measures the load of the processors over some seconds; the action waits that
// long.
func cpuDefinition(src source) action.Definition {
	return action.Definition{
		Type:        "system.cpu",
		Category:    action.CategoryGeneral,
		Reach:       action.Outside,
		Label:       "CPU Load",
		Description: "Measures the load of the processors of this computer over some seconds",
		Example:     "duration: 10s\n",
		Config:      cpuConfig{},
		New: func(with map[string]any) (action.Action, error) {
			a := &cpuAction{src: src}
			return a, action.DecodeConfig(with, &a.cpuConfig)
		},
		Reference: action.Reference{
			Outputs: []action.OutputField{
				{Name: "output.percent", Type: "number", Description: "Average load of all processors while measuring, 0 to 100, to one decimal place"},
				{Name: "output.cores", Type: "integer", Description: "Number of logical processors"},
			},
			Errors: "Fails for an invalid duration and when the system does not give the values; ends early, as failed, when the run is cancelled or the timeout of the action is reached.",
			Limits: []string{
				"The action takes as long as duration, 100ms to 1m.",
				"In a container, the load is that of the computer it runs on.",
			},
		},
	}
}

type cpuConfig struct {
	Duration string `json:"duration" doc:"How long to measure, 100ms to 1m; the action waits that long" schema:"format=runnel-duration,default=5s,example=10s"`
}

type cpuAction struct {
	cpuConfig
	src source
}

func (a *cpuAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	d, err := model.Duration(cmp.Or(a.Duration, defaultCPUDuration)).Value()
	if err != nil {
		return action.Result{}, err
	}
	if d < minCPUDuration || d > maxCPUDuration {
		return action.Result{}, fmt.Errorf("invalid duration %q (expected 100ms to 1m)", a.Duration)
	}
	from, err := a.src.CPU()
	if err != nil {
		return action.Result{}, fmt.Errorf("cannot measure the load: %w", err)
	}
	ec.Logf(slog.LevelDebug, "measuring for %s", d)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
		return action.Result{}, ctx.Err()
	}
	to, err := a.src.CPU()
	if err != nil {
		return action.Result{}, fmt.Errorf("cannot measure the load: %w", err)
	}
	load, ok := sysinfo.Load(from, to)
	if !ok {
		return action.Result{}, errors.New("cannot measure the load: the system does not count the time of its processors")
	}
	load = round(load)
	cores := a.src.Cores()
	ec.Logf(slog.LevelInfo, "load: %.1f %% of %d cores over %s", load, cores, d)
	return action.Result{Output: map[string]any{"percent": load, "cores": int64(cores)}}, nil
}
