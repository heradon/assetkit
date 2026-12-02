package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

// scanCustomField scans a custom_fields row (column order is fixed).
func scanCustomField(scan func(dest ...any) error) (*model.CustomField, error) {
	var f model.CustomField
	var defaultVal sql.NullString
	var validation, columns string
	var history int
	err := scan(&f.ID, &f.Key, &f.Label, &f.Type, &f.Description, &f.HelpText,
		&defaultVal, &f.Unit, &validation, &columns, &history, &f.Position, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		return nil, err
	}
	f.HistoryEnabled = history != 0
	if defaultVal.Valid && defaultVal.String != "" {
		f.DefaultValue = json.RawMessage(defaultVal.String)
	}
	f.Validation = map[string]any{}
	if validation != "" {
		_ = json.Unmarshal([]byte(validation), &f.Validation)
	}
	if columns != "" && columns != "[]" {
		_ = json.Unmarshal([]byte(columns), &f.TableColumns)
	}
	return &f, nil
}

const customFieldColumns = `id, key, label, type, description, help_text, default_value, unit, validation, table_columns, history_enabled, position, created_at, updated_at`

func (s *Server) customFieldByIDOrKey(ctx context.Context, q querier, idOrKey string) (*model.CustomField, error) {
	row := q.QueryRowContext(ctx, `SELECT `+customFieldColumns+` FROM custom_fields WHERE id = ? OR key = ?`, idOrKey, idOrKey)
	f, err := scanCustomField(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound("custom field")
	}
	return f, err
}

func (s *Server) assetTypeByIDOrKey(ctx context.Context, q querier, idOrKey string) (*model.AssetType, error) {
	var t model.AssetType
	err := q.QueryRowContext(ctx, `SELECT id, key, name, description, icon, position, created_at, updated_at
		FROM asset_types WHERE id = ? OR key = ?`, idOrKey, idOrKey).
		Scan(&t.ID, &t.Key, &t.Name, &t.Description, &t.Icon, &t.Position, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound("asset type")
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// Assignment couples a field definition with its per-type configuration.
type Assignment struct {
	Field    model.CustomField
	Required bool
	Position int
}

func loadAssignments(ctx context.Context, q querier, typeID string) ([]Assignment, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+prefixedColumns("f", customFieldColumns)+`,
			atf.required, atf.position
		FROM asset_type_fields atf JOIN custom_fields f ON f.id = atf.field_id
		WHERE atf.asset_type_id = ? ORDER BY atf.position, f.label`, typeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Assignment{}
	for rows.Next() {
		var f model.CustomField
		var defaultVal sql.NullString
		var validation, columns string
		var history int
		var required bool
		var position int
		if err := rows.Scan(&f.ID, &f.Key, &f.Label, &f.Type, &f.Description, &f.HelpText,
			&defaultVal, &f.Unit, &validation, &columns, &history, &f.Position, &f.CreatedAt, &f.UpdatedAt,
			&required, &position); err != nil {
			return nil, err
		}
		f.HistoryEnabled = history != 0
		if defaultVal.Valid && defaultVal.String != "" {
			f.DefaultValue = json.RawMessage(defaultVal.String)
		}
		f.Validation = map[string]any{}
		if validation != "" {
			_ = json.Unmarshal([]byte(validation), &f.Validation)
		}
		if columns != "" && columns != "[]" {
			_ = json.Unmarshal([]byte(columns), &f.TableColumns)
		}
		out = append(out, Assignment{Field: f, Required: required, Position: position})
	}
	return out, rows.Err()
}

// prefixedColumns adds a table alias to a plain column list.
func prefixedColumns(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

func loadAssetTags(ctx context.Context, q querier, assetID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.name FROM asset_tags at JOIN tags t ON t.id = at.tag_id
		WHERE at.asset_id = ? ORDER BY t.name COLLATE NOCASE`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tags = append(tags, name)
	}
	return tags, rows.Err()
}

func loadAssetIdentifiers(ctx context.Context, q querier, assetID string) ([]model.ExternalIdentifier, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, source, external_id, created_at FROM external_identifiers
		WHERE asset_id = ? ORDER BY source, external_id`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ExternalIdentifier{}
	for rows.Next() {
		var e model.ExternalIdentifier
		if err := rows.Scan(&e.ID, &e.Source, &e.ExternalID, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// fieldValue is a stored custom field value joined with its definition.
type fieldValue struct {
	Field model.CustomField
	Raw   string
	Value any
}

func loadAssetValues(ctx context.Context, q querier, assetID string) (map[string]*fieldValue, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+prefixedColumns("f", customFieldColumns)+`, v.value
		FROM asset_values v JOIN custom_fields f ON f.id = v.field_id
		WHERE v.asset_id = ?`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*fieldValue{}
	for rows.Next() {
		var f model.CustomField
		var defaultVal sql.NullString
		var validation, columns, raw string
		var history int
		if err := rows.Scan(&f.ID, &f.Key, &f.Label, &f.Type, &f.Description, &f.HelpText,
			&defaultVal, &f.Unit, &validation, &columns, &history, &f.Position, &f.CreatedAt, &f.UpdatedAt, &raw); err != nil {
			return nil, err
		}
		f.HistoryEnabled = history != 0
		if defaultVal.Valid && defaultVal.String != "" {
			f.DefaultValue = json.RawMessage(defaultVal.String)
		}
		f.Validation = map[string]any{}
		if validation != "" {
			_ = json.Unmarshal([]byte(validation), &f.Validation)
		}
		if columns != "" && columns != "[]" {
			_ = json.Unmarshal([]byte(columns), &f.TableColumns)
		}
		var value any
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&value); err != nil {
			value = raw
		}
		out[f.Key] = &fieldValue{Field: f, Raw: raw, Value: value}
	}
	return out, rows.Err()
}

// insertHistory adds a single field change record.
func insertHistory(ctx context.Context, tx *sql.Tx, assetID, fieldKey, label string,
	oldVal, newVal *string, p *Principal, source, changeType string) error {
	var actorID any
	actor := "system"
	actorType := "system"
	if p != nil {
		actorID = p.UserID
		actor = actorName(p)
		actorType = p.Via
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO history
		(asset_id, field_key, field_label, old_value, new_value, changed_at, actor_id, actor_name, actor_type, source, change_type)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		assetID, fieldKey, label, oldVal, newVal, store.Now(), actorID, actor, actorType, source, changeType)
	return err
}

func jsonPtr(s string) *string { return &s }

// attachmentsDiskPath returns the on-disk path for a stored attachment name.
func (s *Server) attachmentsDiskPath(storedName string) string {
	return filepath.Join(s.Cfg.AttachmentsPath(), storedName)
}

func (s *Server) removeAttachmentFile(storedName string) {
	if storedName == "" {
		return
	}
	_ = os.Remove(s.attachmentsDiskPath(storedName))
}

// fieldLabel returns a human label for core (non custom) asset fields.
func fieldLabel(key string) string {
	switch key {
	case "name":
		return "Name"
	case "description":
		return "Beschreibung"
	case "status":
		return "Status"
	case "asset_type":
		return "Asset-Typ"
	case "tags":
		return "Tags"
	case "external_identifiers":
		return "Externe Identifikatoren"
	case "created":
		return "Erstellung"
	default:
		return key
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
