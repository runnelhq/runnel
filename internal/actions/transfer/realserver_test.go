package transfer

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

// The tests in this file run against real servers instead of the servers of the tests in
// Go: OpenSSH with SFTP and vsftpd with FTPS. The CI starts both in containers on Linux and
// sets RUNNEL_TEST_TRANSFER=required, so there a missing server fails the tests; elsewhere
// they are skipped. Locally:
//
//	RUNNEL_TEST_SFTP=host:port:user:password:folder
//	RUNNEL_TEST_SFTP_KEY=file with the OpenSSH key of the user, protected with the password
//	RUNNEL_TEST_FTPS=host:port:user:password:folder (TLS explicit)
//	RUNNEL_TEST_SMB=host:port:user:password:share (Samba, S90); folder is the top folder of
//	the share, its field share comes from the last part
//	RUNNEL_TEST_SMB_ENCRYPTED=name of a second share that requires encryption (optional)
//	RUNNEL_TEST_S3=endpoint|accessKey|secretKey|bucket (versitygw or MinIO, S87), e.g.
//	http://127.0.0.1:7070|test|testsecret|runnel; folder is a new prefix in the bucket
//
//	RUNNEL_TEST_WEBDAV=url|user|password (Apache with mod_dav, S91), e.g.
//	  http://127.0.0.1:8088/dav/|runnel|secret
//	RUNNEL_TEST_M365=tenant|clientId|site or user@domain|folder (Microsoft 365, S92) and
//	RUNNEL_TEST_M365_SECRET=client secret of the application; never in the CI
//
// folder is a writable folder of the user on the server; each test works in a new folder
// below it and deletes it at the end.

// realServer returns the fields of a connection to a real server of the given type from the
// environment variable and a new folder for the test on the server.
func realServer(t *testing.T, env, typ string) (map[string]any, string) {
	t.Helper()
	v := os.Getenv(env)
	if v == "" {
		if os.Getenv("RUNNEL_TEST_TRANSFER") == "required" {
			t.Fatalf("%s is not set", env)
		}
		t.Skipf("%s is not set", env)
	}
	parts := strings.SplitN(v, ":", 5)
	if len(parts) != 5 {
		t.Fatalf("%s must be host:port:user:password:folder", env)
	}
	with := map[string]any{"type": typ, "host": parts[0], "port": parts[1], "user": parts[2], "password": parts[3], "timeout": "15s"}
	return with, path.Join(parts[4], fmt.Sprintf("runnel-%s-%d", typ, time.Now().UnixNano()))
}

// sha256Fingerprint finds the fingerprint of a host key (SFTP) or a certificate (FTPS) in
// an error message.
var sha256Fingerprint = regexp.MustCompile(`SHA256:[A-Za-z0-9+/]{43}|(?:[0-9A-F]{2}:){31}[0-9A-F]{2}`)

// trustFromMessage connects without the field of the fingerprint, checks the message and
// sets the fingerprint from it, as an administrator would after checking it.
func trustFromMessage(t *testing.T, with map[string]any, field, want string) {
	t.Helper()
	_, err := Check(context.Background(), resolved(with))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("without %s: %v", field, err)
	}
	if strings.Contains(err.Error(), with["password"].(string)) {
		t.Error("the password is in the message")
	}
	fp := sha256Fingerprint.FindString(err.Error())
	if fp == "" {
		t.Fatalf("no fingerprint in %q", err)
	}
	with[field] = fp
}

// TestRealSFTP covers W68 (1)–(3), (5) and the delete of (7) against OpenSSH.
func TestRealSFTP(t *testing.T) {
	with, folder := realServer(t, "RUNNEL_TEST_SFTP", connections.TypeSFTP)
	trustFromMessage(t, with, "hostKey", "is not known: make sure with the administrator of the server that its fingerprint is SHA256:")
	checkSignIn(t, with)
	roundTrip(t, with, folder, true)

	// A private key with a passphrase instead of the password.
	if file := os.Getenv("RUNNEL_TEST_SFTP_KEY"); file != "" {
		key, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		byKey := maps.Clone(with)
		byKey["privateKey"], byKey["passphrase"] = string(key), with["password"]
		delete(byKey, "password")
		checkSignIn(t, byKey)
		byKey["passphrase"] = "wrong"
		if _, err := Check(context.Background(), resolved(byKey)); err == nil {
			t.Error("signed in with a wrong passphrase")
		}
	} else if os.Getenv("RUNNEL_TEST_TRANSFER") == "required" {
		t.Error("RUNNEL_TEST_SFTP_KEY is not set")
	}

	// Another host key (e.g. after the server was set up again).
	with["hostKey"] = "SHA256:" + strings.Repeat("A", 43)
	if _, err := Check(context.Background(), resolved(with)); err == nil || !strings.Contains(err.Error(), "does not match hostKey") {
		t.Errorf("wrong hostKey: %v", err)
	}
}

