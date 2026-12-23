// Package health builds the state of runnel serve for monitoring (S43a, S43b): the
// body of GET /health with its checks and the metrics of GET /metrics in the text format
// of Prometheus, from a State the server collects.
package health

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/triggers"
	"github.com/runnelhq/runnel/internal/version"
)

// States of GET /health and its checks (S43a).
const (
	OK       = "ok"
	Degraded = "degraded"
	Fail     = "fail"
)

// Thresholds of GET /health.
const (
	// CertWarnBefore: the certificate of the listener of http triggers ends sooner.
	CertWarnBefore = 14 * 24 * time.Hour
	// DiskLowBytes and DiskLowPercent: the disk of the data folder is low when less is
	// free than the smaller of both (1 GiB, on small disks 5 %).
	DiskLowBytes   = 1 << 30
	DiskLowPercent = 5
)

// Report is the body of GET /health: the overall status, the checks with their reason
// and the details they are made from. Built from memory and a few file system calls.
type Report struct {
	Status        string    `json:"status"`
	Version       string    `json:"version"`
	UptimeSeconds int64     `json:"uptimeSeconds"`
	StartedAt     time.Time `json:"startedAt"`
	Project       Project   `json:"project"`
	Checks        []Check   `json:"checks"`
	Scheduler     struct {
		Running bool `json:"running"`
		// Off is set when the triggers start no runs (runnel serve --no-triggers).
		Off bool `json:"off,omitempty"`
		// Environment is the environment of the server (--environment, ADR 0031).
		Environment string `json:"environment,omitempty"`
		// Triggers is the number of triggers loaded, Active of those enabled and active,
		// Inactive of those for another environment.
		Triggers int `json:"triggers"`
		Active   int `json:"active"`
		Inactive int `json:"inactive,omitempty"`
		// Problems are the errors of trigger files; their triggers are not loaded.
		Problems []project.Problem `json:"problems"`
	} `json:"scheduler"`
	Runs struct {
		Running    int        `json:"running"`
		LastFailed *FailedRun `json:"lastFailed,omitempty"`
		// OnErrorQueue is the number of failed runs waiting for their error workflow.
		OnErrorQueue int `json:"onErrorQueue"`
	} `json:"runs"`
	History struct {
		Enabled  bool   `json:"enabled"`
		Path     string `json:"path,omitempty"`
		Writable bool   `json:"writable"`
		// SizeBytes is the size of the file with its write-ahead log.
		SizeBytes int64  `json:"sizeBytes"`
		Error     string `json:"error,omitempty"`
	} `json:"history"`
	Disk struct {
		Path       string `json:"path"`
		FreeBytes  uint64 `json:"freeBytes"`
		TotalBytes uint64 `json:"totalBytes"`
		Error      string `json:"error,omitempty"`
	} `json:"disk"`
	// Listener is the listener of http triggers; missing if none is configured.
	Listener *Listener `json:"listener,omitempty"`
}

