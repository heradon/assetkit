package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

func (s *Server) handleListAssetTypes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id, t.key, t.name, t.description, t.icon, t.position,
			t.created_at, t.updated_at,
			(SELECT COUNT(*) FROM asset_type_fields f WHERE f.asset_type_id = t.id) AS field_count,
			(SELECT COUNT(*) FROM assets a WHERE a.asset_type_id = t.id) AS asset_count
		FROM asset_types t ORDER BY t.position, t.name COLLATE NOCASE`)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []model.AssetType{}
	for rows.Next() {
		var t model.AssetType
		if err := rows.Scan(&t.ID, &t.Key, &t.Name, &t.Description, &t.Icon, &t.Position,
			&t.CreatedAt, &t.UpdatedAt, &t.FieldCount, &t.AssetCount); err != nil {
			s.writeError(w, r, err)
			return
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[model.AssetType]{
		Items: items, Total: len(items), Page: 1, PerPage: len(items), Pages: 1,
	})
}

type assetTypeRequest struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Position    *int   `json:"position"`
}

func (s *Server) handleCreateAssetType(w http.ResponseWriter, r *http.Request) {
	var req assetTypeRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	req.Key = strings.TrimSpace(req.Key)
	req.Name = strings.TrimSpace(req.Name)
	var problems []map[string]string
	if !validIdentifierKey(req.Key) {
		problems = append(problems, map[string]string{"field": "key",
			"message": "key must match ^[a-z][a-z0-9_]*$ and is immutable"})
	}
	if req.Name == "" {
		problems = append(problems, map[string]string{"field": "name", "message": "name is required"})
	}
	if len(req.Name) > 120 {
		problems = append(problems, map[string]string{"field": "name", "message": "name must be at most 120 characters"})
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	now := store.Now()
	t := model.AssetType{
		ID: uuid.NewString(), Key: req.Key, Name: req.Name, Description: strings.TrimSpace(req.Description),
		Icon: strings.TrimSpace(req.Icon), CreatedAt: now, UpdatedAt: now,
	}
	if req.Position != nil {
		t.Position = *req.Position
	} else {
		_ = s.DB.QueryRowContext(r.Context(), `SELECT COALESCE(MAX(position), 0) + 10 FROM asset_types`).Scan(&t.Position)
	}
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO asset_types (id, key, name, description, icon, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, t.Key, t.Name, t.Description, t.Icon, t.Position, now, now); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("an asset type with this key already exists", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleGetAssetType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.assetTypeByIDOrKey(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	assignments, err := loadAssignments(ctx, s.DB, t.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	t.Fields = make([]model.AssetTypeField, 0, len(assignments))
	for _, a := range assignments {
		t.Fields = append(t.Fields, model.AssetTypeField{
			FieldID: a.Field.ID, Key: a.Field.Key, Label: a.Field.Label, Type: a.Field.Type,
			Required: a.Required, Position: a.Position, Unit: a.Field.Unit,
			HelpText: a.Field.HelpText, Description: a.Field.Description,
			HistoryEnabled: a.Field.HistoryEnabled,
			Validation:     a.Field.Validation,
			Columns:        a.Field.TableColumns,
		})
	}
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE asset_type_id = ?`, t.ID).Scan(&t.AssetCount)
	t.FieldCount = len(t.Fields)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleUpdateAssetType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.assetTypeByIDOrKey(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		Icon        *string `json:"icon"`
		Position    *int    `json:"position"`
	}
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	var problems []map[string]string
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		problems = append(problems, map[string]string{"field": "name", "message": "name must not be empty"})
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	if req.Name != nil {
		t.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		t.Description = *req.Description
	}
	if req.Icon != nil {
		t.Icon = strings.TrimSpace(*req.Icon)
	}
	if req.Position != nil {
		t.Position = *req.Position
	}
	t.UpdatedAt = store.Now()
	if _, err := s.DB.ExecContext(ctx, `UPDATE asset_types SET name = ?, description = ?, icon = ?, position = ?, updated_at = ? WHERE id = ?`,
		t.Name, t.Description, t.Icon, t.Position, t.UpdatedAt, t.ID); err != nil {
		s.writeError(w, r, err)
		return
	}
	s.handleGetAssetType(w, r)
}

