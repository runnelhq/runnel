package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/server/health"
	"github.com/runnelhq/runnel/internal/winsvc"
)

const (
	// serviceStartWait is how long a service may take after its start until it answers.
	serviceStartWait = time.Minute
	// problemWait is how long it may report problems it did not have before.
	problemWait = 15 * time.Second
	// healthTimeout is the time for one answer of a service.
	healthTimeout = 5 * time.Second
)

// serviceControl is what the update does with the Windows services; tests replace it.
type serviceControl interface {
	List() ([]winsvc.Info, error)
	CheckRights() error
	State(name string) (string, error)
	Start(name string) error
	Stop(name string, wait time.Duration, progress func(string)) error
	Health(ctx context.Context, port int) (*health.Report, error)
}

type windowsServices struct{}

func (windowsServices) List() ([]winsvc.Info, error) { return winsvc.List() }
func (windowsServices) CheckRights() error           { return winsvc.CheckRights() }
func (windowsServices) Start(name string) error      { return winsvc.Start(name) }

func (windowsServices) State(name string) (string, error) {
	info, err := winsvc.Status(name)
	return info.State, err
}

func (windowsServices) Stop(name string, wait time.Duration, progress func(string)) error {
	return winsvc.Stop(name, wait, progress)
}

func (windowsServices) Health(ctx context.Context, port int) (*health.Report, error) {
	return fetchHealth(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), healthTimeout)
}

// service is a Windows service that runs the program to replace.
type service struct {
	serviceStatus
	before *health.Report // before it is stopped; nil if it did not answer
}

func (s service) stopped() bool { return s.State == "stopped" }

// stopTimeout is the time running runs get when the service stops.
func (s service) stopTimeout() time.Duration {
	if d, err := time.ParseDuration(s.Options["stop-timeout"]); err == nil {
		return d
	}
	return DefaultStopTimeout
}

func namesOf(services []service) []string {
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name
	}
	return names
}

// servicesOf returns the services that run program, also the stopped ones.
func (u *updater) servicesOf(program string) ([]service, error) {
	list, err := u.services.List()
	if errors.Is(err, winsvc.ErrNotSupported) {
		return nil, nil
	}
	var found []service
	for _, info := range list {
		if sameFolder(info.Exe, program) { // the same file, whatever its path looks like
			found = append(found, service{serviceStatus: statusOf(info, winsvc.LogDir())})
		}
	}
	return found, err
}

// describeServices says what happens to the services, before the question.
func (u *updater) describeServices(ctx context.Context, p *printer, services []service) {
	running := false
	for _, s := range services {
		what := s.State + ", stays so"
		if !s.stopped() {
			running = true
			what = s.State + ", is stopped and started again"
			if h, err := u.services.Health(ctx, servicePortOf(s.serviceStatus)); err == nil {
				what += "; " + plural(h.Runs.Running, "run") + " in progress"
			}
		}
		p.printf("Service:   %s (%s)\n", s.Name, what)
	}
	if running {
		p.printf("A run in progress gets the time of --stop-timeout of its service to end, then it is cancelled.\n")
	}
}

// checkServices lets the other program at path check the projects of the services and
// looks at the files they write. Nothing has been changed yet.
func (u *updater) checkServices(ctx context.Context, p *printer, program, path, version string, services []service) (dataPlan, error) {
	var data dataPlan
	if len(services) == 0 {
		return data, nil
	}
	formats, err := u.formatsOf(ctx, path)
	if err != nil {
		return data, err
	}
	for _, s := range services {
		if s.Project == "" {
			continue
		}
		if err := data.add(ctx, s, formats, version); err != nil {
			return data, err
		}
		p.printf("Checking %s with %s ...\n", s.Project, version)
		after, err := u.check(ctx, path, s.Project, s.Options["environment"])
		if err != nil {
			return data, err
		}
		before, err := u.check(ctx, program, s.Project, s.Options["environment"])
		if err != nil {
			if ctx.Err() != nil {
				return data, err
			}
			continue // the installed program does not start: nothing to compare with
		}
		if problems := after.NewProblems(before); len(problems) > 0 {
			return data, fmt.Errorf("%s finds errors in the project of service %s that %s does not find: %s (see them with \"validate\" of the new version)",
				version, s.Name, u.installed, strings.Join(problems, ", "))
		}
	}
	if err := u.checkSpace(data.files); err != nil {
		return data, err
	}
	return data, ctx.Err()
}

// exchange replaces the program by version to, and undo returns to the one before.
type exchange struct {
	to       string
	do, undo func() error
	files    []string // to back up, because the other version changes their format
}

