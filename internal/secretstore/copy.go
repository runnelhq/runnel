package secretstore

import (
	"fmt"
	"time"
)

// States of a secret after Copy.
const (
	Copied  = "copied"  // written to the target store
	Skipped = "skipped" // already set in the target store (without overwrite)
	Missing = "missing" // not set in the source store
)

// CopyResult is the outcome of Copy for one secret.
type CopyResult struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// Copy copies secrets of a project from src to dst (S122: from the store of the user to
// that of the Windows service): each value is decrypted with the key of src and encrypted
// anew with the key of dst, bound to the project and its name. Without names it copies
// every secret set in src. A secret already set in dst is skipped unless overwrite is
// set. Values stay in memory; errors never contain one. On an error, the results so far
// are returned with it.
func Copy(src, dst *Store, projectDir string, names []string, overwrite bool, now time.Time) ([]CopyResult, error) {
	if names == nil {
		list, err := src.List(projectDir)
		if err != nil {
			return nil, err
		}
		for _, s := range list {
			names = append(names, s.Name)
		}
	}
	out := make([]CopyResult, 0, len(names))
	for _, name := range names {
		value, ok, err := src.Get(projectDir, name)
		if err != nil {
			return out, fmt.Errorf("secret %s: %w", name, err)
		}
		if !ok {
			out = append(out, CopyResult{Name: name, State: Missing})
			continue
		}
		written := true
		if overwrite {
			err = dst.Set(projectDir, name, value, now)
		} else {
			written, err = dst.SetNew(projectDir, name, value, now)
		}
		if err != nil {
			return out, fmt.Errorf("secret %s: %w", name, err)
		}
		state := Copied
		if !written {
			state = Skipped
		}
		out = append(out, CopyResult{Name: name, State: state})
	}
	return out, nil
}
