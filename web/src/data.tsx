import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  api,
  AssetType,
  CustomField,
  downloadFile,
  get,
  post,
} from "./api";
import {
  Badge,
  Checkbox,
  EmptyState,
  ErrorBox,
  Field,
  Loading,
  Select,
  TextInput,
  errorMessage,
  useToast,
} from "./ui";

interface PreviewResponse {
  columns: string[];
  preview: Record<string, string>[];
  row_count: number;
}

interface ImportResult {
  total: number;
  created: number;
  updated: number;
  failed: number;
  dry_run?: boolean;
  results: { row?: number; index?: number; status: string; id?: string; error?: { message?: string; details?: unknown } }[];
}

export function ImportPage() {
  const [tab, setTab] = useState<"csv" | "json">("csv");
  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Import</h1>
          <div className="sub">Assets aus CSV oder JSON importieren. Die Validierung entspricht der REST-API.</div>
        </div>
      </div>
      <div className="pill-tabs">
        <button className={`pill-tab${tab === "csv" ? " active" : ""}`} onClick={() => setTab("csv")}>
          CSV-Import
        </button>
        <button className={`pill-tab${tab === "json" ? " active" : ""}`} onClick={() => setTab("json")}>
          JSON-Import
        </button>
      </div>
      {tab === "csv" ? <CSVImport /> : <JSONImport />}
    </div>
  );
}

