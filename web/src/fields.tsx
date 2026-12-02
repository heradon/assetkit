import React, { useEffect, useMemo, useState } from "react";
import {
  api,
  Asset,
  Attachment,
  CustomField,
  del,
  formatBytes,
  get,
  post,
  TableColumn,
} from "./api";
import { Badge, Field, Icon, Select, Textarea, TextInput, useToast } from "./ui";

/* ---------- asset picker ---------- */

function useAssetSearch(query: string) {
  const [items, setItems] = useState<Asset[]>([]);
  useEffect(() => {
    let cancel = false;
    const timer = window.setTimeout(() => {
      get<{ items: Asset[] }>(`/api/v1/assets?per_page=20&q=${encodeURIComponent(query)}`)
        .then((page) => {
          if (!cancel) setItems(page.items);
        })
        .catch(() => {
          if (!cancel) setItems([]);
        });
    }, 180);
    return () => {
      cancel = true;
      window.clearTimeout(timer);
    };
  }, [query]);
  return items;
}

function assetLabel(asset: Asset) {
  return `${asset.name} (${asset.asset_type_name || asset.asset_type})`;
}

export function AssetRefInput({
  value,
  onChange,
  multiple,
}: {
  value: unknown;
  onChange: (value: unknown) => void;
  multiple?: boolean;
}) {
  const [query, setQuery] = useState("");
  const [current, setCurrent] = useState<Asset | null>(null);
  const items = useAssetSearch(query);
  const ids = multiple ? (Array.isArray(value) ? (value as string[]) : []) : value ? [String(value)] : [];

  useEffect(() => {
    const id = ids[0];
    if (!id) {
      setCurrent(null);
      return;
    }
    get<Asset>(`/api/v1/assets/${id}`)
      .then(setCurrent)
      .catch(() => setCurrent(null));
  }, [value]);

  if (!multiple) {
    return (
      <div className="inline" style={{ width: "100%" }}>
        <Select
          value={value ? String(value) : ""}
          onChange={(e) => onChange(e.target.value || null)}
          style={{ flex: 1 }}
        >
          <option value="">– keine Auswahl –</option>
          {current ? <option value={current.id}>{assetLabel(current)}</option> : null}
          {items
            .filter((asset) => asset.id !== current?.id)
            .map((asset) => (
              <option key={asset.id} value={asset.id}>
                {assetLabel(asset)}
              </option>
            ))}
        </Select>
        <input
          className="input"
          style={{ maxWidth: 190 }}
          placeholder="Suchen…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      </div>
    );
  }

  return (
    <div className="row-gap" style={{ gap: 6 }}>
      <div className="inline">
        {ids.length === 0 ? <span className="muted small">Keine Referenzen</span> : null}
        {ids.map((id) => (
          <span key={id} className="badge">
            <AssetRefName id={id} />
            <button
              type="button"
              className="link-button"
              style={{ marginLeft: 4, color: "var(--danger)" }}
              onClick={() => onChange(ids.filter((x) => x !== id))}
            >
              ✕
            </button>
          </span>
        ))}
      </div>
      <div className="inline">
        <Select
          value=""
          onChange={(e) => {
            if (e.target.value && !ids.includes(e.target.value)) onChange([...ids, e.target.value]);
          }}
          style={{ flex: 1 }}
        >
          <option value="">– Asset hinzufügen –</option>
          {items.map((asset) => (
            <option key={asset.id} value={asset.id}>
              {assetLabel(asset)}
            </option>
          ))}
        </Select>
        <input
          className="input"
          style={{ maxWidth: 190 }}
          placeholder="Suchen…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      </div>
    </div>
  );
}

