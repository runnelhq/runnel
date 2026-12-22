package shell

import "testing"

// A value that contains another one is hidden whole.
func TestHideLongestFirst(t *testing.T) {
	values := []string{"secret", "secretlonger", "ab"}
	for range 20 {
		if got := hide("x secretlonger secret ab", values); got != "x *** *** ab" {
			t.Fatal(got)
		}
		values[0], values[1] = values[1], values[0]
	}
}
