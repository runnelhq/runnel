package version

import (
	"regexp"
	"strconv"
	"strings"
)

// Number is a version of Semantic Versioning: major, minor, patch and the identifiers of
// a pre-release.
type Number struct {
	num [3]int
	pre []string
}

var (
	numberPattern = regexp.MustCompile(`^v?(\d{1,9})\.(\d{1,9})\.(\d{1,9})(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	// describeSuffix is what git describe adds to a build between releases.
	describeSuffix = regexp.MustCompile(`-\d+-g[0-9a-f]+$`)
)

const dirtySuffix = "-dirty" // git describe --dirty: built with local changes

// Parse reads a version such as v1.3.0 or 1.3.0-rc.1.
func Parse(s string) (Number, bool) {
	m := numberPattern.FindStringSubmatch(s)
	if m == nil {
		return Number{}, false
	}
	var v Number
	for i := range v.num {
		v.num[i], _ = strconv.Atoi(m[i+1])
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, true
}

// ParseBuild reads the version of a build of Runnel; for a build between two releases
// that is the release before it. It returns false for a build without a version (dev).
func ParseBuild(s string) (Number, bool) {
	return Parse(describeSuffix.ReplaceAllString(s, ""))
}

// ParseRelease reads the version of a release build. It returns false for every other
// build: without a version (dev), between two releases or with local changes.
func ParseRelease(s string) (Number, bool) {
	if strings.HasSuffix(s, dirtySuffix) || describeSuffix.MatchString(s) {
		return Number{}, false
	}
	return Parse(s)
}

// Major returns the major version.
func (v Number) Major() int { return v.num[0] }

// Prerelease reports whether v is a pre-release, e.g. 1.3.0-rc.1.
func (v Number) Prerelease() bool { return len(v.pre) > 0 }

// Less compares like Semantic Versioning: a pre-release is older than its release,
// identifiers of digits compare as numbers and are older than others.
func (v Number) Less(w Number) bool {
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
