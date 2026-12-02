// API client and shared types for the AssetKit WebUI.

export type Role = "admin" | "editor" | "viewer";

export interface User {
  id: string;
  username: string;
  display_name: string;
  role: Role;
  active: boolean;
  created_at: string;
  updated_at: string;
  last_login_at?: string | null;
}

export interface TableColumn {
  key: string;
  label: string;
  type: string;
  required?: boolean;
  validation?: Record<string, unknown>;
}

export interface CustomField {
  id: string;
  key: string;
  label: string;
  type: string;
  description: string;
  help_text: string;
  default_value?: unknown;
  unit: string;
  validation: Record<string, unknown>;
  columns?: TableColumn[];
  history_enabled: boolean;
  position: number;
  created_at: string;
  updated_at: string;
  usage_count?: number;
}

export interface AssetTypeField {
  field_id: string;
  key: string;
  label: string;
  type: string;
  required: boolean;
  position: number;
  unit?: string;
  help_text?: string;
  description?: string;
  history_enabled?: boolean;
  validation?: Record<string, unknown>;
  columns?: TableColumn[];
}

export interface AssetType {
  id: string;
  key: string;
  name: string;
  description: string;
  icon: string;
  position: number;
  created_at: string;
  updated_at: string;
  field_count: number;
  asset_count: number;
  fields?: AssetTypeField[];
}

/**
 * Adds render metadata (table columns, validation rules) from the global
 * custom field definitions to asset type fields. The API already returns these
 * values; the merge keeps the UI working against older server builds.
 */
export function withFieldMetadata(type: AssetType, customFields: CustomField[]): AssetType {
  if (!type.fields || type.fields.length === 0) return type;
  const byKey = new Map(customFields.map((field) => [field.key, field]));
  return {
    ...type,
    fields: type.fields.map((field) => {
      const source = byKey.get(field.key);
      if (!source) return field;
      return {
        ...field,
        columns: field.columns && field.columns.length > 0 ? field.columns : source.columns,
        validation:
          field.validation && Object.keys(field.validation).length > 0 ? field.validation : source.validation,
      };
    }),
  };
}

export interface ExternalIdentifier {
  id?: string;
  source: string;
  external_id: string;
  created_at?: string;
}

export interface Asset {
  id: string;
  name: string;
  asset_type: string;
  asset_type_id?: string;
  asset_type_name?: string;
  description: string;
  status: string;
  tags: string[];
  fields: Record<string, unknown>;
  external_identifiers: ExternalIdentifier[];
  created_at: string;
  updated_at: string;
  last_inventory_at?: string | null;
  inventory_source?: string | null;
  attachment_count?: number;
}

export interface Attachment {
  id: string;
  asset_id: string;
  field_id?: string;
  field_key?: string;
  filename: string;
  size: number;
  mime: string;
  created_at: string;
  created_by: string;
  download_url?: string;
}

export interface HistoryEntry {
  id: number;
  asset_id: string;
  field: string;
  label: string;
  old_value: string | null;
  new_value: string | null;
  changed_at: string;
  actor: string;
  actor_type: string;
  source?: string;
  change_type: string;
}

export interface ReferenceInfo {
  asset_id: string;
  asset_name: string;
  asset_type: string;
  field: string;
  label: string;
  field_type: string;
}

export interface Tag {
  id: string;
  name: string;
  created_at?: string;
  asset_count?: number;
}

export interface SavedView {
  id: string;
  user_id?: string;
  name: string;
  config: ViewConfig;
  created_at: string;
  updated_at: string;
}

export interface ViewFilter {
  field: string;
  op: string;
  value?: unknown;
}

export interface ViewConfig {
  columns?: string[];
  order?: string[];
  filters?: ViewFilter[];
  sort?: string;
  direction?: "asc" | "desc";
  per_page?: number;
  q?: string;
  type?: string;
  status?: string;
  tag?: string;
}

export interface TemplateSummary {
  id: string;
  name: string;
  description: string;
  author: string;
  version: string;
  format_version: number;
  builtin: boolean;
  field_count?: number;
  asset_type_count?: number;
  created_at?: string;
  updated_at?: string;
  content?: unknown;
}

export interface TemplateConflict {
  kind: string;
  key: string;
  message: string;
}

