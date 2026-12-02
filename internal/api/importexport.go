package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"assetkit/internal/model"
)

// readCSVFile parses an uploaded CSV file into a header and row list. When
// delimiter is 0 the separator is detected from the header line.
func readCSVFile(file multipart.File, delimiter rune) ([]string, [][]string, rune, error) {
	data, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		return nil, nil, 0, err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	if delimiter == 0 {
		firstLine := text
		if idx := strings.IndexAny(text, "\r\n"); idx >= 0 {
			firstLine = text[:idx]
		}
		delimiter = detectDelimiter(firstLine)
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.Comma = delimiter
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, delimiter, fmt.Errorf("invalid CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, nil, delimiter, fmt.Errorf("CSV file is empty")
	}
	header := make([]string, len(records[0]))
	for i, h := range records[0] {
		header[i] = strings.TrimSpace(h)
		if header[i] == "" {
			header[i] = "column_" + strconv.Itoa(i+1)
		}
	}
	return header, records[1:], delimiter, nil
}

func detectDelimiter(header string) rune {
	best, count := ',', 0
	for _, candidate := range []rune{';', ',', '\t', '|'} {
		if n := strings.Count(header, string(candidate)); n > count {
			best, count = candidate, n
		}
	}
	return best
}

func (s *Server) handleCSVPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, int64(s.Cfg.Server.BodyLimitMB)<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request",
			Message: "request must be multipart/form-data with a 'file' part"})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "missing 'file' part"})
		return
	}
	defer file.Close()
	delimiter := rune(0)
	if explicit := strings.TrimSpace(r.FormValue("delimiter")); explicit != "" {
		delimiter = []rune(explicit)[0]
	}
	header, rows, detected, err := readCSVFile(file, delimiter)
	if err != nil {
		s.writeError(w, r, errValidation([]Problem{{Key: "file", Message: err.Error()}}))
		return
	}
	preview := make([]map[string]string, 0, 10)
	for i, row := range rows {
		if i >= 10 {
			break
		}
		item := map[string]string{}
		for j, col := range header {
			if j < len(row) {
				item[col] = row[j]
			} else {
				item[col] = ""
			}
		}
		preview = append(preview, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"columns":     header,
		"preview":     preview,
		"row_count":   len(rows),
		"delimiter":   string(detected),
		"asset_types": s.simpleAssetTypes(r.Context()),
	})
}

