import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Link, Navigate, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import {
  api,
  ApiError,
  get,
  MeResponse,
  Meta,
  post,
  Settings,
  Stats,
  TemplateReport,
  User,
} from "./api";
import { AssetsPage } from "./assets";
import { AssetDetailPage } from "./asset_detail";
import { AssetTypesPage, CustomFieldsPage, TagsPage, TemplatesPage } from "./config";
import { ExportPage, ImportPage } from "./data";
import { BackupsPage, SettingsPage, TokensPage, UsersPage } from "./admin";
import { ErrorBox, Field, Icon, Loading, Modal, TextInput, errorMessage, useToast } from "./ui";

const NAV: { section: string; items: { to: string; label: string; icon: string; roles?: string[] }[] }[] = [
  {
    section: "",
    items: [
      { to: "/", label: "Übersicht", icon: "dashboard" },
      { to: "/assets", label: "Assets", icon: "box" },
    ],
  },
  {
    section: "Konfiguration",
    items: [
      { to: "/asset-types", label: "Asset-Typen", icon: "layers" },
      { to: "/custom-fields", label: "Custom Fields", icon: "settings" },
      { to: "/templates", label: "Vorlagen", icon: "save" },
      { to: "/tags", label: "Tags", icon: "tag" },
    ],
  },
  {
    section: "Daten",
    items: [
      { to: "/import", label: "Import", icon: "upload", roles: ["admin", "editor"] },
      { to: "/export", label: "Export", icon: "download" },
      { to: "/backups", label: "Backups", icon: "database", roles: ["admin"] },
    ],
  },
  {
    section: "Administration",
    items: [
      { to: "/users", label: "Benutzer", icon: "users", roles: ["admin"] },
      { to: "/tokens", label: "API-Tokens", icon: "key" },
      { to: "/settings", label: "Einstellungen", icon: "settings", roles: ["admin"] },
    ],
  },
  {
    section: "Entwickler",
    items: [{ to: "/api-docs", label: "API-Dokumentation", icon: "docs" }],
  },
];

