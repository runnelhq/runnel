package model

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // time zones also on Windows, where Go finds no zone database

	"github.com/goccy/go-yaml/ast"
	"github.com/robfig/cron/v3"

	"github.com/runnelhq/runnel/internal/expr"
)

// KindTrigger is the kind of the files *.trigger.yaml.
const KindTrigger = "Trigger"

// Trigger types (KONZEPT, chapter 2.7): cron (roadmap S37), file and interval (S38),
// http (S38a, ADR 0018), after (S74, ADR 0035), mail (S102a, ADR 0037).
const (
	TriggerCron     = "cron"
	TriggerFile     = "file"
	TriggerInterval = "interval"
	TriggerHTTP     = "http"
	TriggerAfter    = "after"
	TriggerMail     = "mail"
)

// triggerTypes are the trigger types in the order of messages and the editor.
var triggerTypes = []string{TriggerCron, TriggerInterval, TriggerFile, TriggerHTTP, TriggerAfter, TriggerMail}

// TriggerTypes returns the trigger types: cron, interval, file, http, after and mail.
func TriggerTypes() []string { return slices.Clone(triggerTypes) }

// triggerTypeList names the types for messages: "cron, interval, file or http".
func triggerTypeList() string {
	return strings.Join(triggerTypes[:len(triggerTypes)-1], ", ") + " or " + triggerTypes[len(triggerTypes)-1]
}

// Overlap modes of a trigger whose previous run is still running.
const (
	// OverlapSkip does not start a run while the previous one runs (the default).
	OverlapSkip = "skip"
	// OverlapAllow starts runs regardless of the previous ones.
	OverlapAllow = "allow"
	// OverlapQueue would start the run after the previous one; it needs the run queue
	// (backlog) and is not supported yet.
	OverlapQueue = "queue"
)

// Modes of a file trigger.
const (
	// FileEach starts one run per new file (the default).
	FileEach = "each"
	// FileBatch starts one run for all new files of a check.
	FileBatch = "batch"
)

// Handling of the files already in the folder when the server starts (file triggers).
const (
	// ExistingProcess treats them as new (the default).
	ExistingProcess = "process"
	// ExistingIgnore only starts runs for files that appear or change later.
	ExistingIgnore = "ignore"
)

// Catching up missed times of a cron trigger when the server starts (catchUp).
const (
	// CatchUpNone leaves missed times out (the default).
	CatchUpNone = "none"
	// CatchUpLatest starts one run for the latest missed time.
	CatchUpLatest = "latest"
	// DefaultCatchUpWithin and MaxCatchUpWithin limit how old a missed time may be.
	DefaultCatchUpWithin = 24 * time.Hour
	MaxCatchUpWithin     = 7 * 24 * time.Hour
)

