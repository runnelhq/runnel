package editing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// ConnectionTestTimeout limits a test of a connection (ADR 0022, section 8).
var ConnectionTestTimeout = 15 * time.Second

// testRequest names the environment whose variables and secrets the test uses; empty:
// the default environment of the project.
type testRequest struct {
	Environment string `json:"environment"`
}

// ConnectionTestResult answers POST /connections/{name}/test. A failed test is an answer too
// (200 with ok false): the message says what went wrong, without values of secrets.
type ConnectionTestResult struct {
	OK          bool   `json:"ok"`
	Message     string `json:"message"`
	Environment string `json:"environment,omitempty"`
	DurationMS  int64  `json:"durationMs"`
}

// TestConnection tests a saved connection of the project (S39c1): only files of
// the project, never hosts sent with the request; at most one test per connection at a
// time and ConnectionTestTimeout for each.
func (api *API) TestConnection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req testRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		reply.Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	p, err := api.Proj.Load()
	if err != nil {
		reply.Error(w, http.StatusUnprocessableEntity, "the project cannot be read; see Problems")
		return
	}
	if p.Connections[name] == nil {
		reply.Error(w, http.StatusNotFound, fmt.Sprintf("connection %q not found, or its file has errors (see Problems)", name))
		return
	}
	env := req.Environment
	if env == "" {
		env = p.DefaultEnvironment
	}
	if env != "" && p.Environments[env] == nil {
		reply.Error(w, http.StatusBadRequest, fmt.Sprintf("environment %q not found", env))
		return
	}
	if _, busy := api.Testing.LoadOrStore(name, true); busy {
		reply.Error(w, http.StatusConflict, fmt.Sprintf("connection %s is being tested already", name))
		return
	}
	defer api.Testing.Delete(name)

	ctx, cancel := context.WithTimeout(paths.WithBase(r.Context(), api.Proj.Dir), ConnectionTestTimeout)
	defer cancel()
	start := time.Now()
	res := ConnectionTestResult{Environment: env}
	c, mask, err := prepare.ResolveConnection(ctx, p, env, name, api.Secrets)
	if err == nil {
		res.Message, err = prepare.TestConnection(ctx, api.Proj.Dir, c, mask)
	}
	res.DurationMS = time.Since(start).Milliseconds()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.Message = fmt.Sprintf("no answer within %s", ConnectionTestTimeout)
	case err != nil:
		res.Message = err.Error()
	default:
		res.OK = true
	}
	// Secrets and values of ${env:…} never leave in a message.
	if mask != nil {
		res.Message = mask.String(res.Message)
	}
	reply.JSON(w, http.StatusOK, res)
}
