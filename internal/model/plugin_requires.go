package model

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/runnelhq/runnel/internal/version"
)

// requires in plugin.yaml (ADR 0029, section 7): the oldest Runnel a plugin works with, as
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
func (p *Plugin) checkRequires() Errors {
	if p.Requires == "" {
		return nil
	}
	m := requiresPattern.FindStringSubmatch(p.Requires)
	if m == nil {
		return Errors{p.src.errorf("$.requires", `invalid requires %q (expected the oldest Runnel the plugin works with, e.g. ">=1.2")`, p.Requires)}
	}
	need := parseSemver(m)
	running := runnelVersion()
	r := releasePattern.FindStringSubmatch(running)
	if r == nil {
		return Errors{p.src.warnf("$.requires", "plugin %q needs Runnel %s or newer; not checked, this is a development build (%s)", p.Name, need, running)}
	}
	if parseSemver(r).less(need) {
		return Errors{p.src.errorf("$.requires", "plugin %q needs Runnel %s or newer (this is %s)", p.Name, need, running)}
	}
	return nil
}
