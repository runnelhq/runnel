// Package mail contains the actions of the namespace "mail" (ADR 0022, section 7):
// mail.send sends mails through the mail server of an smtp connection (S62a), mail.list
// lists the mails of a mailbox (S101a2), mail.save-attachments saves files from them (S101b1),
// mail.mark and mail.move change them (S101b2), mail.read reads their content (S101d).
//
// Each action lives in a file of its own (<name>.go) with its tests next to it;
// message.go builds the mail (MIME), smtp.go speaks to the mail server. mailbox.go is what
// the reading actions know of a mailbox; imap.go, imaplist.go, imapfiles.go and
// imapchange.go implement it for imap, the only files that use the IMAP library. filename.go makes the names of
// attachments safe, bodytext.go reads the text of a mail. graph.go sends mails through
// Microsoft Graph, graphmailbox.go implements the mailbox for m365 (S101c).
package mail

import "github.com/runnelhq/runnel/internal/action"

// Register adds all actions of the namespace "mail" to a registry.
func Register(r *action.Registry) {
	r.Register(sendDefinition)
	r.Register(listDefinition)
	r.Register(readDefinition)
	r.Register(saveAttachmentsDefinition)
	r.Register(markDefinition)
	r.Register(moveDefinition)
}
