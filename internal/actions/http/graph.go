package http

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/msgraph"
)

// graphTimeout limits finding the library of a connection without its own timeout.
const graphTimeout = 15 * time.Second

// connectionValues returns the root connection of http.request (S95): site and drive of
// an m365 connection as addresses relative to Microsoft Graph. drive looks up the library
// by its name when the connection names one; the other values need no request.
func connectionValues(ctx context.Context, c connection.Resolved, uses func(string) bool) (map[string]any, error) {
	if c.Type != connections.TypeM365 {
		return nil, fmt.Errorf("connection: connection.site and connection.drive need a connection of type m365; %s has type %s", c.Name, c.Type)
	}
	var cfg connections.M365
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	site := strings.TrimSpace(cfg.Site)
	out := map[string]any{}
	if site != "" {
		p, err := msgraph.SitePath(site)
		if err != nil {
			return nil, fmt.Errorf("connection %s: %w", c.Name, err)
		}
		out["site"] = p
	}
	if uses("site") && site == "" {
		return nil, fmt.Errorf("connection.site: connection %s has no site", c.Name)
	}
	if !uses("drive") {
		return out, nil
	}
	drive, err := graphDrive(ctx, c.Name, cfg, out["site"])
	if err != nil {
		return nil, err
	}
	out["drive"] = drive
	return out, nil
}

// graphDrive returns the address of the library or OneDrive of a connection.
func graphDrive(ctx context.Context, name string, cfg connections.M365, site any) (string, error) {
	user, library := strings.TrimSpace(cfg.User), strings.TrimSpace(cfg.Library)
	switch {
	case user != "" && site != nil:
		return "", fmt.Errorf("connection.drive: connection %s has both site and user", name)
	case user != "":
		return "users/" + url.PathEscape(user) + "/drive", nil
	case site == nil:
		return "", fmt.Errorf("connection.drive: connection %s has neither site nor user", name)
	case library == "":
		return site.(string) + "/drive", nil
	}
	timeout := graphTimeout
	if cfg.Timeout != "" {
		d, err := model.Duration(cfg.Timeout).Value()
		if err != nil {
			return "", fmt.Errorf("connection %s: timeout: %w", name, err)
		}
		timeout = d
	}
	g, err := msgraph.New(msgraph.Config{Tenant: cfg.Tenant, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, GraphURL: cfg.GraphURL, LoginURL: cfg.LoginURL})
	if err != nil {
		return "", fmt.Errorf("connection %s: %w", name, err)
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d, err := g.Drive(dctx, cfg.Site, library, "")
	if err != nil {
		if ctx.Err() == nil && errors.Is(dctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("connection.drive: Microsoft Graph did not answer within %s", timeout)
		}
		return "", fmt.Errorf("connection.drive: connection %s: %w", name, err)
	}
	return "drives/" + url.PathEscape(d.ID), nil
}
