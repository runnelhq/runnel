package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	sumsFile        = "SHA256SUMS"
	maxSumsBytes    = 64 << 10
	maxArchiveBytes = 150 << 20
	maxProgramBytes = 400 << 20
)

// RejectedError is an archive that did not pass the checks; nothing was changed.
type RejectedError struct{ err error }

func (e RejectedError) Error() string { return e.err.Error() }
func (e RejectedError) Unwrap() error { return e.err }

// Rejected returns a RejectedError.
func Rejected(format string, args ...any) error {
	return RejectedError{fmt.Errorf(format, args...)}
}

// Archive is an archive of a release for this computer that matches SHA256SUMS of the
// release. It is kept in memory, so nothing can change it between the check and the use.
type Archive struct {
	Release
	Name string // of the file
	From string // address or file

	program []byte
}

// platform is the operating system and the processor of the archives.
type platform struct{ os, arch string }

func thisPlatform() platform { return platform{runtime.GOOS, runtime.GOARCH} }

// check reports an error if there are no archives for the platform.
func (p platform) check() error {
	if (p.os != "windows" && p.os != "linux") || p.arch != "amd64" {
		return fmt.Errorf("there are no archives of Runnel for %s/%s", p.os, p.arch)
	}
	return nil
}

// suffix is the end of the name of an archive, after the version.
func (p platform) suffix() string {
	ext := ".tar.gz"
	if p.os == "windows" {
		ext = ".zip"
	}
	return "_" + p.os + "_" + p.arch + ext
}

func (p platform) archiveName(tag string) string {
	return "runnel_" + strings.TrimPrefix(tag, "v") + p.suffix()
}

// Download fetches the archive of a release for this computer and checks it against
// SHA256SUMS of the release.
func (s *Source) Download(ctx context.Context, r Release) (*Archive, error) {
	return s.downloadFor(ctx, r, thisPlatform())
}

func (s *Source) downloadFor(ctx context.Context, r Release, p platform) (*Archive, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	name, folder := p.archiveName(r.Version), s.downloads+url.PathEscape(r.Version)+"/"
	sums, err := s.file(ctx, r, folder+sumsFile, maxSumsBytes)
	if err != nil {
		return nil, err
	}
	data, err := s.file(ctx, r, folder+url.PathEscape(name), maxArchiveBytes)
	if err != nil {
		return nil, err
	}
	return newArchive(r, name, folder+url.PathEscape(name), sums, data)
}

// file fetches a file of a release.
func (s *Source) file(ctx context.Context, r Release, address string, limit int64) ([]byte, error) {
	timeout := s.timeout
	if limit == maxArchiveBytes {
		timeout = s.download
	}
	data, err := s.get(ctx, address, s.downloadRedirect, limit, timeout)
	if st, ok := errors.AsType[statusError](err); ok && st.code == http.StatusNotFound {
		return nil, fmt.Errorf("version %s is not published or lacks a file: %w", r.Version, err)
	}
	if _, ok := errors.AsType[tooLargeError](err); ok {
		return nil, RejectedError{err}
	}
	return data, err
}

// Open reads an archive of a release from a file. SHA256SUMS of the release must be next
// to it; the version is the one in the name of the file.
func Open(path string) (*Archive, error) { return openFor(path, thisPlatform()) }

func openFor(path string, p platform) (*Archive, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	number, ok := strings.CutPrefix(name, "runnel_")
	number, ok2 := strings.CutSuffix(number, p.suffix())
	r, ok3 := NewRelease("v"+number, false)
	if !ok || !ok2 || !ok3 {
		return nil, fmt.Errorf("%s is not an archive of Runnel for this computer (expected the name of the release, e.g. %s)", name, p.archiveName("v1.3.0"))
	}
	sums, err := readFile(filepath.Join(filepath.Dir(path), sumsFile), maxSumsBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s of the release must be next to %s: %w", sumsFile, name, err)
	}
	if err != nil {
		return nil, err
	}
	data, err := readFile(path, maxArchiveBytes)
	if err != nil {
		return nil, err
	}
	return newArchive(r, name, path, sums, data)
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, Rejected("%s is larger than %s", path, sizeText(limit))
	}
	return data, nil
}

// newArchive checks data against its line in sums and reads the program from it.
func newArchive(r Release, name, from string, sums, data []byte) (*Archive, error) {
	want, err := checksum(sums, name)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != want {
		return nil, Rejected("the checksum of %s does not match %s: the archive is damaged or was changed", name, sumsFile)
	}
	program, err := readProgram(name, data)
	if err != nil {
		return nil, err
	}
	return &Archive{Release: r, Name: name, From: from, program: program}, nil
}

// checksum returns the SHA-256 of a file from SHA256SUMS (lower case).
func checksum(sums []byte, name string) (string, error) {
	found := ""
	for line := range strings.Lines(string(sums)) {
		sum, file, ok := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		// "<sum>  <file>", for binary mode "<sum> *<file>".
		if !ok || len(file) < 2 || file[1:] != name {
			continue
		}
		if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256.Size || found != "" {
			return "", Rejected("%s has no valid line for %s", sumsFile, name)
		}
		found = strings.ToLower(sum)
	}
	if found == "" {
		return "", Rejected("%s has no line for %s", sumsFile, name)
	}
	return found, nil
}

// readProgram returns the program in an archive; nothing else is read from it.
func readProgram(name string, data []byte) ([]byte, error) {
	if folder, ok := strings.CutSuffix(name, ".zip"); ok {
		return readZip(data, folder+"/runnel.exe")
	}
	return readTar(data, strings.TrimSuffix(name, ".tar.gz")+"/runnel")
}

func readZip(data []byte, member string) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, Rejected("the archive cannot be read: %w", err)
	}
	for _, f := range z.File {
		if f.Name != member {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, Rejected("the archive cannot be read: %w", err)
		}
		defer func() { _ = r.Close() }()
		return readMember(r, member)
	}
	return nil, Rejected("the archive lacks %s", member)
}

func readTar(data []byte, member string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, Rejected("the archive cannot be read: %w", err)
	}
	// The limit also covers what is skipped before the program.
	t := tar.NewReader(io.LimitReader(gz, 2*maxProgramBytes))
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil, Rejected("the archive lacks %s", member)
		}
		if err != nil {
			return nil, Rejected("the archive cannot be read: %w", err)
		}
		if h.Name == member && h.Typeflag == tar.TypeReg {
			return readMember(t, member)
		}
	}
}

func readMember(r io.Reader, member string) ([]byte, error) {
	program, err := io.ReadAll(io.LimitReader(r, maxProgramBytes+1))
	if err != nil {
		return nil, Rejected("the archive cannot be read: %w", err)
	}
	if len(program) > maxProgramBytes {
		return nil, Rejected("%s is larger than %s", member, sizeText(maxProgramBytes))
	}
	return program, nil
}
