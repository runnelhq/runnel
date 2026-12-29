package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-sasl"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/httpx"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/oauth"
	"github.com/runnelhq/runnel/internal/tlscert"
)

const (
	defaultIMAPTimeout = 15 * time.Second
	logoutTimeout      = 2 * time.Second
)

// Largest answers of the server in bytes, by kind of command. The library reads texts of any
// length the server names into memory, so limitConn counts.
const (
	signInBudget = 1 << 20
	folderBudget = 8 << 20
)

// imapServer is a resolved imap connection.
type imapServer struct {
	name     string // name of the connection, for messages
	addr     string // host:port
	tls      string // tls, starttls or none
	config   *tls.Config
	user     string
	password string
	oauth    *oauth.ClientCredentials // with auth oauth2
	timeout  time.Duration
}

func newIMAPServer(name string, c connections.IMAP) (*imapServer, error) {
	s := &imapServer{name: name, tls: c.TLS, user: c.User, password: c.Password, timeout: defaultIMAPTimeout}
	switch s.tls {
	case "":
		s.tls = "tls"
	case "tls", "starttls", "none":
	default:
		return nil, fmt.Errorf("invalid tls %q (expected tls, starttls or none)", c.TLS)
	}
	port := strings.TrimSpace(c.Port)
	if port == "" {
		port = map[string]string{"tls": "993", "starttls": "143", "none": "143"}[s.tls]
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("port %q is not a number from 1 to 65535", c.Port)
	}
	s.addr = net.JoinHostPort(strings.TrimSpace(c.Host), port)
	if c.Timeout != "" {
		d, err := model.Duration(c.Timeout).Value()
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("timeout: %q is not a duration like 30s or 1m", c.Timeout)
		}
		s.timeout = d
	}
	var err error
	if s.config, err = tlscert.ClientConfig(s.addr, c.ServerName, c.Fingerprint, rootCAs); err != nil {
		return nil, err
	}
	unencrypted := s.tls == "none" && !httpx.IsLoopback(s.addr)
	switch c.Auth {
	case "", "basic":
		switch {
		case c.User == "" || c.Password == "":
			return nil, errors.New("auth basic needs user and password")
		case unencrypted:
			return nil, errors.New("the password would be sent unencrypted; use tls: tls or starttls")
		}
	case "oauth2":
		s.password = ""
		s.oauth, err = clientCredentials(oauthFields{User: c.User, Tenant: c.Tenant, ClientID: c.ClientID, ClientSecret: c.ClientSecret,
			Scope: c.Scope, TokenURL: c.TokenURL}, "the address of the mailbox", unencrypted)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("invalid auth %q (expected basic or oauth2)", c.Auth)
	}
	return s, nil
}

// CheckIMAP signs in to the mailbox of an imap connection and opens the inbox read-only
// (test of a connection in the editor, S39c1). It returns what was checked.
func CheckIMAP(ctx context.Context, c connection.Resolved) (string, error) {
	box, err := openIMAP(ctx, c)
	if err != nil {
		return "", err
	}
	defer box.close()
	data, err := box.examine("INBOX")
	if err != nil {
		return "", box.srv.fail(ctx, err)
	}
	return fmt.Sprintf("signed in to %s as %s (%s), the inbox has %d %s", box.srv.addr, box.srv.user, box.srv.tls,
		data.NumMessages, plural(int(data.NumMessages), "mail")), nil
}

// imapMailbox is a mailbox of an imap connection after the sign-in.
type imapMailbox struct {
	srv  *imapServer
	conn *limitConn
	c    *imapclient.Client
	stop func() bool // ends closing the connection with the context
}

