package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"strings"
	"time"

	"github.com/cloudsoda/go-smb2"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// NTSTATUS codes of a refused sign-in ([MS-ERREF] 2.3.1); the library keeps its names
// internal.
const (
	statusLogonFailure       = 0xC000006D
	statusAccountRestriction = 0xC000006E
	statusInvalidLogonHours  = 0xC000006F
	statusInvalidWorkstation = 0xC0000070
	statusPasswordExpired    = 0xC0000071
	statusAccountDisabled    = 0xC0000072
	statusPasswordMustChange = 0xC0000224
	statusAccountLockedOut   = 0xC0000234
	statusBadNetworkName     = 0xC00000CC
)

// smbFS is the share of an smb connection (S90). The library speaks SMB 2 and 3 only and
// always requires signed messages; it encrypts when the server or the share asks for it.
type smbFS struct {
	conn    net.Conn
	session *smb2.Session
	share   *smb2.Share
}

// smbPath turns a POSIX path of the actions into a path on the share: relative to its top
// folder, which is "" ("/" and "." are the same); the library turns / into \.
func smbPath(p string) string {
	p = strings.TrimLeft(path.Clean("/"+p), "/")
	return p
}

func (f *smbFS) Stat(p string) (fs.FileInfo, error)  { return f.share.Stat(smbPath(p)) }
func (f *smbFS) Lstat(p string) (fs.FileInfo, error) { return f.share.Lstat(smbPath(p)) }
func (f *smbFS) ReadDir(dir string) ([]fs.FileInfo, error) {
	return f.share.ReadDir(smbPath(dir))
}
func (f *smbFS) MkdirAll(dir string) error {
	if smbPath(dir) == "" {
		return nil
	}
	return f.share.MkdirAll(smbPath(dir), 0o755)
}
func (f *smbFS) Chtimes(p string, t time.Time) { _ = f.share.Chtimes(smbPath(p), t, t) }
func (f *smbFS) Remove(p string) error         { return f.share.Remove(smbPath(p)) }
func (f *smbFS) RemoveDir(p string) error      { return f.share.Remove(smbPath(p)) }
func (f *smbFS) Getwd() (string, error)        { return "/", nil }

// Lost reports a broken connection: an error of the network below SMB.
func (f *smbFS) Lost(err error) bool {
	_, transport := errors.AsType[*smb2.TransportError](err)
	_, isNet := errors.AsType[net.Error](err)
	return transport || isNet || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}

