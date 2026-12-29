package mail

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions/actiontest"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// change runs mail.mark or mail.move and returns the output and the log.
func change(t *testing.T, d action.Definition, conn map[string]any, messages any, with map[string]any) (any, string, error) {
	t.Helper()
	full := map[string]any{"connection": "box", "messages": messages}
	maps.Copy(full, with)
	a, err := d.New(full)
	if err != nil {
		t.Fatal(err)
	}
	var logged []string
	res, err := a.Execute(context.Background(), &action.ExecContext{
		Log: func(level slog.Level, msg string) { logged = append(logged, level.String()+" "+msg) },
		Connection: func(context.Context, string) (connection.Resolved, error) {
			return connection.Resolved{Name: "box", Type: connections.TypeIMAP, With: conn}, nil
		}})
	return res.Output, strings.Join(logged, "\n"), err
}

// subjectsIn returns the subjects of the mails in a folder.
func subjectsIn(t *testing.T, conn map[string]any, folder string) string {
	t.Helper()
	list, _, err := runList(context.Background(), t, conn, map[string]any{"folder": folder})
	if err != nil {
		t.Fatal(err)
	}
	return subjects(list)
}

// threeMails starts a server with three mails A, B and C in the inbox and a folder Done.
func threeMails(t *testing.T) (srv *imapTest, conn map[string]any, id []any) {
	t.Helper()
	srv = startIMAP(t, "none")
	for i, s := range []string{"A", "B", "C"} {
		srv.add(t, "INBOX", "Subject: "+s+"\n\nx\n", day.Add(time.Duration(i)*time.Hour))
	}
	if err := srv.user.Create("Done", nil); err != nil {
		t.Fatal(err)
	}
	conn = srv.with("none")
	for _, s := range ids(t, conn, nil) {
		id = append(id, s)
	}
	return srv, conn, id
}

func TestMark(t *testing.T) {
	_, conn, id := threeMails(t)
	unread := func() string {
		list, _, err := runList(context.Background(), t, conn, map[string]any{"include": "unread"})
		if err != nil {
			t.Fatal(err)
		}
		return subjects(list)
	}
	if n, logged, err := change(t, markDefinition, conn, id[0], map[string]any{"read": true}); err != nil || n != int64(1) || logged != "INFO marked 1 mail" || unread() != "B|C" {
		t.Errorf("%v %q %v, unread %s", n, logged, err, unread())
	}
	// A list, one mail twice.
	if n, _, err := change(t, markDefinition, conn, []any{id[1], id[2], id[1]}, map[string]any{"read": true, "flagged": true}); err != nil || n != int64(2) || unread() != "" {
		t.Errorf("%v %v, unread %s", n, err, unread())
	}
	if _, _, err := change(t, markDefinition, conn, id, map[string]any{"read": false, "flagged": true}); err != nil || unread() != "A|B|C" {
		t.Errorf("%v, unread %s", err, unread())
	}
	// No mails: nothing to do, not even connecting.
	if n, _, err := change(t, markDefinition, nil, []any{}, map[string]any{"read": true}); err != nil || n != int64(0) {
		t.Errorf("%v %v", n, err)
	}
}

func TestMove(t *testing.T) {
	_, conn, id := threeMails(t)
	out, logged, err := change(t, moveDefinition, conn, []any{id[2], id[0]}, map[string]any{"target": "Done"})
	if err != nil || logged != "INFO moved 2 mails to Done" || subjectsIn(t, conn, "INBOX") != "B" || subjectsIn(t, conn, "Done") != "A|C" {
		t.Fatalf("%v %q %v", out, logged, err)
	}
	// The new ids are in the order of messages and find the mails again.
	list, _, _ := runList(context.Background(), t, conn, map[string]any{"folder": "Done"})
	if fmt.Sprint(out) != fmt.Sprint([]any{list[1]["id"], list[0]["id"]}) {
		t.Errorf("ids %v, want %v", out, list)
	}
	// Moved again, together with one that is there already: that one keeps its id.
	moved := out.([]any)
	back, _, err := change(t, moveDefinition, conn, []any{moved[0], id[1]}, map[string]any{"target": "inbox"})
	if err != nil || len(back.([]any)) != 2 || back.([]any)[1] != id[1] || subjectsIn(t, conn, "INBOX") != "B|C" {
		t.Errorf("%v %v", back, err)
	}
	if out, _, err := change(t, moveDefinition, nil, []any{}, map[string]any{"target": "Done"}); err != nil || len(out.([]any)) != 0 {
		t.Errorf("%v %v", out, err)
	}
}

