// Package fields implements normalisation and validation for every custom
// field type. All input channels (WebUI, REST API, imports, templates) use it.
package fields

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"assetkit/internal/model"
)

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

var macPattern = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

// ValidKey reports whether s is a valid API key for a field or asset type.
func ValidKey(s string) bool { return keyPattern.MatchString(s) }

// Problem is a single validation issue.
type Problem struct {
	Key     string `json:"field,omitempty"`
	Column  string `json:"column,omitempty"`
	Message string `json:"message"`
}

func (p Problem) String() string {
	if p.Column != "" {
		return p.Key + "." + p.Column + ": " + p.Message
	}
	if p.Key != "" {
		return p.Key + ": " + p.Message
	}
	return p.Message
}

// ---------- validation config helpers ----------

func cfgNum(v map[string]any, key string) (float64, bool) {
	if v == nil {
		return 0, false
	}
	raw, ok := v[key]
	if !ok {
		return 0, false
	}
	switch n := raw.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	}
	return 0, false
}

func cfgStr(v map[string]any, key string) (string, bool) {
	if v == nil {
		return "", false
	}
	raw, ok := v[key]
	if !ok {
		return "", false
	}
	s, ok := raw.(string)
	return s, ok
}

func cfgBool(v map[string]any, key string) bool {
	if v == nil {
		return false
	}
	b, ok := v[key].(bool)
	return ok && b
}

func cfgStrings(v map[string]any, key string) []string {
	if v == nil {
		return nil
	}
	raw, ok := v[key]
	if !ok {
		return nil
	}
	var out []string
	switch list := raw.(type) {
	case []string:
		return list
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case string:
		if list != "" {
			out = append(out, list)
		}
	}
	return out
}

// ---------- normalisation ----------

// Normalize converts raw JSON input into the canonical representation of the
// field type and validates it. assetID may be empty when the asset does not
// exist yet (only relevant for attachment ownership checks).
func Normalize(ctx context.Context, q Querier, f *model.CustomField, raw any, assetID string) (any, []Problem) {
	if raw == nil {
		return nil, nil
	}
	switch f.Type {
	case model.TypeText, model.TypeTextarea:
		return normalizeString(f, raw)
	case model.TypeInteger:
		return normalizeInteger(f, raw)
	case model.TypeDecimal:
		return normalizeDecimal(f, raw)
	case model.TypeBoolean:
		return normalizeBool(f, raw)
	case model.TypeDate:
		return normalizeDate(f, raw)
	case model.TypeDatetime:
		return normalizeDatetime(f, raw)
	case model.TypeSelect:
		return normalizeSelect(f, raw)
	case model.TypeMultiselect:
		return normalizeMultiselect(f, raw)
	case model.TypeURL:
		return normalizeURL(f, raw)
	case model.TypeIP:
		return normalizeIP(f, raw)
	case model.TypeMAC:
		return normalizeMAC(f, raw)
	case model.TypeJSON:
		return raw, nil
	case model.TypeAssetRef:
		return normalizeAssetRef(ctx, q, f, raw)
	case model.TypeAssetRefs:
		return normalizeAssetRefs(ctx, q, f, raw)
	case model.TypeTable:
		return normalizeTable(ctx, q, f, raw)
	case model.TypeAttachment:
		return normalizeAttachments(ctx, q, f, raw, assetID)
	}
	return nil, []Problem{{Message: "unsupported field type " + f.Type}}
}

func asString(raw any) (string, bool) {
	switch v := raw.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(v), true
	}
	return "", false
}

func normalizeString(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		if alt, ok2 := asString(raw); ok2 {
			s = alt
		} else {
			return nil, []Problem{{Key: f.Key, Message: "must be a string"}}
		}
	}
	var problems []Problem
	if min, ok := cfgNum(f.Validation, "min_length"); ok && float64(len([]rune(s))) < min {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must be at least %d characters", int(min))})
	}
	if max, ok := cfgNum(f.Validation, "max_length"); ok && float64(len([]rune(s))) > max {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must be at most %d characters", int(max))})
	}
	if pattern, ok := cfgStr(f.Validation, "regex"); ok && pattern != "" {
		if re, err := regexp.Compile(pattern); err == nil && !re.MatchString(s) {
			problems = append(problems, Problem{Key: f.Key, Message: "does not match the required pattern"})
		}
	}
	return s, problems
}

