package reply

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestErr(t *testing.T) {
	const denied = "access denied: the file or folder is read-only, or another program is using it"
	tests := []struct {
		err    error
		status int
		body   Body
	}{
		{Errorf(http.StatusBadRequest, "bad %s", "path"), http.StatusBadRequest, Body{Error: "bad path"}},
		{Coded(http.StatusConflict, "not_local", "elsewhere"), http.StatusConflict, Body{Error: "elsewhere", Code: "not_local"}},
		{fmt.Errorf("wrapped: %w", Errorf(http.StatusGone, "gone")), http.StatusGone, Body{Error: "gone"}},
		{fmt.Errorf("open x: %w", os.ErrNotExist), http.StatusNotFound, Body{Error: "file not found"}},
		{&os.PathError{Op: "write", Path: "/secret/path", Err: syscall.ENOSPC}, http.StatusInsufficientStorage, Body{Error: "the disk is full; free some space and try again"}},
		{&os.PathError{Op: "open", Path: "/secret/path", Err: syscall.EACCES}, http.StatusForbidden, Body{Error: denied}},
		{&os.PathError{Op: "open", Path: "/secret/path", Err: syscall.EROFS}, http.StatusForbidden, Body{Error: denied}},
		{errors.New("broken: /secret/path"), http.StatusInternalServerError, Body{Error: InternalMessage}},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		Err(rec, tt.err)
		var got Body
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if rec.Code != tt.status || got != tt.body {
			t.Errorf("%v: %d %+v, want %d %+v", tt.err, rec.Code, got, tt.status, tt.body)
		}
	}
}

type logRecorder struct {
	*httptest.ResponseRecorder
	logged []error
}

func (l *logRecorder) LogError(err error) { l.logged = append(l.logged, err) }

// An unexpected error answers with a general message; its text goes to the server log.
func TestErrLogsInternalErrors(t *testing.T) {
	rec := &logRecorder{ResponseRecorder: httptest.NewRecorder()}
	Err(rec, errors.New("open /secret/path: permission denied"))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("answer %d %s, want 500 without the details", rec.Code, rec.Body.String())
	}
	if len(rec.logged) != 1 || !strings.Contains(rec.logged[0].Error(), "/secret/path") {
		t.Errorf("logged %v, want the error", rec.logged)
	}
	// Expected errors are answered as they are and not logged.
	Err(rec, Errorf(http.StatusBadRequest, "bad"))
	Err(rec, os.ErrNotExist)
	if len(rec.logged) != 1 {
		t.Errorf("logged %v, want only the internal error", rec.logged)
	}
}

func TestDecodeSmall(t *testing.T) {
	var v struct{ Name string }
	rec := httptest.NewRecorder()
	if !DecodeSmall(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"a"}`)), &v) || v.Name != "a" {
		t.Errorf("valid request: %+v, %d", v, rec.Code)
	}
	for _, body := range []string{`{"other":1}`, `{`} {
		rec := httptest.NewRecorder()
		if DecodeSmall(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), &v) || rec.Code != http.StatusBadRequest {
			t.Errorf("%.20s: accepted or %d", body, rec.Code)
		}
	}
	// A body beyond MaxSmall is rejected with 413, not cut off (which gave 400 "unexpected EOF").
	rec = httptest.NewRecorder()
	big := `{"name":"` + strings.Repeat("x", MaxSmall) + `"}`
	if DecodeSmall(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(big)), &v) || rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("large body: accepted or %d, want 413", rec.Code)
	}
}
