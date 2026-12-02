import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  AssetType,
  AssetTypeField,
  CustomField,
  del,
  downloadFile,
  FIELD_TYPE_LABELS,
  formatDateTime,
  get,
  patch,
  post,
  put,
  TableColumn,
  Tag,
  TemplateConflict,
  TemplateReport,
  TemplateSummary,
} from "./api";
import { DynamicFieldInput } from "./fields";
import {
  Badge,
  Checkbox,
  ConfirmDialog,
  EmptyState,
  ErrorBox,
  Field,
  Loading,
  Modal,
  Select,
  TextInput,
  errorMessage,
  useToast,
  validationDetails,
} from "./ui";

/* ================= asset types ================= */

export function AssetTypesPage({ meRole }: { meRole: string }) {
  const toast = useToast();
  const [types, setTypes] = useState<AssetType[]>([]);
  const [fields, setFields] = useState<CustomField[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [editing, setEditing] = useState<AssetType | "new" | null>(null);
  const [deleting, setDeleting] = useState<AssetType | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    Promise.all([get<{ items: AssetType[] }>("/api/v1/asset-types"), get<{ items: CustomField[] }>("/api/v1/custom-fields")])
      .then(([typePage, fieldPage]) => {
        setTypes(typePage.items);
        setFields(fieldPage.items);
        setError(null);
      })
      .catch(setError)
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const canManage = meRole === "admin";

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Asset-Typen</h1>
          <div className="sub">Typen gruppieren Assets und bestimmen die sichtbaren Custom Fields.</div>
        </div>
        {canManage ? (
          <button className="btn btn-primary" onClick={() => setEditing("new")}>
            + Neuer Asset-Typ
          </button>
        ) : null}
      </div>
      <ErrorBox error={error} />
      <div className="card">
        {loading ? (
          <Loading />
        ) : types.length === 0 ? (
          <EmptyState title="Keine Asset-Typen" hint="Importiere eine Vorlage oder erstelle einen Typ." />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>API-Schlüssel</th>
                  <th>Felder</th>
                  <th>Assets</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {types.map((type) => (
                  <tr key={type.id}>
                    <td>
                      <strong>{type.name}</strong>
                      {type.description ? <div className="muted small">{type.description}</div> : null}
                    </td>
                    <td className="mono">{type.key}</td>
                    <td>{type.field_count}</td>
                    <td>{type.asset_count}</td>
                    <td>
                      <div className="actions">
                        <button className="btn btn-sm" onClick={() => setEditing(type)}>
                          {canManage ? "Bearbeiten" : "Ansehen"}
                        </button>
                        <button
                          className="btn btn-sm"
                          onClick={async () => {
                            try {
                              const doc = await post<unknown>("/api/v1/templates/export", { asset_type_ids: [type.id] });
                              const blob = new Blob([JSON.stringify(doc, null, 2)], { type: "application/json" });
                              const url = URL.createObjectURL(blob);
                              const anchor = document.createElement("a");
                              anchor.href = url;
                              anchor.download = `${type.key}-template.json`;
                              anchor.click();
                              URL.revokeObjectURL(url);
                            } catch (err) {
                              toast(errorMessage(err), "error");
                            }
                          }}
                        >
                          Als Vorlage
                        </button>
                        {canManage ? (
                          <button className="btn btn-sm btn-danger" onClick={() => setDeleting(type)}>
                            Löschen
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
      </div>

      {editing ? (
        <AssetTypeModal
          type={editing === "new" ? null : editing}
          fields={fields}
          readOnly={!canManage}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            load();
          }}
        />
      ) : null}

      {deleting ? (
        <ConfirmDialog
          title="Asset-Typ löschen"
          confirmLabel="Löschen"
          message={
            <>
              <strong>{deleting.name}</strong> löschen? Nur möglich, wenn keine Assets diesen Typ verwenden.
            </>
          }
          busy={busy}
          onCancel={() => setDeleting(null)}
          onConfirm={async () => {
            setBusy(true);
            try {
              await del(`/api/v1/asset-types/${deleting.id}`);
              setDeleting(null);
              toast("Asset-Typ gelöscht", "success");
              load();
            } catch (err) {
              toast(errorMessage(err), "error");
            } finally {
              setBusy(false);
            }
          }}
        />
      ) : null}
    </div>
  );
}

function AssetTypeModal({
  type,
  fields,
  readOnly,
  onClose,
  onSaved,
}: {
  type: AssetType | null;
  fields: CustomField[];
  readOnly: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  const toast = useToast();
  const [name, setName] = useState(type?.name || "");
  const [key, setKey] = useState(type?.key || "");
  const [description, setDescription] = useState(type?.description || "");
  const [icon, setIcon] = useState(type?.icon || "");
  const [detail, setDetail] = useState<AssetType | null>(null);
  const [assignments, setAssignments] = useState<AssetTypeField[]>([]);
  const [addField, setAddField] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!type) return;
    get<AssetType>(`/api/v1/asset-types/${type.id}`)
      .then((data) => {
        setDetail(data);
        setAssignments(data.fields || []);
      })
      .catch(setError);
  }, [type]);

  const available = fields.filter((field) => !assignments.some((assignment) => assignment.field_id === field.id));

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      let saved: AssetType;
      if (type) {
        saved = await patch<AssetType>(`/api/v1/asset-types/${type.id}`, { name, description, icon });
        if (!readOnly) {
          await put(`/api/v1/asset-types/${saved.id}/fields`, {
            fields: assignments.map((assignment, index) => ({
              field: assignment.field_id,
              required: assignment.required,
              position: (index + 1) * 10,
            })),
          });
        }
      } else {
        saved = await post<AssetType>("/api/v1/asset-types", { key, name, description, icon });
        if (assignments.length) {
          await put(`/api/v1/asset-types/${saved.id}/fields`, {
            fields: assignments.map((assignment, index) => ({
              field: assignment.field_id,
              required: assignment.required,
              position: (index + 1) * 10,
            })),
          });
        }
      }
      toast(type ? "Asset-Typ gespeichert" : "Asset-Typ erstellt", "success");
      onSaved();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={type ? `Asset-Typ: ${type.name}` : "Neuer Asset-Typ"}
      onClose={onClose}
      wide
      footer={
        readOnly ? (
          <button className="btn" onClick={onClose}>
            Schließen
          </button>
        ) : (
          <>
            <button className="btn" onClick={onClose} disabled={busy}>
              Abbrechen
            </button>
            <button className="btn btn-primary" onClick={save} disabled={busy || !name.trim() || (!type && !key.trim())}>
              {busy ? <span className="spinner" /> : null} Speichern
            </button>
          </>
        )
      }
    >
      <ErrorBox error={error} />
      <div className="form-grid">
        <Field label="Name" required>
          <TextInput value={name} onChange={(e) => setName(e.target.value)} disabled={readOnly} />
        </Field>
        <Field label="API-Schlüssel" required hint={type ? "Unveränderlich" : "z. B. physical_server"}>
          <TextInput value={key} onChange={(e) => setKey(e.target.value)} disabled={readOnly || Boolean(type)} />
        </Field>
        <Field label="Icon" hint="Optionaler Name, z. B. server">
          <TextInput value={icon} onChange={(e) => setIcon(e.target.value)} disabled={readOnly} />
        </Field>
        <Field label="Beschreibung" className="span-2">
          <textarea className="textarea" value={description} onChange={(e) => setDescription(e.target.value)} disabled={readOnly} />
        </Field>
      </div>

      {type ? (
        <>
          <hr className="hr" />
          <div className="inline" style={{ justifyContent: "space-between", marginBottom: 8 }}>
            <h3>Zugeordnete Felder</h3>
            <span className="muted small">{assignments.length} Feld(er)</span>
          </div>
          {assignments.length === 0 ? (
            <p className="muted small">Keine Felder zugeordnet.</p>
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>Feld</th>
                    <th>Typ</th>
                    <th>Pflicht</th>
                    <th style={{ width: 90 }}>Reihenfolge</th>
                    {readOnly ? null : <th />}
                  </tr>
                </thead>
                <tbody>
                  {assignments.map((assignment, index) => (
                    <tr key={assignment.field_id}>
                      <td>
                        {assignment.label}
                        <div className="muted small mono">{assignment.key}</div>
                      </td>
                      <td>{FIELD_TYPE_LABELS[assignment.type] || assignment.type}</td>
                      <td>
                        <input
                          type="checkbox"
                          checked={assignment.required}
                          disabled={readOnly}
                          onChange={(e) =>
                            setAssignments(
                              assignments.map((item, i) => (i === index ? { ...item, required: e.target.checked } : item)),
                            )
                          }
                        />
                      </td>
                      <td>
                        <div className="inline" style={{ gap: 3 }}>
                          <button
                            className="btn btn-sm"
                            disabled={readOnly || index === 0}
                            onClick={() => {
                              const next = [...assignments];
                              [next[index - 1], next[index]] = [next[index], next[index - 1]];
                              setAssignments(next);
                            }}
                          >
                            ↑
                          </button>
                          <button
                            className="btn btn-sm"
                            disabled={readOnly || index === assignments.length - 1}
                            onClick={() => {
                              const next = [...assignments];
                              [next[index + 1], next[index]] = [next[index], next[index + 1]];
                              setAssignments(next);
                            }}
                          >
                            ↓
                          </button>
                        </div>
                      </td>
                      {readOnly ? null : (
                        <td>
                          <button
                            className="btn btn-sm btn-ghost"
                            onClick={() => setAssignments(assignments.filter((_, i) => i !== index))}
                          >
                            ✕
                          </button>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {readOnly ? null : (
            <div className="inline" style={{ marginTop: 10 }}>
              <Select value={addField} onChange={(e) => setAddField(e.target.value)} style={{ maxWidth: 320 }}>
                <option value="">Custom Field auswählen…</option>
                {available.map((field) => (
                  <option key={field.id} value={field.id}>
                    {field.label} ({field.key})
                  </option>
                ))}
              </Select>
              <button
                className="btn"
                disabled={!addField}
                onClick={() => {
                  const field = fields.find((item) => item.id === addField);
                  if (!field) return;
                  setAssignments([
                    ...assignments,
                    {
                      field_id: field.id,
                      key: field.key,
                      label: field.label,
                      type: field.type,
                      required: false,
                      position: (assignments.length + 1) * 10,
                      unit: field.unit,
                    },
                  ]);
                  setAddField("");
                }}
              >
                Zuordnen
              </button>
            </div>
          )}
        </>
      ) : (
        <p className="muted small">Felder können nach dem Erstellen des Typs zugeordnet werden.</p>
      )}
    </Modal>
  );
}

/* ================= custom fields ================= */

export function CustomFieldsPage({ meRole }: { meRole: string }) {
  const toast = useToast();
  const [fields, setFields] = useState<CustomField[]>([]);
  const [types, setTypes] = useState<AssetType[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [editing, setEditing] = useState<CustomField | "new" | null>(null);
  const [deleting, setDeleting] = useState<CustomField | null>(null);
  const [deleteInfo, setDeleteInfo] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    Promise.all([get<{ items: CustomField[] }>("/api/v1/custom-fields"), get<{ items: AssetType[] }>("/api/v1/asset-types")])
      .then(([fieldPage, typePage]) => {
        setFields(fieldPage.items);
        setTypes(typePage.items);
        setError(null);
      })
      .catch(setError)
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    load();
  }, [load]);
  const canManage = meRole === "admin";

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Custom Fields</h1>
          <div className="sub">Globale Felddefinitionen, die beliebig vielen Asset-Typen zugeordnet werden.</div>
        </div>
        {canManage ? (
          <button className="btn btn-primary" onClick={() => setEditing("new")}>
            + Neues Feld
          </button>
        ) : null}
      </div>
      <ErrorBox error={error} />
      <div className="card">
        {loading ? (
          <Loading />
        ) : fields.length === 0 ? (
          <EmptyState title="Keine Custom Fields" hint="Importiere eine Vorlage oder lege ein Feld an." />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Bezeichnung</th>
                  <th>API-Schlüssel</th>
                  <th>Typ</th>
                  <th>Einheit</th>
                  <th>Typen</th>
                  <th>Historie</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {fields.map((field) => (
                  <tr key={field.id}>
                    <td>
                      <strong>{field.label}</strong>
                      {field.description ? <div className="muted small">{field.description}</div> : null}
                    </td>
                    <td className="mono">{field.key}</td>
                    <td>{FIELD_TYPE_LABELS[field.type] || field.type}</td>
                    <td>{field.unit || "–"}</td>
                    <td>{field.usage_count || 0}</td>
                    <td>{field.history_enabled ? <Badge tone="green">aktiv</Badge> : <Badge>aus</Badge>}</td>
                    <td>
                      <div className="actions">
                        <button className="btn btn-sm" onClick={() => setEditing(field)}>
                          Bearbeiten
                        </button>
                        {canManage ? (
                          <button
                            className="btn btn-sm btn-danger"
                            onClick={() => {
                              setDeleteInfo(null);
                              setDeleting(field);
                            }}
                          >
                            Löschen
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
      </div>

      {editing ? (
        <CustomFieldModal
          field={editing === "new" ? null : editing}
          types={types}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            load();
          }}
        />
      ) : null}

      {deleting ? (
        <ConfirmDialog
          title="Custom Field löschen"
          confirmLabel={deleteInfo ? "Endgültig löschen" : "Löschen"}
          message={
            <>
              <p>
                <strong>{deleting.label}</strong> ({deleting.key}) löschen?
              </p>
              {deleteInfo ? (
                <div className="notice">{(deleteInfo as { message?: string }).message || "Es existieren noch Werte."}</div>
              ) : (
                <p className="muted small">Wenn das Feld verwendet wird, werden die betroffenen Daten angezeigt.</p>
              )}
            </>
          }
          busy={busy}
          onCancel={() => {
            setDeleting(null);
            setDeleteInfo(null);
          }}
          onConfirm={async () => {
            setBusy(true);
            try {
              await del(`/api/v1/custom-fields/${deleting.id}${deleteInfo ? "?force=true" : ""}`);
              toast("Feld gelöscht", "success");
              setDeleting(null);
              setDeleteInfo(null);
              load();
            } catch (err) {
              if ((err as { code?: string }).code === "field_in_use") {
                setDeleteInfo(err);
              } else {
                toast(errorMessage(err), "error");
              }
            } finally {
              setBusy(false);
            }
          }}
        />
      ) : null}
    </div>
  );
}

const EMPTY_FIELD: CustomField = {
  id: "",
  key: "",
  label: "",
  type: "text",
  description: "",
  help_text: "",
  unit: "",
  validation: {},
  columns: [],
  history_enabled: true,
  position: 0,
  created_at: "",
  updated_at: "",
};

function CustomFieldModal({
  field,
  types,
  onClose,
  onSaved,
}: {
  field: CustomField | null;
  types: AssetType[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const toast = useToast();
  const [key, setKey] = useState(field?.key || "");
  const [label, setLabel] = useState(field?.label || "");
  const [type, setType] = useState(field?.type || "text");
  const [description, setDescription] = useState(field?.description || "");
  const [helpText, setHelpText] = useState(field?.help_text || "");
  const [unit, setUnit] = useState(field?.unit || "");
  const [historyEnabled, setHistoryEnabled] = useState(field?.history_enabled ?? true);
  const [validation, setValidation] = useState<Record<string, unknown>>(field?.validation ? { ...field.validation } : {});
  const [columns, setColumns] = useState<TableColumn[]>(field?.columns ? [...field.columns] : []);
  const [defaultValue, setDefaultValue] = useState<unknown>(field?.default_value ?? null);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [optionsText, setOptionsText] = useState(
    Array.isArray(field?.validation?.options) ? (field!.validation.options as string[]).join("\n") : "",
  );

  const setRule = (name: string, value: unknown) => {
    const next = { ...validation };
    if (value === "" || value === undefined || value === null) delete next[name];
    else next[name] = value;
    setValidation(next);
  };

  const save = async () => {
    setBusy(true);
    setError(null);
    const payload: Record<string, unknown> = {
      key,
      label,
      type,
      description,
      help_text: helpText,
      unit,
      history_enabled: historyEnabled,
      validation,
      columns,
      default_value: defaultValue,
    };
    try {
      if (field) {
        await patch(`/api/v1/custom-fields/${field.id}`, payload);
      } else {
        await post("/api/v1/custom-fields", payload);
      }
      toast(field ? "Feld gespeichert" : "Feld erstellt", "success");
      onSaved();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  const errorFor = (name: string) => validationDetails(error).find((detail) => detail.field === name)?.message;

  return (
    <Modal
      title={field ? `Custom Field: ${field.label}` : "Neues Custom Field"}
      onClose={onClose}
      wide
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Abbrechen
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || !label.trim() || (!field && !key.trim())}>
            {busy ? <span className="spinner" /> : null} Speichern
          </button>
        </>
      }
    >
      <ErrorBox error={error} />
      <div className="form-grid">
        <Field label="Bezeichnung" required error={errorFor("label")}>
          <TextInput value={label} onChange={(e) => setLabel(e.target.value)} />
        </Field>
        <Field
          label="API-Schlüssel"
          required
          hint={field ? "Unveränderlich" : "a-z, 0-9, _ ; z. B. ram_mb"}
          error={errorFor("key")}
        >
          <TextInput value={key} onChange={(e) => setKey(e.target.value)} disabled={Boolean(field)} />
        </Field>
        <Field label="Datentyp" required error={errorFor("type")}>
          <Select
            value={type}
            onChange={(e) => {
              setType(e.target.value);
              setDefaultValue(null);
            }}
          >
            {Object.entries(FIELD_TYPE_LABELS).map(([value, labelText]) => (
              <option key={value} value={value}>
                {labelText}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Einheit" hint="Optional, z. B. MB">
          <TextInput value={unit} onChange={(e) => setUnit(e.target.value)} />
        </Field>
        <Field label="Beschreibung" className="span-2">
          <textarea className="textarea" value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
        <Field label="Hilfetext" className="span-2">
          <TextInput value={helpText} onChange={(e) => setHelpText(e.target.value)} />
        </Field>
      </div>

      <hr className="hr" />
      <h3 style={{ marginBottom: 8 }}>Validierung</h3>
      <div className="form-grid">
        {(type === "text" || type === "textarea") && (
          <>
            <Field label="Minimale Länge">
              <TextInput
                type="number"
                value={String(validation.min_length ?? "")}
                onChange={(e) => setRule("min_length", e.target.value === "" ? "" : Number(e.target.value))}
              />
            </Field>
            <Field label="Maximale Länge">
              <TextInput
                type="number"
                value={String(validation.max_length ?? "")}
                onChange={(e) => setRule("max_length", e.target.value === "" ? "" : Number(e.target.value))}
              />
            </Field>
            {type === "text" ? (
              <Field label="Regex" className="span-2" error={errorFor("regex")}>
                <TextInput value={String(validation.regex ?? "")} onChange={(e) => setRule("regex", e.target.value)} />
              </Field>
            ) : null}
          </>
        )}
        {(type === "integer" || type === "decimal") && (
          <>
            <Field label="Minimum">
              <TextInput
                type="number"
                value={String(validation.min ?? "")}
                onChange={(e) => setRule("min", e.target.value === "" ? "" : Number(e.target.value))}
              />
            </Field>
            <Field label="Maximum">
              <TextInput
                type="number"
                value={String(validation.max ?? "")}
                onChange={(e) => setRule("max", e.target.value === "" ? "" : Number(e.target.value))}
              />
            </Field>
            {type === "decimal" ? (
              <Field label="Nachkommastellen">
                <TextInput
                  type="number"
                  value={String(validation.decimals ?? "")}
                  onChange={(e) => setRule("decimals", e.target.value === "" ? "" : Number(e.target.value))}
                />
              </Field>
            ) : null}
          </>
        )}
        {(type === "select" || type === "multiselect") && (
          <>
            <Field label="Optionen" required hint="Eine Option pro Zeile" className="span-2" error={errorFor("validation")}>
              <textarea
                className="textarea"
                value={optionsText}
                onChange={(e) => {
                  setOptionsText(e.target.value);
                  const options = e.target.value.split("\n").map((line) => line.trim()).filter(Boolean);
                  setRule("options", options);
                }}
              />
            </Field>
            {type === "multiselect" ? (
              <Field label="Maximale Anzahl">
                <TextInput
                  type="number"
                  value={String(validation.max_items ?? "")}
                  onChange={(e) => setRule("max_items", e.target.value === "" ? "" : Number(e.target.value))}
                />
              </Field>
            ) : null}
          </>
        )}
        {type === "url" && (
          <Field label="Erlaubte Schemata" hint="Kommagetrennt, Standard: http, https" className="span-2">
            <TextInput
              value={Array.isArray(validation.schemes) ? (validation.schemes as string[]).join(", ") : ""}
              onChange={(e) =>
                setRule(
                  "schemes",
                  e.target.value.split(",").map((item) => item.trim()).filter(Boolean),
                )
              }
            />
          </Field>
        )}
        {type === "ip" && (
          <Field label="IP-Version">
            <Select value={String(validation.version ?? "any")} onChange={(e) => setRule("version", e.target.value === "any" ? "" : e.target.value)}>
              <option value="any">IPv4 und IPv6</option>
              <option value="ipv4">Nur IPv4</option>
              <option value="ipv6">Nur IPv6</option>
            </Select>
          </Field>
        )}
        {(type === "date" || type === "datetime") && (
          <>
            <Field label="Frühestes Datum">
              <TextInput type="date" value={String(validation.min ?? "")} onChange={(e) => setRule("min", e.target.value)} />
            </Field>
            <Field label="Spätestes Datum">
              <TextInput type="date" value={String(validation.max ?? "")} onChange={(e) => setRule("max", e.target.value)} />
            </Field>
          </>
        )}
        {(type === "asset_ref" || type === "asset_refs") && (
          <>
            <Field label="Erlaubte Asset-Typen" hint="Leer = alle Typen" className="span-2">
              <div className="inline">
                {types.map((assetType) => {
                  const allowed = Array.isArray(validation.allowed_asset_types)
                    ? (validation.allowed_asset_types as string[])
                    : [];
                  return (
                    <Checkbox
                      key={assetType.id}
                      checked={allowed.includes(assetType.key)}
                      label={assetType.name}
                      onChange={(checked) =>
                        setRule(
                          "allowed_asset_types",
                          checked ? [...allowed, assetType.key] : allowed.filter((item) => item !== assetType.key),
                        )
                      }
                    />
                  );
                })}
              </div>
            </Field>
            {type === "asset_refs" ? (
              <Field label="Maximale Anzahl">
                <TextInput
                  type="number"
                  value={String(validation.max_items ?? "")}
                  onChange={(e) => setRule("max_items", e.target.value === "" ? "" : Number(e.target.value))}
                />
              </Field>
            ) : null}
          </>
        )}
        {type === "attachment" && (
          <>
            <Field label="Erlaubte Dateiendungen" hint="Kommagetrennt, leer = alle">
              <TextInput
                value={Array.isArray(validation.allowed_extensions) ? (validation.allowed_extensions as string[]).join(", ") : ""}
                onChange={(e) =>
                  setRule(
                    "allowed_extensions",
                    e.target.value.split(",").map((item) => item.trim()).filter(Boolean),
                  )
                }
              />
            </Field>
            <Field label="Maximale Dateigröße (MB)">
              <TextInput
                type="number"
                value={String(validation.max_size_mb ?? "")}
                onChange={(e) => setRule("max_size_mb", e.target.value === "" ? "" : Number(e.target.value))}
              />
            </Field>
          </>
        )}
      </div>

      {type === "table" ? (
        <>
          <hr className="hr" />
          <div className="inline" style={{ justifyContent: "space-between", marginBottom: 8 }}>
            <h3>Spalten</h3>
            <button
              className="btn btn-sm"
              onClick={() =>
                setColumns([
                  ...columns,
                  { key: `column_${columns.length + 1}`, label: "", type: "text", required: false, validation: {} },
                ])
              }
            >
              + Spalte
            </button>
          </div>
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Schlüssel</th>
                  <th>Bezeichnung</th>
                  <th>Typ</th>
                  <th>Optionen (Select)</th>
                  <th>Pflicht</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {columns.map((column, index) => (
                  <tr key={index}>
                    <td>
                      <input
                        className="input"
                        value={column.key}
                        onChange={(e) => setColumns(columns.map((item, i) => (i === index ? { ...item, key: e.target.value } : item)))}
                      />
                    </td>
                    <td>
                      <input
                        className="input"
                        value={column.label}
                        onChange={(e) => setColumns(columns.map((item, i) => (i === index ? { ...item, label: e.target.value } : item)))}
                      />
                    </td>
                    <td>
                      <Select
                        value={column.type}
                        onChange={(e) => setColumns(columns.map((item, i) => (i === index ? { ...item, type: e.target.value } : item)))}
                      >
                        {["text", "textarea", "integer", "decimal", "boolean", "date", "select", "asset_ref"].map((option) => (
                          <option key={option} value={option}>
                            {FIELD_TYPE_LABELS[option] || option}
                          </option>
                        ))}
                      </Select>
                    </td>
                    <td>
                      {column.type === "select" ? (
                        <input
                          className="input"
                          placeholder="A, B, C"
                          value={Array.isArray(column.validation?.options) ? (column.validation?.options as string[]).join(", ") : ""}
                          onChange={(e) =>
                            setColumns(
                              columns.map((item, i) =>
                                i === index
                                  ? {
                                      ...item,
                                      validation: {
                                        ...(item.validation || {}),
                                        options: e.target.value.split(",").map((option) => option.trim()).filter(Boolean),
                                      },
                                    }
                                  : item,
                              ),
                            )
                          }
                        />
                      ) : null}
                    </td>
                    <td>
                      <input
                        type="checkbox"
                        checked={Boolean(column.required)}
                        onChange={(e) =>
                          setColumns(columns.map((item, i) => (i === index ? { ...item, required: e.target.checked } : item)))
                        }
                      />
                    </td>
                    <td>
                      <button className="btn btn-sm btn-ghost" onClick={() => setColumns(columns.filter((_, i) => i !== index))}>
                        ✕
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      ) : null}

      {type !== "attachment" && type !== "asset_ref" && type !== "asset_refs" ? (
        <>
          <hr className="hr" />
          <h3 style={{ marginBottom: 6 }}>Standardwert</h3>
          <DynamicFieldInput
            field={{
              key,
              label: "Standardwert",
              type,
              unit,
              validation,
              columns,
            }}
            value={defaultValue}
            onChange={setDefaultValue}
          />
        </>
      ) : null}

      <hr className="hr" />
      <Checkbox checked={historyEnabled} onChange={setHistoryEnabled} label="Historisierung aktiviert" />
      {field ? (
        <p className="muted small" style={{ marginTop: 8 }}>
          Ein Datentypwechsel wird nur durchgeführt, wenn alle vorhandenen Werte verlustfrei konvertiert werden können.
        </p>
      ) : null}
    </Modal>
  );
}

/* ================= templates ================= */

export function TemplatesPage({ meRole }: { meRole: string }) {
  const toast = useToast();
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [assetTypes, setAssetTypes] = useState<AssetType[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [viewing, setViewing] = useState<TemplateSummary | null>(null);
  const [content, setContent] = useState<string>("");
  const [showImport, setShowImport] = useState(false);
  const [importText, setImportText] = useState("");
  const [report, setReport] = useState<TemplateReport | null>(null);
  const [conflicts, setConflicts] = useState<TemplateConflict[]>([]);
  const [resolutions, setResolutions] = useState<Record<string, string>>({});
  const [importError, setImportError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [exportTypes, setExportTypes] = useState<string[]>([]);
  const canManage = meRole === "admin";

  const load = useCallback(() => {
    setLoading(true);
    Promise.all([get<{ items: TemplateSummary[] }>("/api/v1/templates"), get<{ items: AssetType[] }>("/api/v1/asset-types")])
      .then(([templatePage, typePage]) => {
        setTemplates(templatePage.items);
        setAssetTypes(typePage.items);
        setError(null);
      })
      .catch(setError)
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const parseInput = (): unknown => {
    const text = importText.trim();
    if (!text) throw new Error("Bitte eine JSON-Vorlage einfügen oder eine Datei wählen.");
    return JSON.parse(text);
  };

  const validateImport = async () => {
    setBusy(true);
    setImportError(null);
    setConflicts([]);
    setReport(null);
    try {
      const payload = parseInput();
      const result = await post<{ valid: boolean; report: TemplateReport; conflicts: TemplateConflict[] }>(
        "/api/v1/templates/validate",
        { content: payload },
      );
      setReport(result.report);
      setConflicts(result.conflicts);
      const defaults: Record<string, string> = {};
      for (const conflict of result.conflicts) defaults[conflictKey(conflict)] = "reuse";
      setResolutions(defaults);
      toast(result.valid ? "Vorlage ist gültig" : "Konflikte gefunden", result.valid ? "success" : "error");
    } catch (err) {
      setImportError(err);
    } finally {
      setBusy(false);
    }
  };

  const runImport = async () => {
    setBusy(true);
    setImportError(null);
    try {
      const payload = parseInput();
      await post("/api/v1/templates/import", { content: payload, resolutions });
      toast("Vorlage importiert", "success");
      setShowImport(false);
      setImportText("");
      setReport(null);
      setConflicts([]);
      load();
    } catch (err) {
      setImportError(err);
      const details = (err as { details?: { conflicts?: TemplateConflict[] } }).details;
      if (details?.conflicts) setConflicts(details.conflicts);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Vorlagen</h1>
          <div className="sub">Mitgelieferte und importierte Vorlagen. Vorlagen enthalten nur Definitionen, keine Assets.</div>
        </div>
        <div className="inline">
          {canManage ? (
            <>
              <button className="btn" onClick={() => setShowImport(true)}>
                Vorlage importieren
              </button>
              <button className="btn btn-primary" onClick={() => setExportTypes([])} disabled>
                Export unten
              </button>
            </>
          ) : null}
        </div>
      </div>
      <ErrorBox error={error} />

      <div className="card">
        <div className="card-header">
          <h2>Verfügbare Vorlagen</h2>
          <span className="muted small">{templates.length}</span>
        </div>
        {loading ? (
          <Loading />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Quelle</th>
                  <th>Felder</th>
                  <th>Asset-Typen</th>
                  <th>Version</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {templates.map((template) => (
                  <tr key={template.id}>
                    <td>
                      <strong>{template.name}</strong>
                      <div className="muted small">{template.description}</div>
                    </td>
                    <td>{template.builtin ? <Badge tone="blue">mitgeliefert</Badge> : <Badge>importiert</Badge>}</td>
                    <td>{template.field_count ?? "–"}</td>
                    <td>{template.asset_type_count ?? "–"}</td>
                    <td className="mono small">{template.version || "–"}</td>
                    <td>
                      <div className="actions">
                        <button
                          className="btn btn-sm"
                          onClick={async () => {
                            try {
                              const detail = await get<{ content: unknown }>(`/api/v1/templates/${template.id}`);
                              setViewing({ ...template, content: detail.content });
                            } catch (err) {
                              toast(errorMessage(err), "error");
                            }
                          }}
                        >
                          Ansehen
                        </button>
                        {!template.builtin && canManage ? (
                          <button
                            className="btn btn-sm btn-danger"
                            onClick={async () => {
                              if (!window.confirm(`Vorlage "${template.name}" löschen? Die importierten Felder bleiben erhalten.`)) return;
                              await del(`/api/v1/templates/${template.id}`);
                              load();
                            }}
                          >
                            Löschen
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
      </div>

      <div className="card">
        <div className="card-header">
          <h2>Eigene Vorlage exportieren</h2>
        </div>
        <div className="card-body">
          <p className="muted small">Wähle Asset-Typen; zugehörige Custom Fields werden automatisch mit exportiert.</p>
          <div className="inline" style={{ marginBottom: 10 }}>
            {assetTypes.map((type) => (
              <Checkbox
                key={type.id}
                checked={exportTypes.includes(type.id)}
                label={type.name}
                onChange={(checked) =>
                  setExportTypes(checked ? [...exportTypes, type.id] : exportTypes.filter((id) => id !== type.id))
                }
              />
            ))}
          </div>
          <button
            className="btn btn-primary"
            disabled={exportTypes.length === 0}
            onClick={async () => {
              try {
                const doc = await post<unknown>("/api/v1/templates/export", { asset_type_ids: exportTypes });
                const blob = new Blob([JSON.stringify(doc, null, 2)], { type: "application/json" });
                const url = URL.createObjectURL(blob);
                const anchor = document.createElement("a");
                anchor.href = url;
                anchor.download = "assetkit-template.json";
                anchor.click();
                URL.revokeObjectURL(url);
              } catch (err) {
                toast(errorMessage(err), "error");
              }
            }}
          >
            JSON herunterladen
          </button>
        </div>
      </div>

      {showImport ? (
        <Modal
          title="Vorlage importieren"
          onClose={() => setShowImport(false)}
          wide
          footer={
            <>
              <button className="btn" onClick={() => setShowImport(false)} disabled={busy}>
                Abbrechen
              </button>
              <button className="btn" onClick={validateImport} disabled={busy}>
                Validieren
              </button>
              <button className="btn btn-primary" onClick={runImport} disabled={busy || !importText.trim()}>
                Importieren
              </button>
            </>
          }
        >
          <ErrorBox error={importError} />
          <Field label="JSON-Vorlage" hint="Datei wählen oder JSON einfügen">
            <input
              type="file"
              accept=".json,application/json"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                setImportText(await file.text());
                setReport(null);
                setConflicts([]);
              }}
            />
            <textarea
              className="textarea mono"
              style={{ minHeight: 160, marginTop: 8 }}
              value={importText}
              onChange={(e) => setImportText(e.target.value)}
              placeholder='{ "format_version": 1, "name": "…", "custom_fields": [], "asset_types": [] }'
            />
          </Field>
          {report ? (
            <div className="notice info">
              <strong>{report.template}</strong>: {report.created_fields.length} Feld(er) neu, {report.reused_fields.length} wiederverwendet,{" "}
              {report.created_asset_types.length} Asset-Typ(en) neu, {report.reused_asset_types.length} wiederverwendet.
            </div>
          ) : null}
          {conflicts.length > 0 ? (
            <>
              <h3 style={{ marginBottom: 8 }}>Konflikte</h3>
              <div className="row-gap">
                {conflicts.map((conflict) => (
                  <div key={`${conflict.kind}-${conflict.key}`} className="inline" style={{ justifyContent: "space-between" }}>
                    <div>
                      <strong>{conflict.key}</strong>
                      <div className="muted small">
                        {conflict.kind}: {conflict.message}
                      </div>
                    </div>
                    <Select
                      value={resolutions[conflictKey(conflict)] || "reuse"}
                      onChange={(e) => setResolutions({ ...resolutions, [conflictKey(conflict)]: e.target.value })}
                    >
                      <option value="reuse">Vorhandenes verwenden</option>
                      <option value="skip">Überspringen</option>
                      <option value="overwrite">Überschreiben</option>
                    </Select>
                  </div>
                ))}
              </div>
            </>
          ) : null}
        </Modal>
      ) : null}

      {viewing ? (
        <Modal
          title={`Vorlage: ${viewing.name}`}
          onClose={() => setViewing(null)}
          wide
          footer={
            <button
              className="btn"
              onClick={() => {
                const blob = new Blob([JSON.stringify(viewing.content, null, 2)], { type: "application/json" });
                const url = URL.createObjectURL(blob);
                const anchor = document.createElement("a");
                anchor.href = url;
                anchor.download = `${viewing.name.replace(/\s+/g, "-").toLowerCase()}.json`;
                anchor.click();
                URL.revokeObjectURL(url);
              }}
            >
              Herunterladen
            </button>
          }
        >
          <pre className="mono" style={{ maxHeight: 480, overflow: "auto", whiteSpace: "pre-wrap" }}>
            {JSON.stringify(viewing.content, null, 2)}
          </pre>
        </Modal>
      ) : null}
    </div>
  );
}

/* ================= tags ================= */

export function TagsPage({ meRole }: { meRole: string }) {
  const toast = useToast();
  const [tags, setTags] = useState<Tag[]>([]);
  const [name, setName] = useState("");
  const [editing, setEditing] = useState<Tag | null>(null);
  const [editName, setEditName] = useState("");
  const [error, setError] = useState<unknown>(null);
  const canEdit = meRole !== "viewer";

  const load = useCallback(() => {
    get<PageResponse>("/api/v1/tags")
      .then((page) => setTags(page.items))
      .catch(setError);
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Tags</h1>
          <div className="sub">Frei definierbare Schlagwörter für Assets.</div>
        </div>
      </div>
      <ErrorBox error={error} />
      {canEdit ? (
        <div className="card">
          <div className="card-body inline">
            <input
              className="input"
              placeholder="Neuer Tag"
              value={name}
              onChange={(e) => setName(e.target.value)}
              style={{ maxWidth: 260 }}
            />
            <button
              className="btn btn-primary"
              disabled={!name.trim()}
              onClick={async () => {
                try {
                  await post("/api/v1/tags", { name });
                  setName("");
                  load();
                } catch (err) {
                  toast(errorMessage(err), "error");
                }
              }}
            >
              Anlegen
            </button>
          </div>
        </div>
      ) : null}
      <div className="card">
        {tags.length === 0 ? (
          <EmptyState title="Keine Tags" />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Assets</th>
                  <th>Erstellt</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {tags.map((tag) => (
                  <tr key={tag.id}>
                    <td>
                      <span className="tag">{tag.name}</span>
                    </td>
                    <td>{tag.asset_count ?? 0}</td>
                    <td className="muted small">{formatDateTime(tag.created_at)}</td>
                    <td>
                      {canEdit ? (
                        <div className="actions">
                          <button
                            className="btn btn-sm"
                            onClick={() => {
                              setEditing(tag);
                              setEditName(tag.name);
                            }}
                          >
                            Umbenennen
                          </button>
                          <button
                            className="btn btn-sm btn-danger"
                            onClick={async () => {
                              if (!window.confirm(`Tag "${tag.name}" löschen? Er wird von allen Assets entfernt.`)) return;
                              await del(`/api/v1/tags/${tag.id}`);
                              load();
                            }}
                          >
                            Löschen
                          </button>
                        </div>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {editing ? (
        <Modal
          title="Tag umbenennen"
          onClose={() => setEditing(null)}
          footer={
            <>
              <button className="btn" onClick={() => setEditing(null)}>
                Abbrechen
              </button>
              <button
                className="btn btn-primary"
                onClick={async () => {
                  try {
                    await patch(`/api/v1/tags/${editing.id}`, { name: editName });
                    setEditing(null);
                    load();
                  } catch (err) {
                    toast(errorMessage(err), "error");
                  }
                }}
              >
                Speichern
              </button>
            </>
          }
        >
          <Field label="Name">
            <TextInput value={editName} onChange={(e) => setEditName(e.target.value)} />
          </Field>
        </Modal>
      ) : null}
    </div>
  );
}

interface PageResponse {
  items: Tag[];
}

function conflictKey(conflict: TemplateConflict): string {
  return conflict.kind === "asset_type" ? `type:${conflict.key}` : conflict.key;
}
