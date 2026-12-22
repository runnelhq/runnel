package paths

import (
	"net/url"
	"testing"
)

func TestSQLite(t *testing.T) {
	for path, want := range map[string]string{
		"/a/app.db":            "file:/a/app.db?mode=ro",
		"/C#/50%20off?/app.db": "file:/C%23/50%2520off%3F/app.db?mode=ro",
		"//server/share/a.db":  "file:////server/share/a.db?mode=ro",
	} {
		if got := SQLite(path, url.Values{"mode": {"ro"}}); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}
