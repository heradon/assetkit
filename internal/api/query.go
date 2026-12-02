package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"assetkit/internal/model"
	"assetkit/internal/store"
)

// Filter is a single structured asset filter from the query string.
type Filter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

// queryParams describes an asset table query.
type queryParams struct {
	Q         string
	TypeKey   string
	Status    string
	Tag       string
	Filters   []Filter
	SortField string
	SortDir   string
	Page      int
	PerPage   int
}

func parseQueryParams(r *http.Request) (*queryParams, error) {
	page, perPage := parsePage(r)
	p := &queryParams{
		Q:         qstr(r, "q"),
		TypeKey:   qstr(r, "type"),
		Status:    qstr(r, "status"),
		Tag:       qstr(r, "tag"),
		SortField: qstr(r, "sort"),
		SortDir:   strings.ToLower(qstr(r, "order")),
		Page:      page,
		PerPage:   perPage,
	}
	if p.SortField == "" {
		p.SortField = "updated_at"
	}
	if strings.HasPrefix(p.SortField, "-") {
		p.SortField = strings.TrimPrefix(p.SortField, "-")
		p.SortDir = "desc"
	}
	if p.SortDir != "asc" && p.SortDir != "desc" {
		p.SortDir = "asc"
	}
	if raw := qstr(r, "filters"); raw != "" {
		var filters []Filter
		if err := json.Unmarshal([]byte(raw), &filters); err != nil {
			return nil, errValidation([]Problem{{Key: "filters", Message: "must be a JSON array of {field, op, value}"}})
		}
		if len(filters) > 50 {
			return nil, errValidation([]Problem{{Key: "filters", Message: "at most 50 filters are allowed"}})
		}
		p.Filters = filters
	}
	return p, nil
}

var coreFilterFields = map[string]bool{
	"id": true, "name": true, "description": true, "status": true,
	"created_at": true, "updated_at": true, "last_inventory_at": true,
	"asset_type": true, "tags": true,
}

// fieldTypes caches the type of a custom field for query construction.
func (s *Server) fieldType(ctx context.Context, key string) (string, bool) {
	var t string
	if err := s.DB.QueryRowContext(ctx, `SELECT type FROM custom_fields WHERE key = ?`, key).Scan(&t); err != nil {
		return "", false
	}
	return t, true
}

func numericType(t string) bool {
	return t == model.TypeInteger || t == model.TypeDecimal
}

func jsonScalar(expr string) string {
	return "json_extract(" + expr + ", '$')"
}

