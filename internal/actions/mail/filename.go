package mail

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

const (
	maxFileName  = 200 // bytes; file systems allow 255, the rest is for a number and the temporary file
	maxExtension = 20
)

// fileName turns the name of an attachment, set by the sender, into a safe name for a file:
// without a path, allowed on Windows and Linux alike, and not too long.
func fileName(name string) string {
	name = headerText(name)
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"|?*`, r) {
			return '_' // a colon would also write into a hidden stream of another file
		}
		return r
	}, name)
	// Windows drops dots and spaces at the end: "invoice.exe. " would become an .exe.
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return "attachment"
	}
	if stem, _, _ := strings.Cut(name, "."); reservedName(strings.TrimRight(stem, " ")) {
		name = "_" + name
	}
	if len(name) > maxFileName {
		stem, ext := splitName(name)
		cut := maxFileName - len(ext)
		for !utf8.RuneStart(stem[cut]) {
			cut--
		}
		name = strings.TrimRight(stem[:cut], ". ") + ext
	}
	return name
}

// reservedName reports whether Windows takes a name for a device, with any extension.
func reservedName(stem string) bool {
	switch s := strings.ToUpper(stem); s {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	default:
		number, ok := strings.CutPrefix(s, "COM")
		if !ok {
			number, ok = strings.CutPrefix(s, "LPT")
		}
		r, size := utf8.DecodeRuneInString(number)
		return ok && size > 0 && size == len(number) && strings.ContainsRune("0123456789¹²³", r)
	}
}

// splitName splits a name before its extension; a very long one belongs to the name.
func splitName(name string) (stem, ext string) {
	ext = path.Ext(name)
	if len(ext) > maxExtension || ext == name {
		ext = ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// numberedName is the name of the nth file of the same name: "invoice (2).pdf".
func numberedName(name string, n int) string {
	stem, ext := splitName(name)
	return fmt.Sprintf("%s (%d)%s", stem, n, ext)
}
