package tlscert

import (
	"strings"
	"testing"
)

func TestParsePins(t *testing.T) {
	hexes := strings.Repeat("ab", 32)
	pins, err := parsePins(" SHA256:" + hexes + ",\n" + strings.ToUpper(hexes))
	if err != nil || len(pins) != 2 || pins[0][0] != 0xab {
		t.Errorf("%v %v", pins, err)
	}
	for _, bad := range []string{"SHA256:q83vEi3Kq5dcd5PNrjHwqTUlQ1oHVZK9bQVjNgUAA8A", hexes + "ab", "zz"} {
		if _, err := ClientConfig("127.0.0.1:993", "", bad, nil); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}
