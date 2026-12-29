package mail

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// maxHeaderText is the largest number of characters of a text from a mail or mail server,
// e.g. a subject or an address.
const maxHeaderText = 1000

// headerText makes a text from the header of a mail safe to use: valid UTF-8 on one line,
// without control characters and at most maxHeaderText characters.
func headerText(s string) string {
	if !utf8.ValidString(s) {
		// Old programs write the bytes of their code page without naming it.
		if d, err := charmap.Windows1252.NewDecoder().String(s); err == nil {
			s = d
		}
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n':
			return ' '
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r >= '\u202A' && r <= '\u202E' || r >= '\u2066' && r <= '\u2069':
			// Also the signs that turn the direction of a text: they can hide the ending of a
			// file name.
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxHeaderText {
		s = string([]rune(s)[:maxHeaderText])
	}
	return s
}
