package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"assetkit/internal/fields"
	"assetkit/internal/model"
	"assetkit/internal/store"
)

// Problem is the validation problem type shared with the fields package.
type Problem = fields.Problem

const (
	sessionCookie = "assetkit_session"
	csrfCookie    = "assetkit_csrf"
)

// querier is satisfied by *sql.DB and *sql.Tx.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func modelParseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// getSetting reads a settings value, returning def when absent.
func getSetting(ctx context.Context, q querier, key, def string) string {
	var v string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err != nil {
		return def
	}
	return v
}

func (s *Server) setting(ctx context.Context, key, def string) string {
	return getSetting(ctx, s.DB, key, def)
}

func setSetting(ctx context.Context, q querier, key, value string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Server) appName(ctx context.Context) string {
	return s.setting(ctx, "app_name", "AssetKit")
}

// setupComplete reports whether at least one user exists.
func (s *Server) setupComplete(ctx context.Context) (bool, error) {
	var count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// defaultStatuses are suggestions shown by the WebUI. The status value itself
// is free text, so deployments can use their own vocabulary.
func defaultStatuses() []model.AssetStatus {
	return []model.AssetStatus{
		{Key: "in_use", Label: "In Verwendung"},
		{Key: "storage", Label: "Lager"},
		{Key: "repair", Label: "Reparatur"},
		{Key: "retired", Label: "Ausgemustert"},
		{Key: "lost", Label: "Verloren"},
	}
}

func (s *Server) statuses(ctx context.Context) []model.AssetStatus {
	raw := s.setting(ctx, "asset_statuses", "")
	if raw == "" {
		return defaultStatuses()
	}
	var out []model.AssetStatus
	if err := json.Unmarshal([]byte(raw), &out); err != nil || len(out) == 0 {
		return defaultStatuses()
	}
	return out
}

func (s *Server) validateStatus(ctx context.Context, status string) error {
	if strings.TrimSpace(status) == "" {
		return errors.New("status must not be empty")
	}
	if len(status) > 64 {
		return errors.New("status must be at most 64 characters")
	}
	return nil
}

// decodeMap decodes a JSON object while keeping raw values, allowing handlers to
// distinguish absent fields from explicit nulls.
func (s *Server) decodeMap(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, error) {
	var raw map[string]json.RawMessage
	if err := s.decodeJSON(w, r, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "request body must be a JSON object"}
	}
	return raw, nil
}

// decodeValue turns a raw JSON value into a generic value using json.Number.
func decodeValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func isNull(raw json.RawMessage) bool {
	return len(raw) == 0 || strings.TrimSpace(string(raw)) == "null"
}

func rawString(m map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := m[key]
	if !ok || isNull(raw) {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func rawBool(m map[string]json.RawMessage, key string) (bool, bool) {
	raw, ok := m[key]
	if !ok || isNull(raw) {
		return false, false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, false
	}
	return b, true
}

// actorName returns a human readable actor for history entries.
func actorName(p *Principal) string {
	if p == nil {
		return "system"
	}
	if p.DisplayName != "" {
		return p.DisplayName + " (" + p.Username + ")"
	}
	return p.Username
}

func (s *Server) recordAudit() string { return store.Now() }

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
