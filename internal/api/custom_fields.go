package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/fields"
	"assetkit/internal/model"
	"assetkit/internal/store"
)

func (s *Server) handleListCustomFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.DB.QueryContext(ctx, `SELECT `+customFieldColumns+` FROM custom_fields ORDER BY position, label COLLATE NOCASE`)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []*model.CustomField{}
	for rows.Next() {
		f, err := scanCustomField(rows.Scan)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		items = append(items, f)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	usage := map[string]int{}
	urows, err := s.DB.QueryContext(ctx, `SELECT field_id, COUNT(*) FROM asset_type_fields GROUP BY field_id`)
	if err == nil {
		for urows.Next() {
			var id string
			var n int
			if err := urows.Scan(&id, &n); err == nil {
				usage[id] = n
			}
		}
		urows.Close()
	}
	out := make([]model.CustomField, 0, len(items))
	for _, f := range items {
		f.UsageCount = usage[f.ID]
		out = append(out, *f)
	}
	writeJSON(w, http.StatusOK, model.Page[model.CustomField]{
		Items: out, Total: len(out), Page: 1, PerPage: len(out), Pages: 1,
	})
}

type customFieldRequest struct {
	Key            string               `json:"key"`
	Label          string               `json:"label"`
	Type           string               `json:"type"`
	Description    string               `json:"description"`
	HelpText       string               `json:"help_text"`
	Unit           string               `json:"unit"`
	DefaultValue   json.RawMessage      `json:"default_value"`
	Validation     *map[string]any      `json:"validation"`
	Columns        *[]model.TableColumn `json:"columns"`
	HistoryEnabled *bool                `json:"history_enabled"`
	Position       *int                 `json:"position"`
}

