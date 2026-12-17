package transfer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/httpx"
)

func dialWebDAVConn(ctx context.Context, c connection.Resolved) (*session, error) {
	var cfg connections.WebDAV
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	return dialWebDAV(ctx, cfg)
}

// webdavBase checks url, user and password of a webdav connection without connecting and
// returns the folder with / at the end.
func webdavBase(cfg connections.WebDAV) (*url.URL, error) {
	raw := strings.TrimSpace(cfg.URL)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, fmt.Errorf("url: %q is not an address like https://cloud.example.com/remote.php/dav/files/runnel/", raw)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme != "http":
		return nil, fmt.Errorf("url: %q must start with https://", raw)
	case !httpx.IsLoopback(u.Host):
		return nil, fmt.Errorf("url: %q would send the password unencrypted; use https://", raw)
	}
	if strings.TrimSpace(cfg.User) == "" || cfg.Password == "" {
		return nil, errors.New("no sign-in: set user and password")
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
		if u.RawPath != "" {
			u.RawPath += "/"
		}
	}
	if _, err := davSegments(u.EscapedPath()); err != nil {
		return nil, fmt.Errorf("url: %q is not an address like https://cloud.example.com/remote.php/dav/files/runnel/", raw)
	}
	return u, nil
}

// webdavClient returns a client that does not follow redirects: they would send the
// password elsewhere or change the method; the message names the new address instead.
func webdavClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: timeout}).DialContext
	transport.TLSHandshakeTimeout = timeout
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// dialWebDAV checks the fields, signs in and reads the folder of url within timeout, so that
// a wrong password or url fails at once.
func dialWebDAV(ctx context.Context, cfg connections.WebDAV) (*session, error) {
	timeout, err := connectTimeout(cfg.Timeout)
	if err != nil {
		return nil, err
	}
	base, err := webdavBase(cfg)
	if err != nil {
		return nil, err
	}
	f := &webdavFS{client: webdavClient(timeout), base: base, user: strings.TrimSpace(cfg.User), password: cfg.Password}
	f.ctx, f.cancel = context.WithCancel(context.WithoutCancel(ctx))
	addr := base.Host + base.EscapedPath()
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stop := context.AfterFunc(dctx, f.cancel)
	info, err := f.Stat("/")
	if !stop() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s did not answer within %s", addr, timeout)
	}
	if err == nil && !info.IsDir() {
		err = errors.New("url is a file, not a folder")
	}
	if err != nil {
		f.cancel()
		return nil, webdavDialError(err, addr, f.user)
	}
	return &session{addr: addr, user: f.user, fs: f}, nil
}

// webdavDialError names what went wrong when the folder of url was first read.
func webdavDialError(err error, addr, user string) error {
	if ce, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return &certError{fmt.Sprintf("the certificate of %s is not trusted: %s", addr, ce.Err)}
	}
	e, ok := errors.AsType[*webdavError](err)
	switch {
	case ok && e.status == http.StatusUnauthorized:
		return &signInError{fmt.Sprintf("sign-in to %s as %s failed: wrong user or password", addr, user)}
	case ok && e.location != "":
		return fmt.Errorf("%s redirects to %s; set url to that address", addr, e.location)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("signed in to %s as %s, but there is no such folder", addr, user)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("signed in to %s as %s, but the user may not read the folder", addr, user)
	case ok && (e.status == http.StatusMethodNotAllowed || e.status == http.StatusNotImplemented):
		return fmt.Errorf("%s is not a WebDAV folder: the server does not allow PROPFIND there", addr)
	case ok && e.lost:
		return fmt.Errorf("cannot connect to %s: %w", addr, plainNet(e.err))
	}
	return fmt.Errorf("cannot read %s: %w", addr, err)
}

// webdavError is an answer of the server that is not what was asked for, or no answer.
type webdavError struct {
	msg      string
	status   int    // HTTP status; 0 without an answer
	location string // of a redirect
	lost     bool   // no answer: the network or the server failed
	err      error  // of the network when lost
}

func (e *webdavError) Error() string { return e.msg }
func (e *webdavError) Unwrap() error { return e.err }

// Is makes a missing entry fs.ErrNotExist, a refused one fs.ErrPermission and a failed
// condition (If-None-Match, Overwrite: F) fs.ErrExist.
func (e *webdavError) Is(target error) bool {
	switch target {
	case fs.ErrNotExist:
		return e.status == http.StatusNotFound || e.status == http.StatusGone
	case fs.ErrPermission:
		return e.status == http.StatusForbidden
	case fs.ErrExist:
		return e.status == http.StatusPreconditionFailed
	}
	return false
}

// statusError describes an answer with an unexpected status; the body is not part of it.
func statusError(resp *http.Response) error {
	e := &webdavError{status: resp.StatusCode, msg: "the server answered " + resp.Status}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc, err := resp.Location(); err == nil {
			loc.User, loc.RawQuery, loc.Fragment = nil, "", ""
			e.location = loc.String()
			e.msg += " (redirect to " + e.location + ")"
		}
	}
	return e
}

// do sends one request to the path p below the folder of the connection, with the sign-in.
// A request without an answer is a webdavError with lost set.
func (f *webdavFS) do(method string, u *url.URL, header http.Header, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(f.ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	maps.Copy(req.Header, header)
	if body != nil && size >= 0 {
		req.ContentLength = size
	}
	req.SetBasicAuth(f.user, f.password)
	resp, err := f.client.Do(req)
	if err != nil {
		if f.ctx.Err() != nil {
			return nil, f.ctx.Err()
		}
		if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
			return nil, err
		}
		return nil, &webdavError{msg: plainNet(unwrapURL(err)).Error(), lost: true, err: unwrapURL(err)}
	}
	return resp, nil
}

// unwrapURL returns the error of a request without the method and address before it.
func unwrapURL(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return ue.Err
	}
	return err
}

// done reads what is left of an answer and closes it, so that the connection is reused.
func done(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}
