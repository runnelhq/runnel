package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
)

// Files of the building blocks (ADR 0032): the kind of a file comes from the ending of
// its name, its name from the file name without the ending; the folder has no meaning.
// project.yaml is the only fixed file name (the anchor of the project folder).

// Endings of the files of the building blocks.
const (
	WorkflowEnding    = ".workflow.yaml"
	PipelineEnding    = ".pipeline.yaml"
	EnvironmentEnding = ".environment.yaml"
	ConnectionEnding  = ".connection.yaml"
	TriggerEnding     = ".trigger.yaml"
	PluginEnding      = ".plugin.yaml"
)

// blockKinds are the kinds of building blocks with their endings, in the order of messages.
var blockKinds = []struct{ kind, ending string }{
	{KindWorkflow, WorkflowEnding},
	{KindPipeline, PipelineEnding},
	{KindEnvironment, EnvironmentEnding},
	{KindConnection, ConnectionEnding},
	{KindTrigger, TriggerEnding},
	{KindPlugin, PluginEnding},
	{KindAction, ActionEnding},
	{KindTest, TestEnding},
}

// Ending returns the file name ending of a kind of building block, e.g.
// ".connection.yaml"; "" for other kinds.
func Ending(kind string) string {
	for _, k := range blockKinds {
		if k.kind == kind {
			return k.ending
		}
	}
	return ""
}

// KindOf returns the kind of building block of a file by the ending of its name, e.g.
// Connection for crm/erp.connection.yaml; "" for other files (also for a file named only
// by the ending, such as ".workflow.yaml", which is hidden).
func KindOf(file string) string {
	base := baseName(file)
	for _, k := range blockKinds {
		if len(base) > len(k.ending) && strings.HasSuffix(base, k.ending) {
			return k.kind
		}
	}
	return ""
}

// NameOf returns the name of a building block from its file: the file name without its
// ending (crm/erp.connection.yaml → erp); for files without the ending of a building
// block without .yaml (or .yml), e.g. a text from the editor or a file given to
// runnel run.
func NameOf(file string) string {
	base := baseName(file)
	if kind := KindOf(base); kind != "" {
		return strings.TrimSuffix(base, Ending(kind))
	}
	if b, ok := strings.CutSuffix(base, ".yaml"); ok {
		return b
	}
	return strings.TrimSuffix(base, ".yml")
}

// FileName returns the file name of a building block: name and ending, e.g. erp.connection.yaml.
func FileName(kind, name string) string { return name + Ending(kind) }

// baseName is the last element of a path with / or \ (files written on Windows).
func baseName(file string) string { return path.Base(slash(file)) }

// ValidName reports whether a name of a building block is valid: lowercase letters,
// digits and -, starting with a letter (like the names of plugins and types).
func ValidName(name string) bool { return pluginNamePattern.MatchString(name) }

// nameRule describes valid names for messages.
const nameRule = "lowercase letters, digits and -, starting with a letter"

// blockName returns the name of the building block read from the file of src and checks
// it: a file with the ending of its kind needs a valid name; a file with the ending of
// another kind is an error (the content must match the ending). Files without an ending
// of a building block (tests, texts from the editor) get the name of their base name.
func blockName(src *source, kind string) (string, Errors) {
	name := NameOf(src.name)
	switch fileKind := KindOf(src.name); {
	case fileKind == "":
		return name, nil
	case fileKind != kind:
		return name, Errors{src.errorf("$.kind", "the file name ends with %s (%s), but the file is read as %s; rename it to %s",
			Ending(fileKind), article(fileKind), article(kind), FileName(kind, name))}
	case !ValidName(name):
		return name, Errors{{File: src.name, Msg: fmt.Sprintf("invalid %s name %q in the file name (%s)", strings.ToLower(kind), name, nameRule)}}
	}
	return name, nil
}

// article returns the kind in lowercase with "a" or "an".
func article(kind string) string {
	k := strings.ToLower(kind)
	if strings.ContainsAny(k[:1], "aeiou") {
		return "an " + k
	}
	return "a " + k
}

