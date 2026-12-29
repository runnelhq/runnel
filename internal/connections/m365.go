package connections

import (
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/expr"
)

// TypeM365 is the connection type of Microsoft 365 through Microsoft Graph: a document
// library in SharePoint Online or the OneDrive of a user for transfer.* (S92), requests
// of http.request to Graph (S94) and mails: of mail.send (S93) and of a mailbox (S101c).
const TypeM365 = "m365"

var m365Definition = connection.Definition{
	Type:        TypeM365,
	Label:       "Microsoft 365",
	Category:    connection.CategoryNetwork,
	Icon:        "server",
	Group:       connection.GroupWeb,
	Note:        "SharePoint, OneDrive, mail",
	Description: "Microsoft Graph signed in as an application: SharePoint Online or OneDrive for transfer actions, requests for http.request, http.input and http.lookup, sending and reading mails",
	Config:      M365{},
	Example: example("sharepoint", "Document library of the finance site", TypeM365,
		"  tenant: contoso.onmicrosoft.com\n  clientId: 00000000-0000-0000-0000-000000000000\n"+
			"  clientSecret: ${secret:m365-client-secret}\n  site: contoso.sharepoint.com/sites/finance\n"+
			"  library: Documents\n"),
	Errors: "Fails when the token request is refused (wrong tenant, clientId or clientSecret), when the application " +
		"has no permission for the site or the OneDrive (Sites.Selected, Sites.ReadWrite.All or Files.ReadWrite.All), " +
		"when the site, the library or the user does not exist, when a transfer action uses it without site or user or with both, when url of http.request, http.input or http.lookup is a full address, " +
		"when mail.send has no sender or the application may not send from its mailbox (Mail.Send), " +
		"when another mail action uses it without mailbox or the application may not open it (Mail.Read, to mark or move mails Mail.ReadWrite), and " +
		"when Microsoft Graph does not answer within timeout.",
	Test: "Gets a token; with site (or user) also finds the document library (or the OneDrive) and lists its top folder; with mailbox " +
		"also reads the number of mails in its inbox. " +
		"Nothing is written and no mail is sent, so the permissions to send (Mail.Send) and to mark or move mails (Mail.ReadWrite) are not checked.",
	Warn: func(with map[string]any) map[string]string {
		if text(with, "site") != "" && text(with, "user") != "" {
			return map[string]string{"user": "set either site or user; transfer actions cannot use both"}
		}
		return nil
	},
	Use: m365Use,
}

// m365Use checks a step that uses an m365 connection (S94): transfer actions need a
// library (site or user); http.request, http.input and http.lookup take only addresses relative to Microsoft Graph,
// so that its token goes nowhere else; mail.send needs a sender (S93), the other mail actions a mailbox (S101c).
func m365Use(step string, conn, with map[string]any) []connection.Problem {
	switch {
	case step == "mail.send":
		if text(with, "from") == "" && text(conn, "from") == "" {
			return []connection.Problem{{Field: "connection", Error: true, Message: "the mail has no sender: set from in the action or in the connection"}}
		}
	case strings.HasPrefix(step, "mail."):
		if text(conn, "mailbox") == "" {
			return []connection.Problem{{Field: "connection", Error: true, Message: "the connection names no mailbox: set mailbox in it, e.g. invoices@contoso.com"}}
		}
	case strings.HasPrefix(step, "transfer."):
		if text(conn, "site") == "" && text(conn, "user") == "" {
			return []connection.Problem{{Field: "connection", Message: "the connection names no library: transfer actions need site (SharePoint) or user (OneDrive) in it"}}
		}
	case step == "http.request" || step == "http.input" || step == "http.lookup":
		problems := graphRefs(conn, with)
		raw := text(with, "url")
		if strings.Contains(raw, "{{") || strings.Contains(raw, "${") {
			return problems
		}
		if u, err := url.Parse(raw); err == nil && (u.IsAbs() || u.Host != "") {
			problems = append(problems, connection.Problem{Field: "url", Error: true, Message: "with an m365 connection, url is a path relative to Microsoft Graph, e.g. sites/contoso.sharepoint.com:/sites/finance:/drives, not a full address"})
		}
		return problems
	}
	return nil
}

