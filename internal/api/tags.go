package api

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT t.id, t.name, t.created_at,
			(SELECT COUNT(*) FROM asset_tags at WHERE at.tag_id = t.id) AS asset_count
		FROM tags t ORDER BY t.name COLLATE NOCASE`)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []model.Tag{}
	for rows.Next() {
		var t model.Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt, &t.AssetCount); err != nil {
			s.writeError(w, r, err)
			return
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[model.Tag]{
		Items: items, Total: len(items), Page: 1, PerPage: len(items), Pages: 1,
	})
}

type tagRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleCreateTag(w http.ResponseWriter, r *http.Request) {
	var req tagRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		s.writeError(w, r, errValidation([]Problem{{Key: "name", Message: "tag name must be 1-64 characters"}}))
		return
	}
	t := model.Tag{ID: uuid.NewString(), Name: name, CreatedAt: store.Now()}
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO tags (id, name, created_at) VALUES (?, ?, ?)`,
		t.ID, t.Name, t.CreatedAt); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("a tag with this name already exists", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleUpdateTag(w http.ResponseWriter, r *http.Request) {
	var req tagRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		s.writeError(w, r, errValidation([]Problem{{Key: "name", Message: "tag name must be 1-64 characters"}}))
		return
	}
	res, err := s.DB.ExecContext(r.Context(), `UPDATE tags SET name = ? WHERE id = ?`, name, pathValue(r, "id"))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("a tag with this name already exists", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		s.writeError(w, r, errNotFound("tag"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	res, err := s.DB.ExecContext(r.Context(), `DELETE FROM tags WHERE id = ?`, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		s.writeError(w, r, errNotFound("tag"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