export default function App() {
  const [meta, setMeta] = useState<Meta | null>(null);
  const [me, setMe] = useState<MeResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [fatal, setFatal] = useState<unknown>(null);

  const bootstrap = useCallback(async () => {
    try {
      const metaData = await get<Meta>("/api/v1/meta");
      setMeta(metaData);
      if (!metaData.setup_required) {
        try {
          const meData = await get<MeResponse>("/api/v1/auth/me");
          setMe(meData);
          document.title = metaData.name || "AssetKit";
        } catch (err) {
          if (err instanceof ApiError && err.status === 401) setMe(null);
          else setFatal(err);
        }
      }
    } catch (err) {
      setFatal(err);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    bootstrap();
  }, [bootstrap]);

  useEffect(() => {
    const handler = () => setMe(null);
    window.addEventListener("assetkit:unauthorized", handler);
    return () => window.removeEventListener("assetkit:unauthorized", handler);
  }, []);

  if (loading) {
    return (
      <div className="auth-page">
        <Loading label="AssetKit wird geladen…" />
      </div>
    );
  }
  if (fatal) {
    return (
      <div className="auth-page">
        <div className="auth-card">
          <h1>Verbindung fehlgeschlagen</h1>
          <ErrorBox error={fatal} />
          <button className="btn" onClick={bootstrap}>
            Erneut versuchen
          </button>
        </div>
      </div>
    );
  }
  if (!meta) return null;

  if (meta.setup_required) {
    return (
      <SetupWizard
        meta={meta}
        onDone={async () => {
          setLoading(true);
          await bootstrap();
          setLoading(false);
        }}
      />
    );
  }
  if (!me) {
    return <LoginPage appName={meta.name} onLogin={bootstrap} />;
  }
  return <Shell me={me} onLoggedOut={() => setMe(null)} refreshMe={bootstrap} />;
}

/* ================= shell ================= */

function Shell({ me, onLoggedOut, refreshMe }: { me: MeResponse; onLoggedOut: () => void; refreshMe: () => void }) {
  const location = useLocation();
  const navigate = useNavigate();
  const toast = useToast();
  const [theme, setTheme] = useState(() => localStorage.getItem("assetkit.theme") || "light");
  const [userMenu, setUserMenu] = useState(false);
  const [passwordModal, setPasswordModal] = useState(false);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem("assetkit.theme", theme);
  }, [theme]);

  const title = useMemo(() => {
    const segments = location.pathname.split("/").filter(Boolean);
    if (segments.length === 0) return "Übersicht";
    const map: Record<string, string> = {
      assets: "Assets",
      "asset-types": "Asset-Typen",
      "custom-fields": "Custom Fields",
      templates: "Vorlagen",
      tags: "Tags",
      import: "Import",
      export: "Export",
      backups: "Backups",
      users: "Benutzer",
      tokens: "API-Tokens",
      settings: "Einstellungen",
      "api-docs": "API-Dokumentation",
    };
    return map[segments[0]] || "";
  }, [location.pathname]);

  const logout = async () => {
    try {
      await post("/api/v1/auth/logout");
    } catch {
      /* ignore */
    }
    onLoggedOut();
  };

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-logo">AK</div>
          <div>
            <div className="brand-name">{me.app_name || "AssetKit"}</div>
            <div className="brand-slogan">Small by design. Flexible by nature.</div>
          </div>
        </div>
        <nav className="nav">
          {NAV.map((group) => {
            const items = group.items.filter((item) => !item.roles || item.roles.includes(me.user.role));
            if (items.length === 0) return null;
            return (
              <div key={group.section || "main"}>
                {group.section ? <div className="nav-section">{group.section}</div> : null}
                {items.map((item) => (
                  <Link
                    key={item.to}
                    to={item.to}
                    className={`nav-link${location.pathname === item.to || (item.to !== "/" && location.pathname.startsWith(item.to))
                      ? " active"
                      : ""}`}
                  >
                    <Icon name={item.icon} />
                    {item.label}
                  </Link>
                ))}
              </div>
            );
          })}
        </nav>
        <div className="sidebar-footer">
          v{me.version || "1.0.0"} · {me.user.role}
        </div>
      </aside>

      <div className="main">
        <header className="topbar">
          <div className="topbar-title">{title}</div>
          <div className="topbar-actions">
            <button
              className="btn btn-ghost btn-sm"
              title="Theme wechseln"
              onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
            >
              {theme === "dark" ? "☀" : "☾"}
            </button>
            <div style={{ position: "relative" }}>
              <button className="btn btn-sm" onClick={() => setUserMenu((value) => !value)}>
                {me.user.display_name || me.user.username}
              </button>
              {userMenu ? (
                <div
                  className="card"
                  style={{ position: "absolute", right: 0, top: 34, width: 210, zIndex: 50, padding: 6 }}
                  onMouseLeave={() => setUserMenu(false)}
                >
                  <div style={{ padding: "6px 8px" }} className="muted small">
                    {me.user.username} · {me.user.role}
                  </div>
                  <button
                    className="nav-link"
                    style={{ width: "100%", background: "none", border: "none", cursor: "pointer" }}
                    onClick={() => {
                      setPasswordModal(true);
                      setUserMenu(false);
                    }}
                  >
                    Passwort ändern
                  </button>
                  <button
                    className="nav-link"
                    style={{ width: "100%", background: "none", border: "none", cursor: "pointer" }}
                    onClick={() => {
                      setUserMenu(false);
                      navigate("/api-docs");
                    }}
                  >
                    API-Dokumentation
                  </button>
                  <button
                    className="nav-link"
                    style={{ width: "100%", background: "none", border: "none", cursor: "pointer", color: "var(--danger)" }}
                    onClick={logout}
                  >
                    Abmelden
                  </button>
                </div>
              ) : null}
            </div>
          </div>
        </header>

        <main className="content">
          <Routes>
            <Route path="/" element={<OverviewPage me={me} />} />
            <Route path="/assets" element={<AssetsPage meRole={me.user.role} />} />
            <Route path="/assets/:id" element={<AssetDetailPage meRole={me.user.role} />} />
            <Route path="/asset-types" element={<AssetTypesPage meRole={me.user.role} />} />
            <Route path="/custom-fields" element={<CustomFieldsPage meRole={me.user.role} />} />
            <Route path="/templates" element={<TemplatesPage meRole={me.user.role} />} />
            <Route path="/tags" element={<TagsPage meRole={me.user.role} />} />
            <Route
              path="/import"
              element={me.user.role === "viewer" ? <Navigate to="/" replace /> : <ImportPage />}
            />
            <Route path="/export" element={<ExportPage />} />
            <Route
              path="/backups"
              element={me.user.role === "admin" ? <BackupsPage /> : <Navigate to="/" replace />}
            />
            <Route path="/users" element={me.user.role === "admin" ? <UsersPage /> : <Navigate to="/" replace />} />
            <Route path="/tokens" element={<TokensPage meRole={me.user.role} />} />
            <Route
              path="/settings"
              element={me.user.role === "admin" ? <SettingsPage /> : <Navigate to="/" replace />}
            />
            <Route path="/api-docs" element={<ApiDocsPage />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </main>
      </div>

      {passwordModal ? (
        <ChangePasswordModal
          onClose={() => setPasswordModal(false)}
          onChanged={async () => {
            setPasswordModal(false);
            toast("Passwort geändert", "success");
          }}
        />
      ) : null}
    </div>
  );
}

