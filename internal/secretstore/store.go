// Package secretstore is the local secret store (ADR 0022, S39d): the source "local" of
// ${secret:local/NAME}. Values belong to one project and lie outside of it, in one file
// per project in the data folder of the account: %LOCALAPPDATA%\runnel\secrets for the
// user (elsewhere <config>/runnel/secrets), %ProgramData%\runnel\secrets for the Windows
// service. Each value is encrypted with AES-256-GCM; the associated data binds it to the
// project and its name, so that values cannot be swapped between names or projects. The
// key comes from RUNNEL_MASTER_KEY or, on Windows, is a random key protected by DPAPI.
package secretstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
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
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/filelock"
	"github.com/runnelhq/runnel/internal/vars"
)

// Limits of the store.
const (
	// MaxValue is the largest value of a secret (e.g. a PFX file as base64).
	MaxValue = 1 << 20
	// maxFile is the largest file of a project that is read.
	maxFile = 32 << 20
	// fileVersion is the version of the file format.
	fileVersion = 1
)

// Store is the local secret store of one account: a folder with one file per project.
type Store struct {
	// Dir holds the files of the projects and, with DPAPI, the protected key.
	Dir string
	// Machine protects the key with DPAPI for the computer instead of the user: the
	// store of the Windows service, written by administrators and read by the service
	// account; the permissions of Dir protect it.
	Machine bool
}

// Info describes a secret without its value.
type Info struct {
	Name    string
	Updated time.Time
}

// file is the format of the file of a project. Names and times are plain text; each value
// is encrypted on its own with a fresh nonce.
type file struct {
	Version int              `json:"version"`
	Project string           `json:"project"`
	KeyID   string           `json:"keyId,omitempty"`
	Secrets map[string]entry `json:"secrets"`
}

type entry struct {
	Nonce   []byte    `json:"nonce"`
	Value   []byte    `json:"value"`
	Updated time.Time `json:"updated"`
}

// Source returns the local secret store of the account the program reads secrets for:
// User for "runnel run", "runnel serve" and the other commands, the store of the
// service for the Windows service. As model.LocalSecrets it opens the store at each
// read, so that an error (e.g. no folder for the store) is returned when a secret is
// read, not when the program starts.
type Source func() (*Store, error)

// Get reads a value from the store of src, like Store.Get.
func (src Source) Get(projectDir, name string) (string, bool, error) {
	s, err := src()
	if err != nil {
		return "", false, err
	}
	return s.Get(projectDir, name)
}

// Has tells whether the store of src holds a value, like Store.Has.
func (src Source) Has(projectDir, name string) (bool, error) {
	s, err := src()
	if err != nil {
		return false, err
	}
	return s.Has(projectDir, name)
}

// Fixed is the Source that always returns s, e.g. the store of the service.
func Fixed(s *Store) Source {
	return func() (*Store, error) { return s, nil }
}

// User returns the store of the user: %LOCALAPPDATA%\runnel\secrets on Windows (not
// roaming), elsewhere <config>/runnel/secrets ($XDG_CONFIG_HOME or ~/.config).
func User() (*Store, error) {
	var base string
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		var err error
		if base, err = os.UserConfigDir(); err != nil {
			return nil, fmt.Errorf("no folder for the local secret store: %w", err)
		}
	}
	return &Store{Dir: filepath.Join(base, "runnel", "secrets")}, nil
}

// projectKey is the absolute, cleaned project folder; on Windows in lower case.
func projectKey(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	key := filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key) // C:\Data and c:\data are the same folder
	}
	return key, nil
}

