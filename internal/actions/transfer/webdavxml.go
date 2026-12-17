package transfer

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Limits of the answer to PROPFIND (S91), like the listings of the other servers.
var (
	// webdavMaxXML is the largest answer read, in bytes.
	webdavMaxXML int64 = 64 << 20
	// webdavMaxEntries is the most entries of one folder.
	webdavMaxEntries = 100000
)

// davEntry is a file or folder of an answer to PROPFIND.
type davEntry struct {
	segments []string // of the path of href, unescaped
	dir      bool
	size     int64
	mod      time.Time
}

// davResponse is one element response of a multistatus answer (RFC 4918, 14.24).
type davResponse struct {
	Href     string `xml:"DAV: href"`
	Propstat []struct {
		Status string `xml:"DAV: status"`
		Prop   struct {
			ResourceType struct {
				Collection *struct{} `xml:"DAV: collection"`
			} `xml:"DAV: resourcetype"`
			Length   string `xml:"DAV: getcontentlength"`
			Modified string `xml:"DAV: getlastmodified"`
		} `xml:"DAV: prop"`
	} `xml:"DAV: propstat"`
}

// errXMLTooLarge marks an answer larger than webdavMaxXML.
var errXMLTooLarge = errors.New("the answer of the server is too large")

// capped reads at most n bytes and then fails instead of ending early, so that a cut
// answer is not taken for a complete one.
type capped struct {
	r io.Reader
	n int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.n <= 0 {
		return 0, errXMLTooLarge
	}
	if int64(len(p)) > c.n {
		p = p[:c.n]
	}
	n, err := c.r.Read(p)
	c.n -= int64(n)
	return n, err
}

// parseMultistatus reads the answer to PROPFIND: at most webdavMaxXML bytes and
// webdavMaxEntries+1 entries (the folder itself and what is in it). Entries whose href is
// no path are an error; the properties are those of the propstat with status 200.
func parseMultistatus(r io.Reader) ([]davEntry, error) {
	d := xml.NewDecoder(&capped{r: r, n: webdavMaxXML})
	root, err := firstElement(d)
	if err != nil {
		return nil, err
	}
	if root.Name.Space != "DAV:" || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("the server answered with <%s> instead of a WebDAV multistatus", root.Name.Local)
	}
	var out []davEntry
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the answer of the server ends early")
		}
		if err != nil {
			return nil, xmlError(err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return out, nil // of multistatus: the decoder checks that the elements match
		case xml.StartElement:
			if t.Name.Space != "DAV:" || t.Name.Local != "response" {
				if err := d.Skip(); err != nil {
					return nil, xmlError(err)
				}
				continue
			}
			if len(out) > webdavMaxEntries {
				return nil, fmt.Errorf("the folder has more than %d entries", webdavMaxEntries)
			}
			var resp davResponse
			if err := d.DecodeElement(&resp, &t); err != nil {
				return nil, xmlError(err)
			}
			e, err := resp.entry()
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
	}
}

// firstElement returns the root element of an answer.
func firstElement(d *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return xml.StartElement{}, errors.New("the server sent an empty answer")
		}
		if err != nil {
			return xml.StartElement{}, xmlError(err)
		}
		if t, ok := tok.(xml.StartElement); ok {
			return t, nil
		}
	}
}

// xmlError keeps errXMLTooLarge and names other errors as a broken answer.
func xmlError(err error) error {
	if errors.Is(err, errXMLTooLarge) {
		return errXMLTooLarge
	}
	return fmt.Errorf("the server sent a broken answer: %w", err)
}

// entry reads href and the properties of a response.
func (r davResponse) entry() (davEntry, error) {
	u, err := url.Parse(strings.TrimSpace(r.Href))
	if err != nil {
		return davEntry{}, fmt.Errorf("the server sent the invalid href %q", r.Href)
	}
	segs, err := davSegments(u.EscapedPath())
	if err != nil {
		return davEntry{}, fmt.Errorf("the server sent the invalid href %q", r.Href)
	}
	e := davEntry{segments: segs}
	for _, ps := range r.Propstat {
		if !okStatus(ps.Status) {
			continue
		}
		p := ps.Prop
		e.dir = e.dir || p.ResourceType.Collection != nil
		if n, err := strconv.ParseInt(strings.TrimSpace(p.Length), 10, 64); err == nil && n >= 0 {
			e.size = n
		}
		if t, err := http.ParseTime(strings.TrimSpace(p.Modified)); err == nil {
			e.mod = t
		}
	}
	if e.dir {
		e.size = 0
	}
	return e, nil
}

// okStatus reports a status line such as "HTTP/1.1 200 OK".
func okStatus(line string) bool {
	f := strings.Fields(line)
	return len(f) >= 2 && f[1] == "200"
}

// davSegments splits an escaped path into its unescaped parts, without empty ones: a
// name may contain an escaped / (%2F), which stays inside its part.
func davSegments(escaped string) ([]string, error) {
	var out []string
	for s := range strings.SplitSeq(escaped, "/") {
		if s == "" {
			continue
		}
		v, err := url.PathUnescape(s)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