function ChangePasswordModal({ onClose, onChanged }: { onClose: () => void; onChanged: () => void }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [repeat, setRepeat] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  return (
    <Modal
      title="Passwort ändern"
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Abbrechen
          </button>
          <button
            className="btn btn-primary"
            disabled={busy || !current || next.length < 10 || next !== repeat}
            onClick={async () => {
              setBusy(true);
              setError(null);
              try {
                await post("/api/v1/auth/password", { current_password: current, new_password: next });
                onChanged();
              } catch (err) {
                setError(err);
              } finally {
                setBusy(false);
              }
            }}
          >
            Speichern
          </button>
        </>
      }
    >
      <ErrorBox error={error} />
      <Field label="Aktuelles Passwort" required>
        <TextInput type="password" value={current} onChange={(e) => setCurrent(e.target.value)} />
      </Field>
      <Field label="Neues Passwort" required hint="Mindestens 10 Zeichen">
        <TextInput type="password" value={next} onChange={(e) => setNext(e.target.value)} />
      </Field>
      <Field label="Neues Passwort wiederholen" required error={next !== repeat ? "Passwörter stimmen nicht überein" : undefined}>
        <TextInput type="password" value={repeat} onChange={(e) => setRepeat(e.target.value)} />
      </Field>
    </Modal>
  );
}

/* ================= login ================= */

function LoginPage({ appName, onLogin }: { appName: string; onLogin: () => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await post("/api/v1/auth/login", { username, password });
      onLogin();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="auth-page">
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-brand">
          <div className="brand-logo">AK</div>
          <div>
            <h1 style={{ fontSize: 19 }}>{appName || "AssetKit"}</h1>
            <div className="muted small">Small by design. Flexible by nature.</div>
          </div>
        </div>
        <ErrorBox error={error} />
        <Field label="Benutzername" required>
          <TextInput value={username} onChange={(e) => setUsername(e.target.value)} autoFocus autoComplete="username" />
        </Field>
        <Field label="Passwort" required>
          <TextInput
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
          />
        </Field>
        <button className="btn btn-primary" style={{ width: "100%", marginTop: 6 }} disabled={busy || !username || !password}>
          {busy ? <span className="spinner" /> : null} Anmelden
        </button>
      </form>
    </div>
  );
}

/* ================= setup wizard ================= */

