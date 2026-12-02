package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"assetkit/internal/model"
)

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var setupAt string
	_ = s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'setup_completed_at'`).Scan(&setupAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"app_name":               s.appName(ctx),
		"public_url":             s.setting(ctx, "public_url", ""),
		"asset_statuses":         s.statuses(ctx),
		"setup_completed_at":     setupAt,
		"version":                s.Version,
		"data_dir":               s.Cfg.Storage.DataDir,
		"backups_directory":      s.Cfg.BackupsPath(),
		"backup_enabled":         s.Cfg.Backup.Enabled,
		"backup_schedule":        s.Cfg.Backup.Schedule,
		"backup_retention":       s.Cfg.Backup.RetentionCount,
		"history_retention_days": s.Cfg.History.RetentionDays,
		"max_upload_mb":          s.Cfg.Uploads.MaxFileSizeMB,
		"request_limit_mb":       s.Cfg.Server.BodyLimitMB,
		"session_hours":          s.Cfg.Auth.SessionHours,
	})
}

type settingsRequest struct {
	AppName       *string              `json:"app_name"`
	PublicURL     *string              `json:"public_url"`
	AssetStatuses *[]model.AssetStatus `json:"asset_statuses"`
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	var problems []map[string]string
	if req.AppName != nil {
		name := strings.TrimSpace(*req.AppName)
		if name == "" {
			problems = append(problems, map[string]string{"field": "app_name", "message": "app name must not be empty"})
		}
		if len(name) > 64 {
			problems = append(problems, map[string]string{"field": "app_name", "message": "app name must be at most 64 characters"})
		}
	}
	if req.PublicURL != nil {
		u := strings.TrimSpace(*req.PublicURL)
		if u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			problems = append(problems, map[string]string{"field": "public_url", "message": "must start with http:// or https://"})
		}
	}
	if req.AssetStatuses != nil {
		if len(*req.AssetStatuses) == 0 {
			problems = append(problems, map[string]string{"field": "asset_statuses", "message": "at least one status is required"})
		}
		seen := map[string]bool{}
		for _, st := range *req.AssetStatuses {
			if strings.TrimSpace(st.Key) == "" || strings.TrimSpace(st.Label) == "" {
				problems = append(problems, map[string]string{"field": "asset_statuses", "message": "every status needs a key and a label"})
			}
			if seen[st.Key] {
				problems = append(problems, map[string]string{"field": "asset_statuses", "message": "duplicate status key " + st.Key})
			}
			seen[st.Key] = true
		}
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	ctx := r.Context()
	if req.AppName != nil {
		if err := setSetting(ctx, s.DB, "app_name", strings.TrimSpace(*req.AppName)); err != nil {
			s.writeError(w, r, err)
			return
		}
	}
	if req.PublicURL != nil {
		if err := setSetting(ctx, s.DB, "public_url", strings.TrimSpace(*req.PublicURL)); err != nil {
			s.writeError(w, r, err)
			return
		}
	}
	if req.AssetStatuses != nil {
		data, err := json.Marshal(*req.AssetStatuses)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		if err := setSetting(ctx, s.DB, "asset_statuses", string(data)); err != nil {
			s.writeError(w, r, err)
			return
		}
	}
	s.handleGetSettings(w, r)
}
