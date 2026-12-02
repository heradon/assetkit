package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/auth"
	"assetkit/internal/model"
	"assetkit/internal/store"
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,64}$`)

func validUsername(s string) bool { return usernamePattern.MatchString(s) }

func validRole(role string) bool {
	return role == "admin" || role == "editor" || role == "viewer"
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT id, username, display_name, role, active, created_at, updated_at, last_login_at
		FROM users ORDER BY username COLLATE NOCASE`)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	users := []model.User{}
	for rows.Next() {
		var u model.User
		var lastLogin sql.NullString
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Active, &u.CreatedAt, &u.UpdatedAt, &lastLogin); err != nil {
			s.writeError(w, r, err)
			return
		}
		if lastLogin.Valid {
			u.LastLoginAt = &lastLogin.String
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[model.User]{Items: users, Total: len(users), Page: 1, PerPage: len(users), Pages: 1})
}

type createUserRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Active      *bool  `json:"active"`
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Role = strings.TrimSpace(req.Role)
	var problems []map[string]string
	if !validUsername(req.Username) {
		problems = append(problems, map[string]string{"field": "username",
			"message": "username must be 3-64 characters (letters, digits, dot, dash, underscore)"})
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		problems = append(problems, map[string]string{"field": "password", "message": err.Error()})
	}
	if !validRole(req.Role) {
		problems = append(problems, map[string]string{"field": "role", "message": "role must be admin, editor or viewer"})
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	now := store.Now()
	u := model.User{
		ID:          uuid.NewString(),
		Username:    req.Username,
		DisplayName: strings.TrimSpace(req.DisplayName),
		Role:        req.Role,
		Active:      active,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if u.DisplayName == "" {
		u.DisplayName = u.Username
	}
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO users (id, username, display_name, password_hash, role, active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, u.ID, u.Username, u.DisplayName, hash, u.Role, u.Active, now, now); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("username already exists", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	var u model.User
	var lastLogin sql.NullString
	err := s.DB.QueryRowContext(r.Context(), `SELECT id, username, display_name, role, active, created_at, updated_at, last_login_at
		FROM users WHERE id = ?`, pathValue(r, "id")).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Active, &u.CreatedAt, &u.UpdatedAt, &lastLogin)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("user"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if lastLogin.Valid {
		u.LastLoginAt = &lastLogin.String
	}
	writeJSON(w, http.StatusOK, u)
}

type updateUserRequest struct {
	DisplayName *string `json:"display_name"`
	Role        *string `json:"role"`
	Active      *bool   `json:"active"`
	Password    *string `json:"password"`
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := pathValue(r, "id")
	var req updateUserRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	var current model.User
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, role, active, display_name, created_at, updated_at FROM users WHERE id = ?`, id).
		Scan(&current.ID, &current.Username, &current.Role, &current.Active, &current.DisplayName, &current.CreatedAt, &current.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("user"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var problems []map[string]string
	if req.Role != nil && !validRole(*req.Role) {
		problems = append(problems, map[string]string{"field": "role", "message": "role must be admin, editor or viewer"})
	}
	if req.Password != nil {
		if err := auth.ValidatePassword(*req.Password); err != nil {
			problems = append(problems, map[string]string{"field": "password", "message": err.Error()})
		}
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	newRole := current.Role
	if req.Role != nil {
		newRole = *req.Role
	}
	newActive := current.Active
	if req.Active != nil {
		newActive = *req.Active
	}
	if current.Role == "admin" && current.Active && (newRole != "admin" || !newActive) {
		remaining, err := s.countOtherActiveAdmins(ctx, id)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		if remaining == 0 {
			s.writeError(w, r, errConflict("at least one active administrator must remain", nil))
			return
		}
	}
	p := principalFrom(ctx)
	if p != nil && p.UserID == id && !newActive {
		s.writeError(w, r, errConflict("you cannot disable your own account", nil))
		return
	}
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET display_name = ?, role = ?, active = ?, updated_at = ? WHERE id = ?`,
			coalesce(req.DisplayName, current.DisplayName), newRole, newActive, store.Now(), id); err != nil {
			return err
		}
		if req.Password != nil {
			hash, err := auth.HashPassword(*req.Password)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
				return err
			}
		}
		if !newActive {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.handleGetUser(w, r)
}

func (s *Server) countOtherActiveAdmins(ctx context.Context, excludeID string) (int, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND active = 1 AND id <> ?`, excludeID).Scan(&count)
	return count, err
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := pathValue(r, "id")
	p := principalFrom(ctx)
	if p != nil && p.UserID == id {
		s.writeError(w, r, errConflict("you cannot delete your own account", nil))
		return
	}
	var role string
	var active bool
	err := s.DB.QueryRowContext(ctx, `SELECT role, active FROM users WHERE id = ?`, id).Scan(&role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("user"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if role == "admin" && active {
		remaining, err := s.countOtherActiveAdmins(ctx, id)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		if remaining == 0 {
			s.writeError(w, r, errConflict("at least one active administrator must remain", nil))
			return
		}
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func coalesce(ptr *string, def string) string {
	if ptr == nil {
		return def
	}
	return strings.TrimSpace(*ptr)
}