export function AssetRefName({ id }: { id: string }) {
  const [asset, setAsset] = useState<Asset | null>(null);
  useEffect(() => {
    let cancel = false;
    get<Asset>(`/api/v1/assets/${id}`)
      .then((a) => !cancel && setAsset(a))
      .catch(() => !cancel && setAsset(null));
    return () => {
      cancel = true;
    };
  }, [id]);
  if (!asset) return <span className="mono">{id.slice(0, 8)}…</span>;
  return <a href={`/assets/${asset.id}`}>{asset.name}</a>;
}

/* ---------- JSON editor ---------- */

export function JsonEditor({ value, onChange }: { value: unknown; onChange: (value: unknown) => void }) {
  const [text, setText] = useState(value === undefined || value === null ? "" : JSON.stringify(value, null, 2));
  const [error, setError] = useState("");
  useEffect(() => {
    setText(value === undefined || value === null ? "" : JSON.stringify(value, null, 2));
  }, []);
  return (
    <div>
      <Textarea
        className="json-editor mono"
        value={text}
        aria-invalid={Boolean(error)}
        onChange={(e) => {
          const next = e.target.value;
          setText(next);
          if (!next.trim()) {
            setError("");
            onChange(null);
            return;
          }
          try {
            onChange(JSON.parse(next));
            setError("");
          } catch (err) {
            setError("Ungültiges JSON: " + (err instanceof Error ? err.message : String(err)));
          }
        }}
      />
      <div className="inline" style={{ marginTop: 4 }}>
        <button
          type="button"
          className="btn btn-sm"
          onClick={() => {
            try {
              setText(JSON.stringify(JSON.parse(text || "null"), null, 2));
              setError("");
            } catch {
              setError("Ungültiges JSON");
            }
          }}
        >
          Formatieren
        </button>
        {error ? <span className="error-text">{error}</span> : null}
      </div>
    </div>
  );
}

/* ---------- table editor ---------- */

const PAGE_SIZE = 8;

function blankRow(columns: TableColumn[]): Record<string, unknown> {
  const row: Record<string, unknown> = {};
  for (const column of columns) row[column.key] = column.type === "boolean" ? false : "";
  return row;
}

function TableCell({
  column,
  value,
  onChange,
}: {
  column: TableColumn;
  value: unknown;
  onChange: (value: unknown) => void;
}) {
  if (column.type === "boolean") {
    return (
      <input
        type="checkbox"
        checked={Boolean(value)}
        onChange={(e) => onChange(e.target.checked)}
        aria-label={column.label}
      />
    );
  }
  if (column.type === "select") {
    const options = Array.isArray(column.validation?.options) ? (column.validation?.options as string[]) : [];
    return (
      <Select value={String(value ?? "")} onChange={(e) => onChange(e.target.value)}>
        <option value="">–</option>
        {options.map((option) => (
          <option key={option} value={option}>
            {option}
          </option>
        ))}
      </Select>
    );
  }
  if (column.type === "asset_ref") {
    return <AssetRefInput value={value} onChange={onChange} />;
  }
  if (column.type === "integer" || column.type === "decimal") {
    return (
      <input
        className="input"
        type="number"
        step={column.type === "integer" ? "1" : "any"}
        value={value === null || value === undefined ? "" : String(value)}
        onChange={(e) => onChange(e.target.value === "" ? "" : column.type === "integer" ? parseInt(e.target.value, 10) : parseFloat(e.target.value))}
      />
    );
  }
  if (column.type === "date") {
    return <input className="input" type="date" value={String(value ?? "")} onChange={(e) => onChange(e.target.value)} />;
  }
  if (column.type === "textarea") {
    return <textarea className="textarea" value={String(value ?? "")} onChange={(e) => onChange(e.target.value)} />;
  }
  return <input className="input" value={String(value ?? "")} onChange={(e) => onChange(e.target.value)} />;
}

