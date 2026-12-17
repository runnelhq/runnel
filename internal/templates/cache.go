package templates

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// The cache in the data folder of the user (ADR 0030, section 4):
//
//	index.json   the last index.json read
//	index.meta   address, ETag and time of the last check (JSON)
//	files/<sha>  files of templates by their SHA-256
//
// A cache of another address is not used. Files are checked against their SHA-256
// when read, so a damaged cache is fetched again.
type cache struct {
	dir string // empty: no cache on disk
}

type meta struct {
	URL     string    `json:"url"`
	ETag    string    `json:"etag,omitempty"`
	Checked time.Time `json:"checked"`
}

// loadIndex returns the cached index.json of the address base; nil without one.
func (c cache) loadIndex(base string) ([]byte, meta, error) {
	if c.dir == "" {
		return nil, meta{}, nil
	}
	raw, err := readSmall(filepath.Join(c.dir, "index.meta"), 4096)
	if errors.Is(err, os.ErrNotExist) {
		return nil, meta{}, nil
	} else if err != nil {
		return nil, meta{}, err
	}
	var m meta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, meta{}, errors.New("index.meta is damaged")
	}
	if m.URL != base {
		return nil, meta{}, nil // the cache of another address
	}
	data, err := readSmall(filepath.Join(c.dir, "index.json"), MaxIndex)
	if errors.Is(err, os.ErrNotExist) {
		return nil, meta{}, nil
	}
	return data, m, err
}

// saveIndex keeps index.json (nil: only the meta data, after 304).
func (c cache) saveIndex(data []byte, m meta) error {
	if c.dir == "" {
		return nil
	}
	if data != nil {
		if err := writeAtomic(c.dir, "index.json", data); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeAtomic(c.dir, "index.meta", raw)
}

// loadFile returns a cached file with that SHA-256; nil if there is none or it differs.
func (c cache) loadFile(sum string) []byte {
	if c.dir == "" || !shaPattern.MatchString(sum) {
		return nil
	}
	data, err := readSmall(filepath.Join(c.dir, "files", sum), MaxFile)
	if err != nil || hashOf(data) != sum {
		return nil
	}
	return data
}

func (c cache) saveFile(sum string, data []byte) error {
	if c.dir == "" || !shaPattern.MatchString(sum) {
		return nil
	}
	return writeAtomic(filepath.Join(c.dir, "files"), sum, data)
}

func hashOf(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// readSmall reads a file of at most limit bytes.
func readSmall(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > limit || !info.Mode().IsRegular() {
		return nil, errors.New("not a cache file: " + path)
	}
	return os.ReadFile(path)
}

// writeAtomic writes a file through a temporary file in the same folder.
func writeAtomic(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
