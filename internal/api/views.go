package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

func (s *Server) handleListViews(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	rows, err := s.DB.QueryContext(r.Context(), `SELECT id, user_id, name, config, created_at, updated_at
		FROM saved_views WHERE user_id = ? ORDER BY name COLLATE NOCASE`, p.UserID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []model.SavedView{}
	for rows.Next() {
		var v model.SavedView
		var config string
		if err := rows.Scan(&v.ID, &v.UserID, &v.Name, &config, &v.CreatedAt, &v.UpdatedAt); err != nil {
			s.writeError(w, r, err)
			return
		}
		v.Config = map[string]any{}
		_ = json.Unmarshal([]byte(config), &v.Config)
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[model.SavedView]{
		Items: items, Total: len(items), Page: 1, PerPage: len(items), Pages: 1,
	})
}

type viewRequest struct {
	Name   string         `json:"name"`
	Config map[string]any `json:"config"`
}

func validateView(req *viewRequest) []Problem {
	var problems []Problem
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		problems = append(problems, Problem{Key: "name", Message: "is required"})
	}
	if len(req.Name) > 120 {
		problems = append(problems, Problem{Key: "name", Message: "must be at most 120 characters"})
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}
	return problems
}

func (s *Server) handleCreateView(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	var req viewRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if problems := validateView(&req); len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	config, err := json.Marshal(req.Config)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	now := store.Now()
	v := model.SavedView{ID: uuid.NewString(), UserID: p.UserID, Name: req.Name, Config: req.Config,
		CreatedAt: now, UpdatedAt: now}
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO saved_views (id, user_id, name, config, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`, v.ID, v.UserID, v.Name, string(config), now, now); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) viewOwned(ctx context.Context, userID, id string) (*model.SavedView, error) {
	var v model.SavedView
	var config string
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, name, config, created_at, updated_at
		FROM saved_views WHERE id = ? AND user_id = ?`, id, userID).
		Scan(&v.ID, &v.UserID, &v.Name, &config, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound("saved view")
	}
	if err != nil {
		return nil, err
	}
	v.Config = map[string]any{}
	_ = json.Unmarshal([]byte(config), &v.Config)
	return &v, nil
}

func (s *Server) handleGetView(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	v, err := s.viewOwned(r.Context(), p.UserID, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleUpdateView(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	existing, err := s.viewOwned(r.Context(), p.UserID, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var req viewRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if req.Name == "" {
		req.Name = existing.Name
	}
	if req.Config == nil {
		req.Config = existing.Config
	}
	if problems := validateView(&req); len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	config, _ := json.Marshal(req.Config)
	now := store.Now()
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE saved_views SET name = ?, config = ?, updated_at = ? WHERE id = ?`,
		req.Name, string(config), now, existing.ID); err != nil {
		s.writeError(w, r, err)
		return
	}
	existing.Name = req.Name
	existing.Config = req.Config
	existing.UpdatedAt = now
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteView(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	res, err := s.DB.ExecContext(r.Context(), `DELETE FROM saved_views WHERE id = ? AND user_id = ?`, pathValue(r, "id"), p.UserID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		s.writeError(w, r, errNotFound("saved view"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
