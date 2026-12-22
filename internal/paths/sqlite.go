package paths

import (
	"net/url"
	"path/filepath"
	"strings"
)

// uriPath escapes the characters with a meaning in a URI. Without it, C#/app.db would
// open a file named C.
var uriPath = strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")

// SQLite is the data source name of the SQLite file at path (absolute) with options.
func SQLite(path string, options url.Values) string {
	p := uriPath.Replace(filepath.ToSlash(path))
	if strings.HasPrefix(p, "//") {
		p = "//" + p // a share: with an empty host, as SQLite accepts no other
	}
	return "file:" + p + "?" + options.Encode()
}
