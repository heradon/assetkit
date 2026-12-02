package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

func (s *Server) handleAssetHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	page, perPage := parsePage(r)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM history WHERE asset_id = ?`, a.ID).Scan(&total); err != nil {
		s.writeError(w, r, err)
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, asset_id, field_key, field_label, old_value, new_value, changed_at,
			actor_id, actor_name, actor_type, source, change_type
		FROM history WHERE asset_id = ? ORDER BY changed_at DESC, id DESC LIMIT ? OFFSET ?`,
		a.ID, perPage, (page-1)*perPage)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer rows.Close()
	items := []model.HistoryEntry{}
	for rows.Next() {
		var h model.HistoryEntry
		var oldVal, newVal, actorID sql.NullString
		if err := rows.Scan(&h.ID, &h.AssetID, &h.FieldKey, &h.FieldLabel, &oldVal, &newVal,
			&h.ChangedAt, &actorID, &h.ActorName, &h.ActorType, &h.Source, &h.ChangeType); err != nil {
			s.writeError(w, r, err)
			return
		}
		if oldVal.Valid {
			h.OldValue = &oldVal.String
		}
		if newVal.Valid {
			h.NewValue = &newVal.String
		}
		if actorID.Valid {
			h.ActorID = &actorID.String
		}
		items = append(items, h)
	}
	if err := rows.Err(); err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[model.HistoryEntry]{
		Items: items, Total: total, Page: page, PerPage: perPage, Pages: pagesOf(total, perPage),
	})
}

type referenceInfo struct {
	AssetID    string `json:"asset_id"`
	AssetName  string `json:"asset_name"`
	AssetType  string `json:"asset_type"`
	FieldKey   string `json:"field"`
	FieldLabel string `json:"label"`
	FieldType  string `json:"field_type"`
}

