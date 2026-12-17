package mail

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/msgraph"
)

const (
	// maxGraphMail limits a mail sent through Microsoft Graph: Graph takes at most 4 MB per
	// request, and Base64 makes the mail a third larger.
	maxGraphMail = 3_000_000
	// graphTimeout limits sending a mail with an m365 connection without its own timeout.
	graphTimeout = 15 * time.Second
)

// sendGraph sends the mail through Microsoft Graph with an m365 connection (S93): the mail
// as MIME, the same as with smtp, to sendMail of the mailbox of the sender. Graph takes
// the recipients from the headers, Bcc included, and removes Bcc before delivering it.
func (a *sendAction) sendGraph(ctx context.Context, ec *action.ExecContext, conn connection.Resolved) (action.Result, error) {
	var cfg connections.M365
	if err := connections.Builtin().Decode(conn, &cfg); err != nil {
		return action.Result{}, err
	}
	timeout := graphTimeout
	if cfg.Timeout != "" {
		d, err := model.Duration(cfg.Timeout).Value()
		if err != nil {
			return action.Result{}, fmt.Errorf("connection %s: timeout: %w", conn.Name, err)
		}
		timeout = d
	}
	g, err := msgraph.New(msgraph.Config{Tenant: cfg.Tenant, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, GraphURL: cfg.GraphURL, LoginURL: cfg.LoginURL})
	if err != nil {
		return action.Result{}, fmt.Errorf("connection %s: %w", conn.Name, err)
	}
	msg, data, id, err := a.build(ctx, cfg.From, true)
	if err != nil {
		return action.Result{}, err
	}
	if len(data) > maxGraphMail {
		return action.Result{}, fmt.Errorf("attachments: with an m365 connection a mail can have at most %d MB; use an smtp connection for larger mails", maxGraphMail/1_000_000)
	}
	to := msg.recipients()
	ec.Logf(slog.LevelDebug, "sending mail %s to %s through Microsoft Graph as %s", id, strings.Join(to, ", "), msg.From.Address)
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body := []byte(base64.StdEncoding.EncodeToString(data))
	err = g.JSON(sctx, msgraph.Request{
		Method: http.MethodPost,
		Path:   "users/" + url.PathEscape(msg.From.Address) + "/sendMail",
		Header: http.Header{"Content-Type": {"text/plain"}},
		Body:   body,
		Once:   true,
	}, nil)
	if err != nil {
		return action.Result{}, graphSendError(ctx, sctx, conn.Name, timeout, err)
	}
	return sent(ec, id, to, data), nil
}

// graphSendError explains a failed request. Without an answer the mail may have been sent,
// so it is not repeated.
func graphSendError(ctx, sctx context.Context, name string, timeout time.Duration, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var net *msgraph.NetError
	switch {
	case errors.Is(sctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("connection %s: Microsoft Graph did not answer within %s; the mail may have been sent", name, timeout)
	case errors.As(err, &net):
		return fmt.Errorf("connection %s: %w; the mail may have been sent", name, err)
	case isStatus(err, http.StatusGatewayTimeout):
		return fmt.Errorf("connection %s: %w; the mail may have been sent", name, err)
	}
	return fmt.Errorf("connection %s: %w", name, err)
}

func isStatus(err error, status int) bool {
	var gerr *msgraph.Error
	return errors.As(err, &gerr) && gerr.Status == status
}