// customFieldCondition builds an EXISTS clause for a custom field filter.
func (s *Server) customFieldCondition(ctx context.Context, f Filter) (string, []any, error) {
	if !validIdentifierKey(f.Field) && !strings.Contains(f.Field, "_") {
		return "", nil, errValidation([]Problem{{Key: "filters", Message: "invalid field name " + f.Field}})
	}
	fieldType, ok := s.fieldType(ctx, f.Field)
	if !ok {
		return "", nil, errValidation([]Problem{{Key: "filters", Message: "unknown custom field " + f.Field}})
	}
	op := strings.ToLower(strings.TrimSpace(f.Op))
	if op == "" {
		op = "eq"
	}
	base := `EXISTS (SELECT 1 FROM asset_values v JOIN custom_fields cf ON cf.id = v.field_id
		WHERE v.asset_id = a.id AND cf.key = ? AND `
	scalar := jsonScalar("v.value")
	args := []any{f.Field}
	emptyCond := `(v.value IS NULL OR v.value IN ('null', '""', '[]', '{}'))`
	valueString := ""
	valueNumber := 0.0
	isNumber := false
	valueBool := false
	hasValue := false
	switch v := f.Value.(type) {
	case string:
		valueString = v
		hasValue = true
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			valueNumber = n
			isNumber = true
		}
	case float64:
		valueNumber = v
		isNumber = true
		hasValue = true
	case json.Number:
		if n, err := v.Float64(); err == nil {
			valueNumber = n
			isNumber = true
			hasValue = true
		}
	case bool:
		valueBool = v
		hasValue = true
	case nil:
		hasValue = false
	}
	switch op {
	case "is_empty":
		return base + emptyCond + ")", args, nil
	case "is_not_empty":
		return base + "NOT " + emptyCond + ")", args, nil
	case "contains", "contains_value":
		if !hasValue {
			return "", nil, errValidation([]Problem{{Key: "filters", Message: "contains requires a value"}})
		}
		return base + "v.value LIKE ?)", append(args, "%"+escapeLike(valueString)+"%"), nil
	case "not_contains":
		if !hasValue {
			return "", nil, errValidation([]Problem{{Key: "filters", Message: "not_contains requires a value"}})
		}
		return base + "v.value NOT LIKE ?)", append(args, "%"+escapeLike(valueString)+"%"), nil
	case "eq":
		if !hasValue {
			return base + emptyCond + ")", args, nil
		}
		switch {
		case fieldType == model.TypeBoolean:
			if valueBool {
				return base + "(" + scalar + " = 1 OR " + scalar + " = 'true'))", args, nil
			}
			return base + "(" + scalar + " = 0 OR " + scalar + " = 'false'))", args, nil
		case numericType(fieldType) && isNumber:
			return base + "CAST(" + scalar + " AS REAL) = ?)", append(args, valueNumber), nil
		default:
			return base + "CAST(" + scalar + " AS TEXT) = ?)", append(args, valueString), nil
		}
	case "neq":
		if !hasValue {
			return base + "NOT " + emptyCond + ")", args, nil
		}
		if numericType(fieldType) && isNumber {
			return base + "(CAST(" + scalar + " AS REAL) IS NULL OR CAST(" + scalar + " AS REAL) <> ?))", append(args, valueNumber), nil
		}
		return base + "(CAST(" + scalar + " AS TEXT) IS NULL OR CAST(" + scalar + " AS TEXT) <> ?))", append(args, valueString), nil
	case "gt", "after":
		if !hasValue {
			return "", nil, errValidation([]Problem{{Key: "filters", Message: op + " requires a value"}})
		}
		if numericType(fieldType) && isNumber {
			return base + "CAST(" + scalar + " AS REAL) > ?)", append(args, valueNumber), nil
		}
		return base + "CAST(" + scalar + " AS TEXT) > ?)", append(args, valueString), nil
	case "gte":
		if numericType(fieldType) && isNumber {
			return base + "CAST(" + scalar + " AS REAL) >= ?)", append(args, valueNumber), nil
		}
		return base + "CAST(" + scalar + " AS TEXT) >= ?)", append(args, valueString), nil
	case "lt", "before":
		if numericType(fieldType) && isNumber {
			return base + "CAST(" + scalar + " AS REAL) < ?)", append(args, valueNumber), nil
		}
		return base + "CAST(" + scalar + " AS TEXT) < ?)", append(args, valueString), nil
	case "lte":
		if numericType(fieldType) && isNumber {
			return base + "CAST(" + scalar + " AS REAL) <= ?)", append(args, valueNumber), nil
		}
		return base + "CAST(" + scalar + " AS TEXT) <= ?)", append(args, valueString), nil
	case "between", "range":
		list, ok := f.Value.([]any)
		if !ok || len(list) != 2 {
			return "", nil, errValidation([]Problem{{Key: "filters", Message: "between requires [from, to]"}})
		}
		lo := fmt.Sprint(list[0])
		hi := fmt.Sprint(list[1])
		if numericType(fieldType) {
			loN, _ := strconv.ParseFloat(lo, 64)
			hiN, _ := strconv.ParseFloat(hi, 64)
			return base + "CAST(" + scalar + " AS REAL) BETWEEN ? AND ?)", append(args, loN, hiN), nil
		}
		return base + "CAST(" + scalar + " AS TEXT) BETWEEN ? AND ?)", append(args, lo, hi), nil
	case "has", "ref_eq", "in":
		if !hasValue {
			return "", nil, errValidation([]Problem{{Key: "filters", Message: op + " requires a value"}})
		}
		return base + "EXISTS (SELECT 1 FROM json_each(v.value) WHERE json_each.value = ?))", append(args, valueString), nil
	default:
		return "", nil, errValidation([]Problem{{Key: "filters", Message: "unsupported operator " + op}})
	}
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "%", `\%`)
	s = strings.ReplaceAll(s, "_", `\_`)
	return s
}