// path returns the file of a project: the name of its folder and 16 hex digits of a
// SHA-256 over its key (like the run history, ADR 0026).
func (s *Store) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	name := filepath.Base(key)
	if name == "" || name == "." || name == string(filepath.Separator) || strings.HasSuffix(name, ":") || strings.HasSuffix(name, `\`) {
		name = "project"
	}
	return filepath.Join(s.Dir, name+"-"+hex.EncodeToString(sum[:8])+".json")
}

// decodeFile reads the file of a project and checks its form.
func decodeFile(data []byte) (*file, error) {
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("not a file of the local secret store: %w", err)
	}
	if f.Version != fileVersion {
		return nil, fmt.Errorf("version %d of the local secret store is not supported (expected %d; written by another version of Runnel?)", f.Version, fileVersion)
	}
	if f.Project == "" {
		return nil, errors.New("not a file of the local secret store: no project")
	}
	for name, e := range f.Secrets {
		if !vars.ValidSecretName(name) {
			return nil, fmt.Errorf("invalid secret name %q in the local secret store", name)
		}
		if len(e.Nonce) != nonceSize || len(e.Value) < tagSize {
			return nil, fmt.Errorf("secret %q in the local secret store is damaged", name)
		}
	}
	if f.Secrets == nil {
		f.Secrets = map[string]entry{}
	}
	return &f, nil
}

// read returns the file of a project; a missing file has no secrets.
func (s *Store) read(key string) (*file, string, error) {
	path := s.path(key)
	empty := &file{Version: fileVersion, Project: key, Secrets: map[string]entry{}}
	var fh *os.File
	err := filelock.Retry(func() (err error) {
		fh, err = os.Open(path) //nolint:gosec // path in the store
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return empty, path, nil
	}
	if err != nil {
		return nil, path, err
	}
	defer func() { _ = fh.Close() }()
	data, err := io.ReadAll(io.LimitReader(fh, maxFile+1))
	if err != nil {
		return nil, path, err
	}
	if len(data) > maxFile {
		return nil, path, fmt.Errorf("%s is larger than %d MB", path, maxFile>>20)
	}
	f, err := decodeFile(data)
	if err != nil {
		return nil, path, fmt.Errorf("%s: %w", path, err)
	}
	if f.Project != key {
		return nil, path, fmt.Errorf("%s belongs to the project %s, not %s", path, f.Project, key)
	}
	return f, path, nil
}

// write replaces the file of a project via a temporary file, so that a reader never sees
// half of it; only the account may read it (0600; on Windows the permissions of the
// folder: the user profile, or the protected folder of the service). Callers hold the lock
// of the file (update).
func write(path string, f *file) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return filelock.Replace(path, ".secrets-*.tmp", append(data, '\n'))
}

// update reads, changes and writes the file of a project under its lock (<file>.lock), so
// that concurrent changes from several processes (console, editor, service) never undo
// each other. change reports whether the file is to be written. Readers need no lock:
// the file is only ever replaced as a whole.
func (s *Store) update(key string, change func(f *file) (bool, error)) error {
	path := s.path(key)
	unlock, err := lock(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	f, _, err := s.read(key)
	if err != nil {
		return err
	}
	if ok, err := change(f); err != nil || !ok {
		return err
	}
	return write(path, f)
}

// List returns the secrets of a project, sorted by name; it needs no key.
func (s *Store) List(projectDir string) ([]Info, error) {
	key, err := projectKey(projectDir)
	if err != nil {
		return nil, err
	}
	f, _, err := s.read(key)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(f.Secrets))
	for name, e := range f.Secrets {
		out = append(out, Info{Name: name, Updated: e.Updated})
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Has reports whether a secret of a project is set; it needs no key.
func (s *Store) Has(projectDir, name string) (bool, error) {
	key, err := projectKey(projectDir)
	if err != nil {
		return false, err
	}
	f, _, err := s.read(key)
	if err != nil {
		return false, err
	}
	_, ok := f.Secrets[name]
	return ok, nil
}

// Get returns the value of a secret of a project; ok is false if it is not set. Errors
// never contain a value.
func (s *Store) Get(projectDir, name string) (value string, ok bool, err error) {
	key, err := projectKey(projectDir)
	if err != nil {
		return "", false, err
	}
	f, _, err := s.read(key)
	if err != nil {
		return "", false, err
	}
	e, ok := f.Secrets[name]
	if !ok {
		return "", false, nil
	}
	k, err := s.key(false)
	if err != nil {
		return "", false, err
	}
	if f.KeyID != k.id {
		return "", false, ErrOtherKey
	}
	gcm, err := newGCM(k.enc)
	if err != nil {
		return "", false, err
	}
	plain, err := gcm.Open(nil, e.Nonce, e.Value, aad(key, name))
	if err != nil {
		return "", false, fmt.Errorf("secret %q cannot be decrypted: the file of the local secret store was changed or damaged", name)
	}
	return string(plain), true, nil
}

// ErrOtherKey is returned when the secrets of a project were stored with another key.
var ErrOtherKey = errors.New("the secrets of this project were stored with another key (was RUNNEL_MASTER_KEY set, changed or removed, or are they from another account?)")

// Set stores the value of a secret of a project (replacing an earlier one).
func (s *Store) Set(projectDir, name, value string, now time.Time) error {
	_, err := s.put(projectDir, name, value, now, true)
	return err
}

// SetNew stores the value of a secret of a project unless it is set already; false if it
// was. The check and the write are one step under the lock of the store.
func (s *Store) SetNew(projectDir, name, value string, now time.Time) (bool, error) {
	return s.put(projectDir, name, value, now, false)
}

func (s *Store) put(projectDir, name, value string, now time.Time, replace bool) (bool, error) {
	if !vars.ValidSecretName(name) {
		return false, fmt.Errorf("invalid secret name %q (letters, digits, ., - and _)", name)
	}
	if len(value) > MaxValue {
		return false, fmt.Errorf("the value is larger than %d MB", MaxValue>>20)
	}
	key, err := projectKey(projectDir)
	if err != nil {
		return false, err
	}
	k, err := s.key(true)
	if err != nil {
		return false, err
	}
	gcm, err := newGCM(k.enc)
	if err != nil {
		return false, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return false, err
	}
	sealed := gcm.Seal(nil, nonce, []byte(value), aad(key, name))
	written := false
	err = s.update(key, func(f *file) (bool, error) {
		if _, exists := f.Secrets[name]; exists && !replace {
			return false, nil
		}
		if len(f.Secrets) > 0 && f.KeyID != k.id {
			return false, ErrOtherKey
		}
		f.KeyID = k.id
		f.Secrets[name] = entry{Nonce: nonce, Value: sealed, Updated: now.UTC()}
		written = true
		return true, nil
	})
	return written, err
}

// Delete removes a secret of a project; false if it was not set. It needs no key.
func (s *Store) Delete(projectDir, name string) (bool, error) {
	key, err := projectKey(projectDir)
	if err != nil {
		return false, err
	}
	// Nothing to delete needs no lock: no lock file (and no folder) is made for it.
	if f, _, err := s.read(key); err != nil {
		return false, err
	} else if _, ok := f.Secrets[name]; !ok {
		return false, nil
	}
	deleted := false
	err = s.update(key, func(f *file) (bool, error) {
		if _, deleted = f.Secrets[name]; deleted {
			delete(f.Secrets, name)
		}
		return deleted, nil
	})
	return deleted, err
}

const (
	nonceSize = 12
	tagSize   = 16
)

// aad binds a value to the project and the name of the secret.
func aad(project, name string) []byte {
	return []byte("runnel secret v1\x00" + project + "\x00" + name)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