// Block is a building block found in the project folder.
type Block struct {
	Kind string
	Name string
	// Path is the file relative to the project folder, with "/".
	Path string
}

// Blocks is the directory of the building blocks of a project (ScanProject): the files
// by kind and name, and the problems with names. A nil *Blocks has no blocks. Blocks with problems (invalid or
// duplicate names, a plugin outside a folder of its own) are not in it.
type Blocks struct {
	// Dir is the project folder as passed to ScanProject.
	Dir string
	// found are all files with an ending, also those with problems.
	found  []Block
	list   []Block
	byKind map[string]map[string]Block
	errs   map[string]Errors
	size   FolderSize
	// content are texts read instead of the saved files (WithContent), by Path.
	content map[string][]byte
}

// WithContent returns a copy of b that reads the block rel (relative to the project
// folder, with "/") from data instead of its saved file, e.g. the unsaved state of the
// editor; b itself is not changed.
func (b *Blocks) WithContent(rel string, data []byte) *Blocks {
	if b == nil {
		return nil
	}
	c := *b
	c.content = make(map[string][]byte, len(b.content)+1)
	maps.Copy(c.content, b.content)
	c.content[slash(rel)] = data
	return &c
}

// WithNew returns a copy of b with a new building block rel (relative to the project
// folder, with "/") read from data, e.g. a file about to be created (E45). It is false
// if rel has no ending of a kind or an invalid name, or a block of its kind and name
// exists; b itself is not changed.
func (b *Blocks) WithNew(rel string, data []byte) (*Blocks, bool) {
	rel = slash(rel)
	kind, name := KindOf(rel), NameOf(rel)
	if b == nil || kind == "" || !ValidName(name) || len(b.Others(kind, name, "")) > 0 {
		return nil, false
	}
	c := b.WithContent(rel, data)
	nb := Block{Kind: kind, Name: name, Path: rel}
	byPath := func(x, y Block) int { return strings.Compare(x.Path, y.Path) }
	c.found = append(slices.Clone(b.found), nb)
	slices.SortFunc(c.found, byPath)
	c.list = append(slices.Clone(b.list), nb)
	slices.SortFunc(c.list, byPath)
	c.byKind = make(map[string]map[string]Block, len(b.byKind)+1)
	for k, m := range b.byKind {
		c.byKind[k] = maps.Clone(m)
	}
	if c.byKind[kind] == nil {
		c.byKind[kind] = map[string]Block{}
	}
	c.byKind[kind][name] = nb
	return c, true
}

// MaxProjectEntries limits the files and folders ScanProject reads (ADR 0032): large data
// folders do not belong in the project folder. A variable for tests.
var MaxProjectEntries = 100_000

// ErrTooManyEntries is returned (wrapped) by ScanProject beyond MaxProjectEntries.
var ErrTooManyEntries = errors.New("too many files and folders in the project folder")

// FolderSize is how many files and folders ScanProject has read in a project folder.
type FolderSize struct {
	// Entries counts all files and folders.
	Entries int
	// Largest is the folder directly in the project folder with the most entries, its
	// subfolders included, and InLargest their number; empty if there is no folder.
	Largest   string
	InLargest int
}

// Size returns the size of the project folder.
func (b *Blocks) Size() FolderSize {
	if b == nil {
		return FolderSize{}
	}
	return b.size
}

// Warning tells in time that the folder comes close to MaxProjectEntries, beyond which no
// run starts: from half of it on. Empty: there is enough room.
func (f FolderSize) Warning() string {
	if f.Entries <= MaxProjectEntries/2 {
		return ""
	}
	most := ""
	if f.Largest != "" {
		most = fmt.Sprintf(", %d of them in %s/", f.InLargest, f.Largest)
	}
	return fmt.Sprintf("%d files and folders in the project folder%s; no run starts beyond %d: move large data folders out of the project folder",
		f.Entries, most, MaxProjectEntries)
}

