package editing

import "testing"

func TestTypeText(t *testing.T) {
	for _, c := range [][3]string{
		{"file: folder to watch; http: path of the address", "http", "Path of the address"},
		{"file: folder to watch; http: path of the address", "file", "Folder to watch"},
		{"cron, interval, file: what happens while the previous run still runs", "interval", "What happens while the previous run still runs"},
		{"Values of the target; empty: none", "cron", "Values of the target; empty: none"},
	} {
		if got := typeText(c[0], c[1]); got != c[2] {
			t.Errorf("%q for %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
