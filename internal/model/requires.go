package model

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/runnelhq/runnel/internal/version"
)

// requires in plugin files and project.yaml (ADR 0029, section 7; S88, S89): the oldest
// Runnel a plugin or project works with, as
// ">=MAJOR.MINOR" or ">=MAJOR.MINOR.PATCH". Newer majors are told apart by the protocol
// version of the handshake, so there is no upper bound.
var (
	requiresPattern = regexp.MustCompile(`^>=\s*(\d+)\.(\d+)(?:\.(\d+))?$`)
	// releasePattern reads the version of a release build ("v1.2.0", "v1.2.0-rc.1") and of a
	// build between releases ("v1.2.0-rc.1-12-g0fce864"); a pre-release counts as its version.
	releasePattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:[-+].*)?$`)
)

// runnelVersion returns the version of the running Runnel; a variable for tests.
var runnelVersion = func() string { return version.Version }

// semver is a version without pre-release, compared part by part.
type semver [3]int

func (v semver) less(w semver) bool {
	for i := range v {
		if v[i] != w[i] {
			return v[i] < w[i]
		}
	}
	return false
}

func (v semver) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// parseSemver reads the numbers matched by a pattern; a missing patch is 0.
func parseSemver(m []string) semver {
	var v semver
	for i, s := range m[1:4] {
		if s != "" {
			n, err := strconv.Atoi(s)
			if err != nil { // more digits than an int holds
				n = int(^uint(0) >> 1)
			}
			v[i] = n
		}
	}
	return v
}

// checkRequires checks requires against the running Runnel: an error if it is older, a
// warning if its version is unknown (a development build), since then nothing is checked.
// what names the file in messages, e.g. `plugin "iban"`.
func checkRequires(src *source, requires, what string) Errors {
	if requires == "" {
		return nil
	}
	m := requiresPattern.FindStringSubmatch(requires)
	if m == nil {
		return Errors{src.errorf("$.requires", `invalid requires %q (expected the oldest Runnel it works with, e.g. ">=1.2")`, requires)}
	}
	need := parseSemver(m)
	running := runnelVersion()
	r := releasePattern.FindStringSubmatch(running)
	if r == nil {
		return Errors{src.warnf("$.requires", "%s needs Runnel %s or newer; not checked, this is a development build (%s)", what, need, running)}
	}
	if parseSemver(r).less(need) {
		return Errors{src.errorf("$.requires", "%s needs Runnel %s or newer (this is %s)", what, need, running)}
	}
	return nil
}

// RequiresFor returns requires for a new project made by Runnel of version v (e.g.
// "v1.2.3" gives ">=1.2"); empty for a development build.
func RequiresFor(v string) string {
	r := releasePattern.FindStringSubmatch(v)
	if r == nil {
		return ""
	}
	n := parseSemver(r)
	return fmt.Sprintf(">=%d.%d", n[0], n[1])
}