// BlocksOf returns the building blocks of the project folder dir: known if they are its,
// else the folder is walked (ScanProject). A run walks it once and passes them on.
func BlocksOf(dir string, known *Blocks) (*Blocks, error) {
	if known != nil && known.Dir == dir {
		return known, nil
	}
	return ScanProject(dir)
}

// Saved returns b without the texts of WithContent: all blocks are read from their files.
func (b *Blocks) Saved() *Blocks {
	if b == nil || b.content == nil {
		return b
	}
	c := *b
	c.content = nil
	return &c
}

// projectScans counts the walks of ScanProject.
var projectScans atomic.Int64

// ProjectScans returns how many times ScanProject has walked a project folder, for tests
// and benchmarks.
func ProjectScans() int64 { return projectScans.Load() }

// ScanProject walks the project folder dir once and returns its building blocks: the
// files with the ending of a kind (ADR 0032). It reads only folders, opens no file,
// leaves out hidden files and folders (".…") and symbolic links, and does not descend
// into the folder of a plugin (a folder with a *.plugin.yaml): it is closed, nothing in
// it is a building block of the project. Problems with names are kept by kind (Errors);
// the error is for a folder that cannot be read or more than MaxProjectEntries entries.
func ScanProject(dir string) (*Blocks, error) {
	projectScans.Add(1)
	s := &scan{dir: dir, b: &Blocks{Dir: dir, byKind: map[string]map[string]Block{}, errs: map[string]Errors{}}}
	if err := s.walk(""); err != nil {
		return nil, err
	}
	s.index()
	s.size.Entries = s.entries
	s.b.size = s.size
	return s.b, nil
}

// ScanPlugin walks the folder of a plugin like ScanProject and returns its composite
// actions (<name>.action.yaml in any of its folders, ADR 0034); other files are not
// building blocks there. Messages name the files below dir.
func ScanPlugin(dir string) (*Blocks, error) {
	s := &scan{dir: dir, inPlugin: true, b: &Blocks{Dir: dir, byKind: map[string]map[string]Block{}, errs: map[string]Errors{}}}
	if err := s.walk(""); err != nil {
		return nil, err
	}
	s.index()
	return s.b, nil
}

type scan struct {
	dir string
	// inPlugin: the folder of a plugin (ScanPlugin); only composite actions count.
	inPlugin bool
	entries  int
	// size gets the largest folder; its Entries are set at the end.
	size  FolderSize
	found []Block
	b     *Blocks
}

// walk reads the folder rel (relative to the project, "/"; "" for the project folder).
func (s *scan) walk(rel string) error {
	if rel != "" && !strings.Contains(rel, "/") { // a folder directly in the project folder
		before := s.entries
		defer func() {
			if n := s.entries - before; n > s.size.InLargest {
				s.size.Largest, s.size.InLargest = rel, n
			}
		}()
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, filepath.FromSlash(rel)))
	if err != nil {
		if rel == "" {
			return err
		}
		return nil // a folder that cannot be read (e.g. no permission) has no building blocks
	}
	s.entries += len(entries)
	if s.entries > MaxProjectEntries {
		return fmt.Errorf("%w: more than %d (%d found so far); move large data folders out of the project folder",
			ErrTooManyEntries, MaxProjectEntries, s.entries)
	}
	if rel != "" && !s.inPlugin && s.plugin(rel, entries) {
		return nil
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		p := path.Join(rel, name)
		switch {
		case e.Type().IsDir():
			if err := s.walk(p); err != nil {
				return err
			}
		case !e.Type().IsRegular():
			// symbolic links and other special files are left out
		case s.inPlugin:
			if KindOf(name) == KindAction {
				s.found = append(s.found, Block{Kind: KindAction, Name: NameOf(name), Path: p})
			}
		case KindOf(name) == KindPlugin && rel == "":
			s.problem(KindPlugin, p, fmt.Sprintf("a plugin needs a folder of its own, named like the plugin: %s/%s",
				NameOf(name), name))
		case KindOf(name) != "":
			s.found = append(s.found, Block{Kind: KindOf(name), Name: NameOf(name), Path: p})
		}
	}
	return nil
}