// TestRealFTPS covers W69 (1), (5) and the transfers against vsftpd with explicit TLS and a
// self-signed certificate.
func TestRealFTPS(t *testing.T) {
	with, folder := realServer(t, "RUNNEL_TEST_FTPS", connections.TypeFTPS)
	trustFromMessage(t, with, "fingerprint", "is not trusted")
	checkSignIn(t, with)
	// vsftpd has neither MLSD nor MFMT: times only to the minute, not kept (K16).
	roundTrip(t, with, folder, false)

	with["fingerprint"] = strings.Repeat("AB:", 31) + "AB"
	if _, err := Check(context.Background(), resolved(with)); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Errorf("wrong fingerprint: %v", err)
	}
}

// TestRealSMB covers S90 against Samba: sign-in, transfers with umlauts and folders, times,
// moving on the share, wildcards without case, refused sign-in and share, encryption.
func TestRealSMB(t *testing.T) {
	with, folder := realServer(t, "RUNNEL_TEST_SMB", connections.TypeSMB)
	share, folder := path.Dir(folder), path.Base(folder)
	with["share"] = share
	checkSignIn(t, with)
	roundTrip(t, with, folder, true)

	// Moving on the share and wildcards that ignore case.
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	writeFile(t, project, "A.CSV", "a")
	run := func(def action.Definition, args map[string]any) any {
		t.Helper()
		res, _, err := execute(ctx, t, def, with, args)
		if err != nil {
			t.Fatalf("%s: %v", def.Type, err)
		}
		return res.Output
	}
	moved := folder + "-move"
	run(mkdirDefinition, map[string]any{"path": moved})
	t.Cleanup(func() {
		_, _, _ = execute(context.Background(), t, deleteDefinition, with, map[string]any{"path": moved, "recursive": true})
	})
	run(uploadDefinition, map[string]any{"source": "A.CSV", "target": moved + "/"})
	if out := run(moveDefinition, map[string]any{"source": moved + "/*.csv", "target": moved + "/done/"}); !reflect.DeepEqual(out, []any{moved + "/done/A.CSV"}) {
		t.Errorf("move: %v", out)
	}
	if out := run(existsDefinition, map[string]any{"path": moved + "/DONE/a.csv"}); len(out.([]any)) != 1 {
		t.Errorf("exists without case: %v", out)
	}
	// Replacing an existing file keeps one file with the new content.
	writeFile(t, project, "A.CSV", "new")
	run(uploadDefinition, map[string]any{"source": "A.CSV", "target": moved + "/done/", "ifExists": "replace"})
	run(downloadDefinition, map[string]any{"source": moved + "/done/A.CSV", "target": "back/"})
	if read(t, project, "back/A.CSV") != "new" {
		t.Errorf("replaced: %q", read(t, project, "back/A.CSV"))
	}

	wrong := maps.Clone(with)
	wrong["password"] = "wrong-password"
	if _, err := Check(context.Background(), resolved(wrong)); !refused(err) || strings.Contains(err.Error(), "wrong-password") ||
		!strings.Contains(err.Error(), "wrong domain, user or password") {
		t.Errorf("wrong password: %v", err)
	}
	missing := maps.Clone(with)
	missing["share"] = "no-such-share"
	if _, err := Check(context.Background(), resolved(missing)); err == nil || !strings.Contains(err.Error(), `there is no share "no-such-share"`) {
		t.Errorf("unknown share: %v", err)
	}
	if enc := os.Getenv("RUNNEL_TEST_SMB_ENCRYPTED"); enc != "" {
		encrypted := maps.Clone(with)
		encrypted["share"] = enc
		checkSignIn(t, encrypted)
		roundTrip(t, encrypted, folder, true)
	} else if os.Getenv("RUNNEL_TEST_TRANSFER") == "required" {
		t.Error("RUNNEL_TEST_SMB_ENCRYPTED is not set")
	}
}

