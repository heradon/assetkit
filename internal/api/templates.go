package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	"assetkit/internal/fields"
	"assetkit/internal/model"
	"assetkit/internal/store"
	"assetkit/internal/tmpl"
)

// ImportReport summarises what a template import did or would do.
type ImportReport struct {
	Template          string     `json:"template"`
	CreatedFields     []string   `json:"created_fields"`
	ReusedFields      []string   `json:"reused_fields"`
	OverwrittenFields []string   `json:"overwritten_fields"`
	SkippedFields     []string   `json:"skipped_fields"`
	CreatedAssetTypes []string   `json:"created_asset_types"`
	ReusedAssetTypes  []string   `json:"reused_asset_types"`
	SkippedAssetTypes []string   `json:"skipped_asset_types"`
	Conflicts         []Conflict `json:"conflicts"`
}

// Conflict describes a template definition that clashes with existing data.
type Conflict struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

func newReport(name string) *ImportReport {
	return &ImportReport{
		Template: name, CreatedFields: []string{}, ReusedFields: []string{},
		OverwrittenFields: []string{}, SkippedFields: []string{},
		CreatedAssetTypes: []string{}, ReusedAssetTypes: []string{},
		SkippedAssetTypes: []string{}, Conflicts: []Conflict{},
	}
}

