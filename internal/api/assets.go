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
)

// assetState is the fully loaded state of an asset used for diffing.
type assetState struct {
	ID              string
	Name            string
	Description     string
	Status          string
	TypeID          string
	TypeKey         string
	TypeName        string
	Tags            []string
	Identifiers     []model.ExternalIdentifier
	Values          map[string]any
	CreatedAt       string
	UpdatedAt       string
	LastInventory   *string
	InventorySrc    *string
	AttachmentCount int
}

func loadAssetState(ctx context.Context, q querier, idOrKey string) (*assetState, error) {
	var a assetState
	err := q.QueryRowContext(ctx, `SELECT a.id, a.name, a.description, a.status, t.id, t.key, t.name,
			a.created_at, a.updated_at, a.last_inventory_at, a.inventory_source
		FROM assets a JOIN asset_types t ON t.id = a.asset_type_id
		WHERE a.id = ? OR a.name = ?`, idOrKey, idOrKey).
		Scan(&a.ID, &a.Name, &a.Description, &a.Status, &a.TypeID, &a.TypeKey, &a.TypeName,
			&a.CreatedAt, &a.UpdatedAt, &a.LastInventory, &a.InventorySrc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound("asset")
	}
	if err != nil {
		return nil, err
	}
	tags, err := loadAssetTags(ctx, q, a.ID)
	if err != nil {
		return nil, err
	}
	a.Tags = tags
	ids, err := loadAssetIdentifiers(ctx, q, a.ID)
	if err != nil {
		return nil, err
	}
	a.Identifiers = ids
	values, err := loadAssetValues(ctx, q, a.ID)
	if err != nil {
		return nil, err
	}
	a.Values = map[string]any{}
	for key, v := range values {
		a.Values[key] = v.Value
	}
	_ = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM attachments WHERE asset_id = ?`, a.ID).Scan(&a.AttachmentCount)
	return &a, nil
}

// parsedAsset is the decoded request payload of an asset create/update call.
type parsedAsset struct {
	Name        *string
	AssetType   *string
	Description *string
	Status      *string
	Tags        *[]string
	Identifiers *[]model.ExternalIdentifier
	Fields      map[string]json.RawMessage
	Source      string
	ExternalID  string
}

var allowedAssetKeys = map[string]bool{
	"id": true, "name": true, "asset_type": true, "asset_type_id": true,
	"description": true, "status": true, "tags": true, "fields": true,
	"external_identifiers": true, "source": true, "external_id": true,
	"last_inventory_at": true, "inventory_source": true,
}

func parseAssetPayload(raw map[string]json.RawMessage) (*parsedAsset, []Problem) {
	p := &parsedAsset{Fields: map[string]json.RawMessage{}}
	var problems []Problem
	for key := range raw {
		if !allowedAssetKeys[key] {
			problems = append(problems, Problem{Key: key, Message: "unknown property"})
		}
	}
	if v, ok := raw["name"]; ok && !isNull(v) {
		var name string
		if err := json.Unmarshal(v, &name); err != nil {
			problems = append(problems, Problem{Key: "name", Message: "must be a string"})
		} else {
			name = strings.TrimSpace(name)
			p.Name = &name
		}
	}
	if v, ok := raw["asset_type"]; ok && !isNull(v) {
		var key string
		if err := json.Unmarshal(v, &key); err != nil {
			problems = append(problems, Problem{Key: "asset_type", Message: "must be a string"})
		} else {
			key = strings.TrimSpace(key)
			p.AssetType = &key
		}
	} else if v, ok := raw["asset_type_id"]; ok && !isNull(v) {
		var key string
		if err := json.Unmarshal(v, &key); err != nil {
			problems = append(problems, Problem{Key: "asset_type_id", Message: "must be a string"})
		} else {
			key = strings.TrimSpace(key)
			p.AssetType = &key
		}
	}
	if v, ok := raw["description"]; ok && !isNull(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			problems = append(problems, Problem{Key: "description", Message: "must be a string"})
		} else {
			p.Description = &s
		}
	}
	if v, ok := raw["status"]; ok && !isNull(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			problems = append(problems, Problem{Key: "status", Message: "must be a string"})
		} else {
			s = strings.TrimSpace(s)
			p.Status = &s
		}
	}
	if v, ok := raw["tags"]; ok && !isNull(v) {
		var tags []string
		if err := json.Unmarshal(v, &tags); err != nil {
			problems = append(problems, Problem{Key: "tags", Message: "must be a list of strings"})
		} else {
			p.Tags = &tags
		}
	}
	if v, ok := raw["external_identifiers"]; ok && !isNull(v) {
		var ids []model.ExternalIdentifier
		if err := json.Unmarshal(v, &ids); err != nil {
			problems = append(problems, Problem{Key: "external_identifiers", Message: "must be a list of {source, external_id} objects"})
		} else {
			p.Identifiers = &ids
		}
	}
	if v, ok := raw["fields"]; ok && !isNull(v) {
		var fieldMap map[string]json.RawMessage
		if err := json.Unmarshal(v, &fieldMap); err != nil {
			problems = append(problems, Problem{Key: "fields", Message: "must be an object keyed by custom field key"})
		} else {
			p.Fields = fieldMap
		}
	} else if _, ok := raw["fields"]; ok {
		p.Fields = map[string]json.RawMessage{}
	}
	if v, ok := raw["source"]; ok && !isNull(v) {
		if err := json.Unmarshal(v, &p.Source); err != nil {
			problems = append(problems, Problem{Key: "source", Message: "must be a string"})
		}
		p.Source = strings.TrimSpace(p.Source)
	}
	if v, ok := raw["external_id"]; ok && !isNull(v) {
		if err := json.Unmarshal(v, &p.ExternalID); err != nil {
			problems = append(problems, Problem{Key: "external_id", Message: "must be a string"})
		}
		p.ExternalID = strings.TrimSpace(p.ExternalID)
	}
	return p, problems
}

// prepareFields normalises provided field values and enforces required fields.
func (s *Server) prepareFields(ctx context.Context, q querier, assignments []Assignment,
	rawFields map[string]json.RawMessage, current map[string]any, assetID string) (map[string]any, []Problem) {

	byKey := map[string]Assignment{}
	for _, a := range assignments {
		byKey[a.Field.Key] = a
	}
	out := map[string]any{}
	var problems []Problem
	for key, raw := range rawFields {
		a, ok := byKey[key]
		if !ok {
			problems = append(problems, Problem{Key: key, Message: "unknown custom field for this asset type"})
			continue
		}
		if isNull(raw) {
			out[key] = nil
			continue
		}
		value, err := decodeValue(raw)
		if err != nil {
			problems = append(problems, Problem{Key: key, Message: "invalid JSON value"})
			continue
		}
		norm, probs := fields.Normalize(ctx, q, &a.Field, value, assetID)
		for _, p := range probs {
			problems = append(problems, Problem{Key: key, Message: p.Message})
		}
		if len(probs) == 0 {
			out[key] = norm
		}
	}
	// Required fields must be present and non-empty after applying the payload.
	for _, a := range assignments {
		if !a.Required {
			continue
		}
		if v, provided := out[a.Field.Key]; provided {
			if v == nil {
				problems = append(problems, Problem{Key: a.Field.Key, Message: "is required and cannot be cleared"})
			} else if fields.IsEmpty(v) {
				problems = append(problems, Problem{Key: a.Field.Key, Message: "is required"})
			}
			continue
		}
		if existing, ok := current[a.Field.Key]; ok && !fields.IsEmpty(existing) {
			continue
		}
		problems = append(problems, Problem{Key: a.Field.Key, Message: "is required"})
	}
	return out, problems
}

func (s *Server) validateTags(tags []string) ([]string, []Problem) {
	var problems []Problem
	out := []string{}
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len(tag) > 64 {
			problems = append(problems, Problem{Key: "tags", Message: "tag \"" + tag + "\" exceeds 64 characters"})
			continue
		}
		lower := strings.ToLower(tag)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, tag)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, problems
}

func validateIdentifiers(ids []model.ExternalIdentifier) ([]model.ExternalIdentifier, []Problem) {
	var problems []Problem
	out := []model.ExternalIdentifier{}
	seen := map[string]bool{}
	for _, id := range ids {
		id.Source = strings.TrimSpace(id.Source)
		id.ExternalID = strings.TrimSpace(id.ExternalID)
		if id.Source == "" || id.ExternalID == "" {
			problems = append(problems, Problem{Key: "external_identifiers", Message: "source and external_id must not be empty"})
			continue
		}
		if len(id.Source) > 120 || len(id.ExternalID) > 255 {
			problems = append(problems, Problem{Key: "external_identifiers", Message: "source or external_id is too long"})
			continue
		}
		key := id.Source + "\x00" + id.ExternalID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, id)
	}
	return out, problems
}

// ---------- create ----------

func (s *Server) handleCreateAsset(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw, err := s.decodeMap(w, r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	p, problems := parseAssetPayload(raw)
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	if p.Name == nil || *p.Name == "" {
		s.writeError(w, r, errValidation([]Problem{{Key: "name", Message: "is required"}}))
		return
	}
	if p.AssetType == nil || *p.AssetType == "" {
		s.writeError(w, r, errValidation([]Problem{{Key: "asset_type", Message: "is required"}}))
		return
	}
	at, err := s.assetTypeByIDOrKey(ctx, s.DB, *p.AssetType)
	if err != nil {
		s.writeError(w, r, errValidation([]Problem{{Key: "asset_type", Message: "unknown asset type"}}))
		return
	}
	assignments, err := loadAssignments(ctx, s.DB, at.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var allProblems []Problem
	values, fieldProblems := s.prepareFields(ctx, s.DB, assignments, p.Fields, map[string]any{}, "")
	allProblems = append(allProblems, fieldProblems...)
	tags := []string{}
	if p.Tags != nil {
		var tp []Problem
		tags, tp = s.validateTags(*p.Tags)
		allProblems = append(allProblems, tp...)
	}
	identifiers := []model.ExternalIdentifier{}
	if p.Identifiers != nil {
		var ip []Problem
		identifiers, ip = validateIdentifiers(*p.Identifiers)
		allProblems = append(allProblems, ip...)
	}
	if p.Source != "" || p.ExternalID != "" {
		if p.Source == "" || p.ExternalID == "" {
			allProblems = append(allProblems, Problem{Key: "external_id", Message: "source and external_id must be provided together"})
		} else {
			identifiers = append(identifiers, model.ExternalIdentifier{Source: p.Source, ExternalID: p.ExternalID})
			identifiers, _ = validateIdentifiers(identifiers)
		}
	}
	status := "in_use"
	if p.Status != nil {
		status = *p.Status
	}
	if err := s.validateStatus(ctx, status); err != nil {
		allProblems = append(allProblems, Problem{Key: "status", Message: err.Error()})
	}
	if len(*p.Name) > 300 {
		allProblems = append(allProblems, Problem{Key: "name", Message: "must be at most 300 characters"})
	}
	if len(allProblems) > 0 {
		s.writeError(w, r, errValidation(allProblems))
		return
	}
	// Apply field defaults for fields that were not provided.
	for _, a := range assignments {
		if _, provided := values[a.Field.Key]; provided {
			continue
		}
		if len(a.Field.DefaultValue) > 0 && string(a.Field.DefaultValue) != "null" {
			var rawDefault any
			if err := json.Unmarshal(a.Field.DefaultValue, &rawDefault); err == nil {
				canonical, probs := fields.Normalize(ctx, s.DB, &a.Field, rawDefault, "")
				if len(probs) == 0 {
					values[a.Field.Key] = canonical
				}
			}
		}
	}
	description := ""
	if p.Description != nil {
		description = *p.Description
	}
	assetID := uuid.NewString()
	now := store.Now()
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO assets (id, name, asset_type_id, description, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, assetID, *p.Name, at.ID, description, status, now, now); err != nil {
			return err
		}
		for _, a := range assignments {
			v, ok := values[a.Field.Key]
			if !ok || v == nil {
				continue
			}
			canonical, err := fields.MarshalCanonical(v)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO asset_values (asset_id, field_id, value, updated_at) VALUES (?, ?, ?, ?)`,
				assetID, a.Field.ID, canonical, now); err != nil {
				return err
			}
			if a.Field.HistoryEnabled {
				if err := insertHistory(ctx, tx, assetID, a.Field.Key, a.Field.Label, nil, jsonPtr(canonical), p2, "", "create"); err != nil {
					return err
				}
			}
		}
		if err := s.replaceTags(ctx, tx, assetID, tags); err != nil {
			return err
		}
		if len(tags) > 0 {
			if err := insertHistory(ctx, tx, assetID, "tags", fieldLabel("tags"), nil, jsonPtr(mustJSON(tags)), p2, "", "create"); err != nil {
				return err
			}
		}
		for _, id := range identifiers {
			if err := s.insertIdentifier(ctx, tx, assetID, id.Source, id.ExternalID); err != nil {
				return err
			}
		}
		return insertHistory(ctx, tx, assetID, "created", fieldLabel("created"), nil, jsonPtr(mustJSON(*p.Name)),
			p2, p.Source, "create")
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.writeError(w, r, errConflict("an external identifier is already assigned to another asset", nil))
			return
		}
		s.writeError(w, r, err)
		return
	}
	s.writeAsset(w, r, assetID, http.StatusCreated)
}

