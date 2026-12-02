// Package api implements the AssetKit REST API and serves the embedded WebUI.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"assetkit/internal/auth"
	"assetkit/internal/config"
	"assetkit/internal/store"
	"assetkit/internal/web"
)

// Version is injected by the build.
type Server struct {
	DB        *store.DB
	Cfg       *config.Config
	Version   string
	StartedAt time.Time
	limiter   *rateLimiter
	handler   http.Handler
}

// Principal is the authenticated caller for a request.
type Principal struct {
	UserID      string
	Username    string
	DisplayName string
	Role        string
	Via         string // "session" or "token"
	TokenID     string
	TokenName   string
	CSRF        string
}

type principalKey struct{}

func principalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// RoleRank converts a role name to a comparable rank.
func RoleRank(role string) int {
	switch role {
	case "admin":
		return 3
	case "editor":
		return 2
	case "viewer":
		return 1
	}
	return 0
}

func scopeRole(scope string) string {
	switch scope {
	case "admin":
		return "admin"
	case "write":
		return "editor"
	default:
		return "viewer"
	}
}

// New creates the API server and its routing table.
func New(db *store.DB, cfg *config.Config, version string) *Server {
	s := &Server{
		DB:        db,
		Cfg:       cfg,
		Version:   version,
		StartedAt: time.Now(),
		limiter:   newRateLimiter(cfg.Auth.LoginRateLimit),
	}
	s.handler = s.routes()
	return s
}

// Handler returns the root HTTP handler including static assets.
func (s *Server) Handler() http.Handler { return s.handler }

