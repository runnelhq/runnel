package transfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// relay passes data between the client and a test server and holds it back:
//   - after stallAt bytes in both directions together nothing passes any more, but the
//     connection stays open, as with a server that hangs; onStall runs once;
//   - between holdFrom and holdTo bytes from the client, the answers of the server wait, so
//     that a client that waits for each answer gets stuck.
type relay struct {
	stallAt, holdFrom, holdTo int64
	onStall                   func()

	mu          sync.Mutex
	total, sent int64 // bytes in both directions, and from the client
	stalled     bool
	wake        chan struct{} // closed and replaced when something changes
}

// start listens on a port of its own and passes connections on to the port target.
func (r *relay) start(t *testing.T, target string) (port string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.wake = make(chan struct{})
	done := make(chan struct{})
	var wg sync.WaitGroup
	t.Cleanup(func() { close(done); _ = l.Close(); wg.Wait() })
	wg.Go(func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", target))
			if err != nil {
				_ = c.Close()
				return
			}
			wg.Go(func() { r.pump(s, c, true, done) })
			wg.Go(func() { r.pump(c, s, false, done) })
			wg.Go(func() { <-done; _ = c.Close(); _ = s.Close() })
		}
	})
	_, port, _ = net.SplitHostPort(l.Addr().String())
	return port
}

func (r *relay) pump(to, from net.Conn, client bool, done <-chan struct{}) {
	defer func() { _ = from.Close(); _ = to.Close() }()
	buf := make([]byte, 16<<10)
	for {
		n, err := from.Read(buf)
		if err != nil {
			return
		}
		r.count(int64(n), client)
		for {
			r.mu.Lock()
			wait, wake := r.stalled || (!client && r.sent > r.holdFrom && r.sent < r.holdTo), r.wake
			r.mu.Unlock()
			if !wait {
				break
			}
			select {
			case <-wake:
			case <-done:
				return
			}
		}
		if _, err := to.Write(buf[:n]); err != nil {
			return
		}
	}
}

func (r *relay) count(n int64, client bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total += n
	if client {
		r.sent += n
	}
	if r.stallAt > 0 && r.total > r.stallAt && !r.stalled {
		r.stalled = true
		r.onStall()
	}
	close(r.wake)
	r.wake = make(chan struct{})
}

// TestHangingServer: a server that stops answering in the middle of a file ends the action
// after its timeout, and a cancelled run ends as well; closing the SFTP connection used to
// wait for an answer of the server.
func TestHangingServer(t *testing.T) {
	data := strings.Repeat("0123456789abcdef", 1<<18) // 4 MiB
	for _, name := range []string{"upload", "download"} {
		for _, end := range []string{"timeout", "cancel"} {
			t.Run(name+" "+end, func(t *testing.T) {
				t.Parallel()
				srv := newTestServer(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				r := &relay{stallAt: 1 << 20, onStall: func() {}}
				with := map[string]any{"ifExists": "replace", "timeout": "2s"}
				if end == "cancel" {
					r.onStall = cancel
					with["timeout"] = "5m"
				}
				local := t.TempDir()
				def := uploadDefinition
				if name == "upload" {
					with["source"], with["target"] = writeFile(t, local, "a.bin", data), "in/"
				} else {
					def = downloadDefinition
					writeFile(t, srv.root, "a.bin", data)
					with["source"], with["target"] = "a.bin", filepath.Join(local, "b.bin")
				}
				conn := srv.conn()
				conn["port"], conn["timeout"] = r.start(t, srv.port), "10s"
				ended := make(chan error, 1)
				go func() {
					_, _, err := execute(ctx, t, def, conn, with)
					ended <- err
				}()
				var err error
				select {
				case err = <-ended:
				case <-time.After(45 * time.Second): // removing the temporary file takes up to 15s
					t.Fatal("the action still runs although the server hangs")
				}
				if end == "cancel" && !errors.Is(err, context.Canceled) {
					t.Errorf("err = %v, want %v", err, context.Canceled)
				}
				if want := "did not finish within 2s (timeout)"; end == "timeout" && (err == nil || !strings.Contains(err.Error(), want)) {
					t.Errorf("err = %v, want %q", err, want)
				}
				if left := tempFiles(t, local); len(left) > 0 {
					t.Errorf("temporary files left: %v", left)
				}
			})
		}
	}
}

// TestUploadConcurrent: an upload sends the next parts of 32 KiB before the answer to the
// first one is there; otherwise the distance to the server decides how long it takes.
func TestUploadConcurrent(t *testing.T) {
	srv := newTestServer(t)
	r := &relay{holdFrom: 256 << 10, holdTo: 512 << 10}
	conn := srv.conn()
	conn["port"] = r.start(t, srv.port)
	data := make([]byte, 4<<20+123)
	_, _ = rand.Read(data)
	if _, _, err := execute(t.Context(), t, uploadDefinition, conn, map[string]any{
		"source": writeFile(t, t.TempDir(), "a.bin", string(data)), "target": "in/", "timeout": "20s"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(srv.root, "in", "a.bin"))
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("the server has %d bytes, want %d with the same content (%v)", len(got), len(data), err)
	}
}
