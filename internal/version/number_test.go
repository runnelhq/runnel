package version

import "testing"

func TestNumberLess(t *testing.T) {
	// Each version is older than the next one.
	order := []string{
		"v0.1.0-alpha.9", "v0.1.0-alpha.10", "v0.1.0", "v1.0.0-1", "v1.0.0-alpha", "v1.0.0-alpha.1", "v1.0.0-beta",
		"v1.0.0-rc.2", "1.0.0", "v1.0.1", "v1.2.0", "v1.10.0", "v2.0.0-alpha.1", "v2.0.0",
	}
	for i, a := range order {
		for j, b := range order {
			v, okV := Parse(a)
			w, okW := Parse(b)
			if !okV || !okW {
				t.Fatalf("Parse(%s), Parse(%s) = %v, %v", a, b, okV, okW)
			}
			if got := v.Less(w); got != (i < j) {
				t.Errorf("%s less than %s = %v", a, b, got)
			}
		}
	}
}

func TestParseBuilds(t *testing.T) {
	for _, tc := range []struct {
		s              string
		build, release bool
	}{
		{"v1.2.0", true, true},
		{"1.2.0", true, true},
		{"v1.3.0-rc.1", true, true},
		{"v1.2.0-5-g0fce864", true, false},
		{"v1.3.0-rc.1-5-g0fce864", true, false},
		{"v1.2.0-dirty", true, false},
		{"v1.2.0-5-g0fce864-dirty", true, false},
		{"dev", false, false},
		{"", false, false},
		{"v1.2", false, false},
		{"v1.2.0\x1b[31m", false, false},
		{"v99999999999.0.0", false, false},
	} {
		if _, ok := ParseBuild(tc.s); ok != tc.build {
			t.Errorf("ParseBuild(%q) = %v", tc.s, ok)
		}
		if _, ok := ParseRelease(tc.s); ok != tc.release {
			t.Errorf("ParseRelease(%q) = %v", tc.s, ok)
		}
	}
	if v, _ := Parse("v3.1.4-rc.1"); v.Major() != 3 || !v.Prerelease() {
		t.Errorf("Parse(v3.1.4-rc.1) = %+v", v)
	}
}