func normalizeInteger(f *model.CustomField, raw any) (any, []Problem) {
	var n int64
	switch v := raw.(type) {
	case json.Number:
		i, err := v.Int64()
		if err != nil {
			return nil, []Problem{{Key: f.Key, Message: "must be an integer"}}
		}
		n = i
	case float64:
		if v != math.Trunc(v) {
			return nil, []Problem{{Key: f.Key, Message: "must be an integer"}}
		}
		n = int64(v)
	case int:
		n = int64(v)
	case int64:
		n = v
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return nil, []Problem{{Key: f.Key, Message: "must be an integer"}}
		}
		n = i
	case bool:
		return nil, []Problem{{Key: f.Key, Message: "must be an integer"}}
	default:
		return nil, []Problem{{Key: f.Key, Message: "must be an integer"}}
	}
	var problems []Problem
	if min, ok := cfgNum(f.Validation, "min"); ok && float64(n) < min {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must be greater than or equal to %v", trimNum(min))})
	}
	if max, ok := cfgNum(f.Validation, "max"); ok && float64(n) > max {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must be less than or equal to %v", trimNum(max))})
	}
	return n, problems
}

func normalizeDecimal(f *model.CustomField, raw any) (any, []Problem) {
	var n float64
	switch v := raw.(type) {
	case json.Number:
		fv, err := v.Float64()
		if err != nil {
			return nil, []Problem{{Key: f.Key, Message: "must be a number"}}
		}
		n = fv
	case float64:
		n = v
	case int:
		n = float64(v)
	case int64:
		n = float64(v)
	case string:
		fv, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return nil, []Problem{{Key: f.Key, Message: "must be a number"}}
		}
		n = fv
	default:
		return nil, []Problem{{Key: f.Key, Message: "must be a number"}}
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return nil, []Problem{{Key: f.Key, Message: "must be a finite number"}}
	}
	var problems []Problem
	if min, ok := cfgNum(f.Validation, "min"); ok && n < min {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must be greater than or equal to %v", trimNum(min))})
	}
	if max, ok := cfgNum(f.Validation, "max"); ok && n > max {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must be less than or equal to %v", trimNum(max))})
	}
	if dec, ok := cfgNum(f.Validation, "decimals"); ok {
		limit := int(dec)
		if limit >= 0 {
			if decimalsOf(n) > limit {
				problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must have at most %d decimal places", limit)})
			}
		}
	}
	return n, problems
}

func decimalsOf(n float64) int {
	s := strconv.FormatFloat(n, 'f', -1, 64)
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return len(s) - i - 1
	}
	return 0
}

func trimNum(f float64) string {
	if f == math.Trunc(f) {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func normalizeBool(f *model.CustomField, raw any) (any, []Problem) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes", "ja":
			return true, nil
		case "false", "0", "no", "nein":
			return false, nil
		}
	case json.Number:
		if v.String() == "1" {
			return true, nil
		}
		if v.String() == "0" {
			return false, nil
		}
	case float64:
		if v == 1 {
			return true, nil
		}
		if v == 0 {
			return false, nil
		}
	}
	return nil, []Problem{{Key: f.Key, Message: "must be a boolean"}}
}

func normalizeDate(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be a date string (YYYY-MM-DD)"}}
	}
	s = strings.TrimSpace(s)
	t, err := parseDate(s)
	if err != nil {
		return nil, []Problem{{Key: f.Key, Message: "must be a valid date (YYYY-MM-DD)"}}
	}
	var problems []Problem
	if min, ok := cfgStr(f.Validation, "min"); ok && min != "" {
		if mt, err := parseDate(min); err == nil && t.Before(mt) {
			problems = append(problems, Problem{Key: f.Key, Message: "must not be before " + min})
		}
	}
	if max, ok := cfgStr(f.Validation, "max"); ok && max != "" {
		if mt, err := parseDate(max); err == nil && t.After(mt) {
			problems = append(problems, Problem{Key: f.Key, Message: "must not be after " + max})
		}
	}
	return t.Format("2006-01-02"), problems
}