export function TableEditor({
  columns,
  value,
  onChange,
}: {
  columns: TableColumn[];
  value: unknown;
  onChange: (value: unknown[]) => void;
}) {
  const rows = Array.isArray(value) ? (value as Record<string, unknown>[]) : [];
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const filtered = useMemo(() => {
    if (!search.trim()) return rows.map((row, index) => ({ row, index }));
    const needle = search.toLowerCase();
    return rows
      .map((row, index) => ({ row, index }))
      .filter(({ row }) => JSON.stringify(row).toLowerCase().includes(needle));
  }, [rows, search]);
  const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  const safePage = Math.min(page, pages);
  const visible = filtered.slice((safePage - 1) * PAGE_SIZE, safePage * PAGE_SIZE);

  const updateCell = (index: number, key: string, cellValue: unknown) => {
    const next = rows.map((row, i) => (i === index ? { ...row, [key]: cellValue } : row));
    onChange(next);
  };

  return (
    <div className="table-editor">
      <div className="inline" style={{ padding: "6px 8px", background: "var(--surface-2)" }}>
        <input
          className="input"
          placeholder="In Tabelle suchen…"
          value={search}
          onChange={(e) => {
            setSearch(e.target.value);
            setPage(1);
          }}
          style={{ maxWidth: 240 }}
        />
        <span className="rows-count">
          {rows.length} Zeile(n){search ? `, ${filtered.length} Treffer` : ""}
        </span>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              {columns.map((column) => (
                <th key={column.key}>
                  {column.label}
                  {column.required ? <span style={{ color: "var(--danger)" }}> *</span> : null}
                </th>
              ))}
              <th style={{ width: 32 }} />
            </tr>
          </thead>
          <tbody>
            {visible.length === 0 ? (
              <tr>
                <td colSpan={columns.length + 1} className="muted" style={{ padding: 12, textAlign: "center" }}>
                  Keine Zeilen
                </td>
              </tr>
            ) : null}
            {visible.map(({ row, index }) => (
              <tr key={index}>
                {columns.map((column) => (
                  <td key={column.key}>
                    <TableCell
                      column={column}
                      value={row[column.key]}
                      onChange={(cellValue) => updateCell(index, column.key, cellValue)}
                    />
                  </td>
                ))}
                <td>
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    title="Zeile entfernen"
                    onClick={() => onChange(rows.filter((_, i) => i !== index))}
                  >
                    ✕
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="table-editor-bar">
        <button type="button" className="btn btn-sm" onClick={() => onChange([...rows, blankRow(columns)])}>
          + Zeile
        </button>
        <span className="rows-count">
          {safePage} / {pages}
        </span>
        <button className="btn btn-sm" disabled={safePage <= 1} onClick={() => setPage(safePage - 1)}>
          ‹
        </button>
        <button className="btn btn-sm" disabled={safePage >= pages} onClick={() => setPage(safePage + 1)}>
          ›
        </button>
      </div>
    </div>
  );
}

/* ---------- attachment field ---------- */

export function AttachmentField({
  assetId,
  fieldKey,
  attachments,
  onChanged,
}: {
  assetId: string;
  fieldKey: string;
  attachments: Attachment[];
  onChanged: () => void;
}) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const files = attachments.filter((a) => a.field_key === fieldKey);

  const upload = async (file: File) => {
    setBusy(true);
    setError("");
    try {
      const form = new FormData();
      form.append("file", file);
      form.append("field", fieldKey);
      await api<Attachment>(`/api/v1/assets/${assetId}/attachments`, { method: "POST", body: form });
      toast("Datei hochgeladen", "success");
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="row-gap" style={{ gap: 6 }}>
      <div className="attachment-list">
        {files.length === 0 ? <span className="muted small">Kein Anhang</span> : null}
        {files.map((file) => (
          <div key={file.id} className="attachment-item">
            <span className="name">{file.filename}</span>
            <span className="muted small">{formatBytes(file.size)}</span>
            <a className="btn btn-sm" href={`/api/v1/attachments/${file.id}/download`}>
              Download
            </a>
            <button
              className="btn btn-sm btn-ghost"
              onClick={async () => {
                if (!window.confirm(`Anhang "${file.filename}" löschen?`)) return;
                await del(`/api/v1/attachments/${file.id}`);
                onChanged();
              }}
            >
              ✕
            </button>
          </div>
        ))}
      </div>
      <label className="inline small">
        <input
          type="file"
          disabled={busy}
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) upload(file);
            e.target.value = "";
          }}
        />
        {busy ? <span className="spinner" /> : null}
      </label>
      {error ? <span className="error-text">{error}</span> : null}
    </div>
  );
}

