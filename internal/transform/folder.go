package transform

import (
	"os"
	"path/filepath"
)

// MakeFolder creates the folder of the file a transform is about to write, with the
// folders above it, like the file actions do. Call it before the first record is read,
// so that a folder that cannot be created is reported at once.
func MakeFolder(file string) error {
	return os.MkdirAll(filepath.Dir(file), 0o755)
}