function SetupWizard({ meta, onDone }: { meta: Meta; onDone: () => void }) {
  const toast = useToast();
  const [step, setStep] = useState(1);
  const [username, setUsername] = useState("admin");
  const [displayName, setDisplayName] = useState("Administrator");
  const [password, setPassword] = useState("");
  const [repeat, setRepeat] = useState("");
  const [appName, setAppName] = useState(meta.name || "AssetKit");
  const [publicURL, setPublicURL] = useState(window.location.origin);
  const [templates, setTemplates] = useState<
    { id: string; name: string; description: string; field_count: number; asset_type_count: number; asset_types: string[] }[]
  >([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [uploads, setUploads] = useState<{ name: string; content: unknown }[]>([]);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [reports, setReports] = useState<TemplateReport[]>([]);

  useEffect(() => {
    get<{ templates: typeof templates }>("/api/v1/setup")
      .then((state) => {
        setTemplates(state.templates || []);
        setSelected((state.templates || []).map((template) => template.id));
      })
      .catch(setError);
  }, []);

  const step1Valid = username.trim().length >= 3 && password.length >= 10 && password === repeat;
  const step3Valid = true;

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const result = await post<{ template_reports: TemplateReport[]; status: string }>("/api/v1/setup", {
        admin: { username: username.trim(), password, display_name: displayName },
        settings: { app_name: appName, public_url: publicURL },
        template_ids: selected,
        templates: uploads,
      });
      setReports(result.template_reports || []);
      toast("Einrichtung abgeschlossen", "success");
      onDone();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="auth-page">
      <div className="auth-card wide">
        <div className="auth-brand">
          <div className="brand-logo">AK</div>
          <div>
            <h1 style={{ fontSize: 21 }}>Willkommen bei AssetKit</h1>
            <div className="muted small">In vier Schritten zur einsatzbereiten Instanz.</div>
          </div>
        </div>

        <div className="steps">
          {["Administrator", "Einstellungen", "Vorlagen", "Abschluss"].map((label, index) => (
            <div key={label} className={`step${step === index + 1 ? " active" : step > index + 1 ? " done" : ""}`}>
              {index + 1}. {label}
            </div>
          ))}
        </div>

        <ErrorBox error={error} />
        {error instanceof ApiError && error.code === "template_conflicts" ? (
          <div className="notice">
            <strong>Vorlagenkonflikte:</strong> Dieselben Schlüssel sind bereits mit anderen Definitionen vorhanden.
            Entferne die betroffenen Vorlagen oder passe sie an.
            <ul style={{ margin: "6px 0 0 16px" }}>
              {(Array.isArray(error.details) ? error.details : []).flatMap((report) =>
                (report as TemplateReport).conflicts.map((conflict) => (
                  <li key={`${report.template}-${conflict.key}`}>
                    {conflict.kind} <code>{conflict.key}</code>: {conflict.message}
                  </li>
                )),
              )}
            </ul>
          </div>
        ) : null}

        {step === 1 ? (
          <>
            <div className="form-grid">
              <Field label="Benutzername" required hint="3-64 Zeichen">
                <TextInput value={username} onChange={(e) => setUsername(e.target.value)} autoFocus />
              </Field>
              <Field label="Anzeigename">
                <TextInput value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
              </Field>
              <Field label="Passwort" required hint="Mindestens 10 Zeichen">
                <TextInput type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
              </Field>
              <Field label="Passwort wiederholen" required error={repeat && repeat !== password ? "Passwörter stimmen nicht überein" : undefined}>
                <TextInput type="password" value={repeat} onChange={(e) => setRepeat(e.target.value)} autoComplete="new-password" />
              </Field>
            </div>
            <div className="inline" style={{ justifyContent: "flex-end" }}>
              <button className="btn btn-primary" disabled={!step1Valid} onClick={() => setStep(2)}>
                Weiter
              </button>
            </div>
          </>
        ) : null}

        {step === 2 ? (
          <>
            <div className="form-grid">
              <Field label="Anwendungsname" required>
                <TextInput value={appName} onChange={(e) => setAppName(e.target.value)} />
              </Field>
              <Field label="Öffentliche URL" hint="Für Links und Dokumentation">
                <TextInput value={publicURL} onChange={(e) => setPublicURL(e.target.value)} />
              </Field>
            </div>
            <p className="muted small">
              Weitere Einstellungen wie Backup-Zeitplan und Aufbewahrung findest du später in der YAML-Konfiguration.
            </p>
            <div className="inline" style={{ justifyContent: "space-between" }}>
              <button className="btn" onClick={() => setStep(1)}>
                Zurück
              </button>
              <button className="btn btn-primary" onClick={() => setStep(3)} disabled={!appName.trim()}>
                Weiter
              </button>
            </div>
          </>
        ) : null}

        {step === 3 ? (
          <>
            <p className="muted small">
              Wähle mitgelieferte Vorlagen oder lade eigene JSON-Vorlagen hoch. Vorlagen enthalten nur Asset-Typen und
              Custom Fields.
            </p>
            <div className="template-list" style={{ marginBottom: 12 }}>
              {templates.map((template) => (
                <label
                  key={template.id}
                  className={`template-option${selected.includes(template.id) ? " selected" : ""}`}
                >
                  <input
                    type="checkbox"
                    checked={selected.includes(template.id)}
                    onChange={(e) =>
                      setSelected(e.target.checked ? [...selected, template.id] : selected.filter((id) => id !== template.id))
                    }
                  />
                  <span>
                    <strong>{template.name}</strong>
                    <div className="muted small">{template.description}</div>
                    <div className="muted small">
                      {template.asset_type_count} Asset-Typen · {template.field_count} Felder
                    </div>
                  </span>
                </label>
              ))}
            </div>
            <Field label="Eigene JSON-Vorlagen" hint="Mehrfachauswahl möglich; Dateien werden vor dem Import validiert.">
              <input
                type="file"
                accept=".json,application/json"
                multiple
                onChange={async (e) => {
                  const files = Array.from(e.target.files || []);
                  const loaded: { name: string; content: unknown }[] = [];
                  for (const file of files) {
                    try {
                      const parsed = JSON.parse(await file.text());
                      loaded.push({ name: file.name, content: parsed });
                    } catch {
                      toast(`Datei ${file.name} ist kein gültiges JSON`, "error");
                    }
                  }
                  setUploads([...uploads, ...loaded]);
                  e.target.value = "";
                }}
              />
            </Field>
            {uploads.length > 0 ? (
              <div className="row-gap" style={{ marginBottom: 10 }}>
                {uploads.map((upload, index) => (
                  <div key={index} className="inline">
                    <span className="tag">{upload.name}</span>
                    <span className="muted small">
                      {String((upload.content as { name?: string }).name || "Vorlage")} ·{" "}
                      {((upload.content as { asset_types?: unknown[] }).asset_types || []).length} Asset-Typen
                    </span>
                    <button className="btn btn-sm btn-ghost" onClick={() => setUploads(uploads.filter((_, i) => i !== index))}>
                      ✕
                    </button>
                  </div>
                ))}
              </div>
            ) : null}
            <div className="inline" style={{ justifyContent: "space-between" }}>
              <button className="btn" onClick={() => setStep(2)}>
                Zurück
              </button>
              <button className="btn btn-primary" onClick={() => setStep(4)} disabled={!step3Valid}>
                Weiter
              </button>
            </div>
          </>
        ) : null}

        {step === 4 ? (
          <>
            <h3 style={{ marginBottom: 8 }}>Zusammenfassung</h3>
            <div className="kv">
              <div>Administrator</div>
              <div className="mono">{username}</div>
              <div>Anwendung</div>
              <div>{appName}</div>
              <div>Vorlagen</div>
              <div>
                {selected.length} mitgeliefert, {uploads.length} eigene
              </div>
            </div>
            <div className="inline" style={{ justifyContent: "space-between", marginTop: 16 }}>
              <button className="btn" onClick={() => setStep(3)} disabled={busy}>
                Zurück
              </button>
              <button className="btn btn-primary" onClick={submit} disabled={busy}>
                {busy ? <span className="spinner" /> : null} Einrichtung abschließen
              </button>
            </div>
            {reports.length > 0 ? (
              <div className="notice info" style={{ marginTop: 12 }}>
                {reports.map((report) => (
                  <div key={report.template}>
                    {report.template}: {report.created_fields.length} Felder, {report.created_asset_types.length} Typen angelegt.
                  </div>
                ))}
              </div>
            ) : null}
          </>
        ) : null}
      </div>
    </div>
  );
}

/* ================= overview ================= */

function OverviewPage({ me }: { me: MeResponse }) {
  const [stats, setStats] = useState<Stats | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [error, setError] = useState<unknown>(null);
  const toast = useToast();

  useEffect(() => {
    get<Stats>("/api/v1/stats").then(setStats).catch(setError);
    if (me.user.role === "admin") {
      get<Settings>("/api/v1/settings")
        .then(setSettings)
        .catch(() => {});
    }
  }, [me.user.role]);

  if (error) return <ErrorBox error={error} />;
  if (!stats) return <Loading />;

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Übersicht</h1>
          <div className="sub">
            Willkommen zurück, {me.user.display_name || me.user.username}.
          </div>
        </div>
        <div className="inline">
          <Link className="btn" to="/import">
            Import
          </Link>
          <Link className="btn btn-primary" to="/assets">
            Zu den Assets
          </Link>
        </div>
      </div>

      <div className="stat-grid">
        <div className="stat">
          <div className="value">{stats.counts.assets}</div>
          <div className="name">Assets</div>
        </div>
        <div className="stat">
          <div className="value">{stats.counts.asset_types}</div>
          <div className="name">Asset-Typen</div>
        </div>
        <div className="stat">
          <div className="value">{stats.counts.custom_fields}</div>
          <div className="name">Custom Fields</div>
        </div>
        <div className="stat">
          <div className="value">{stats.counts.tags}</div>
          <div className="name">Tags</div>
        </div>
        <div className="stat">
          <div className="value">{stats.counts.attachments}</div>
          <div className="name">Anhänge</div>
        </div>
        <div className="stat">
          <div className="value">{stats.counts.users}</div>
          <div className="name">Benutzer</div>
        </div>
      </div>

      <div className="split">
        <div>
          <div className="card">
            <div className="card-header">
              <h2>Assets nach Typ</h2>
            </div>
            <div className="card-body tight">
              {stats.assets_by_type.length === 0 ? (
                <div className="empty">Noch keine Asset-Typen.</div>
              ) : (
                <div className="table-wrap">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>Typ</th>
                        <th>Anzahl</th>
                        <th style={{ width: "45%" }}>Verteilung</th>
                      </tr>
                    </thead>
                    <tbody>
                      {stats.assets_by_type.map((entry) => {
                        const max = Math.max(...stats.assets_by_type.map((item) => item.count), 1);
                        return (
                          <tr key={entry.key}>
                            <td>
                              <Link to={`/assets?type=${entry.key}`}>{entry.name}</Link>
                            </td>
                            <td>{entry.count}</td>
                            <td>
                              <div
                                style={{
                                  height: 7,
                                  borderRadius: 4,
                                  background: "var(--surface-2)",
                                  overflow: "hidden",
                                }}
                              >
                                <div
                                  style={{
                                    width: `${(entry.count / max) * 100}%`,
                                    height: "100%",
                                    background: "var(--primary)",
                                  }}
                                />
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Zuletzt aktualisiert</h2>
              <Link to="/assets" className="muted small">
                alle anzeigen
              </Link>
            </div>
            <div className="card-body tight">
              {stats.recently_updated.length === 0 ? (
                <div className="empty">Noch keine Assets.</div>
              ) : (
                <div className="table-wrap">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>Name</th>
                        <th>Typ</th>
                        <th>Status</th>
                        <th>Aktualisiert</th>
                      </tr>
                    </thead>
                    <tbody>
                      {stats.recently_updated.map((asset) => (
                        <tr key={asset.id}>
                          <td>
                            <Link to={`/assets/${asset.id}`}>{asset.name}</Link>
                          </td>
                          <td>{asset.asset_type}</td>
                          <td className="muted small">{asset.status}</td>
                          <td className="muted small">{new Date(asset.updated_at).toLocaleString()}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        </div>

        <div>
          <div className="card">
            <div className="card-header">
              <h2>Gespeicherte Ansichten</h2>
            </div>
            <div className="card-body">
              {stats.saved_views.length === 0 ? (
                <span className="muted small">Noch keine Ansichten gespeichert.</span>
              ) : (
                <div className="row-gap" style={{ gap: 6 }}>
                  {stats.saved_views.map((view) => (
                    <Link key={view.id} to={`/assets?view=${view.id}`} className="nav-link" style={{ padding: "4px 0" }}>
                      <Icon name="save" /> {view.name}
                    </Link>
                  ))}
                </div>
              )}
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Letzte Inventarisierungen</h2>
            </div>
            <div className="card-body">
              {stats.recently_inventoried.length === 0 ? (
                <span className="muted small">Noch keine externen Inventarisierungen.</span>
              ) : (
                <div className="row-gap" style={{ gap: 6 }}>
                  {stats.recently_inventoried.map((entry) => (
                    <div key={entry.id} className="small">
                      <Link to={`/assets/${entry.id}`}>{entry.name}</Link>
                      <div className="muted small">
                        {entry.source} · {new Date(entry.last_inventory_at).toLocaleString()}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>

          <div className="card">
            <div className="card-header">
              <h2>Instanz</h2>
            </div>
            <div className="card-body">
              <div className="kv">
                <div>Anwendung</div>
                <div>{settings?.app_name || me.app_name}</div>
                <div>Version</div>
                <div>{settings?.version || "–"}</div>
                <div>Datenverzeichnis</div>
                <div className="mono small">{settings?.data_dir || "–"}</div>
                <div>Backups</div>
                <div>{settings?.backup_enabled ? "automatisch aktiv" : "manuell"}</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

/* ================= api docs ================= */

function ApiDocsPage() {
  const [nonce] = useState(() => Date.now());
  return (
    <div>
      <div className="page-header">
        <div>
          <h1>API-Dokumentation</h1>
          <div className="sub">
            OpenAPI-Spezifikation unter <code>/api/openapi.yaml</code>. Authentifizierung per Session-Cookie oder
            Bearer-Token.
          </div>
        </div>
        <a className="btn" href="/swagger/" target="_blank" rel="noreferrer">
          In neuem Tab öffnen
        </a>
      </div>
      <div className="card">
        <iframe
          title="Swagger UI"
          src={`/swagger/?v=${nonce}`}
          style={{ width: "100%", height: "calc(100vh - 210px)", border: "none", borderRadius: 6 }}
        />
      </div>
    </div>
  );
}
