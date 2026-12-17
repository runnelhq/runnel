package templates

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Limits of the catalog (ADR 0030, section 3 and "Sicherheit"); the catalog checks
// the same limits.
const (
	// Format is the format of index.json this Runnel reads.
	Format = 1
	// MaxIndex is the largest index.json.
	MaxIndex = 256 << 10
	// MaxFile is the largest file of a template.
	MaxFile = 1 << 20
	// MaxFiles is the largest number of files of a template.
	MaxFiles = 50
	// MaxTemplate is the largest sum of the files of a template.
	MaxTemplate = 4 << 20
	// MaxTemplates is the largest number of templates in index.json.
	MaxTemplates = 200
)

// Index is index.json of the catalog.
type Index struct {
	Format    int     `json:"format"`
	Templates []Entry `json:"templates"`
}

// Entry is a template in index.json.
type Entry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
	MinVersion  string `json:"minVersion"`
	Files       []File `json:"files"`
}

// File is a file of a template: its path in the template's folder, size and SHA-256.
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Template files every template has besides the files under files/.
const (
	templateFile = "template.yaml"
	recipeFile   = "recipe.md"
	filesDir     = "files/"
)

var (
	// errFormat: index.json has a format this Runnel does not know.
	errFormat = errors.New("the catalog has a newer format")
	// idPattern is the rule for ids and names: lower-case letters, digits and single
	// dashes, starting with a letter.
	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	shaPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	partPattern = regexp.MustCompile(`^(?:[A-Za-z0-9._-]|\{name\})+$`)
)

// parseIndex reads index.json; errFormat for an unknown format. Templates with errors
// are left for check.
func parseIndex(data []byte) (*Index, error) {
	if len(data) > MaxIndex {
		return nil, fmt.Errorf("index.json is larger than %d KiB", MaxIndex>>10)
	}
	var head struct {
		Format json.RawMessage `json:"format"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("index.json: %w", err)
	}
	if f, err := strconv.Atoi(string(bytes.TrimSpace(head.Format))); err != nil || f != Format {
		return nil, errFormat
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("index.json: %w", err)
	}
	if len(idx.Templates) > MaxTemplates {
		return nil, fmt.Errorf("index.json lists %d templates, more than %d", len(idx.Templates), MaxTemplates)
	}
	return &idx, nil
}

// errNotOffered is returned by check for templates Runnel does not offer by rule
// (environments, ADR 0030 Nachtrag "Lösungen"); they are not reported as errors.
var errNotOffered = errors.New("not offered")

// check returns why an entry cannot be offered.
func (e *Entry) check() error {
	if len(e.ID) > 40 || !idPattern.MatchString(e.ID) {
		return fmt.Errorf("invalid id %q", e.ID)
	}
	switch e.Kind {
	case "workflow", "pipeline", "solution":
	default:
		return fmt.Errorf("unknown kind %q", e.Kind)
	}
	if strings.TrimSpace(e.Name) == "" {
		return errors.New("no name")
	}
	if _, ok := parseVersion(e.MinVersion); !ok {
		return fmt.Errorf("invalid minVersion %q", e.MinVersion)
	}
	return e.checkFiles()
}

func (e *Entry) checkFiles() error {
	if len(e.Files) > MaxFiles {
		return fmt.Errorf("%d files, more than %d", len(e.Files), MaxFiles)
	}
	seen := map[string]bool{}
	var total int64
	for _, f := range e.Files {
		if err := checkPath(f.Path); err != nil {
			return err
		}
		if f.Path != templateFile && f.Path != recipeFile && !strings.HasPrefix(f.Path, filesDir) {
			return fmt.Errorf("file %q is not template.yaml, recipe.md or under files/", f.Path)
		}
		key := strings.ToLower(f.Path)
		if seen[key] {
			return fmt.Errorf("file %q is listed twice", f.Path)
		}
		seen[key] = true
		if f.Size < 0 || f.Size > MaxFile {
			return fmt.Errorf("file %q has %d bytes, more than %d KiB", f.Path, f.Size, MaxFile>>10)
		}
		if !shaPattern.MatchString(f.SHA256) {
			return fmt.Errorf("file %q has an invalid sha256", f.Path)
		}
		total += f.Size
	}
	if !seen[templateFile] || !seen[recipeFile] {
		return errors.New("template.yaml or recipe.md is missing")
	}
	if total > MaxTemplate {
		return fmt.Errorf("the files have %d bytes, more than %d MiB", total, MaxTemplate>>20)
	}
	for _, f := range e.Files {
		if strings.HasSuffix(f.Path, ".environment.yaml") || strings.HasSuffix(f.Path, ".environment.yml") {
			return errNotOffered
		}
	}
	return nil
}

// checkPath checks a path of a template: relative with "/", without "..", ".", hidden
// parts, drives or ":", with letters, digits, ".", "_", "-" and {name} only; the
// endings .yaml, .yml, .md and .js (only under scripts/).
func checkPath(p string) error {
	if p == "" || len(p) > 255 {
		return fmt.Errorf("invalid path %q", p)
	}
	for part := range strings.SplitSeq(p, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") || !partPattern.MatchString(part) {
			return fmt.Errorf("invalid path %q", p)
		}
	}
	switch {
	case strings.HasSuffix(p, ".yaml"), strings.HasSuffix(p, ".yml"), strings.HasSuffix(p, ".md"):
		return nil
	case strings.HasSuffix(p, ".js"):
		if strings.HasPrefix(p, filesDir+"scripts/") || strings.HasPrefix(p, "scripts/") {
			return nil
		}
		return fmt.Errorf("script %q is not under scripts/", p)
	}
	return fmt.Errorf("file %q has an ending that is not allowed (.yaml, .yml, .md, .js)", p)
}

// version is a version as major, minor, patch and pre-release identifiers.
type version struct {
	num [3]int
	pre []string
}

var (
	versionPattern = regexp.MustCompile(`^v?(\d{1,9})\.(\d{1,9})\.(\d{1,9})(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	// describeSuffix is what git describe adds to a build between releases.
	describeSuffix = regexp.MustCompile(`-\d+-g[0-9a-f]+$`)
)

func parseVersion(s string) (version, bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range v.num {
		v.num[i], _ = strconv.Atoi(m[i+1])
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, true
}

// less compares like Semantic Versioning: a pre-release is older than its release,
// identifiers of digits compare as numbers and are older than others.
func (v version) less(w version) bool {
	for i := range v.num {
		if v.num[i] != w.num[i] {
			return v.num[i] < w.num[i]
		}
	}
	switch {
	case len(v.pre) == 0:
		return false
	case len(w.pre) == 0:
		return true
	}
	for i := 0; i < len(v.pre) && i < len(w.pre); i++ {
		if c := comparePre(v.pre[i], w.pre[i]); c != 0 {
			return c < 0
		}
	}
	return len(v.pre) < len(w.pre)
}

func comparePre(a, b string) int {
	na, errA := strconv.Atoi(a)
	nb, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return na - nb
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
}

// supports reports whether Runnel of version running knows what a template with
// minVersion needs. A development build (no release version) supports all.
func supports(running, minVersion string) bool {
	r, ok := parseVersion(describeSuffix.ReplaceAllString(running, ""))
	if !ok {
		return true
	}
	need, ok := parseVersion(minVersion)
	return ok && !r.less(need)
}