// applyTemplate creates or updates fields and asset types defined by doc.
// It intentionally never removes fields or assignments unless the caller
// explicitly resolves an asset type conflict with "overwrite".
func applyTemplate(ctx context.Context, tx *sql.Tx, doc *tmpl.Doc, resolutions map[string]string) (*ImportReport, error) {
	report := newReport(doc.Name)
	fieldIDs := map[string]string{}
	availableFields := map[string]bool{}

	// Allowed asset types may reference types contained in this template.
	knownTypes := map[string]bool{}
	trow, err := tx.QueryContext(ctx, `SELECT key FROM asset_types`)
	if err != nil {
		return nil, err
	}
	for trow.Next() {
		var key string
		if err := trow.Scan(&key); err == nil {
			knownTypes[key] = true
		}
	}
	trow.Close()
	for _, t := range doc.AssetTypes {
		knownTypes[t.Key] = true
	}

	for i := range doc.CustomFields {
		def := &doc.CustomFields[i]
		proposed := def.Model()
		for _, key := range stringList(proposed.Validation["allowed_asset_types"]) {
			if !knownTypes[key] {
				report.Conflicts = append(report.Conflicts, Conflict{Kind: "field", Key: def.Key,
					Message: "allowed_asset_types references unknown asset type " + key})
			}
		}
		// Validate without database lookups; references are checked above.
		if probs := fields.ValidateDefinition(ctx, nil, proposed); len(probs) > 0 {
			report.Conflicts = append(report.Conflicts, Conflict{Kind: "field", Key: def.Key,
				Message: probs[0].Message})
			continue
		}
		existing, err := lookupField(ctx, tx, def.Key)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			id, err := insertTemplateField(ctx, tx, proposed)
			if err != nil {
				return nil, err
			}
			fieldIDs[def.Key] = id
			availableFields[def.Key] = true
			report.CreatedFields = append(report.CreatedFields, def.Key)
			continue
		}
		fieldIDs[def.Key] = existing.ID
		if tmpl.CanonicalDefinition(existing) == tmpl.CanonicalDefinition(proposed) {
			report.ReusedFields = append(report.ReusedFields, def.Key)
			availableFields[def.Key] = true
			continue
		}
		resolution := resolutions[def.Key]
		switch resolution {
		case "skip":
			report.SkippedFields = append(report.SkippedFields, def.Key)
			continue
		case "reuse":
			report.ReusedFields = append(report.ReusedFields, def.Key)
			availableFields[def.Key] = true
			continue
		case "overwrite":
			if existing.Type != proposed.Type {
				report.Conflicts = append(report.Conflicts, Conflict{Kind: "field", Key: def.Key,
					Message: "changing the field type requires the manual migration in Custom Fields"})
				continue
			}
			if err := checkValuesAgainstDefinition(ctx, tx, existing.ID, proposed); err != nil {
				report.Conflicts = append(report.Conflicts, Conflict{Kind: "field", Key: def.Key, Message: err.Error()})
				continue
			}
			if err := updateFieldDefinition(ctx, tx, existing.ID, proposed); err != nil {
				return nil, err
			}
			report.OverwrittenFields = append(report.OverwrittenFields, def.Key)
			availableFields[def.Key] = true
			continue
		}
		report.Conflicts = append(report.Conflicts, Conflict{Kind: "field", Key: def.Key,
			Message: "an existing field with this key has a different definition"})
	}

	for _, typeDef := range doc.AssetTypes {
		existingType, err := lookupAssetType(ctx, tx, typeDef.Key)
		if err != nil {
			return nil, err
		}
		assignments := make([]Assignment, 0, len(typeDef.Fields))
		var skipped []string
		for _, assign := range typeDef.Fields {
			if !availableFields[assign.Field] {
				skipped = append(skipped, assign.Field)
				continue
			}
			f, err := lookupField(ctx, tx, assign.Field)
			if err != nil {
				return nil, err
			}
			if f == nil {
				skipped = append(skipped, assign.Field)
				continue
			}
			pos := assign.Position
			if pos == 0 {
				pos = (len(assignments) + 1) * 10
			}
			assignments = append(assignments, Assignment{Field: *f, Required: assign.Required, Position: pos})
		}
		if len(skipped) > 0 {
			report.Conflicts = append(report.Conflicts, Conflict{Kind: "asset_type", Key: typeDef.Key,
				Message: "assigned fields were skipped: " + strings.Join(skipped, ", ")})
		}
		if existingType == nil {
			id, err := insertTemplateAssetType(ctx, tx, typeDef, assignments)
			if err != nil {
				return nil, err
			}
			_ = id
			report.CreatedAssetTypes = append(report.CreatedAssetTypes, typeDef.Key)
			continue
		}
		same, err := assignmentsEqual(ctx, tx, existingType.ID, assignments)
		if err != nil {
			return nil, err
		}
		if same && existingType.Name == typeDef.Name {
			report.ReusedAssetTypes = append(report.ReusedAssetTypes, typeDef.Key)
			continue
		}
		resolution := resolutions["type:"+typeDef.Key]
		switch resolution {
		case "skip":
			report.SkippedAssetTypes = append(report.SkippedAssetTypes, typeDef.Key)
		case "reuse":
			// Additive: keep existing assignments and add missing ones.
			for _, a := range assignments {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO asset_type_fields
					(asset_type_id, field_id, required, position) VALUES (?, ?, ?, ?)`,
					existingType.ID, a.Field.ID, a.Required, a.Position); err != nil {
					return nil, err
				}
			}
			report.ReusedAssetTypes = append(report.ReusedAssetTypes, typeDef.Key)
		case "overwrite":
			if _, err := tx.ExecContext(ctx, `UPDATE asset_types SET name = ?, description = ?, icon = ?, updated_at = ? WHERE id = ?`,
				typeDef.Name, typeDef.Description, typeDef.Icon, store.Now(), existingType.ID); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM asset_type_fields WHERE asset_type_id = ?`, existingType.ID); err != nil {
				return nil, err
			}
			for _, a := range assignments {
				if _, err := tx.ExecContext(ctx, `INSERT INTO asset_type_fields (asset_type_id, field_id, required, position)
					VALUES (?, ?, ?, ?)`, existingType.ID, a.Field.ID, a.Required, a.Position); err != nil {
					return nil, err
				}
			}
			report.ReusedAssetTypes = append(report.ReusedAssetTypes, typeDef.Key)
		default:
			report.Conflicts = append(report.Conflicts, Conflict{Kind: "asset_type", Key: typeDef.Key,
				Message: "an existing asset type with this key has a different definition"})
		}
	}
	return report, nil
}

func lookupField(ctx context.Context, tx *sql.Tx, key string) (*model.CustomField, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+customFieldColumns+` FROM custom_fields WHERE key = ?`, key)
	f, err := scanCustomField(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return f, err
}

