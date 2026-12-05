package server

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// Folders (E11): with them and renaming (rename.go) a project can be built in the editor
// alone. Files are created and deleted with PUT and DELETE /files/{path}.

type pathRequest struct {
	Path string `json:"path"`
}

// handleCreateFolder creates a folder (and missing parents); 409 if it exists.
func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req pathRequest
	if !reply.DecodeSmall(w, r, &req) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	s.proj.Lock()
	defer s.proj.Unlock()
	if _, err := s.proj.Root.Stat(filepath.FromSlash(name)); err == nil {
		reply.Error(w, http.StatusConflict, name+" already exists")
		return
	}
	if err := s.proj.Root.MkdirAll(filepath.FromSlash(name), 0o755); err != nil {
		reply.Err(w, err)
		return
	}
	reply.JSON(w, http.StatusCreated, map[string]string{"path": name})
}

// handleDeleteFolder deletes an empty folder; 409 if it has files, also hidden ones.
func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	name, err := project.Path(r.PathValue("path"))
	if err != nil {
		reply.Err(w, err)
		return
	}
	s.proj.Lock()
	defer s.proj.Unlock()
	native := filepath.FromSlash(name)
	info, err := s.proj.Root.Stat(native)
	switch {
	case errors.Is(err, os.ErrNotExist):
		reply.Error(w, http.StatusNotFound, "folder not found")
		return
	case err != nil:
		reply.Err(w, err)
		return
	case !info.IsDir():
		reply.Error(w, http.StatusBadRequest, name+" is a file; delete it with DELETE /files/"+name)
		return
	}
	entries, err := fs.ReadDir(s.proj.Root.FS(), name)
	if err != nil {
		reply.Err(w, err)
		return
	}
	if len(entries) > 0 {
		hidden := !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return !strings.HasPrefix(e.Name(), ".") })
		msg := "only empty folders can be deleted"
		if hidden {
			msg += " (it contains hidden files)"
		}
		reply.Error(w, http.StatusConflict, msg)
		return
	}
	if err := s.proj.Root.Remove(native); err != nil {
		reply.Err(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
