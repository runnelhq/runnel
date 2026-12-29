package mail

import (
	"bytes"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/emersion/go-message/charset"
	"golang.org/x/net/html"
	"golang.org/x/text/encoding/charmap"
)

// decodeText turns the content of a mail into UTF-8 with \n at the end of lines. The charset comes
// from the sender: if it is missing, unknown or wrong, the text is UTF-8 or else Windows-1252,
// what most programs write that do not name it.
func decodeText(raw []byte, name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	text := ""
	switch name {
	case "", "utf-8", "utf8", "us-ascii", "ascii", "iso-8859-1":
		// Many programs call Windows-1252 iso-8859-1.
	default:
		if r, err := charset.Reader(name, bytes.NewReader(raw)); err == nil {
			if out, err := io.ReadAll(r); err == nil {
				text = string(out)
			}
		}
	}
	if text == "" {
		if text = string(raw); name == "iso-8859-1" || !utf8.Valid(raw) {
			if out, err := charmap.Windows1252.NewDecoder().Bytes(raw); err == nil {
				text = string(out)
			}
		}
	}
	text = strings.TrimPrefix(strings.ToValidUTF8(text, "\uFFFD"), "\uFEFF")
	return strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "").Replace(text)
}

// htmlBreaks are the elements that start a new line.
var htmlBreaks = map[string]bool{"address": true, "article": true, "blockquote": true, "dd": true, "div": true, "dl": true, "dt": true,
	"footer": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hr": true, "li": true, "main": true,
	"ol": true, "p": true, "pre": true, "section": true, "table": true, "tr": true, "ul": true}

// htmlText returns the text of a mail that is HTML only: a line for each paragraph or row of a
// table, its cells separated by tabs. Nothing of the HTML is executed or loaded.
func htmlText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var w plainWriter
	skip, pre := "", 0
	for {
		typ := z.Next()
		switch typ {
		case html.ErrorToken:
			return w.text()
		case html.TextToken:
			if skip == "" {
				w.write(string(z.Text()), pre > 0)
			}
			continue
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
		default:
			continue // comments, also those with rules for Outlook
		}
		raw, _ := z.TagName()
		tag, open := string(raw), typ == html.StartTagToken
		switch tag {
		case "script", "style", "title":
			skip = ""
			if open {
				skip = tag
			}
		case "br":
			w.newline()
		case "td", "th":
			if open {
				w.tab()
			}
		case "pre":
			if open {
				pre++
			} else if typ == html.EndTagToken {
				pre = max(pre-1, 0)
			}
		}
		if htmlBreaks[tag] {
			w.startLine()
		}
	}
}

// plainWriter writes text as a browser shows it: any white space is one space.
type plainWriter struct {
	b     strings.Builder
	line  bool // the line has text
	cell  bool // a cell of a table begins here
	space bool // a space comes before the next word
	empty int  // empty lines before the next word
}

func (w *plainWriter) write(s string, pre bool) {
	for _, r := range s {
		switch {
		case pre && r == '\n':
			w.newline()
		case unicode.IsSpace(r) && (!pre || !w.line):
			w.space = w.line && !w.cell
		default:
			if !w.line {
				if w.b.Len() > 0 {
					w.b.WriteString(strings.Repeat("\n", 1+min(w.empty, 1)))
				}
				w.line, w.empty = true, 0
			} else if w.space {
				w.b.WriteByte(' ')
			}
			w.space, w.cell = false, false
			w.b.WriteRune(r)
		}
	}
}

// startLine ends the line if it has text; newline also adds an empty one.
func (w *plainWriter) startLine() { w.line, w.space, w.cell = false, false, false }

func (w *plainWriter) newline() {
	if !w.line {
		w.empty++
	}
	w.startLine()
}

func (w *plainWriter) tab() {
	if w.line {
		w.b.WriteByte('\t')
		w.space, w.cell = false, true
	}
}

func (w *plainWriter) text() string { return strings.TrimSpace(w.b.String()) }