type handlerFunc func(w http.ResponseWriter, r *http.Request)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	h := func(method, pattern, minRole string, fn handlerFunc) {
		mux.Handle(method+" "+pattern, s.require(minRole, http.HandlerFunc(fn)))
	}

	// Public endpoints.
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/meta", s.handleMeta)
	mux.HandleFunc("GET /api/v1/setup", s.handleSetupState)
	mux.HandleFunc("POST /api/v1/setup", s.handleSetup)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("GET /api/openapi.yaml", s.handleOpenAPI)
	mux.Handle("GET /swagger/", http.StripPrefix("/swagger/", http.FileServer(http.FS(web.SwaggerFS()))))
	mux.Handle("GET /swagger", http.RedirectHandler("/swagger/", http.StatusFound))

	// Authentication.
	h("GET", "/api/v1/auth/me", "viewer", s.handleMe)
	h("POST", "/api/v1/auth/logout", "viewer", s.handleLogout)
	h("POST", "/api/v1/auth/password", "viewer", s.handleChangePassword)

	// Users.
	h("GET", "/api/v1/users", "admin", s.handleListUsers)
	h("POST", "/api/v1/users", "admin", s.handleCreateUser)
	h("GET", "/api/v1/users/{id}", "admin", s.handleGetUser)
	h("PATCH", "/api/v1/users/{id}", "admin", s.handleUpdateUser)
	h("DELETE", "/api/v1/users/{id}", "admin", s.handleDeleteUser)

	// API tokens.
	h("GET", "/api/v1/tokens", "viewer", s.handleListTokens)
	h("POST", "/api/v1/tokens", "viewer", s.handleCreateToken)
	h("PATCH", "/api/v1/tokens/{id}", "viewer", s.handleUpdateToken)
	h("DELETE", "/api/v1/tokens/{id}", "viewer", s.handleDeleteToken)

	// Settings.
	h("GET", "/api/v1/settings", "admin", s.handleGetSettings)
	h("PATCH", "/api/v1/settings", "admin", s.handleUpdateSettings)

	// Asset types.
	h("GET", "/api/v1/asset-types", "viewer", s.handleListAssetTypes)
	h("POST", "/api/v1/asset-types", "admin", s.handleCreateAssetType)
	h("GET", "/api/v1/asset-types/{id}", "viewer", s.handleGetAssetType)
	h("PATCH", "/api/v1/asset-types/{id}", "admin", s.handleUpdateAssetType)
	h("DELETE", "/api/v1/asset-types/{id}", "admin", s.handleDeleteAssetType)
	h("PUT", "/api/v1/asset-types/{id}/fields", "admin", s.handleSetAssetTypeFields)

	// Custom fields.
	h("GET", "/api/v1/custom-fields", "viewer", s.handleListCustomFields)
	h("POST", "/api/v1/custom-fields", "admin", s.handleCreateCustomField)
	h("GET", "/api/v1/custom-fields/{id}", "viewer", s.handleGetCustomField)
	h("PATCH", "/api/v1/custom-fields/{id}", "admin", s.handleUpdateCustomField)
	h("DELETE", "/api/v1/custom-fields/{id}", "admin", s.handleDeleteCustomField)

	// Assets.
	h("GET", "/api/v1/assets", "viewer", s.handleListAssets)
	h("POST", "/api/v1/assets", "editor", s.handleCreateAsset)
	h("POST", "/api/v1/assets/upsert", "editor", s.handleUpsertAsset)
	h("POST", "/api/v1/assets/bulk-upsert", "editor", s.handleBulkUpsert)
	h("GET", "/api/v1/assets/{id}", "viewer", s.handleGetAsset)
	h("PATCH", "/api/v1/assets/{id}", "editor", s.handleUpdateAsset)
	h("DELETE", "/api/v1/assets/{id}", "editor", s.handleDeleteAsset)
	h("GET", "/api/v1/assets/{id}/history", "viewer", s.handleAssetHistory)
	h("GET", "/api/v1/assets/{id}/references", "viewer", s.handleAssetReferences)
	h("GET", "/api/v1/assets/{id}/backlinks", "viewer", s.handleAssetBacklinks)
	h("POST", "/api/v1/assets/{id}/merge", "editor", s.handleMergeAssets)
	h("GET", "/api/v1/assets/{id}/identifiers", "viewer", s.handleListIdentifiers)
	h("POST", "/api/v1/assets/{id}/identifiers", "editor", s.handleAddIdentifier)
	h("DELETE", "/api/v1/assets/{id}/identifiers/{extID}", "editor", s.handleDeleteIdentifier)
	h("GET", "/api/v1/assets/{id}/attachments", "viewer", s.handleListAttachments)
	h("POST", "/api/v1/assets/{id}/attachments", "editor", s.handleUploadAttachment)

	// Attachments.
	h("GET", "/api/v1/attachments/{id}/download", "viewer", s.handleDownloadAttachment)
	h("DELETE", "/api/v1/attachments/{id}", "editor", s.handleDeleteAttachment)

	// Tags.
	h("GET", "/api/v1/tags", "viewer", s.handleListTags)
	h("POST", "/api/v1/tags", "editor", s.handleCreateTag)
	h("PATCH", "/api/v1/tags/{id}", "editor", s.handleUpdateTag)
	h("DELETE", "/api/v1/tags/{id}", "editor", s.handleDeleteTag)

	// Saved views.
	h("GET", "/api/v1/saved-views", "viewer", s.handleListViews)
	h("POST", "/api/v1/saved-views", "viewer", s.handleCreateView)
	h("GET", "/api/v1/saved-views/{id}", "viewer", s.handleGetView)
	h("PATCH", "/api/v1/saved-views/{id}", "viewer", s.handleUpdateView)
	h("DELETE", "/api/v1/saved-views/{id}", "viewer", s.handleDeleteView)

	// Templates.
	h("GET", "/api/v1/templates", "viewer", s.handleListTemplates)
	h("GET", "/api/v1/templates/{id}", "viewer", s.handleGetTemplate)
	h("POST", "/api/v1/templates/validate", "admin", s.handleValidateTemplate)
	h("POST", "/api/v1/templates/import", "admin", s.handleImportTemplate)
	h("POST", "/api/v1/templates/export", "viewer", s.handleExportTemplate)
	h("DELETE", "/api/v1/templates/{id}", "admin", s.handleDeleteTemplate)

	// Import / export.
	h("GET", "/api/v1/export/assets.csv", "viewer", s.handleExportCSV)
	h("GET", "/api/v1/export/csv", "viewer", s.handleExportCSV)
	h("GET", "/api/v1/export/assets.json", "viewer", s.handleExportJSON)
	h("GET", "/api/v1/export/json", "viewer", s.handleExportJSON)
	h("GET", "/api/v1/export/template", "viewer", s.handleExportTemplateDownload)
	h("POST", "/api/v1/import/csv/preview", "editor", s.handleCSVPreview)
	h("POST", "/api/v1/import/csv", "editor", s.handleCSVImport)
	h("POST", "/api/v1/import/json", "editor", s.handleJSONImport)

	// Backups.
	h("GET", "/api/v1/backups", "admin", s.handleListBackups)
	h("POST", "/api/v1/backups", "admin", s.handleCreateBackup)
	h("GET", "/api/v1/backups/{name}/download", "admin", s.handleDownloadBackup)
	h("DELETE", "/api/v1/backups/{name}", "admin", s.handleDeleteBackup)

	// Statistics.
	h("GET", "/api/v1/stats", "viewer", s.handleStats)

	// Fallbacks.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]any{"code": "not_found", "message": "endpoint not found"},
		})
	})
	mux.Handle("/", s.staticHandler())

	return s.commonMiddleware(mux)
}

