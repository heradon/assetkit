import React, { useCallback, useEffect, useState } from "react";
import {
  APIToken,
  AssetStatus,
  BackupInfo,
  del,
  downloadFile,
  formatBytes,
  formatDateTime,
  get,
  patch,
  post,
  Role,
  Settings,
  User,
} from "./api";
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
} from "./ui";

/* ================= users ================= */

const ROLES: { value: Role; label: string }[] = [
  { value: "admin", label: "Administrator" },
  { value: "editor", label: "Editor" },
  { value: "viewer", label: "Viewer" },
];

export function UsersPage() {
  const toast = useToast();
  const [users, setUsers] = useState<User[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [editing, setEditing] = useState<User | "new" | null>(null);
  const [deleting, setDeleting] = useState<User | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    get<{ items: User[] }>("/api/v1/users")
      .then((page) => {
        setUsers(page.items);
        setError(null);
      })
      .catch(setError)
      .finally(() => setLoading(false));
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Benutzer</h1>
          <div className="sub">Lokale Konten mit den Rollen Administrator, Editor und Viewer.</div>
        </div>
        <button className="btn btn-primary" onClick={() => setEditing("new")}>
          + Benutzer
        </button>
      </div>
      <ErrorBox error={error} />
      <div className="card">
        {loading ? (
          <Loading />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Benutzer</th>
                  <th>Rolle</th>
                  <th>Status</th>
                  <th>Letzter Login</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {users.map((user) => (
                  <tr key={user.id}>
                    <td>
                      <strong>{user.display_name || user.username}</strong>
                      <div className="muted small mono">{user.username}</div>
                    </td>
                    <td>
                      <Badge tone={user.role === "admin" ? "blue" : user.role === "editor" ? "green" : undefined}>
                        {ROLES.find((role) => role.value === user.role)?.label || user.role}
                      </Badge>
                    </td>
                    <td>{user.active ? <Badge tone="green">aktiv</Badge> : <Badge tone="red">deaktiviert</Badge>}</td>
                    <td className="muted small">{formatDateTime(user.last_login_at)}</td>
                    <td>
                      <div className="actions">
                        <button className="btn btn-sm" onClick={() => setEditing(user)}>
                          Bearbeiten
                        </button>
                        <button className="btn btn-sm btn-danger" onClick={() => setDeleting(user)}>
                          Löschen
                        </button>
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
        <UserModal
          user={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            load();
          }}
        />
      ) : null}

      {deleting ? (
        <ConfirmDialog
          title="Benutzer löschen"
          message={
            <>
              <strong>{deleting.username}</strong> löschen? Der letzte aktive Administrator kann nicht gelöscht werden.
            </>
          }
          busy={busy}
          onCancel={() => setDeleting(null)}
          onConfirm={async () => {
            setBusy(true);
            try {
              await del(`/api/v1/users/${deleting.id}`);
              setDeleting(null);
              toast("Benutzer gelöscht", "success");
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

function UserModal({ user, onClose, onSaved }: { user: User | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [username, setUsername] = useState(user?.username || "");
  const [displayName, setDisplayName] = useState(user?.display_name || "");
  const [role, setRole] = useState<Role>(user?.role || "viewer");
  const [active, setActive] = useState(user?.active ?? true);
  const [password, setPassword] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      if (user) {
        await patch(`/api/v1/users/${user.id}`, {
          display_name: displayName,
          role,
          active,
          ...(password ? { password } : {}),
        });
      } else {
        await post("/api/v1/users", { username, display_name: displayName, role, active, password });
      }
      toast(user ? "Benutzer gespeichert" : "Benutzer erstellt", "success");
      onSaved();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={user ? `Benutzer: ${user.username}` : "Neuer Benutzer"}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Abbrechen
          </button>
          <button
            className="btn btn-primary"
            onClick={save}
            disabled={busy || !username.trim() || (!user && password.length < 10)}
          >
            {busy ? <span className="spinner" /> : null} Speichern
          </button>
        </>
      }
    >
      <ErrorBox error={error} />
      <div className="form-grid">
        <Field label="Benutzername" required hint="3-64 Zeichen">
          <TextInput value={username} onChange={(e) => setUsername(e.target.value)} disabled={Boolean(user)} />
        </Field>
        <Field label="Anzeigename">
          <TextInput value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
        </Field>
        <Field label="Rolle" required>
          <Select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {ROLES.map((entry) => (
              <option key={entry.value} value={entry.value}>
                {entry.label}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={user ? "Neues Passwort (optional)" : "Passwort"} required={!user} hint="Mindestens 10 Zeichen">
          <TextInput type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
        </Field>
      </div>
      {user ? <Checkbox checked={active} onChange={setActive} label="Konto aktiv" /> : null}
    </Modal>
  );
}

/* ================= tokens ================= */

export function TokensPage({ meRole }: { meRole: string }) {
  const toast = useToast();
  const [tokens, setTokens] = useState<APIToken[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<{ token: string; name: string } | null>(null);
  const [deleting, setDeleting] = useState<APIToken | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    get<{ items: APIToken[] }>("/api/v1/tokens")
      .then((page) => setTokens(page.items))
      .catch(setError)
      .finally(() => setLoading(false));
    if (meRole === "admin") {
      get<{ items: User[] }>("/api/v1/users")
        .then((page) => setUsers(page.items))
        .catch(() => {});
    }
  }, [meRole]);
  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>API-Tokens</h1>
          <div className="sub">Tokens werden nur einmal vollständig angezeigt und ausschließlich gehasht gespeichert.</div>
        </div>
        <button className="btn btn-primary" onClick={() => setCreating(true)}>
          + Neuer Token
        </button>
      </div>
      <ErrorBox error={error} />
      <div className="card">
        {loading ? (
          <Loading />
        ) : tokens.length === 0 ? (
          <EmptyState title="Keine API-Tokens" />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  {meRole === "admin" ? <th>Benutzer</th> : null}
                  <th>Bereich</th>
                  <th>Präfix</th>
                  <th>Erstellt</th>
                  <th>Ablauf</th>
                  <th>Letzte Nutzung</th>
                  <th>Status</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {tokens.map((token) => (
                  <tr key={token.id}>
                    <td>
                      <strong>{token.name}</strong>
                    </td>
                    {meRole === "admin" ? <td>{token.username}</td> : null}
                    <td>
                      <Badge tone={token.scope === "admin" ? "red" : token.scope === "write" ? "blue" : undefined}>
                        {token.scope}
                      </Badge>
                    </td>
                    <td className="mono small">{token.prefix}…</td>
                    <td className="muted small">{formatDateTime(token.created_at)}</td>
                    <td className="muted small">{token.expires_at ? formatDateTime(token.expires_at) : "unbegrenzt"}</td>
                    <td className="muted small">{token.last_used_at ? formatDateTime(token.last_used_at) : "nie"}</td>
                    <td>{token.active ? <Badge tone="green">aktiv</Badge> : <Badge tone="red">widerrufen</Badge>}</td>
                    <td>
                      <div className="actions">
                        {token.active ? (
                          <button
                            className="btn btn-sm"
                            onClick={async () => {
                              await patch(`/api/v1/tokens/${token.id}`, { active: false });
                              load();
                            }}
                          >
                            Widerrufen
                          </button>
                        ) : (
                          <button
                            className="btn btn-sm"
                            onClick={async () => {
                              await patch(`/api/v1/tokens/${token.id}`, { active: true });
                              load();
                            }}
                          >
                            Aktivieren
                          </button>
                        )}
                        <button className="btn btn-sm btn-danger" onClick={() => setDeleting(token)}>
                          Löschen
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {creating ? (
        <CreateTokenModal
          users={users}
          isAdmin={meRole === "admin"}
          onClose={() => setCreating(false)}
          onCreated={(token, name) => {
            setCreating(false);
            setCreated({ token, name });
            load();
          }}
        />
      ) : null}

      {created ? (
        <Modal
          title="Token erstellt"
          onClose={() => setCreated(null)}
          footer={
            <button className="btn btn-primary" onClick={() => setCreated(null)}>
              Ich habe den Token gespeichert
            </button>
          }
        >
          <div className="notice">
            Dieser Token wird nur jetzt angezeigt. Kopiere ihn an einen sicheren Ort – er kann nicht erneut angezeigt werden.
          </div>
          <Field label={`Token für "${created.name}"`}>
            <textarea className="textarea mono" readOnly value={created.token} onFocus={(e) => e.currentTarget.select()} />
          </Field>
          <button
            className="btn"
            onClick={async () => {
              await navigator.clipboard.writeText(created.token);
              toast("Token kopiert", "success");
            }}
          >
            In Zwischenablage kopieren
          </button>
        </Modal>
      ) : null}

      {deleting ? (
        <ConfirmDialog
          title="API-Token löschen"
          message={<>Token <strong>{deleting.name}</strong> endgültig löschen?</>}
          busy={busy}
          onCancel={() => setDeleting(null)}
          onConfirm={async () => {
            setBusy(true);
            try {
              await del(`/api/v1/tokens/${deleting.id}`);
              setDeleting(null);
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

function CreateTokenModal({
  users,
  isAdmin,
  onClose,
  onCreated,
}: {
  users: User[];
  isAdmin: boolean;
  onClose: () => void;
  onCreated: (token: string, name: string) => void;
}) {
  const [name, setName] = useState("");
  const [scope, setScope] = useState("write");
  const [userID, setUserID] = useState("");
  const [expires, setExpires] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  return (
    <Modal
      title="Neuer API-Token"
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Abbrechen
          </button>
          <button
            className="btn btn-primary"
            disabled={busy || !name.trim()}
            onClick={async () => {
              setBusy(true);
              setError(null);
              try {
                const result = await post<{ token: string }>("/api/v1/tokens", {
                  name,
                  scope,
                  user_id: userID || undefined,
                  expires_at: expires ? new Date(expires).toISOString() : undefined,
                });
                onCreated(result.token, name);
              } catch (err) {
                setError(err);
              } finally {
                setBusy(false);
              }
            }}
          >
            Erstellen
          </button>
        </>
      }
    >
      <ErrorBox error={error} />
      <Field label="Name" required hint="z. B. Ansible Manager">
        <TextInput value={name} onChange={(e) => setName(e.target.value)} autoFocus />
      </Field>
      <Field label="Berechtigung" required>
        <Select value={scope} onChange={(e) => setScope(e.target.value)}>
          <option value="read">read – lesen</option>
          <option value="write">write – lesen und schreiben</option>
          {isAdmin ? <option value="admin">admin – administrative API</option> : null}
        </Select>
      </Field>
      {isAdmin ? (
        <Field label="Zugeordneter Benutzer" hint="Optional; Standard ist dein Konto">
          <Select value={userID} onChange={(e) => setUserID(e.target.value)}>
            <option value="">– eigenes Konto –</option>
            {users.map((user) => (
              <option key={user.id} value={user.id}>
                {user.username} ({user.role})
              </option>
            ))}
          </Select>
        </Field>
      ) : null}
      <Field label="Ablaufdatum" hint="Optional">
        <input className="input" type="date" value={expires} onChange={(e) => setExpires(e.target.value)} />
      </Field>
    </Modal>
  );
}

/* ================= settings ================= */

export function SettingsPage() {
  const toast = useToast();
  const [settings, setSettings] = useState<Settings | null>(null);
  const [appName, setAppName] = useState("");
  const [publicURL, setPublicURL] = useState("");
  const [statuses, setStatuses] = useState<AssetStatus[]>([]);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    get<Settings>("/api/v1/settings")
      .then((data) => {
        setSettings(data);
        setAppName(data.app_name);
        setPublicURL(data.public_url);
        setStatuses(data.asset_statuses);
      })
      .catch(setError);
  }, []);

  if (!settings) return <Loading />;

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Systemeinstellungen</h1>
          <div className="sub">Anzeigename, öffentliche URL und Asset-Status.</div>
        </div>
      </div>
      <ErrorBox error={error} />
      <div className="card">
        <div className="card-body">
          <div className="form-grid">
            <Field label="Anwendungsname" required>
              <TextInput value={appName} onChange={(e) => setAppName(e.target.value)} />
            </Field>
            <Field label="Öffentliche URL" hint="z. B. https://assets.example.com">
              <TextInput value={publicURL} onChange={(e) => setPublicURL(e.target.value)} />
            </Field>
          </div>
          <hr className="hr" />
          <div className="inline" style={{ justifyContent: "space-between", marginBottom: 8 }}>
            <h3>Asset-Status</h3>
            <button
              className="btn btn-sm"
              onClick={() => setStatuses([...statuses, { key: `status_${statuses.length + 1}`, label: "Neuer Status" }])}
            >
              + Status
            </button>
          </div>
          <div className="row-gap">
            {statuses.map((status, index) => (
              <div key={index} className="inline">
                <TextInput
                  value={status.key}
                  placeholder="Schlüssel"
                  style={{ maxWidth: 160 }}
                  onChange={(e) => setStatuses(statuses.map((item, i) => (i === index ? { ...item, key: e.target.value } : item)))}
                />
                <TextInput
                  value={status.label}
                  placeholder="Bezeichnung"
                  style={{ maxWidth: 220 }}
                  onChange={(e) => setStatuses(statuses.map((item, i) => (i === index ? { ...item, label: e.target.value } : item)))}
                />
                <button className="btn btn-sm btn-ghost" onClick={() => setStatuses(statuses.filter((_, i) => i !== index))}>
                  ✕
                </button>
              </div>
            ))}
          </div>
          <hr className="hr" />
          <button
            className="btn btn-primary"
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              setError(null);
              try {
                const updated = await patch<Settings>("/api/v1/settings", {
                  app_name: appName,
                  public_url: publicURL,
                  asset_statuses: statuses,
                });
                setSettings(updated);
                toast("Einstellungen gespeichert", "success");
              } catch (err) {
                setError(err);
              } finally {
                setBusy(false);
              }
            }}
          >
            {busy ? <span className="spinner" /> : null} Speichern
          </button>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <h2>Systeminformationen</h2>
        </div>
        <div className="card-body">
          <div className="kv">
            <div>Version</div>
            <div>{settings.version}</div>
            <div>Datenverzeichnis</div>
            <div className="mono small">{settings.data_dir}</div>
            <div>Backup-Verzeichnis</div>
            <div className="mono small">{settings.backups_directory}</div>
            <div>Automatische Backups</div>
            <div>{settings.backup_enabled ? `aktiv (${settings.backup_schedule})` : "deaktiviert"}</div>
            <div>Backup-Aufbewahrung</div>
            <div>{settings.backup_retention} Backups</div>
            <div>Historien-Aufbewahrung</div>
            <div>{settings.history_retention_days === 0 ? "unbegrenzt" : `${settings.history_retention_days} Tage`}</div>
            <div>Maximale Upload-Größe</div>
            <div>{settings.max_upload_mb} MB</div>
            <div>Session-Dauer</div>
            <div>{settings.session_hours} Stunden</div>
            <div>Eingerichtet am</div>
            <div>{formatDateTime(settings.setup_completed_at)}</div>
          </div>
          <p className="muted small" style={{ marginTop: 10 }}>
            Backup-Zeitplan, Retention und Upload-Limits werden über die YAML-Konfiguration bzw. Umgebungsvariablen gesteuert.
          </p>
        </div>
      </div>
    </div>
  );
}

/* ================= backups ================= */

export function BackupsPage() {
  const toast = useToast();
  const [backups, setBackups] = useState<BackupInfo[]>([]);
  const [directory, setDirectory] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [deleting, setDeleting] = useState<BackupInfo | null>(null);

  const load = useCallback(() => {
    setLoading(true);
    get<{ items: BackupInfo[]; directory: string }>("/api/v1/backups")
      .then((data) => {
        setBackups(data.items);
        setDirectory(data.directory);
      })
      .catch(setError)
      .finally(() => setLoading(false));
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Backups</h1>
          <div className="sub">Konsistente Backups aus Datenbank, Anhängen und Konfiguration.</div>
        </div>
        <button
          className="btn btn-primary"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            try {
              const result = await post<{ name: string; warning?: string }>("/api/v1/backups");
              toast(`Backup erstellt: ${result.name}`, "success");
              load();
            } catch (err) {
              toast(errorMessage(err), "error");
            } finally {
              setBusy(false);
            }
          }}
        >
          {busy ? <span className="spinner" /> : null} Backup erstellen
        </button>
      </div>
      <ErrorBox error={error} />
      <div className="notice info">
        Ein Restore ersetzt Datenbank und Anhänge. Er erfolgt kontrolliert über die CLI, damit die Anwendung dabei
        gestoppt ist: <code>assetkit backup restore &lt;datei.zip&gt;</code>
      </div>
      <div className="card">
        {loading ? (
          <Loading />
        ) : backups.length === 0 ? (
          <EmptyState title="Keine Backups" hint={`Verzeichnis: ${directory}`} />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Datei</th>
                  <th>Größe</th>
                  <th>Erstellt</th>
                  <th>Schema</th>
                  <th>Anhänge</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {backups.map((backup) => (
                  <tr key={backup.name}>
                    <td className="mono small">{backup.name}</td>
                    <td>{formatBytes(backup.size)}</td>
                    <td className="muted small">{formatDateTime(backup.modified)}</td>
                    <td>{backup.manifest.schema_version || "–"}</td>
                    <td>{backup.manifest.attachments ?? "–"}</td>
                    <td>
                      <div className="actions">
                        <button
                          className="btn btn-sm"
                          onClick={() => downloadFile(`/api/v1/backups/${backup.name}/download`, backup.name)}
                        >
                          Download
                        </button>
                        <button className="btn btn-sm btn-danger" onClick={() => setDeleting(backup)}>
                          Löschen
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {deleting ? (
        <ConfirmDialog
          title="Backup löschen"
          message={<>Backup <strong>{deleting.name}</strong> löschen?</>}
          onCancel={() => setDeleting(null)}
          onConfirm={async () => {
            try {
              await del(`/api/v1/backups/${deleting.name}`);
              setDeleting(null);
              load();
            } catch (err) {
              toast(errorMessage(err), "error");
            }
          }}
        />
      ) : null}
    </div>
  );
}