func (s *Server) simpleAssetTypes(ctx context.Context) []map[string]string {
	out := []map[string]string{}
	rows, err := s.DB.QueryContext(ctx, `SELECT key, name FROM asset_types ORDER BY position, name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var key, name string
		if err := rows.Scan(&key, &name); err == nil {
			out = append(out, map[string]string{"key": key, "name": name})
		}
	}
	return out
}

func parseCSVValue(f *model.CustomField, raw string) (any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	switch f.Type {
	case model.TypeTable, model.TypeJSON, model.TypeMultiselect, model.TypeAssetRefs, model.TypeAttachment:
		var v any
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("must contain valid JSON (%s)", f.Type)
		}
		return v, nil
	case model.TypeBoolean:
		switch strings.ToLower(raw) {
		case "true", "1", "ja", "yes", "x":
			return true, nil
		case "false", "0", "nein", "no":
			return false, nil
		}
		return raw, nil
	case model.TypeInteger:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("must be an integer")
		}
		return n, nil
	case model.TypeDecimal:
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("must be a number")
		}
		return n, nil
	case model.TypeAssetRef:
		return raw, nil
	default:
		return raw, nil
	}
}

type csvImportRequest struct {
	AssetType        string            `json:"asset_type"`
	Mapping          map[string]string `json:"mapping"`
	Source           string            `json:"source"`
	ExternalIDColumn string            `json:"external_id_column"`
	UpdateExisting   bool              `json:"update_existing"`
	DryRun           bool              `json:"dry_run"`
	Delimiter        string            `json:"delimiter"`
	TagsSeparator    string            `json:"tags_separator"`
}

func (s *Server) handleCSVImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, int64(s.Cfg.Server.BodyLimitMB)<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request",
			Message: "request must be multipart/form-data with 'file' and 'options' parts"})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		s.writeError(w, r, &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: "missing 'file' part"})
		return
	}
	defer file.Close()
	var req csvImportRequest
	if raw := r.FormValue("options"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			s.writeError(w, r, errValidation([]Problem{{Key: "options", Message: "invalid JSON: " + err.Error()}}))
			return
		}
	}
	at, err := s.assetTypeByIDOrKey(ctx, s.DB, req.AssetType)
	if err != nil {
		s.writeError(w, r, errValidation([]Problem{{Key: "asset_type", Message: "unknown asset type"}}))
		return
	}
	assignments, err := loadAssignments(ctx, s.DB, at.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	byKey := map[string]Assignment{}
	for _, a := range assignments {
		byKey[a.Field.Key] = a
	}
	delimiter := rune(0)
	if req.Delimiter != "" {
		delimiter = []rune(req.Delimiter)[0]
	}
	header, rows, _, err := readCSVFile(file, delimiter)
	if err != nil {
		s.writeError(w, r, errValidation([]Problem{{Key: "file", Message: err.Error()}}))
		return
	}
	if len(rows) > 10000 {
		s.writeError(w, r, errValidation([]Problem{{Key: "file", Message: "at most 10000 rows per import are supported"}}))
		return
	}
	// Validate the mapping.
	var problems []Problem
	targets := map[string]bool{}
	for _, col := range header {
		target, ok := req.Mapping[col]
		if !ok || target == "" {
			continue
		}
		if strings.HasPrefix(target, "field:") {
			key := strings.TrimPrefix(target, "field:")
			if _, ok := byKey[key]; !ok {
				problems = append(problems, Problem{Key: "mapping", Message: "column " + col + ": field " + key + " is not assigned to this asset type"})
			}
			targets["field:"+key] = true
			continue
		}
		switch target {
		case "name", "description", "status", "tags":
			targets[target] = true
		default:
			problems = append(problems, Problem{Key: "mapping", Message: "column " + col + ": unknown target " + target})
		}
	}
	if !targets["name"] {
		problems = append(problems, Problem{Key: "mapping", Message: "a column must be mapped to name"})
	}
	for _, a := range assignments {
		if a.Required && !targets["field:"+a.Field.Key] {
			problems = append(problems, Problem{Key: "mapping", Message: "required field " + a.Field.Key + " is not mapped"})
		}
	}
	if req.UpdateExisting && (strings.TrimSpace(req.Source) == "" || strings.TrimSpace(req.ExternalIDColumn) == "") {
		problems = append(problems, Problem{Key: "source", Message: "update_existing requires source and external_id_column"})
	}
	if len(problems) > 0 {
		s.writeError(w, r, errValidation(problems))
		return
	}
	tagsSep := req.TagsSeparator
	if tagsSep == "" {
		tagsSep = ","
	}
	type rowResult struct {
		Row    int    `json:"row"`
		Status string `json:"status"`
		ID     string `json:"id,omitempty"`
		Error  any    `json:"error,omitempty"`
	}
	results := []rowResult{}
	created, updated, failed := 0, 0, 0
	for idx, row := range rows {
		rowNum := idx + 2
		payload := map[string]any{"asset_type": at.Key}
		empty := true
		for j, col := range header {
			if j >= len(row) {
				continue
			}
			value := row[j]
			target := req.Mapping[col]
			if target == "" || strings.TrimSpace(value) == "" {
				continue
			}
			empty = false
			switch target {
			case "name":
				payload["name"] = strings.TrimSpace(value)
			case "description":
				payload["description"] = value
			case "status":
				payload["status"] = strings.TrimSpace(value)
			case "tags":
				var tags []string
				for _, t := range strings.Split(value, tagsSep) {
					if t = strings.TrimSpace(t); t != "" {
						tags = append(tags, t)
					}
				}
				payload["tags"] = tags
			default:
				key := strings.TrimPrefix(target, "field:")
				fieldDef := byKey[key].Field
				conv, err := parseCSVValue(&fieldDef, value)
				if err != nil {
					results = append(results, rowResult{Row: rowNum, Status: "error", Error: map[string]any{
						"code": "validation_error", "message": "column " + col + ": " + err.Error()}})
					failed++
					continue
				}
				if payload["fields"] == nil {
					payload["fields"] = map[string]any{}
				}
				payload["fields"].(map[string]any)[key] = conv
			}
		}
		if empty {
			continue
		}
		if req.UpdateExisting {
			source := strings.TrimSpace(req.Source)
			extCol := req.ExternalIDColumn
			externalID := ""
			for j, col := range header {
				if col == extCol && j < len(row) {
					externalID = strings.TrimSpace(row[j])
				}
			}
			if externalID != "" {
				payload["source"] = source
				payload["external_id"] = externalID
			}
		}
		data, err := json.Marshal(payload)
		if err != nil {
			results = append(results, rowResult{Row: rowNum, Status: "error", Error: map[string]any{"code": "bad_request", "message": err.Error()}})
			failed++
			continue
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			results = append(results, rowResult{Row: rowNum, Status: "error", Error: map[string]any{"code": "bad_request", "message": err.Error()}})
			failed++
			continue
		}
		p, parseProblems := parseAssetPayload(raw)
		if len(parseProblems) > 0 {
			results = append(results, rowResult{Row: rowNum, Status: "error", Error: map[string]any{
				"code": "validation_error", "message": "validation failed", "details": parseProblems}})
			failed++
			continue
		}
		if req.DryRun {
			results = append(results, rowResult{Row: rowNum, Status: "valid"})
			continue
		}
		var res *upsertResponse
		if p.Source != "" && p.ExternalID != "" {
			res, err = s.upsertOne(ctx, p, true)
		} else {
			id, cerr := s.createAsset(ctx, p)
			if cerr == nil {
				res = &upsertResponse{assetID: id, action: "created"}
			}
			err = cerr
		}
		if err != nil {
			var ae *apiError
			entry := rowResult{Row: rowNum, Status: "error"}
			if errors.As(err, &ae) {
				entry.Error = map[string]any{"code": ae.Code, "message": ae.Message, "details": ae.Details}
			} else {
				entry.Error = map[string]any{"code": "internal_error", "message": err.Error()}
			}
			results = append(results, entry)
			failed++
			continue
		}
		status := res.action
		if status == "updated" {
			updated++
		} else if status == "unchanged" {
			// count as updated, no changes were necessary
			updated++
			status = "unchanged"
		} else {
			created++
		}
		results = append(results, rowResult{Row: rowNum, Status: status, ID: res.assetID})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": len(results), "created": created, "updated": updated, "failed": failed,
		"dry_run": req.DryRun, "results": results,
	})
}

// handleJSONImport imports structured asset data using the same rules as the API.
func (s *Server) handleJSONImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body json.RawMessage
	if err := s.decodeJSON(w, r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	var items []map[string]json.RawMessage
	var options struct {
		DryRun       bool                         `json:"dry_run"`
		UpdateExists bool                         `json:"update_existing"`
		Assets       []map[string]json.RawMessage `json:"assets"`
	}
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(body, &items); err != nil {
			s.writeError(w, r, errValidation([]Problem{{Message: "body must be a JSON array of assets"}}))
			return
		}
	} else {
		if err := json.Unmarshal(body, &options); err != nil {
			s.writeError(w, r, errValidation([]Problem{{Message: "body must be an array or {assets:[...]}"}}))
			return
		}
		items = options.Assets
	}
	if len(items) == 0 {
		s.writeError(w, r, errValidation([]Problem{{Message: "at least one asset is required"}}))
		return
	}
	if len(items) > 5000 {
		s.writeError(w, r, errValidation([]Problem{{Message: "at most 5000 assets per import"}}))
		return
	}
	type result struct {
		Index  int    `json:"index"`
		Status string `json:"status"`
		ID     string `json:"id,omitempty"`
		Error  any    `json:"error,omitempty"`
	}
	results := []result{}
	created, updated, failed := 0, 0, 0
	for idx, item := range items {
		p, problems := parseAssetPayload(item)
		if len(problems) > 0 {
			results = append(results, result{Index: idx, Status: "error", Error: map[string]any{
				"code": "validation_error", "message": "validation failed", "details": problems}})
			failed++
			continue
		}
		if options.DryRun {
			err := s.dryRunAsset(ctx, p)
			if err != nil {
				var ae *apiError
				entry := result{Index: idx, Status: "error"}
				if errors.As(err, &ae) {
					entry.Error = map[string]any{"code": ae.Code, "message": ae.Message, "details": ae.Details}
				} else {
					entry.Error = map[string]any{"code": "internal_error", "message": err.Error()}
				}
				results = append(results, entry)
				failed++
				continue
			}
			results = append(results, result{Index: idx, Status: "valid"})
			continue
		}
		var res *upsertResponse
		var err error
		if p.Source != "" && p.ExternalID != "" {
			res, err = s.upsertOne(ctx, p, true)
		} else {
			id, cerr := s.createAsset(ctx, p)
			if cerr == nil {
				res = &upsertResponse{assetID: id, action: "created"}
			}
			err = cerr
		}
		if err != nil {
			var ae *apiError
			entry := result{Index: idx, Status: "error"}
			if errors.As(err, &ae) {
				entry.Error = map[string]any{"code": ae.Code, "message": ae.Message, "details": ae.Details}
			} else {
				entry.Error = map[string]any{"code": "internal_error", "message": err.Error()}
			}
			results = append(results, entry)
			failed++
			continue
		}
		if res.action == "created" {
			created++
		} else {
			updated++
		}
		results = append(results, result{Index: idx, Status: res.action, ID: res.assetID})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": len(items), "created": created, "updated": updated, "failed": failed,
		"dry_run": options.DryRun, "results": results,
	})
}

// dryRunAsset validates an asset payload without writing anything.
func (s *Server) dryRunAsset(ctx context.Context, p *parsedAsset) error {
	var existing *assetState
	if p.Source != "" && p.ExternalID != "" {
		var id string
		if err := s.DB.QueryRowContext(ctx, `SELECT asset_id FROM external_identifiers WHERE source = ? AND external_id = ?`,
			p.Source, p.ExternalID).Scan(&id); err == nil && id != "" {
			a, err := loadAssetState(ctx, s.DB, id)
			if err != nil {
				return err
			}
			existing = a
		}
	}
	typeKey := ""
	if p.AssetType != nil {
		typeKey = *p.AssetType
	} else if existing != nil {
		typeKey = existing.TypeKey
	}
	if typeKey == "" {
		return errValidation([]Problem{{Key: "asset_type", Message: "is required when creating an asset"}})
	}
	at, err := s.assetTypeByIDOrKey(ctx, s.DB, typeKey)
	if err != nil {
		return errValidation([]Problem{{Key: "asset_type", Message: "unknown asset type"}})
	}
	assignments, err := loadAssignments(ctx, s.DB, at.ID)
	if err != nil {
		return err
	}
	current := map[string]any{}
	assetID := ""
	if existing != nil {
		current = existing.Values
		assetID = existing.ID
	}
	if existing == nil && (p.Name == nil || strings.TrimSpace(*p.Name) == "") {
		return errValidation([]Problem{{Key: "name", Message: "is required when creating an asset"}})
	}
	if p.Name != nil && len(*p.Name) > 300 {
		return errValidation([]Problem{{Key: "name", Message: "must be at most 300 characters"}})
	}
	var problems []Problem
	_, fieldProblems := s.prepareFields(ctx, s.DB, assignments, p.Fields, current, assetID)
	problems = append(problems, fieldProblems...)
	if p.Tags != nil {
		_, tagProblems := s.validateTags(*p.Tags)
		problems = append(problems, tagProblems...)
	}
	if p.Identifiers != nil {
		_, idProblems := validateIdentifiers(*p.Identifiers)
		problems = append(problems, idProblems...)
	}
	status := "in_use"
	if existing != nil {
		status = existing.Status
	}
	if p.Status != nil {
		status = *p.Status
	}
	if err := s.validateStatus(ctx, status); err != nil {
		problems = append(problems, Problem{Key: "status", Message: err.Error()})
	}
	if len(problems) > 0 {
		return errValidation(problems)
	}
	return nil
}
