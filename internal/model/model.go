// Package model contains the core data structures shared by store, API and
// template handling.
package model

import (
	"encoding/json"
	"time"
)

// Field type identifiers used by custom field definitions.
const (
	TypeText        = "text"
	TypeTextarea    = "textarea"
	TypeInteger     = "integer"
	TypeDecimal     = "decimal"
	TypeBoolean     = "boolean"
	TypeDate        = "date"
	TypeDatetime    = "datetime"
	TypeSelect      = "select"
	TypeMultiselect = "multiselect"
	TypeURL         = "url"
	TypeIP          = "ip"
	TypeMAC         = "mac"
	TypeJSON        = "json"
	TypeAssetRef    = "asset_ref"
	TypeAssetRefs   = "asset_refs"
	TypeTable       = "table"
	TypeAttachment  = "attachment"
)

// FieldTypes lists every supported custom field type.
var FieldTypes = []string{
	TypeText, TypeTextarea, TypeInteger, TypeDecimal, TypeBoolean, TypeDate,
	TypeDatetime, TypeSelect, TypeMultiselect, TypeURL, TypeIP, TypeMAC,
	TypeJSON, TypeAssetRef, TypeAssetRefs, TypeTable, TypeAttachment,
}

// IsValidFieldType reports whether t is a supported custom field type.
func IsValidFieldType(t string) bool {
	for _, v := range FieldTypes {
		if v == t {
			return true
		}
	}
	return false
}

// TableColumnTypes lists the types allowed inside a Table field.
var TableColumnTypes = []string{
	TypeText, TypeTextarea, TypeInteger, TypeDecimal, TypeBoolean, TypeDate,
	TypeSelect, TypeAssetRef,
}

// IsValidColumnType reports whether t is allowed for table columns.
func IsValidColumnType(t string) bool {
	for _, v := range TableColumnTypes {
		if v == t {
			return true
		}
	}
	return false
}

// TableColumn is a single column definition of a Table custom field.
type TableColumn struct {
	Key        string         `json:"key"`
	Label      string         `json:"label"`
	Type       string         `json:"type"`
	Required   bool           `json:"required"`
	Validation map[string]any `json:"validation,omitempty"`
}

// CustomField is a globally defined field that can be assigned to asset types.
type CustomField struct {
	ID             string          `json:"id"`
	Key            string          `json:"key"`
	Label          string          `json:"label"`
	Type           string          `json:"type"`
	Description    string          `json:"description"`
	HelpText       string          `json:"help_text"`
	DefaultValue   json.RawMessage `json:"default_value,omitempty"`
	Unit           string          `json:"unit"`
	Validation     map[string]any  `json:"validation"`
	TableColumns   []TableColumn   `json:"columns,omitempty"`
	HistoryEnabled bool            `json:"history_enabled"`
	Position       int             `json:"position"`
	CreatedAt      string          `json:"created_at"`
	UpdatedAt      string          `json:"updated_at"`
	UsageCount     int             `json:"usage_count,omitempty"`
}

// AssetTypeField is the assignment of a custom field to an asset type. It
// carries the render metadata (table columns, validation rules) so clients can
// render dynamic forms from this response alone.
type AssetTypeField struct {
	FieldID        string         `json:"field_id"`
	Key            string         `json:"key"`
	Label          string         `json:"label"`
	Type           string         `json:"type"`
	Required       bool           `json:"required"`
	Position       int            `json:"position"`
	Unit           string         `json:"unit,omitempty"`
	HelpText       string         `json:"help_text,omitempty"`
	Description    string         `json:"description,omitempty"`
	HistoryEnabled bool           `json:"history_enabled"`
	Validation     map[string]any `json:"validation,omitempty"`
	Columns        []TableColumn  `json:"columns,omitempty"`
}

// AssetType groups assets and defines which custom fields they use.
type AssetType struct {
	ID          string           `json:"id"`
	Key         string           `json:"key"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Icon        string           `json:"icon"`
	Position    int              `json:"position"`
	CreatedAt   string           `json:"created_at"`
	UpdatedAt   string           `json:"updated_at"`
	FieldCount  int              `json:"field_count"`
	AssetCount  int              `json:"asset_count"`
	Fields      []AssetTypeField `json:"fields,omitempty"`
}

// ExternalIdentifier links an asset to an identifier in an external system.
type ExternalIdentifier struct {
	ID         string `json:"id,omitempty"`
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	CreatedAt  string `json:"created_at,omitempty"`
}

// Tag is a free-form label attached to assets.
type Tag struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"created_at,omitempty"`
	AssetCount int    `json:"asset_count,omitempty"`
}