// buildWhere assembles the WHERE clause for an asset query.
func (s *Server) buildWhere(ctx context.Context, p *queryParams) (string, []any, error) {
	var clauses []string
	var args []any
	if p.TypeKey != "" {
		clauses = append(clauses, "(t.key = ? OR t.id = ?)")
		args = append(args, p.TypeKey, p.TypeKey)
	}
	if p.Status != "" {
		clauses = append(clauses, "a.status = ?")
		args = append(args, p.Status)
	}
	if p.Tag != "" {
		clauses = append(clauses, `EXISTS (SELECT 1 FROM asset_tags at JOIN tags tg ON tg.id = at.tag_id
			WHERE at.asset_id = a.id AND tg.name = ? COLLATE NOCASE)`)
		args = append(args, p.Tag)
	}
	if q := strings.TrimSpace(p.Q); q != "" {
		like := "%" + escapeLike(q) + "%"
		clauses = append(clauses, `(a.name LIKE ? ESCAPE '\' OR a.description LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM external_identifiers ei WHERE ei.asset_id = a.id AND ei.external_id LIKE ? ESCAPE '\')
			OR EXISTS (SELECT 1 FROM asset_values v WHERE v.asset_id = a.id AND v.value LIKE ? ESCAPE '\')
			OR EXISTS (SELECT 1 FROM asset_tags at JOIN tags tg ON tg.id = at.tag_id WHERE at.asset_id = a.id AND tg.name LIKE ? ESCAPE '\'))`)
		args = append(args, like, like, like, like, like)
	}
	for _, f := range p.Filters {
		if coreFilterFields[f.Field] {
			clause, cargs, err := coreCondition(f)
			if err != nil {
				return "", nil, err
			}
			clauses = append(clauses, clause)
			args = append(args, cargs...)
			continue
		}
		clause, cargs, err := s.customFieldCondition(ctx, f)
		if err != nil {
			return "", nil, err
		}
		clauses = append(clauses, clause)
		args = append(args, cargs...)
	}
	if len(clauses) == 0 {
		return "", args, nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args, nil
}

func coreCondition(f Filter) (string, []any, error) {
	op := strings.ToLower(strings.TrimSpace(f.Op))
	if op == "" {
		op = "eq"
	}
	value := ""
	if s, ok := f.Value.(string); ok {
		value = s
	}
	col := map[string]string{
		"id": "a.id", "name": "a.name", "description": "a.description",
		"status": "a.status", "created_at": "a.created_at", "updated_at": "a.updated_at",
		"last_inventory_at": "a.last_inventory_at", "asset_type": "t.name",
	}[f.Field]
	if f.Field == "tags" {
		like := "%" + escapeLike(value) + "%"
		switch op {
		case "contains", "eq", "has":
			return `EXISTS (SELECT 1 FROM asset_tags at JOIN tags tg ON tg.id = at.tag_id
				WHERE at.asset_id = a.id AND tg.name LIKE ? ESCAPE '\')`, []any{like}, nil
		case "is_empty":
			return `NOT EXISTS (SELECT 1 FROM asset_tags at WHERE at.asset_id = a.id)`, nil, nil
		case "is_not_empty":
			return `EXISTS (SELECT 1 FROM asset_tags at WHERE at.asset_id = a.id)`, nil, nil
		}
		return "", nil, errValidation([]Problem{{Key: "filters", Message: "unsupported operator for tags"}})
	}
	if col == "" {
		return "", nil, errValidation([]Problem{{Key: "filters", Message: "unknown field " + f.Field}})
	}
	switch op {
	case "is_empty":
		return "(" + col + " IS NULL OR " + col + " = '')", nil, nil
	case "is_not_empty":
		return "(" + col + " IS NOT NULL AND " + col + " <> '')", nil, nil
	case "contains":
		return col + " LIKE ? ESCAPE '\\'", []any{"%" + escapeLike(value) + "%"}, nil
	case "not_contains":
		return col + " NOT LIKE ? ESCAPE '\\'", []any{"%" + escapeLike(value) + "%"}, nil
	case "eq":
		return col + " = ? COLLATE NOCASE", []any{value}, nil
	case "neq":
		return col + " <> ? COLLATE NOCASE", []any{value}, nil
	case "gt", "after":
		return col + " > ?", []any{value}, nil
	case "gte":
		return col + " >= ?", []any{value}, nil
	case "lt", "before":
		return col + " < ?", []any{value}, nil
	case "lte":
		return col + " <= ?", []any{value}, nil
	}
	return "", nil, errValidation([]Problem{{Key: "filters", Message: "unsupported operator " + op}})
}

// orderClause resolves the ORDER BY expression for a sort field.
func (s *Server) orderClause(ctx context.Context, p *queryParams) (string, []any, error) {
	dir := "ASC"
	if p.SortDir == "desc" {
		dir = "DESC"
	}
	switch p.SortField {
	case "name":
		return "a.name COLLATE NOCASE " + dir, nil, nil
	case "created_at":
		return "a.created_at " + dir, nil, nil
	case "updated_at":
		return "a.updated_at " + dir, nil, nil
	case "status":
		return "a.status " + dir, nil, nil
	case "asset_type":
		return "t.name COLLATE NOCASE " + dir, nil, nil
	case "last_inventory_at":
		return "a.last_inventory_at " + dir + " NULLS LAST", nil, nil
	}
	fieldType, ok := s.fieldType(ctx, p.SortField)
	if !ok {
		return "a.updated_at DESC", nil, nil
	}
	expr := `(SELECT v.value FROM asset_values v JOIN custom_fields f ON f.id = v.field_id
		WHERE v.asset_id = a.id AND f.key = ?)`
	if numericType(fieldType) {
		return "CAST(json_extract(" + expr + ", '$') AS REAL) " + dir + " NULLS LAST", []any{p.SortField}, nil
	}
	return expr + " " + dir + " NULLS LAST", []any{p.SortField}, nil
}

func (s *Server) handleListAssets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := parseQueryParams(r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	items, total, err := s.queryAssets(ctx, p)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.Page[map[string]any]{
		Items: items, Total: total, Page: p.Page, PerPage: p.PerPage, Pages: pagesOf(total, p.PerPage),
	})
}