func (s *Server) replaceTags(ctx context.Context, tx *sql.Tx, assetID string, tags []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM asset_tags WHERE asset_id = ?`, assetID); err != nil {
		return err
	}
	for _, name := range tags {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		var tagID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name = ? COLLATE NOCASE`, name).Scan(&tagID)
		if errors.Is(err, sql.ErrNoRows) {
			tagID = uuid.NewString()
			if _, err := tx.ExecContext(ctx, `INSERT INTO tags (id, name, created_at) VALUES (?, ?, ?)`, tagID, name, store.Now()); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO asset_tags (asset_id, tag_id) VALUES (?, ?)`, assetID, tagID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) insertIdentifier(ctx context.Context, tx *sql.Tx, assetID, source, externalID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO external_identifiers (id, asset_id, source, external_id, created_at)
		VALUES (?, ?, ?, ?, ?)`, uuid.NewString(), assetID, source, externalID, store.Now())
	return err
}

// ---------- read ----------

func (s *Server) writeAsset(w http.ResponseWriter, r *http.Request, id string, status int) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, id)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, status, map[string]any{
		"id":                   a.ID,
		"name":                 a.Name,
		"asset_type":           a.TypeKey,
		"asset_type_id":        a.TypeID,
		"asset_type_name":      a.TypeName,
		"description":          a.Description,
		"status":               a.Status,
		"tags":                 a.Tags,
		"fields":               a.Values,
		"external_identifiers": a.Identifiers,
		"created_at":           a.CreatedAt,
		"updated_at":           a.UpdatedAt,
		"last_inventory_at":    a.LastInventory,
		"inventory_source":     a.InventorySrc,
		"attachment_count":     a.AttachmentCount,
	})
}