// TestRealS3 covers transfers, folders as prefixes, moves and uploads in parts against an
// S3-compatible storage (S87).
func TestRealS3(t *testing.T) {
	v := os.Getenv("RUNNEL_TEST_S3")
	if v == "" {
		if os.Getenv("RUNNEL_TEST_TRANSFER") == "required" {
			t.Fatal("RUNNEL_TEST_S3 is not set")
		}
		t.Skip("RUNNEL_TEST_S3 is not set")
	}
	parts := strings.Split(v, "|")
	if len(parts) != 4 {
		t.Fatal("RUNNEL_TEST_S3 must be endpoint|accessKey|secretKey|bucket")
	}
	with := map[string]any{"type": connections.TypeS3, "endpoint": parts[0], "accessKey": parts[1], "secretKey": parts[2],
		"bucket": parts[3], "pathStyle": true, "timeout": "15s"}
	folder := fmt.Sprintf("runnel-s3-%d", time.Now().UnixNano())
	msg, err := Check(context.Background(), resolved(with))
	if err != nil || !strings.HasSuffix(msg, "as "+parts[1]+"; the bucket can be listed") {
		t.Fatalf("Test connection: %q %v", msg, err)
	}
	roundTrip(t, with, folder, false)

	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	run := func(def action.Definition, args map[string]any) any {
		t.Helper()
		res, _, err := execute(ctx, t, def, with, args)
		if err != nil {
			t.Fatalf("%s: %v", def.Type, err)
		}
		return res.Output
	}
	moved := folder + "-move"
	t.Cleanup(func() {
		_, _, _ = execute(context.Background(), t, deleteDefinition, with, map[string]any{"path": moved, "recursive": true})
	})
	// An empty folder stays visible; uploading creates no folder objects.
	run(mkdirDefinition, map[string]any{"path": moved + "/empty"})
	writeFile(t, project, "a.csv", "a")
	run(uploadDefinition, map[string]any{"source": "a.csv", "target": moved + "/in/deep/"})
	if out := run(listDefinition, map[string]any{"folder": moved, "include": "all"}); !reflect.DeepEqual(paths0(out), []string{moved + "/empty", moved + "/in"}) {
		t.Errorf("list: %v", out)
	}
	// Moving a file and a folder copies and deletes; case matters.
	if out := run(moveDefinition, map[string]any{"source": moved + "/in/deep/*.csv", "target": moved + "/done/"}); !reflect.DeepEqual(out, []any{moved + "/done/a.csv"}) {
		t.Errorf("move: %v", out)
	}
	if _, _, err := execute(ctx, t, existsDefinition, with, map[string]any{"path": moved + "/done/A.csv"}); err == nil {
		t.Error("exists with another case found the object")
	}
	run(moveDefinition, map[string]any{"source": moved + "/done", "target": moved + "/archive"})
	if out := run(listDefinition, map[string]any{"folder": moved, "recursive": true}); !reflect.DeepEqual(paths0(out), []string{moved + "/archive/a.csv"}) {
		t.Errorf("after moving the folder: %v", out)
	}
	if _, _, err := execute(ctx, t, uploadDefinition, with, map[string]any{"source": "a.csv", "target": moved + "/archive/"}); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Errorf("upload onto an existing object: %v", err)
	}

	// Uploads and copies in parts, with the smallest part S3 allows.
	part, copyPart := s3Part, s3CopyPart
	s3Part, s3CopyPart = 5<<20, 5<<20
	t.Cleanup(func() { s3Part, s3CopyPart = part, copyPart })
	big := bytes.Repeat([]byte("0123456789abcdef"), (11<<20)/16)
	if err := os.WriteFile(filepath.Join(project, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	run(uploadDefinition, map[string]any{"source": "big.bin", "target": moved + "/big/"})
	run(moveDefinition, map[string]any{"source": moved + "/big/big.bin", "target": moved + "/big/moved.bin"})
	run(downloadDefinition, map[string]any{"source": moved + "/big/moved.bin", "target": "back/"})
	if got, _ := os.ReadFile(filepath.Join(project, "back", "moved.bin")); !bytes.Equal(got, big) {
		t.Errorf("big file: %d bytes back of %d", len(got), len(big))
	}

	wrong := maps.Clone(with)
	wrong["secretKey"] = "wrong-secret-key"
	if _, err := Check(context.Background(), resolved(wrong)); !refused(err) || strings.Contains(err.Error(), "wrong-secret-key") {
		t.Errorf("wrong secret key: %v", err)
	}
	missing := maps.Clone(with)
	missing["bucket"] = "no-such-bucket-runnel"
	if _, err := Check(context.Background(), resolved(missing)); err == nil || !strings.Contains(err.Error(), `there is no bucket "no-such-bucket-runnel"`) {
		t.Errorf("unknown bucket: %v", err)
	}
}

// TestRealWebDAV runs the actions against a WebDAV server: sign-in, transfers with umlauts
// and folders, moving with and without replacing, and the errors of the sign-in.
func TestRealWebDAV(t *testing.T) {
	v := os.Getenv("RUNNEL_TEST_WEBDAV")
	if v == "" {
		if os.Getenv("RUNNEL_TEST_TRANSFER") == "required" {
			t.Fatal("RUNNEL_TEST_WEBDAV is not set")
		}
		t.Skip("RUNNEL_TEST_WEBDAV is not set")
	}
	parts := strings.Split(v, "|")
	if len(parts) != 3 {
		t.Fatal("RUNNEL_TEST_WEBDAV must be url|user|password")
	}
	with := map[string]any{"type": connections.TypeWebDAV, "url": parts[0], "user": parts[1], "password": parts[2], "timeout": "15s"}
	folder := fmt.Sprintf("runnel-webdav-%d", time.Now().UnixNano())
	msg, err := Check(context.Background(), resolved(with))
	if err != nil || !strings.Contains(msg, " as "+parts[1]+"; folder / has ") {
		t.Fatalf("Test connection: %q %v", msg, err)
	}
	roundTrip(t, with, folder, false)

	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	run := func(def action.Definition, args map[string]any) any {
		t.Helper()
		res, _, err := execute(ctx, t, def, with, args)
		if err != nil {
			t.Fatalf("%s: %v", def.Type, err)
		}
		return res.Output
	}
	moved := folder + "-move"
	t.Cleanup(func() {
		_, _, _ = execute(context.Background(), t, deleteDefinition, with, map[string]any{"path": moved, "recursive": true})
	})
	run(mkdirDefinition, map[string]any{"path": moved + "/empty"})
	writeFile(t, project, "a b.csv", "a")
	run(uploadDefinition, map[string]any{"source": "a b.csv", "target": moved + "/in/deep/"})
	if out := run(listDefinition, map[string]any{"folder": moved, "include": "all"}); !reflect.DeepEqual(paths0(out), []string{moved + "/empty", moved + "/in"}) {
		t.Errorf("list: %v", out)
	}
	if out := run(moveDefinition, map[string]any{"source": moved + "/in/deep/*.csv", "target": moved + "/done/"}); !reflect.DeepEqual(out, []any{moved + "/done/a b.csv"}) {
		t.Errorf("move: %v", out)
	}
	run(moveDefinition, map[string]any{"source": moved + "/done", "target": moved + "/archive"})
	if out := run(listDefinition, map[string]any{"folder": moved, "recursive": true}); !reflect.DeepEqual(paths0(out), []string{moved + "/archive/a b.csv"}) {
		t.Errorf("after moving the folder: %v", out)
	}
	if _, _, err := execute(ctx, t, uploadDefinition, with, map[string]any{"source": "a b.csv", "target": moved + "/archive/"}); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Errorf("upload onto an existing file: %v", err)
	}
	writeFile(t, project, "a b.csv", "new")
	run(uploadDefinition, map[string]any{"source": "a b.csv", "target": moved + "/archive/", "ifExists": "replace"})
	run(downloadDefinition, map[string]any{"source": moved + "/archive/a b.csv", "target": "back/"})
	if got := read(t, project, "back/a b.csv"); got != "new" {
		t.Errorf("replaced file: %q", got)
	}
	// Deleting a folder without recursive fails while it has files.
	if _, _, err := execute(ctx, t, deleteDefinition, with, map[string]any{"path": moved + "/archive"}); err == nil {
		t.Error("deleted a folder with files without recursive")
	}

	wrong := maps.Clone(with)
	wrong["password"] = "wrong-password"
	if _, err := Check(context.Background(), resolved(wrong)); !refused(err) || strings.Contains(err.Error(), "wrong-password") {
		t.Errorf("wrong password: %v", err)
	}
	missing := maps.Clone(with)
	missing["url"] = strings.TrimSuffix(parts[0], "/") + "/no-such-folder-runnel/"
	if _, err := Check(context.Background(), resolved(missing)); err == nil || !strings.Contains(err.Error(), "there is no such folder") {
		t.Errorf("unknown folder: %v", err)
	}
}