func (s *Server) references(ctx context.Context, assetID string) ([]referenceInfo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT v.value, f.key, f.label, f.type
		FROM asset_values v JOIN custom_fields f ON f.id = v.field_id
		WHERE v.asset_id = ? AND f.type IN ('asset_ref','asset_refs')`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refIDs []struct {
		id, key, label, typ string
	}
	for rows.Next() {
		var value, key, label, typ string
		if err := rows.Scan(&value, &key, &label, &typ); err != nil {
			return nil, err
		}
		var ids []string
		var single string
		if typ == model.TypeAssetRef {
			if err := json.Unmarshal([]byte(value), &single); err == nil && single != "" {
				ids = append(ids, single)
			}
		} else {
			_ = json.Unmarshal([]byte(value), &ids)
		}
		for _, id := range ids {
			refIDs = append(refIDs, struct{ id, key, label, typ string }{id, key, label, typ})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []referenceInfo{}
	for _, ref := range refIDs {
		var name, typeName string
		err := s.DB.QueryRowContext(ctx, `SELECT a.name, t.name FROM assets a JOIN asset_types t ON t.id = a.asset_type_id WHERE a.id = ?`, ref.id).
			Scan(&name, &typeName)
		if err != nil {
			continue
		}
		out = append(out, referenceInfo{AssetID: ref.id, AssetName: name, AssetType: typeName,
			FieldKey: ref.key, FieldLabel: ref.label, FieldType: ref.typ})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].FieldKey == out[j].FieldKey {
			return out[i].AssetName < out[j].AssetName
		}
		return out[i].FieldKey < out[j].FieldKey
	})
	return out, nil
}

func (s *Server) backlinks(ctx context.Context, assetID string) ([]referenceInfo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.name, t.name, f.key, f.label, f.type
		FROM asset_values v
		JOIN custom_fields f ON f.id = v.field_id AND f.type IN ('asset_ref','asset_refs')
		JOIN assets a ON a.id = v.asset_id
		JOIN asset_types t ON t.id = a.asset_type_id
		WHERE v.asset_id <> ? AND EXISTS (SELECT 1 FROM json_each(v.value) WHERE json_each.value = ?)
		ORDER BY a.name`, assetID, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []referenceInfo{}
	for rows.Next() {
		var r referenceInfo
		if err := rows.Scan(&r.AssetID, &r.AssetName, &r.AssetType, &r.FieldKey, &r.FieldLabel, &r.FieldType); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Server) handleAssetReferences(w http.ResponseWriter, r *http.Request) {
	a, err := loadAssetState(r.Context(), s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	refs, err := s.references(r.Context(), a.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_id": a.ID, "references": refs})
}

func (s *Server) handleAssetBacklinks(w http.ResponseWriter, r *http.Request) {
	a, err := loadAssetState(r.Context(), s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	refs, err := s.backlinks(r.Context(), a.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_id": a.ID, "backlinks": refs})
}

func (s *Server) handleListIdentifiers(w http.ResponseWriter, r *http.Request) {
	a, err := loadAssetState(r.Context(), s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	ids, err := loadAssetIdentifiers(r.Context(), s.DB, a.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_id": a.ID, "items": ids})
}

type identifierRequest struct {
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
}

func (s *Server) handleAddIdentifier(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var req identifierRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	req.Source = strings.TrimSpace(req.Source)
	req.ExternalID = strings.TrimSpace(req.ExternalID)
	if req.Source == "" || req.ExternalID == "" {
		s.writeError(w, r, errValidation([]Problem{{Key: "external_id", Message: "source and external_id are required"}}))
		return
	}
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.insertIdentifier(ctx, tx, a.ID, req.Source, req.ExternalID); err != nil {
			return err
		}
		return insertHistory(ctx, tx, a.ID, "external_identifiers", fieldLabel("external_identifiers"),
			nil, jsonPtr(mustJSON(model.ExternalIdentifier{Source: req.Source, ExternalID: req.ExternalID})), p2, "", "update")
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("this external identifier is already assigned to an asset", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	s.handleListIdentifiers(w, r)
}

func (s *Server) handleDeleteIdentifier(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	extID := pathValue(r, "extID")
	var storedID string
	if err := s.DB.QueryRowContext(ctx, `SELECT id FROM external_identifiers WHERE asset_id = ? AND id = ?`, a.ID, extID).Scan(&storedID); err != nil {
		s.writeError(w, r, errNotFound("external identifier"))
		return
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM external_identifiers WHERE id = ?`, storedID); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type mergeRequest struct {
	SourceAssetID string            `json:"source_asset_id"`
	Resolutions   map[string]string `json:"resolutions"`
}

func (s *Server) handleMergeAssets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	target, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var req mergeRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if strings.TrimSpace(req.SourceAssetID) == "" {
		s.writeError(w, r, errValidation([]Problem{{Key: "source_asset_id", Message: "is required"}}))
		return
	}
	source, err := loadAssetState(ctx, s.DB, req.SourceAssetID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if source.ID == target.ID {
		s.writeError(w, r, errValidation([]Problem{{Key: "source_asset_id", Message: "must differ from the target asset"}}))
		return
	}
	// Detect field conflicts.
	type conflict struct {
		Field       string `json:"field"`
		Label       string `json:"label"`
		TargetValue any    `json:"target_value"`
		SourceValue any    `json:"source_value"`
	}
	var conflicts []conflict
	var unresolved []conflict
	type moveValue struct {
		fieldID string
		key     string
		value   any
	}
	var moves []moveValue
	rows, err := s.DB.QueryContext(ctx, `SELECT v.field_id, f.key, f.label, v.value FROM asset_values v
		JOIN custom_fields f ON f.id = v.field_id WHERE v.asset_id = ?`, source.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	for rows.Next() {
		var fieldID, key, label, raw string
		if err := rows.Scan(&fieldID, &key, &label, &raw); err != nil {
			rows.Close()
			s.writeError(w, r, err)
			return
		}
		var srcVal any
		_ = json.Unmarshal([]byte(raw), &srcVal)
		if srcVal == nil {
			continue
		}
		if existing, ok := target.Values[key]; ok && existing != nil {
			existingJSON, _ := json.Marshal(existing)
			srcJSON, _ := json.Marshal(srcVal)
			if string(existingJSON) != string(srcJSON) {
				c := conflict{Field: key, Label: label, TargetValue: existing, SourceValue: srcVal}
				conflicts = append(conflicts, c)
				resolution := req.Resolutions[key]
				switch resolution {
				case "source", "target":
					// resolved
				default:
					unresolved = append(unresolved, c)
				}
				if resolution == "source" {
					moves = append(moves, moveValue{fieldID: fieldID, key: key, value: srcVal})
				}
			}
			continue
		}
		moves = append(moves, moveValue{fieldID: fieldID, key: key, value: srcVal})
	}
	rows.Close()
	if len(unresolved) > 0 {
		s.writeError(w, r, &apiError{Status: http.StatusConflict, Code: "merge_conflicts",
			Message: "conflicting field values must be resolved", Details: map[string]any{"conflicts": unresolved}})
		return
	}
	p2 := principalFrom(ctx)
	var movedAttachments []string
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		// Identifiers.
		if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE external_identifiers SET asset_id = ? WHERE asset_id = ?`, target.ID, source.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM external_identifiers WHERE asset_id = ?`, source.ID); err != nil {
			return err
		}
		// Tags.
		if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE asset_tags SET asset_id = ? WHERE asset_id = ?`, target.ID, source.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM asset_tags WHERE asset_id = ?`, source.ID); err != nil {
			return err
		}
		// Values.
		for _, mv := range moves {
			canonical, err := json.Marshal(mv.value)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO asset_values (asset_id, field_id, value, updated_at)
				VALUES (?, ?, ?, ?) ON CONFLICT (asset_id, field_id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
				target.ID, mv.fieldID, string(canonical), store.Now()); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM asset_values WHERE asset_id = ?`, source.ID); err != nil {
			return err
		}
		// Attachments.
		arows, err := tx.QueryContext(ctx, `SELECT stored_name FROM attachments WHERE asset_id = ?`, source.ID)
		if err != nil {
			return err
		}
		for arows.Next() {
			var name string
			if err := arows.Scan(&name); err == nil {
				movedAttachments = append(movedAttachments, name)
			}
		}
		arows.Close()
		if _, err := tx.ExecContext(ctx, `UPDATE attachments SET asset_id = ? WHERE asset_id = ?`, target.ID, source.ID); err != nil {
			return err
		}
		// Incoming references to the merged asset now point to the target.
		if err := retargetReferences(ctx, tx, source.ID, target.ID); err != nil {
			return err
		}
		// History: move it to the target and add a merge marker.
		if _, err := tx.ExecContext(ctx, `UPDATE history SET asset_id = ? WHERE asset_id = ?`, target.ID, source.ID); err != nil {
			return err
		}
		if err := insertHistory(ctx, tx, target.ID, "merge", "Zusammenfuehrung",
			jsonPtr(mustJSON(source.Name)), jsonPtr(mustJSON(target.Name)), p2, "", "merge"); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM assets WHERE id = ?`, source.ID)
		return err
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "merged",
		"target_id":   target.ID,
		"source_id":   source.ID,
		"conflicts":   conflicts,
		"attachments": len(movedAttachments),
	})
}

// retargetReferences updates asset reference values that point to oldID.
func retargetReferences(ctx context.Context, tx *sql.Tx, oldID, newID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT v.asset_id, f.id, f.type, v.value FROM asset_values v
		JOIN custom_fields f ON f.id = v.field_id
		WHERE f.type IN ('asset_ref','asset_refs')
		  AND EXISTS (SELECT 1 FROM json_each(v.value) WHERE json_each.value = ?)`, oldID)
	if err != nil {
		return err
	}
	type row struct {
		assetID, fieldID, typ, value string
	}
	var updates []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.assetID, &r.fieldID, &r.typ, &r.value); err != nil {
			rows.Close()
			return err
		}
		updates = append(updates, r)
	}
	rows.Close()
	for _, u := range updates {
		if u.typ == model.TypeAssetRef {
			if _, err := tx.ExecContext(ctx, `UPDATE asset_values SET value = ?, updated_at = ? WHERE asset_id = ? AND field_id = ?`,
				mustJSON(newID), store.Now(), u.assetID, u.fieldID); err != nil {
				return err
			}
			continue
		}
		var ids []string
		if err := json.Unmarshal([]byte(u.value), &ids); err != nil {
			continue
		}
		out := make([]string, 0, len(ids))
		seen := map[string]bool{}
		for _, id := range ids {
			if id == oldID {
				id = newID
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE asset_values SET value = ?, updated_at = ? WHERE asset_id = ? AND field_id = ?`,
			mustJSON(out), store.Now(), u.assetID, u.fieldID); err != nil {
			return err
		}
	}
	return nil
}