func TestChangeRefused(t *testing.T) {
	_, conn, id := threeMails(t)
	if _, _, err := change(t, moveDefinition, conn, id, map[string]any{"target": "Archive/done"}); err == nil || !strings.Contains(err.Error(), `folder "Archive/done" does not exist; the mailbox has: Done, INBOX`) {
		t.Errorf("missing folder: %v", err)
	}
	if _, _, err := change(t, moveDefinition, conn, id[0], map[string]any{"target": "Done"}); err != nil {
		t.Fatal(err)
	}
	// One of the mails is gone: the others stay as they are.
	want := `1 of 3 mails no longer in folder "INBOX" (moved or deleted); nothing was changed there`
	if out, _, err := change(t, moveDefinition, conn, id, map[string]any{"target": "Done"}); err == nil || !strings.Contains(err.Error(), want) || len(out.([]any)) != 0 {
		t.Errorf("%v %v", out, err)
	}
	if _, _, err := change(t, markDefinition, conn, id, map[string]any{"read": true}); err == nil || !strings.Contains(err.Error(), want) {
		t.Error(err)
	}
	if subjectsIn(t, conn, "INBOX") != "B|C" || len(ids(t, conn, map[string]any{"include": "unread"})) != 2 {
		t.Error("the other mails were changed")
	}
	for _, m := range []any{"x", 5, map[string]any{"id": id[1]}, []any{id[1], true}} {
		if _, _, err := change(t, moveDefinition, conn, m, map[string]any{"target": "Done"}); err == nil || !strings.HasPrefix(err.Error(), "messages: ") {
			t.Errorf("%v: %v", m, err)
		}
	}
	if _, _, err := change(t, markDefinition, conn, make([]any, limitMaxMessages+1), map[string]any{"read": true}); err == nil || !strings.Contains(err.Error(), "1001 mails, more than 1000") {
		t.Error(err)
	}
}

func TestChangeConfig(t *testing.T) {
	actiontest.ConfigError(t, markDefinition, map[string]any{"connection": "box", "messages": "m"}, "set read or flagged")
	actiontest.ConfigError(t, markDefinition, map[string]any{"connection": "box", "messages": "m", "read": true, "timeout": "soon"}, "is not a duration")
	actiontest.ConfigError(t, moveDefinition, map[string]any{"connection": "box", "messages": "m", "target": "Done", "timeout": "soon"}, "is not a duration")
}

// Servers without MOVE: mails are removed only after they were copied, and never with an
// EXPUNGE that would also remove mails others marked for deletion.
func TestMoveWithoutMOVE(t *testing.T) {
	id := mailRef{folder: "INBOX", validity: 7, uid: 9}.String()
	base := map[string]string{
		"LOGIN": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done",
		`LIST "" "*"`:  "* LIST () \"/\" INBOX\n* LIST () \"/\" Done\n{tag} OK done",
		"SELECT":       "* 1 EXISTS\n* OK [UIDVALIDITY 7] ok\n{tag} OK done",
		"UID FETCH":    "* 1 FETCH (UID 9)\n{tag} OK done",
		"UID COPY":     "{tag} OK [COPYUID 3 9 21] done",
		"UID STORE":    "{tag} OK done",
		"UID EXPUNGE":  "* 1 EXPUNGE\n{tag} OK done",
		"EXPUNGE":      "* 1 EXPUNGE\n{tag} OK done",
		"AUTHENTICATE": "{tag} NO",
	}
	for _, c := range []struct {
		name, caps string
		answers    map[string]string
		want, fail string
		seen, not  string
	}{
		{"uidplus", "UIDPLUS", nil, "[" + mailRef{"Done", 3, 21}.String() + "]", "", "UID EXPUNGE 9", "\x00"},
		{"neither", "", nil, "[]", "offers neither MOVE nor UIDPLUS", "LOGIN", "COPY|STORE|EXPUNGE"},
		{"no folder", "UIDPLUS", map[string]string{"UID COPY": "{tag} NO [TRYCREATE] none", `LIST "" "*"`: "* LIST () \"/\" INBOX\n{tag} OK done"}, "[]", `folder "Done" does not exist; the mailbox has: INBOX`, "UID COPY", "STORE|EXPUNGE"},
		{"refused", "UIDPLUS", map[string]string{"UID COPY": "{tag} NO over quota"}, "[]", `cannot move the mails in folder "INBOX" (the server says: over quota)`, "UID COPY", "STORE|EXPUNGE"},
		{"not removed", "UIDPLUS", map[string]string{"UID STORE": "{tag} NO read-only"}, "[]", "were copied to folder \"Done\", but the server did not remove them", "UID STORE", "EXPUNGE"},
		{"no new ids", "UIDPLUS", map[string]string{"UID COPY": "{tag} OK done"}, "[]", "", "UID EXPUNGE 9", "\x00"},
		{"senseless ids", "UIDPLUS", map[string]string{"UID COPY": "{tag} OK [COPYUID 3 1:4000000000 1:4000000000] done"}, "[]", "", "UID EXPUNGE 9", "\x00"},
		{"move", "MOVE UIDPLUS", map[string]string{"UID MOVE": "* OK [COPYUID 3 9 21] moved\n* 1 EXPUNGE\n{tag} OK done"}, "[" + mailRef{"Done", 3, 21}.String() + "]", "", "UID MOVE 9", "COPY|STORE"},
	} {
		t.Run(c.name, func(t *testing.T) {
			answers := maps.Clone(base)
			answers["CAPABILITY"] = "* CAPABILITY IMAP4rev1 " + c.caps + "\n{tag} OK done"
			maps.Copy(answers, c.answers)
			port, seen := scriptedIMAP(t, "* OK hi", answers)
			conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
			out, _, err := change(t, moveDefinition, conn, id, map[string]any{"target": "Done"})
			if fmt.Sprint(out) != c.want || (err == nil) != (c.fail == "") || err != nil && !strings.Contains(err.Error(), c.fail) {
				t.Errorf("%v %v", out, err)
			}
			if !strings.Contains(seen(), c.seen) {
				t.Errorf("no %s in\n%s", c.seen, seen())
			}
			for not := range strings.SplitSeq(c.not, "|") {
				if strings.Contains(seen(), not) {
					t.Errorf("%s in\n%s", not, seen())
				}
			}
		})
	}
}