// plugin records the plugin of the folder rel if it has a *.plugin.yaml and reports
// whether it has one: the folder is then closed.
func (s *scan) plugin(rel string, entries []os.DirEntry) bool {
	var files []string
	for _, e := range entries {
		if name := e.Name(); e.Type().IsRegular() && !strings.HasPrefix(name, ".") && KindOf(name) == KindPlugin {
			files = append(files, name)
		}
	}
	switch len(files) {
	case 0:
		return false
	case 1:
		s.found = append(s.found, Block{Kind: KindPlugin, Name: NameOf(files[0]), Path: path.Join(rel, files[0])})
	default:
		for _, f := range files {
			s.problem(KindPlugin, path.Join(rel, f), fmt.Sprintf("the folder %s has more than one plugin file (%s); a plugin is one folder with one file <name>.plugin.yaml",
				rel, strings.Join(files, ", ")))
		}
	}
	return true
}

func (s *scan) problem(kind, rel, msg string) {
	s.b.errs[kind] = append(s.b.errs[kind], &Error{File: s.b.File(rel), Msg: msg})
}

// index checks the names and keeps the blocks without problems by kind and name.
func (s *scan) index() {
	slices.SortFunc(s.found, func(a, b Block) int { return strings.Compare(a.Path, b.Path) })
	s.b.found = s.found
	byName := map[string][]Block{}
	for _, b := range s.found {
		if !ValidName(b.Name) {
			s.problem(b.Kind, b.Path, fmt.Sprintf("invalid %s name %q in the file name (%s)", strings.ToLower(b.Kind), b.Name, nameRule))
			continue
		}
		key := b.Kind + "\x00" + b.Name
		byName[key] = append(byName[key], b)
	}
	for _, b := range s.found {
		same := byName[b.Kind+"\x00"+b.Name]
		switch {
		case len(same) == 0: // invalid name
		case len(same) > 1:
			var others []string
			for _, o := range same {
				if o.Path != b.Path {
					others = append(others, o.Path)
				}
			}
			msg := DuplicateName(b.Kind, b.Name, others)
			if s.inPlugin {
				msg = strings.TrimSuffix(msg, "the project") + "the plugin"
			}
			s.problem(b.Kind, b.Path, msg)
		default:
			s.b.list = append(s.b.list, b)
			if s.b.byKind[b.Kind] == nil {
				s.b.byKind[b.Kind] = map[string]Block{}
			}
			s.b.byKind[b.Kind][b.Name] = b
		}
	}
	for _, es := range s.b.errs {
		es.Sort()
	}
}

// All returns the building blocks without problems, sorted by path.
func (b *Blocks) All() []Block {
	if b == nil {
		return nil
	}
	return slices.Clone(b.list)
}

// Of returns the building blocks of a kind without problems, sorted by path.
func (b *Blocks) Of(kind string) []Block {
	if b == nil {
		return nil
	}
	var out []Block
	for _, x := range b.list {
		if x.Kind == kind {
			out = append(out, x)
		}
	}
	return out
}

// Files returns the files of a kind for reading (see File), also those whose names
// have problems, sorted by path.
func (b *Blocks) Files(kind string) []string {
	if b == nil {
		return nil
	}
	var out []string
	for _, x := range b.found {
		if x.Kind == kind {
			out = append(out, filepath.FromSlash(b.File(x.Path)))
		}
	}
	return out
}

// Others returns the files (relative to the project, "/") of the building blocks of a
// kind with a name, but rel: those that make the name of rel used twice. Files whose
// names have other problems count as well.
func (b *Blocks) Others(kind, name, rel string) []string {
	if b == nil {
		return nil
	}
	var out []string
	for _, x := range b.found {
		if x.Kind == kind && x.Name == name && x.Path != slash(rel) {
			out = append(out, x.Path)
		}
	}
	return out
}

