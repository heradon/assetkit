package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"assetkit/internal/backup"
)

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	items, err := backup.List(s.Cfg.BackupsPath())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "directory": s.Cfg.BackupsPath()})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	path, err := backup.Create(r.Context(), s.DB, s.Cfg, s.Version)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := backup.Prune(s.Cfg.BackupsPath(), s.Cfg.Backup.RetentionCount); err != nil {
		// The backup itself succeeded; report the prune problem as a warning.
		writeJSON(w, http.StatusCreated, map[string]any{"name": filepath.Base(path), "warning": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"name": filepath.Base(path)})
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := pathValue(r, "name")
	if !safeBackupName(name) {
		s.writeError(w, r, errNotFound("backup"))
		return
	}
	path := filepath.Join(s.Cfg.BackupsPath(), name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		s.writeError(w, r, errNotFound("backup"))
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	name := pathValue(r, "name")
	if !safeBackupName(name) {
		s.writeError(w, r, errNotFound("backup"))
		return
	}
	path := filepath.Join(s.Cfg.BackupsPath(), name)
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.writeError(w, r, errNotFound("backup"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func safeBackupName(name string) bool {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return false
	}
	return strings.HasSuffix(strings.ToLower(name), ".zip")
}
