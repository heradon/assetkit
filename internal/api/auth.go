package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"assetkit"
	"assetkit/internal/auth"
	"assetkit/internal/model"
	"assetkit/internal/store"
	"assetkit/internal/tmpl"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	resp := map[string]any{
		"status":  "ok",
		"version": s.Version,
		"time":    store.Now(),
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.DB.PingContext(ctx); err != nil {
		resp["status"] = "degraded"
		resp["database"] = "unavailable"
		writeJSON(w, http.StatusServiceUnavailable, resp)
		return
	}
	version, err := s.DB.SchemaVersion(ctx)
	if err != nil {
		resp["status"] = "degraded"
		resp["database"] = err.Error()
		writeJSON(w, http.StatusServiceUnavailable, resp)
		return
	}
	resp["database"] = "ok"
	resp["schema_version"] = version
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	complete, err := s.setupComplete(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":           s.appName(r.Context()),
		"version":        s.Version,
		"setup_required": !complete,
		"api_version":    "v1",
	})
}

func (s *Server) handleSetupState(w http.ResponseWriter, r *http.Request) {
	complete, err := s.setupComplete(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	builtins, err := tmpl.Builtins()
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	list := make([]map[string]any, 0, len(builtins))
	for _, b := range builtins {
		list = append(list, map[string]any{
			"id":               b.ID,
			"name":             b.Doc.Name,
			"description":      b.Doc.Description,
			"author":           b.Doc.Author,
			"version":          b.Doc.Version,
			"field_count":      len(b.Doc.CustomFields),
			"asset_type_count": len(b.Doc.AssetTypes),
			"asset_types":      typeNames(b.Doc),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"setup_required":   !complete,
		"app_name":         s.appName(r.Context()),
		"version":          s.Version,
		"templates":        list,
		"default_statuses": defaultStatuses(),
	})
}

func typeNames(doc *tmpl.Doc) []string {
	out := make([]string, 0, len(doc.AssetTypes))
	for _, t := range doc.AssetTypes {
		out = append(out, t.Name)
	}
	return out
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request",
			Message: "username and password are required"})
		return
	}
	key := "login:" + remoteIP(r)
	if !s.limiter.allow(key) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": map[string]any{"code": "rate_limited", "message": "too many login attempts, try again later"},
		})
		return
	}
	ctx := r.Context()
	var user model.User
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, display_name, password_hash, role, active, created_at, updated_at
		FROM users WHERE username = ?`, req.Username).
		Scan(&user.ID, &user.Username, &user.DisplayName, &hash, &user.Role, &user.Active, &user.CreatedAt, &user.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		// Perform a dummy verification to keep timing comparable.
		_, _ = auth.VerifyPassword(dummyHash, req.Password)
		s.writeError(w, r, errUnauthorized("invalid username or password"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	ok, err := auth.VerifyPassword(hash, req.Password)
	if err != nil || !ok {
		s.writeError(w, r, errUnauthorized("invalid username or password"))
		return
	}
	if !user.Active {
		s.writeError(w, r, &apiError{Status: http.StatusForbidden, Code: "account_disabled",
			Message: "this account is disabled"})
		return
	}
	sessionToken, csrf, err := s.createSession(ctx, user.ID, r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.limiter.reset(key)
	_, _ = s.DB.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, store.Now(), user.ID)
	now := store.Now()
	user.LastLoginAt = &now
	s.setSessionCookies(w, sessionToken, csrf)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       user,
		"csrf_token": csrf,
	})
}

func (s *Server) createSession(ctx context.Context, userID string, r *http.Request) (string, string, error) {
	token, err := auth.RandomToken(32)
	if err != nil {
		return "", "", err
	}
	csrf, err := auth.RandomToken(24)
	if err != nil {
		return "", "", err
	}
	now := time.Now().UTC()
	expires := now.Add(time.Duration(s.Cfg.Auth.SessionHours) * time.Hour)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, csrf_token, created_at, expires_at, last_seen_at, user_agent, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		auth.HashToken(token), userID, csrf,
		now.Format(time.RFC3339), expires.Format(time.RFC3339), now.Format(time.RFC3339),
		truncate(r.UserAgent(), 250), remoteIP(r))
	if err != nil {
		return "", "", err
	}
	// Opportunistic cleanup of expired sessions.
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now.Format(time.RFC3339))
	return token, csrf, nil
}

func (s *Server) setSessionCookies(w http.ResponseWriter, token, csrf string) {
	maxAge := s.Cfg.Auth.SessionHours * 3600
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.Cfg.Server.SecureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookie,
		Value:    csrf,
		Path:     "/",
		HttpOnly: false,
		Secure:   s.Cfg.Server.SecureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func (s *Server) clearSessionCookies(w http.ResponseWriter) {
	for _, name := range []string{sessionCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: name == sessionCookie,
			Secure:   s.Cfg.Server.SecureCookies,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
		})
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	if p == nil {
		s.writeError(w, r, errUnauthorized("authentication required"))
		return
	}
	if p.Via == "session" {
		if cookie, err := r.Cookie(sessionCookie); err == nil && cookie.Value != "" {
			_, _ = s.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = ?`, auth.HashToken(cookie.Value))
		}
	}
	s.clearSessionCookies(w)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	ctx := r.Context()
	var user model.User
	var lastLogin sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT id, username, display_name, role, active, created_at, updated_at, last_login_at
		FROM users WHERE id = ?`, p.UserID).
		Scan(&user.ID, &user.Username, &user.DisplayName, &user.Role, &user.Active, &user.CreatedAt, &user.UpdatedAt, &lastLogin); err != nil {
		s.writeError(w, r, err)
		return
	}
	if lastLogin.Valid {
		user.LastLoginAt = &lastLogin.String
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       user,
		"csrf_token": p.CSRF,
		"via":        p.Via,
		"app_name":   s.appName(ctx),
		"statuses":   s.statuses(ctx),
		"version":    s.Version,
	})
}

type passwordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req passwordRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		s.writeError(w, r, errValidation([]map[string]string{{"field": "new_password", "message": err.Error()}}))
		return
	}
	p := principalFrom(r.Context())
	ctx := r.Context()
	var currentHash string
	if err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, p.UserID).Scan(&currentHash); err != nil {
		s.writeError(w, r, err)
		return
	}
	ok, err := auth.VerifyPassword(currentHash, req.CurrentPassword)
	if err != nil || !ok {
		s.writeError(w, r, &apiError{Status: http.StatusForbidden, Code: "invalid_password",
			Message: "current password is incorrect"})
		return
	}
	newHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`,
			newHash, store.Now(), p.UserID); err != nil {
			return err
		}
		// Invalidate all other sessions of this user.
		if p.Via == "session" {
			if cookie, err := r.Cookie(sessionCookie); err == nil {
				_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`,
					p.UserID, auth.HashToken(cookie.Value))
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, p.UserID)
		return err
	}); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

type setupRequest struct {
	Admin struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	} `json:"admin"`
	Settings    map[string]string `json:"settings"`
	TemplateIDs []string          `json:"template_ids"`
	Templates   []struct {
		Name    string          `json:"name"`
		Content json.RawMessage `json:"content"`
	} `json:"templates"`
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	complete, err := s.setupComplete(ctx)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if complete {
		s.writeError(w, r, errConflict("setup has already been completed", nil))
		return
	}
	var req setupRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	req.Admin.Username = strings.TrimSpace(req.Admin.Username)
	var problems []map[string]string
	if !validUsername(req.Admin.Username) {
		problems = append(problems, map[string]string{"field": "admin.username",
			"message": "username must be 3-64 characters (letters, digits, dot, dash, underscore)"})
	}
	if err := auth.ValidatePassword(req.Admin.Password); err != nil {
		problems = append(problems, map[string]string{"field": "admin.password", "message": err.Error()})
	}
	var docs []*tmpl.Doc
	builtins, err := tmpl.Builtins()
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	byID := map[string]*tmpl.Doc{}
	for _, b := range builtins {
		byID[b.ID] = b.Doc
	}
	for _, id := range req.TemplateIDs {
		doc, ok := byID[id]
		if !ok {
			problems = append(problems, map[string]string{"field": "template_ids", "message": "unknown template " + id})
			continue
		}
		docs = append(docs, doc)
	}
	for _, item := range req.Templates {
		doc, err := tmpl.Parse(item.Content)
		if err != nil {
			problems = append(problems, map[string]string{"field": "templates", "message": item.Name + ": " + err.Error()})
			continue
		}
		docs = append(docs, doc)
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	hash, err := auth.HashPassword(req.Admin.Password)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	now := store.Now()
	userID := uuid.NewString()
	displayName := strings.TrimSpace(req.Admin.DisplayName)
	if displayName == "" {
		displayName = req.Admin.Username
	}
	var reports []*ImportReport
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, username, display_name, password_hash, role, active, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'admin', 1, ?, ?)`, userID, req.Admin.Username, displayName, hash, now, now); err != nil {
			return err
		}
		appName := strings.TrimSpace(req.Settings["app_name"])
		if appName == "" {
			appName = "AssetKit"
		}
		if err := setSetting(ctx, tx, "app_name", appName); err != nil {
			return err
		}
		if v := strings.TrimSpace(req.Settings["public_url"]); v != "" {
			if err := setSetting(ctx, tx, "public_url", v); err != nil {
				return err
			}
		}
		if statuses := strings.TrimSpace(req.Settings["asset_statuses"]); statuses != "" {
			var parsed []model.AssetStatus
			if err := json.Unmarshal([]byte(statuses), &parsed); err != nil {
				return &apiError{Status: http.StatusUnprocessableEntity, Code: "validation_error",
					Message: "asset_statuses must be a JSON array of {key,label}"}
			}
			if err := setSetting(ctx, tx, "asset_statuses", statuses); err != nil {
				return err
			}
		}
		if err := setSetting(ctx, tx, "setup_completed_at", now); err != nil {
			return err
		}
		for _, doc := range docs {
			report, err := applyTemplate(ctx, tx, doc, nil)
			if err != nil {
				return err
			}
			reports = append(reports, report)
		}
		for _, report := range reports {
			if len(report.Conflicts) > 0 {
				return errTemplateConflicts
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errTemplateConflicts) {
			s.writeError(w, r, &apiError{Status: http.StatusConflict, Code: "template_conflicts",
				Message: "the selected templates contain conflicting definitions", Details: reports})
			return
		}
		s.writeError(w, r, err)
		return
	}
	// Log the administrator in immediately.
	sessionToken, csrf, err := s.createSession(ctx, userID, r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.setSessionCookies(w, sessionToken, csrf)
	writeJSON(w, http.StatusCreated, map[string]any{
		"status":           "ok",
		"user":             map[string]any{"id": userID, "username": req.Admin.Username, "role": "admin"},
		"csrf_token":       csrf,
		"template_reports": reports,
	})
}

// handleOpenAPI serves the embedded OpenAPI specification.
func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(assetkit.OpenAPISpec)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// dummyHash is used for constant-time-ish behaviour on unknown usernames.
var dummyHash = func() string {
	h, err := auth.HashPassword("assetkit-dummy-password-value")
	if err != nil {
		return ""
	}
	return h
}()