// Project names the project of the server.
type Project struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// Check is one check of GET /health; Message tells the reason.
type Check struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// FailedRun is the last run that failed.
type FailedRun struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Path    string    `json:"path"`
	Trigger string    `json:"trigger,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// Listener is the state of the listener of http triggers.
type Listener struct {
	Configured string `json:"configured"`
	Running    bool   `json:"running"`
	Address    string `json:"address,omitempty"`
	TLS        bool   `json:"tls"`
	// NotAfter is the end of its certificate (HTTPS).
	NotAfter *time.Time `json:"notAfter,omitempty"`
}

// State is what the server knows for a report; Build adds the file system calls.
type State struct {
	Now, Started time.Time
	Project      Project
	// Environment is the environment of the server (--environment, ADR 0031).
	Environment string
	// Triggers, SchedulerRunning, SchedulerOff and Problems describe the scheduler.
	Triggers         []triggers.Info
	SchedulerRunning bool
	SchedulerOff     bool
	Problems         []project.Problem
	Runs             runs.Health
	OnErrorQueue     int
	// History is the run history; nil: none, HistoryErr then tells why it could not be
	// opened (empty: switched off).
	History    *history.Store
	HistoryErr string
	// DataDir is the folder whose disk is watched; DiskFree measures it.
	DataDir  string
	DiskFree func(dir string) (free, total uint64, err error)
	// Folder is the size of the project folder; FolderErr tells that it has too many files.
	Folder    model.FolderSize
	FolderErr error
	// TriggerListen is the configured listener of http triggers (empty: none),
	// TriggerAddress where it listens (empty: not open), TriggerTLS its TLS.
	TriggerListen  string
	TriggerAddress string
	TriggerTLS     *tls.Config
}

// Write answers GET /health: 503 when the status is "fail", else 200.
func Write(w http.ResponseWriter, r Report) {
	status := http.StatusOK
	if r.Status == Fail {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Cache-Control", "no-store")
	reply.JSON(w, status, r)
}

// report starts a report.
func report(now, started time.Time, p Project) Report {
	return Report{Status: OK, Version: version.Get().Version, StartedAt: started, UptimeSeconds: int64(now.Sub(started) / time.Second),
		Project: p, Checks: []Check{}}
}

// check adds a check and raises the overall status.
func (h *Report) check(name, status, msg string) {
	h.Checks = append(h.Checks, Check{Name: name, Status: status, Message: msg})
	if rank(status) > rank(h.Status) {
		h.Status = status
	}
}

// NoProject is the report while the folder has no project: "degraded" with the check
// "project", so that monitoring sees a server that runs nothing.
func NoProject(now, started time.Time, dir, dataDir string, diskFree func(string) (uint64, uint64, error)) Report {
	h := report(now, started, Project{Dir: dir})
	h.Scheduler.Problems = []project.Problem{}
	h.check("project", Degraded, "no project in "+dir+"; create one in the editor or with runnel init")
	healthDisk(&h, dataDir, diskFree)
	return h
}

// Build collects the state of the server; the checks set the overall status.
func Build(st State) Report {
	h := report(st.Now, st.Started, st.Project)

	// Scheduler and trigger files.
	list := st.Triggers
	h.Scheduler.Running, h.Scheduler.Triggers = st.SchedulerRunning, len(list)
	h.Scheduler.Problems = st.Problems
	httpWanted := false
	for _, t := range list {
		switch {
		case t.Inactive != "":
			h.Scheduler.Inactive++
		case t.Enabled:
			h.Scheduler.Active++
			httpWanted = httpWanted || t.Type == "http"
		}
	}
	h.Scheduler.Off, h.Scheduler.Environment = st.SchedulerOff, st.Environment
	others := ""
	if st.Environment != "" {
		others = fmt.Sprintf(" (environment %s, %d for other environments)", st.Environment, h.Scheduler.Inactive)
	}
	switch {
	case h.Scheduler.Off:
		h.check("scheduler", OK, fmt.Sprintf("off (--no-triggers), %d triggers loaded, none started", len(list)))
	case h.Scheduler.Running:
		h.check("scheduler", OK, fmt.Sprintf("running, %d of %d triggers active%s", h.Scheduler.Active, len(list), others))
	default:
		h.check("scheduler", Fail, "the scheduler of the triggers is not running")
	}
	if files := ProblemFiles(h.Scheduler.Problems); len(files) > 0 {
		h.check("triggers", Degraded, fmt.Sprintf("%d trigger %s with errors, not loaded: %s", len(files), plural(len(files), "file", "files"),
			strings.Join(files, ", ")))
	} else {
		h.check("triggers", OK, "all trigger files loaded")
	}

	// Runs, and the last run of each active trigger.
	rh := st.Runs
	h.Runs.Running, h.Runs.OnErrorQueue = rh.Running, st.OnErrorQueue
	if r := rh.LastFailed; r != nil {
		f := &FailedRun{ID: r.ID, Time: r.StartedAt, Path: r.Path, Trigger: r.Trigger, Error: r.Error}
		if r.FinishedAt != nil {
			f.Time = *r.FinishedAt
		}
		h.Runs.LastFailed = f
	}
	var failed []string
	for _, t := range list {
		switch {
		case !t.Enabled || t.Inactive != "":
		case rh.Triggers[t.Type+":"+t.Name] == workflow.Failed:
			failed = append(failed, t.Name+" (failed)")
		case t.Last != nil && t.Last.Error != "" && t.Last.RunID == "":
			failed = append(failed, t.Name+" (not started)")
		}
	}
	if len(failed) > 0 {
		h.check("runs", Degraded, "last run of active triggers failed: "+strings.Join(failed, ", "))
	} else {
		h.check("runs", OK, fmt.Sprintf("%d running", rh.Running))
	}

	healthHistory(&h, st, rh.HistoryError)
	healthDisk(&h, st.DataDir, st.DiskFree)
	healthFolder(&h, st)
	healthListener(&h, st, httpWanted)
	return h
}

func healthHistory(h *Report, st State, writeErr string) {
	switch {
	case st.History != nil:
		h.History.Enabled, h.History.Path = true, st.History.Path()
		for _, f := range []string{h.History.Path, h.History.Path + "-wal"} {
			if info, err := os.Stat(f); err == nil {
				h.History.SizeBytes += info.Size()
			}
		}
		if writeErr != "" {
			h.History.Error = writeErr
			h.check("history", Fail, "the run history cannot be written: "+writeErr)
			return
		}
		h.History.Writable = true
		h.check("history", OK, fmt.Sprintf("writable, %d MB", h.History.SizeBytes>>20))
	case st.HistoryErr != "":
		h.History.Enabled, h.History.Error = true, st.HistoryErr
		h.check("history", Fail, "the run history cannot be opened, runs are kept in memory only: "+st.HistoryErr)
	default:
		h.check("history", OK, "off, runs are kept in memory only")
	}
}

// healthDisk checks the free space of the disk with dir, the data folder.
func healthDisk(h *Report, dir string, diskFree func(string) (uint64, uint64, error)) {
	h.Disk.Path = dir
	free, total, err := diskFree(dir)
	if err != nil {
		h.Disk.Error = err.Error()
		h.check("disk", OK, "free space unknown: "+err.Error())
		return
	}
	h.Disk.FreeBytes, h.Disk.TotalBytes = free, total
	low := min(uint64(DiskLowBytes), total/100*DiskLowPercent)
	msg := fmt.Sprintf("%d MB free of %d MB in %s", free>>20, total>>20, dir)
	if free < low {
		h.check("disk", Degraded, "low disk space: "+msg)
	} else {
		h.check("disk", OK, msg)
	}
}

// healthFolder checks the number of files in the project folder: beyond a limit no run
// starts, and data folders grow without anyone noticing.
func healthFolder(h *Report, st State) {
	switch msg := st.Folder.Warning(); {
	case st.FolderErr != nil:
		h.check("folder", Degraded, "no run starts: "+st.FolderErr.Error())
	case msg != "":
		h.check("folder", Degraded, msg)
	default:
		h.check("folder", OK, fmt.Sprintf("%d files and folders in the project folder", st.Folder.Entries))
	}
}

func healthListener(h *Report, st State, wanted bool) {
	if st.TriggerListen == "" {
		return
	}
	l := &Listener{Configured: st.TriggerListen, Address: st.TriggerAddress, TLS: st.TriggerTLS != nil}
	l.Running = l.Address != ""
	h.Listener = l
	switch {
	case l.Running:
		h.check("listener", OK, "http triggers listening on "+l.Address)
	case wanted:
		h.check("listener", Degraded, "http triggers are enabled but the listener on "+st.TriggerListen+" is not open (see the server log)")
	default:
		h.check("listener", OK, "not open, no http trigger is enabled")
	}
	end, ok := certNotAfter(st.TriggerTLS)
	if !ok {
		return
	}
	l.NotAfter = &end
	switch left := end.Sub(st.Now); {
	case left <= 0:
		h.check("certificate", Degraded, "the certificate of the http triggers has expired on "+end.Format(time.DateOnly))
	case left < CertWarnBefore:
		h.check("certificate", Degraded, fmt.Sprintf("the certificate of the http triggers expires in %d days (%s)", int(left.Hours()/24), end.Format(time.DateOnly)))
	default:
		h.check("certificate", OK, "valid until "+end.Format(time.DateOnly))
	}
}

// certNotAfter returns the end of the certificate a TLS configuration serves now.
func certNotAfter(c *tls.Config) (time.Time, bool) {
	if c == nil {
		return time.Time{}, false
	}
	var cert *tls.Certificate
	if len(c.Certificates) > 0 {
		cert = &c.Certificates[0]
	} else if c.GetCertificate != nil {
		cert, _ = c.GetCertificate(&tls.ClientHelloInfo{})
	}
	if cert == nil || cert.Leaf == nil {
		return time.Time{}, false
	}
	return cert.Leaf.NotAfter, true
}

func rank(status string) int {
	switch status {
	case Fail:
		return 2
	case Degraded:
		return 1
	}
	return 0
}

// ProblemFiles returns the files of problems, each once, in their order.
func ProblemFiles(problems []project.Problem) []string {
	var files []string
	seen := map[string]bool{}
	for _, p := range problems {
		if !seen[p.File] {
			seen[p.File] = true
			files = append(files, p.File)
		}
	}
	return files
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// DataDir returns the folder whose disk GET /health watches: the folder of the run
// histories, else the project folder.
func DataDir(historyBase, project string) string {
	if historyBase == "" {
		return project
	}
	// It may not exist yet (no history opened): look at the nearest folder that does.
	for dir := filepath.Clean(historyBase); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			return dir
		}
	}
}