func lookupAssetType(ctx context.Context, tx *sql.Tx, key string) (*model.AssetType, error) {
	var t model.AssetType
	err := tx.QueryRowContext(ctx, `SELECT id, key, name, description, icon, position, created_at, updated_at
		FROM asset_types WHERE key = ?`, key).
		Scan(&t.ID, &t.Key, &t.Name, &t.Description, &t.Icon, &t.Position, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func insertTemplateField(ctx context.Context, tx *sql.Tx, f *model.CustomField) (string, error) {
	validation, _ := json.Marshal(f.Validation)
	columns, _ := json.Marshal(f.TableColumns)
	now := store.Now()
	var defaultVal any
	if len(f.DefaultValue) > 0 {
		defaultVal = string(f.DefaultValue)
	}
	id := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `INSERT INTO custom_fields
		(id, key, label, type, description, help_text, default_value, unit, validation, table_columns, history_enabled, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, f.Key, f.Label, f.Type, f.Description, f.HelpText, defaultVal, f.Unit,
		string(validation), string(columns), f.HistoryEnabled, f.Position, now, now); err != nil {
		return "", err
	}
	return id, nil
}

func updateFieldDefinition(ctx context.Context, tx *sql.Tx, id string, f *model.CustomField) error {
	validation, _ := json.Marshal(f.Validation)
	columns, _ := json.Marshal(f.TableColumns)
	var defaultVal any
	if len(f.DefaultValue) > 0 {
		defaultVal = string(f.DefaultValue)
	}
	_, err := tx.ExecContext(ctx, `UPDATE custom_fields SET label = ?, type = ?, description = ?, help_text = ?,
		default_value = ?, unit = ?, validation = ?, table_columns = ?, history_enabled = ?, position = ?, updated_at = ?
		WHERE id = ?`,
		f.Label, f.Type, f.Description, f.HelpText, defaultVal, f.Unit,
		string(validation), string(columns), f.HistoryEnabled, f.Position, store.Now(), id)
	return err
}

// checkValuesAgainstDefinition verifies existing values still satisfy rules.
func checkValuesAgainstDefinition(ctx context.Context, tx *sql.Tx, fieldID string, def *model.CustomField) error {
	rows, err := tx.QueryContext(ctx, `SELECT value FROM asset_values WHERE field_id = ?`, fieldID)
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			continue
		}
		if _, probs := fields.Normalize(ctx, tx, def, value, ""); len(probs) > 0 {
			count++
			if count > 100 {
				break
			}
		}
	}
	if count > 0 {
		return fmt.Errorf("%d existing value(s) violate the new definition", count)
	}
	return rows.Err()
}

func insertTemplateAssetType(ctx context.Context, tx *sql.Tx, def tmpl.TypeDef, assignments []Assignment) (string, error) {
	id := uuid.NewString()
	now := store.Now()
	position := def.Position
	if position == 0 {
		_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 10 FROM asset_types`).Scan(&position)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO asset_types (id, key, name, description, icon, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, def.Key, def.Name, def.Description, def.Icon, position, now, now); err != nil {
		return "", err
	}
	for _, a := range assignments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO asset_type_fields (asset_type_id, field_id, required, position)
			VALUES (?, ?, ?, ?)`, id, a.Field.ID, a.Required, a.Position); err != nil {
			return "", err
		}
	}
	return id, nil
}

func assignmentsEqual(ctx context.Context, tx *sql.Tx, typeID string, desired []Assignment) (bool, error) {
	existing, err := loadAssignments(ctx, tx, typeID)
	if err != nil {
		return false, err
	}
	if len(existing) != len(desired) {
		return false, nil
	}
	want := map[string]bool{}
	for _, a := range desired {
		want[a.Field.ID] = a.Required
	}
	for _, e := range existing {
		req, ok := want[e.Field.ID]
		if !ok || req != e.Required {
			return false, nil
		}
	}
	return true, nil
}

// ---------- handlers ----------

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items := []model.Template{}
	builtins, err := tmpl.Builtins()
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	for _, b := range builtins {
		items = append(items, model.Template{
			ID: b.ID, Name: b.Doc.Name, Description: b.Doc.Description, Author: b.Doc.Author,
			Version: b.Doc.Version, FormatVersion: b.Doc.FormatVersion, Builtin: true,
			FieldCount: len(b.Doc.CustomFields), AssetTypeCount: len(b.Doc.AssetTypes),
		})
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, description, author, version, format_version, content, created_at, updated_at
		FROM templates ORDER BY name COLLATE NOCASE`)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var t model.Template
		var content string
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Author, &t.Version, &t.FormatVersion,
			&content, &t.CreatedAt, &t.UpdatedAt); err != nil {
			s.writeError(w, r, err)
			return
		}
		if doc, err := tmpl.Parse([]byte(content)); err == nil {
			t.FieldCount = len(doc.CustomFields)
			t.AssetTypeCount = len(doc.AssetTypes)
		}
		items = append(items, t)
	}
	writeJSON(w, http.StatusOK, model.Page[model.Template]{
		Items: items, Total: len(items), Page: 1, PerPage: len(items), Pages: 1,
	})
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	id := pathValue(r, "id")
	if strings.HasPrefix(id, "builtin:") {
		builtins, err := tmpl.Builtins()
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		for _, b := range builtins {
			if b.ID == id {
				doc, err := tmpl.Parse(b.Raw)
				if err != nil {
					s.writeError(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"id": b.ID, "builtin": true, "content": doc,
					"name": doc.Name, "description": doc.Description, "author": doc.Author, "version": doc.Version})
				return
			}
		}
		s.writeError(w, r, errNotFound("template"))
		return
	}
	var t model.Template
	var content string
	err := s.DB.QueryRowContext(r.Context(), `SELECT id, name, description, author, version, format_version, content, created_at, updated_at
		FROM templates WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Description, &t.Author, &t.Version, &t.FormatVersion, &content, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, r, errNotFound("template"))
		return
	}
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	doc, err := tmpl.Parse([]byte(content))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": t.ID, "builtin": false, "content": doc,
		"name": t.Name, "description": t.Description, "author": t.Author, "version": t.Version})
}

type templateRequest struct {
	Content     json.RawMessage   `json:"content"`
	Resolutions map[string]string `json:"resolutions"`
	Save        *bool             `json:"save"`
}

func (req *templateRequest) parseDoc() (*tmpl.Doc, error) {
	if len(req.Content) == 0 {
		return nil, fmt.Errorf("content is required")
	}
	return tmpl.Parse(req.Content)
}

func (s *Server) handleValidateTemplate(w http.ResponseWriter, r *http.Request) {
	var req templateRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	doc, err := req.parseDoc()
	if err != nil {
		s.writeError(w, r, errValidation([]Problem{{Key: "content", Message: err.Error()}}))
		return
	}
	var report *ImportReport
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	report, err = applyTemplate(r.Context(), tx, doc, req.Resolutions)
	tx.Rollback()
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":     len(report.Conflicts) == 0,
		"template":  doc.Name,
		"report":    report,
		"conflicts": report.Conflicts,
	})
}

func (s *Server) handleImportTemplate(w http.ResponseWriter, r *http.Request) {
	var req templateRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	doc, err := req.parseDoc()
	if err != nil {
		s.writeError(w, r, errValidation([]Problem{{Key: "content", Message: err.Error()}}))
		return
	}
	save := req.Save == nil || *req.Save
	ctx := r.Context()
	var report *ImportReport
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		report, err = applyTemplate(ctx, tx, doc, req.Resolutions)
		if err != nil {
			return err
		}
		if len(report.Conflicts) > 0 {
			return errTemplateConflicts
		}
		if save {
			existingID := ""
			_ = tx.QueryRowContext(ctx, `SELECT id FROM templates WHERE name = ? AND author = ?`, doc.Name, doc.Author).Scan(&existingID)
			now := store.Now()
			if existingID != "" {
				_, err = tx.ExecContext(ctx, `UPDATE templates SET description = ?, version = ?, format_version = ?, content = ?, updated_at = ? WHERE id = ?`,
					doc.Description, doc.Version, doc.FormatVersion, string(req.Content), now, existingID)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO templates (id, name, description, author, version, format_version, content, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					uuid.NewString(), doc.Name, doc.Description, doc.Author, doc.Version, doc.FormatVersion, string(req.Content), now, now)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errTemplateConflicts) {
			s.writeError(w, r, &apiError{Status: http.StatusConflict, Code: "template_conflicts",
				Message: "template conflicts must be resolved before importing", Details: report})
			return
		}
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "imported", "report": report})
}

var errTemplateConflicts = errors.New("template conflicts")

func (s *Server) handleExportTemplate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AssetTypeIDs []string `json:"asset_type_ids"`
	}
	if r.ContentLength > 0 {
		if err := s.decodeJSON(w, r, &req); err != nil {
			s.writeError(w, r, err)
			return
		}
	}
	ids := req.AssetTypeIDs
	if len(ids) == 0 {
		if raw := qstr(r, "asset_type_ids"); raw != "" {
			ids = strings.Split(raw, ",")
		}
	}
	doc, err := s.exportTemplate(r.Context(), ids)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) exportTemplate(ctx context.Context, typeIDs []string) (*tmpl.Doc, error) {
	query := `SELECT id FROM asset_types`
	args := []any{}
	if len(typeIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(typeIDs)), ",")
		query += ` WHERE id IN (` + placeholders + `) OR key IN (` + placeholders + `)`
		for _, id := range typeIDs {
			args = append(args, strings.TrimSpace(id))
		}
		for _, id := range typeIDs {
			args = append(args, strings.TrimSpace(id))
		}
	}
	query += ` ORDER BY position, name`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) == 0 {
		return nil, errValidation([]Problem{{Key: "asset_type_ids", Message: "select at least one asset type"}})
	}
	doc := &tmpl.Doc{
		FormatVersion: tmpl.FormatVersion,
		Name:          "AssetKit Export",
		Description:   "Exported asset types and custom fields",
		Author:        "AssetKit",
		Version:       "1.0.0",
		CustomFields:  []tmpl.FieldDef{},
		AssetTypes:    []tmpl.TypeDef{},
	}
	seenFields := map[string]bool{}
	for _, typeID := range ids {
		var t model.AssetType
		if err := s.DB.QueryRowContext(ctx, `SELECT id, key, name, description, icon, position, created_at, updated_at
			FROM asset_types WHERE id = ?`, typeID).Scan(&t.ID, &t.Key, &t.Name, &t.Description, &t.Icon, &t.Position, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		assignments, err := loadAssignments(ctx, s.DB, t.ID)
		if err != nil {
			return nil, err
		}
		typeDef := tmpl.TypeDef{Key: t.Key, Name: t.Name, Description: t.Description, Icon: t.Icon,
			Position: t.Position, Fields: []tmpl.FieldAssign{}}
		for _, a := range assignments {
			if !seenFields[a.Field.Key] {
				seenFields[a.Field.Key] = true
				def := tmpl.FieldDef{Key: a.Field.Key, Label: a.Field.Label, Type: a.Field.Type,
					Description: a.Field.Description, HelpText: a.Field.HelpText, Unit: a.Field.Unit,
					Validation: a.Field.Validation, Columns: a.Field.TableColumns,
					Position: a.Field.Position, DefaultValue: a.Field.DefaultValue}
				enabled := a.Field.HistoryEnabled
				def.HistoryEnabled = &enabled
				doc.CustomFields = append(doc.CustomFields, def)
			}
			typeDef.Fields = append(typeDef.Fields, tmpl.FieldAssign{Field: a.Field.Key,
				Required: a.Required, Position: a.Position})
		}
		doc.AssetTypes = append(doc.AssetTypes, typeDef)
	}
	sort.Slice(doc.CustomFields, func(i, j int) bool { return doc.CustomFields[i].Position < doc.CustomFields[j].Position })
	return doc, nil
}

// handleExportTemplateDownload supports the documented GET export shortcut.
func (s *Server) handleExportTemplateDownload(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if raw := qstr(r, "asset_type_ids"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
	}
	doc, err := s.exportTemplate(r.Context(), ids)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="assetkit-template.json"`)
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	id := pathValue(r, "id")
	if strings.HasPrefix(id, "builtin:") {
		s.writeError(w, r, errConflict("builtin templates cannot be deleted", nil))
		return
	}
	res, err := s.DB.ExecContext(r.Context(), `DELETE FROM templates WHERE id = ?`, id)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		s.writeError(w, r, errNotFound("template"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
