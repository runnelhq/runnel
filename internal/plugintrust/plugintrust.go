// Package plugintrust keeps the approvals of plugins (ADR 0019, Nachtrag 2026-11-22):
// a plugin of a project starts only if it is approved on this computer for this project,
// with a SHA-256 over the content of its folder. Approvals never lie in the project (a
// project from elsewhere could bring them along): those of the user in the configuration
// folder, those of the Windows service in %ProgramData%\runnel\trust, writable only by
// administrators.
package plugintrust

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/filelock"
)

// Limits of the folder of a plugin for the hash; beyond them it is not loaded.
const (
	MaxBytes = 1 << 30 // 1 GB
	MaxFiles = 10000
)

// State of the approval of a plugin.
type State string

// States of an approval.
const (
	Trusted    State = "trusted"
	Changed    State = "changed" // approved, but files of the plugin changed since
	NotTrusted State = "not trusted"
)

// Status is the approval of a plugin as Check finds it.
type Status struct {
	State State
	// Hash of the folder of the plugin now.
	Hash string
	// Service is set if the approval is that of the service.
	Service bool
}

// Entry is one approval in a file of approvals.
type Entry struct {
	Project string    `json:"project"`
	Plugin  string    `json:"plugin"`
	Version string    `json:"version,omitempty"`
	Hash    string    `json:"hash"`
	Trusted time.Time `json:"trusted"`
}

type fileFormat struct {
	Version int     `json:"version"`
	Plugins []Entry `json:"plugins"`
}

// Store names the files of approvals: that of the user and, on Windows, that of the service.
type Store struct {
	User    string
	Service string
}

// DefaultStore returns the files of approvals of this computer: <config>/runnel/trusted-plugins.json
// of the user (os.UserConfigDir, %AppData% on Windows) and serviceDir/plugins.json, if set.
func DefaultStore(serviceDir string) (Store, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return Store{}, fmt.Errorf("no configuration folder for the approvals of plugins: %w", err)
	}
	s := Store{User: filepath.Join(cfg, "runnel", "trusted-plugins.json")}
	if serviceDir != "" {
		s.Service = filepath.Join(serviceDir, "plugins.json")
	}
	return s, nil
}

