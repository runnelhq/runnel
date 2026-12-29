package connections

import (
	"fmt"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/httpx"
)

// TypeIMAP is the connection type of a mailbox for reading mails (ADR 0022, S101).
const TypeIMAP = "imap"

var imapDefinition = connection.Definition{
	Type:        TypeIMAP,
	Label:       "IMAP",
	Category:    connection.CategoryNetwork,
	Icon:        "mail",
	Group:       connection.GroupWeb,
	Note:        "reading mails",
	Description: "A mailbox on a mail server for reading mails",
	Config:      IMAP{},
	Example: example("invoices", "Mailbox for incoming invoices", TypeIMAP,
		"  host: imap.example.com\n  user: invoices@example.com\n  password: ${secret:invoices-password}\n"),
	Errors: "Fails when the server does not answer within timeout, does not offer STARTTLS (tls: starttls), or " +
		"refuses the sign-in. Without fingerprint the certificate must be trusted by the system; the message names " +
		"the SHA256 fingerprint to check with the administrator of the server. With oauth2 also when clientId, " +
		"clientSecret or tenant (or tokenUrl) is missing, the token request is refused or the application may not " +
		"open the mailbox (Office 365: permission IMAP.AccessAsApp and access to the mailbox in Exchange). A " +
		"password or token is never sent unencrypted (tls: none) to another computer.",
	Test: "Connects, starts TLS as set in tls, signs in (with oauth2 after getting a token) and opens the inbox " +
		"read-only. Mails stay unread.",
	Warn: func(with map[string]any) map[string]string {
		// A mail server on the own computer (e.g. a test server) needs no encryption.
		if v, _ := with["tls"].(string); v == "none" && !httpx.IsLoopback(fmt.Sprint(with["host"])) {
			return map[string]string{"tls": "runs refuse the connection, as the password would be sent unencrypted; use tls or starttls"}
		}
		return nil
	},
}

// IMAP are the fields of a connection of type imap.
type IMAP struct {
	Host        string `json:"host" doc:"Name or address of the mail server" schema:"required,example=imap.example.com,group=Server"`
	Port        string `json:"port" doc:"TCP port; empty: 993 with tls, 143 with starttls and none" schema:"example=993,group=Server"`
	TLS         string `json:"tls" doc:"Encryption: tls (from the start, port 993), starttls (port 143) or none (only for a server on this computer); the certificate is always checked" schema:"enum=tls|starttls|none,default=tls,group=Security"`
	ServerName  string `json:"serverName" doc:"Name in the certificate of the server if it differs from host, e.g. when host is an address" schema:"example=imap.example.com,group=Security"`
	Fingerprint string `json:"fingerprint" doc:"SHA256 fingerprint of the certificate of a server with its own (self-signed) certificate, e.g. AB:CD:…; several separated by spaces. With it Runnel accepts only this certificate; without it the certificate must be trusted by Windows" schema:"example=AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89,group=Security"`
	Auth        string `json:"auth" doc:"Sign-in: basic (user and password) or oauth2 (an application registered in Microsoft Entra, e.g. for Office 365)" schema:"enum=basic|oauth2,default=basic,group=Sign-in"`
	User        string `json:"user" doc:"User name for the sign-in, often the mail address; with oauth2 the address of the mailbox" schema:"required,example=invoices@example.com,group=Sign-in"`
	Password    string `json:"password" doc:"Password of the user; use ${secret:NAME}" schema:"format=runnel-secret,group=Sign-in"`
	Timeout     string `json:"timeout" doc:"Longest time to connect and sign in, including the token request of oauth2" schema:"format=runnel-duration,default=15s,group=More"`

	Tenant       string `json:"tenant" doc:"Tenant in Microsoft Entra (ID or domain, e.g. contoso.onmicrosoft.com); gives the token address" schema:"example=contoso.onmicrosoft.com,only=auth:oauth2,group=Sign-in"`
	ClientID     string `json:"clientId" doc:"Application (client) ID of the registered application" schema:"example=00000000-0000-0000-0000-000000000000,only=auth:oauth2,group=Sign-in"`
	ClientSecret string `json:"clientSecret" doc:"Client secret of the application; use ${secret:NAME}" schema:"format=runnel-secret,only=auth:oauth2,group=Sign-in"`
	Scope        string `json:"scope" doc:"Scope of the token" schema:"default=https://outlook.office365.com/.default,only=auth:oauth2,group=Sign-in"`
	TokenURL     string `json:"tokenUrl" doc:"Token address of another provider (https://); empty: that of the tenant at Microsoft" schema:"example=https://login.example.com/oauth2/token,only=auth:oauth2,group=Sign-in"`
}