func parseDate(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date")
}

func normalizeDatetime(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be a datetime string"}}
	}
	s = strings.TrimSpace(s)
	t, err := parseDatetime(s)
	if err != nil {
		return nil, []Problem{{Key: f.Key, Message: "must be a valid ISO 8601 timestamp"}}
	}
	var problems []Problem
	if min, ok := cfgStr(f.Validation, "min"); ok && min != "" {
		if mt, err := parseDatetime(min); err == nil && t.Before(mt) {
			problems = append(problems, Problem{Key: f.Key, Message: "must not be before " + min})
		}
	}
	if max, ok := cfgStr(f.Validation, "max"); ok && max != "" {
		if mt, err := parseDatetime(max); err == nil && t.After(mt) {
			problems = append(problems, Problem{Key: f.Key, Message: "must not be after " + max})
		}
	}
	return t.UTC().Format(time.RFC3339), problems
}

func parseDatetime(s string) (time.Time, error) {
	layouts := []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid datetime")
}

func normalizeSelect(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be a string"}}
	}
	options := cfgStrings(f.Validation, "options")
	if len(options) > 0 && !containsString(options, s) {
		return nil, []Problem{{Key: f.Key, Message: "must be one of: " + strings.Join(options, ", ")}}
	}
	return s, nil
}

func normalizeMultiselect(f *model.CustomField, raw any) (any, []Problem) {
	var items []string
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, []Problem{{Key: f.Key, Message: "must be a list of strings"}}
			}
			items = append(items, s)
		}
	case []string:
		items = append(items, v...)
	case string:
		if v != "" {
			items = append(items, v)
		}
	default:
		return nil, []Problem{{Key: f.Key, Message: "must be a list of strings"}}
	}
	options := cfgStrings(f.Validation, "options")
	var problems []Problem
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, s := range items {
		if seen[s] {
			continue
		}
		seen[s] = true
		if len(options) > 0 && !containsString(options, s) {
			problems = append(problems, Problem{Key: f.Key, Message: "invalid option " + s})
			continue
		}
		out = append(out, s)
	}
	if max, ok := cfgNum(f.Validation, "max_items"); ok && float64(len(out)) > max {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must contain at most %d values", int(max))})
	}
	return out, problems
}

func normalizeURL(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be a URL string"}}
	}
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, []Problem{{Key: f.Key, Message: "must be a valid absolute URL"}}
	}
	allowed := cfgStrings(f.Validation, "schemes")
	if len(allowed) == 0 {
		allowed = []string{"http", "https"}
	}
	if !containsString(allowed, strings.ToLower(u.Scheme)) {
		return nil, []Problem{{Key: f.Key, Message: "URL scheme must be one of: " + strings.Join(allowed, ", ")}}
	}
	return s, nil
}

func normalizeIP(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be an IP address string"}}
	}
	s = strings.TrimSpace(s)
	ip := net.ParseIP(s)
	if ip == nil {
		return nil, []Problem{{Key: f.Key, Message: "must be a valid IPv4 or IPv6 address"}}
	}
	version, _ := cfgStr(f.Validation, "version")
	switch version {
	case "ipv4":
		if ip.To4() == nil {
			return nil, []Problem{{Key: f.Key, Message: "must be an IPv4 address"}}
		}
	case "ipv6":
		if ip.To4() != nil {
			return nil, []Problem{{Key: f.Key, Message: "must be an IPv6 address"}}
		}
	}
	return ip.String(), nil
}

func normalizeMAC(f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be a MAC address string"}}
	}
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", ":")
	if !macPattern.MatchString(s) {
		return nil, []Problem{{Key: f.Key, Message: "must be a valid MAC address (AA:BB:CC:DD:EE:FF)"}}
	}
	return s, nil
}