// Hash returns the SHA-256 over the content of the folder of a plugin: the relative paths
// (with "/") and contents of all files, sorted. Links and other special files are
// refused, as are folders beyond MaxBytes or MaxFiles.
func Hash(dir string) (string, error) {
	// Within an os.Root, so that no link swapped in while hashing leads out of the folder.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	h := sha256.New()
	var files int
	var size int64
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is a link or a special file; plugins may only contain files and folders", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if files++; files > MaxFiles {
			return fmt.Errorf("the plugin has more than %d files", MaxFiles)
		}
		if size += info.Size(); size > MaxBytes {
			return fmt.Errorf("the plugin is larger than %d MB", MaxBytes>>20)
		}
		f, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		// Path and length before the content, so that files cannot be cut differently.
		_, _ = io.WriteString(h, rel+"\x00"+strconv.FormatInt(info.Size(), 10)+"\x00")
		n, err := io.Copy(h, f)
		if err == nil && n != info.Size() {
			err = fmt.Errorf("%s changed while it was read", rel)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// projectKey is the absolute, cleaned project folder; on Windows compared without case.
func projectKey(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func sameProject(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// read returns the approvals of a file; a missing file has none.
func read(path string) ([]Entry, error) {
	if path == "" {
		return nil, nil
	}
	var data []byte
	err := filelock.Retry(func() (err error) {
		data, err = os.ReadFile(path)
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f fileFormat
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", path, err)
	}
	return f.Plugins, nil
}

// write replaces a file of approvals (via a temporary file, so that a reader never sees half of it).
func write(path string, entries []Entry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(fileFormat{Version: 1, Plugins: entries}, "", "  ")
	if err != nil {
		return err
	}
	return filelock.Replace(path, ".plugins-*.json", append(data, '\n'))
}

// update reads, changes and writes a file of approvals under its lock (<file>.lock), so
// that approvals given at the same time (console, editor) never undo each other.
func update(path string, change func([]Entry) ([]Entry, bool)) error {
	unlock, err := filelock.Lock(path+".lock", filelock.DefaultWait)
	if errors.Is(err, filelock.ErrBusy) {
		return errors.New("the approvals of plugins are in use by another process; try again")
	}
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := read(path)
	if err != nil {
		return err
	}
	if entries, ok := change(entries); ok {
		return write(path, entries)
	}
	return nil
}

// Check returns the approval of the plugin name with the folder pluginDir in a project.
func (s Store) Check(projectDir, name, pluginDir string) (Status, error) {
	hash, err := Hash(pluginDir)
	if err != nil {
		return Status{}, err
	}
	key, err := projectKey(projectDir)
	if err != nil {
		return Status{}, err
	}
	st := Status{State: NotTrusted, Hash: hash}
	for _, f := range []struct {
		path    string
		service bool
	}{{s.User, false}, {s.Service, true}} {
		entries, err := read(f.path)
		if err != nil {
			return Status{}, err
		}
		for _, e := range entries {
			if e.Plugin != name || !sameProject(e.Project, key) {
				continue
			}
			if e.Hash == hash {
				return Status{State: Trusted, Hash: hash, Service: f.service}, nil
			}
			st.State = Changed
		}
	}
	return st, nil
}

// Trust approves a plugin with its current hash, for the user or (service) for the
// Windows service; an earlier approval of it is replaced.
func (s Store) Trust(projectDir, name, version, hash string, service bool, now time.Time) error {
	path, err := s.file(service)
	if err != nil {
		return err
	}
	key, err := projectKey(projectDir)
	if err != nil {
		return err
	}
	return update(path, func(entries []Entry) ([]Entry, bool) {
		entries = slices.DeleteFunc(entries, func(e Entry) bool { return e.Plugin == name && sameProject(e.Project, key) })
		return append(entries, Entry{Project: key, Plugin: name, Version: version, Hash: hash, Trusted: now.UTC()}), true
	})
}

// Untrust removes the approval of a plugin; false if there was none.
func (s Store) Untrust(projectDir, name string, service bool) (bool, error) {
	path, err := s.file(service)
	if err != nil {
		return false, err
	}
	key, err := projectKey(projectDir)
	if err != nil {
		return false, err
	}
	given := func(e Entry) bool { return e.Plugin == name && sameProject(e.Project, key) }
	// Without an approval nothing is written, also no lock.
	if entries, err := read(path); err != nil || !slices.ContainsFunc(entries, given) {
		return false, err
	}
	removed := false
	err = update(path, func(entries []Entry) ([]Entry, bool) {
		n := len(entries)
		entries = slices.DeleteFunc(entries, given)
		removed = len(entries) < n
		return entries, removed
	})
	return removed && err == nil, err
}

func (s Store) file(service bool) (string, error) {
	if !service {
		return s.User, nil
	}
	if s.Service == "" {
		return "", errors.New("approvals for the service exist only on Windows")
	}
	return s.Service, nil
}

// Approvals returns the approvals of a plugin of a project as they are stored, for the
// user and for the Windows service; nil where there is none (S52a). Whether they match the
// files of the plugin now tells Check.
func (s Store) Approvals(projectDir, name string) (user, service *Entry, err error) {
	key, err := projectKey(projectDir)
	if err != nil {
		return nil, nil, err
	}
	find := func(path string) (*Entry, error) {
		entries, err := read(path)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Plugin == name && sameProject(e.Project, key) {
				return &e, nil
			}
		}
		return nil, nil
	}
	if user, err = find(s.User); err != nil {
		return nil, nil, err
	}
	service, err = find(s.Service)
	return user, service, err
}

// Size returns the number of files and bytes in the folder of a plugin (as the hash
// counts them), e.g. to show before trusting it.
func Size(dir string) (files int, bytes int64, err error) {
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}
