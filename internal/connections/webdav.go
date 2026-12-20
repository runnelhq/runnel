package connections

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/httpx"
)

// TypeWebDAV is the connection type of a folder on a WebDAV server for transfer.* (S91,
// ADR 0022), e.g. Nextcloud or ownCloud.
const TypeWebDAV = "webdav"

var webdavDefinition = connection.Definition{
	Type:        TypeWebDAV,
	Label:       "WebDAV folder",
	Category:    connection.CategoryNetwork,
	Icon:        "server",
	Group:       connection.GroupFiles,
	Note:        "Nextcloud, ownCloud, storage box",
	Description: "A folder on a WebDAV server such as Nextcloud, ownCloud or a storage box",
	Config:      WebDAV{},
	Example: example("cloud-archive", "Archive folder in Nextcloud", TypeWebDAV,
		"  url: https://cloud.example.com/remote.php/dav/files/runnel/archive/\n  user: runnel\n"+
			"  password: ${secret:cloud-archive-password}\n"),
	Errors: "Fails when the server does not answer within timeout, refuses user or password, url is no folder on the " +
		"server, or url uses http:// for another host than this computer: the password would travel unencrypted. " +
		"The certificate of the server must be trusted by Windows. Redirects are not followed; set url to the address " +
		"the server names.",
	Test: "Signs in and lists the folder of url (PROPFIND). Nothing is written.",
	Warn: func(with map[string]any) map[string]string {
		raw, _ := with["url"].(string)
		if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Scheme == "http" && !httpx.IsLoopback(u.Host) {
			return map[string]string{"url": fmt.Sprintf("%s is not encrypted (http://); Runnel only signs in over http:// to this computer", raw)}
		}
		return nil
	},
}

// WebDAV are the fields of a connection of type webdav.
type WebDAV struct {
	URL      string `json:"url" doc:"Address of the folder on the server; paths of the actions are relative to it, e.g. https://cloud.example.com/remote.php/dav/files/runnel/" schema:"required,example=https://cloud.example.com/remote.php/dav/files/runnel/,group=Server"`
	User     string `json:"user" doc:"User name" schema:"required,example=runnel,group=Sign-in"`
	Password string `json:"password" doc:"Password of the user, e.g. an app password of Nextcloud; use ${secret:NAME}" schema:"required,format=runnel-secret,group=Sign-in"`
	Timeout  string `json:"timeout" doc:"Longest time to connect and sign in" schema:"format=runnel-duration,default=15s,group=More"`
}