func (s *Server) handleGetAsset(w http.ResponseWriter, r *http.Request) {
	s.writeAsset(w, r, pathValue(r, "id"), http.StatusOK)
}

// ---------- update ----------

func (s *Server) handleUpdateAsset(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	raw, err := s.decodeMap(w, r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	p, problems := parseAssetPayload(raw)
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	res, err := s.applyAssetUpdate(ctx, a, p, false, "")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeAsset(w, r, res.assetID, http.StatusOK)
}

type updateResult struct {
	assetID string
	changed bool
}

// applyAssetUpdate applies a partial update inside a transaction.
func (s *Server) applyAssetUpdate(ctx context.Context, a *assetState, p *parsedAsset,
	upsert bool, source string) (*updateResult, error) {

	targetTypeID := a.TypeID
	targetTypeKey := a.TypeKey
	if p.AssetType != nil && *p.AssetType != "" && *p.AssetType != a.TypeKey && *p.AssetType != a.TypeID {
		at, err := s.assetTypeByIDOrKey(ctx, s.DB, *p.AssetType)
		if err != nil {
			return nil, errValidation([]Problem{{Key: "asset_type", Message: "unknown asset type"}})
		}
		targetTypeID = at.ID
		targetTypeKey = at.Key
	}
	assignments, err := loadAssignments(ctx, s.DB, targetTypeID)
	if err != nil {
		return nil, err
	}
	if targetTypeID != a.TypeID {
		// Changing the type must not silently drop populated values.
		allowed := map[string]bool{}
		for _, as := range assignments {
			allowed[as.Field.Key] = true
		}
		for key, val := range a.Values {
			if val == nil || fields.IsEmpty(val) {
				continue
			}
			if !allowed[key] {
				return nil, errValidation([]Problem{{Key: key,
					Message: "asset type change would discard this value; clear it first"}})
			}
		}
	}
	var allProblems []Problem
	values, fieldProblems := s.prepareFields(ctx, s.DB, assignments, p.Fields, a.Values, a.ID)
	allProblems = append(allProblems, fieldProblems...)

	name := a.Name
	if p.Name != nil {
		name = strings.TrimSpace(*p.Name)
		if name == "" {
			allProblems = append(allProblems, Problem{Key: "name", Message: "must not be empty"})
		}
		if len(name) > 300 {
			allProblems = append(allProblems, Problem{Key: "name", Message: "must be at most 300 characters"})
		}
	}
	description := a.Description
	if p.Description != nil {
		description = *p.Description
	}
	status := a.Status
	if p.Status != nil {
		status = *p.Status
	}
	if err := s.validateStatus(ctx, status); err != nil {
		allProblems = append(allProblems, Problem{Key: "status", Message: err.Error()})
	}
	var tags []string
	tagsChanged := false
	if p.Tags != nil {
		var tp []Problem
		tags, tp = s.validateTags(*p.Tags)
		allProblems = append(allProblems, tp...)
		tagsChanged = true
	}
	var identifiers []model.ExternalIdentifier
	identifiersChanged := false
	if p.Identifiers != nil {
		var ip []Problem
		identifiers, ip = validateIdentifiers(*p.Identifiers)
		allProblems = append(allProblems, ip...)
		identifiersChanged = true
	}
	if len(allProblems) > 0 {
		return nil, errValidation(allProblems)
	}

	// Compute change set.
	type fieldChange struct {
		key, label string
		oldValue   any
		newValue   any
		clear      bool
	}
	var changes []fieldChange
	for _, as := range assignments {
		newVal, provided := values[as.Field.Key]
		if !provided {
			continue
		}
		oldVal := a.Values[as.Field.Key]
		if newVal == nil {
			if oldVal == nil {
				continue
			}
			changes = append(changes, fieldChange{key: as.Field.Key, label: as.Field.Label, oldValue: oldVal, clear: true})
			continue
		}
		oldJSON, _ := json.Marshal(oldVal)
		newJSON, _ := json.Marshal(newVal)
		if string(oldJSON) == string(newJSON) {
			continue
		}
		changes = append(changes, fieldChange{key: as.Field.Key, label: as.Field.Label, oldValue: oldVal, newValue: newVal})
	}
	baseChanged := name != a.Name || description != a.Description || status != a.Status || targetTypeID != a.TypeID
	tagsEqual := equalStringSets(tags, a.Tags)
	identifiersEqual := equalIdentifiers(identifiers, a.Identifiers)

	now := store.Now()
	result := &updateResult{assetID: a.ID}
	if !baseChanged && len(changes) == 0 && (!tagsChanged || tagsEqual) && (!identifiersChanged || identifiersEqual) {
		// Nothing changed: an upsert still refreshes the inventory timestamp.
		if upsert {
			if err := s.markInventoried(ctx, a.ID, source); err != nil {
				return nil, err
			}
		}
		return result, nil
	}
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if baseChanged {
			if _, err := tx.ExecContext(ctx, `UPDATE assets SET name = ?, description = ?, status = ?, asset_type_id = ?, updated_at = ? WHERE id = ?`,
				name, description, status, targetTypeID, now, a.ID); err != nil {
				return err
			}
		}
		for _, c := range changes {
			if c.clear {
				if _, err := tx.ExecContext(ctx, `DELETE FROM asset_values WHERE asset_id = ? AND field_id = (
					SELECT id FROM custom_fields WHERE key = ?)`, a.ID, c.key); err != nil {
					return err
				}
				if a.TypeID != targetTypeID {
					continue
				}
			} else {
				canonical, err := fields.MarshalCanonical(c.newValue)
				if err != nil {
					return err
				}
				var fieldID string
				var historyEnabled bool
				if err := tx.QueryRowContext(ctx, `SELECT id, history_enabled FROM custom_fields WHERE key = ?`, c.key).Scan(&fieldID, &historyEnabled); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO asset_values (asset_id, field_id, value, updated_at)
					VALUES (?, ?, ?, ?) ON CONFLICT (asset_id, field_id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
					a.ID, fieldID, canonical, now); err != nil {
					return err
				}
				if historyEnabled {
					oldJSON, _ := json.Marshal(c.oldValue)
					if err := insertHistory(ctx, tx, a.ID, c.key, c.label, ptrOrNil(string(oldJSON)), jsonPtr(canonical), p2, source, "update"); err != nil {
						return err
					}
				}
			}
		}
		if baseChanged {
			if name != a.Name {
				if err := insertHistory(ctx, tx, a.ID, "name", fieldLabel("name"), jsonPtr(a.Name), jsonPtr(name), p2, source, "update"); err != nil {
					return err
				}
			}
			if description != a.Description {
				if err := insertHistory(ctx, tx, a.ID, "description", fieldLabel("description"), jsonPtr(a.Description), jsonPtr(description), p2, source, "update"); err != nil {
					return err
				}
			}
			if status != a.Status {
				if err := insertHistory(ctx, tx, a.ID, "status", fieldLabel("status"), jsonPtr(a.Status), jsonPtr(status), p2, source, "update"); err != nil {
					return err
				}
			}
			if targetTypeID != a.TypeID {
				if err := insertHistory(ctx, tx, a.ID, "asset_type", fieldLabel("asset_type"), jsonPtr(a.TypeKey), jsonPtr(targetTypeKey), p2, source, "update"); err != nil {
					return err
				}
			}
		}
		if tagsChanged && !tagsEqual {
			if err := s.replaceTags(ctx, tx, a.ID, tags); err != nil {
				return err
			}
			oldJSON := mustJSON(a.Tags)
			if err := insertHistory(ctx, tx, a.ID, "tags", fieldLabel("tags"), jsonPtr(oldJSON), jsonPtr(mustJSON(tags)), p2, source, "update"); err != nil {
				return err
			}
		}
		if identifiersChanged && !identifiersEqual {
			if _, err := tx.ExecContext(ctx, `DELETE FROM external_identifiers WHERE asset_id = ?`, a.ID); err != nil {
				return err
			}
			for _, id := range identifiers {
				if err := s.insertIdentifier(ctx, tx, a.ID, id.Source, id.ExternalID); err != nil {
					return err
				}
			}
			if err := insertHistory(ctx, tx, a.ID, "external_identifiers", fieldLabel("external_identifiers"),
				jsonPtr(mustJSON(a.Identifiers)), jsonPtr(mustJSON(identifiers)), p2, source, "update"); err != nil {
				return err
			}
		}
		if upsert {
			if _, err := tx.ExecContext(ctx, `UPDATE assets SET last_inventory_at = ?, inventory_source = ? WHERE id = ?`,
				now, source, a.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			return nil, err
		}
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, errConflict("an external identifier is already assigned to another asset", nil)
		}
		return nil, err
	}
	result.changed = true
	return result, nil
}

