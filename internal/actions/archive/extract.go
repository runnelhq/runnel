package archive

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions/file"
	"github.com/runnelhq/runnel/internal/atomicfile"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/paths"
)

// archive.extract unpacks a ZIP, TAR or TAR.GZ archive into a folder. Archives often come
// from outside, so entries that would leave the folder stop the action before anything
// is written, links and special files are left out, and the size and number of entries
// are limited. Output: the paths of the unpacked files.
var extractDefinition = action.Definition{
	Type:        "archive.extract",
	Category:    action.CategoryFiles,
	Reach:       action.Outside,
	Label:       "Extract Archive",
	Description: "Unpacks a ZIP, TAR or TAR.GZ archive into a folder; output: the unpacked files",
	Example:     "source: inbox/delivery.zip\ntarget: inbox/delivery\npattern: \"*.csv\"\n",
	Config:      extract{},
	New:         newExtract,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "Paths of the unpacked files"}},
		Errors:  "Fails before anything is written when an entry would leave the folder (.., absolute paths, drive letters, reserved names on Windows), the limits are exceeded or, with ifExists: fail (the default), a file exists. Also fails when the archive cannot be read or unpacks to more than maxSize while writing. Links and special files are left out with a warning.",
		Limits: []string{
			"maxSize limits the total size of the unpacked files (default 1GB); it is counted again while writing, as an archive may state less than it holds.",
			"maxFiles limits the number of entries in the archive (default 10,000).",
		},
	},
}

type extract struct {
	Source   string `json:"source" doc:"Archive to unpack, relative to the project folder or absolute" schema:"required,example=inbox/delivery.zip,path"`
	Target   string `json:"target" doc:"Folder to unpack into; it is created if missing" schema:"required,example=inbox/delivery,path"`
	Format   string `json:"format" doc:"Format of the archive; auto: by the ending of source, else by its content" schema:"enum=auto|zip|tar|tar.gz,default=auto"`
	Pattern  string `json:"pattern" doc:"Only files whose name matches, e.g. *.csv; empty: all files" schema:"example=*.csv"`
	IfExists string `json:"ifExists" doc:"If files exist in the folder: replace them, skip them, or fail before anything is written" schema:"enum=replace|skip|fail,default=fail"`
	MaxSize  string `json:"maxSize" doc:"Largest total size of the unpacked files, e.g. 500MB or 10GB; protects against archives that unpack to far more than they hold" schema:"default=1GB"`
	MaxFiles int    `json:"maxFiles" doc:"Largest number of entries in the archive" schema:"default=10000"`
}

const (
	defaultMaxSize  = 1 << 30
	defaultMaxFiles = 10000
)