// exchange stops the running services, replaces the program and starts them again. If one
// does not run with the other version, the program before comes back. From the first stop
// on, Ctrl+C does not interrupt it: no service must stay stopped.
func (u *updater) exchange(ctx context.Context, p *printer, services []service, x exchange) ([]string, error) {
	running := slices.DeleteFunc(slices.Clone(services), service.stopped)
	if len(running) == 0 {
		return nil, x.do()
	}
	ctx = context.WithoutCancel(ctx)
	for i, s := range running {
		running[i].before, _ = u.services.Health(ctx, servicePortOf(s.serviceStatus))
	}
	if err := u.stop(p, running); err != nil {
		return nil, u.resume(ctx, p, running, err)
	}
	backups, err := backUp(ctx, p, x.files)
	if err == nil {
		err = x.do()
	}
	if err != nil {
		discard(p, backups)
		return nil, u.resume(ctx, p, running, err)
	}
	if err = u.start(ctx, p, running, x.to); err == nil {
		discard(p, backups)
		return namesOf(running), nil
	}
	p.printf("%v\nReturning to %s ...\n", err, u.installed)
	if serr := u.stop(p, running); serr != nil {
		p.printf("%v\n", serr) // the program can be replaced nevertheless
	}
	if uerr := x.undo(); uerr != nil {
		return nil, fmt.Errorf("%w; the way back to %s failed as well%s: %w", err, u.installed, backupNote(backups), uerr)
	}
	if len(backups) > 0 {
		// Windows may have started a failed service again by itself meanwhile.
		if serr := u.stop(p, running); serr != nil {
			p.printf("%v\n", serr)
		}
	}
	if rerr := restore(ctx, p, backups, x.to); rerr != nil {
		err = fmt.Errorf("%w; %w", err, rerr)
	}
	return nil, u.resume(ctx, p, running, err)
}

// stop stops services; those that do not run any more are fine.
func (u *updater) stop(p *printer, services []service) error {
	var errs []error
	for _, s := range services {
		wait := max(winsvc.StopWait, s.stopTimeout()+time.Minute)
		err := u.services.Stop(s.Name, wait, func(msg string) { p.printf("%s\n", msg) })
		if err != nil && !errors.Is(err, winsvc.ErrNotRunning) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// start starts services and waits until they run with the given version.
func (u *updater) start(ctx context.Context, p *printer, services []service, version string) error {
	var errs []error
	started := make([]bool, len(services))
	for i, s := range services {
		p.printf("Starting service %s ...\n", s.Name)
		err := u.services.Start(s.Name)
		if err != nil {
			// Windows itself starts a service again that has failed before.
			if st, serr := u.services.State(s.Name); serr != nil || st != "running" {
				errs = append(errs, fmt.Errorf("service %s does not start with %s: %w", s.Name, version, err))
				continue
			}
		}
		started[i] = true
	}
	for i, s := range services {
		if started[i] {
			if err := u.waitFor(ctx, s, version); err != nil {
				errs = append(errs, fmt.Errorf("service %s with %s: %w", s.Name, version, err))
			}
		}
	}
	return errors.Join(errs...)
}

// waitFor waits until a service answers with the version and has no problems it did not
// have before.
func (u *updater) waitFor(ctx context.Context, s service, version string) error {
	deadline := time.Now().Add(u.startWait)
	var answered time.Time
	for {
		state, err := u.services.State(s.Name)
		if err != nil {
			return err
		}
		if state == "stopped" {
			return fmt.Errorf("it has stopped, see %s", s.Log)
		}
		h, err := u.services.Health(ctx, servicePortOf(s.serviceStatus))
		switch {
		case err != nil:
		case h.Version != version && version != unknownVersion:
			err = fmt.Errorf("it answers with version %s", h.Version)
		case s.before == nil:
			return nil // nothing to compare with
		default:
			problems := health.Worse(*s.before, *h)
			if len(problems) == 0 {
				return nil
			}
			err = errors.New(strings.Join(problems, "; "))
			if answered.IsZero() {
				answered = time.Now()
				if limit := answered.Add(problemWait); limit.Before(deadline) {
					deadline = limit
				}
			}
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(min(500*time.Millisecond, u.startWait/10))
	}
}

// resume starts the services with the version before after cause and says whether they run.
func (u *updater) resume(ctx context.Context, p *printer, services []service, cause error) error {
	if err := u.start(ctx, p, services, u.installed); err != nil {
		return fmt.Errorf("%w; %s is installed, but not every service runs as before: %w", cause, u.installed, err)
	}
	return fmt.Errorf("%w; %s is installed and runs as before (%s)", cause, u.installed, strings.Join(namesOf(services), ", "))
}