func ptrOrNil(s string) *string {
	if s == "" || s == "null" {
		return nil
	}
	return &s
}

func (s *Server) markInventoried(ctx context.Context, assetID, source string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE assets SET last_inventory_at = ?, inventory_source = ? WHERE id = ?`,
		store.Now(), source, assetID)
	return err
}

func equalStringSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as := append([]string{}, a...)
	bs := append([]string{}, b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if !strings.EqualFold(as[i], bs[i]) {
			return false
		}
	}
	return true
}

func equalIdentifiers(a, b []model.ExternalIdentifier) bool {
	key := func(list []model.ExternalIdentifier) string {
		parts := make([]string, 0, len(list))
		for _, id := range list {
			parts = append(parts, id.Source+"\x00"+id.ExternalID)
		}
		sort.Strings(parts)
		return strings.Join(parts, "\x01")
	}
	return key(a) == key(b)
}

// ---------- delete ----------

func (s *Server) handleDeleteAsset(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := loadAssetState(ctx, s.DB, pathValue(r, "id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	backlinks, err := s.backlinks(ctx, a.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	detach := qbool(r, "detach_refs")
	if len(backlinks) > 0 && !detach {
		s.writeError(w, r, errConflict(
			fmt.Sprintf("%d asset reference(s) point to this asset", len(backlinks)),
			map[string]any{"references": backlinks},
		))
		return
	}
	attachments, err := s.attachmentFiles(ctx, a.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if detach && len(backlinks) > 0 {
			for _, bl := range backlinks {
				if bl.FieldType == model.TypeAssetRef {
					if _, err := tx.ExecContext(ctx, `UPDATE asset_values SET value = 'null', updated_at = ? WHERE asset_id = ? AND field_id = (SELECT id FROM custom_fields WHERE key = ?)`,
						store.Now(), bl.AssetID, bl.FieldKey); err != nil {
						return err
					}
				} else {
					if _, err := tx.ExecContext(ctx, `UPDATE asset_values SET value = (
						SELECT COALESCE(json_group_array(value), '[]') FROM json_each(asset_values.value) WHERE value <> ?), updated_at = ?
						WHERE asset_id = ? AND field_id = (SELECT id FROM custom_fields WHERE key = ?)`,
						a.ID, store.Now(), bl.AssetID, bl.FieldKey); err != nil {
						return err
					}
				}
				if err := insertHistory(ctx, tx, bl.AssetID, bl.FieldKey, bl.FieldLabel,
					jsonPtr(mustJSON(a.Name)), jsonPtr("null"), p2, "", "reference_detached"); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM assets WHERE id = ?`, a.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	for _, name := range attachments {
		s.removeAttachmentFile(name)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- upsert ----------

func (s *Server) handleUpsertAsset(w http.ResponseWriter, r *http.Request) {
	raw, err := s.decodeMap(w, r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	p, problems := parseAssetPayload(raw)
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	res, err := s.upsertOne(r.Context(), p, true)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeAsset(w, r, res.assetID, res.status)
}

type upsertResponse struct {
	assetID string
	status  int
	action  string
}

func (s *Server) upsertOne(ctx context.Context, p *parsedAsset, createAllowed bool) (*upsertResponse, error) {
	if p.Source == "" || p.ExternalID == "" {
		return nil, errValidation([]Problem{{Key: "external_id", Message: "source and external_id are required for upsert"}})
	}
	var existingID string
	err := s.DB.QueryRowContext(ctx, `SELECT asset_id FROM external_identifiers WHERE source = ? AND external_id = ?`,
		p.Source, p.ExternalID).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if existingID != "" {
		a, err := loadAssetState(ctx, s.DB, existingID)
		if err != nil {
			return nil, err
		}
		if p.AssetType != nil && *p.AssetType != "" && *p.AssetType != a.TypeKey && *p.AssetType != a.TypeID {
			return nil, errConflict("asset type cannot be changed through upsert", nil)
		}
		res, err := s.applyAssetUpdate(ctx, a, p, true, p.Source)
		if err != nil {
			return nil, err
		}
		if res.changed {
			return &upsertResponse{assetID: res.assetID, status: http.StatusOK, action: "updated"}, nil
		}
		return &upsertResponse{assetID: res.assetID, status: http.StatusOK, action: "unchanged"}, nil
	}
	if !createAllowed {
		return nil, errNotFound("asset")
	}
	if p.Name == nil || *p.Name == "" {
		return nil, errValidation([]Problem{{Key: "name", Message: "is required when creating an asset"}})
	}
	if p.AssetType == nil || *p.AssetType == "" {
		return nil, errValidation([]Problem{{Key: "asset_type", Message: "is required when creating an asset"}})
	}
	// Re-run the create handler logic through a shared helper.
	assetID, err := s.createAsset(ctx, p)
	if err != nil {
		return nil, err
	}
	return &upsertResponse{assetID: assetID, status: http.StatusCreated, action: "created"}, nil
}

// createAsset is the transaction body shared by POST /assets and upsert.
func (s *Server) createAsset(ctx context.Context, p *parsedAsset) (string, error) {
	at, err := s.assetTypeByIDOrKey(ctx, s.DB, *p.AssetType)
	if err != nil {
		return "", errValidation([]Problem{{Key: "asset_type", Message: "unknown asset type"}})
	}
	assignments, err := loadAssignments(ctx, s.DB, at.ID)
	if err != nil {
		return "", err
	}
	values, fieldProblems := s.prepareFields(ctx, s.DB, assignments, p.Fields, map[string]any{}, "")
	if len(fieldProblems) > 0 {
		return "", errValidation(fieldProblems)
	}
	tags := []string{}
	if p.Tags != nil {
		var tp []Problem
		tags, tp = s.validateTags(*p.Tags)
		if len(tp) > 0 {
			return "", errValidation(tp)
		}
	}
	identifiers := []model.ExternalIdentifier{}
	if p.Identifiers != nil {
		var ip []Problem
		identifiers, ip = validateIdentifiers(*p.Identifiers)
		if len(ip) > 0 {
			return "", errValidation(ip)
		}
	}
	if p.Source != "" && p.ExternalID != "" {
		identifiers = append(identifiers, model.ExternalIdentifier{Source: p.Source, ExternalID: p.ExternalID})
		identifiers, _ = validateIdentifiers(identifiers)
	}
	if len(*p.Name) > 300 {
		return "", errValidation([]Problem{{Key: "name", Message: "must be at most 300 characters"}})
	}
	status := "in_use"
	if p.Status != nil {
		status = *p.Status
	}
	if err := s.validateStatus(ctx, status); err != nil {
		return "", errValidation([]Problem{{Key: "status", Message: err.Error()}})
	}
	for _, a := range assignments {
		if _, provided := values[a.Field.Key]; provided {
			continue
		}
		if len(a.Field.DefaultValue) > 0 && string(a.Field.DefaultValue) != "null" {
			var rawDefault any
			if err := json.Unmarshal(a.Field.DefaultValue, &rawDefault); err == nil {
				canonical, probs := fields.Normalize(ctx, s.DB, &a.Field, rawDefault, "")
				if len(probs) == 0 {
					values[a.Field.Key] = canonical
				}
			}
		}
	}
	description := ""
	if p.Description != nil {
		description = *p.Description
	}
	assetID := uuid.NewString()
	now := store.Now()
	p2 := principalFrom(ctx)
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO assets (id, name, asset_type_id, description, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, assetID, strings.TrimSpace(*p.Name), at.ID, description, status, now, now); err != nil {
			return err
		}
		for _, a := range assignments {
			v, ok := values[a.Field.Key]
			if !ok || v == nil {
				continue
			}
			canonical, err := fields.MarshalCanonical(v)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO asset_values (asset_id, field_id, value, updated_at) VALUES (?, ?, ?, ?)`,
				assetID, a.Field.ID, canonical, now); err != nil {
				return err
			}
			if a.Field.HistoryEnabled {
				if err := insertHistory(ctx, tx, assetID, a.Field.Key, a.Field.Label, nil, jsonPtr(canonical), p2, p.Source, "create"); err != nil {
					return err
				}
			}
		}
		if err := s.replaceTags(ctx, tx, assetID, tags); err != nil {
			return err
		}
		for _, id := range identifiers {
			if err := s.insertIdentifier(ctx, tx, assetID, id.Source, id.ExternalID); err != nil {
				return err
			}
		}
		if p.Source != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE assets SET last_inventory_at = ?, inventory_source = ? WHERE id = ?`,
				now, p.Source, assetID); err != nil {
				return err
			}
		}
		return insertHistory(ctx, tx, assetID, "created", fieldLabel("created"), nil, jsonPtr(mustJSON(strings.TrimSpace(*p.Name))),
			p2, p.Source, "create")
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return "", errConflict("an external identifier is already assigned to another asset", nil)
		}
		return "", err
	}
	return assetID, nil
}

