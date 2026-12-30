package mail

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/atomicfile"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/paths"
)

const (
	defaultMaxAttachment = 25 << 20
	maxNumber            = 10000 // for ifExists: rename
)

// mail.save-attachments saves the attachments of a mail from mail.list into a folder
// (S101b1). The names come from the sender, so they are made safe first. Each file is
// written to a temporary file and renamed when complete. The mail stays unread. Output: the
// paths of the saved files.
var saveAttachmentsDefinition = action.Definition{
	Type:        "mail.save-attachments",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Save Attachments",
	Description: "Saves the attachments of a mail from mail.list into a folder; the mail stays unread",
	Example:     "connection: invoices\nmessage: \"{{ params.MAIL }}\"\npattern: \"*.pdf\"\ntarget: inbox/\nifExists: rename\n",
	Config:      saveAttachmentsAction{},
	New:         newSaveAttachments,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "Paths of the saved files, without skipped ones; empty if no attachment matches"}},
		Errors: "Fails when the mail is gone (deleted, with imap also moved, since mail.list), the connection fails, an attachment is larger than maxSize or damaged, " +
			"and with ifExists: fail (the default) when a file exists, checked before anything is saved. Files saved before a failure stay; no half file remains.",
		Limits: []string{
			"maxSize limits each attachment (default 25MB), timeout all together (default 10m).",
			"Names of files come from the sender: paths are removed, characters and names Windows does not allow are replaced, long names are cut to 200 bytes.",
			"Files with the same name in one mail are numbered: invoice.pdf, invoice (2).pdf.",
			"Attached mails are saved as .eml; winmail.dat and encrypted mails are not unpacked.",
			"Links to files in the cloud (m365) are not loaded; the log names them.",
		},
	},
}

