import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import {
  api,
  Asset,
  AssetType,
  CustomField,
  del,
  downloadFile,
  encodeFilters,
  FILTER_OPS,
  formatDateTime,
  get,
  patch,
  post,
  SavedView,
  Settings,
  ViewConfig,
  ViewFilter,
  withFieldMetadata,
} from "./api";
import { AssetRefInput, DynamicFieldInput } from "./fields";
import {
  Badge,
  Checkbox,
  ConfirmDialog,
  EmptyState,
  ErrorBox,
  Field,
  Icon,
  Loading,
  Modal,
  Pagination,
  Select,
  StatusBadge,
  TextInput,
  useToast,
  errorMessage,
  validationDetails,
} from "./ui";

const CORE_COLUMNS = ["name", "asset_type", "status", "tags", "description", "created_at", "updated_at", "last_inventory_at"];

function useColumnPreference() {
  const [columns, setColumns] = useState<string[]>(() => {
    try {
      const raw = localStorage.getItem("assetkit.columns");
      if (raw) return JSON.parse(raw) as string[];
    } catch {
      /* ignore */
    }
    return ["name", "asset_type", "status", "updated_at"];
  });
  useEffect(() => {
    localStorage.setItem("assetkit.columns", JSON.stringify(columns));
  }, [columns]);
  return [columns, setColumns] as const;
}

function compactValue(field: CustomField | undefined, value: unknown): React.ReactNode {
  if (!field) return <span className="muted">–</span>;
  if (value === null || value === undefined || value === "") return <span className="muted">–</span>;
  switch (field.type) {
    case "boolean":
      return value ? "Ja" : "Nein";
    case "table": {
      const rows = Array.isArray(value) ? value : [];
      return rows.length ? `${rows.length} Einträge` : <span className="muted">–</span>;
    }
    case "multiselect": {
      const list = Array.isArray(value) ? (value as string[]) : [];
      return list.length ? list.join(", ") : <span className="muted">–</span>;
    }
    case "asset_refs": {
      const list = Array.isArray(value) ? value : [];
      return list.length ? `${list.length} Referenz(en)` : <span className="muted">–</span>;
    }
    case "json":
      return <span className="mono small">{JSON.stringify(value).slice(0, 60)}</span>;
    case "attachment": {
      const list = Array.isArray(value) ? value : [];
      return list.length ? `${list.length} Datei(en)` : <span className="muted">–</span>;
    }
    default: {
      const text = String(value);
      return text.length > 70 ? `${text.slice(0, 70)}…` : text;
    }
  }
}