func (s *Server) handleDeleteAssetType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.assetTypeByIDOrKey(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var assetCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE asset_type_id = ?`, t.ID).Scan(&assetCount); err != nil {
		s.writeError(w, r, err)
		return
	}
	if assetCount > 0 {
		s.writeError(w, r, errConflict(fmt.Sprintf("asset type is used by %d asset(s) and cannot be deleted", assetCount),
			map[string]any{"asset_count": assetCount}))
		return
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM asset_types WHERE id = ?`, t.ID); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type setFieldsRequest struct {
	Fields []struct {
		Field    string `json:"field"`
		Required bool   `json:"required"`
		Position *int   `json:"position"`
	} `json:"fields"`
}

func (s *Server) handleSetAssetTypeFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.assetTypeByIDOrKey(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var req setFieldsRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	type resolved struct {
		fieldID  string
		required bool
		position int
	}
	var resolvedList []resolved
	seen := map[string]bool{}
	for idx, item := range req.Fields {
		f, err := s.customFieldByIDOrKey(ctx, s.DB, strings.TrimSpace(item.Field))
		if err != nil {
			if ae, ok := err.(*apiError); ok && ae.Status == http.StatusNotFound {
				s.writeError(w, r, errValidation([]map[string]string{{"field": "fields",
					"message": "unknown custom field " + item.Field}}))
				return
			}
			s.writeError(w, r, err)
			return
		}
		if seen[f.ID] {
			s.writeError(w, r, errValidation([]map[string]string{{"field": "fields",
				"message": "field assigned twice: " + f.Key}}))
			return
		}
		seen[f.ID] = true
		pos := (idx + 1) * 10
		if item.Position != nil {
			pos = *item.Position
		}
		resolvedList = append(resolvedList, resolved{fieldID: f.ID, required: item.Required, position: pos})
	}
	// New required fields must be satisfied by all existing assets.
	var missing []map[string]string
	for _, item := range resolvedList {
		if !item.required {
			continue
		}
		var fieldKey string
		_ = s.DB.QueryRowContext(ctx, `SELECT key FROM custom_fields WHERE id = ?`, item.fieldID).Scan(&fieldKey)
		rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.name FROM assets a
			WHERE a.asset_type_id = ?
			AND NOT EXISTS (SELECT 1 FROM asset_values v WHERE v.asset_id = a.id AND v.field_id = ? AND v.value NOT IN ('null','""','[]'))
			LIMIT 5`, t.ID, item.fieldID)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		for rows.Next() {
			var aid, aname string
			if err := rows.Scan(&aid, &aname); err != nil {
				rows.Close()
				s.writeError(w, r, err)
				return
			}
			missing = append(missing, map[string]string{"field": fieldKey, "asset": aname,
				"message": "existing asset has no value for newly required field"})
		}
		rows.Close()
	}
	if len(missing) > 0 {
		s.writeError(w, r, errValidation(missing))
		return
	}
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM asset_type_fields WHERE asset_type_id = ?`, t.ID); err != nil {
			return err
		}
		for _, item := range resolvedList {
			if _, err := tx.ExecContext(ctx, `INSERT INTO asset_type_fields (asset_type_id, field_id, required, position)
				VALUES (?, ?, ?, ?)`, t.ID, item.fieldID, item.required, item.position); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE asset_types SET updated_at = ? WHERE id = ?`, store.Now(), t.ID)
		return err
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.handleGetAssetType(w, r)
}

func validIdentifierKey(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i, r := range s {
		if r >= 'a' && r <= 'z' {
			continue
		}
		if i > 0 && ((r >= '0' && r <= '9') || r == '_') {
			continue
		}
		return false
	}
	return true
}