func normalizeAssetRef(ctx context.Context, q Querier, f *model.CustomField, raw any) (any, []Problem) {
	s, ok := raw.(string)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be an asset UUID"}}
	}
	s = strings.TrimSpace(s)
	if !looksLikeUUID(s) {
		return nil, []Problem{{Key: f.Key, Message: "must be a valid asset UUID"}}
	}
	if q != nil {
		var typeKey string
		err := q.QueryRowContext(ctx, `SELECT t.key FROM assets a JOIN asset_types t ON t.id = a.asset_type_id WHERE a.id = ?`, s).Scan(&typeKey)
		if err == sql.ErrNoRows {
			return nil, []Problem{{Key: f.Key, Message: "referenced asset does not exist"}}
		}
		if err != nil {
			return nil, []Problem{{Key: f.Key, Message: "could not verify referenced asset: " + err.Error()}}
		}
		if allowed := cfgStrings(f.Validation, "allowed_asset_types"); len(allowed) > 0 && !containsString(allowed, typeKey) {
			return nil, []Problem{{Key: f.Key, Message: "referenced asset type " + typeKey + " is not allowed"}}
		}
	}
	return s, nil
}

func normalizeAssetRefs(ctx context.Context, q Querier, f *model.CustomField, raw any) (any, []Problem) {
	var items []string
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, []Problem{{Key: f.Key, Message: "must be a list of asset UUIDs"}}
			}
			items = append(items, s)
		}
	case []string:
		items = append(items, v...)
	case string:
		if v != "" {
			items = append(items, v)
		}
	default:
		return nil, []Problem{{Key: f.Key, Message: "must be a list of asset UUIDs"}}
	}
	var problems []Problem
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, s := range items {
		if seen[s] {
			continue
		}
		seen[s] = true
		if !looksLikeUUID(s) {
			problems = append(problems, Problem{Key: f.Key, Message: "invalid asset UUID " + s})
			continue
		}
		if q != nil {
			var typeKey string
			err := q.QueryRowContext(ctx, `SELECT t.key FROM assets a JOIN asset_types t ON t.id = a.asset_type_id WHERE a.id = ?`, s).Scan(&typeKey)
			if err == sql.ErrNoRows {
				problems = append(problems, Problem{Key: f.Key, Message: "referenced asset " + s + " does not exist"})
				continue
			}
			if err != nil {
				problems = append(problems, Problem{Key: f.Key, Message: "could not verify referenced asset"})
				continue
			}
			if allowed := cfgStrings(f.Validation, "allowed_asset_types"); len(allowed) > 0 && !containsString(allowed, typeKey) {
				problems = append(problems, Problem{Key: f.Key, Message: "referenced asset type " + typeKey + " is not allowed"})
				continue
			}
		}
		out = append(out, s)
	}
	if max, ok := cfgNum(f.Validation, "max_items"); ok && float64(len(out)) > max {
		problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("must contain at most %d references", int(max))})
	}
	return out, problems
}

func normalizeAttachments(ctx context.Context, q Querier, f *model.CustomField, raw any, assetID string) (any, []Problem) {
	var ids []string
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, []Problem{{Key: f.Key, Message: "must be a list of attachment IDs"}}
			}
			ids = append(ids, s)
		}
	case []string:
		ids = append(ids, v...)
	case string:
		if v != "" {
			ids = append(ids, v)
		}
	default:
		return nil, []Problem{{Key: f.Key, Message: "must be a list of attachment IDs"}}
	}
	var problems []Problem
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		var owner, fileField string
		err := q.QueryRowContext(ctx, `SELECT asset_id, COALESCE(field_id, '') FROM attachments WHERE id = ?`, id).Scan(&owner, &fileField)
		if err == sql.ErrNoRows {
			problems = append(problems, Problem{Key: f.Key, Message: "attachment " + id + " does not exist"})
			continue
		}
		if err != nil {
			problems = append(problems, Problem{Key: f.Key, Message: "could not verify attachment"})
			continue
		}
		if assetID != "" && owner != assetID {
			problems = append(problems, Problem{Key: f.Key, Message: "attachment belongs to another asset"})
			continue
		}
		if fileField != "" && fileField != f.ID {
			problems = append(problems, Problem{Key: f.Key, Message: "attachment belongs to another field"})
			continue
		}
		out = append(out, id)
	}
	return out, problems
}

