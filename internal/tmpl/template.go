// Package tmpl defines the declarative AssetKit template format.
package tmpl

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"assetkit"
	"assetkit/internal/fields"
	"assetkit/internal/model"
)

// FormatVersion is the supported template format version.
const FormatVersion = 1

// Doc is a parsed template document.
type Doc struct {
	FormatVersion int        `json:"format_version"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Author        string     `json:"author"`
	Version       string     `json:"version"`
	CustomFields  []FieldDef `json:"custom_fields"`
	AssetTypes    []TypeDef  `json:"asset_types"`
}

// FieldDef declares a global custom field inside a template.
type FieldDef struct {
	Key            string              `json:"key"`
	Label          string              `json:"label"`
	Type           string              `json:"type"`
	Description    string              `json:"description,omitempty"`
	HelpText       string              `json:"help_text,omitempty"`
	Unit           string              `json:"unit,omitempty"`
	DefaultValue   json.RawMessage     `json:"default_value,omitempty"`
	Validation     map[string]any      `json:"validation,omitempty"`
	Columns        []model.TableColumn `json:"columns,omitempty"`
	HistoryEnabled *bool               `json:"history_enabled,omitempty"`
	Position       int                 `json:"position,omitempty"`
}

// FieldAssign assigns a global field to an asset type.
type FieldAssign struct {
	Field    string `json:"field"`
	Required bool   `json:"required"`
	Position int    `json:"position"`
}

// TypeDef declares an asset type inside a template.
type TypeDef struct {
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Icon        string        `json:"icon,omitempty"`
	Position    int           `json:"position,omitempty"`
	Fields      []FieldAssign `json:"fields"`
}

// Builtin is a template shipped with the binary.
type Builtin struct {
	ID  string
	Doc *Doc
	Raw []byte
}

// Parse decodes and validates a template document.
func Parse(data []byte) (*Doc, error) {
	var doc Doc
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid template JSON: %w", err)
	}
	if err := doc.Validate(); err != nil {
		return nil, err
	}
	return &doc, nil
}

// Validate performs structural checks that do not require database access.
func (d *Doc) Validate() error {
	if d.FormatVersion == 0 {
		d.FormatVersion = FormatVersion
	}
	if d.FormatVersion != FormatVersion {
		return fmt.Errorf("unsupported template format_version %d (supported: %d)", d.FormatVersion, FormatVersion)
	}
	if strings.TrimSpace(d.Name) == "" {
		return fmt.Errorf("template name is required")
	}
	seenFields := map[string]bool{}
	for i := range d.CustomFields {
		f := &d.CustomFields[i]
		if seenFields[f.Key] {
			return fmt.Errorf("duplicate custom field key %q", f.Key)
		}
		seenFields[f.Key] = true
		mf := f.Model()
		if probs := fields.ValidateDefinition(context.Background(), nil, mf); len(probs) > 0 {
			return fmt.Errorf("custom field %q: %s", f.Key, probs[0].Message)
		}
	}
	seenTypes := map[string]bool{}
	for i := range d.AssetTypes {
		t := &d.AssetTypes[i]
		if !fields.ValidKey(t.Key) {
			return fmt.Errorf("asset type key %q must match ^[a-z][a-z0-9_]*$", t.Key)
		}
		if seenTypes[t.Key] {
			return fmt.Errorf("duplicate asset type key %q", t.Key)
		}
		seenTypes[t.Key] = true
		if strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("asset type %q: name is required", t.Key)
		}
		seenAssign := map[string]bool{}
		for _, a := range t.Fields {
			if !seenFields[a.Field] {
				return fmt.Errorf("asset type %q references unknown custom field %q", t.Key, a.Field)
			}
			if seenAssign[a.Field] {
				return fmt.Errorf("asset type %q assigns field %q twice", t.Key, a.Field)
			}
			seenAssign[a.Field] = true
		}
	}
	return nil
}

// Model converts a template field definition into a model field.
func (f *FieldDef) Model() *model.CustomField {
	mf := &model.CustomField{
		Key:            f.Key,
		Label:          f.Label,
		Type:           f.Type,
		Description:    f.Description,
		HelpText:       f.HelpText,
		Unit:           f.Unit,
		DefaultValue:   f.DefaultValue,
		Validation:     f.Validation,
		TableColumns:   f.Columns,
		HistoryEnabled: true,
		Position:       f.Position,
	}
	if f.HistoryEnabled != nil {
		mf.HistoryEnabled = *f.HistoryEnabled
	}
	if mf.Validation == nil {
		mf.Validation = map[string]any{}
	}
	return mf
}

// FieldByKey returns the field definition with the given key.
func (d *Doc) FieldByKey(key string) *FieldDef {
	for i := range d.CustomFields {
		if d.CustomFields[i].Key == key {
			return &d.CustomFields[i]
		}
	}
	return nil
}

// TypeByKey returns the asset type definition with the given key.
func (d *Doc) TypeByKey(key string) *TypeDef {
	for i := range d.AssetTypes {
		if d.AssetTypes[i].Key == key {
			return &d.AssetTypes[i]
		}
	}
	return nil
}

// CanonicalDefinition returns a stable JSON representation of the parts of a
// field definition that must match for two definitions to be considered equal.
func CanonicalDefinition(f *model.CustomField) string {
	payload := map[string]any{
		"type":       f.Type,
		"label":      f.Label,
		"unit":       f.Unit,
		"validation": f.Validation,
		"columns":    f.TableColumns,
		"history":    f.HistoryEnabled,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Sprintf("%v", payload)
	}
	// Re-normalise through a generic value so map key ordering is stable.
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return string(b)
	}
	b, _ = json.Marshal(generic)
	return string(b)
}

// Builtins returns all embedded templates, parsed and validated.
func Builtins() ([]Builtin, error) {
	raw, err := assetkit.BuiltinTemplates()
	if err != nil {
		return nil, err
	}
	out := make([]Builtin, 0, len(raw))
	for _, item := range raw {
		doc, err := Parse(item.Data)
		if err != nil {
			return nil, fmt.Errorf("builtin template %s: %w", item.Name, err)
		}
		out = append(out, Builtin{ID: "builtin:" + item.Name, Doc: doc, Raw: item.Data})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Doc.Name < out[j].Doc.Name })
	return out, nil
}
