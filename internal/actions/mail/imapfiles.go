package mail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// maxTextLine is the longest line of a quoted-printable part.
const maxTextLine = 1 << 20

// openFolder opens the folder of a mail from mail.list.
func (b *imapMailbox) openFolder(folder string, validity uint32, readOnly bool) (*imap.SelectData, error) {
	data, err := b.open(folder, readOnly)
	if refused, ok := errors.AsType[*imap.Error](err); ok {
		return nil, fmt.Errorf("the folder %q of the mail cannot be opened (the server says: %s)", folder, serverText(refused))
	}
	if err == nil && data.UIDValidity != validity {
		err = fmt.Errorf("the server has numbered the mails of folder %q anew; list them again with mail.list", folder)
	}
	return data, err
}

// files implements mailbox.
func (b *imapMailbox) files(ctx context.Context, id string, inline bool) ([]mailFile, error) {
	ref, err := parseMailRef(id)
	if err != nil {
		return nil, fmt.Errorf("message: %w", err)
	}
	if _, err := b.openFolder(ref.folder, ref.validity, true); err != nil {
		return nil, b.srv.fail(ctx, err)
	}
	w := &partWalker{inline: inline}
	opts := &imap.FetchOptions{UID: true, BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}
	m, err := b.fetchOne(ctx, ref, opts)
	if err == nil {
		w.walk(m.BodyStructure, "", nil)
	}
	if w.cut {
		err = fmt.Errorf("the mail has more than %d parts or %d levels", maxParts, maxPartDepth)
	}
	if err != nil {
		return nil, b.srv.fail(ctx, err)
	}
	out := make([]mailFile, len(w.list))
	for i, a := range w.list {
		part := w.parts[i]
		out[i] = mailFile{attachment: a, load: func(ctx context.Context, to io.Writer, maxSize int64) error {
			if err := b.load(imap.UID(ref.uid), part, to, maxSize); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if d, ok := errors.AsType[damaged](err); ok {
					return fmt.Errorf("attachment %q %w", a.name, d.error)
				}
				return b.srv.fail(ctx, err)
			}
			return nil
		}}
	}
	return out, nil
}

// fetchOne reads parts of a mail of the open folder.
func (b *imapMailbox) fetchOne(ctx context.Context, ref mailRef, opts *imap.FetchOptions) (*imapclient.FetchMessageBuffer, error) {
	var mail *imapclient.FetchMessageBuffer
	err := b.fetch(ctx, []imap.UID{imap.UID(ref.uid)}, opts, func(m *imapclient.FetchMessageBuffer) {
		if uint32(m.UID) == ref.uid && m.BodyStructure != nil && mail == nil {
			mail = m
		}
	})
	if err == nil && mail == nil {
		err = fmt.Errorf("the mail is no longer in folder %q: it was moved or deleted", ref.folder)
	}
	return mail, err
}

// read implements mailbox.
func (b *imapMailbox) read(ctx context.Context, id string, maxSize int64) (content, error) {
	ref, err := parseMailRef(id)
	if err != nil {
		return content{}, fmt.Errorf("message: %w", err)
	}
	if _, err := b.openFolder(ref.folder, ref.validity, true); err != nil {
		return content{}, b.srv.fail(ctx, err)
	}
	m, err := b.fetchOne(ctx, ref, &imap.FetchOptions{UID: true, InternalDate: true, Envelope: true, Flags: true, RFC822Size: true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true}})
	if err != nil {
		return content{}, b.srv.fail(ctx, err)
	}
	mail := readMail(m, ref)
	out := content{mailInfo: mail.mailInfo, cut: mail.cut}
	var texts, htmls []string
	left := maxSize
	for _, body := range mail.bodies {
		if body.size == 0 {
			continue
		}
		var raw bytes.Buffer
		limited := &limitWriter{w: &raw, left: left}
		if err := b.load(imap.UID(ref.uid), body.mailPart, limited, left); err != nil {
			if limited.exceeded {
				return content{}, errContentSize(maxSize)
			}
			if d, ok := errors.AsType[damaged](err); ok {
				return content{}, fmt.Errorf("the content of the mail %w", d.error)
			}
			return content{}, b.srv.fail(ctx, err)
		}
		left = limited.left
		text := decodeText(raw.Bytes(), body.charset)
		if body.html {
			htmls = append(htmls, text)
			text = htmlText(text)
		}
		if !body.html || body.only {
			texts = append(texts, strings.Trim(text, "\n"))
		}
	}
	out.text, out.html = strings.Join(texts, "\n"), strings.Join(htmls, "\n")
	return out, nil
}