type saveAttachmentsAction struct {
	Connection string `json:"connection" doc:"Connection of the mailbox (the name of a file <name>.connection.yaml)" schema:"required,connection=imap|m365,example=invoices"`
	Message    string `json:"message" doc:"The mail: the id from the output of mail.list" schema:"required,example={{ row.id }}"`
	Pattern    string `json:"pattern" doc:"Only attachments whose name matches, with wildcards and ignoring case, e.g. *.pdf" schema:"default=*,example=*.pdf"`
	Target     string `json:"target" doc:"Folder for the files, relative to the project folder or absolute; created if missing. Files that are kept belong outside the project folder: an absolute or UNC path, best in a variable per environment, e.g. ${ARCHIVE}/invoices" schema:"required,example=inbox/,path"`
	IfExists   string `json:"ifExists" doc:"If a file with the name exists: replace it, skip the attachment (it is not in the output), fail before anything is saved, or rename: save it under the next free name, e.g. invoice (2).pdf" schema:"enum=replace|skip|fail|rename,default=fail"`
	Inline     bool   `json:"inline" doc:"Also save pictures inside the text, e.g. logos in signatures" schema:"default=false"`
	MaxSize    string `json:"maxSize" doc:"Largest attachment to save, e.g. 500KB or 100MB; a larger one fails the action" schema:"default=25MB"`
	Timeout    string `json:"timeout" doc:"Longest time for all attachments of the mail, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newSaveAttachments(with map[string]any) (action.Action, error) {
	a := &saveAttachmentsAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	check := *a
	check.Pattern, check.IfExists, check.MaxSize = fixed(a.Pattern), fixed(a.IfExists), fixed(a.MaxSize)
	if _, _, err := check.options(); err != nil {
		return nil, err
	}
	_, err := timeoutOf(fixed(a.Timeout))
	return a, err
}

// options reads the pattern (in lower case) and the largest size, and checks ifExists.
func (a *saveAttachmentsAction) options() (pattern string, maxSize int64, err error) {
	pattern = cmp.Or(strings.ToLower(strings.TrimSpace(a.Pattern)), "*")
	if _, err := path.Match(pattern, ""); err != nil {
		return "", 0, fmt.Errorf("pattern: invalid wildcard pattern %q", a.Pattern)
	}
	switch a.IfExists {
	case "", "replace", "skip", "fail", "rename":
	default:
		return "", 0, fmt.Errorf("invalid ifExists %q (expected replace, skip, fail or rename)", a.IfExists)
	}
	maxSize, err = format.ParseSize("maxSize", a.MaxSize, defaultMaxAttachment)
	return pattern, maxSize, err
}

func (a *saveAttachmentsAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	pattern, maxSize, err := a.options()
	if err != nil {
		return action.Result{}, err
	}
	timeout, err := timeoutOf(a.Timeout)
	if err != nil {
		return action.Result{}, err
	}
	if strings.TrimSpace(a.Target) == "" {
		return action.Result{}, errors.New("no target given")
	}
	s := &saver{dir: paths.Resolve(ctx, a.Target), ifExists: cmp.Or(a.IfExists, "fail"), maxSize: maxSize, saved: []any{}}
	err = withMailbox(ctx, ec, a.Connection, timeout, "saving the attachments", func(ctx context.Context, box mailbox) error {
		all, err := box.files(ctx, strings.TrimSpace(a.Message), a.Inline)
		if err != nil {
			return err
		}
		return s.save(ctx, ec, all, pattern)
	})
	return action.Result{Output: s.saved}, err
}

// saver writes the attachments of one mail into a folder.
type saver struct {
	dir      string
	ifExists string
	maxSize  int64
	saved    []any
}

func (s *saver) save(ctx context.Context, ec *action.ExecContext, all []mailFile, pattern string) error {
	var files []mailFile
	var names []string
	used := map[string]bool{}
	for _, f := range all {
		if !matchName(pattern, f.name) {
			continue
		}
		if f.link {
			ec.Logf(slog.LevelWarn, "%q is a link to a file in the cloud, not an attachment: not saved", headerText(f.name))
			continue
		}
		name := fileName(f.name)
		if s.ifExists != "rename" { // there, the file saved before gives the next number
			for n := 2; used[strings.ToLower(name)]; n++ { // Windows ignores the case of names
				name = numberedName(fileName(f.name), n)
			}
		}
		used[strings.ToLower(name)] = true
		if _, err := s.free(name, f.name); err != nil && !errors.Is(err, errSkip) {
			return err
		}
		files, names = append(files, f), append(names, name)
	}
	if len(files) > 0 {
		if err := os.MkdirAll(s.dir, 0o755); err != nil { //nolint:gosec // like the folders of the file actions
			return fmt.Errorf("cannot create folder %q: %w", s.dir, reason(err))
		}
	}
	for i, f := range files {
		p, err := s.write(ctx, f, names[i])
		if errors.Is(err, errSkip) {
			ec.Logf(slog.LevelDebug, "skipped %q: it exists", names[i])
			continue
		}
		if err != nil {
			return err
		}
		ec.Logf(slog.LevelDebug, "saved %s", p)
		s.saved = append(s.saved, p)
	}
	ec.Logf(slog.LevelInfo, "saved %d of %d %s of the mail to %s", len(s.saved), len(all), plural(len(all), "attachment"), s.dir)
	return nil
}

// errSkip says that a file exists and stays (ifExists: skip).
var errSkip = errors.New("skipped")

// free returns the path for a file, by ifExists. given is the name of the attachment.
func (s *saver) free(name, given string) (string, error) {
	p := filepath.Join(s.dir, name)
	for n := 2; ; n++ {
		info, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return p, nil
		case err != nil:
			return "", fmt.Errorf("cannot save %q: %w", given, reason(err))
		case s.ifExists == "rename":
			if n > maxNumber {
				return "", fmt.Errorf("cannot save %q: %q and %d numbered files exist", given, name, maxNumber-1)
			}
			p = filepath.Join(s.dir, numberedName(name, n))
		case info.IsDir():
			return "", fmt.Errorf("cannot save %q: %q exists as a folder", given, p)
		case s.ifExists == "skip":
			return "", errSkip
		case s.ifExists == "replace":
			return p, nil
		default:
			return "", fmt.Errorf("cannot save %q: %q already exists (set ifExists: rename, replace or skip)", given, p)
		}
	}
}

// placing makes finding a free name and taking it one step: mails are often processed in
// parallel, and their attachments have the same names.
var placing sync.Mutex

// write loads an attachment into a temporary file and gives it its name.
func (s *saver) write(ctx context.Context, f mailFile, name string) (string, error) {
	if s.ifExists == "skip" {
		if _, err := s.free(name, f.name); err != nil {
			return "", err // not loaded for nothing
		}
	}
	tmp, err := atomicfile.Create(filepath.Join(s.dir, name))
	if err != nil {
		return "", fmt.Errorf("cannot write to %q: %w", s.dir, reason(err))
	}
	defer tmp.Discard()
	limited := &limitWriter{w: tmp, left: s.maxSize}
	if err := f.load(ctx, limited, s.maxSize); err != nil {
		if limited.exceeded {
			return "", fmt.Errorf("cannot save %q: it is larger than maxSize (%s)", f.name, sizeText(s.maxSize))
		}
		return "", err
	}
	placing.Lock()
	defer placing.Unlock()
	p, err := s.free(name, f.name)
	if err != nil {
		return "", err
	}
	if err := tmp.CommitAs(p); err != nil {
		return "", fmt.Errorf("cannot write %q: %w", p, reason(err))
	}
	return p, nil
}

// limitWriter ends with an error after left bytes.
type limitWriter struct {
	w        io.Writer
	left     int64
	exceeded bool
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > l.left {
		l.exceeded = true
		return 0, errors.New("too large")
	}
	l.left -= int64(len(p))
	return l.w.Write(p)
}

// sizeText writes a size as in the field maxSize.
func sizeText(n int64) string {
	for _, u := range []struct {
		suffix string
		factor int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if n%u.factor == 0 {
			return fmt.Sprintf("%d%s", n/u.factor, u.suffix)
		}
	}
	return fmt.Sprintf("%dB", n)
}

// reason is the reason of an error of package os without the path, which the message names.
func reason(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Err
	}
	if e, ok := errors.AsType[*os.LinkError](err); ok {
		return e.Err
	}
	return err
}
