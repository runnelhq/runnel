// Package updatetest writes archives like those of a release, for the tests of
// "runnel update".
package updatetest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ArchiveName returns the name of the archive of a version for this computer.
func ArchiveName(tag string) string {
	name := "runnel_" + strings.TrimPrefix(tag, "v") + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		return name + ".zip"
	}
	return name + ".tar.gz"
}

// WriteArchive writes the archive of a version with the given program into dir and sets its
// line in SHA256SUMS there.
func WriteArchive(t testing.TB, dir, tag string, program []byte) {
	t.Helper()
	name := ArchiveName(tag)
	data := Archive(t, name, program)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	sums := filepath.Join(dir, "SHA256SUMS")
	old, _ := os.ReadFile(sums)
	var b strings.Builder
	for line := range strings.Lines(string(old)) {
		if !strings.HasSuffix(line, "  "+name+"\n") {
			b.WriteString(line)
		}
	}
	fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256(data), name)
	if err := os.WriteFile(sums, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Archive returns an archive with the program and a file before it.
func Archive(t testing.TB, name string, program []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	if folder, ok := strings.CutSuffix(name, ".zip"); ok {
		err = writeZip(&b, folder, program)
	} else {
		err = writeTar(&b, strings.TrimSuffix(name, ".tar.gz"), program)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeZip(b *bytes.Buffer, folder string, program []byte) error {
	z := zip.NewWriter(b)
	for _, f := range []struct {
		name string
		data []byte
	}{{"/LICENSE", []byte("MIT")}, {"/runnel.exe", program}} {
		w, err := z.Create(folder + f.name)
		if err != nil {
			return err
		}
		if _, err := w.Write(f.data); err != nil {
			return err
		}
	}
	return z.Close()
}

func writeTar(b *bytes.Buffer, folder string, program []byte) error {
	gz := gzip.NewWriter(b)
	w := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		data []byte
	}{{"/LICENSE", []byte("MIT")}, {"/runnel", program}} {
		if err := w.WriteHeader(&tar.Header{Name: folder + f.name, Mode: 0o755, Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := w.Write(f.data); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return gz.Close()
}