export interface TemplateReport {
  template: string;
  created_fields: string[];
  reused_fields: string[];
  overwritten_fields: string[];
  skipped_fields: string[];
  created_asset_types: string[];
  reused_asset_types: string[];
  skipped_asset_types: string[];
  conflicts: TemplateConflict[];
}

export interface APIToken {
  id: string;
  name: string;
  user_id: string;
  username?: string;
  scope: "read" | "write" | "admin";
  prefix: string;
  created_at: string;
  expires_at?: string | null;
  last_used_at?: string | null;
  active: boolean;
}

export interface AssetStatus {
  key: string;
  label: string;
  color?: string;
}

export interface Settings {
  app_name: string;
  public_url: string;
  asset_statuses: AssetStatus[];
  setup_completed_at: string;
  version: string;
  data_dir: string;
  backups_directory: string;
  backup_enabled: boolean;
  backup_schedule: string;
  backup_retention: number;
  history_retention_days: number;
  max_upload_mb: number;
  request_limit_mb: number;
  session_hours: number;
}

export interface BackupInfo {
  name: string;
  size: number;
  modified: string;
  manifest: {
    format_version: number;
    app_version: string;
    schema_version: number;
    created_at: string;
    attachments: number;
  };
}

export interface Stats {
  counts: {
    assets: number;
    asset_types: number;
    custom_fields: number;
    tags: number;
    users: number;
    attachments: number;
    saved_views: number;
  };
  assets_by_type: { key: string; name: string; count: number }[];
  recently_updated: { id: string; name: string; asset_type: string; status: string; updated_at: string }[];
  recently_created: { id: string; name: string; asset_type: string; status: string; updated_at: string }[];
  recently_inventoried: { id: string; name: string; source: string; last_inventory_at: string }[];
  saved_views: SavedView[];
}

export interface Page<T> {
  items: T[];
  total: number;
  page: number;
  per_page: number;
  pages: number;
}

export interface Meta {
  name: string;
  version: string;
  setup_required: boolean;
  api_version: string;
}

export interface MeResponse {
  user: User;
  csrf_token: string;
  via: string;
  app_name: string;
  statuses: AssetStatus[];
  version: string;
}

export class ApiError extends Error {
  status: number;
  code: string;
  details: unknown;

