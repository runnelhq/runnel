package connections

import (
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
)

// TypeM365 is the connection type of Microsoft 365 through Microsoft Graph: a document
// library in SharePoint Online or the OneDrive of a user, for transfer.* (S92).
const TypeM365 = "m365"

var m365Definition = connection.Definition{
	Type:        TypeM365,
	Label:       "Microsoft 365",
	Category:    connection.CategoryNetwork,
	Icon:        "server",
	Description: "SharePoint Online or OneDrive through Microsoft Graph, signed in as an application",
	Config:      M365{},
	Example: example("sharepoint", "Document library of the finance site", TypeM365,
		"  tenant: contoso.onmicrosoft.com\n  clientId: 00000000-0000-0000-0000-000000000000\n"+
			"  clientSecret: ${secret:m365-client-secret}\n  site: contoso.sharepoint.com/sites/finance\n"+
			"  library: Documents\n"),
	Errors: "Fails when the token request is refused (wrong tenant, clientId or clientSecret), when the application " +
		"has no permission for the site or the OneDrive (Sites.Selected, Sites.ReadWrite.All or Files.ReadWrite.All), " +
		"when the site, the library or the user does not exist, when both or neither of site and user are set, and " +
		"when Microsoft Graph does not answer within timeout.",
	Test: "Gets a token, finds the document library of site (or the OneDrive of user) and lists its top folder. " +
		"Nothing is written.",
	Warn: func(with map[string]any) map[string]string {
		site, _ := with["site"].(string)
		user, _ := with["user"].(string)
		switch {
		case strings.TrimSpace(site) == "" && strings.TrimSpace(user) == "":
			return map[string]string{"site": "transfer actions need site (SharePoint) or user (OneDrive)"}
		case strings.TrimSpace(site) != "" && strings.TrimSpace(user) != "":
			return map[string]string{"user": "set either site or user; transfer actions cannot use both"}
		}
		return nil
	},
}

// M365 are the fields of a connection of type m365.
type M365 struct {
	Tenant       string `json:"tenant" doc:"Tenant in Microsoft Entra (ID or domain, e.g. contoso.onmicrosoft.com)" schema:"required,example=contoso.onmicrosoft.com,group=Sign-in"`
	ClientID     string `json:"clientId" doc:"Application (client) ID of the registered application" schema:"required,example=00000000-0000-0000-0000-000000000000,group=Sign-in"`
	ClientSecret string `json:"clientSecret" doc:"Client secret of the application; use ${secret:NAME}" schema:"required,format=runnel-secret,group=Sign-in"`
	Site         string `json:"site" doc:"SharePoint site as host and path, e.g. contoso.sharepoint.com/sites/finance (also the address from the browser); for the root site only the host" schema:"example=contoso.sharepoint.com/sites/finance,group=Files"`
	Library      string `json:"library" doc:"Document library of the site by its name, e.g. Documents or Shared Documents; empty: the default library of the site" schema:"example=Documents,group=Files"`
	User         string `json:"user" doc:"User whose OneDrive is used instead of a site, as mail address or ID" schema:"example=reports@contoso.com,group=Files"`
	Timeout      string `json:"timeout" doc:"Longest time to get a token and find the library or OneDrive" schema:"format=runnel-duration,default=15s,group=More"`
	GraphURL     string `json:"graphUrl" doc:"Address of Microsoft Graph for a national cloud (https://)" schema:"default=https://graph.microsoft.com/v1.0/,group=More"`
	LoginURL     string `json:"loginUrl" doc:"Address of the sign-in for a national cloud (https://)" schema:"default=https://login.microsoftonline.com/,group=More"`
}