func normalizeTable(ctx context.Context, q Querier, f *model.CustomField, raw any) (any, []Problem) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: "must be a list of row objects"}}
	}
	if len(f.TableColumns) == 0 {
		return nil, []Problem{{Key: f.Key, Message: "table field has no column definitions"}}
	}
	var problems []Problem
	out := make([]map[string]any, 0, len(rows))
	for i, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("row %d must be an object", i+1)})
			continue
		}
		canonical := map[string]any{}
		empty := true
		for _, col := range f.TableColumns {
			value, present := row[col.Key]
			if !present || value == nil {
				if col.Required {
					problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: fmt.Sprintf("row %d: value is required", i+1)})
				}
				continue
			}
			spec := columnField(f.Key, col)
			norm, probs := Normalize(ctx, q, spec, value, "")
			for _, p := range probs {
				problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: fmt.Sprintf("row %d: %s", i+1, strings.TrimPrefix(p.Message, col.Key+": "))})
			}
			if len(probs) == 0 && !IsEmpty(norm) {
				empty = false
			}
			canonical[col.Key] = norm
		}
		for key := range row {
			if !hasColumn(f.TableColumns, key) {
				problems = append(problems, Problem{Key: f.Key, Message: fmt.Sprintf("row %d: unknown column %q", i+1, key)})
			}
		}
		if empty {
			continue
		}
		out = append(out, canonical)
	}
	return out, problems
}

func columnField(parent string, col model.TableColumn) *model.CustomField {
	return &model.CustomField{
		Key:        parent + "." + col.Key,
		Label:      col.Label,
		Type:       col.Type,
		Validation: col.Validation,
	}
}

func hasColumn(cols []model.TableColumn, key string) bool {
	for _, c := range cols {
		if c.Key == key {
			return true
		}
	}
	return false
}

// ---------- helpers ----------

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return false
			}
		}
	}
	return true
}

// IsEmpty reports whether a canonical value counts as "no value" for required
// field checks.
func IsEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []string:
		return len(x) == 0
	case []any:
		return len(x) == 0
	case []map[string]any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// MarshalCanonical serialises a canonical value for database storage.
