package connections

import "github.com/runnelhq/runnel/internal/connection"

// TypeSMB is the connection type of a Windows share or a NAS over SMB 2 and 3 for
// transfer.*, with a sign-in of its own (S90, ADR 0022).
const TypeSMB = "smb"

var smbDefinition = connection.Definition{
	Type:        TypeSMB,
	Label:       "SMB share",
	Category:    connection.CategoryNetwork,
	Icon:        "server",
	Group:       connection.GroupFiles,
	Note:        "Windows share or NAS",
	Description: "A Windows share or a NAS over SMB 2 or 3, signed in as its own user",
	Config:      SMB{},
	Example: example("archive-share", "Archive share on the file server", TypeSMB,
		"  host: fileserver.example.com\n  share: archive\n  domain: EXAMPLE\n  user: runnel\n"+
			"  password: ${secret:archive-share-password}\n"),
	Errors: "Fails when the server does not answer within timeout, the sign-in is refused (domain, user or password), " +
		"the server would only let in a guest, the share does not exist or the user may not open it, or the server " +
		"does not sign its messages. SMB 1 is not supported. Runnel encrypts when the server or the share asks for it " +
		"(Windows: Set-SmbShare -EncryptData $true; Samba: smb encrypt = required).",
	Test: "Connects, signs in, opens the share and lists its top folder. Nothing is written.",
}

// SMB are the fields of a connection of type smb.
type SMB struct {
	Host     string `json:"host" doc:"Name or address of the server" schema:"required,example=fileserver.example.com,group=Server"`
	Port     string `json:"port" doc:"TCP port; empty: 445" schema:"example=445,group=Server"`
	Share    string `json:"share" doc:"Name of the share, without \\\\host\\, e.g. archive" schema:"required,example=archive,group=Server"`
	Domain   string `json:"domain" doc:"Domain of the user; empty: an account of the server itself" schema:"example=EXAMPLE,group=Sign-in"`
	User     string `json:"user" doc:"User name for the sign-in" schema:"required,example=runnel,group=Sign-in"`
	Password string `json:"password" doc:"Password of the user; use ${secret:NAME}" schema:"required,format=runnel-secret,group=Sign-in"`
	Timeout  string `json:"timeout" doc:"Longest time to connect and sign in" schema:"format=runnel-duration,default=15s,group=More"`
}
