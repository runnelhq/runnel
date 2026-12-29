package mail

import (
	"bufio"
	"crypto/tls"
	"io"
	"log"
	"maps"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// imapTest is the mail server in Go of the IMAP library with one mailbox, for tests on every
// system. The library speaks on both ends here, so realimap_test.go repeats the important
// tests with Dovecot.
type imapTest struct {
	host, port string
	user       *imapmemserver.User
}

const (
	imapUser     = "invoices@example.com"
	imapPassword = "secret-pw"
)

// startIMAP starts the server; mode is tls of the connection.
func startIMAP(t *testing.T, mode string) *imapTest {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser(imapUser, imapPassword)
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		InsecureAuth: mode == "none",
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}, imap.CapUIDPlus: {}},
		Logger:       log.New(io.Discard, "", 0),
	}
	if mode != "none" {
		opts.TLSConfig = certificate(t)
	}
	srv := imapserver.New(opts)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	if mode == "tls" {
		ln = tls.NewListener(ln, opts.TLSConfig)
		opts.TLSConfig = nil
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return &imapTest{host: host, port: port, user: user}
}

type literal struct{ *strings.Reader }

func (l literal) Size() int64 { return l.Reader.Size() }

// add puts a mail into a folder.
func (s *imapTest) add(t *testing.T, folder, mail string, received time.Time, flags ...imap.Flag) {
	t.Helper()
	mail = strings.ReplaceAll(mail, "\n", "\r\n")
	if _, err := s.user.Append(folder, literal{strings.NewReader(mail)}, &imap.AppendOptions{Time: received, Flags: flags}); err != nil {
		t.Fatal(err)
	}
}

// with returns the fields of the connection, changed by the pairs of field and value.
func (s *imapTest) with(mode string, change ...string) map[string]any {
	w := map[string]any{"host": s.host, "port": s.port, "tls": mode, "user": imapUser, "password": imapPassword, "timeout": "10s"}
	for i := 0; i < len(change); i += 2 {
		w[change[i]] = change[i+1]
	}
	return w
}

// scriptedIMAP answers the commands of a client with fixed lines, for servers the server in
// Go cannot play: {tag} is the tag of the command, {close} ends the connection.
func scriptedIMAP(t *testing.T, greeting string, answers map[string]string) (port string, seen func() string) {
	t.Helper()
	answers = maps.Clone(answers) // the test may change its own
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var mu sync.Mutex
	var lines []string
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = io.WriteString(conn, greeting+"\r\n")
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					mu.Lock()
					lines = append(lines, line)
					mu.Unlock()
					tag, cmd, _ := strings.Cut(line, " ")
					answer := "{tag} BAD unknown"
					for prefix, a := range answers {
						if strings.HasPrefix(cmd, prefix) {
							answer = a
						}
					}
					answer, _, closed := strings.Cut(answer, "{close}")
					if _, err := io.WriteString(conn, strings.ReplaceAll(strings.ReplaceAll(answer, "{tag}", tag), "\n", "\r\n")+"\r\n"); err != nil || closed {
						return
					}
				}
			}()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(lines, "\n")
	}
}