// paths0 returns the paths of the output of transfer.list.
func paths0(out any) []string {
	var p []string
	for _, e := range out.([]any) {
		p = append(p, e.(map[string]any)["path"].(string))
	}
	return p
}

// checkSignIn runs Test connection of the editor.
func checkSignIn(t *testing.T, with map[string]any) {
	t.Helper()
	msg, err := Check(context.Background(), resolved(with))
	if err != nil || !strings.HasPrefix(msg, fmt.Sprintf("signed in to %s:%s as %s; folder ", with["host"], with["port"], with["user"])) {
		t.Fatalf("Test connection: %q %v", msg, err)
	}
}

// roundTrip uploads a folder with umlauts in its names, lists, downloads and deletes it
// again with recursive: true; times: the server keeps the modification times.
func roundTrip(t *testing.T, with map[string]any, folder string, times bool) {
	t.Helper()
	with = maps.Clone(with) // for the cleanup, after the test changed its fields
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for name, content := range map[string]string{"Grüße/Äpfel ß.csv": "äöü", "Grüße/b.csv": "b", "Grüße/Ordner ö/c.csv": "c"} {
		p := writeFile(t, project, name, content)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	run := func(def action.Definition, args map[string]any) any {
		t.Helper()
		res, _, err := execute(ctx, t, def, with, args)
		if err != nil {
			t.Fatalf("%s: %v", def.Type, err)
		}
		return res.Output
	}
	run(mkdirDefinition, map[string]any{"path": folder})
	t.Cleanup(func() {
		if _, _, err := execute(context.Background(), t, deleteDefinition, with, map[string]any{"path": folder, "recursive": true}); err != nil {
			t.Errorf("delete the folder of the test: %v", err)
		}
	})
	run(uploadDefinition, map[string]any{"source": "Grüße", "target": folder + "/"})

	var got []string
	for _, e := range run(listDefinition, map[string]any{"folder": folder, "recursive": true, "include": "all"}).([]any) {
		m := e.(map[string]any)
		got = append(got, strings.TrimPrefix(m["path"].(string), folder+"/"))
		if times && !m["folder"].(bool) && !m["modified"].(time.Time).Equal(old) {
			t.Errorf("%s: modification time %v", m["path"], m["modified"])
		}
	}
	want := []string{"Grüße", "Grüße/Ordner ö", "Grüße/Ordner ö/c.csv", "Grüße/b.csv", "Grüße/Äpfel ß.csv"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("list: %q", got)
	}

	// A folder is downloaded with its content into the target folder.
	run(downloadDefinition, map[string]any{"source": folder + "/Grüße", "target": "inbox"})
	if read(t, project, "inbox/Äpfel ß.csv") != "äöü" || read(t, project, "inbox/Ordner ö/c.csv") != "c" {
		t.Errorf("downloaded: %v", files(t, filepath.Join(project, "inbox")))
	}

	if out := run(deleteDefinition, map[string]any{"path": folder + "/Grüße", "recursive": true}); !reflect.DeepEqual(out, []any{folder + "/Grüße"}) {
		t.Errorf("delete: %v", out)
	}
	if out := run(listDefinition, map[string]any{"folder": folder, "include": "all"}); len(out.([]any)) != 0 {
		t.Errorf("left after delete: %v", out)
	}
}

// files returns the files below dir, for messages.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, filepath.ToSlash(strings.TrimPrefix(p, dir)))
		}
		return nil
	})
	return out
}