function CSVImport() {
  const toast = useToast();
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<PreviewResponse | null>(null);
  const [types, setTypes] = useState<AssetType[]>([]);
  const [typeKey, setTypeKey] = useState("");
  const [typeFields, setTypeFields] = useState<CustomField[]>([]);
  const [mapping, setMapping] = useState<Record<string, string>>({});
  const [source, setSource] = useState("");
  const [updateExisting, setUpdateExisting] = useState(false);
  const [externalIDColumn, setExternalIDColumn] = useState("");
  const [dryRun, setDryRun] = useState(false);
  const [result, setResult] = useState<ImportResult | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    get<{ items: AssetType[] }>("/api/v1/asset-types")
      .then((page) => {
        setTypes(page.items);
        if (page.items.length > 0) setTypeKey(page.items[0].key);
      })
      .catch(setError);
  }, []);

  useEffect(() => {
    if (!typeKey) return;
    get<AssetType>(`/api/v1/asset-types/${typeKey}`)
      .then(async (detail) => {
        const all = await get<{ items: CustomField[] }>("/api/v1/custom-fields");
        const assigned = (detail.fields || []).map((field) => field.key);
        setTypeFields(all.items.filter((field) => assigned.includes(field.key)));
      })
      .catch(setError);
  }, [typeKey]);

  const uploadPreview = async () => {
    if (!file) return;
    setBusy(true);
    setError(null);
    try {
      const form = new FormData();
      form.append("file", file);
      const data = await api<PreviewResponse>("/api/v1/import/csv/preview", { method: "POST", body: form });
      setPreview(data);
      const auto: Record<string, string> = {};
      for (const column of data.columns) {
        const lower = column.toLowerCase();
        if (lower === "name" || lower === "hostname" || lower === "asset") auto[column] = "name";
        else if (lower === "description" || lower === "beschreibung") auto[column] = "description";
        else if (lower === "status") auto[column] = "status";
        else if (lower === "tags" || lower === "tag") auto[column] = "tags";
        else if (typeFields.some((field) => field.key === lower || field.label.toLowerCase() === lower)) {
          const match = typeFields.find((field) => field.key === lower || field.label.toLowerCase() === lower);
          if (match) auto[column] = `field:${match.key}`;
        } else auto[column] = "";
      }
      setMapping(auto);
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  const runImport = async () => {
    if (!file) return;
    setBusy(true);
    setError(null);
    setResult(null);
    try {
      const form = new FormData();
      form.append("file", file);
      form.append(
        "options",
        JSON.stringify({
          asset_type: typeKey,
          mapping,
          source,
          external_id_column: externalIDColumn,
          update_existing: updateExisting,
          dry_run: dryRun,
        }),
      );
      const data = await api<ImportResult>("/api/v1/import/csv", { method: "POST", body: form });
      setResult(data);
      toast(dryRun ? "Validierung abgeschlossen" : "Import abgeschlossen", data.failed ? "error" : "success");
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card">
      <div className="card-body">
        <ErrorBox error={error} />
        <div className="form-grid">
          <Field label="CSV-Datei" required>
            <input
              type="file"
              accept=".csv,text/csv"
              onChange={(e) => {
                setFile(e.target.files?.[0] || null);
                setPreview(null);
                setResult(null);
              }}
            />
          </Field>
          <Field label="Ziel-Asset-Typ" required>
            <Select value={typeKey} onChange={(e) => setTypeKey(e.target.value)}>
              {types.map((type) => (
                <option key={type.id} value={type.key}>
                  {type.name}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <button className="btn" onClick={uploadPreview} disabled={!file || busy}>
          {busy ? <span className="spinner" /> : null} Vorschau laden
        </button>

        {preview ? (
          <>
            <hr className="hr" />
            <h3 style={{ marginBottom: 6 }}>Spalten zuordnen</h3>
            <p className="muted small">{preview.row_count} Zeile(n) erkannt.</p>
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>CSV-Spalte</th>
                    <th>Ziel</th>
                    <th>Beispiel</th>
                  </tr>
                </thead>
                <tbody>
                  {preview.columns.map((column) => (
                    <tr key={column}>
                      <td className="mono">{column}</td>
                      <td>
                        <Select
                          value={mapping[column] || ""}
                          onChange={(e) => setMapping({ ...mapping, [column]: e.target.value })}
                        >
                          <option value="">– ignorieren –</option>
                          <option value="name">Name</option>
                          <option value="description">Beschreibung</option>
                          <option value="status">Status</option>
                          <option value="tags">Tags</option>
                          {typeFields.map((field) => (
                            <option key={field.key} value={`field:${field.key}`}>
                              {field.label} ({field.key})
                            </option>
                          ))}
                        </Select>
                      </td>
                      <td className="muted small">{preview.preview[0]?.[column] ?? ""}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <hr className="hr" />
            <h3 style={{ marginBottom: 6 }}>Optionen</h3>
            <div className="form-grid">
              <Field label="Quelle für externe Identifikatoren" hint="Optional, z. B. csv-import">
                <TextInput value={source} onChange={(e) => setSource(e.target.value)} />
              </Field>
              <Field label="Spalte für externe ID">
                <Select value={externalIDColumn} onChange={(e) => setExternalIDColumn(e.target.value)}>
                  <option value="">– keine –</option>
                  {preview.columns.map((column) => (
                    <option key={column} value={column}>
                      {column}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <div className="inline" style={{ marginBottom: 10 }}>
              <Checkbox
                checked={updateExisting}
                onChange={setUpdateExisting}
                label="Bestehende Assets per Quelle + externer ID aktualisieren"
              />
              <Checkbox checked={dryRun} onChange={setDryRun} label="Nur validieren (kein Schreiben)" />
            </div>
            <button className="btn btn-primary" onClick={runImport} disabled={busy}>
              {busy ? <span className="spinner" /> : null} {dryRun ? "Validieren" : "Import starten"}
            </button>
          </>
        ) : null}

        {result ? <ImportResultTable result={result} /> : null}
      </div>
    </div>
  );
}

function ImportResultTable({ result }: { result: ImportResult }) {
  return (
    <>
      <hr className="hr" />
      <div className="inline" style={{ marginBottom: 8 }}>
        <Badge tone="green">{result.created} erstellt</Badge>
        <Badge tone="blue">{result.updated} aktualisiert</Badge>
        <Badge tone={result.failed ? "red" : "green"}>{result.failed} Fehler</Badge>
        {result.dry_run ? <Badge tone="amber">Dry Run</Badge> : null}
      </div>
      <div className="table-wrap" style={{ maxHeight: 320 }}>
        <table className="table">
          <thead>
            <tr>
              <th>Zeile</th>
              <th>Status</th>
              <th>Hinweis</th>
            </tr>
          </thead>
          <tbody>
            {result.results.map((entry, index) => (
              <tr key={index}>
                <td>{entry.row ?? (entry.index ?? 0) + 1}</td>
                <td>
                  <Badge tone={entry.status === "error" ? "red" : entry.status === "created" ? "green" : "blue"}>
                    {entry.status}
                  </Badge>
                </td>
                <td className="small">
                  {entry.error ? (
                    <>
                      {entry.error.message}
                      {Array.isArray((entry.error.details as { message?: string }[])) ? (
                        <ul style={{ margin: "4px 0 0 16px" }}>
                          {(entry.error.details as { field?: string; message?: string }[]).slice(0, 3).map((detail, i) => (
                            <li key={i}>
                              {detail.field ? <code>{detail.field}</code> : null} {detail.message}
                            </li>
                          ))}
                        </ul>
                      ) : null}
                    </>
                  ) : (
                    <span className="mono small">{entry.id}</span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

function JSONImport() {
  const toast = useToast();
  const [text, setText] = useState("");
  const [dryRun, setDryRun] = useState(true);
  const [result, setResult] = useState<ImportResult | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  const run = async () => {
    setBusy(true);
    setError(null);
    setResult(null);
    try {
      const parsed = JSON.parse(text);
      const payload = Array.isArray(parsed) ? { assets: parsed, dry_run: dryRun } : { ...parsed, dry_run: dryRun };
      const data = await post<ImportResult>("/api/v1/import/json", payload);
      setResult(data);
      toast(dryRun ? "Validierung abgeschlossen" : "Import abgeschlossen", data.failed ? "error" : "success");
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card">
      <div className="card-body">
        <ErrorBox error={error} />
        <Field label="JSON-Daten" hint='Array von Assets oder { "assets": [...] }'>
          <input
            type="file"
            accept=".json,application/json"
            style={{ marginBottom: 8 }}
            onChange={async (e) => {
              const file = e.target.files?.[0];
              if (file) setText(await file.text());
            }}
          />
          <textarea
            className="textarea mono"
            style={{ minHeight: 220 }}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder='[{ "name": "docker01", "asset_type": "physical_server", "source": "ansible", "external_id": "docker01", "fields": { "ram_mb": 16384 } }]'
          />
        </Field>
        <div className="inline" style={{ marginBottom: 10 }}>
          <Checkbox checked={dryRun} onChange={setDryRun} label="Nur validieren (kein Schreiben)" />
          <button className="btn btn-primary" onClick={run} disabled={busy || !text.trim()}>
            {busy ? <span className="spinner" /> : null} {dryRun ? "Validieren" : "Import starten"}
          </button>
        </div>
        {result ? <ImportResultTable result={result} /> : null}
      </div>
    </div>
  );
}

/* ================= export ================= */

export function ExportPage() {
  const [types, setTypes] = useState<AssetType[]>([]);
  const [fields, setFields] = useState<CustomField[]>([]);
  const [typeKey, setTypeKey] = useState("");
  const [status, setStatus] = useState("");
  const [query, setQuery] = useState("");
  const [columns, setColumns] = useState<string[]>([]);
  const [statuses, setStatuses] = useState<{ key: string; label: string }[]>([]);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    Promise.all([get<{ items: AssetType[] }>("/api/v1/asset-types"), get<{ items: CustomField[] }>("/api/v1/custom-fields")])
      .then(([typePage, fieldPage]) => {
        setTypes(typePage.items);
        setFields(fieldPage.items);
      })
      .catch(setError);
    get<{ statuses: { key: string; label: string }[] }>("/api/v1/auth/me")
      .then((me) => setStatuses(me.statuses || []))
      .catch(() => {});
  }, []);

  const queryString = useMemo(() => {
    const params = new URLSearchParams();
    if (query) params.set("q", query);
    if (typeKey) params.set("type", typeKey);
    if (status) params.set("status", status);
    params.set("columns", columns.join(","));
    return params.toString();
  }, [query, typeKey, status, columns]);

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Export</h1>
          <div className="sub">Die aktuelle Filtermenge als CSV oder JSON exportieren.</div>
        </div>
      </div>
      <ErrorBox error={error} />
      <div className="card">
        <div className="card-body">
          <div className="form-grid">
            <Field label="Asset-Typ">
              <Select value={typeKey} onChange={(e) => setTypeKey(e.target.value)}>
                <option value="">Alle Typen</option>
                {types.map((type) => (
                  <option key={type.id} value={type.key}>
                    {type.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Status">
              <Select value={status} onChange={(e) => setStatus(e.target.value)}>
                <option value="">Alle Status</option>
                {statuses.map((entry) => (
                  <option key={entry.key} value={entry.key}>
                    {entry.label}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Suche" className="span-2">
              <TextInput value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Name, Feldinhalt, Tag…" />
            </Field>
          </div>
          <Field label="Zusätzliche Spalten" hint="Custom Fields; leere Auswahl exportiert nur die Grundfelder">
            <div className="inline">
              {fields.map((field) => (
                <Checkbox
                  key={field.key}
                  checked={columns.includes(field.key)}
                  label={field.label}
                  onChange={(checked) =>
                    setColumns(checked ? [...columns, field.key] : columns.filter((key) => key !== field.key))
                  }
                />
              ))}
            </div>
          </Field>
          <hr className="hr" />
          <div className="inline">
            <button
              className="btn btn-primary"
              onClick={() => downloadFile(`/api/v1/export/assets.csv?${queryString}`, "assets.csv")}
            >
              CSV herunterladen
            </button>
            <button
              className="btn"
              onClick={() => downloadFile(`/api/v1/export/assets.json?${queryString}`, "assets.json")}
            >
              JSON herunterladen
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
