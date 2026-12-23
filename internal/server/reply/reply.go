// Package reply writes the JSON answers of the HTTP API of runnel serve: values, errors
// with an optional code for the editor, and small JSON requests.
package reply

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"slices"
	"syscall"

	"github.com/runnelhq/runnel/internal/httpx"
)

// Body is the body of all error responses.
type Body = httpx.ErrorBody

// JSON writes v as indented JSON (readable when the API is used by hand).
func JSON(w http.ResponseWriter, status int, v any) { httpx.WriteJSON(w, status, v, true) }

// Error answers with status and msg.
func Error(w http.ResponseWriter, status int, msg string) {
	JSON(w, status, Body{Error: msg})
}

// InternalMessage answers an unexpected error: its text (paths, system messages) stays
// in the server log.
const InternalMessage = "internal error; the details are in the server log"

// ErrorLogger is a ResponseWriter of the server that writes the details of unexpected
// errors to the server log.
type ErrorLogger interface {
	LogError(err error)
}

// Err maps an error to a response; errors from Errorf and Coded carry their status. Other
// errors answer 500 with InternalMessage, a full disk 507 and denied access
// 403; their text goes to the log of w (ErrorLogger).
func Err(w http.ResponseWriter, err error) {
	if he, ok := errors.AsType[*statusError](err); ok {
		JSON(w, he.status, Body{Error: he.msg, Code: he.code})
		return
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		Error(w, http.StatusNotFound, "file not found")
	default:
		if l, ok := w.(ErrorLogger); ok {
			l.LogError(err)
		}
		status, msg := system(err)
		Error(w, status, msg)
	}
}

// Codes of Windows for errors that syscall does not name.
const (
	winSharingViolation = syscall.Errno(32)
	winHandleDiskFull   = syscall.Errno(39)
	winDiskFull         = syscall.Errno(112)
)

// system returns status and message for an error of the operating system. Those the user can
// do something about get a message of their own, without the path; all others are internal.
func system(err error) (status int, msg string) {
	is := func(codes ...syscall.Errno) bool {
		return slices.ContainsFunc(codes, func(c syscall.Errno) bool { return errors.Is(err, c) })
	}
	windows := runtime.GOOS == "windows"
	switch {
	case is(syscall.ENOSPC), windows && is(winHandleDiskFull, winDiskFull):
		return http.StatusInsufficientStorage, "the disk is full; free some space and try again"
	// Windows also denies access while another program has the file open.
	case errors.Is(err, os.ErrPermission), is(syscall.EROFS), windows && is(winSharingViolation):
		return http.StatusForbidden, "access denied: the file or folder is read-only, or another program is using it"
	}
	return http.StatusInternalServerError, InternalMessage
}

type statusError struct {
	status int
	// code is the code of the response for the editor; empty: none.
	code string
	msg  string
}

func (e *statusError) Error() string { return e.msg }

// Errorf returns an error that Err answers with status.
func Errorf(status int, format string, args ...any) error {
	return &statusError{status: status, msg: fmt.Sprintf(format, args...)}
}

// Coded returns an error that Err answers with status and the code for the editor.
func Coded(status int, code, msg string) error {
	return &statusError{status: status, code: code, msg: msg}
}

// MaxSmall is the largest body DecodeSmall reads.
const MaxSmall = 64 << 10

// DecodeSmall reads a small JSON request; on an error it answers 400 (413 beyond MaxSmall)
// and returns false.
func DecodeSmall(w http.ResponseWriter, r *http.Request, v any) bool {
	return Decode(w, r, v, MaxSmall)
}

// Decode reads a JSON request of at most limit bytes without unknown fields; on an error it
// answers 400 (413 beyond limit) and returns false.
func Decode(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return decoded(w, dec.Decode(v), limit)
}

// DecodeOptional is Decode for a request whose body may be empty; unknown fields are ignored.
func DecodeOptional(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v)
	return errors.Is(err, io.EOF) || decoded(w, err, limit)
}

// decoded answers the error of reading a request, if there is one.
func decoded(w http.ResponseWriter, err error, limit int64) bool {
	if err == nil {
		return true
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		Error(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body too large (at most %d KiB)", limit>>10))
		return false
	}
	Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
	return false
}