// Create writes a new file; an existing one is an error.
func (f *smbFS) Create(p string, r io.Reader) error {
	out, err := f.share.OpenFile(smbPath(p), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// Retrieve reads a file into w.
func (f *smbFS) Retrieve(p string, w io.Writer) error {
	in, err := f.share.Open(smbPath(p))
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	_, err = in.WriteTo(w)
	return err
}

// Rename renames on the share; the server replaces an existing file in one step. Without
// replace an existing target is an error, as the library would replace it.
func (f *smbFS) Rename(from, to string, replace bool) error {
	if !replace {
		if _, err := f.share.Lstat(smbPath(to)); err == nil {
			return fs.ErrExist
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return f.share.Rename(smbPath(from), smbPath(to))
}

// Close ends the connection; the server closes the session and its files with it. It does
// not log off first: Close also ends calls that hang.
func (f *smbFS) Close() {
	if f.conn != nil {
		_ = f.conn.Close()
	}
}

func dialSMBConn(ctx context.Context, c connection.Resolved) (*session, error) {
	var cfg connections.SMB
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	return dialSMB(ctx, cfg)
}

// dialSMB connects, signs in and opens the share, all within timeout of the connection.
func dialSMB(ctx context.Context, cfg connections.SMB) (*session, error) {
	addr, timeout, err := address(cfg.Host, cfg.Port, "445", cfg.Timeout)
	if err != nil {
		return nil, err
	}
	share := strings.Trim(strings.TrimSpace(cfg.Share), `/\`)
	if share == "" || strings.ContainsAny(share, `/\`) {
		return nil, fmt.Errorf("share: %q is not the name of a share like archive", cfg.Share)
	}
	if cfg.Password == "" {
		return nil, errors.New("no sign-in: set password")
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(dctx, "tcp", addr)
	if err != nil {
		if timedOut(ctx, dctx, err) {
			return nil, fmt.Errorf("cannot connect to %s within %s", addr, timeout)
		}
		return nil, fmt.Errorf("cannot connect to %s: %w", addr, plainNet(err))
	}
	f := &smbFS{conn: conn}
	s := &session{addr: addr, user: cfg.User, fs: f}
	// Closing the connection ends negotiation, sign-in and mount when the time is up.
	stop := context.AfterFunc(dctx, func() { _ = conn.Close() })
	err = f.open(dctx, addr, share, cfg)
	// The library can return when dctx ends before the connection is closed.
	if !stop() || err != nil && dctx.Err() != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s did not answer within %s", addr, timeout)
	}
	if err != nil {
		_ = conn.Close()
		return nil, smbDialError(err, addr, share, cfg)
	}
	return s, nil
}

// open negotiates (SMB 2 or 3, signing required), signs in with NTLMv2 and mounts the share.
func (f *smbFS) open(ctx context.Context, addr, share string, cfg connections.SMB) error {
	d := &smb2.Dialer{
		Negotiator: smb2.Negotiator{RequireMessageSigning: true},
		Initiator:  &smb2.NTLMInitiator{User: cfg.User, Password: cfg.Password, Domain: strings.TrimSpace(cfg.Domain)},
	}
	var err error
	if f.session, err = d.DialConn(ctx, f.conn, addr); err != nil {
		return err
	}
	if f.share, err = f.session.WithContext(ctx).Mount(share); err != nil {
		return &mountError{err}
	}
	return nil
}

// mountError is an error of opening the share after the sign-in.
type mountError struct{ err error }

func (e *mountError) Error() string { return e.err.Error() }
func (e *mountError) Unwrap() error { return e.err }

// smbDialError turns an error of the sign-in or the mount into a message without the
// password.
func smbDialError(err error, addr, share string, cfg connections.SMB) error {
	who := cfg.User
	if d := strings.TrimSpace(cfg.Domain); d != "" {
		who = d + `\` + cfg.User
	}
	re, isStatus := errors.AsType[*smb2.ResponseError](err)
	_, mounting := errors.AsType[*mountError](err)
	switch {
	case mounting && isStatus && re.Code == statusBadNetworkName:
		return fmt.Errorf("signed in to %s as %s, but there is no share %q", addr, who, share)
	case mounting && errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("signed in to %s as %s, but the user may not open the share %q", addr, who, share)
	case mounting:
		return fmt.Errorf("signed in to %s as %s, but cannot open the share %q: %w", addr, who, share, plain(err))
	case isStatus && signInRefusedCode(re.Code), errors.Is(err, fs.ErrPermission):
		return &signInError{fmt.Sprintf("sign-in to %s as %s failed: wrong domain, user or password, or the account may not sign in (%s)", addr, who, plain(err))}
	case strings.Contains(err.Error(), "guest account") || strings.Contains(err.Error(), "anonymous account"):
		return &signInError{fmt.Sprintf("sign-in to %s as %s failed: the server would only let in a guest, which Runnel does not accept (wrong user or password?)", addr, who)}
	}
	return fmt.Errorf("cannot connect to %s: %w", addr, plain(err))
}

// signInRefusedCode reports the NTSTATUS codes of a refused sign-in.
func signInRefusedCode(code uint32) bool {
	switch code {
	case statusLogonFailure, statusAccountRestriction, statusInvalidLogonHours, statusInvalidWorkstation,
		statusPasswordExpired, statusAccountDisabled, statusPasswordMustChange, statusAccountLockedOut:
		return true
	}
	return false
}