func (s *Server) queryAssets(ctx context.Context, p *queryParams) ([]map[string]any, int, error) {
	where, args, err := s.buildWhere(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	var total int
	countSQL := `SELECT COUNT(*) FROM assets a JOIN asset_types t ON t.id = a.asset_type_id` + where
	if err := s.DB.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order, orderArgs, err := s.orderClause(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	limit := p.PerPage
	offset := (p.Page - 1) * p.PerPage
	if p.PerPage <= 0 {
		limit = 100000
		offset = 0
	}
	query := `SELECT a.id, a.name, t.key, t.name, a.status, a.description, a.created_at, a.updated_at,
			a.last_inventory_at, a.inventory_source
		FROM assets a JOIN asset_types t ON t.id = a.asset_type_id` + where +
		` ORDER BY ` + order + `, a.id LIMIT ? OFFSET ?`
	qargs := append(append([]any{}, args...), orderArgs...)
	qargs = append(qargs, limit, offset)
	rows, err := s.DB.QueryContext(ctx, query, qargs...)
	if err != nil {
		return nil, 0, err
	}
	type base struct {
		id, name, typeKey, typeName, status, description, createdAt, updatedAt string
		lastInventory, inventorySource                                         *string
	}
	var bases []base
	var ids []string
	for rows.Next() {
		var b base
		if err := rows.Scan(&b.id, &b.name, &b.typeKey, &b.typeName, &b.status, &b.description,
			&b.createdAt, &b.updatedAt, &b.lastInventory, &b.inventorySource); err != nil {
			rows.Close()
			return nil, 0, err
		}
		bases = append(bases, b)
		ids = append(ids, b.id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	valuesByAsset := map[string]map[string]any{}
	tagsByAsset := map[string][]string{}
	if len(ids) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		vrows, err := s.DB.QueryContext(ctx, `SELECT v.asset_id, f.key, v.value FROM asset_values v
			JOIN custom_fields f ON f.id = v.field_id WHERE v.asset_id IN (`+placeholders+`)`, stringArgs(ids)...)
		if err != nil {
			return nil, 0, err
		}
		for vrows.Next() {
			var assetID, key, raw string
			if err := vrows.Scan(&assetID, &key, &raw); err != nil {
				vrows.Close()
				return nil, 0, err
			}
			var value any
			dec := json.NewDecoder(strings.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(&value); err != nil {
				value = raw
			}
			if valuesByAsset[assetID] == nil {
				valuesByAsset[assetID] = map[string]any{}
			}
			valuesByAsset[assetID][key] = value
		}
		vrows.Close()
		trows, err := s.DB.QueryContext(ctx, `SELECT at.asset_id, tg.name FROM asset_tags at
			JOIN tags tg ON tg.id = at.tag_id WHERE at.asset_id IN (`+placeholders+`) ORDER BY tg.name`, stringArgs(ids)...)
		if err != nil {
			return nil, 0, err
		}
		for trows.Next() {
			var assetID, name string
			if err := trows.Scan(&assetID, &name); err != nil {
				trows.Close()
				return nil, 0, err
			}
			tagsByAsset[assetID] = append(tagsByAsset[assetID], name)
		}
		trows.Close()
	}
	out := make([]map[string]any, 0, len(bases))
	for _, b := range bases {
		fields := valuesByAsset[b.id]
		if fields == nil {
			fields = map[string]any{}
		}
		tags := tagsByAsset[b.id]
		if tags == nil {
			tags = []string{}
		}
		out = append(out, map[string]any{
			"id":                b.id,
			"name":              b.name,
			"asset_type":        b.typeKey,
			"asset_type_name":   b.typeName,
			"status":            b.status,
			"description":       b.description,
			"tags":              tags,
			"fields":            fields,
			"created_at":        b.createdAt,
			"updated_at":        b.updatedAt,
			"last_inventory_at": b.lastInventory,
			"inventory_source":  b.inventorySource,
		})
	}
	return out, total, nil
}

func stringArgs(ids []string) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// exportRows returns assets plus the selected column definitions.
func (s *Server) exportRows(ctx context.Context, p *queryParams, columns string) ([]map[string]any, []string, error) {
	p.Page = 1
	p.PerPage = 0
	if p.PerPage == 0 {
		p.PerPage = 100000
	}
	items, _, err := s.queryAssets(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	var fieldKeys []string
	if columns != "" {
		for _, col := range strings.Split(columns, ",") {
			col = strings.TrimSpace(col)
			if col != "" {
				fieldKeys = append(fieldKeys, col)
			}
		}
	} else if p.TypeKey != "" {
		if at, err := s.assetTypeByIDOrKey(ctx, s.DB, p.TypeKey); err == nil {
			assignments, err := loadAssignments(ctx, s.DB, at.ID)
			if err == nil {
				for _, a := range assignments {
					fieldKeys = append(fieldKeys, a.Field.Key)
				}
			}
		}
	}
	return items, fieldKeys, nil
}

func csvCell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case *string:
		if x == nil {
			return ""
		}
		return *x
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []string:
		b, _ := json.Marshal(x)
		return string(b)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func (s *Server) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := parseQueryParams(r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	items, fieldKeys, err := s.exportRows(ctx, p, qstr(r, "columns"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="assets.csv"`)
	writer := csv.NewWriter(w)
	header := append([]string{"id", "name", "asset_type", "status", "description", "tags",
		"created_at", "updated_at", "last_inventory_at"}, fieldKeys...)
	if err := writer.Write(header); err != nil {
		return
	}
	for _, item := range items {
		fields, _ := item["fields"].(map[string]any)
		tags, _ := item["tags"].([]string)
		row := []string{
			fmt.Sprint(item["id"]), fmt.Sprint(item["name"]), fmt.Sprint(item["asset_type_name"]),
			fmt.Sprint(item["status"]), fmt.Sprint(item["description"]), csvCell(tags),
			fmt.Sprint(item["created_at"]), fmt.Sprint(item["updated_at"]), csvCell(item["last_inventory_at"]),
		}
		for _, key := range fieldKeys {
			row = append(row, csvCell(fields[key]))
		}
		if err := writer.Write(row); err != nil {
			return
		}
	}
	writer.Flush()
}

func (s *Server) handleExportJSON(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := parseQueryParams(r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	items, _, err := s.exportRows(ctx, p, qstr(r, "columns"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="assets.json"`)
	writeJSON(w, http.StatusOK, map[string]any{
		"exported_at": nowISO(),
		"count":       len(items),
		"assets":      items,
	})
}

func nowISO() string { return store.Now() }
