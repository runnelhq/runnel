package search

import (
	"fmt"
	"path"
	"strings"
)

// MaxPatterns is the most globs of a filter.
const MaxPatterns = 50

// Filter chooses the files of a search by globs (field "Files to include", mockup E28):
// separated by commas; a glob with "!" in front excludes. A file is searched if it
// matches one of the including globs (or there is none) and none of the excluding ones.
//
// A glob with "/" applies to the path from the project folder: "*" and "?" stand for
// characters within a name, "**" for any number of folders, e.g. "workflows/**" or
// "**/*.csv". A glob without "/" applies to each name in the path, e.g. "*.yaml" (files)
// or "data" (everything in folders named data). Upper and lower case are the same.
type Filter struct {
	include, exclude [][]string
}

// ParseFilter reads a filter; an empty text searches all files.
func ParseFilter(s string) (Filter, error) {
	var f Filter
	n := 0
	for raw := range strings.SplitSeq(s, ",") {
		g := strings.TrimSpace(raw)
		if g == "" {
			continue
		}
		if n++; n > MaxPatterns {
			return Filter{}, &ErrQuery{fmt.Sprintf("too many patterns in the filter (at most %d)", MaxPatterns)}
		}
		neg := strings.HasPrefix(g, "!")
		g = strings.TrimSpace(strings.TrimPrefix(g, "!"))
		// Names compare without case, as on Windows.
		g = strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(g, `\`, "/"), "./"))
		if g == "" {
			continue
		}
		segs := strings.Split(strings.Trim(g, "/"), "/")
		for _, seg := range segs {
			if _, err := path.Match(seg, ""); err != nil {
				return Filter{}, &ErrQuery{fmt.Sprintf("invalid pattern in the filter: %q", strings.TrimSpace(raw))}
			}
		}
		if !strings.Contains(strings.Trim(g, "/"), "/") {
			segs = []string{"**", segs[0], "**"} // a name anywhere in the path
		} else if strings.HasSuffix(g, "/") {
			segs = append(segs, "**") // a folder with everything in it
		}
		if neg {
			f.exclude = append(f.exclude, segs)
		} else {
			f.include = append(f.include, segs)
		}
	}
	return f, nil
}

// Match reports whether the file p (relative, with "/") is searched.
func (f Filter) Match(p string) bool {
	parts := strings.Split(strings.ToLower(p), "/")
	for _, g := range f.exclude {
		if matchSegs(g, parts) {
			return false
		}
	}
	if len(f.include) == 0 {
		return true
	}
	for _, g := range f.include {
		if matchSegs(g, parts) {
			return true
		}
	}
	return false
}

// matchSegs matches the names of a path against the parts of a glob; "**" stands for
// any number of names, also none. Iterative with one point to go back to, as for "*" in
// a name, so that many "**" do not take exponential time.
func matchSegs(g, parts []string) bool {
	gi, pi := 0, 0
	star, mark := -1, 0
	for pi < len(parts) {
		switch {
		case gi < len(g) && g[gi] == "**":
			star, mark = gi, pi
			gi++
		case gi < len(g) && matchName(g[gi], parts[pi]):
			gi++
			pi++
		case star >= 0:
			mark++
			gi, pi = star+1, mark
		default:
			return false
		}
	}
	for gi < len(g) && g[gi] == "**" {
		gi++
	}
	return gi == len(g)
}

func matchName(glob, name string) bool {
	ok, err := path.Match(glob, name)
	return err == nil && ok
}
