package reply

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestErr(t *testing.T) {
	tests := []struct {
		err    error
		status int
		body   Body
	}{
		{Errorf(http.StatusBadRequest, "bad %s", "path"), http.StatusBadRequest, Body{Error: "bad path"}},
		{Coded(http.StatusConflict, "not_local", "elsewhere"), http.StatusConflict, Body{Error: "elsewhere", Code: "not_local"}},
		{fmt.Errorf("wrapped: %w", Errorf(http.StatusGone, "gone")), http.StatusGone, Body{Error: "gone"}},
		{fmt.Errorf("open x: %w", os.ErrNotExist), http.StatusNotFound, Body{Error: "file not found"}},
		{errors.New("broken"), http.StatusInternalServerError, Body{Error: "broken"}},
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

func TestDecodeSmall(t *testing.T) {
	var v struct{ Name string }
	rec := httptest.NewRecorder()
	if !DecodeSmall(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"a"}`)), &v) || v.Name != "a" {
		t.Errorf("valid request: %+v, %d", v, rec.Code)
	}
	for _, body := range []string{`{"other":1}`, `{`, `{"name":"` + strings.Repeat("x", 64*1024) + `"}`} {
		rec := httptest.NewRecorder()
		if DecodeSmall(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), &v) || rec.Code != http.StatusBadRequest {
			t.Errorf("%.20s: accepted or %d", body, rec.Code)
		}
	}
}