func newExtract(with map[string]any) (action.Action, error) {
	a := &extract{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if err := checkFormat(a.Format); err != nil {
		return nil, err
	}
	switch a.IfExists {
	case "", "fail", "replace", "skip":
	default:
		return nil, fmt.Errorf("invalid ifExists %q (expected replace, skip or fail)", a.IfExists)
	}
	if _, err := path.Match(a.Pattern, ""); err != nil {
		return nil, fmt.Errorf("pattern: invalid wildcard pattern %q", a.Pattern)
	}
	if a.MaxFiles < 0 {
		return nil, errors.New("maxFiles: must not be negative")
	}
	if !strings.Contains(a.MaxSize, "${") {
		if _, err := format.ParseSize("maxSize", a.MaxSize, defaultMaxSize); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// member is an entry of an archive with its name as a path inside the folder ("" if it
// would lead outside), its kind and the size it states.
type member struct {
	name    string
	dir     bool
	regular bool
	size    int64
	modTime time.Time
}

func (a *extract) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	maxSize, err := format.ParseSize("maxSize", a.MaxSize, defaultMaxSize)
	if err != nil {
		return action.Result{}, err
	}
	maxFiles := a.MaxFiles
	if maxFiles == 0 {
		maxFiles = defaultMaxFiles
	}
	target := paths.Resolve(ctx, a.Target)
	f, err := os.Open(paths.Resolve(ctx, a.Source))
	if err != nil {
		return action.Result{}, fmt.Errorf("cannot read %q: %w", a.Source, plain(err))
	}
	defer func() { _ = f.Close() }()
	format, err := a.format(f)
	if err != nil {
		return action.Result{}, fmt.Errorf("%s: %w", a.Source, err)
	}
	x := &extraction{extract: a, f: f, format: format, target: target, maxSize: maxSize, maxFiles: maxFiles,
		tooLarge: fmt.Errorf("%s unpacks to more than %s; set maxSize if this is intended", a.Source, a.maxSizeText())}
	skipped, err := x.check(ctx)
	if err != nil {
		if errors.Is(err, x.tooLarge) || ctx.Err() != nil {
			return action.Result{}, err
		}
		return action.Result{}, fmt.Errorf("%s: %w", a.Source, err)
	}
	if skipped > 0 {
		ec.Logf(slog.LevelWarn, "%d %s not unpacked: links and special files are left out", skipped, plural(skipped, "entry"))
	}
	written, err := x.unpack(ctx)
	if err != nil {
		return action.Result{Output: written}, err
	}
	ec.Logf(slog.LevelInfo, "unpacked %d %s from %s into %s", len(written), plural(len(written), "file"), a.Source, a.Target)
	return action.Result{Output: written}, nil
}

// extraction is one run of archive.extract on an opened archive.
type extraction struct {
	*extract
	f        *os.File
	format   string
	target   string
	maxSize  int64
	maxFiles int
	tooLarge error
}

// check is the first pass: it checks every entry before anything is written and returns
// the number of links and special files left out.
func (x *extraction) check(ctx context.Context) (int, error) {
	var count, skipped int
	var stated int64
	err := walk(ctx, x.f, x.format, func(m member, _ func() (io.ReadCloser, error)) error {
		if count++; count > x.maxFiles {
			return fmt.Errorf("the archive has more than %d entries; set maxFiles if this is intended", x.maxFiles)
		}
		switch {
		case m.name == "":
			return errors.New("an entry would be unpacked outside the folder; nothing is unpacked")
		case !m.dir && !m.regular:
			skipped++
		case m.regular && x.wanted(m):
			if stated += m.size; stated > x.maxSize || m.size < 0 {
				return x.tooLarge
			}
			if (x.IfExists == "" || x.IfExists == "fail") && exists(filepath.Join(x.target, filepath.FromSlash(m.name))) {
				return fmt.Errorf("%q already exists in %s (set ifExists: replace or skip)", m.name, x.Target)
			}
		}
		return nil
	})
	return skipped, err
}

// unpack is the second pass: it unpacks and returns the files written. The sizes are
// counted again, since an archive may state less than it holds.
func (x *extraction) unpack(ctx context.Context) ([]any, error) {
	written := []any{}
	var total int64
	err := walk(ctx, x.f, x.format, func(m member, open func() (io.ReadCloser, error)) error {
		dst := filepath.Join(x.target, filepath.FromSlash(m.name))
		switch {
		case m.dir && x.Pattern == "":
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return fmt.Errorf("cannot create %q: %w", dst, plain(err))
			}
			return nil
		case !m.regular || !x.wanted(m) || x.IfExists == "skip" && exists(dst):
			return nil
		}
		n, err := unpack(ctx, open, dst, x.maxSize-total)
		total += n
		switch {
		case errors.Is(err, errTooLarge):
			return x.tooLarge
		case err != nil && ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			return fmt.Errorf("cannot unpack %q from %s: %w", m.name, x.Source, plain(err))
		}
		if !m.modTime.IsZero() {
			_ = os.Chtimes(dst, m.modTime, m.modTime)
		}
		written = append(written, dst)
		return nil
	})
	return written, err
}

// wanted reports whether a file matches the pattern.
func (a *extract) wanted(m member) bool {
	return a.Pattern == "" || file.NameMatches(a.Pattern, path.Base(m.name))
}

func (a *extract) maxSizeText() string {
	if strings.TrimSpace(a.MaxSize) == "" {
		return "1GB"
	}
	return a.MaxSize
}

// format returns the format of the archive: as set, by the name or by the content.
func (a *extract) format(f *os.File) (string, error) {
	if a.Format != "" && a.Format != formatAuto {
		return a.Format, nil
	}
	if format := byName(a.Source); format != "" {
		return format, nil
	}
	if format := byContent(bufio.NewReader(f)); format != "" {
		return format, nil
	}
	return "", errors.New("not a ZIP, TAR or TAR.GZ archive")
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

var errTooLarge = errors.New("too large")

// unpack writes a file via a temporary file next to it, with at most limit bytes, and
// returns the bytes read.
func unpack(ctx context.Context, open func() (io.ReadCloser, error), dst string, limit int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, err
	}
	r, err := open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = r.Close() }()
	tmp, err := atomicfile.Create(dst)
	if err != nil {
		return 0, err
	}
	defer tmp.Discard()
	n, err := io.Copy(tmp, io.LimitReader(ctxReader{ctx.Err, r}, limit+1))
	if err == nil && n > limit {
		err = errTooLarge
	}
	if err != nil {
		return n, err
	}
	return n, tmp.Commit()
}