func MarshalCanonical(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ---------- definition validation ----------

// ValidateDefinition checks a custom field definition for consistency. q may be
// nil when database-backed checks should be skipped.
func ValidateDefinition(ctx context.Context, q Querier, f *model.CustomField) []Problem {
	var problems []Problem
	if !ValidKey(f.Key) {
		problems = append(problems, Problem{Key: f.Key, Message: "key must match ^[a-z][a-z0-9_]*$"})
	}
	if strings.TrimSpace(f.Label) == "" {
		problems = append(problems, Problem{Key: f.Key, Message: "label is required"})
	}
	if !model.IsValidFieldType(f.Type) {
		problems = append(problems, Problem{Key: f.Key, Message: "unsupported field type " + f.Type})
		return problems
	}
	problems = append(problems, validateRules(f)...)
	if f.Type == model.TypeTable {
		if len(f.TableColumns) == 0 {
			problems = append(problems, Problem{Key: f.Key, Message: "table fields require at least one column"})
		}
		seen := map[string]bool{}
		for _, col := range f.TableColumns {
			if !ValidKey(col.Key) {
				problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: "column key must match ^[a-z][a-z0-9_]*$"})
			}
			if seen[col.Key] {
				problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: "duplicate column key"})
			}
			seen[col.Key] = true
			if strings.TrimSpace(col.Label) == "" {
				problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: "column label is required"})
			}
			if !model.IsValidColumnType(col.Type) {
				problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: "unsupported column type " + col.Type})
			}
			if (col.Type == model.TypeSelect || col.Type == model.TypeMultiselect) && len(cfgStrings(col.Validation, "options")) == 0 {
				problems = append(problems, Problem{Key: f.Key, Column: col.Key, Message: "select columns require options"})
			}
		}
	}
	if f.Type == model.TypeAssetRef || f.Type == model.TypeAssetRefs {
		if q != nil {
			for _, key := range cfgStrings(f.Validation, "allowed_asset_types") {
				var exists int
				if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_types WHERE key = ?`, key).Scan(&exists); err != nil || exists == 0 {
					problems = append(problems, Problem{Key: f.Key, Message: "unknown asset type in allowed_asset_types: " + key})
				}
			}
		}
	}
	if f.DefaultValue != nil && len(f.DefaultValue) > 0 && string(f.DefaultValue) != "null" {
		var raw any
		dec := json.NewDecoder(strings.NewReader(string(f.DefaultValue)))
		dec.UseNumber()
		if err := dec.Decode(&raw); err != nil {
			problems = append(problems, Problem{Key: f.Key, Message: "default value is not valid JSON"})
		} else {
			if _, probs := Normalize(ctx, q, f, raw, ""); len(probs) > 0 {
				for _, p := range probs {
					problems = append(problems, Problem{Key: f.Key, Message: "default value: " + p.Message})
				}
			}
		}
	}
	return problems
}

func validateRules(f *model.CustomField) []Problem {
	var problems []Problem
	checkRange := func(minKey, maxKey string) {
		min, hasMin := cfgNum(f.Validation, minKey)
		max, hasMax := cfgNum(f.Validation, maxKey)
		if hasMin && hasMax && min > max {
			problems = append(problems, Problem{Key: f.Key, Message: minKey + " must not be greater than " + maxKey})
		}
	}
	switch f.Type {
	case model.TypeText, model.TypeTextarea:
		checkRange("min_length", "max_length")
		if pattern, ok := cfgStr(f.Validation, "regex"); ok && pattern != "" {
			if _, err := regexp.Compile(pattern); err != nil {
				problems = append(problems, Problem{Key: f.Key, Message: "regex is not valid: " + err.Error()})
			}
		}
	case model.TypeInteger, model.TypeDecimal:
		checkRange("min", "max")
	case model.TypeDate:
		minStr, _ := cfgStr(f.Validation, "min")
		maxStr, _ := cfgStr(f.Validation, "max")
		if minStr != "" {
			if _, err := parseDate(minStr); err != nil {
				problems = append(problems, Problem{Key: f.Key, Message: "min is not a valid date"})
			}
		}
		if maxStr != "" {
			if _, err := parseDate(maxStr); err != nil {
				problems = append(problems, Problem{Key: f.Key, Message: "max is not a valid date"})
			}
		}
	case model.TypeDatetime:
		minStr, _ := cfgStr(f.Validation, "min")
		maxStr, _ := cfgStr(f.Validation, "max")
		if minStr != "" {
			if _, err := parseDatetime(minStr); err != nil {
				problems = append(problems, Problem{Key: f.Key, Message: "min is not a valid datetime"})
			}
		}
		if maxStr != "" {
			if _, err := parseDatetime(maxStr); err != nil {
				problems = append(problems, Problem{Key: f.Key, Message: "max is not a valid datetime"})
			}
		}
	case model.TypeSelect, model.TypeMultiselect:
		options := cfgStrings(f.Validation, "options")
		if len(options) == 0 {
			problems = append(problems, Problem{Key: f.Key, Message: "select fields require at least one option"})
		}
		seen := map[string]bool{}
		for _, o := range options {
			if strings.TrimSpace(o) == "" {
				problems = append(problems, Problem{Key: f.Key, Message: "options must not be empty"})
			}
			if seen[o] {
				problems = append(problems, Problem{Key: f.Key, Message: "duplicate option " + o})
			}
			seen[o] = true
		}
	}
	return problems
}