// A folder the user may only read.
func TestMarkReadOnly(t *testing.T) {
	for flags, want := range map[string]string{
		"":           "cannot mark the mails in folder \"INBOX\" (the server says: read-only)",
		"\\Answered": "the user may only read the folder",
	} {
		port, _ := scriptedIMAP(t, "* OK hi", map[string]string{
			"CAPABILITY": "* CAPABILITY IMAP4rev1\n{tag} OK done", "LOGIN": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done",
			"SELECT":    "* 1 EXISTS\n* OK [UIDVALIDITY 7] ok\n* OK [PERMANENTFLAGS (" + flags + ")] x\n{tag} OK [READ-ONLY] done",
			"UID FETCH": "* 1 FETCH (UID 9)\n{tag} OK done", "UID STORE": "{tag} NO read-only",
		})
		conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
		_, _, err := change(t, markDefinition, conn, mailRef{"INBOX", 7, 9}.String(), map[string]any{"read": true})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", flags, err)
		}
	}
}

// TestRealChange marks and moves mails in Dovecot, into a folder with an umlaut.
func TestRealChange(t *testing.T) {
	conn := realIMAP(t)
	from, to := fillFolder(t, conn("tls")), fillFolder(t, conn("tls"))
	in := func(folder string, with map[string]any) []string {
		full := map[string]any{"folder": folder}
		maps.Copy(full, with)
		return ids(t, conn("tls"), full)
	}
	all := in(from, nil)
	if n, _, err := change(t, markDefinition, conn("starttls"), []any{all[0], all[1]}, map[string]any{"read": true, "flagged": true}); err != nil || n != int64(2) || len(in(from, map[string]any{"include": "read"})) != 2 {
		t.Errorf("%v %v", n, err)
	}
	if _, _, err := change(t, markDefinition, conn("tls"), all[1], map[string]any{"read": false}); err != nil || len(in(from, map[string]any{"include": "unread"})) != 1 {
		t.Error(err)
	}
	if _, _, err := change(t, moveDefinition, conn("tls"), all[0], map[string]any{"target": to + "x"}); err == nil || !strings.Contains(err.Error(), "does not exist") || len(in(from, nil)) != 2 {
		t.Errorf("missing folder: %v", err)
	}
	out, _, err := change(t, moveDefinition, conn("tls"), []any{all[1], all[0]}, map[string]any{"target": to})
	if err != nil || len(out.([]any)) != 2 || len(in(from, nil)) != 0 || len(in(to, nil)) != 4 {
		t.Fatalf("%v %v", out, err)
	}
	// The new ids work.
	if got, err := save(context.Background(), t, conn("tls"), out.([]any)[0].(string), t.TempDir(), map[string]any{"pattern": "*.pdf"}); err != nil || got != "Rechnung März 4711.PDF" {
		t.Errorf("%s %v", got, err)
	}
}