  constructor(status: number, code: string, message: string, details?: unknown) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

function csrfToken(): string {
  const match = document.cookie.match(/(?:^|;\s*)assetkit_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : "";
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers || {});
  const method = (options.method || "GET").toUpperCase();
  if (options.body && !(options.body instanceof FormData) && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  if (method !== "GET" && method !== "HEAD") {
    const token = csrfToken();
    if (token) headers.set("X-CSRF-Token", token);
  }
  const response = await fetch(path.startsWith("/") ? path : `/api/v1/${path}`, {
    ...options,
    method,
    headers,
    credentials: "same-origin",
  });
  if (response.status === 204) return undefined as T;
  const contentType = response.headers.get("Content-Type") || "";
  const isJSON = contentType.includes("application/json");
  if (!response.ok) {
    let code = "error";
    let message = `Request failed with status ${response.status}`;
    let details: unknown;
    if (isJSON) {
      try {
        const body = await response.json();
        if (body?.error) {
          code = body.error.code || code;
          message = body.error.message || message;
          details = body.error.details;
        }
      } catch {
        /* ignore */
      }
    }
    if (response.status === 401) {
      window.dispatchEvent(new CustomEvent("assetkit:unauthorized"));
    }
    throw new ApiError(response.status, code, message, details);
  }
  if (!isJSON) return (await response.text()) as unknown as T;
  return (await response.json()) as T;
}

export function get<T>(path: string): Promise<T> {
  return api<T>(path);
}

export function post<T>(path: string, body?: unknown): Promise<T> {
  return api<T>(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });
}

export function patch<T>(path: string, body: unknown): Promise<T> {
  return api<T>(path, { method: "PATCH", body: JSON.stringify(body) });
}

export function put<T>(path: string, body: unknown): Promise<T> {
  return api<T>(path, { method: "PUT", body: JSON.stringify(body) });
}

export function del<T = void>(path: string): Promise<T> {
  return api<T>(path, { method: "DELETE" });
}

export function encodeFilters(filters: ViewFilter[]): string {
  return encodeURIComponent(JSON.stringify(filters));
}

export function assetQuery(config: ViewConfig, page: number, perPage: number): string {
  const params = new URLSearchParams();
  if (config.q) params.set("q", config.q);
  if (config.type) params.set("type", config.type);
  if (config.status) params.set("status", config.status);
  if (config.tag) params.set("tag", config.tag);
  if (config.filters && config.filters.length) params.set("filters", JSON.stringify(config.filters));
  if (config.sort) params.set("sort", config.sort);
  if (config.direction) params.set("order", config.direction);
  params.set("page", String(page));
  params.set("per_page", String(perPage));
  return `/api/v1/assets?${params.toString()}`;
}

export async function downloadFile(path: string, fallbackName: string): Promise<void> {
  const response = await fetch(path, { credentials: "same-origin" });
  if (!response.ok) {
    throw new ApiError(response.status, "download_failed", `Download failed with status ${response.status}`);
  }
  const blob = await response.blob();
  const disposition = response.headers.get("Content-Disposition") || "";
  const match = disposition.match(/filename="?([^";]+)"?/);
  const name = match ? match[1] : fallbackName;
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = name;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

export function formatDateTime(value?: string | null): string {
  if (!value) return "–";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function formatDate(value?: string | null): string {
  if (!value) return "–";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleDateString();
}

export function formatBytes(size: number): string {
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(1)} MB`;
}

export const FIELD_TYPE_LABELS: Record<string, string> = {
  text: "Text",
  textarea: "Textarea",
  integer: "Ganzzahl",
  decimal: "Dezimalzahl",
  boolean: "Wahr/Falsch",
  date: "Datum",
  datetime: "Datum und Uhrzeit",
  select: "Auswahl",
  multiselect: "Mehrfachauswahl",
  url: "URL",
  ip: "IP-Adresse",
  mac: "MAC-Adresse",
  json: "JSON",
  asset_ref: "Asset-Referenz",
  asset_refs: "Mehrere Asset-Referenzen",
  table: "Tabelle",
  attachment: "Dateianhang",
};

export const CORE_FIELD_LABELS: Record<string, string> = {
  name: "Name",
  asset_type: "Asset-Typ",
  status: "Status",
  description: "Beschreibung",
  tags: "Tags",
  created_at: "Erstellt",
  updated_at: "Aktualisiert",
  last_inventory_at: "Letzte Inventarisierung",
};

export const FILTER_OPS: { value: string; label: string; kinds: string[] }[] = [
  { value: "contains", label: "enthält", kinds: ["text", "textarea", "url", "ip", "mac", "json", "table", "select", "multiselect"] },
  { value: "eq", label: "entspricht", kinds: ["text", "textarea", "select", "integer", "decimal", "boolean", "date", "datetime", "url", "ip", "mac", "asset_type"] },
  { value: "neq", label: "entspricht nicht", kinds: ["text", "textarea", "select", "integer", "decimal", "boolean", "date", "datetime"] },
  { value: "gt", label: "größer als", kinds: ["integer", "decimal", "date", "datetime"] },
  { value: "gte", label: "größer/gleich", kinds: ["integer", "decimal", "date", "datetime"] },
  { value: "lt", label: "kleiner als", kinds: ["integer", "decimal", "date", "datetime"] },
  { value: "lte", label: "kleiner/gleich", kinds: ["integer", "decimal", "date", "datetime"] },
  { value: "between", label: "im Bereich", kinds: ["integer", "decimal", "date", "datetime"] },
  { value: "has", label: "enthält Eintrag", kinds: ["multiselect", "asset_ref", "asset_refs"] },
  { value: "is_empty", label: "ist leer", kinds: ["text", "textarea", "integer", "decimal", "boolean", "date", "datetime", "select", "multiselect", "url", "ip", "mac", "json", "asset_ref", "asset_refs", "table", "attachment"] },
  { value: "is_not_empty", label: "ist nicht leer", kinds: ["text", "textarea", "integer", "decimal", "boolean", "date", "datetime", "select", "multiselect", "url", "ip", "mac", "json", "asset_ref", "asset_refs", "table", "attachment"] },
];