func (s *Server) handleGetCustomField(w http.ResponseWriter, r *http.Request) {
	f, err := s.customFieldByIDOrKey(r.Context(), s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) handleCreateCustomField(w http.ResponseWriter, r *http.Request) {
	var req customFieldRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	ctx := r.Context()
	f := &model.CustomField{
		ID:             uuid.NewString(),
		Key:            strings.TrimSpace(req.Key),
		Label:          strings.TrimSpace(req.Label),
		Type:           strings.TrimSpace(req.Type),
		Description:    req.Description,
		HelpText:       strings.TrimSpace(req.HelpText),
		Unit:           strings.TrimSpace(req.Unit),
		HistoryEnabled: true,
	}
	if req.Validation != nil {
		f.Validation = *req.Validation
	} else {
		f.Validation = map[string]any{}
	}
	if req.Columns != nil {
		f.TableColumns = *req.Columns
	}
	if req.HistoryEnabled != nil {
		f.HistoryEnabled = *req.HistoryEnabled
	}
	if req.Position != nil {
		f.Position = *req.Position
	} else {
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 10 FROM custom_fields`).Scan(&f.Position)
	}
	if len(req.DefaultValue) > 0 && !isNull(req.DefaultValue) {
		var raw any
		v, err := decodeValue(req.DefaultValue)
		if err != nil {
			s.writeError(w, r, errValidation([]map[string]string{{"field": "default_value", "message": "invalid JSON"}}))
			return
		}
		raw = v
		norm, problems := fields.Normalize(ctx, s.DB, f, raw, "")
		if len(problems) > 0 {
			out := make([]map[string]string, 0, len(problems))
			for _, p := range problems {
				out = append(out, map[string]string{"field": "default_value", "message": p.Message})
			}
			s.writeError(w, r, errValidation(out))
			return
		}
		canonical, err := fields.MarshalCanonical(norm)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		f.DefaultValue = json.RawMessage(canonical)
	}
	if problems := fields.ValidateDefinition(ctx, s.DB, f); len(problems) > 0 {
		out := make([]map[string]string, 0, len(problems))
		for _, p := range problems {
			out = append(out, map[string]string{"field": p.Column, "message": p.Message})
		}
		s.writeError(w, r, errValidation(out))
		return
	}
	validation, _ := json.Marshal(f.Validation)
	columns, _ := json.Marshal(f.TableColumns)
	now := store.Now()
	var defaultVal any
	if len(f.DefaultValue) > 0 {
		defaultVal = string(f.DefaultValue)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO custom_fields
		(id, key, label, type, description, help_text, default_value, unit, validation, table_columns, history_enabled, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.Key, f.Label, f.Type, f.Description, f.HelpText, defaultVal, f.Unit,
		string(validation), string(columns), f.HistoryEnabled, f.Position, now, now); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("a custom field with this key already exists", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	f.CreatedAt = now
	f.UpdatedAt = now
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) handleUpdateCustomField(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	existing, err := s.customFieldByIDOrKey(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var req customFieldRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if strings.TrimSpace(req.Key) != "" && strings.TrimSpace(req.Key) != existing.Key {
		s.writeError(w, r, errValidation([]map[string]string{{"field": "key",
			"message": "the API key is immutable"}}))
		return
	}
	proposed := *existing
	if strings.TrimSpace(req.Label) != "" {
		proposed.Label = strings.TrimSpace(req.Label)
	}
	if strings.TrimSpace(req.Type) != "" {
		proposed.Type = strings.TrimSpace(req.Type)
	}
	if req.Description != "" {
		proposed.Description = req.Description
	}
	if req.HelpText != "" {
		proposed.HelpText = strings.TrimSpace(req.HelpText)
	}
	if req.Unit != "" {
		proposed.Unit = strings.TrimSpace(req.Unit)
	}
	if req.Validation != nil {
		proposed.Validation = *req.Validation
	}
	if req.Columns != nil {
		proposed.TableColumns = *req.Columns
	}
	if req.HistoryEnabled != nil {
		proposed.HistoryEnabled = *req.HistoryEnabled
	}
	if req.Position != nil {
		proposed.Position = *req.Position
	}
	if len(req.DefaultValue) > 0 {
		if isNull(req.DefaultValue) {
			proposed.DefaultValue = nil
		} else {
			raw, err := decodeValue(req.DefaultValue)
			if err != nil {
				s.writeError(w, r, errValidation([]map[string]string{{"field": "default_value", "message": "invalid JSON"}}))
				return
			}
			norm, problems := fields.Normalize(ctx, s.DB, &proposed, raw, "")
			if len(problems) > 0 {
				out := make([]map[string]string, 0, len(problems))
				for _, p := range problems {
					out = append(out, map[string]string{"field": "default_value", "message": p.Message})
				}
				s.writeError(w, r, errValidation(out))
				return
			}
			canonical, _ := fields.MarshalCanonical(norm)
			proposed.DefaultValue = json.RawMessage(canonical)
		}
	}
	if problems := fields.ValidateDefinition(ctx, s.DB, &proposed); len(problems) > 0 {
		out := make([]map[string]string, 0, len(problems))
		for _, p := range problems {
			out = append(out, map[string]string{"field": p.Column, "message": p.Message})
		}
		s.writeError(w, r, errValidation(out))
		return
	}

	type row struct {
		assetID   string
		assetName string
		raw       string
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT v.asset_id, a.name, v.value FROM asset_values v
		JOIN assets a ON a.id = v.asset_id WHERE v.field_id = ?`, existing.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var values []row
	for rows.Next() {
		var rw row
		if err := rows.Scan(&rw.assetID, &rw.assetName, &rw.raw); err != nil {
			rows.Close()
			s.writeError(w, r, err)
			return
		}
		values = append(values, rw)
	}
	rows.Close()

	type change struct {
		assetID string
		value   string
	}
	var changes []change
	var problems []map[string]string
	typeChanging := proposed.Type != existing.Type
	if typeChanging {
		converter := *existing
		converter.Validation = proposed.Validation
		converter.TableColumns = proposed.TableColumns
		for _, v := range values {
			newVal, probs := fields.ConvertValue(ctx, s.DB, &converter, proposed.Type, v.raw)
			if len(probs) > 0 {
				if len(problems) < 10 {
					problems = append(problems, map[string]string{
						"field": existing.Key, "asset": v.assetName,
						"message": "existing value cannot be converted: " + probs[0].Message,
					})
				}
				continue
			}
			canonical, err := fields.MarshalCanonical(newVal)
			if err != nil {
				s.writeError(w, r, err)
				return
			}
			if canonical != v.raw {
				changes = append(changes, change{assetID: v.assetID, value: canonical})
			}
		}
	} else {
		for _, v := range values {
			raw, err := decodeValue(json.RawMessage(v.raw))
			if err != nil {
				continue
			}
			_, probs := fields.Normalize(ctx, s.DB, &proposed, raw, v.assetID)
			if len(probs) > 0 && len(problems) < 10 {
				problems = append(problems, map[string]string{
					"field": existing.Key, "asset": v.assetName,
					"message": "existing value violates the new rules: " + probs[0].Message,
				})
			}
		}
	}
	if len(problems) > 0 {
		s.writeError(w, r, &apiError{Status: http.StatusUnprocessableEntity, Code: "validation_error",
			Message: fmt.Sprintf("%d existing value(s) cannot be migrated without data loss", len(values)),
			Details: problems})
		return
	}
	validation, _ := json.Marshal(proposed.Validation)
	columns, _ := json.Marshal(proposed.TableColumns)
	now := store.Now()
	var defaultVal any
	if len(proposed.DefaultValue) > 0 {
		defaultVal = string(proposed.DefaultValue)
	}
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE custom_fields SET label = ?, type = ?, description = ?, help_text = ?,
			default_value = ?, unit = ?, validation = ?, table_columns = ?, history_enabled = ?, position = ?, updated_at = ?
			WHERE id = ?`,
			proposed.Label, proposed.Type, proposed.Description, proposed.HelpText, defaultVal, proposed.Unit,
			string(validation), string(columns), proposed.HistoryEnabled, proposed.Position, now, existing.ID); err != nil {
			return err
		}
		for _, c := range changes {
			if _, err := tx.ExecContext(ctx, `UPDATE asset_values SET value = ?, updated_at = ? WHERE asset_id = ? AND field_id = ?`,
				c.value, now, c.assetID, existing.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	proposed.UpdatedAt = now
	writeJSON(w, http.StatusOK, proposed)
}

func (s *Server) handleDeleteCustomField(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := s.customFieldByIDOrKey(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var typeCount, valueCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_type_fields WHERE field_id = ?`, f.ID).Scan(&typeCount); err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_values WHERE field_id = ?`, f.ID).Scan(&valueCount); err != nil {
		s.writeError(w, r, err)
		return
	}
	force := qbool(r, "force")
	if !force && (typeCount > 0 || valueCount > 0) {
		affected, _ := s.affectedAssets(ctx, f.ID)
		s.writeError(w, r, &apiError{
			Status:  http.StatusConflict,
			Code:    "field_in_use",
			Message: fmt.Sprintf("custom field is assigned to %d asset type(s) and holds %d value(s)", typeCount, valueCount),
			Details: map[string]any{"asset_type_count": typeCount, "value_count": valueCount, "assets": affected},
		})
		return
	}
	// Collect attachments that belong to this field so the files can be removed.
	type att struct{ id, stored string }
	var attachments []att
	arows, err := s.DB.QueryContext(ctx, `SELECT id, stored_name FROM attachments WHERE field_id = ?`, f.ID)
	if err == nil {
		for arows.Next() {
			var a att
			if err := arows.Scan(&a.id, &a.stored); err == nil {
				attachments = append(attachments, a)
			}
		}
		arows.Close()
	}
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM attachments WHERE field_id = ?`, f.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM asset_values WHERE field_id = ?`, f.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM asset_type_fields WHERE field_id = ?`, f.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM custom_fields WHERE id = ?`, f.ID)
		return err
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	for _, a := range attachments {
		s.removeAttachmentFile(a.stored)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) affectedAssets(ctx context.Context, fieldID string) ([]map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.name FROM assets a
		JOIN asset_values v ON v.asset_id = a.id WHERE v.field_id = ? ORDER BY a.name LIMIT 10`, fieldID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out = append(out, map[string]string{"id": id, "name": name})
	}
	return out, rows.Err()
}
