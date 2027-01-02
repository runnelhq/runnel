package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProjectKey(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(wd, "Sales")
	if runtime.GOOS == "windows" {
		want = strings.ToLower(want)
	}
	for _, dir := range []string{"Sales", filepath.Join(wd, "Sales"), wd + "/x/../Sales/"} {
		if key, err := ProjectKey(dir); err != nil || key != want {
			t.Errorf("%s: key %q %v, want %q", dir, key, err, want)
		}
	}
}

func TestSameProject(t *testing.T) {
	a := filepath.Join(t.TempDir(), "Sales")
	if !SameProject(a, a) || SameProject(a, a+"2") {
		t.Error("the same folder is not found, or another one is")
	}
	if got := SameProject(a, strings.ToUpper(a)); got != (runtime.GOOS == "windows") {
		t.Errorf("other case: same project %v", got)
	}
}
