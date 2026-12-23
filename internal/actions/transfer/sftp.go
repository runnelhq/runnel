package transfer

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// sftpFS is a server of an sftp connection (session.go dials it).
type sftpFS struct {
	ssh         *ssh.Client
	sftp        *sftp.Client
	posixRename bool
}

func (f *sftpFS) Stat(p string) (fs.FileInfo, error)        { return f.sftp.Stat(p) }
func (f *sftpFS) Lstat(p string) (fs.FileInfo, error)       { return f.sftp.Lstat(p) }
func (f *sftpFS) ReadDir(dir string) ([]fs.FileInfo, error) { return f.sftp.ReadDir(dir) }
func (f *sftpFS) MkdirAll(dir string) error                 { return f.sftp.MkdirAll(dir) }
func (f *sftpFS) Chtimes(p string, t time.Time)             { _ = f.sftp.Chtimes(p, t, t) }
func (f *sftpFS) Remove(p string) error                     { return f.sftp.Remove(p) }
func (f *sftpFS) RemoveDir(p string) error                  { return f.sftp.RemoveDirectory(p) }
func (f *sftpFS) Getwd() (string, error)                    { return f.sftp.Getwd() }
func (f *sftpFS) Lost(err error) bool                       { return errors.Is(err, sftp.ErrSSHFxConnectionLost) }

// Create writes a new file; an existing one is an error. With a local file as r the
// library writes several parts at once (UseConcurrentWrites in handshake), else each part
// would wait for the answer to the one before and a distant server would take very long. A
// failed upload may leave gaps in the file; it is a temporary one then, never the target.
func (f *sftpFS) Create(p string, r io.Reader) error {
	out, err := f.sftp.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// Retrieve reads a file into w, several parts at once.
func (f *sftpFS) Retrieve(p string, w io.Writer) error {
	in, err := f.sftp.Open(p)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	_, err = in.WriteTo(w)
	return err
}

// Rename renames atomically where the server can (posix-rename@openssh.com), otherwise
// an existing target is set aside first if replace is set (replaceFile).
func (f *sftpFS) Rename(from, to string, replace bool) error {
	if f.posixRename {
		return f.sftp.PosixRename(from, to)
	}
	if replace {
		return replaceFile(f, f.sftp.Rename, from, to)
	}
	return f.sftp.Rename(from, to)
}

// Close ends the connection. SSH comes first, as it closes the socket at once: closing SFTP
// waits for an answer of the server, which never comes when it hangs, and then neither the
// timeout of a call nor cancelling the run would end anything.
func (f *sftpFS) Close() {
	if f.ssh != nil {
		_ = f.ssh.Close()
	}
	if f.sftp != nil {
		_ = f.sftp.Close()
	}
}
