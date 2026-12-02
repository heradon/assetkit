package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

func (s *Server) handleListAttachments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.asset_id, COALESCE(a.field_id, ''), COALESCE(f.key, ''),
			a.filename, a.size, a.mime, a.created_at, a.created_by
		FROM attachments a LEFT JOIN custom_fields f ON f.id = a.field_id
		WHERE a.asset_id = ? ORDER BY a.created_at`, a.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []model.Attachment{}
	for rows.Next() {
		var at model.Attachment
		if err := rows.Scan(&at.ID, &at.AssetID, &at.FieldID, &at.FieldKey, &at.Filename, &at.Size,
			&at.Mime, &at.CreatedAt, &at.CreatedBy); err != nil {
			s.writeError(w, r, err)
			return
		}
		at.URL = "/api/v1/attachments/" + at.ID + "/download"
		items = append(items, at)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_id": a.ID, "items": items})
}

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "attachment"
	}
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}

func (s *Server) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	limit := int64(s.Cfg.Uploads.MaxFileSizeMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+int64(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeError(w, r, &apiError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large",
				Message: fmt.Sprintf("file exceeds the %d MB upload limit", s.Cfg.Uploads.MaxFileSizeMB)})
			return
		}
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request",
			Message: "request must be multipart/form-data with a 'file' part"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "missing 'file' part"})
		return
	}
	defer file.Close()
	fieldKey := strings.TrimSpace(r.FormValue("field"))
	var assignment *Assignment
	if fieldKey != "" {
		assignments, err := loadAssignments(ctx, s.DB, a.TypeID)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		for i := range assignments {
			if assignments[i].Field.Key == fieldKey {
				assignment = &assignments[i]
				break
			}
		}
		if assignment == nil {
			s.writeError(w, r, errValidation([]Problem{{Key: "field", Message: "unknown custom field for this asset type"}}))
			return
		}
		if assignment.Field.Type != model.TypeAttachment {
			s.writeError(w, r, errValidation([]Problem{{Key: "field", Message: "field is not an attachment field"}}))
			return
		}
		if err := checkAttachmentRules(&assignment.Field, header.Filename, header.Size); err != nil {
			s.writeError(w, r, errValidation([]Problem{{Key: fieldKey, Message: err.Error()}}))
			return
		}
	}
	if header.Size > limit {
		s.writeError(w, r, &apiError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large",
			Message: fmt.Sprintf("file exceeds the %d MB upload limit", s.Cfg.Uploads.MaxFileSizeMB)})
		return
	}
	storedName := uuid.NewString() + ".bin"
	dir := s.Cfg.AttachmentsPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.writeError(w, r, err)
		return
	}
	dest, err := os.OpenFile(filepath.Join(dir, storedName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	written, copyErr := io.Copy(dest, io.LimitReader(file, limit+1))
	closeErr := dest.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(filepath.Join(dir, storedName))
		s.writeError(w, r, fmt.Errorf("store attachment: %v", copyErr))
		return
	}
	if written > limit {
		_ = os.Remove(filepath.Join(dir, storedName))
		s.writeError(w, r, &apiError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large",
			Message: fmt.Sprintf("file exceeds the %d MB upload limit", s.Cfg.Uploads.MaxFileSizeMB)})
		return
	}
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(header.Filename))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	at := model.Attachment{
		ID: uuid.NewString(), AssetID: a.ID, Filename: sanitizeFilename(header.Filename),
		Size: written, Mime: mimeType, CreatedAt: store.Now(), CreatedBy: actorName(principalFrom(ctx)),
	}
	if assignment != nil {
		at.FieldID = assignment.Field.ID
		at.FieldKey = assignment.Field.Key
	}
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var fieldID any
		if assignment != nil {
			fieldID = assignment.Field.ID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO attachments
			(id, asset_id, field_id, filename, stored_name, size, mime, created_at, created_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			at.ID, at.AssetID, fieldID, at.Filename, storedName, at.Size, at.Mime, at.CreatedAt, at.CreatedBy); err != nil {
			return err
		}
		if assignment != nil {
			// Append the new attachment to the field value list.
			var raw string
			err := tx.QueryRowContext(ctx, `SELECT value FROM asset_values WHERE asset_id = ? AND field_id = ?`,
				a.ID, assignment.Field.ID).Scan(&raw)
			var ids []string
			if err == nil {
				_ = json.Unmarshal([]byte(raw), &ids)
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			ids = append(ids, at.ID)
			canonical, _ := json.Marshal(ids)
			now := store.Now()
			if _, err := tx.ExecContext(ctx, `INSERT INTO asset_values (asset_id, field_id, value, updated_at)
				VALUES (?, ?, ?, ?) ON CONFLICT (asset_id, field_id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
				a.ID, assignment.Field.ID, string(canonical), now); err != nil {
				return err
			}
			if err := insertHistory(ctx, tx, a.ID, assignment.Field.Key, assignment.Field.Label,
				jsonPtr(mustJSON(at.Filename)), jsonPtr(mustJSON(at.Filename)), p2, "", "attachment_added"); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE assets SET updated_at = ? WHERE id = ?`, store.Now(), a.ID)
		return err
	})
	if err != nil {
		_ = os.Remove(filepath.Join(dir, storedName))
		s.writeError(w, r, err)
		return
	}
	at.URL = "/api/v1/attachments/" + at.ID + "/download"
	writeJSON(w, http.StatusCreated, at)
}

func checkAttachmentRules(f *model.CustomField, filename string, size int64) error {
	if exts := stringList(f.Validation["allowed_extensions"]); len(exts) > 0 {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
		ok := false
		for _, allowed := range exts {
			if strings.TrimPrefix(strings.ToLower(allowed), ".") == ext {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("file type .%s is not allowed (allowed: %s)", ext, strings.Join(exts, ", "))
		}
	}
	if maxMB := numberOrZero(f.Validation["max_size_mb"]); maxMB > 0 && float64(size) > maxMB*1024*1024 {
		return fmt.Errorf("file exceeds the configured maximum of %.0f MB", maxMB)
	}
	return nil
}

func stringList(v any) []string {
	list, ok := v.([]any)
	if !ok {
		if s, ok := v.([]string); ok {
			return s
		}
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func numberOrZero(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case json.Number:
		f, _ := n.Float64()
		return f
	case int:
		return float64(n)
	}
	return 0
}

func (s *Server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	var at model.Attachment
	var storedName string
	err := s.DB.QueryRowContext(r.Context(), `SELECT id, asset_id, filename, stored_name, size, mime, created_at
		FROM attachments WHERE id = ?`, pathValue(r, "id")).
		Scan(&at.ID, &at.AssetID, &at.Filename, &storedName, &at.Size, &at.Mime, &at.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("attachment"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	path := s.attachmentsDiskPath(storedName)
	file, err := os.Open(path)
	if err != nil {
		s.writeError(w, r, &apiError{Status: http.StatusNotFound, Code: "not_found",
			Message: "attachment file is missing on disk"})
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", at.Mime)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": at.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, at.Filename, info.ModTime(), file)
}

func (s *Server) handleDeleteAttachment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var at model.Attachment
	var storedName string
	var fieldID sql.NullString
	var fieldKey, fieldLabel string
	err := s.DB.QueryRowContext(ctx, `SELECT a.id, a.asset_id, a.filename, a.stored_name, COALESCE(a.field_id, ''),
			COALESCE(f.key, ''), COALESCE(f.label, '')
		FROM attachments a LEFT JOIN custom_fields f ON f.id = a.field_id WHERE a.id = ?`, pathValue(r, "id")).
		Scan(&at.ID, &at.AssetID, &at.Filename, &storedName, &fieldID, &fieldKey, &fieldLabel)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("attachment"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if fieldID.Valid && fieldID.String != "" {
			var raw string
			if err := tx.QueryRowContext(ctx, `SELECT value FROM asset_values WHERE asset_id = ? AND field_id = ?`,
				at.AssetID, fieldID.String).Scan(&raw); err == nil {
				var ids []string
				_ = json.Unmarshal([]byte(raw), &ids)
				out := make([]string, 0, len(ids))
				for _, id := range ids {
					if id != at.ID {
						out = append(out, id)
					}
				}
				canonical, _ := json.Marshal(out)
				if _, err := tx.ExecContext(ctx, `UPDATE asset_values SET value = ?, updated_at = ? WHERE asset_id = ? AND field_id = ?`,
					string(canonical), store.Now(), at.AssetID, fieldID.String); err != nil {
					return err
				}
			}
			if err := insertHistory(ctx, tx, at.AssetID, fieldKey, fieldLabel,
				jsonPtr(mustJSON(at.Filename)), jsonPtr("null"), p2, "", "attachment_removed"); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM attachments WHERE id = ?`, at.ID)
		return err
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.removeAttachmentFile(storedName)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) attachmentFiles(ctx context.Context, assetID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT stored_name FROM attachments WHERE asset_id = ?`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