// openIMAP connects and signs in within the timeout of the connection. From then on the
// connection ends with ctx: the library has no context, so closing the connection ends its
// calls.
func openIMAP(ctx context.Context, c connection.Resolved) (*imapMailbox, error) {
	var cfg connections.IMAP
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	srv, err := newIMAPServer(c.Name, cfg)
	if err != nil {
		return nil, fmt.Errorf("connection %s: %w", c.Name, err)
	}
	dctx, cancel := context.WithTimeout(ctx, srv.timeout)
	defer cancel()
	secret := srv.password
	if srv.oauth != nil {
		if secret, err = oauth.Token(dctx, *srv.oauth); err != nil {
			return nil, srv.failDial(ctx, dctx, err)
		}
	}
	raw, err := (&net.Dialer{}).DialContext(dctx, "tcp", srv.addr)
	if err != nil {
		return nil, srv.failDial(ctx, dctx, err)
	}
	box := &imapMailbox{srv: srv, conn: &limitConn{Conn: raw}}
	box.conn.allow(signInBudget)
	box.stop = context.AfterFunc(ctx, func() { _ = raw.Close() })
	stopDial := context.AfterFunc(dctx, func() { _ = raw.Close() })
	if err = box.signIn(dctx, secret); err == nil {
		err = box.stayWithRev1()
	}
	if !stopDial() && err == nil {
		err = context.DeadlineExceeded // closed just now
	}
	if err != nil {
		box.stop()
		_ = raw.Close()
		if box.c != nil {
			_ = box.c.Close()
		}
		return nil, srv.failDial(ctx, dctx, box.tooMuch(err))
	}
	return box, nil
}

// stayWithRev1 lets the library speak IMAP4rev1 with a server that offers IMAP4rev2 as well.
// The library writes names of folders in UTF-8 as soon as a server offers IMAP4rev2, but one
// like Dovecot 2.4 takes that only after ENABLE. After it, the library misreads names with &
// and does not know an answer to a move (VANISHED).
func (b *imapMailbox) stayWithRev1() error {
	caps, err := b.caps()
	if err != nil {
		return err
	}
	// caps is the set the library itself uses, see TestListUnicodeFolder.
	if _, rev1 := caps[imap.CapIMAP4rev1]; !rev1 || !caps.Has(imap.CapIMAP4rev2) {
		return nil
	}
	delete(caps, imap.CapIMAP4rev2)
	caps[imap.CapMove], caps[imap.CapUIDPlus] = struct{}{}, struct{}{} // both belong to IMAP4rev2
	return nil
}

// caps returns what the server offers after STARTTLS or the sign-in. The library forgets it only
// just after it has reported these as done, and then asks again itself. The answer to NOOP comes
// after that, so Caps waits for the new set. Asking with Capability as well would leave a second
// answer on its way, which could replace the set later.
func (b *imapMailbox) caps() (imap.CapSet, error) {
	err := b.c.Noop().Wait()
	if _, refused := errors.AsType[*imap.Error](err); err != nil && !refused {
		return nil, err
	}
	if caps := b.c.Caps(); caps != nil {
		return caps, nil
	}
	return nil, errors.New("the server does not say what it offers (CAPABILITY)")
}

// signIn starts TLS, waits for the server and signs in.
func (b *imapMailbox) signIn(ctx context.Context, secret string) error {
	opts := &imapclient.Options{TLSConfig: b.srv.config, WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}}
	switch b.srv.tls {
	case "tls":
		conn := tls.Client(b.conn, b.srv.config)
		if err := conn.HandshakeContext(ctx); err != nil {
			return err
		}
		b.c = imapclient.New(conn, opts)
	case "starttls":
		c, err := imapclient.NewStartTLS(b.conn, opts)
		if err != nil {
			if _, ok := errors.AsType[*imap.Error](err); ok {
				return fmt.Errorf("the server does not offer STARTTLS (it says: %s); use tls: tls (port 993) or ask the administrator of the mail server", serverText(err))
			}
			return err
		}
		b.c = c
	default:
		b.c = imapclient.New(b.conn, opts)
	}
	if err := waitGreeting(b.c.WaitGreeting); err != nil {
		return err
	}
	if b.c.State() != imap.ConnStateNotAuthenticated {
		return errors.New("the server signs in every client without asking for user and password; Runnel does not use such a connection")
	}
	// Asked again after STARTTLS: what the server offered before was not protected.
	caps, err := b.caps()
	if err != nil {
		return err
	}
	if b.srv.oauth != nil {
		if !caps.Has(imap.AuthCap("XOAUTH2")) {
			return errors.New("the server does not offer the sign-in XOAUTH2 for auth oauth2")
		}
		err = b.c.Authenticate(&imapXOAuth2{user: b.srv.user, token: secret})
	} else {
		switch {
		case caps.Has(imap.AuthCap(sasl.Plain)):
			err = b.c.Authenticate(sasl.NewPlainClient("", b.srv.user, secret))
		case !caps.Has(imap.CapLoginDisabled):
			err = b.c.Login(b.srv.user, secret).Wait()
		default:
			return errors.New("the server does not offer a sign-in with user and password; it may allow only OAuth 2.0 (auth: oauth2)")
		}
	}
	if _, refused := errors.AsType[*imap.Error](err); refused {
		if b.srv.oauth != nil {
			// A token the server refuses (e.g. revoked) is not used again.
			oauth.Forget(*b.srv.oauth)
			return fmt.Errorf("sign-in as %s failed: the server refused the token (it says: %s); check that the application may open this mailbox", b.srv.user, serverText(err))
		}
		return fmt.Errorf("sign-in as %s failed: wrong user or password (the server says: %s)", b.srv.user, serverText(err))
	}
	return err
}

