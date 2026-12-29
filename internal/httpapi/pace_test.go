package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestPace(t *testing.T) {
	ctx := context.Background()
	start := time.Now()
	p := NewPace(100)
	for range 6 {
		if err := p.wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 45*time.Millisecond {
		t.Errorf("6 requests within %s, want at least 50ms", d)
	}
	// A pause also holds back a request that has its turn already.
	p = NewPace(10)
	_ = p.wait(ctx)
	start = time.Now()
	time.AfterFunc(20*time.Millisecond, func() { p.pause(200 * time.Millisecond) })
	if err := p.wait(ctx); err != nil || time.Since(start) < 200*time.Millisecond {
		t.Errorf("%v after %s", err, time.Since(start))
	}
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	p.pause(time.Minute)
	if err := p.wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	if err := (*Pace)(nil).wait(ctx); err != nil {
		t.Error(err)
	}
}

// An encoded / stays part of a name, e.g. the path of a project in GitLab.
func TestAddressKeepsEncodedSlash(t *testing.T) {
	base, _ := url.Parse("https://h/api/v4/")
	for _, api := range []*API{nil, {base: base}} {
		raw := "/projects/group%2Fname?a=1"
		if api == nil {
			raw = "https://h/api/v4" + raw
		}
		u, err := api.Address(raw, nil)
		if err != nil || u.String() != "https://h/api/v4/projects/group%2Fname?a=1" {
			t.Errorf("%v %v", u, err)
		}
	}
}

func TestNoAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	u, _ := url.Parse(srv.URL)
	call := Call{Method: "GET", Timeout: 10 * time.Millisecond, MaxSize: 10}
	_, err := call.Fetch(context.Background(), u)
	if _, ok := errors.AsType[*NoAnswerError](err); !ok {
		t.Errorf("timeout: %v", err)
	}
	srv.Close()
	_, err = call.Fetch(context.Background(), u)
	if _, ok := errors.AsType[*NoAnswerError](err); !ok {
		t.Errorf("closed: %v", err)
	}
}