// damaged is a part that cannot be decoded.
type damaged struct{ error }

// load streams a part of a mail without its encoding. If it fails in the middle, the
// connection is closed: the server would send the rest first.
func (b *imapMailbox) load(uid imap.UID, part mailPart, to io.Writer, maxSize int64) error {
	// Quoted-printable needs up to three characters for a byte, and line breaks.
	b.conn.allow(4*maxSize + folderBudget)
	section := &imap.FetchItemBodySection{Part: part.path, Peek: true}
	cmd := b.c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}})
	found := false
	for m := cmd.Next(); m != nil; m = cmd.Next() {
		for item := m.Next(); item != nil; item = m.Next() {
			body, ok := item.(imapclient.FetchItemDataBodySection)
			if !ok || body.Literal == nil || found {
				continue
			}
			found = true
			raw := &countReader{r: body.Literal}
			err := decodePart(raw, part.encoding, to)
			if err == nil {
				_, err = io.Copy(io.Discard, raw) // behind the end of base64
			}
			if err == nil && raw.n != body.Literal.Size() {
				err = io.ErrUnexpectedEOF
			}
			if err != nil {
				_ = b.conn.Close()
				_, _ = io.Copy(io.Discard, raw) // the library goes on only after that
				if raw.n == body.Literal.Size() {
					_ = cmd.Close()
				} // else not: it would read the broken literal again, now used by the library
				return b.tooMuch(err)
			}
		}
	}
	if err := cmd.Close(); err != nil {
		return b.tooMuch(err)
	}
	if !found {
		return errors.New("the server did not send this part of the mail")
	}
	return nil
}

// countReader counts what it reads and never reads again after an error.
type countReader struct {
	r   io.Reader
	n   int64
	err error
}

func (c *countReader) Read(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	c.err = err
	return n, err
}

// decodePart removes the encoding of a part. Mail programs break the rules in many ways, so
// characters that do not belong into base64 are skipped (RFC 2045).
func decodePart(r io.Reader, encoding string, to io.Writer) error {
	switch strings.ToLower(encoding) {
	case "", "7bit", "8bit", "binary":
		_, err := io.Copy(to, r)
		return err
	case "base64":
		d := base64.NewDecoder(base64.RawStdEncoding, &base64Text{r: bufio.NewReader(r)})
		_, err := io.Copy(to, d)
		if _, ok := errors.AsType[base64.CorruptInputError](err); ok {
			return damaged{errors.New("is damaged: its base64 text ends too early")}
		}
		return err
	case "quoted-printable":
		// The reader has no error of its own type; those of the connection come from r.
		// Lines end after 76 characters, but not all programs keep to it.
		src := &countReader{r: r}
		_, err := io.Copy(to, quotedprintable.NewReader(bufio.NewReaderSize(src, maxTextLine)))
		if err != nil && (src.err == nil || errors.Is(src.err, io.EOF)) && (strings.HasPrefix(err.Error(), "quotedprintable: ") || errors.Is(err, bufio.ErrBufferFull)) {
			return damaged{errors.New("is damaged: its quoted-printable text is not valid")}
		}
		return err
	default:
		return damaged{fmt.Errorf("has the unknown encoding %q", headerText(encoding))}
	}
}

// base64Text passes on only the characters of base64, up to the padding.
type base64Text struct {
	r     *bufio.Reader
	ended bool
}

func (t *base64Text) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) && !t.ended {
		c, err := t.r.ReadByte()
		if err != nil {
			if n > 0 && errors.Is(err, io.EOF) {
				return n, nil
			}
			return n, err
		}
		switch {
		case c == '=':
			t.ended = true
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/':
			p[n] = c
			n++
		}
	}
	if n == 0 && t.ended {
		return 0, io.EOF
	}
	return n, nil
}