func (s *Server) staticHandler() http.Handler {
	fsys := web.FS()
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
				"error": map[string]any{"code": "method_not_allowed", "message": "method not allowed"},
			})
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		if f, err := fsys.Open(path); err == nil {
			f.Close()
			if strings.HasPrefix(path, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		// SPA fallback: unknown paths are handled by the React router.
		if strings.Contains(path, ".") {
			http.NotFound(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/"
		fileServer.ServeHTTP(w, r2)
	})
}

func (s *Server) commonMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "same-origin")
		// The embedded Swagger UI uses an inline bootstrap script; the application
		// itself is served with a strict policy.
		if !strings.HasPrefix(r.URL.Path, "/swagger") {
			w.Header().Set("Content-Security-Policy",
				"default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; "+
					"script-src 'self'; connect-src 'self'; frame-src 'self'; object-src 'none'; "+
					"base-uri 'self'; form-action 'self'")
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				slog.Error("panic in request", "path", r.URL.Path, "panic", p)
				if rec.status == http.StatusOK {
					writeJSON(rec, http.StatusInternalServerError, map[string]any{
						"error": map[string]any{"code": "internal_error", "message": "internal server error"},
					})
				}
			}
			slog.Debug("http request", "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "duration", time.Since(start).String())
		}()
		next.ServeHTTP(rec, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// require enforces authentication, role and CSRF requirements.
func (s *Server) require(minRole string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.authenticate(r)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		if p == nil {
			s.writeError(w, r, errUnauthorized("authentication required"))
			return
		}
		if RoleRank(p.Role) < RoleRank(minRole) {
			s.writeError(w, r, &apiError{Status: http.StatusForbidden, Code: "forbidden",
				Message: "your role does not allow this operation"})
			return
		}
		if p.Via == "session" && isMutating(r.Method) {
			header := r.Header.Get("X-CSRF-Token")
			if header == "" || p.CSRF == "" || header != p.CSRF {
				s.writeError(w, r, &apiError{Status: http.StatusForbidden, Code: "csrf_failed",
					Message: "invalid or missing CSRF token"})
				return
			}
		}
		ctx := context.WithValue(r.Context(), principalKey{}, p)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

func (s *Server) authenticate(r *http.Request) (*Principal, error) {
	setupDone, err := s.setupComplete(r.Context())
	if err != nil {
		return nil, err
	}
	if !setupDone {
		return nil, &apiError{Status: http.StatusConflict, Code: "setup_required",
			Message: "AssetKit setup has not been completed"}
	}
	if header := r.Header.Get("Authorization"); header != "" {
		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return nil, errUnauthorized("invalid Authorization header")
		}
		return s.authenticateToken(r.Context(), strings.TrimSpace(parts[1]))
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return nil, errUnauthorized("authentication required")
	}
	return s.authenticateSession(r.Context(), cookie.Value)
}

func (s *Server) authenticateSession(ctx context.Context, token string) (*Principal, error) {
	hash := auth.HashToken(token)
	var p Principal
	var expiresAt string
	var active bool
	err := s.DB.QueryRowContext(ctx, `SELECT s.user_id, s.csrf_token, s.expires_at, u.username, u.display_name, u.role, u.active
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, hash).
		Scan(&p.UserID, &p.CSRF, &expiresAt, &p.Username, &p.DisplayName, &p.Role, &active)
	if err == sql.ErrNoRows {
		return nil, errUnauthorized("session is invalid or expired")
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, errUnauthorized("user account is disabled")
	}
	if exp := modelParseTime(expiresAt); !exp.IsZero() && time.Now().After(exp) {
		return nil, errUnauthorized("session has expired")
	}
	p.Via = "session"
	_, _ = s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, store.Now(), hash)
	return &p, nil
}

func (s *Server) authenticateToken(ctx context.Context, token string) (*Principal, error) {
	hash := auth.HashToken(token)
	var p Principal
	var scope string
	var expiresAt sql.NullString
	var active, userActive bool
	err := s.DB.QueryRowContext(ctx, `SELECT t.id, t.name, t.user_id, t.scope, t.active, t.expires_at,
			u.username, u.display_name, u.role, u.active
		FROM api_tokens t JOIN users u ON u.id = t.user_id WHERE t.token_hash = ?`, hash).
		Scan(&p.TokenID, &p.TokenName, &p.UserID, &scope, &active, &expiresAt,
			&p.Username, &p.DisplayName, &p.Role, &userActive)
	if err == sql.ErrNoRows {
		return nil, errUnauthorized("API token is invalid")
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, errUnauthorized("API token is revoked")
	}
	if !userActive {
		return nil, errUnauthorized("user account is disabled")
	}
	if expiresAt.Valid && expiresAt.String != "" {
		if exp := modelParseTime(expiresAt.String); !exp.IsZero() && time.Now().After(exp) {
			return nil, errUnauthorized("API token has expired")
		}
	}
	// Tokens can never exceed the role of their owner.
	if RoleRank(scopeRole(scope)) < RoleRank(p.Role) {
		p.Role = scopeRole(scope)
	}
	p.Via = "token"
	_, _ = s.DB.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, store.Now(), p.TokenID)
	return &p, nil
}

// writeError converts an error into a JSON error response.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		body := map[string]any{"code": ae.Code, "message": ae.Message}
		if ae.Details != nil {
			body["details"] = ae.Details
		}
		writeJSON(w, ae.Status, map[string]any{"error": body})
		return
	}
	slog.Error("unhandled API error", "path", r.URL.Path, "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": map[string]any{"code": "internal_error", "message": "internal server error"},
	})
}

type apiError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *apiError) Error() string { return e.Message }

func errUnauthorized(msg string) *apiError {
	return &apiError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: msg}
}

func errNotFound(what string) *apiError {
	return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: what + " not found"}
}

func errValidation(details any) *apiError {
	return &apiError{Status: http.StatusUnprocessableEntity, Code: "validation_error",
		Message: "validation failed", Details: details}
}

func errConflict(msg string, details any) *apiError {
	return &apiError{Status: http.StatusConflict, Code: "conflict", Message: msg, Details: details}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		slog.Error("encode response", "error", err)
	}
}

// decodeJSON decodes a request body strictly, rejecting unknown fields when a
// struct is used and enforcing a size limit.
func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	limit := int64(s.Cfg.Server.BodyLimitMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "request body is empty"}
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return &apiError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large",
				Message: fmt.Sprintf("request body exceeds %d MB", s.Cfg.Server.BodyLimitMB)}
		}
		return &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid JSON: " + err.Error()}
	}
	if dec.More() {
		return &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "unexpected trailing JSON"}
	}
	return nil
}

// ---------- small helpers ----------

func pathValue(r *http.Request, name string) string { return r.PathValue(name) }

func qstr(r *http.Request, name string) string { return strings.TrimSpace(r.URL.Query().Get(name)) }

func qint(r *http.Request, name string, def int) int {
	v := qstr(r, name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func qbool(r *http.Request, name string) bool {
	v := strings.ToLower(qstr(r, name))
	return v == "1" || v == "true" || v == "yes"
}

func remoteIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		return strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func parsePage(r *http.Request) (page, perPage int) {
	page = qint(r, "page", 1)
	if page < 1 {
		page = 1
	}
	perPage = qint(r, "per_page", 25)
	if perPage < 1 {
		perPage = 25
	}
	if perPage > 200 {
		perPage = 200
	}
	return page, perPage
}

func pagesOf(total, perPage int) int {
	if perPage <= 0 {
		return 0
	}
	pages := total / perPage
	if total%perPage != 0 {
		pages++
	}
	return pages
}

// ---------- rate limiter ----------

type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	windows map[string][]time.Time
}

func newRateLimiter(limit int) *rateLimiter {
	return &rateLimiter{limit: limit, windows: map[string][]time.Time{}}
}

func (l *rateLimiter) allow(key string) bool {
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.windows) > 5000 {
		for k := range l.windows {
			delete(l.windows, k)
		}
	}
	hits := l.windows[key]
	kept := hits[:0]
	for _, t := range hits {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.windows[key] = kept
		return false
	}
	l.windows[key] = append(kept, now)
	return true
}

func (l *rateLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.windows, key)
	l.mu.Unlock()
}
