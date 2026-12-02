package fields

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"assetkit/internal/model"
)

// ConvertValue converts a stored canonical value from its current field type to
// a new type. Only unambiguous, lossless conversions are supported. When the
// conversion is not possible the returned problems explain why.
func ConvertValue(ctx context.Context, q Querier, f *model.CustomField, newType string, raw string) (any, []Problem) {
	if f.Type == newType {
		var v any
		if err := decodeNumberJSON(raw, &v); err != nil {
			return nil, []Problem{{Key: f.Key, Message: "stored value is not valid JSON"}}
		}
		return v, nil
	}
	var value any
	if err := decodeNumberJSON(raw, &value); err != nil {
		return nil, []Problem{{Key: f.Key, Message: "stored value is not valid JSON"}}
	}
	target := &model.CustomField{Key: f.Key, Type: newType, Validation: f.Validation, TableColumns: f.TableColumns}
	converted, ok := convertRaw(value, f.Type, newType)
	if !ok {
		return nil, []Problem{{Key: f.Key, Message: fmt.Sprintf("cannot convert %s to %s without data loss", f.Type, newType)}}
	}
	norm, probs := Normalize(ctx, q, target, converted, "")
	if len(probs) > 0 {
		return nil, probs
	}
	return norm, nil
}

func decodeNumberJSON(raw string, dst *any) error {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(dst)
}

func convertRaw(value any, from, to string) (any, bool) {
	textFamily := func(t string) bool {
		switch t {
		case model.TypeText, model.TypeTextarea, model.TypeURL, model.TypeIP, model.TypeMAC, model.TypeSelect:
			return true
		}
		return false
	}
	if value == nil {
		return nil, true
	}
	if textFamily(to) {
		switch from {
		case model.TypeText, model.TypeTextarea, model.TypeURL, model.TypeIP, model.TypeMAC, model.TypeSelect:
			s, ok := scalarString(value)
			return s, ok
		case model.TypeInteger, model.TypeDecimal:
			s, ok := scalarString(value)
			return s, ok
		case model.TypeBoolean:
			b, ok := value.(bool)
			if !ok {
				return nil, false
			}
			return strconv.FormatBool(b), true
		case model.TypeDate, model.TypeDatetime:
			s, ok := value.(string)
			return s, ok
		}
		return nil, false
	}
	switch to {
	case model.TypeInteger:
		switch from {
		case model.TypeDecimal:
			n, ok := toFloat(value)
			if !ok || n != float64(int64(n)) {
				return nil, false
			}
			return int64(n), true
		case model.TypeText, model.TypeTextarea:
			s, ok := value.(string)
			if !ok {
				return nil, false
			}
			n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			return n, err == nil
		}
	case model.TypeDecimal:
		switch from {
		case model.TypeInteger:
			n, ok := toFloat(value)
			return n, ok
		case model.TypeText, model.TypeTextarea:
			s, ok := value.(string)
			if !ok {
				return nil, false
			}
			n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			return n, err == nil
		}
	case model.TypeBoolean:
		switch from {
		case model.TypeText, model.TypeTextarea:
			s, ok := value.(string)
			if !ok {
				return nil, false
			}
			switch strings.ToLower(s) {
			case "true":
				return true, true
			case "false":
				return false, true
			}
		}
	case model.TypeDate, model.TypeDatetime:
		switch from {
		case model.TypeDate, model.TypeDatetime, model.TypeText, model.TypeTextarea:
			s, ok := value.(string)
			if !ok {
				return nil, false
			}
			if to == model.TypeDatetime && len(s) == 10 {
				return s + "T00:00:00Z", true
			}
			if to == model.TypeDate && len(s) >= 10 {
				return s[:10], true
			}
			return s, true
		}
	case model.TypeJSON:
		// Every JSON value is a valid JSON value.
		return value, true
	}
	return nil, false
}

func scalarString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case int:
		return strconv.Itoa(x), true
	}
	return "", false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	return 0, false
}