// DuplicateName is the message for a name of a kind also used by the files others.
func DuplicateName(kind, name string, others []string) string {
	return fmt.Sprintf("%s name %q is also used by %s; names must be unique per kind in the project",
		strings.ToLower(kind), name, strings.Join(others, ", "))
}

// Find returns the building block of a kind with a name.
func (b *Blocks) Find(kind, name string) (Block, bool) {
	if b == nil {
		return Block{}, false
	}
	x, ok := b.byKind[kind][name]
	return x, ok
}

// Names returns the names of the building blocks of a kind, sorted.
func (b *Blocks) Names(kind string) []string {
	if b == nil {
		return nil
	}
	var out []string
	for name := range b.byKind[kind] {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Errors returns the problems with the names of a kind (invalid, used twice).
func (b *Blocks) Errors(kind string) Errors {
	if b == nil {
		return nil
	}
	return slices.Clone(b.errs[kind])
}

// AllErrors returns the problems with the names of all kinds, sorted.
func (b *Blocks) AllErrors() Errors {
	if b == nil {
		return nil
	}
	var out Errors
	for _, k := range blockKinds {
		out = append(out, b.errs[k.kind]...)
	}
	out.Sort()
	return out
}

// File returns the path of a building block for reading and messages: the project
// folder joined with rel, with "/" (as the files are named in messages).
func (b *Blocks) File(rel string) string {
	return filepath.ToSlash(filepath.Join(b.Dir, filepath.FromSlash(rel)))
}

// readBlocks reads the files of the blocks of a kind with read; problems of all files are
// collected (with those of the names), the values without errors returned in the order
// of the paths. An error other than Errors (e.g. a file that cannot be read) stops it.
func readBlocks[T any](b *Blocks, kind string, read func(file string, data []byte) (T, error)) ([]T, Errors, error) {
	errs := b.Errors(kind)
	var out []T
	for _, x := range b.Of(kind) {
		file := b.File(x.Path)
		data, ok := b.content[x.Path]
		var err error
		if !ok {
			data, err = os.ReadFile(filepath.FromSlash(file))
		}
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // removed since the scan
			}
			return nil, nil, err
		}
		v, err := read(file, data)
		if es, ok := errors.AsType[Errors](err); ok {
			errs = append(errs, es...)
			if es.HasErrors() {
				continue
			}
		} else if err != nil {
			return nil, nil, err
		}
		out = append(out, v)
	}
	return out, errs, nil
}

// readByName reads the files of a kind like readBlocks and returns the blocks without
// errors by their name; problems of all files are returned at once as Errors.
func readByName[T any](b *Blocks, kind string, read func(file string, data []byte) (T, error), name func(T) string) (map[string]T, error) {
	list, errs, err := readBlocks(b, kind, read)
	if err != nil {
		return nil, err
	}
	out := make(map[string]T, len(list))
	for _, x := range list {
		out[name(x)] = x
	}
	return out, errs.errOrNil()
}

// Stamp describes the state of files of the project for caches and reloading: size and
// time of project.yaml and of the files of the kinds in content, and the paths of the
// files of the kinds in paths (a building block added, removed, renamed or moved changes
// the stamp, ADR 0032).
func (b *Blocks) Stamp(content, paths []string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00", b.Dir)
	stat := func(f string) {
		if info, err := os.Stat(f); err == nil {
			_, _ = fmt.Fprintf(h, "%s %d %d\x00", f, info.Size(), info.ModTime().UnixNano())
		}
	}
	stat(filepath.Join(b.Dir, ProjectFile))
	for _, kind := range content {
		for _, f := range b.Files(kind) {
			stat(f)
		}
	}
	for _, kind := range paths {
		for _, f := range b.Files(kind) {
			_, _ = fmt.Fprintf(h, "%s\x00", f)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