// States of a run that start an after trigger (with.status, ADR 0035).
const (
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// afterStatuses are the states with.status may name, in the order of messages.
var afterStatuses = []string{StatusSucceeded, StatusFailed, StatusCancelled}

// Defaults and limits of file, interval and http triggers.
const (
	DefaultFileInterval = 10 * time.Second
	// DefaultHTTPMaxConcurrent is the most runs of an http trigger at the same time if
	// with.maxConcurrentRuns is not set (R5a): a caller in the network cannot start any number.
	DefaultHTTPMaxConcurrent = 4
	MinTriggerInterval       = time.Second
)

// Trigger is the content of a file <name>.trigger.yaml: it starts a workflow or a pipeline
// automatically, e.g. on a schedule (KONZEPT, chapter 5.3).
type Trigger struct {
	Kind       string `yaml:"kind" json:"kind" doc:"Type of the file" schema:"required,enum=Trigger"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion" doc:"Version of the file format" schema:"required,enum=runnel/v1"`
	// Name comes from the file name (ADR 0032), e.g. nightly for nightly.trigger.yaml.
	Name        string `yaml:"-" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty" doc:"What the trigger starts and why"`
	// Type is cron, interval, file, http, after or mail.
	Type string `yaml:"type" json:"type" doc:"When the trigger starts runs: cron (schedule), interval (fixed time between runs), file (new files in a folder), http (a call to an address), after (another run has ended) or mail (new mails in a mailbox)" schema:"required,enum=cron|interval|file|http|after|mail"`
	// Workflow or Pipeline names what the trigger starts (ADR 0032): exactly one of them,
	// by name (the file name without the ending).
	Workflow string `yaml:"workflow,omitempty" json:"workflow,omitempty" doc:"Workflow to start, by name (its file name without .workflow.yaml); a trigger starts either a workflow or a pipeline" schema:"example=import"`
	Pipeline string `yaml:"pipeline,omitempty" json:"pipeline,omitempty" doc:"Pipeline to start, by name (its file name without .pipeline.yaml); a trigger starts either a workflow or a pipeline" schema:"example=count"`
	// Environment of the runs; empty: the project's default environment.
	Environment string `yaml:"environment,omitempty" json:"environment,omitempty" doc:"Environment of the runs; empty: the default environment of the project" schema:"example=prod"`
	// Params are the parameter values given to the target.
	Params map[string]any `yaml:"params,omitempty" json:"params,omitempty" doc:"Values for the parameters of the target, by name"`
	// Enabled is false to keep the trigger in the project without running it.
	Enabled *bool `yaml:"enabled,omitempty" json:"enabled,omitempty" doc:"false keeps the trigger in the project without starting runs" schema:"default=true"`
	// With holds the settings of the type.
	With TriggerSettings `yaml:"with,omitempty" json:"with,omitzero" doc:"Settings of the trigger type"`

	src      *source
	schedule cron.Schedule
	location *time.Location
	// secrets reads ${secret:…} in the token or HMAC secret of an http trigger (UseSecrets).
	secrets func(store, name string) (string, error)
	// hmac is the checked auth: { hmac: … } of an http trigger (S38d).
	hmac *HMAC
	// targetFile is the file of the target found by ResolveTarget.
	targetFile string
	// sourceFile is the file of the run an after trigger waits for, found by
	// ResolveSource.
	sourceFile string
}

// UseSecrets sets how the trigger reads secrets (ADR 0022): the stores of its
// environment, see SecretLookup.
func (t *Trigger) UseSecrets(lookup func(store, name string) (string, error)) {
	t.secrets = lookup
}

// TriggerSettings are the settings of a trigger under with:, by type.
type TriggerSettings struct {
	// Schedule is a cron expression (minute hour day-of-month month day-of-week), e.g.
	// "0 2 * * 1-5", or @hourly, @daily, @weekly, @monthly, @yearly (cron).
	Schedule string `yaml:"schedule,omitempty" json:"schedule,omitempty" doc:"cron: when to run, as minute hour day-of-month month day-of-week, e.g. 0 2 * * 1-5, or @hourly, @daily, @weekly, @monthly" schema:"example=0 2 * * 1-5,group=When"`
	// Timezone of the schedule, e.g. Europe/Berlin; empty: the time zone of the computer.
	Timezone string `yaml:"timezone,omitempty" json:"timezone,omitempty" doc:"cron: time zone of the schedule, e.g. Europe/Berlin; empty: the time zone of the computer" schema:"example=Europe/Berlin,group=When"`
	// Workflow or Pipeline names the run that starts an after trigger, by name (ADR
	// 0035): exactly one of them.
	Workflow string `yaml:"workflow,omitempty" json:"workflow,omitempty" doc:"after: start when a run of this workflow has ended, by name; either a workflow or a pipeline" schema:"example=import,group=When"`
	Pipeline string `yaml:"pipeline,omitempty" json:"pipeline,omitempty" doc:"after: start when a run of this pipeline has ended, by name; either a workflow or a pipeline" schema:"example=count,group=When"`
	// Status lists the states of the ended run that start the trigger (after):
	// succeeded, failed, cancelled; empty: succeeded.
	Status []string `yaml:"status,omitempty" json:"status,omitempty" doc:"after: the states of the ended run that start the trigger: succeeded, failed, cancelled; empty: succeeded" schema:"enum=succeeded|failed|cancelled,group=When"`

	// Overlap decides what happens while the previous run of the trigger still runs:
	// skip (default) or allow.
	Overlap string `yaml:"overlap,omitempty" json:"overlap,omitempty" doc:"cron, interval, file, after, mail: what happens while the previous run still runs: skip it or allow another run" schema:"enum=skip|allow,default=skip,group=More"`
	// CatchUp is none (default) or latest: when the server starts, one run for the latest
	// time missed since the last run of the trigger in the run history (S37b).
	CatchUp string `yaml:"catchUp,omitempty" json:"catchUp,omitempty" doc:"cron: what happens to times missed while the server was not running: none leaves them out, latest starts one run for the latest missed time when the server starts (needs the run history)" schema:"enum=none|latest,default=none,group=More"`
	// CatchUpWithin is how old a missed time may be to be caught up (default 24h, at
	// most 168h).
	CatchUpWithin Duration `yaml:"catchUpWithin,omitempty" json:"catchUpWithin,omitempty" doc:"cron: with catchUp: latest, how old a missed time may be at most; older ones are left out (at most 168h)" schema:"format=runnel-duration,default=24h,group=More"`

	// Every is the time between two runs (interval), e.g. 15m.
	Every Duration `yaml:"every,omitempty" json:"every,omitempty" doc:"interval: time between two runs, e.g. 15m" schema:"format=runnel-duration,example=15m,group=When"`

	// Folder is the folder to watch (file), relative to the project or absolute (also
	// UNC); "folder" as in file.list (ADR 0025, R5a).
	Folder string `yaml:"folder,omitempty" json:"folder,omitempty" doc:"file: folder to watch, relative to the project folder or absolute (also UNC); a folder where many files stay belongs outside the project folder; mail: folder of the mailbox, also one in another, e.g. INBOX/Invoices" schema:"example=inbox,group=When"`
	// Path is the path of the address with placeholders (http).
	Path string `yaml:"path,omitempty" json:"path,omitempty" doc:"http: path of the address with placeholders, e.g. /api/customers/{id}" schema:"example=/api/customers/{id},group=When"`
	// Pattern selects files by name, e.g. "*.csv" (file; default "*"); case is ignored.
	Pattern string `yaml:"pattern,omitempty" json:"pattern,omitempty" doc:"file: names of the files, e.g. *.csv; upper and lower case are ignored" schema:"default=*,group=When"`
	// Interval is the time between two looks into the folder (file; default 10s).
	Interval Duration `yaml:"interval,omitempty" json:"interval,omitempty" doc:"file, mail: time between two looks into the folder; mail: at least 10s" schema:"format=runnel-duration,default=10s,group=When"`
	// Param is the parameter of the target that receives the path of the file (each) or
	// the paths of the files as a JSON list (batch).
	Param string `yaml:"param,omitempty" json:"param,omitempty" doc:"file: parameter of the target that gets the path of the file (each) or the paths as a JSON list (batch)" schema:"example=FILE,group=Files"`
	// Mode is each (one run per file, default) or batch (one run for all new files).
	Mode string `yaml:"mode,omitempty" json:"mode,omitempty" doc:"file: one run per new file (each) or one run for all new files of a look (batch)" schema:"enum=each|batch,default=each,group=Files"`
	// Existing is process (default) or ignore: files already there when the server starts.
	Existing string `yaml:"existing,omitempty" json:"existing,omitempty" doc:"file: what happens to files already in the folder when the server starts: process them or ignore them" schema:"enum=process|ignore,default=process,group=Files"`

	// The fields of mail triggers (S102a, ADR 0037); folder, interval and overlap are above.
	Connection  string `yaml:"connection,omitempty" json:"connection,omitempty" doc:"mail: connection of the mailbox, of type imap or m365, by name; may be a variable, e.g. ${MAILBOX}" schema:"connection=imap|m365,example=invoices,group=When"`
	From        string `yaml:"from,omitempty" json:"from,omitempty" doc:"mail: only mails from this address, or from a domain with @example.com. A filter, no protection: anyone can forge a sender" schema:"example=@example.com,group=When"`
	Subject     string `yaml:"subject,omitempty" json:"subject,omitempty" doc:"mail: only mails with this text in the subject, ignoring case" schema:"example=Invoice,group=When"`
	Attachments string `yaml:"attachments,omitempty" json:"attachments,omitempty" doc:"mail: only mails with an attachment whose name matches, with wildcards, e.g. *.pdf" schema:"example=*.pdf,group=When"`
	After       string `yaml:"after,omitempty" json:"after,omitempty" doc:"mail: what happens to a mail after a successful run: move it to moveTo, or mark it as read. With read, a mail someone opens first is never processed" schema:"enum=move|read,default=move,group=Mails"`
	MoveTo      string `yaml:"moveTo,omitempty" json:"moveTo,omitempty" doc:"mail: folder for mails that are done; it must exist (required with after: move)" schema:"example=Done,group=Mails"`
	// Retry tries a mail again whose run failed; FailedTo is where it goes after that.
	Retry    *TriggerRetry `yaml:"retry,omitempty" json:"retry,omitempty" doc:"mail: runs for a mail when they fail, e.g. { attempts: 3, backoff: 5m } with strategy fixed or exponential" schema:"group=Mails"`
	FailedTo string        `yaml:"failedTo,omitempty" json:"failedTo,omitempty" doc:"mail: folder for mails whose last attempt failed; it must exist. Without it they stay, and are left out until the server starts again" schema:"example=Failed,group=Mails"`

	// Method is the HTTP method (http): GET, POST, PUT, PATCH or DELETE. Path (above) is
	// the URL path with placeholders, e.g. /api/customers/{id}.
	Method string `yaml:"method,omitempty" json:"method,omitempty" doc:"http: HTTP method of the calls (required for http)" schema:"enum=GET|POST|PUT|PATCH|DELETE,group=When"`
	// Auth is none, { token: "${env:NAME}" } or { hmac: { … } } (http).
	Auth any `yaml:"auth,omitempty" json:"auth,omitempty" doc:"http: none, a token the caller sends as Authorization: Bearer, e.g. { token: \"${secret:import-token}\" } or { token: \"${env:IMPORT_TOKEN}\" }, or a signature of the body in a header, e.g. { hmac: { secret: \"${secret:github-webhook}\", header: X-Hub-Signature-256, prefix: sha256= } } with algorithm (sha256, sha512), encoding (hex, base64), key, payload and timestamp" schema:"group=Sign-in"`
	// Response is accepted (default: 202 with the run id at once) or run (the caller
	// waits for the answer of the run, at most timeout).
	Response string `yaml:"response,omitempty" json:"response,omitempty" doc:"http: answer at once with 202 and the run id (accepted), or wait for the answer of the run (run)" schema:"enum=accepted|run,default=accepted,group=Answer"`
	// MaxConcurrentRuns limits the running runs of the trigger (http; nil: 4, 0: no own
	// limit, only if set; R5a), see HTTPMaxConcurrent. Named like settings.maxConcurrentRuns
	// of the project (R5b, before: maxConcurrent).
	MaxConcurrentRuns *int `yaml:"maxConcurrentRuns,omitempty" json:"maxConcurrentRuns,omitempty" doc:"http: most runs of this trigger at the same time; a request beyond it gets 429. 0: no own limit (only the limits of the project)" schema:"default=4,group=Answer"`
	// Timeout is how long the caller waits with response: run (default 30s). History
	// is all, errors or none: which runs are kept when they have ended.
	Timeout Duration `yaml:"timeout,omitempty" json:"timeout,omitempty" doc:"http: how long the caller waits for the answer with response: run" schema:"format=runnel-duration,default=30s,group=More"`
	History string   `yaml:"history,omitempty" json:"history,omitempty" doc:"Which ended runs are kept in the run history and the list of runs: all, errors (only failed ones) or none; empty: all, for http with response: run only errors" schema:"enum=all|errors|none,group=More"`
}

// EveryValue returns the time between two runs of an interval trigger.
func (t *Trigger) EveryValue() time.Duration {
	d, _ := t.With.Every.Value()
	return d
}

// PollInterval returns the time between two looks into the folder of a file or mail trigger.
func (t *Trigger) PollInterval() time.Duration {
	d, _ := t.With.Interval.Value()
	if d == 0 && t.Type == TriggerMail {
		return DefaultMailInterval
	}
	if d == 0 {
		return DefaultFileInterval
	}
	return d
}

// HTTPMaxConcurrent returns the most runs of an http trigger at the same time: with.maxConcurrentRuns,
// DefaultHTTPMaxConcurrent if it is not set; 0 means no own limit.
func (t *Trigger) HTTPMaxConcurrent() int {
	if t.With.MaxConcurrentRuns == nil {
		return DefaultHTTPMaxConcurrent
	}
	return *t.With.MaxConcurrentRuns
}

// FileMode returns each or batch.
func (t *Trigger) FileMode() string {
	if t.With.Mode == "" {
		return FileEach
	}
	return t.With.Mode
}

// FilePattern returns the pattern of a file trigger, * if not given.
func (t *Trigger) FilePattern() string {
	if t.With.Pattern == "" {
		return "*"
	}
	return t.With.Pattern
}

// Folder returns the folder of a file trigger: absolute, or relative to projectDir.
func (t *Trigger) Folder(projectDir string) string {
	p := filepath.FromSlash(t.With.Folder)
	if filepath.IsAbs(p) || strings.HasPrefix(t.With.Folder, `\\`) {
		return p
	}
	return filepath.Join(projectDir, p)
}

// IsEnabled reports whether the trigger starts runs.
func (t *Trigger) IsEnabled() bool { return t.Enabled == nil || *t.Enabled }

// OverlapMode returns the overlap mode, skip if not given.
func (t *Trigger) OverlapMode() string {
	if t.With.Overlap == "" {
		return OverlapSkip
	}
	return t.With.Overlap
}

// CatchUpMode returns none or latest (catchUp of a cron trigger).
func (t *Trigger) CatchUpMode() string {
	if t.With.CatchUp == "" {
		return CatchUpNone
	}
	return t.With.CatchUp
}

// CatchUpWindow returns how old a missed time may be to be caught up.
func (t *Trigger) CatchUpWindow() time.Duration {
	d, _ := t.With.CatchUpWithin.Value()
	if d == 0 {
		return DefaultCatchUpWithin
	}
	return d
}

// File returns the name of the trigger file as given to ParseTrigger.
func (t *Trigger) File() string { return t.src.name }

// Next returns the first time of the schedule after the given one: the next time of
// the cron schedule in the time zone of the trigger, or one interval later (interval).
// It is zero for file and mail triggers (they start runs when something arrives) and for triggers
// without a valid schedule.
func (t *Trigger) Next(after time.Time) time.Time {
	switch {
	case t.Type == TriggerInterval && t.EveryValue() > 0:
		return after.Add(t.EveryValue())
	case t.schedule == nil:
		return time.Time{}
	}
	return t.schedule.Next(after.In(t.location))
}

// ErrorAt creates an error located at a YAML path of the trigger file.
func (t *Trigger) ErrorAt(path, format string, args ...any) *Error {
	return t.src.errorf(path, format, args...)
}

// WarningAt creates a warning located at a YAML path of the trigger file.
func (t *Trigger) WarningAt(path, format string, args ...any) *Error {
	return t.src.warnf(path, format, args...)
}

// LoadTrigger reads and parses a trigger file.
func LoadTrigger(path string) (*Trigger, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseTrigger(filepath.ToSlash(path), data)
}

// ParseTrigger parses a trigger from YAML and checks its fields; name is used in
// messages. References to other files (target, environment, parameters) are checked
// with the project (triggers.CheckTrigger).
func ParseTrigger(name string, data []byte) (*Trigger, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	t := &Trigger{src: src}
	if err := src.decodeBlock(t); err != nil {
		if es, ok := errors.AsType[Errors](err); ok {
			src.hintUnknown(es, "target", targetHint(src))
		}
		return nil, err
	}
	if err := t.validate(); err != nil {
		return nil, err
	}
	return t, nil
}

// targetHint tells what replaces the field target (ADR 0032): workflow: or pipeline:
// with the name, taken from the path if it is one.
func targetHint(src *source) string {
	const hint = "name what to start with workflow: <name> or pipeline: <name>"
	n, ok := valueOf(entries(unwrap(src.body)), "target").(*ast.StringNode)
	if !ok {
		return hint
	}
	kind := KindOf(n.Value)
	if (kind != KindWorkflow && kind != KindPipeline) || !ValidName(NameOf(n.Value)) {
		return hint
	}
	return fmt.Sprintf("name what to start by name instead of the path: %s: %s", strings.ToLower(kind), NameOf(n.Value))
}

// checkTarget checks that the trigger names exactly one workflow or pipeline, by name.
func (t *Trigger) checkTarget() Errors {
	switch {
	case t.Workflow == "" && t.Pipeline == "":
		return Errors{t.src.errorf("$", "missing the workflow or pipeline to start: give workflow: <name> or pipeline: <name>")}
	case t.Workflow != "" && t.Pipeline != "":
		return Errors{t.src.errorf("$.pipeline", "a trigger starts either a workflow or a pipeline, not both; remove workflow or pipeline")}
	}
	kind, name := t.Target()
	if msg := CheckRefName(kind, name); msg != "" {
		return Errors{t.src.errorf(t.TargetField(), "%s", msg)}
	}
	return nil
}

// Target returns the kind (Workflow or Pipeline) and the name of what the trigger
// starts; Workflow if it names none.
func (t *Trigger) Target() (kind, name string) {
	if t.Pipeline != "" && t.Workflow == "" {
		return KindPipeline, t.Pipeline
	}
	return KindWorkflow, t.Workflow
}

// TargetField returns the YAML path of the field that names the target: $.workflow or
// $.pipeline.
func (t *Trigger) TargetField() string {
	kind, _ := t.Target()
	return "$." + KindWord(kind)
}

// TargetText describes the target for messages, e.g. "workflow import".
func (t *Trigger) TargetText() string {
	kind, name := t.Target()
	return KindWord(kind) + " " + name
}

// ResolveTarget finds the file of the target among the building blocks of the project
// and keeps it for TargetFile. The error is located at the field that names it.
func (t *Trigger) ResolveTarget(b *Blocks) (Block, error) {
	kind, name := t.Target()
	x, err := b.Resolve(kind, name)
	if err != nil {
		t.targetFile = ""
		return Block{}, t.ErrorAt(t.TargetField(), "%v", err)
	}
	t.targetFile = x.Path
	return x, nil
}

// TargetFile returns the file of the target found by ResolveTarget, relative to the
// project with "/"; "" if it was not found (yet).
func (t *Trigger) TargetFile() string { return t.targetFile }

// cronParser reads the five fields of standard cron and the descriptors (@daily …).
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

func (t *Trigger) validate() error {
	s := t.src
	errs := checkHeader(s, t.Kind, KindTrigger, t.APIVersion)
	var nameErrs Errors
	t.Name, nameErrs = blockName(s, KindTrigger)
	errs = append(errs, nameErrs...)
	switch {
	case slices.Contains(triggerTypes, t.Type):
	case t.Type == "":
		errs = append(errs, s.errorf("$", `missing required field "type" (expected %s)`, triggerTypeList()))
	default:
		errs = append(errs, s.errorf("$.type", "unknown trigger type %q (expected %s)", t.Type, triggerTypeList()))
	}
	errs = append(errs, t.checkTarget()...)
	for _, key := range slices.Sorted(maps.Keys(t.Params)) {
		v, ok := t.Params[key].(string)
		switch {
		case !ok || !expr.Contains(v):
		case t.Type != TriggerAfter && t.Type != TriggerMail:
			errs = append(errs, s.errorf(keyPath("$.params", key), "parameter %s: expressions {{ … }} are only supported in after triggers (trigger.run) and mail triggers (trigger.mail); use a fixed value or ${…}", key))
		default:
			// The data of the run or mail that started them (ADR 0035, 0037).
			if err := expr.Check(v, expr.TriggerParamRoots); err != nil {
				errs = append(errs, s.errorf(keyPath("$.params", key), "parameter %s: %v", key, err))
			}
		}
	}
	switch t.Type {
	case TriggerCron:
		errs = append(errs, t.checkCron()...)
	case TriggerInterval:
		errs = append(errs, t.checkInterval()...)
	case TriggerFile:
		errs = append(errs, t.checkFile()...)
	case TriggerHTTP:
		errs = append(errs, t.checkHTTP()...)
	case TriggerAfter:
		errs = append(errs, t.checkAfter()...)
	case TriggerMail:
		errs = append(errs, t.checkMail()...)
	}
	if slices.Contains(fieldsOf[t.Type], "overlap") {
		errs = append(errs, t.checkOverlap()...)
	}
	switch t.With.History {
	case "", HistoryAll, HistoryErrors, HistoryNone:
	default:
		errs = append(errs, s.errorf("$.with.history", "invalid history %q (expected all, errors or none)", t.With.History))
	}
	if fieldsOf[t.Type] != nil {
		errs = append(errs, t.unusedFields()...)
	}
	// Secrets only as the token or HMAC secret of an http trigger (ADR 0022); its store
	// is checked against the project (triggers.CheckTrigger).
	errs = append(errs, checkSecrets(s, func(path string) bool { return path == "$.with.auth.token" || path == "$.with.auth.hmac.secret" }, nil)...)
	return errs.errOrNil()
}

// fieldsOf are the fields under with: each type uses.
var fieldsOf = map[string][]string{
	TriggerCron:     {"schedule", "timezone", "overlap", "catchUp", "catchUpWithin", "history"},
	TriggerInterval: {"every", "overlap", "history"},
	TriggerFile:     {"folder", "pattern", "interval", "param", "mode", "existing", "overlap", "history"},
	TriggerHTTP:     {"method", "path", "auth", "response", "timeout", "maxConcurrentRuns", "history"},
	TriggerAfter:    {"workflow", "pipeline", "status", "overlap", "history"},
	TriggerMail:     {"connection", "folder", "from", "subject", "attachments", "interval", "after", "moveTo", "retry", "failedTo", "overlap", "history"},
}

// TriggerFields returns the fields under with: a trigger type uses, e.g. schedule,
// timezone and overlap for cron; nil for an unknown type.
func TriggerFields(typ string) []string { return slices.Clone(fieldsOf[typ]) }

// unusedFields reports fields under with: that the type does not use, e.g. schedule in
// an interval trigger, so that a mistake does not go unnoticed.
func (t *Trigger) unusedFields() Errors {
	set := map[string]bool{
		"schedule": t.With.Schedule != "", "timezone": t.With.Timezone != "", "overlap": t.With.Overlap != "",
		"every": t.With.Every != "", "folder": t.With.Folder != "", "path": t.With.Path != "", "pattern": t.With.Pattern != "",
		"interval": t.With.Interval != "", "param": t.With.Param != "", "mode": t.With.Mode != "", "existing": t.With.Existing != "",
		"method": t.With.Method != "", "auth": t.With.Auth != nil, "response": t.With.Response != "", "maxConcurrentRuns": t.With.MaxConcurrentRuns != nil,
		"timeout": t.With.Timeout != "", "history": t.With.History != "",
		"catchUp": t.With.CatchUp != "", "catchUpWithin": t.With.CatchUpWithin != "",
		"workflow": t.With.Workflow != "", "pipeline": t.With.Pipeline != "", "status": t.With.Status != nil,
		"connection": t.With.Connection != "", "from": t.With.From != "", "subject": t.With.Subject != "", "attachments": t.With.Attachments != "",
		"after": t.With.After != "", "moveTo": t.With.MoveTo != "", "retry": t.With.Retry != nil, "failedTo": t.With.FailedTo != "",
	}
	var errs Errors
	for _, f := range slices.Sorted(maps.Keys(set)) {
		if set[f] && !slices.Contains(fieldsOf[t.Type], f) {
			errs = append(errs, t.src.errorf("$.with."+f, "%s is not used by %s triggers (fields: %s)", f, t.Type, strings.Join(fieldsOf[t.Type], ", ")))
		}
	}
	return errs
}

func (t *Trigger) checkOverlap() Errors {
	switch t.With.Overlap {
	case "", OverlapSkip, OverlapAllow:
		return nil
	case OverlapQueue:
		return Errors{t.src.errorf("$.with.overlap", "overlap: queue is not supported yet (the run queue is in the backlog); use skip or allow")}
	}
	return Errors{t.src.errorf("$.with.overlap", "invalid overlap %q (expected skip or allow)", t.With.Overlap)}
}

// checkDuration checks a duration of with: that must be at least MinTriggerInterval.
func (t *Trigger) checkDuration(field string, d Duration, required bool) Errors {
	if d == "" {
		if required {
			return Errors{t.src.errorf("$.with", "missing required field %q (e.g. 15m)", field)}
		}
		return nil
	}
	v, err := d.Value()
	if err != nil {
		return Errors{t.src.errorf("$.with."+field, "%s: %v", field, err)}
	}
	if v < MinTriggerInterval {
		return Errors{t.src.errorf("$.with."+field, "%s must be at least %s", field, MinTriggerInterval)}
	}
	return nil
}

func (t *Trigger) checkInterval() Errors {
	return t.checkDuration("every", t.With.Every, true)
}

func (t *Trigger) checkFile() Errors {
	s, w := t.src, t.With
	var errs Errors
	if strings.TrimSpace(w.Folder) == "" {
		errs = append(errs, s.errorf("$.with", `missing required field "folder" (the folder to watch, relative to the project or absolute)`))
	}
	if _, err := filepath.Match(strings.ToLower(t.FilePattern()), ""); err != nil {
		errs = append(errs, s.errorf("$.with.pattern", "invalid pattern %q (e.g. *.csv or orders-*.txt)", w.Pattern))
	} else if strings.ContainsAny(w.Pattern, `/\`) {
		errs = append(errs, s.errorf("$.with.pattern", "pattern %q matches file names only; put the folder into folder", w.Pattern))
	}
	errs = append(errs, t.checkDuration("interval", w.Interval, false)...)
	if w.Param == "" {
		errs = append(errs, s.errorf("$.with", `missing required field "param" (the parameter of the target that gets the path of the file)`))
	}
	switch w.Mode {
	case "", FileEach, FileBatch:
	default:
		errs = append(errs, s.errorf("$.with.mode", "invalid mode %q (expected each or batch)", w.Mode))
	}
	switch w.Existing {
	case "", ExistingProcess, ExistingIgnore:
	default:
		errs = append(errs, s.errorf("$.with.existing", "invalid existing %q (expected process or ignore)", w.Existing))
	}
	return errs
}

func (t *Trigger) checkCron() Errors {
	s, w := t.src, t.With
	var errs Errors
	t.location = time.Local
	if w.Timezone != "" {
		loc, err := time.LoadLocation(w.Timezone)
		if err != nil {
			errs = append(errs, s.errorf("$.with.timezone", "unknown time zone %q (e.g. Europe/Berlin or UTC)", w.Timezone))
		} else {
			t.location = loc
		}
	}
	switch w.CatchUp {
	case "", CatchUpNone, CatchUpLatest:
	default:
		errs = append(errs, s.errorf("$.with.catchUp", "invalid catchUp %q (expected none or latest)", w.CatchUp))
	}
	errs = append(errs, t.checkDuration("catchUpWithin", w.CatchUpWithin, false)...)
	if v, err := w.CatchUpWithin.Value(); err == nil && v > MaxCatchUpWithin {
		errs = append(errs, s.errorf("$.with.catchUpWithin", "catchUpWithin must be at most 168h (7 days)"))
	}
	switch spec := strings.TrimSpace(w.Schedule); {
	case spec == "":
		errs = append(errs, s.errorf("$.with", `missing required field "schedule" (a cron expression, e.g. "0 2 * * 1-5")`))
	case strings.HasPrefix(spec, "@every"):
		errs = append(errs, s.errorf("$.with.schedule", "@every is not a schedule; repeating at a fixed interval follows with type interval (roadmap S38)"))
	case strings.HasPrefix(spec, "TZ=") || strings.HasPrefix(spec, "CRON_TZ="):
		errs = append(errs, s.errorf("$.with.schedule", "set the time zone with timezone: instead of in the schedule"))
	default:
		schedule, err := cronParser.Parse(spec)
		if err != nil {
			errs = append(errs, s.errorf("$.with.schedule", "invalid schedule %q: %s (expected minute hour day-of-month month day-of-week, e.g. \"0 2 * * 1-5\")", spec, cronError(err)))
		} else {
			t.schedule = schedule
		}
	}
	return errs
}

// cronError shortens the messages of the cron library.
func cronError(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "failed to parse") {
		msg = msg[i+2:]
	}
	return msg
}

// LoadTriggers reads the trigger files of a project (*.trigger.yaml anywhere in it,
// ADR 0032), sorted by path. Files with problems are left out; their problems are
// returned as Errors, as are trigger names used more than once.
func LoadTriggers(projectDir string) ([]*Trigger, error) {
	blocks, err := ScanProject(projectDir)
	if err != nil {
		return nil, err
	}
	return blocks.LoadTriggers()
}

// LoadTriggers reads the trigger files of the directory, see LoadTriggers.
func (b *Blocks) LoadTriggers() ([]*Trigger, error) {
	out, errs, err := readBlocks(b, KindTrigger, ParseTrigger)
	if err != nil {
		return nil, err
	}
	out, conflicts := checkRoutes(out)
	errs = append(errs, conflicts...)
	return out, errs.errOrNil()
}

// TriggerProjectDir returns the project folder of a trigger file (*.trigger.yaml): the
// nearest folder above it with a project.yaml. ok is false for other files.
func TriggerProjectDir(file string) (dir string, ok bool) {
	if KindOf(file) != KindTrigger {
		return "", false
	}
	// The folders as given first, so that a relative path gives a relative folder (as
	// shown in messages), then above them.
	for d := filepath.Dir(file); ; {
		if info, err := os.Stat(filepath.Join(d, ProjectFile)); err == nil && !info.IsDir() {
			return d, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	dir, ok, err := FindProjectDir(filepath.Dir(file))
	if err != nil || !ok {
		return "", false
	}
	return dir, true
}

// Describe tells when a trigger starts runs, e.g. "0 2 * * 1-5 (Europe/Berlin)",
// "every 15m", "new *.csv in inbox" or "after workflow import (succeeded)".
func (t *Trigger) Describe() string {
	switch t.Type {
	case TriggerCron:
		return fmt.Sprintf("%s (%s)", t.With.Schedule, t.location)
	case TriggerInterval:
		return "every " + string(t.With.Every)
	case TriggerFile:
		return fmt.Sprintf("new %s in %s", t.FilePattern(), t.With.Folder)
	case TriggerHTTP:
		return t.HTTPMethod() + " " + t.With.Path
	case TriggerAfter:
		return t.SourceText() + " (" + strings.Join(t.AfterStatuses(), ", ") + ")"
	case TriggerMail:
		return fmt.Sprintf("new mails in %s (%s)", t.MailFolder(), t.With.Connection)
	}
	return t.Type
}