// visit is called for an entry of an archive; open gives the content of the entry and is
// valid only during the call.
type visit func(m member, open func() (io.ReadCloser, error)) error

// walk calls fn for each entry of the archive in its order.
func walk(ctx context.Context, f *os.File, format string, fn visit) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if format == formatZip {
		return walkZip(ctx, f, fn)
	}
	var r io.Reader = bufio.NewReader(f)
	if format == formatTarGz {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return fmt.Errorf("not a readable TAR.GZ archive (%w)", err)
		}
		defer func() { _ = gz.Close() }()
		r = gz
	}
	return walkTar(ctx, r, fn)
}

func walkZip(ctx context.Context, f *os.File, fn visit) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return fmt.Errorf("not a readable ZIP archive (%w)", err)
	}
	for _, zf := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		mode := zf.Mode()
		m := member{name: clean(zipName(zf)), dir: mode.IsDir(), regular: mode.IsRegular(),
			size: int64(zf.UncompressedSize64), modTime: zf.Modified} //nolint:gosec // a size above MaxInt64 turns negative and is rejected as too large
		if err := fn(m, zf.Open); err != nil {
			return err
		}
	}
	return nil
}

// zipName returns the name of an entry. Without the UTF-8 flag, names are in the code page
// of DOS, as Windows Explorer writes them.
func zipName(zf *zip.File) string {
	if zf.Flags&0x800 == 0 && !isASCII(zf.Name) {
		if d, err := charmap.CodePage437.NewDecoder().String(zf.Name); err == nil {
			return d
		}
	}
	return zf.Name
}

func walkTar(ctx context.Context, r io.Reader, fn visit) error {
	tr := tar.NewReader(ctxReader{ctx.Err, r})
	open := func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("not a readable TAR archive (%w)", err)
		}
		m := member{name: clean(h.Name), dir: h.Typeflag == tar.TypeDir, size: h.Size, modTime: h.ModTime,
			regular: h.Typeflag == tar.TypeReg}
		if err := fn(m, open); err != nil {
			return err
		}
	}
}

// clean returns the name of an entry as a path inside the folder with / as separator;
// empty if it would lead outside: .., absolute paths, drive letters, reserved names.
func clean(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, ":") || !utf8.ValidString(name) ||
		strings.Contains("/"+name+"/", "/../") {
		return ""
	}
	p := path.Clean(name)
	if p == "." || !filepath.IsLocal(filepath.FromSlash(p)) {
		return ""
	}
	return p
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
