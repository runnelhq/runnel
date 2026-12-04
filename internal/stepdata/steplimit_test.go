package stepdata

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A long error is cut at a character, not inside one, and marked with "…".
func TestLimitText(t *testing.T) {
	if got := limitText("short"); got != "short" {
		t.Errorf("short = %q", got)
	}
	exact := strings.Repeat("a", maxErrorBytes)
	if got := limitText(exact); got != exact {
		t.Errorf("exactly at the limit: %d bytes", len(got))
	}
	// "ä" has two bytes: the limit falls into its middle.
	long := strings.Repeat("a", maxErrorBytes-1) + strings.Repeat("ä", 10)
	got := limitText(long)
	if !utf8.ValidString(got) || got != strings.Repeat("a", maxErrorBytes-1)+"…" {
		t.Errorf("cut: valid %v, ends with %q", utf8.ValidString(got), got[len(got)-8:])
	}
}
