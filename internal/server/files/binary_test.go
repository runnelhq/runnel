package files

import (
	"strings"
	"testing"
)

// TestIsBinary: the content decides for files without a known extension (R8): NUL bytes
// or bytes that are neither UTF-8 nor Windows-1252 text in the first 8 KiB are binary; a
// character cut at the end of the sniffed part is not.
func TestIsBinary(t *testing.T) {
	pad := strings.Repeat("a", sniffSize-1)
	for _, tt := range []struct {
		name   string
		data   string
		binary bool
	}{
		{"empty", "", false},
		{"ASCII", "name: demo\r\n", false},
		{"UTF-8", "Größe: 3 €\n", false},
		{"UTF-8 with BOM", "\xef\xbb\xbfa: 1\n", false},
		{"UTF-16 LE with BOM", "\xff\xfea\x00\n\x00", false},
		{"UTF-16 BE with BOM", "\xfe\xff\x00a\x00\n", false},
		{"Windows-1252", "Gr\xf6\xdfe: 3 \x80\r\n", false},
		{"NUL", "abc\x00def", true},
		{"NUL after 8 KiB", strings.Repeat("a", sniffSize) + "\x00", false},
		{"invalid UTF-8 with control bytes", "\x89PNG\r\n\x1a\n\xff\xd8", true},
		{"undefined in Windows-1252", "a\x81b", true},
		{"euro cut at 8 KiB", pad + "€ rest", false},
		{"euro cut at 8 KiB, invalid after", pad + "\xe2\x82\xac\xff\x01", false},
		{"invalid UTF-8 at the end of 8 KiB", pad[1:] + "\xff\x01 rest", true},
	} {
		if got := isBinary([]byte(tt.data)); got != tt.binary {
			t.Errorf("%s: isBinary = %v, want %v", tt.name, got, tt.binary)
		}
	}
}

func BenchmarkIsBinary(b *testing.B) {
	data := []byte(strings.Repeat("name: Größe\r\n", 2000))
	b.ReportAllocs()
	for b.Loop() {
		isBinary(data)
	}
}