// ---------- bulk upsert ----------

func (s *Server) handleBulkUpsert(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body json.RawMessage
	if err := s.decodeJSON(w, r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	var items []map[string]json.RawMessage
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "{") {
		var wrapper struct {
			Assets []map[string]json.RawMessage `json:"assets"`
		}
		if err := json.Unmarshal(body, &wrapper); err != nil {
			s.writeError(w, r, errValidation([]Problem{{Message: "body must be an array of assets or {assets:[...]}"}}))
			return
		}
		items = wrapper.Assets
	} else {
		if err := json.Unmarshal(body, &items); err != nil {
			s.writeError(w, r, errValidation([]Problem{{Message: "body must be an array of assets"}}))
			return
		}
	}
	if len(items) == 0 {
		s.writeError(w, r, errValidation([]Problem{{Message: "at least one asset is required"}}))
		return
	}
	if len(items) > 1000 {
		s.writeError(w, r, errValidation([]Problem{{Message: "at most 1000 assets per bulk request"}}))
		return
	}
	type result struct {
		Index      int    `json:"index"`
		Status     string `json:"status"`
		ID         string `json:"id,omitempty"`
		ExternalID string `json:"external_id,omitempty"`
		Source     string `json:"source,omitempty"`
		Error      any    `json:"error,omitempty"`
	}
	results := make([]result, 0, len(items))
	created, updated, unchanged, failed := 0, 0, 0, 0
	for idx, item := range items {
		p, problems := parseAssetPayload(item)
		if len(problems) > 0 {
			results = append(results, result{Index: idx, Status: "error", Error: map[string]any{
				"code": "validation_error", "message": "validation failed", "details": problems}})
			failed++
			continue
		}
		// Each asset is handled in its own transaction; a failure here never
		// leaves partial changes behind for that asset.
		res, err := s.upsertOne(ctx, p, true)
		if err != nil {
			var ae *apiError
			entry := result{Index: idx, Status: "error", Source: p.Source, ExternalID: p.ExternalID}
			if errors.As(err, &ae) {
				entry.Error = map[string]any{"code": ae.Code, "message": ae.Message, "details": ae.Details}
			} else {
				entry.Error = map[string]any{"code": "internal_error", "message": err.Error()}
			}
			results = append(results, entry)
			failed++
			continue
		}
		entry := result{Index: idx, Status: res.action, ID: res.assetID, Source: p.Source, ExternalID: p.ExternalID}
		results = append(results, entry)
		switch res.action {
		case "created":
			created++
		case "updated":
			updated++
		default:
			unchanged++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     len(items),
		"created":   created,
		"updated":   updated,
		"unchanged": unchanged,
		"failed":    failed,
		"results":   results,
	})
}
