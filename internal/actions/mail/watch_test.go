package mail

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
)

func openTestWatch(t *testing.T, conn map[string]any, w Watch) *Watched {
	t.Helper()
	box, err := OpenWatch(context.Background(), func(context.Context, string) (connection.Resolved, error) {
		return connection.Resolved{Name: "box", Type: boxType(conn), With: conn}, nil
	}, "box", w)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(box.Close)
	return box
}

// watchFolder tests everything a mail trigger does with a mailbox. folder has the mails First,
// Second and Third (the oldest first, all unread); done is an empty folder, missing none.
func watchFolder(t *testing.T, conn map[string]any, folder, done, missing string) {
	t.Helper()
	ctx := context.Background()
	w := openTestWatch(t, conn, Watch{Folder: folder})
	list := func(w *Watched, limit int, known ...string) (string, []string, map[string]bool) {
		t.Helper()
		mails, there, err := w.List(ctx, known, limit)
		if err != nil {
			t.Fatal(err)
		}
		var subjects, ids []string
		for _, m := range mails {
			subjects, ids = append(subjects, m.Data["subject"].(string)), append(ids, m.ID)
			if m.Received.IsZero() || m.Data["id"] != m.ID || m.Data["read"] != nil || m.Data["attachments"] == nil {
				t.Errorf("%+v", m)
			}
		}
		return strings.Join(subjects, "|"), ids, there
	}
	all, ids, _ := list(w, 100)
	if all != "First|Second|Third" {
		t.Fatal(all)
	}
	if got, _, there := list(w, 1, ids[0]); got != "Second" || !there[ids[0]] || len(there) != 1 {
		t.Errorf("%s %v", got, there)
	}
	if got, _, _ := list(openTestWatch(t, conn, Watch{Folder: folder, Subject: "third"}), 100); got != "Third" {
		t.Error(got)
	}
	if err := w.CheckTargets(ctx, []string{done}); err != nil {
		t.Error(err)
	}
	if err := w.CheckTargets(ctx, []string{done, missing}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("folder %q does not exist", missing)) {
		t.Errorf("%v", err)
	}
	if err := w.CheckTargets(ctx, []string{folder}); err == nil || !strings.Contains(err.Error(), "is the watched folder itself") {
		t.Errorf("%v", err)
	}
	// Marked as read, a mail is gone from the list of unread mails, but still there.
	unread := openTestWatch(t, conn, Watch{Folder: folder, Unread: true})
	if err := unread.MarkRead(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	if got, _, there := list(unread, 100, ids[1]); got != "First|Third" || len(there) != 0 {
		t.Errorf("%s %v", got, there)
	}
	if err := w.Move(ctx, ids[0], done); err != nil {
		t.Fatal(err)
	}
	if err := w.Move(ctx, ids[1], folder); err == nil || !strings.Contains(err.Error(), "is the watched folder itself") {
		t.Errorf("%v", err)
	}
	there, err := w.There(ctx, ids[:2])
	if err != nil || len(there) != 1 || !there[ids[1]] {
		t.Errorf("%v %v", there, err)
	}
	if got, _, there := list(w, 100, ids[0], ids[1]); got != "Third" || len(there) != 1 {
		t.Errorf("%s %v", got, there)
	}
	if got, _, _ := list(openTestWatch(t, conn, Watch{Folder: done}), 100); got != "First" {
		t.Error(got)
	}
}

func TestWatchIMAP(t *testing.T) {
	s := startIMAP(t, "none")
	for _, f := range []string{"Done", "Empty"} {
		if err := s.user.Create(f, nil); err != nil {
			t.Fatal(err)
		}
	}
	for i, subject := range []string{"Third", "First", "Second"} {
		s.add(t, "INBOX", "From: a@example.com\nSubject: "+subject+"\n\nx", day.Add(time.Duration((i+2)%3)*time.Hour))
	}
	conn := map[string]any{"host": s.host, "port": s.port, "tls": "none", "user": imapUser, "password": imapPassword}
	empty := openTestWatch(t, conn, Watch{Folder: "Empty"})
	if mails, there, err := empty.List(context.Background(), nil, 10); err != nil || len(mails)+len(there) != 0 {
		t.Errorf("%v %v %v", mails, there, err)
	}
	if there, err := empty.There(context.Background(), []string{mailRef{"Empty", 1, 1}.String()}); err != nil || len(there) != 0 {
		t.Errorf("%v %v", there, err)
	}
	watchFolder(t, conn, "INBOX", "Done", "Nope")
}

func TestWatchGraph(t *testing.T) {
	g := newGraphBox(t)
	g.page = 2
	g.add(boxMail{subject: "Third", received: day.Add(2 * time.Hour)})
	g.add(boxMail{subject: "First", received: day})
	g.add(boxMail{subject: "Second", received: day.Add(time.Hour)})
	watchFolder(t, g.conn(), "INBOX", "INBOX/Erledigt", "Nope")
	// The inbox under its own name is the same folder.
	w := openTestWatch(t, g.conn(), Watch{Folder: "INBOX"})
	if err := w.CheckTargets(context.Background(), []string{"Posteingang"}); err == nil || !strings.Contains(err.Error(), "is the watched folder itself") {
		t.Errorf("%v", err)
	}
}

// A server that cannot move mails safely is found out before the first run.
func TestWatchNoMove(t *testing.T) {
	port, _ := scriptedIMAP(t, "* OK hi", map[string]string{"CAPABILITY": "* CAPABILITY IMAP4rev1\n{tag} OK done", "LOGIN": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done"})
	w := openTestWatch(t, map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}, Watch{Folder: "INBOX"})
	if err := w.CheckTargets(context.Background(), []string{"Done"}); err == nil || !strings.Contains(err.Error(), "cannot move mails safely") {
		t.Errorf("%v", err)
	}
}

// TestRealWatch does what a mail trigger does with Dovecot, in folders with umlauts.
func TestRealWatch(t *testing.T) {
	conn := realIMAP(t)("tls")
	from, to := fillFolder(t, conn), fillFolder(t, conn)
	w := openTestWatch(t, conn, Watch{Folder: from})
	ctx := context.Background()
	mails, _, err := w.List(ctx, nil, 100)
	if err != nil || len(mails) != 2 {
		t.Fatal(mails, err)
	}
	if err := w.CheckTargets(ctx, []string{to}); err != nil {
		t.Error(err)
	}
	if err := w.CheckTargets(ctx, []string{to + "x"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("%v", err)
	}
	if err := w.Move(ctx, mails[0].ID, to); err != nil {
		t.Fatal(err)
	}
	if err := w.MarkRead(ctx, mails[1].ID); err != nil {
		t.Fatal(err)
	}
	there, err := w.There(ctx, []string{mails[0].ID, mails[1].ID})
	if err != nil || len(there) != 1 || !there[mails[1].ID] {
		t.Errorf("%v %v", there, err)
	}
	if left, known, err := openTestWatch(t, conn, Watch{Folder: from, Unread: true}).List(ctx, []string{mails[1].ID}, 100); err != nil || len(left)+len(known) != 0 {
		t.Errorf("%v %v %v", left, known, err)
	}
}
