//go:build !windows

package project

// rename replaces newname with oldname; only Windows needs to try again (rename_windows.go).
func (f *Folder) rename(oldname, newname string) error { return f.Root.Rename(oldname, newname) }