/* ---------- dynamic field input ---------- */

export function DynamicFieldInput({
  field,
  value,
  onChange,
  error,
  assetId,
  attachments,
  onAttachmentsChanged,
}: {
  field: { key: string; label: string; type: string; unit?: string; help_text?: string; required?: boolean; validation?: Record<string, unknown>; columns?: TableColumn[] };
  value: unknown;
  onChange: (value: unknown) => void;
  error?: string;
  assetId?: string;
  attachments?: Attachment[];
  onAttachmentsChanged?: () => void;
}) {
  const set = (next: unknown) => onChange(next);
  let input: React.ReactNode;
  switch (field.type) {
    case "textarea":
      input = <Textarea value={String(value ?? "")} onChange={(e) => set(e.target.value)} />;
      break;
    case "integer":
      input = (
        <input
          className="input"
          type="number"
          step="1"
          value={value === null || value === undefined ? "" : String(value)}
          onChange={(e) => set(e.target.value === "" ? null : parseInt(e.target.value, 10))}
        />
      );
      break;
    case "decimal":
      input = (
        <input
          className="input"
          type="number"
          step="any"
          value={value === null || value === undefined ? "" : String(value)}
          onChange={(e) => set(e.target.value === "" ? null : parseFloat(e.target.value))}
        />
      );
      break;
    case "boolean":
      input = (
        <Select value={value === null || value === undefined ? "" : value ? "true" : "false"} onChange={(e) => set(e.target.value === "" ? null : e.target.value === "true")}>
          <option value="">– nicht gesetzt –</option>
          <option value="true">Ja</option>
          <option value="false">Nein</option>
        </Select>
      );
      break;
    case "date":
      input = <input className="input" type="date" value={String(value ?? "")} onChange={(e) => set(e.target.value || null)} />;
      break;
    case "datetime":
      input = (
        <input
          className="input"
          type="datetime-local"
          value={value ? new Date(String(value)).toISOString().slice(0, 16) : ""}
          onChange={(e) => set(e.target.value ? new Date(e.target.value).toISOString() : null)}
        />
      );
      break;
    case "select": {
      const options = Array.isArray(field.validation?.options) ? (field.validation?.options as string[]) : [];
      input = (
        <Select value={String(value ?? "")} onChange={(e) => set(e.target.value || null)}>
          <option value="">– keine Auswahl –</option>
          {options.map((option) => (
            <option key={option} value={option}>
              {option}
            </option>
          ))}
        </Select>
      );
      break;
    }
    case "multiselect": {
      const options = Array.isArray(field.validation?.options) ? (field.validation?.options as string[]) : [];
      const selected = Array.isArray(value) ? (value as string[]) : [];
      input = (
        <div className="inline">
          {options.map((option) => (
            <label key={option} className="checkbox">
              <input
                type="checkbox"
                checked={selected.includes(option)}
                onChange={(e) => {
                  if (e.target.checked) set([...selected, option]);
                  else set(selected.filter((v) => v !== option));
                }}
              />
              {option}
            </label>
          ))}
        </div>
      );
      break;
    }
    case "url":
      input = <input className="input" type="url" placeholder="https://…" value={String(value ?? "")} onChange={(e) => set(e.target.value || null)} />;
      break;
    case "ip":
      input = <input className="input" placeholder="192.168.0.1" value={String(value ?? "")} onChange={(e) => set(e.target.value || null)} />;
      break;
    case "mac":
      input = <input className="input" placeholder="AA:BB:CC:DD:EE:FF" value={String(value ?? "")} onChange={(e) => set(e.target.value || null)} />;
      break;
    case "json":
      input = <JsonEditor value={value} onChange={set} />;
      break;
    case "asset_ref":
      input = <AssetRefInput value={value} onChange={set} />;
      break;
    case "asset_refs":
      input = <AssetRefInput value={value} onChange={set} multiple />;
      break;
    case "table":
      input = (
        <TableEditor
          columns={(field.columns || []) as TableColumn[]}
          value={Array.isArray(value) ? value : []}
          onChange={set}
        />
      );
      break;
    case "attachment":
      input =
        assetId && attachments && onAttachmentsChanged ? (
          <AttachmentField assetId={assetId} fieldKey={field.key} attachments={attachments} onChanged={onAttachmentsChanged} />
        ) : (
          <span className="hint">Anhänge können nach dem Speichern hinzugefügt werden.</span>
        );
      break;
    default:
      input = <input className="input" value={String(value ?? "")} onChange={(e) => set(e.target.value || null)} />;
  }

  return (
    <Field
      label={field.label}
      required={field.required}
      hint={field.help_text || undefined}
      error={error}
      className={field.type === "table" ? "span-2" : undefined}
    >
      {input}
      {field.unit ? <span className="hint">Einheit: {field.unit}</span> : null}
    </Field>
  );
}

