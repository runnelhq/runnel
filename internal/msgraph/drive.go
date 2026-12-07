package msgraph

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
)

// Drive is a document library of a SharePoint site or the OneDrive of a user.
type Drive struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	WebURL string `json:"webUrl"`
}

// Drive finds the document library of a SharePoint site (site; library by its name, empty:
// the default library) or the OneDrive of a user (user). Exactly one of site and user is
// set.
func (c *Client) Drive(ctx context.Context, site, library, user string) (Drive, error) {
	site, user = strings.TrimSpace(site), strings.TrimSpace(user)
	switch {
	case site == "" && user == "":
		return Drive{}, errors.New("set site (a SharePoint site) or user (a OneDrive)")
	case site != "" && user != "":
		return Drive{}, errors.New("set either site or user, not both")
	case user != "":
		var d Drive
		err := c.JSON(ctx, Request{Method: http.MethodGet, Path: "users/" + url.PathEscape(user) + "/drive", Query: url.Values{"$select": {"id,name,webUrl"}}}, &d)
		if errors.Is(err, fs.ErrNotExist) {
			return Drive{}, fmt.Errorf("user %q has no OneDrive or does not exist", user)
		}
		return d, wrap(err, "cannot read the OneDrive of "+user)
	}
	p, err := SitePath(site)
	if err != nil {
		return Drive{}, err
	}
	var s struct {
		ID string `json:"id"`
	}
	err = c.JSON(ctx, Request{Method: http.MethodGet, Path: p, Query: url.Values{"$select": {"id"}}}, &s)
	if errors.Is(err, fs.ErrNotExist) {
		return Drive{}, fmt.Errorf("site %q does not exist", site)
	}
	if err != nil {
		return Drive{}, wrap(err, "cannot read site "+site)
	}
	sitePath := "sites/" + url.PathEscape(s.ID)
	if strings.TrimSpace(library) == "" {
		var d Drive
		err := c.JSON(ctx, Request{Method: http.MethodGet, Path: sitePath + "/drive", Query: url.Values{"$select": {"id,name,webUrl"}}}, &d)
		return d, wrap(err, "cannot read the document library of site "+site)
	}
	var drives struct {
		Value []Drive `json:"value"`
	}
	err = c.JSON(ctx, Request{Method: http.MethodGet, Path: sitePath + "/drives", Query: url.Values{"$select": {"id,name,webUrl"}}}, &drives)
	if err != nil {
		return Drive{}, wrap(err, "cannot read the document libraries of site "+site)
	}
	return pick(drives.Value, strings.TrimSpace(library), site)
}

// pick returns the library of a name: its display name or the last part of its address
// (e.g. "Shared Documents" for the library shown as "Documents"), ignoring case.
func pick(drives []Drive, library, site string) (Drive, error) {
	var names []string
	for _, d := range drives {
		if strings.EqualFold(d.Name, library) {
			return d, nil
		}
		names = append(names, d.Name)
	}
	for _, d := range drives {
		if u, err := url.Parse(d.WebURL); err == nil && strings.EqualFold(path.Base(u.Path), library) {
			return d, nil
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return Drive{}, fmt.Errorf("site %q has no document library the application may read", site)
	}
	return Drive{}, fmt.Errorf("site %q has no document library %q; there are: %s", site, library, strings.Join(names, ", "))
}

// SitePath returns the request path of a site given as host and path, e.g.
// contoso.sharepoint.com/sites/finance, also as an address from the browser
// (https://contoso.sharepoint.com/sites/finance/Shared%20Documents/Forms/AllItems.aspx).
func SitePath(site string) (string, error) {
	raw := strings.TrimSpace(site)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || strings.ContainsAny(u.Host, ":@") {
		return "", fmt.Errorf("site: %q is not a SharePoint site like contoso.sharepoint.com/sites/finance", site)
	}
	var parts []string
	for part := range strings.SplitSeq(u.Path, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	// A site lives under /sites/<name> or /teams/<name>; what follows in an address from the
	// browser are libraries, folders and pages.
	if len(parts) >= 2 && (strings.EqualFold(parts[0], "sites") || strings.EqualFold(parts[0], "teams")) {
		parts = parts[:2]
	} else if len(parts) > 0 {
		return "", fmt.Errorf("site: %q is not a SharePoint site like contoso.sharepoint.com/sites/finance (only the host for the root site)", site)
	}
	p := "sites/" + url.PathEscape(strings.ToLower(u.Host))
	if len(parts) > 0 {
		p += ":/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]) + ":"
	}
	return p, nil
}

// wrap adds what failed to an error.
func wrap(err error, what string) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*SignInError](err); ok {
		return err
	}
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%s: the application has no permission (grant Sites.Selected for the site, or Sites.ReadWrite.All or Files.ReadWrite.All): %w", what, err)
	}
	return fmt.Errorf("%s: %w", what, err)
}