export function AssetsPage({ meRole }: { meRole: string }) {
  const toast = useToast();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [types, setTypes] = useState<AssetType[]>([]);
  const [fields, setFields] = useState<CustomField[]>([]);
  const [statuses, setStatuses] = useState<{ key: string; label: string }[]>([]);
  const [views, setViews] = useState<SavedView[]>([]);
  const [items, setItems] = useState<Asset[]>([]);
  const [total, setTotal] = useState(0);
  const [pages, setPages] = useState(1);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(25);
  const [query, setQuery] = useState("");
  const [searchInput, setSearchInput] = useState("");
  const [typeFilter, setTypeFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [filters, setFilters] = useState<ViewFilter[]>([]);
  const [sort, setSort] = useState("updated_at");
  const [direction, setDirection] = useState<"asc" | "desc">("desc");
  const [columns, setColumns] = useColumnPreference();
  const [showColumns, setShowColumns] = useState(false);
  const [showFilters, setShowFilters] = useState(false);
  const [viewModal, setViewModal] = useState(false);
  const [viewName, setViewName] = useState("");
  const [activeView, setActiveView] = useState<string>("");
  const [selected, setSelected] = useState<string[]>([]);
  const [formAsset, setFormAsset] = useState<Asset | null | "new">(null);
  const [deleteTarget, setDeleteTarget] = useState<Asset | null>(null);
  const [busy, setBusy] = useState(false);
  const canEdit = meRole === "admin" || meRole === "editor";

  const refreshViews = useCallback(() => {
    get<{ items: SavedView[] }>("/api/v1/saved-views").then((page) => setViews(page.items)).catch(() => {});
  }, []);

  useEffect(() => {
    get<{ items: AssetType[] }>("/api/v1/asset-types").then((page) => setTypes(page.items)).catch(setError);
    get<{ items: CustomField[] }>("/api/v1/custom-fields").then((page) => setFields(page.items)).catch(setError);
    get<{ statuses: { key: string; label: string }[] }>("/api/v1/auth/me")
      .then((me) => setStatuses(me.statuses || []))
      .catch(() => {});
    refreshViews();
  }, [refreshViews]);

  const load = useCallback(() => {
    setLoading(true);
    const config: ViewConfig = {
      q: query,
      type: typeFilter,
      status: statusFilter,
      filters,
      sort,
      direction,
    };
    get<{ items: Asset[]; total: number; pages: number }>(`${assetQueryFor(config, page, perPage)}`)
      .then((result) => {
        setItems(result.items);
        setTotal(result.total);
        setPages(result.pages);
        setError(null);
      })
      .catch(setError)
      .finally(() => setLoading(false));
  }, [query, typeFilter, statusFilter, filters, sort, direction, page, perPage]);

  useEffect(() => {
    load();
  }, [load]);

  // Initial filters from the URL (used by overview quick links).
  useEffect(() => {
    const typeParam = params.get("type");
    const qParam = params.get("q");
    if (typeParam) setTypeFilter(typeParam);
    if (qParam) {
      setQuery(qParam);
      setSearchInput(qParam);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Apply a saved view referenced by ?view=<id>
  useEffect(() => {
    const viewID = params.get("view");
    if (!viewID || views.length === 0) return;
    const view = views.find((v) => v.id === viewID);
    if (!view) return;
    applyView(view);
    setParams({}, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [views, params]);

  function assetQueryFor(config: ViewConfig, p: number, pp: number): string {
    const search = new URLSearchParams();
    if (config.q) search.set("q", config.q);
    if (config.type) search.set("type", config.type);
    if (config.status) search.set("status", config.status);
    if (config.filters?.length) search.set("filters", JSON.stringify(config.filters));
    if (config.sort) search.set("sort", config.sort);
    if (config.direction) search.set("order", config.direction);
    search.set("page", String(p));
    search.set("per_page", String(pp));
    return `/api/v1/assets?${search.toString()}`;
  }

  function applyView(view: SavedView) {
    const config = view.config || {};
    setQuery(config.q || "");
    setSearchInput(config.q || "");
    setTypeFilter(config.type || "");
    setStatusFilter(config.status || "");
    setFilters(config.filters || []);
    setSort(config.sort || "updated_at");
    setDirection(config.direction || "desc");
    setPerPage(config.per_page || 25);
    if (config.columns?.length) setColumns(config.columns);
    setActiveView(view.id);
    setPage(1);
  }

  function saveView() {
    if (!viewName.trim()) return;
    const config: ViewConfig = { columns, filters, sort, direction, per_page: perPage, q: query, type: typeFilter, status: statusFilter };
    post<SavedView>("/api/v1/saved-views", { name: viewName.trim(), config })
      .then(() => {
        toast("Ansicht gespeichert", "success");
        setViewModal(false);
        setViewName("");
        refreshViews();
      })
      .catch((err) => toast(errorMessage(err), "error"));
  }

  function deleteAsset() {
    if (!deleteTarget) return;
    setBusy(true);
    del(`/api/v1/assets/${deleteTarget.id}`)
      .then(() => {
        toast("Asset gelöscht", "success");
        setDeleteTarget(null);
        setSelected((current) => current.filter((id) => id !== deleteTarget.id));
        load();
      })
      .catch((err) => toast(errorMessage(err), "error"))
      .finally(() => setBusy(false));
  }

  const customColumns = fields;

  const allColumns = useMemo(
    () => [
      ...CORE_COLUMNS.map((key) => ({ key, label: coreLabel(key), custom: false })),
      ...customColumns.map((field) => ({ key: field.key, label: field.label, custom: true })),
    ],
    [customColumns],
  );

  const visibleColumns = columns.filter((key) => allColumns.some((c) => c.key === key));

  const filterFields = useMemo(
    () => [
      ...CORE_COLUMNS.filter((key) => ["name", "status", "asset_type", "tags", "created_at", "updated_at", "last_inventory_at"].includes(key)).map((key) => ({
        key,
        label: coreLabel(key),
        type: key === "created_at" || key === "updated_at" || key === "last_inventory_at" ? "datetime" : key === "asset_type" ? "select" : "text",
      })),
      ...customColumns.map((field) => ({ key: field.key, label: field.label, type: field.type })),
    ],
    [customColumns],
  );

  const toggleSort = (key: string) => {
    if (sort === key) {
      setDirection(direction === "asc" ? "desc" : "asc");
    } else {
      setSort(key);
      setDirection("asc");
    }
    setPage(1);
  };

  const exportConfig: ViewConfig = { q: query, type: typeFilter, status: statusFilter, filters, sort, direction };
  const exportCSV = `/api/v1/export/assets.csv?${assetQueryFor(exportConfig, 1, perPage).split("?")[1]}&columns=${columns.filter((c) => !CORE_COLUMNS.includes(c)).join(",")}`;
  const exportJSON = `/api/v1/export/assets.json?${assetQueryFor(exportConfig, 1, perPage).split("?")[1]}`;

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Assets</h1>
          <div className="sub">Dynamische Spalten, Filter und gespeicherte Ansichten.</div>
        </div>
        <div className="inline">
          {canEdit ? (
            <button className="btn btn-primary" onClick={() => setFormAsset("new")}>
              + Neues Asset
            </button>
          ) : null}
        </div>
      </div>

      <ErrorBox error={error} />

      <div className="card">
        <div className="toolbar">
          <input
            className="input grow"
            placeholder="Suchen (Name, Beschreibung, Felder, Tags, externe ID)…"
            value={searchInput}
            onChange={(e) => setSearchInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                setQuery(searchInput);
                setPage(1);
              }
            }}
          />
          <button
            className="btn"
            onClick={() => {
              setQuery(searchInput);
              setPage(1);
            }}
          >
            Suchen
          </button>
          <Select
            value={typeFilter}
            onChange={(e) => {
              setTypeFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">Alle Typen</option>
            {types.map((type) => (
              <option key={type.id} value={type.key}>
                {type.name}
              </option>
            ))}
          </Select>
          <Select
            value={statusFilter}
            onChange={(e) => {
              setStatusFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">Alle Status</option>
            {statuses.map((status) => (
              <option key={status.key} value={status.key}>
                {status.label}
              </option>
            ))}
          </Select>
          <button className={`btn${filters.length ? " btn-primary" : ""}`} onClick={() => setShowFilters((v) => !v)}>
            <Icon name="filter" /> Filter {filters.length ? `(${filters.length})` : ""}
          </button>
          <button className="btn" onClick={() => setShowColumns(true)}>
            Spalten
          </button>
          <span className="grow" />
          {views.length > 0 ? (
            <Select
              value={activeView}
              onChange={(e) => {
                const view = views.find((v) => v.id === e.target.value);
                if (view) applyView(view);
                else setActiveView("");
              }}
            >
              <option value="">Gespeicherte Ansicht…</option>
              {views.map((view) => (
                <option key={view.id} value={view.id}>
                  {view.name}
                </option>
              ))}
            </Select>
          ) : null}
          <button className="btn" onClick={() => setViewModal(true)}>
            Ansicht speichern
          </button>
          <a className="btn" href={exportCSV}>
            CSV
          </a>
          <a className="btn" href={exportJSON}>
            JSON
          </a>
        </div>

        {showFilters ? (
          <div style={{ padding: 12, borderBottom: "1px solid var(--border)", background: "var(--surface-2)" }}>
            <div className="row-gap">
              {filters.map((filter, index) => (
                <FilterRow
                  key={index}
                  filter={filter}
                  fields={filterFields}
                  statuses={statuses}
                  types={types}
                  onChange={(next) => setFilters(filters.map((f, i) => (i === index ? next : f)))}
                  onRemove={() => setFilters(filters.filter((_, i) => i !== index))}
                />
              ))}
              <div className="inline">
                <button
                  className="btn btn-sm"
                  onClick={() => {
                    setFilters([...filters, { field: "name", op: "contains", value: "" }]);
                  }}
                >
                  + Filter hinzufügen
                </button>
                {filters.length > 0 ? (
                  <>
                    <button
                      className="btn btn-sm btn-primary"
                      onClick={() => {
                        setPage(1);
                        load();
                      }}
                    >
                      Anwenden
                    </button>
                    <button className="btn btn-sm" onClick={() => { setFilters([]); setPage(1); }}>
                      Zurücksetzen
                    </button>
                  </>
                ) : null}
              </div>
            </div>
          </div>
        ) : null}

        {selected.length > 0 ? (
          <div className="toolbar" style={{ background: "var(--surface-2)" }}>
            <strong>{selected.length} ausgewählt</strong>
            <button
              className="btn btn-sm"
              onClick={() => {
                const rows = items.filter((item) => selected.includes(item.id));
                const blob = new Blob([JSON.stringify({ assets: rows }, null, 2)], { type: "application/json" });
                const url = URL.createObjectURL(blob);
                const anchor = document.createElement("a");
                anchor.href = url;
                anchor.download = "selected-assets.json";
                anchor.click();
                URL.revokeObjectURL(url);
              }}
            >
              Auswahl als JSON
            </button>
            {canEdit ? (
              <button
                className="btn btn-sm btn-danger"
                onClick={async () => {
                  if (!window.confirm(`${selected.length} Asset(s) wirklich löschen?`)) return;
                  let failures = 0;
                  for (const id of selected) {
                    try {
                      await del(`/api/v1/assets/${id}`);
                    } catch {
                      failures++;
                    }
                  }
                  toast(failures ? `${failures} Asset(s) konnten nicht gelöscht werden` : "Assets gelöscht", failures ? "error" : "success");
                  setSelected([]);
                  load();
                }}
              >
                Löschen
              </button>
            ) : null}
            <button className="btn btn-sm" onClick={() => setSelected([])}>
              Auswahl aufheben
            </button>
          </div>
        ) : null}

        {loading ? (
          <Loading />
        ) : items.length === 0 ? (
          <EmptyState
            title="Keine Assets gefunden"
            hint="Passe die Filter an oder lege ein neues Asset an."
            action={canEdit ? <button className="btn btn-primary" onClick={() => setFormAsset("new")}>Asset anlegen</button> : undefined}
          />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th style={{ width: 28 }}>
                    <input
                      type="checkbox"
                      checked={items.every((item) => selected.includes(item.id))}
                      onChange={(e) => setSelected(e.target.checked ? items.map((item) => item.id) : [])}
                    />
                  </th>
                  {visibleColumns.map((key) => (
                    <th key={key} onClick={() => toggleSort(key)} style={{ cursor: "pointer" }}>
                      {allColumns.find((c) => c.key === key)?.label || key}
                      {sort === key ? (direction === "asc" ? " ▲" : " ▼") : ""}
                    </th>
                  ))}
                  <th style={{ width: 120 }} />
                </tr>
              </thead>
              <tbody>
                {items.map((asset) => (
                  <tr key={asset.id} className={selected.includes(asset.id) ? "selected" : ""}>
                    <td>
                      <input
                        type="checkbox"
                        checked={selected.includes(asset.id)}
                        onChange={(e) =>
                          setSelected(e.target.checked ? [...selected, asset.id] : selected.filter((id) => id !== asset.id))
                        }
                      />
                    </td>
                    {visibleColumns.map((key) => (
                      <td key={key}>
                        {key === "name" ? (
                          <Link to={`/assets/${asset.id}`} style={{ fontWeight: 600 }}>
                            {asset.name}
                          </Link>
                        ) : key === "asset_type" ? (
                          <span>{asset.asset_type_name || asset.asset_type}</span>
                        ) : key === "status" ? (
                          <StatusBadge status={asset.status} statuses={statuses} />
                        ) : key === "tags" ? (
                          <>
                            {asset.tags.map((tag) => (
                              <span key={tag} className="tag">
                                {tag}
                              </span>
                            ))}
                          </>
                        ) : key === "created_at" || key === "updated_at" ? (
                          <span className="muted small">{formatDateTime(asset[key])}</span>
                        ) : key === "last_inventory_at" ? (
                          <span className="muted small">{formatDateTime(asset.last_inventory_at)}</span>
                        ) : key === "description" ? (
                          <span className="muted small">{asset.description || "–"}</span>
                        ) : (
                          compactValue(fields.find((f) => f.key === key), asset.fields[key])
                        )}
                      </td>
                    ))}
                    <td>
                      <div className="actions">
                        <button className="btn btn-sm btn-ghost" onClick={() => navigate(`/assets/${asset.id}`)}>
                          Öffnen
                        </button>
                        {canEdit ? (
                          <button className="btn btn-sm btn-ghost" onClick={() => setFormAsset(asset)}>
                            Bearbeiten
                          </button>
                        ) : null}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pages={pages} total={total} onPage={setPage} />
      </div>

      {showColumns ? (
        <Modal
          title="Spalten auswählen"
          onClose={() => setShowColumns(false)}
          footer={
            <>
              <button className="btn" onClick={() => setColumns(["name", "asset_type", "status", "updated_at"])}>
                Zurücksetzen
              </button>
              <button className="btn btn-primary" onClick={() => setShowColumns(false)}>
                Fertig
              </button>
            </>
          }
        >
          <p className="muted small">Reihenfolge entspricht der Auswahlreihenfolge.</p>
          <div className="row-gap">
            {allColumns.map((column) => {
              const index = columns.indexOf(column.key);
              return (
                <div key={column.key} className="inline" style={{ justifyContent: "space-between" }}>
                  <Checkbox
                    checked={index >= 0}
                    label={column.label}
                    onChange={(checked) => {
                      if (checked) setColumns([...columns, column.key]);
                      else setColumns(columns.filter((key) => key !== column.key));
                    }}
                  />
                  {index >= 0 ? (
                    <span className="inline">
                      <button
                        className="btn btn-sm"
                        disabled={index === 0}
                        onClick={() => {
                          const next = [...columns];
                          [next[index - 1], next[index]] = [next[index], next[index - 1]];
                          setColumns(next);
                        }}
                      >
                        ↑
                      </button>
                      <button
                        className="btn btn-sm"
                        disabled={index === columns.length - 1}
                        onClick={() => {
                          const next = [...columns];
                          [next[index + 1], next[index]] = [next[index], next[index + 1]];
                          setColumns(next);
                        }}
                      >
                        ↓
                      </button>
                    </span>
                  ) : null}
                </div>
              );
            })}
          </div>
        </Modal>
      ) : null}

      {viewModal ? (
        <Modal
          title="Gespeicherte Ansicht"
          onClose={() => setViewModal(false)}
          footer={
            <>
              <button className="btn" onClick={() => setViewModal(false)}>
                Abbrechen
              </button>
              <button className="btn btn-primary" onClick={saveView} disabled={!viewName.trim()}>
                Speichern
              </button>
            </>
          }
        >
          <Field label="Name" required>
            <TextInput value={viewName} onChange={(e) => setViewName(e.target.value)} placeholder="z. B. Debian-Server" />
          </Field>
          <p className="muted small">
            Gespeichert werden Spalten, Filter, Sortierung und Seitengröße.
          </p>
          {activeView ? (
            <button
              className="danger-link"
              onClick={async () => {
                await del(`/api/v1/saved-views/${activeView}`);
                setActiveView("");
                refreshViews();
                toast("Ansicht gelöscht", "success");
              }}
            >
              Aktuelle Ansicht löschen
            </button>
          ) : null}
        </Modal>
      ) : null}

      {formAsset !== null ? (
        <AssetFormModal
          asset={formAsset === "new" ? null : formAsset}
          types={types}
          defaultType={typeFilter}
          onClose={() => setFormAsset(null)}
          onSaved={(saved) => {
            setFormAsset(null);
            if (formAsset === "new") navigate(`/assets/${saved.id}`);
            else load();
          }}
        />
      ) : null}

      {deleteTarget ? (
        <ConfirmDialog
          title="Asset löschen"
          message={
            <>
              <strong>{deleteTarget.name}</strong> dauerhaft löschen? Diese Aktion kann nicht rückgängig gemacht werden.
            </>
          }
          busy={busy}
          onCancel={() => setDeleteTarget(null)}
          onConfirm={deleteAsset}
        />
      ) : null}
    </div>
  );
}

function coreLabel(key: string): string {
  switch (key) {
    case "name":
      return "Name";
    case "asset_type":
      return "Asset-Typ";
    case "status":
      return "Status";
    case "tags":
      return "Tags";
    case "description":
      return "Beschreibung";
    case "created_at":
      return "Erstellt";
    case "updated_at":
      return "Aktualisiert";
    case "last_inventory_at":
      return "Letzte Inventarisierung";
    default:
      return key;
  }
}

function FilterRow({
  filter,
  fields,
  statuses,
  types,
  onChange,
  onRemove,
}: {
  filter: ViewFilter;
  fields: { key: string; label: string; type: string }[];
  statuses: { key: string; label: string }[];
  types: AssetType[];
  onChange: (filter: ViewFilter) => void;
  onRemove: () => void;
}) {
  const field = fields.find((f) => f.key === filter.field);
  const ops = FILTER_OPS.filter((op) => !field || op.kinds.includes(field.type) || (field.type === "select" && true));
  const noValue = filter.op === "is_empty" || filter.op === "is_not_empty";

  const valueInput = () => {
    if (noValue) return null;
    if (filter.op === "between") {
      const range = Array.isArray(filter.value) ? (filter.value as unknown[]) : ["", ""];
      return (
        <span className="inline">
          <input
            className="input"
            style={{ width: 130 }}
            value={String(range[0] ?? "")}
            onChange={(e) => onChange({ ...filter, value: [e.target.value, range[1] ?? ""] })}
          />
          <span className="muted">bis</span>
          <input
            className="input"
            style={{ width: 130 }}
            value={String(range[1] ?? "")}
            onChange={(e) => onChange({ ...filter, value: [range[0] ?? "", e.target.value] })}
          />
        </span>
      );
    }
    if (field?.type === "boolean") {
      return (
        <Select value={String(filter.value ?? "")} onChange={(e) => onChange({ ...filter, value: e.target.value === "true" })}>
          <option value="true">Ja</option>
          <option value="false">Nein</option>
        </Select>
      );
    }
    if (field?.key === "status") {
      return (
        <Select value={String(filter.value ?? "")} onChange={(e) => onChange({ ...filter, value: e.target.value })}>
          <option value="">–</option>
          {statuses.map((status) => (
            <option key={status.key} value={status.key}>
              {status.label}
            </option>
          ))}
        </Select>
      );
    }
    if (field?.key === "asset_type") {
      return (
        <Select value={String(filter.value ?? "")} onChange={(e) => onChange({ ...filter, value: e.target.value })}>
          <option value="">–</option>
          {types.map((type) => (
            <option key={type.id} value={type.key}>
              {type.name}
            </option>
          ))}
        </Select>
      );
    }
    return (
      <input
        className="input"
        style={{ maxWidth: 240 }}
        type={field?.type === "integer" || field?.type === "decimal" ? "number" : field?.type === "date" ? "date" : "text"}
        value={String(filter.value ?? "")}
        onChange={(e) => onChange({ ...filter, value: e.target.value })}
        placeholder="Wert"
      />
    );
  };

  return (
    <div className="inline">
      <Select value={filter.field} onChange={(e) => onChange({ ...filter, field: e.target.value, value: "" })} style={{ maxWidth: 200 }}>
        {fields.map((f) => (
          <option key={f.key} value={f.key}>
            {f.label}
          </option>
        ))}
      </Select>
      <Select value={filter.op} onChange={(e) => onChange({ ...filter, op: e.target.value })} style={{ maxWidth: 170 }}>
        {ops.map((op) => (
          <option key={op.value} value={op.value}>
            {op.label}
          </option>
        ))}
      </Select>
      {valueInput()}
      <button className="btn btn-sm btn-ghost" onClick={onRemove}>
        ✕
      </button>
    </div>
  );
}

/* ---------- asset create / edit ---------- */

export function AssetFormModal({
  asset,
  types,
  defaultType,
  onClose,
  onSaved,
}: {
  asset: Asset | null;
  types: AssetType[];
  defaultType?: string;
  onClose: () => void;
  onSaved: (asset: Asset) => void;
}) {
  const toast = useToast();
  const [name, setName] = useState(asset?.name || "");
  const [typeKey, setTypeKey] = useState(asset?.asset_type || defaultType || types[0]?.key || "");
  const [description, setDescription] = useState(asset?.description || "");
  const [status, setStatus] = useState(asset?.status || "in_use");
  const [statuses, setStatuses] = useState<{ key: string; label: string }[]>([]);
  const [tags, setTags] = useState((asset?.tags || []).join(", "));
  const [typeDetail, setTypeDetail] = useState<AssetType | null>(null);
  const [values, setValues] = useState<Record<string, unknown>>(asset?.fields ? { ...asset.fields } : {});
  const [identifiers, setIdentifiers] = useState(asset?.external_identifiers?.map((id) => ({ ...id })) || []);
  const [attachments, setAttachments] = useState<import("./api").Attachment[]>([]);
  const [error, setError] = useState<unknown>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    get<{ statuses: { key: string; label: string }[] }>("/api/v1/auth/me")
      .then((me) => setStatuses(me.statuses || []))
      .catch(() => {});
  }, []);

  const loadType = useCallback((key: string) => {
    if (!key) return;
    Promise.all([get<AssetType>(`/api/v1/asset-types/${key}`), get<{ items: CustomField[] }>("/api/v1/custom-fields")])
      .then(([detail, fieldData]) => {
        setTypeDetail(withFieldMetadata(detail, fieldData.items));
        setStatus((current) => current || "in_use");
      })
      .catch(setError);
  }, []);

  useEffect(() => {
    loadType(typeKey);
  }, [typeKey, loadType]);

  useEffect(() => {
    if (!typeKey && types.length > 0) setTypeKey(types[0].key);
  }, [types, typeKey]);

  const loadAttachments = useCallback(() => {
    if (!asset) return;
    get<{ items: import("./api").Attachment[] }>(`/api/v1/assets/${asset.id}/attachments`)
      .then((result) => setAttachments(result.items))
      .catch(() => {});
  }, [asset]);

  useEffect(() => {
    loadAttachments();
  }, [loadAttachments]);

  // Initialise defaults for fields that have never been set.
  useEffect(() => {
    if (!typeDetail || asset) return;
    const next = { ...values };
    let changed = false;
    for (const field of typeDetail.fields || []) {
      if (next[field.key] === undefined && field.type === "multiselect") {
        next[field.key] = [];
        changed = true;
      }
      if (next[field.key] === undefined && field.type === "table") {
        next[field.key] = [];
        changed = true;
      }
    }
    if (changed) setValues(next);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typeDetail]);

  const save = async () => {
    setBusy(true);
    setError(null);
    setFieldErrors({});
    const payload: Record<string, unknown> = {
      name,
      asset_type: typeKey,
      description,
      status,
      tags: tags.split(",").map((tag) => tag.trim()).filter(Boolean),
      external_identifiers: identifiers.filter((id) => id.source.trim() && id.external_id.trim()),
      fields: values,
    };
    try {
      const saved = asset
        ? await patch<Asset>(`/api/v1/assets/${asset.id}`, payload)
        : await post<Asset>("/api/v1/assets", payload);
      toast(asset ? "Asset gespeichert" : "Asset erstellt", "success");
      onSaved(saved);
    } catch (err) {
      setError(err);
      const mapped: Record<string, string> = {};
      for (const detail of validationDetails(err)) {
        if (detail.field) mapped[detail.field] = detail.message;
      }
      setFieldErrors(mapped);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={asset ? `Asset bearbeiten: ${asset.name}` : "Neues Asset"}
      onClose={onClose}
      wide
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Abbrechen
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || !name.trim()}>
            {busy ? <span className="spinner" /> : null} Speichern
          </button>
        </>
      }
    >
      <ErrorBox error={error} />
      <div className="form-grid">
        <Field label="Name" required error={fieldErrors.name}>
          <TextInput value={name} onChange={(e) => setName(e.target.value)} autoFocus />
        </Field>
        <Field label="Asset-Typ" required error={fieldErrors.asset_type}>
          <Select
            value={typeKey}
            onChange={(e) => {
              setTypeKey(e.target.value);
              if (!asset) setValues({});
            }}
          >
            {types.map((type) => (
              <option key={type.id} value={type.key}>
                {type.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Status" error={fieldErrors.status}>
          <Select value={status} onChange={(e) => setStatus(e.target.value)}>
            {statuses.map((entry) => (
              <option key={entry.key} value={entry.key}>
                {entry.label}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Tags" hint="Kommagetrennt" error={fieldErrors.tags}>
          <TextInput value={tags} onChange={(e) => setTags(e.target.value)} placeholder="debian, rack-1, prod" />
        </Field>
        <Field label="Beschreibung" className="span-2">
          <textarea className="textarea" value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
      </div>

      {typeDetail && (typeDetail.fields || []).length > 0 ? (
        <>
          <hr className="hr" />
          <h3 style={{ marginBottom: 10 }}>Felder · {typeDetail.name}</h3>
          <div className="form-grid">
            {(typeDetail.fields || []).map((field) => (
              <DynamicFieldInput
                key={field.key}
                field={field}
                value={values[field.key]}
                error={fieldErrors[field.key]}
                onChange={(next) => setValues({ ...values, [field.key]: next })}
                assetId={asset?.id}
                attachments={attachments}
                onAttachmentsChanged={loadAttachments}
              />
            ))}
          </div>
        </>
      ) : null}

      <hr className="hr" />
      <h3 style={{ marginBottom: 8 }}>Externe Identifikatoren</h3>
      <div className="row-gap">
        {identifiers.map((identifier, index) => (
          <div key={index} className="inline">
            <TextInput
              placeholder="Quelle (z. B. ansible)"
              value={identifier.source}
              onChange={(e) => setIdentifiers(identifiers.map((item, i) => (i === index ? { ...item, source: e.target.value } : item)))}
              style={{ maxWidth: 200 }}
            />
            <TextInput
              placeholder="Externe ID"
              value={identifier.external_id}
              onChange={(e) =>
                setIdentifiers(identifiers.map((item, i) => (i === index ? { ...item, external_id: e.target.value } : item)))
              }
              style={{ maxWidth: 280 }}
            />
            <button className="btn btn-sm btn-ghost" onClick={() => setIdentifiers(identifiers.filter((_, i) => i !== index))}>
              ✕
            </button>
          </div>
        ))}
        <div>
          <button className="btn btn-sm" onClick={() => setIdentifiers([...identifiers, { source: "", external_id: "" }])}>
            + Identifikator
          </button>
        </div>
      </div>
    </Modal>
  );
}