// graphRefs checks connection.site and connection.drive in the fields of http.request
// (S95) against the parts the connection has.
func graphRefs(conn, with map[string]any) []connection.Problem {
	site, user := text(conn, "site") != "", text(conn, "user") != ""
	var problems []connection.Problem
	for _, field := range slices.Sorted(maps.Keys(with)) {
		if field == "connection" {
			continue
		}
		names, _ := expr.RootUse(with[field], expr.ConnectionRoot)
		switch {
		case slices.Contains(names, "site") && !site:
			problems = append(problems, connection.Problem{Field: field, Error: true, Message: "connection.site: the connection has no site"})
		case slices.Contains(names, "drive") && !site && !user:
			problems = append(problems, connection.Problem{Field: field, Error: true, Message: "connection.drive: the connection has neither site nor user"})
		}
	}
	return problems
}

// otherRefs reports connection.… in the fields of http.request with a connection of
// another type than m365 (S95).
func otherRefs(typ string) func(step string, conn, with map[string]any) []connection.Problem {
	return func(step string, _, with map[string]any) []connection.Problem {
		if step != "http.request" {
			return nil
		}
		var problems []connection.Problem
		for _, field := range slices.Sorted(maps.Keys(with)) {
			if names, other := expr.RootUse(with[field], expr.ConnectionRoot); field != "connection" && (len(names) > 0 || other) {
				problems = append(problems, connection.Problem{Field: field, Error: true, Message: "connection is only available with a connection of type m365, not " + typ})
			}
		}
		return problems
	}
}

// text returns a field as trimmed text; empty if it is missing or no text.
func text(with map[string]any, field string) string {
	s, _ := with[field].(string)
	return strings.TrimSpace(s)
}

// M365 are the fields of a connection of type m365.
type M365 struct {
	Tenant       string `json:"tenant" doc:"Tenant in Microsoft Entra (ID or domain, e.g. contoso.onmicrosoft.com)" schema:"required,example=contoso.onmicrosoft.com,group=Sign-in"`
	ClientID     string `json:"clientId" doc:"Application (client) ID of the registered application" schema:"required,example=00000000-0000-0000-0000-000000000000,group=Sign-in"`
	ClientSecret string `json:"clientSecret" doc:"Client secret of the application; use ${secret:NAME}" schema:"required,format=runnel-secret,group=Sign-in"`
	Site         string `json:"site" doc:"SharePoint site as host and path, e.g. contoso.sharepoint.com/sites/finance (also the address from the browser); for the root site only the host; transfer actions need site or user, the http blocks neither" schema:"example=contoso.sharepoint.com/sites/finance,group=Files"`
	Library      string `json:"library" doc:"Document library of the site by its name, e.g. Documents or Shared Documents; empty: the default library of the site" schema:"example=Documents,group=Files"`
	User         string `json:"user" doc:"User whose OneDrive is used instead of a site, as mail address or ID" schema:"example=reports@contoso.com,group=Files"`
	From         string `json:"from" doc:"Sender of the mails of mail.send if the action names none, e.g. Reports <reports@contoso.com>; the application sends from this mailbox (Mail.Send)" schema:"example=reports@contoso.com,group=Mail"`
	Mailbox      string `json:"mailbox" doc:"Mailbox for mail.list, mail.read, mail.save-attachments, mail.mark and mail.move, also a shared one, as mail address. The application needs Mail.Read, to mark or move mails Mail.ReadWrite; limit it to this mailbox in Exchange, otherwise it can read every mailbox" schema:"example=invoices@contoso.com,group=Mail"`
	Timeout      string `json:"timeout" doc:"Longest time to get a token and find the library or OneDrive, or to send a mail" schema:"format=runnel-duration,default=15s,group=More"`
	GraphURL     string `json:"graphUrl" doc:"Address of Microsoft Graph for a national cloud (https://)" schema:"default=https://graph.microsoft.com/v1.0/,group=More"`
	LoginURL     string `json:"loginUrl" doc:"Address of the sign-in for a national cloud (https://)" schema:"default=https://login.microsoftonline.com/,group=More"`
}
