package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"assetkit/internal/auth"
	"assetkit/internal/model"
	"assetkit/internal/store"
)

func validScope(scope string) bool {
	return scope == "read" || scope == "write" || scope == "admin"
}

func maxScopeForRole(role string) string {
	switch role {
	case "admin":
		return "admin"
	case "editor":
		return "write"
	default:
		return "read"
	}
}

func scopeAllowed(role, scope string) bool {
	if !validScope(scope) {
		return false
	}
	return RoleRank(scopeRole(scope)) <= RoleRank(role)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	query := `SELECT t.id, t.name, t.user_id, u.username, t.scope, t.token_prefix, t.created_at, t.expires_at, t.last_used_at, t.active
		FROM api_tokens t JOIN users u ON u.id = t.user_id`
	args := []any{}
	if RoleRank(p.Role) < RoleRank("admin") {
		query += ` WHERE t.user_id = ?`
		args = append(args, p.UserID)
	}
	query += ` ORDER BY t.created_at DESC`
	rows, err := s.DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []model.APIToken{}
	for rows.Next() {
		var t model.APIToken
		var expires, lastUsed sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.UserID, &t.Username, &t.Scope, &t.Prefix,
			&t.CreatedAt, &expires, &lastUsed, &t.Active); err != nil {
			s.writeError(w, r, err)
			return
		}
		if expires.Valid {
			t.ExpiresAt = &expires.String
		}
		if lastUsed.Valid {
			t.LastUsedAt = &lastUsed.String
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[model.APIToken]{Items: items, Total: len(items), Page: 1, PerPage: len(items), Pages: 1})
}

type createTokenRequest struct {
	Name      string  `json:"name"`
	Scope     string  `json:"scope"`
	ExpiresAt *string `json:"expires_at"`
	UserID    string  `json:"user_id"`
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	ctx := r.Context()
	var req createTokenRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Scope = strings.TrimSpace(req.Scope)
	if req.Scope == "" {
		req.Scope = "write"
	}
	userID := p.UserID
	if req.UserID != "" && req.UserID != p.UserID {
		if RoleRank(p.Role) < RoleRank("admin") {
			s.writeError(w, r, &apiError{Status: http.StatusForbidden, Code: "forbidden",
				Message: "only administrators can create tokens for other users"})
			return
		}
		userID = req.UserID
	}
	var targetRole string
	var targetActive bool
	err := s.DB.QueryRowContext(ctx, `SELECT role, active FROM users WHERE id = ?`, userID).Scan(&targetRole, &targetActive)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("user"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var problems []map[string]string
	if req.Name == "" {
		problems = append(problems, map[string]string{"field": "name", "message": "name is required"})
	}
	if len(req.Name) > 120 {
		problems = append(problems, map[string]string{"field": "name", "message": "name must be at most 120 characters"})
	}
	if !scopeAllowed(targetRole, req.Scope) {
		problems = append(problems, map[string]string{"field": "scope",
			"message": "scope exceeds the role of the token owner (" + maxScopeForRole(targetRole) + " max)"})
	}
	var expires any
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
		if err != nil {
			problems = append(problems, map[string]string{"field": "expires_at", "message": "must be an RFC3339 timestamp"})
		} else if !t.After(time.Now()) {
			problems = append(problems, map[string]string{"field": "expires_at", "message": "must be in the future"})
		} else {
			expires = t.UTC().Format(time.RFC3339)
		}
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	if !targetActive {
		s.writeError(w, r, errConflict("cannot create a token for a disabled user", nil))
		return
	}
	plain, hash, prefix, err := auth.NewAPIToken()
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	id := uuid.NewString()
	now := store.Now()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO api_tokens (id, name, user_id, token_hash, token_prefix, scope, created_at, expires_at, active)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`, id, req.Name, userID, hash, prefix, req.Scope, now, expires); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         id,
		"name":       req.Name,
		"user_id":    userID,
		"scope":      req.Scope,
		"prefix":     prefix,
		"created_at": now,
		"expires_at": expires,
		"active":     true,
		"token":      plain,
		"notice":     "Store this token now. It will not be shown again.",
	})
}

type updateTokenRequest struct {
	Name      *string `json:"name"`
	Scope     *string `json:"scope"`
	Active    *bool   `json:"active"`
	ExpiresAt *string `json:"expires_at"`
}

func (s *Server) handleUpdateToken(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	ctx := r.Context()
	id := pathValue(r, "id")
	var ownerID, currentScope string
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, scope FROM api_tokens WHERE id = ?`, id).Scan(&ownerID, &currentScope)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("API token"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if RoleRank(p.Role) < RoleRank("admin") && ownerID != p.UserID {
		s.writeError(w, r, errNotFound("API token"))
		return
	}
	var req updateTokenRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	var problems []map[string]string
	newName := ""
	if req.Name != nil {
		newName = strings.TrimSpace(*req.Name)
		if newName == "" {
			problems = append(problems, map[string]string{"field": "name", "message": "name must not be empty"})
		}
	}
	newScope := currentScope
	if req.Scope != nil {
		newScope = *req.Scope
		var role string
		if err := s.DB.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, ownerID).Scan(&role); err != nil {
			s.writeError(w, r, err)
			return
		}
		if !scopeAllowed(role, newScope) {
			problems = append(problems, map[string]string{"field": "scope", "message": "scope exceeds the role of the token owner"})
		}
	}
	var expires any
	setExpires := false
	if req.ExpiresAt != nil {
		setExpires = true
		if strings.TrimSpace(*req.ExpiresAt) != "" {
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
			if err != nil {
				problems = append(problems, map[string]string{"field": "expires_at", "message": "must be an RFC3339 timestamp"})
			} else if !t.After(time.Now()) {
				problems = append(problems, map[string]string{"field": "expires_at", "message": "must be in the future"})
			} else {
				expires = t.UTC().Format(time.RFC3339)
			}
		}
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE api_tokens SET
			name = CASE WHEN ? = '' THEN name ELSE ? END,
			scope = ?,
			active = COALESCE(?, active),
			expires_at = CASE WHEN ? = 1 THEN ? ELSE expires_at END
		WHERE id = ?`, newName, newName, newScope, req.Active, setExpires, expires, id)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	id := pathValue(r, "id")
	var ownerID string
	err := s.DB.QueryRowContext(r.Context(), `SELECT user_id FROM api_tokens WHERE id = ?`, id).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("API token"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if RoleRank(p.Role) < RoleRank("admin") && ownerID != p.UserID {
		s.writeError(w, r, errNotFound("API token"))
		return
	}
	if _, err := s.DB.ExecContext(r.Context(), `DELETE FROM api_tokens WHERE id = ?`, id); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
