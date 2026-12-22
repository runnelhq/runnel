package secretstore

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/runnelhq/runnel/internal/filelock"
)

// MasterKeyEnv is the environment variable with the key of the store: 32 random bytes in
// base64. If it is set, it is used instead of DPAPI (on Windows too, e.g. in a container).
const MasterKeyEnv = "RUNNEL_MASTER_KEY"

// keyFile is the file with the key protected by DPAPI, one per store.
const keyFile = "key.dpapi"

// keys are the keys derived from the key of the store: one encrypts, the other names it
// in the files (keyId), so that a different key is reported as such.
type keys struct {
	enc []byte
	id  string
}

func derive(master []byte) keys {
	mac := func(label string) []byte {
		h := hmac.New(sha256.New, master)
		h.Write([]byte("runnel secret store v1: " + label))
		return h.Sum(nil)
	}
	return keys{enc: mac("encryption"), id: hex.EncodeToString(mac("key id")[:8])}
}

// ErrNoKey is returned on systems without DPAPI when RUNNEL_MASTER_KEY is not set.
var ErrNoKey = errors.New("the local secret store needs a key on this system: set " + MasterKeyEnv +
	" to 32 random bytes in base64 (e.g. from \"openssl rand -base64 32\")")

// ErrInvalidKey matches the errors of an invalid RUNNEL_MASTER_KEY (errors.Is); their
// messages say what is wrong, never the value.
var ErrInvalidKey = errors.New("invalid " + MasterKeyEnv)

// keyError is an error of ParseMasterKey; it matches ErrInvalidKey.
type keyError struct{ msg string }

func (e keyError) Error() string        { return e.msg }
func (e keyError) Is(target error) bool { return target == ErrInvalidKey }

// ParseMasterKey reads the value of RUNNEL_MASTER_KEY: exactly 32 bytes in base64
// (standard or URL alphabet, with or without padding). The error never contains the value.
func ParseMasterKey(text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if k, err := enc.DecodeString(text); err == nil {
			if len(k) != 32 {
				return nil, keyError{fmt.Sprintf("%s must be 32 bytes in base64, not %d (e.g. from \"openssl rand -base64 32\")", MasterKeyEnv, len(k))}
			}
			if weakKey(k) {
				return nil, keyError{fmt.Sprintf("%s is not random (all bytes are the same); create one with \"openssl rand -base64 32\"", MasterKeyEnv)}
			}
			return k, nil
		}
	}
	return nil, keyError{fmt.Sprintf("%s is not valid base64; it must be 32 random bytes in base64 (e.g. from \"openssl rand -base64 32\")", MasterKeyEnv)}
}

// weakKey reports keys made of one repeated byte (e.g. all zeros), a sign of a placeholder.
func weakKey(k []byte) bool {
	for _, b := range k[1:] {
		if b != k[0] {
			return false
		}
	}
	return true
}

// key returns the keys of the store: from RUNNEL_MASTER_KEY, else from the key file
// protected by DPAPI, which create makes on first use.
func (s *Store) key(create bool) (keys, error) {
	if text := os.Getenv(MasterKeyEnv); text != "" {
		k, err := ParseMasterKey(text)
		if err != nil {
			return keys{}, err
		}
		return derive(k), nil
	}
	if !dpapiAvailable {
		return keys{}, ErrNoKey
	}
	path := filepath.Join(s.Dir, keyFile)
	var blob []byte
	err := filelock.Retry(func() (err error) {
		blob, err = os.ReadFile(path) //nolint:gosec // path in the store
		return err
	})
	if errors.Is(err, fs.ErrNotExist) && create {
		if blob, err = createOnce(path, s.newKey); err != nil {
			return keys{}, err
		}
	}
	if err != nil {
		return keys{}, fmt.Errorf("cannot read the key of the local secret store: %w", err)
	}
	k, err := unprotect(blob, s.Machine)
	if err == nil && len(k) != 32 {
		err = errors.New("not a key")
	}
	if err != nil {
		return keys{}, fmt.Errorf("cannot decrypt the key of the local secret store %s (DPAPI; was it made by another account or on another computer?): %w", path, err)
	}
	return derive(k), nil
}

// newKey makes a random key protected by DPAPI, the content of a new key file; createOnce
// stores it, unless another process stored its key meanwhile: then that one is used.
func (s *Store) newKey() ([]byte, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	blob, err := protect(k, s.Machine)
	if err != nil {
		return nil, fmt.Errorf("cannot protect the key of the local secret store (DPAPI): %w", err)
	}
	return blob, nil
}