// TestRealM365 covers the manual test of S92 against a document library in SharePoint
// Online or a OneDrive (TESTPLAN): sign-in, transfers with umlauts and folders, times.
func TestRealM365(t *testing.T) {
	v, secret := os.Getenv("RUNNEL_TEST_M365"), os.Getenv("RUNNEL_TEST_M365_SECRET")
	if v == "" || secret == "" {
		t.Skip("RUNNEL_TEST_M365 or RUNNEL_TEST_M365_SECRET is not set")
	}
	parts := strings.Split(v, "|")
	if len(parts) != 4 {
		t.Fatal("RUNNEL_TEST_M365 must be tenant|clientId|site or user|folder")
	}
	with := map[string]any{"type": connections.TypeM365, "tenant": parts[0], "clientId": parts[1], "clientSecret": secret, "site": parts[2]}
	if strings.Contains(parts[2], "@") {
		with["user"] = parts[2]
		delete(with, "site")
	}
	msg, err := Check(context.Background(), resolved(with))
	if err != nil || !strings.Contains(msg, "as "+parts[1]+"; folder / has ") {
		t.Fatalf("Test connection: %q %v", msg, err)
	}
	roundTrip(t, with, path.Join(parts[3], fmt.Sprintf("runnel-m365-%d", time.Now().UnixNano())), true)
	wrong := maps.Clone(with)
	wrong["clientSecret"] = "wrong"
	if _, err := Check(context.Background(), resolved(wrong)); !refused(err) || strings.Contains(err.Error(), secret) {
		t.Errorf("wrong secret: %v", err)
	}
}
