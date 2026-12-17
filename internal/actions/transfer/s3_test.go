package transfer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/connections"
)

func TestS3Key(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", ".": "", "/a/b/": "a/b", "a//b": "a/b", "../a": "a", "a/../../b": "b"} {
		if got := s3Key(in); got != want {
			t.Errorf("s3Key(%q) = %q, want %q", in, got, want)
		}
	}
	if s3Prefix("/") != "" || s3Prefix("/in/") != "in/" {
		t.Errorf("prefix: %q %q", s3Prefix("/"), s3Prefix("/in/"))
	}
	if got := s3Escape("in/Grüße a+b.csv"); got != "in/Gr%C3%BC%C3%9Fe%20a+b.csv" {
		t.Errorf("escape: %q", got)
	}
}

func TestS3Config(t *testing.T) {
	ok := connections.S3{Bucket: "b", AccessKey: "k", SecretKey: "s"}
	cases := []struct {
		change func(*connections.S3)
		want   string // error, or the address with a leading "="
	}{
		{func(c *connections.S3) { c.Region = "eu-central-1" }, "=s3.eu-central-1.amazonaws.com (bucket b)"},
		{func(*connections.S3) {}, "region: set the region"},
		{func(c *connections.S3) { c.Endpoint = "https://s3.example.com/" }, "=s3.example.com (bucket b)"},
		{func(c *connections.S3) { c.Endpoint = "http://127.0.0.1:9000" }, "=127.0.0.1:9000 (bucket b)"},
		{func(c *connections.S3) { c.Endpoint = "http://localhost:9000" }, "=localhost:9000 (bucket b)"},
		{func(c *connections.S3) { c.Endpoint = "http://s3.example.com" }, "sends the data unencrypted"},
		{func(c *connections.S3) { c.Endpoint = "http://s3.example.com"; c.Insecure = true }, "=s3.example.com (bucket b)"},
		{func(c *connections.S3) { c.Endpoint = "ftp://s3.example.com" }, "must start with https://"},
		{func(c *connections.S3) { c.Endpoint = "s3.example.com" }, "is not an address"},
		{func(c *connections.S3) { c.Endpoint = "https://s3.example.com/bucket" }, "is not an address"},
		{func(c *connections.S3) { c.Endpoint = "https://user:pw@s3.example.com" }, "is not an address"},
		{func(c *connections.S3) { c.Region = "x"; c.Bucket = "a/b" }, "is not the name of a bucket"},
		{func(c *connections.S3) { c.Region = "x"; c.SecretKey = "" }, "set accessKey and secretKey"},
	}
	for i, c := range cases {
		cfg := ok
		c.change(&cfg)
		tg, err := s3Config(cfg)
		switch {
		case strings.HasPrefix(c.want, "="):
			if err != nil || tg.addr != c.want[1:] {
				t.Errorf("%d: %q %v", i, tg.addr, err)
			}
		case err == nil || !strings.Contains(err.Error(), c.want):
			t.Errorf("%d: %v, want %q", i, err, c.want)
		}
	}
	if tg, _ := s3Config(connections.S3{Endpoint: "https://x", Bucket: "b", AccessKey: "k", SecretKey: "s"}); tg.region != s3DefaultRegion {
		t.Errorf("default region: %q", tg.region)
	}
}

// s3Answer starts a storage that answers every request with status and an S3 error code.
func s3Answer(t *testing.T, status int, code string) connections.S3 {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("request without signature")
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>message of %s</Message></Error>`, code, code)
	}))
	t.Cleanup(srv.Close)
	return connections.S3{Endpoint: srv.URL, Bucket: "data", AccessKey: "AKIATEST", SecretKey: "secret-key-text", PathStyle: true, Timeout: "5s"}
}

func TestS3DialError(t *testing.T) {
	cases := []struct {
		status  int
		code    string
		want    string
		refused bool
	}{
		{http.StatusForbidden, "InvalidAccessKeyId", "refused the access key AKIATEST or its secret key: message of InvalidAccessKeyId (InvalidAccessKeyId)", true},
		{http.StatusForbidden, "SignatureDoesNotMatch", "refused the access key AKIATEST", true},
		{http.StatusNotFound, "NoSuchBucket", `there is no bucket "data" at 127.0.0.1:`, false},
		{http.StatusForbidden, "AccessDenied", `the access key AKIATEST may not list the bucket "data"`, false},
		{http.StatusMovedPermanently, "PermanentRedirect", `is not in the region us-east-1`, false},
	}
	for _, c := range cases {
		_, err := dialS3(context.Background(), s3Answer(t, c.status, c.code))
		if err == nil || !strings.Contains(err.Error(), c.want) || refused(err) != c.refused {
			t.Errorf("%s: %v (refused %v)", c.code, err, refused(err))
		}
		if err != nil && strings.Contains(err.Error(), "secret-key-text") {
			t.Errorf("%s: the secret key is in the message", c.code)
		}
	}
}

func TestS3Err(t *testing.T) {
	_, err := dialS3(context.Background(), s3Answer(t, http.StatusServiceUnavailable, "SlowDown"))
	if err == nil || strings.Contains(err.Error(), "operation error") {
		t.Errorf("unavailable: %v", err)
	}
	e := s3Err(errors.New("dial tcp: connection refused"))
	f := &s3FS{}
	if !f.Lost(e) || f.Lost(&s3Error{status: 403, msg: "x"}) || !f.Lost(&s3Error{status: 503, lost: true}) {
		t.Error("Lost")
	}
	if !errors.Is(&s3Error{code: "NoSuchKey"}, fs.ErrNotExist) || !errors.Is(&s3Error{status: 404}, fs.ErrNotExist) ||
		!errors.Is(&s3Error{status: 403, code: "AccessDenied"}, fs.ErrPermission) || errors.Is(&s3Error{status: 403, code: "InvalidAccessKeyId"}, fs.ErrPermission) {
		t.Error("Is")
	}
	if s3Err(nil) != nil || !errors.Is(s3Err(context.Canceled), context.Canceled) {
		t.Error("nil or cancelled")
	}
}

func TestS3Redirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("followed a redirect to another host")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := dialS3(context.Background(), connections.S3{Endpoint: srv.URL, Bucket: "data", AccessKey: "k", SecretKey: "s", PathStyle: true})
	if err == nil {
		t.Error("no error")
	}
}

func TestS3Timeout(t *testing.T) {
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
	cfg := connections.S3{Endpoint: "http://" + ln.Addr().String(), Bucket: "data", AccessKey: "k", SecretKey: "s", PathStyle: true, Timeout: "200ms"}
	if _, err := dialS3(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "did not answer within 200ms") {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dialS3(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