/* ---------- read only field view ---------- */

export function FieldValue({
  field,
  value,
}: {
  field: { type: string; columns?: TableColumn[]; unit?: string; validation?: Record<string, unknown> };
  value: unknown;
}) {
  if (value === null || value === undefined || value === "") return <span className="muted">–</span>;
  switch (field.type) {
    case "boolean":
      return <>{value ? "Ja" : "Nein"}</>;
    case "json":
      return (
        <pre className="mono" style={{ margin: 0, whiteSpace: "pre-wrap", wordBreak: "break-word", maxHeight: 260, overflow: "auto" }}>
          {JSON.stringify(value, null, 2)}
        </pre>
      );
    case "asset_ref":
      return <AssetRefName id={String(value)} />;
    case "asset_refs": {
      const ids = Array.isArray(value) ? (value as string[]) : [];
      if (ids.length === 0) return <span className="muted">–</span>;
      return (
        <span className="inline">
          {ids.map((id) => (
            <span key={id} className="tag">
              <AssetRefName id={id} />
            </span>
          ))}
        </span>
      );
    }
    case "multiselect": {
      const list = Array.isArray(value) ? (value as string[]) : [];
      if (list.length === 0) return <span className="muted">–</span>;
      return (
        <span>
          {list.map((item) => (
            <span key={item} className="tag">
              {item}
            </span>
          ))}
        </span>
      );
    }
    case "table": {
      const rows = Array.isArray(value) ? (value as Record<string, unknown>[]) : [];
      const columns = field.columns || [];
      if (rows.length === 0) return <span className="muted">–</span>;
      return (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                {columns.map((column) => (
                  <th key={column.key}>{column.label}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, index) => (
                <tr key={index}>
                  {columns.map((column) => {
                    const cell = row[column.key];
                    if (column.type === "asset_ref" && cell) {
                      return (
                        <td key={column.key}>
                          <AssetRefName id={String(cell)} />
                        </td>
                      );
                    }
                    return <td key={column.key}>{cell === null || cell === undefined || cell === "" ? "–" : String(cell)}</td>;
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
    }
    case "date":
      return <>{String(value).slice(0, 10)}</>;
    case "datetime":
      return <>{new Date(String(value)).toLocaleString()}</>;
    default:
      return (
        <>
          {String(value)}
          {field.unit ? <span className="muted"> {field.unit}</span> : null}
        </>
      );
  }
}
