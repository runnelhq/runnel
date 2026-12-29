package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/runnelhq/runnel/internal/connection"
)

// Check sends GET to the base address of an http connection with its headers and
// sign-in (test of a connection in the editor, S39c1). Any answer means the API was
// reached; 401 and 403 mean the sign-in was refused.
func Check(ctx context.Context, c connection.Resolved) (string, error) {
	p, err := Open(c)
	if err != nil {
		return "", err
	}
	retries := 0
	cl := &Call{API: p, Method: http.MethodGet, Timeout: DefaultTimeout, MaxSize: DefaultMaxSize, RetryAfter: &RetryAfter{MaxRetries: &retries}}
	ans, err := cl.Fetch(ctx, p.base)
	if err != nil {
		return "", err
	}
	where := cl.Where(p.base)
	switch ans.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", fmt.Errorf("%s: the API refused the sign-in (%s)", where, ans.Text)
	}
	return fmt.Sprintf("%s answered %s", where, ans.Text), nil
}
