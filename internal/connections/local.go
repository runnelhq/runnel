package connections

import "github.com/runnelhq/runnel/internal/connection"

// TypeLocal is the connection type of a folder of this computer that transfer.* treats
// like a server (S155, ADR 0022).
const TypeLocal = "local"

var localDefinition = connection.Definition{
	Type:     TypeLocal,
	Label:    "Local folder",
	Category: connection.CategoryNetwork,
	Icon:     "folder",
	Group:    connection.GroupFiles,
	Note:     "stands in for a server",
	Description: "A folder of this computer or of a share that the transfer actions treat like a server, e.g. to " +
		"develop a workflow without one",
	Config:  Local{},
	Example: example("partner-dev", "Stands in for the server of the partner during development", TypeLocal, "  path: data/partner\n"),
	Errors: "Fails when the folder does not exist and lies outside the project folder; inside, a run creates it. " +
		"The path / of the actions is this folder: a path with .. or a link that leads out of it is an error, also " +
		"a link with an absolute target. The type does not reproduce a sign-in, permissions or dropped connections, " +
		"nor what differs between servers: upper and lower case (sftp, s3), folders as prefixes (s3), the clock of " +
		"the server. Run the workflow against a real server before production.",
	Test: "Opens the folder and lists it. Nothing is written; a missing folder inside the project folder is reported, " +
		"not created.",
}

// Local are the fields of a connection of type local.
type Local struct {
	Path string `json:"path" doc:"Folder that stands in for the server, relative to the project folder, absolute or a share (\\\\host\\share)" schema:"required,example=data/partner,group=Folder"`
}