// AssetStatus is a configurable asset status.
type AssetStatus struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Color string `json:"color,omitempty"`
}

// Asset is the fixed core record; all dynamic data lives in Fields.
type Asset struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	AssetTypeID     string               `json:"asset_type_id"`
	AssetTypeKey    string               `json:"asset_type"`
	AssetTypeName   string               `json:"asset_type_name,omitempty"`
	Description     string               `json:"description"`
	Status          string               `json:"status"`
	Tags            []string             `json:"tags"`
	Fields          map[string]any       `json:"fields"`
	ExternalIDs     []ExternalIdentifier `json:"external_identifiers"`
	CreatedAt       string               `json:"created_at"`
	UpdatedAt       string               `json:"updated_at"`
	LastInventoryAt *string              `json:"last_inventory_at,omitempty"`
	InventorySource *string              `json:"inventory_source,omitempty"`
	AttachmentCount int                  `json:"attachment_count,omitempty"`
}

// AssetFieldSpec describes a field available for one asset type.
type AssetFieldSpec struct {
	Field    CustomField
	Required bool
	Position int
}

// Attachment metadata for a stored file.
type Attachment struct {
	ID        string `json:"id"`
	AssetID   string `json:"asset_id"`
	FieldID   string `json:"field_id,omitempty"`
	FieldKey  string `json:"field_key,omitempty"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	Mime      string `json:"mime"`
	CreatedAt string `json:"created_at"`
	CreatedBy string `json:"created_by"`
	URL       string `json:"download_url,omitempty"`
}

// HistoryEntry is a single field level change record.
type HistoryEntry struct {
	ID         int64   `json:"id"`
	AssetID    string  `json:"asset_id"`
	FieldKey   string  `json:"field"`
	FieldLabel string  `json:"label"`
	OldValue   *string `json:"old_value"`
	NewValue   *string `json:"new_value"`
	ChangedAt  string  `json:"changed_at"`
	ActorID    *string `json:"actor_id,omitempty"`
	ActorName  string  `json:"actor"`
	ActorType  string  `json:"actor_type"`
	Source     string  `json:"source,omitempty"`
	ChangeType string  `json:"change_type"`
}

// SavedView stores a reusable asset table configuration.
type SavedView struct {
	ID        string         `json:"id"`
	UserID    string         `json:"user_id,omitempty"`
	Name      string         `json:"name"`
	Config    map[string]any `json:"config"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

// Template is a declarative bundle of custom fields and asset types.
type Template struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Author         string          `json:"author"`
	Version        string          `json:"version"`
	FormatVersion  int             `json:"format_version"`
	Builtin        bool            `json:"builtin"`
	Content        json.RawMessage `json:"content,omitempty"`
	CreatedAt      string          `json:"created_at,omitempty"`
	UpdatedAt      string          `json:"updated_at,omitempty"`
	FieldCount     int             `json:"field_count,omitempty"`
	AssetTypeCount int             `json:"asset_type_count,omitempty"`
}

// User is an AssetKit account.
type User struct {
	ID          string  `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	Role        string  `json:"role"`
	Active      bool    `json:"active"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
	LastLoginAt *string `json:"last_login_at,omitempty"`
}

// APIToken is a hashed API credential belonging to a user.
type APIToken struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	UserID     string  `json:"user_id"`
	Username   string  `json:"username,omitempty"`
	Scope      string  `json:"scope"`
	Prefix     string  `json:"prefix"`
	CreatedAt  string  `json:"created_at"`
	ExpiresAt  *string `json:"expires_at,omitempty"`
	LastUsedAt *string `json:"last_used_at,omitempty"`
	Active     bool    `json:"active"`
}

// Page is a generic paginated response envelope.
type Page[T any] struct {
	Items   []T `json:"items"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Pages   int `json:"pages"`
}

// ParseTime parses a stored RFC3339 timestamp, returning zero on failure.
func ParseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