// close signs out, but does not wait long for the server.
func (b *imapMailbox) close() {
	b.conn.allow(signInBudget)
	timer := time.AfterFunc(logoutTimeout, func() { _ = b.conn.Close() })
	defer timer.Stop()
	_ = b.c.Logout().Wait()
	b.stop()
	_ = b.c.Close()
}

// examine opens a folder read-only.
func (b *imapMailbox) examine(folder string) (*imap.SelectData, error) {
	return b.open(folder, true)
}

func (b *imapMailbox) open(folder string, readOnly bool) (*imap.SelectData, error) {
	b.conn.allow(folderBudget)
	data, err := b.c.Select(folder, &imap.SelectOptions{ReadOnly: readOnly}).Wait()
	return data, b.tooMuch(err)
}

// tooMuch names the reason if the connection ended because an answer was too large.
func (b *imapMailbox) tooMuch(err error) error {
	if err != nil && b.conn.exceeded.Load() {
		return fmt.Errorf("an answer of the server is larger than %d MB", b.conn.budget.Load()>>20)
	}
	return err
}

// failDial explains an error before the sign-in is done; dctx ends with the timeout of the
// connection.
func (s *imapServer) failDial(ctx, dctx context.Context, err error) error {
	if ctx.Err() == nil && (dctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded)) {
		return fmt.Errorf("connection %s: no answer from %s within %s", s.name, s.addr, s.timeout)
	}
	return s.fail(ctx, err)
}

// waitGreeting returns why the server refused the connection. When the server closes it at once,
// the library knows both the refusal and the end of the connection and returns one of them by
// chance, so it is asked again.
func waitGreeting(wait func() error) error {
	err := wait()
	for range 50 {
		if _, refused := errors.AsType[*imap.Error](err); err == nil || refused {
			break
		}
		err = wait()
	}
	return err
}

// fail names the connection in an error; a cancelled or timed out run returns its own error.
func (s *imapServer) fail(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r, ok := errors.AsType[*tlscert.Refused](err); ok {
		err = r
	} else if _, ok := errors.AsType[*imap.Error](err); ok {
		err = fmt.Errorf("the server refused the request (it says: %s)", serverText(err))
	} else if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		err = errors.New("the server closed the connection")
	} else if text := strings.TrimPrefix(strings.TrimPrefix(err.Error(), "got error before greeting: "), "imapclient: "); text != err.Error() || strings.HasPrefix(text, "in ") {
		err = fmt.Errorf("cannot read the answer of the server: %s", firstLine(text))
	}
	return fmt.Errorf("connection %s: %w", s.name, err)
}

// serverText is the text of an answer of the server, on one line.
func serverText(err error) string {
	e, ok := errors.AsType[*imap.Error](err)
	if !ok {
		return firstLine(err.Error())
	}
	if text := headerText(e.Text); text != "" {
		return text
	}
	return string(e.Type)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return headerText(line)
}

// imapXOAuth2 signs in with an access token (SASL XOAUTH2, as used by Office 365).
type imapXOAuth2 struct{ user, token string }

func (a *imapXOAuth2) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + a.user + "\x01auth=Bearer " + a.token + "\x01\x01"), nil
}

// Next answers an error of the server (a JSON text) with an empty line, after which the
// server ends the sign-in with its error.
func (a *imapXOAuth2) Next([]byte) ([]byte, error) { return []byte{}, nil }

// limitConn closes the connection when an answer has more bytes than allowed.
type limitConn struct {
	net.Conn
	budget   atomic.Int64
	left     atomic.Int64
	exceeded atomic.Bool
}

// allow sets how many bytes may come from now on.
func (c *limitConn) allow(n int64) {
	c.budget.Store(n)
	c.left.Store(n)
}

func (c *limitConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.left.Add(-int64(n)) < 0 {
		c.exceeded.Store(true)
		_ = c.Close()
		return 0, errors.New("answer too large")
	}
	return n, err
}
