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

// Err maps an error to a response; errors from Errorf and Coded carry their status.
func Err(w http.ResponseWriter, err error) {
	if he, ok := errors.AsType[*statusError](err); ok {
		JSON(w, he.status, Body{Error: he.msg, Code: he.code})
		return
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		Error(w, http.StatusNotFound, "file not found")
	default:
		Error(w, http.StatusInternalServerError, err.Error())
	}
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

// DecodeSmall reads a small JSON request; on an error it answers 400 and returns false.
func DecodeSmall(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return false
	}
	return true
}
