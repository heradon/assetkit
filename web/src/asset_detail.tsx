import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import {
  api,
  Asset,
  AssetType,
  Attachment,
  CustomField,
  del,
  formatBytes,
  formatDateTime,
  get,
  HistoryEntry,
  post,
  ReferenceInfo,
  ApiError,
  withFieldMetadata,
} from "./api";
import { FieldValue } from "./fields";
import { AssetFormModal } from "./assets";
import {
  Badge,
  ConfirmDialog,
  EmptyState,
  ErrorBox,
  Field,
  Loading,
  Modal,
  Pagination,
  Select,
  StatusBadge,
  TextInput,
  errorMessage,
  useToast,
} from "./ui";

function historyValue(raw: string | null): string {
  if (raw === null || raw === undefined || raw === "") return "–";
  try {
    const value = JSON.parse(raw);
    if (value === null) return "–";
    if (typeof value === "object") return JSON.stringify(value);
    return String(value);
  } catch {
    return raw;
  }
}

export function AssetDetailPage({ meRole }: { meRole: string }) {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const toast = useToast();
  const [asset, setAsset] = useState<Asset | null>(null);
  const [type, setType] = useState<AssetType | null>(null);
  const [types, setTypes] = useState<AssetType[]>([]);
  const [statuses, setStatuses] = useState<{ key: string; label: string }[]>([]);
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [references, setReferences] = useState<ReferenceInfo[]>([]);
  const [backlinks, setBacklinks] = useState<ReferenceInfo[]>([]);
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  const [historyPage, setHistoryPage] = useState(1);
  const [historyPages, setHistoryPages] = useState(1);
  const [historyTotal, setHistoryTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [merging, setMerging] = useState(false);
  const [newIdentifier, setNewIdentifier] = useState({ source: "", external_id: "" });
  const [uploading, setUploading] = useState(false);
  const canEdit = meRole === "admin" || meRole === "editor";

  const load = useCallback(() => {
    if (!id) return;
    setLoading(true);
    Promise.all([
      get<Asset>(`/api/v1/assets/${id}`),
      get<{ items: Attachment[] }>(`/api/v1/assets/${id}/attachments`),
      get<{ references: ReferenceInfo[] }>(`/api/v1/assets/${id}/references`),
      get<{ backlinks: ReferenceInfo[] }>(`/api/v1/assets/${id}/backlinks`),
      get<{ items: AssetType[] }>("/api/v1/asset-types"),
      get<{ items: CustomField[] }>("/api/v1/custom-fields"),
    ])
      .then(([assetData, attachmentData, referenceData, backlinkData, typeData, fieldData]) => {
        setAsset(assetData);
        setAttachments(attachmentData.items);
        setReferences(referenceData.references);
        setBacklinks(backlinkData.backlinks);
        setTypes(typeData.items);
        return get<AssetType>(`/api/v1/asset-types/${assetData.asset_type}`).then((detail) =>
          withFieldMetadata(detail, fieldData.items),
        );
      })
      .then((typeDetail) => setType(typeDetail))
      .then(() => setError(null))
      .catch(setError)
      .finally(() => setLoading(false));
  }, [id]);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    get<{ statuses: { key: string; label: string }[] }>("/api/v1/auth/me")
      .then((me) => setStatuses(me.statuses || []))
      .catch(() => {});
  }, []);

  const loadHistory = useCallback(() => {
    if (!id) return;
    get<{ items: HistoryEntry[]; pages: number; total: number }>(`/api/v1/assets/${id}/history?page=${historyPage}&per_page=25`)
      .then((page) => {
        setHistory(page.items);
        setHistoryPages(page.pages);
        setHistoryTotal(page.total);
      })
      .catch(() => {});
  }, [id, historyPage]);

  useEffect(() => {
    loadHistory();
  }, [loadHistory]);

  const fieldByKey = useMemo(() => {
    const map: Record<string, AssetType["fields"] extends (infer T)[] | undefined ? T : never> = {};
    for (const field of type?.fields || []) map[field.key] = field;
    return map;
  }, [type]);

  if (loading) return <Loading />;
  if (error) return <ErrorBox error={error} />;
  if (!asset) return <EmptyState title="Asset nicht gefunden" />;

  const doDelete = async (detach: boolean) => {
    setBusy(true);
    setDeleteError(null);
    try {
      await del(`/api/v1/assets/${asset.id}${detach ? "?detach_refs=true" : ""}`);
      toast("Asset gelöscht", "success");
      navigate("/assets");
    } catch (err) {
      setDeleteError(err);
      if (err instanceof ApiError && err.code === "conflict") {
        // keep dialog open and show the referencing assets
      } else {
        toast(errorMessage(err), "error");
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <div className="inline" style={{ marginBottom: 4 }}>
            <Link to="/assets" className="muted small">
              ← Assets
            </Link>
          </div>
          <h1>{asset.name}</h1>
          <div className="sub inline">
            <Badge tone="blue">{asset.asset_type_name || asset.asset_type}</Badge>
            <StatusBadge status={asset.status} statuses={statuses} />
            {asset.tags.map((tag) => (
              <span key={tag} className="tag">
                {tag}
              </span>
            ))}
          </div>
        </div>
        <div className="inline">
          {canEdit ? (
            <>
              <button className="btn btn-primary" onClick={() => setEditing(true)}>
                Bearbeiten
              </button>
              <button className="btn" onClick={() => setMerging(true)}>
                Zusammenführen
              </button>
              <button className="btn btn-danger" onClick={() => { setDeleteError(null); setDeleting(true); }}>
                Löschen
              </button>
            </>
          ) : null}
        </div>
      </div>

      <div className="split">
        <div>
          <div className="card">
            <div className="card-header">
              <h2>Felder</h2>
              <span className="muted small">{type?.name}</span>
            </div>
            <div className="card-body">
              {asset.description ? <p style={{ marginTop: 0 }}>{asset.description}</p> : null}
              {!type || (type.fields || []).length === 0 ? (
                <p className="muted small">Diesem Asset-Typ sind keine Custom Fields zugeordnet.</p>
              ) : (
                <div className="field-grid">
                  {(type.fields || []).map((field) => (
                    <div key={field.key} className="field" style={{ marginBottom: 14 }}>
                      <span className="label" style={{ color: "var(--muted)", fontWeight: 500 }}>
                        {field.label}
                        {field.unit ? ` (${field.unit})` : ""}
                      </span>
                      <div>
                        {field.type === "attachment" ? (
                          <AttachmentValues
                            ids={Array.isArray(asset.fields[field.key]) ? (asset.fields[field.key] as string[]) : []}
                            attachments={attachments}
                          />
                        ) : (
                          <FieldValue field={field} value={asset.fields[field.key]} />
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Anhänge</h2>
              {canEdit ? (
                <label className="btn btn-sm">
                  {uploading ? <span className="spinner" /> : null} Datei hinzufügen
                  <input
                    type="file"
                    hidden
                    disabled={uploading}
                    onChange={async (e) => {
                      const file = e.target.files?.[0];
                      e.target.value = "";
                      if (!file) return;
                      setUploading(true);
                      try {
                        const form = new FormData();
                        form.append("file", file);
                        await api<Attachment>(`/api/v1/assets/${asset.id}/attachments`, { method: "POST", body: form });
                        toast("Datei hochgeladen", "success");
                        load();
                      } catch (err) {
                        toast(errorMessage(err), "error");
                      } finally {
                        setUploading(false);
                      }
                    }}
                  />
                </label>
              ) : null}
            </div>
            <div className="card-body">
              {attachments.length === 0 ? (
                <span className="muted small">Keine Anhänge.</span>
              ) : (
                <div className="attachment-list">
                  {attachments.map((file) => (
                    <div key={file.id} className="attachment-item">
                      <span className="name">{file.filename}</span>
                      {file.field_key ? <Badge>{file.field_key}</Badge> : <Badge>allgemein</Badge>}
                      <span className="muted small">{formatBytes(file.size)}</span>
                      <span className="muted small">{formatDateTime(file.created_at)}</span>
                      <a className="btn btn-sm" href={`/api/v1/attachments/${file.id}/download`}>
                        Download
                      </a>
                      {canEdit ? (
                        <button
                          className="btn btn-sm btn-ghost"
                          onClick={async () => {
                            if (!window.confirm(`Anhang "${file.filename}" löschen?`)) return;
                            await del(`/api/v1/attachments/${file.id}`);
                            load();
                          }}
                        >
                          ✕
                        </button>
                      ) : null}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Änderungshistorie</h2>
              <span className="muted small">{historyTotal} Einträge</span>
            </div>
            <div className="card-body tight">
              {history.length === 0 ? (
                <EmptyState title="Noch keine Änderungen" />
              ) : (
                <div className="table-wrap">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>Zeitpunkt</th>
                        <th>Akteur</th>
                        <th>Feld</th>
                        <th>Alt</th>
                        <th>Neu</th>
                      </tr>
                    </thead>
                    <tbody>
                      {history.map((entry) => (
                        <tr key={entry.id}>
                          <td className="muted small">{formatDateTime(entry.changed_at)}</td>
                          <td className="small">
                            {entry.actor}
                            {entry.source ? <div className="muted small">{entry.source}</div> : null}
                          </td>
                          <td>
                            {entry.label || entry.field}
                            <div className="muted small">{entry.change_type}</div>
                          </td>
                          <td className="mono small" style={{ maxWidth: 220, wordBreak: "break-word" }}>
                            {historyValue(entry.old_value)}
                          </td>
                          <td className="mono small" style={{ maxWidth: 220, wordBreak: "break-word" }}>
                            {historyValue(entry.new_value)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              <Pagination page={historyPage} pages={historyPages} total={historyTotal} onPage={setHistoryPage} />
            </div>
          </div>
        </div>

        <div>
          <div className="card">
            <div className="card-header">
              <h2>Stammdaten</h2>
            </div>
            <div className="card-body">
              <div className="kv">
                <div>ID</div>
                <div className="mono small" style={{ wordBreak: "break-all" }}>
                  {asset.id}
                </div>
                <div>Asset-Typ</div>
                <div>{asset.asset_type_name}</div>
                <div>Status</div>
                <div>
                  <StatusBadge status={asset.status} statuses={statuses} />
                </div>
                <div>Erstellt</div>
                <div>{formatDateTime(asset.created_at)}</div>
                <div>Aktualisiert</div>
                <div>{formatDateTime(asset.updated_at)}</div>
                <div>Letzte Inventarisierung</div>
                <div>{formatDateTime(asset.last_inventory_at)}</div>
                {asset.inventory_source ? (
                  <>
                    <div>Inventarquelle</div>
                    <div>{asset.inventory_source}</div>
                  </>
                ) : null}
              </div>
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Externe Identifikatoren</h2>
            </div>
            <div className="card-body">
              {asset.external_identifiers.length === 0 ? (
                <span className="muted small">Keine Identifikatoren.</span>
              ) : (
                <div className="row-gap" style={{ gap: 6 }}>
                  {asset.external_identifiers.map((identifier) => (
                    <div key={identifier.id || identifier.source + identifier.external_id} className="attachment-item">
                      <Badge>{identifier.source}</Badge>
                      <span className="mono small" style={{ flex: 1 }}>
                        {identifier.external_id}
                      </span>
                      {canEdit ? (
                        <button
                          className="btn btn-sm btn-ghost"
                          onClick={async () => {
                            if (!identifier.id) return;
                            await del(`/api/v1/assets/${asset.id}/identifiers/${identifier.id}`);
                            load();
                          }}
                        >
                          ✕
                        </button>
                      ) : null}
                    </div>
                  ))}
                </div>
              )}
              {canEdit ? (
                <div className="inline" style={{ marginTop: 10 }}>
                  <TextInput
                    placeholder="Quelle"
                    value={newIdentifier.source}
                    onChange={(e) => setNewIdentifier({ ...newIdentifier, source: e.target.value })}
                    style={{ maxWidth: 110 }}
                  />
                  <TextInput
                    placeholder="Externe ID"
                    value={newIdentifier.external_id}
                    onChange={(e) => setNewIdentifier({ ...newIdentifier, external_id: e.target.value })}
                    style={{ maxWidth: 150 }}
                  />
                  <button
                    className="btn btn-sm"
                    disabled={!newIdentifier.source.trim() || !newIdentifier.external_id.trim()}
                    onClick={async () => {
                      try {
                        await post(`/api/v1/assets/${asset.id}/identifiers`, newIdentifier);
                        setNewIdentifier({ source: "", external_id: "" });
                        load();
                      } catch (err) {
                        toast(errorMessage(err), "error");
                      }
                    }}
                  >
                    +
                  </button>
                </div>
              ) : null}
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Referenzen</h2>
            </div>
            <div className="card-body">
              <h3 className="small muted" style={{ marginBottom: 6 }}>
                Dieses Asset verweist auf
              </h3>
              {references.length === 0 ? (
                <span className="muted small">Keine Referenzen.</span>
              ) : (
                <div className="row-gap" style={{ gap: 5 }}>
                  {references.map((reference) => (
                    <div key={`${reference.field}-${reference.asset_id}`} className="small">
                      <Link to={`/assets/${reference.asset_id}`}>{reference.asset_name}</Link>{" "}
                      <span className="muted">über {reference.label}</span>
                    </div>
                  ))}
                </div>
              )}
              <hr className="hr" />
              <h3 className="small muted" style={{ marginBottom: 6 }}>
                Rückverweise
              </h3>
              {backlinks.length === 0 ? (
                <span className="muted small">Keine Rückverweise.</span>
              ) : (
                <div className="row-gap" style={{ gap: 5 }}>
                  {backlinks.map((link) => (
                    <div key={`${link.field}-${link.asset_id}`} className="small">
                      <Link to={`/assets/${link.asset_id}`}>{link.asset_name}</Link>{" "}
                      <span className="muted">über {link.label}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      </div>

      {editing ? (
        <AssetFormModal
          asset={asset}
          types={types}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            load();
            loadHistory();
          }}
        />
      ) : null}

      {deleting ? (
        <ConfirmDialog
          title="Asset löschen"
          message={
            <>
              <p>
                <strong>{asset.name}</strong> dauerhaft löschen?
              </p>
              {deleteError ? <ErrorBox error={deleteError} /> : null}
              {deleteError instanceof ApiError && Array.isArray((deleteError.details as any)?.references) ? (
                <div className="notice">
                  Folgende Assets referenzieren dieses Asset:
                  <ul>
                    {(deleteError.details as any).references.map((reference: ReferenceInfo) => (
                      <li key={`${reference.asset_id}-${reference.field}`}>
                        {reference.asset_name} über {reference.label}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
            </>
          }
          confirmLabel={deleteError ? "Referenzen lösen & löschen" : "Löschen"}
          busy={busy}
          onCancel={() => setDeleting(false)}
          onConfirm={() => doDelete(Boolean(deleteError))}
        />
      ) : null}

      {merging ? (
        <MergeModal
          target={asset}
          onClose={() => setMerging(false)}
          onMerged={() => {
            setMerging(false);
            load();
            loadHistory();
          }}
        />
      ) : null}
    </div>
  );
}

function AttachmentValues({ ids, attachments }: { ids: string[]; attachments: Attachment[] }) {
  if (ids.length === 0) return <span className="muted">–</span>;
  return (
    <div className="row-gap" style={{ gap: 4 }}>
      {ids.map((id) => {
        const file = attachments.find((attachment) => attachment.id === id);
        if (!file) return <span key={id} className="muted small">Unbekannter Anhang</span>;
        return (
          <a key={id} href={`/api/v1/attachments/${id}/download`} className="small">
            {file.filename} <span className="muted">({formatBytes(file.size)})</span>
          </a>
        );
      })}
    </div>
  );
}

interface MergeConflict {
  field: string;
  label: string;
  target_value: unknown;
  source_value: unknown;
}

function MergeModal({ target, onClose, onMerged }: { target: Asset; onClose: () => void; onMerged: () => void }) {
  const toast = useToast();
  const [query, setQuery] = useState("");
  const [candidates, setCandidates] = useState<Asset[]>([]);
  const [sourceID, setSourceID] = useState("");
  const [conflicts, setConflicts] = useState<MergeConflict[]>([]);
  const [resolutions, setResolutions] = useState<Record<string, "target" | "source">>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    get<{ items: Asset[] }>(`/api/v1/assets?per_page=20&q=${encodeURIComponent(query)}`)
      .then((page) => setCandidates(page.items.filter((asset) => asset.id !== target.id)))
      .catch(() => {});
  }, [query, target.id]);

  const merge = async () => {
    if (!sourceID) return;
    setBusy(true);
    setError(null);
    try {
      await post(`/api/v1/assets/${target.id}/merge`, { source_asset_id: sourceID, resolutions });
      toast("Assets zusammengeführt", "success");
      onMerged();
    } catch (err) {
      if (err instanceof ApiError && err.code === "merge_conflicts") {
        const details = err.details as { conflicts?: MergeConflict[] };
        setConflicts(details?.conflicts || []);
        const defaults: Record<string, "target" | "source"> = {};
        for (const conflict of details?.conflicts || []) defaults[conflict.field] = "target";
        setResolutions(defaults);
      } else {
        setError(err);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title="Assets zusammenführen"
      onClose={onClose}
      wide
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Abbrechen
          </button>
          <button className="btn btn-primary" onClick={merge} disabled={busy || !sourceID}>
            {busy ? <span className="spinner" /> : null} Zusammenführen
          </button>
        </>
      }
    >
      <div className="notice info">
        Ziel-Asset: <strong>{target.name}</strong>. Das Quell-Asset wird danach gelöscht. Identifikatoren, Tags, Anhänge,
        Referenzen und Historie werden übernommen.
      </div>
      <ErrorBox error={error} />
      <Field label="Quell-Asset suchen">
        <TextInput value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Name oder Suchbegriff" />
      </Field>
      <div className="row-gap" style={{ maxHeight: 220, overflowY: "auto", marginBottom: 12 }}>
        {candidates.map((candidate) => (
          <label key={candidate.id} className={`template-option${sourceID === candidate.id ? " selected" : ""}`}>
            <input
              type="radio"
              name="merge-source"
              checked={sourceID === candidate.id}
              onChange={() => {
                setSourceID(candidate.id);
                setConflicts([]);
              }}
            />
            <span>
              <strong>{candidate.name}</strong>
              <div className="muted small">
                {candidate.asset_type_name} · {candidate.id.slice(0, 8)}
              </div>
            </span>
          </label>
        ))}
        {candidates.length === 0 ? <span className="muted small">Keine Kandidaten gefunden.</span> : null}
      </div>
      {conflicts.length > 0 ? (
        <>
          <h3 style={{ marginBottom: 8 }}>Konflikte bewusst auflösen</h3>
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Feld</th>
                  <th>Ziel</th>
                  <th>Quelle</th>
                  <th>Übernehmen</th>
                </tr>
              </thead>
              <tbody>
                {conflicts.map((conflict) => (
                  <tr key={conflict.field}>
                    <td>{conflict.label}</td>
                    <td className="mono small">{JSON.stringify(conflict.target_value)}</td>
                    <td className="mono small">{JSON.stringify(conflict.source_value)}</td>
                    <td>
                      <Select
                        value={resolutions[conflict.field] || "target"}
                        onChange={(e) =>
                          setResolutions({ ...resolutions, [conflict.field]: e.target.value as "target" | "source" })
                        }
                      >
                        <option value="target">Ziel behalten</option>
                        <option value="source">Quelle übernehmen</option>
                      </Select>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      ) : null}
    </Modal>
  );
}
