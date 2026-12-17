package transfer

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/cloudsoda/go-smb2"

	"github.com/runnelhq/runnel/internal/connections"
)

func TestSMBPath(t *testing.T) {
	for in, want := range map[string]string{"": "", ".": "", "/": "", "./a": "a", "/a/b/": "a/b", "a/../b": "b", "../a": "a", "a//b": "a/b"} {
		if got := smbPath(in); got != want {
			t.Errorf("smbPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// The fields are checked before connecting; the messages never contain the password.
func TestSMBConfig(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	for _, c := range []struct {
		cfg  connections.SMB
		want string
	}{
		{connections.SMB{Share: "a", User: "u", Password: "p"}, "host is empty"},
		{connections.SMB{Host: "h", Port: "x", Share: "a", User: "u", Password: "p"}, `port: "x" is not a TCP port`},
		{connections.SMB{Host: "h", User: "u", Password: "p"}, `share: "" is not the name of a share`},
		{connections.SMB{Host: "h", Share: `a\b`, User: "u", Password: "p"}, `share: "a\\b" is not the name of a share`},
		{connections.SMB{Host: "h", Share: "a", User: "u"}, "no sign-in: set password"},
		{connections.SMB{Host: "h", Share: "a", User: "u", Password: "p", Timeout: "soon"}, `timeout: "soon" is not a duration`},
		{connections.SMB{Host: "127.0.0.1", Port: strconv.Itoa(closed), Share: "a", User: "u", Password: "secret-pw"}, "cannot connect to 127.0.0.1:"},
	} {
		_, err := dialSMB(context.Background(), c.cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret-pw") {
			t.Errorf("%+v: %v", c.cfg, err)
		}
	}
}

// A server that accepts the connection but never answers ends with timeout.
func TestSMBTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		var open []net.Conn // held open without an answer until the listener closes
		for {
			c, err := ln.Accept()
			if err != nil {
				for _, c := range open {
					_ = c.Close()
				}
				return
			}
			open = append(open, c)
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_, err = dialSMB(context.Background(), connections.SMB{Host: "127.0.0.1", Port: port, Share: "a", User: "u", Password: "p", Timeout: "200ms"})
	if err == nil || !strings.Contains(err.Error(), "did not answer within 200ms") {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dialSMB(ctx, connections.SMB{Host: "127.0.0.1", Port: port, Share: "a", User: "u", Password: "p"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// The errors of the sign-in and of the share name the user and the share, and a refused
// sign-in ends transfer.wait at once.
func TestSMBDialError(t *testing.T) {
	cfg := connections.SMB{Domain: "EXAMPLE", User: "runnel", Password: "secret-pw"}
	for _, c := range []struct {
		err     error
		want    string
		refused bool
	}{
		{&smb2.ResponseError{Code: statusLogonFailure}, `sign-in to h:445 as EXAMPLE\runnel failed: wrong domain, user or password`, true},
		{&smb2.ResponseError{Code: statusAccountLockedOut}, "or the account may not sign in", true},
		{fs.ErrPermission, "failed: wrong domain, user or password", true},
		{&smb2.InvalidResponseError{Message: "guest account doesn't support signing"}, "the server would only let in a guest", true},
		{&mountError{&smb2.ResponseError{Code: statusBadNetworkName}}, `signed in to h:445 as EXAMPLE\runnel, but there is no share "archive"`, false},
		{&mountError{fs.ErrPermission}, `but the user may not open the share "archive"`, false},
		{&smb2.TransportError{Err: errors.New("reset")}, "cannot connect to h:445: connection error: reset", false},
	} {
		err := smbDialError(c.err, "h:445", "archive", cfg)
		if !strings.Contains(err.Error(), c.want) || refused(err) != c.refused || strings.Contains(err.Error(), "secret-pw") {
			t.Errorf("%v: %v (refused %v)", c.err, err, refused(err))
		}
	}
	if err := smbDialError(fs.ErrPermission, "h:445", "a", connections.SMB{User: "u"}); !strings.Contains(err.Error(), "as u failed") {
		t.Errorf("without domain: %v", err)
	}
}

func TestSMBLost(t *testing.T) {
	f := &smbFS{}
	if !f.Lost(&smb2.TransportError{Err: errors.New("x")}) || !f.Lost(net.ErrClosed) || f.Lost(fs.ErrNotExist) {
		t.Error("Lost")
	}
}
