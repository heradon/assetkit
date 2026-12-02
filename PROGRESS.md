# Implementierungsfortschritt

Dieses Log dokumentiert, was in welcher Phase umgesetzt und wie es geprüft wurde. Es beschreibt den Stand des Repositories, nicht eine Produkt-Roadmap. Die Verifikation stützt sich auf die unten genannten, tatsächlich vorhandenen Artefakte und Testläufe; nicht jede Phase wurde mit jedem Verfahren geprüft.

## Phase 1 – Projektfundament

**Umgesetzt**
- Go-Modul `assetkit` mit Paketstruktur `cmd/`, `internal/` und einem Root-Paket für `go:embed`.
- Konfigurationsloader (`internal/config`): YAML-Datei, Defaults, `ASSETKIT_*`-Overrides, Validierung und Ableitung der Pfade für Datenbank, Anhänge und Backups.
- SQLite-Anbindung über `modernc.org/sqlite` (pure Go, WAL, `busy_timeout`, Foreign Keys) mit eingebetteten, versionierten Migrationen (`schema_migrations`).
- HTTP-Server mit Timeouts, Sicherheitsheadern, Graceful Shutdown (SIGINT/SIGTERM), Runtime-Lock-Datei und `slog`-Logging (Text/JSON).
- CLI-Gerüst: `serve`, `version`, `help`; Default-Konfiguration wird beim ersten Start geschrieben.
- Eingebettetes Frontend (`internal/web`, `go:embed all:dist`) und eingebettete Builtin-Vorlagen.

**Verifiziert**
- `go build ./cmd/assetkit` erzeugt ein einzelnes Binary (`assetkit.exe`, ca. 21,8 MB).
- Start über `serve` mit eigener Smoke-Konfiguration (`.smoke/assetkit.yaml`, Port 18080); `/health` antwortete mit `status: ok`.
- SQLite-Datei, `-wal`/`-shm`, Anhangs- und Backup-Verzeichnis wurden beim Start angelegt; Migration wurde angewendet.

## Phase 2 – Authentifizierung und Administration

**Umgesetzt**
- Argon2id-Passworthashes (m=64 MiB, t=3, p=2), Passwortpolicy (10–512 Zeichen).
- Benutzerverwaltung mit Rollen `admin`/`editor`/`viewer`, Aktivierung/Deaktivierung, Passwortwechsel.
- Sessions: SHA-256-gehashte Tokens in der Datenbank, `HttpOnly`-Cookie, `SameSite=Lax`, Ablauf nach `auth.session_hours`, CSRF-Cookie plus `X-CSRF-Token`-Pflicht bei mutierenden Session-Requests.
- API-Tokens: Präfix `ak_`, nur Hash gespeichert, Klartext einmalig, Scopes `read`/`write`/`admin`, Scope nie größer als die Rolle des Besitzers.
- Login-Rate-Limit pro Client-IP, gleiche Fehlermeldung für unbekannten Benutzer und falsches Passwort, Dummy-Hash gegen Timing-Unterschiede.
- Setup-Endpunkt und Vier-Schritt-Assistent (Administrator, Einstellungen, Vorlagen, Abschluss) mit sofortiger Anmeldung; Setup wird nach dem ersten Benutzer gesperrt.
- Admin-CLI: `admin create-user`, `admin reset-password` (invalidiert Sessions), Passwort-Prompt ohne Echo.
- Systemeinstellungen (Anwendungsname, öffentliche URL, Asset-Status) und Statistik-Endpunkt.

**Verifiziert**
- Integrationstests `TestSetupAuthAndPermissions`: Setup, Login, Session-/CSRF-Verhalten, Rollenprüfung (viewer darf nicht schreiben, Admin darf Benutzer verwalten), Logout.
- PowerShell-Smoke-Test: Setup, Login-Cookie, CSRF-Token, `auth/me`, Asset-Typen und Custom Fields abrufbar.
- CLI-Passwortpfad und Session-Invalidierung sind nicht automatisiert getestet; der Setup-Weg (API) ist durch Integrationstest und Smoke-Test abgedeckt.

## Phase 3 – Dynamisches Datenmodell

**Umgesetzt**
- 17 Custom-Field-Typen inklusive `table`, `asset_ref`, `asset_refs` und `attachment`; zentrale Normalisierung/Validierung in `internal/fields`.
- Felddefinitionen mit Key (unveränderlich), Label, Beschreibung, Hilfetext, Einheit, Default-Wert, Validierungsregeln, Tabellenspalten, History-Schalter und Position.
- Asset-Typen mit Key, Name, Beschreibung, Icon, Position und Feldzuordnung (Pflichtfeld, Reihenfolge).
- Verlustfreie Typkonvertierung für bestehende Werte (`internal/fields/convert.go`); Ablehnung mit 422 und betroffenen Assets, wenn Daten verloren gehen würden.
- Löschschutz für benutzte Felder (`field_in_use`, optional `?force=1`); Referenzprüfung für `asset_ref`/`asset_refs`.

**Verifiziert**
- Integrationstests `TestAssetValidationAndPartialUpdate`: unbekannte Felder, Typfehler, Pflichtfelder, partielle Updates, Typwechsel-/Validierungsfehler.
- `TestFiltersReferencesAndMerge`: Referenzen, Backlinks, Filteroperatoren, Merge.
- Smoke-Test: Standardvorlage importiert 12 Asset-Typen und 31 Custom Fields; Asset mit Tabellenfeld (`installed_software`) wurde angelegt und gefiltert.

## Phase 4 – Asset-Verwaltung und REST-API

**Umgesetzt**
- CRUD für Assets, partielle `PATCH`-Updates, `POST /assets/upsert` (Identität über `source` + `external_id`) und `POST /assets/bulk-upsert` (max. 1.000, Ergebnis pro Element).
- Kernfelder: Name (max. 300), Typ, Status (frei, max. 64), Beschreibung, Tags (max. 64 Zeichen, case-insensitiv dedupliziert), externe Identifikatoren (unique pro `source`/`external_id`), Inventar-Zeitstempel/-Quelle.
- Feldwerte als kanonisches JSON; Default-Werte nur beim Anlegen; Pflichtfelder beim Update nicht leerbar.
- Änderungshistorie pro Feld (sofern `history_enabled`), inklusive Kernfeldern, Tags, Referenz-Detach und Inventarisierung.
- Suche/Filter/Sortierung/Pagination, gespeicherte Ansichten, Tags-Verwaltung, Statistiken.
- Referenzen/Backlinks, Löschschutz (`detach_refs`), Asset-Merge, Identifikator-Endpunkte.
- Anhänge: Upload/Download/Delete, Bindung an Anhang-Felder, Datei- und Typgrenzen, `Content-Disposition: attachment`.
- CSV-/JSON-Export und CSV-/JSON-Import mit Vorschau, Mapping, Dry-Run und Update über externe IDs.

**Verifiziert**
- Integrationstests `TestUpsertIdentityAndHistory` (Create/Update/Unchanged, partielle Felder, Historie), `TestFiltersReferencesAndMerge` (Filter, Referenzen, Merge), `TestCSVImportAndExport` (Preview, Import, Export).
- Smoke-Test: Asset anlegen, patchen, Upsert-Create und Upsert-Update mit Erhalt nicht übermittelter Felder, VM-Referenz auf Server, Backlinks/Referenzen, Filter `ram_mb > 20000`, Tabellenfilter `contains openssl`, Historie, Statistik, CSV-/JSON-Export, 422 bei unbekanntem Feld.
- Fehlerformat und Statuscodes (400/401/403/404/409/422/429) über die Handler und Tests abgedeckt.

## Phase 5 – Asset-Oberfläche

**Umgesetzt**
- React-/TypeScript-SPA (Vite) mit Dashboard, Asset-Liste (Suche, Filter, Sortierung, Spaltenauswahl, gespeicherte Ansichten), Asset-Detail (Felder, Anhänge, Historie, Referenzen, Stammdaten, Identifikatoren), Anlage/Bearbeitung, Merge und Löschen.
- Konfigurationsseiten für Asset-Typen und Custom Fields (inkl. Tabellen-Spalteneditor), Tags, Vorlagen, Import, Export.
- Admin-Seiten für Benutzer, API-Tokens, Backups und Einstellungen; API-Dokumentationsseite mit Swagger-UI; Setup-Assistent; Theme-Umschalter; deutsche Texte.
- Rollenbasierte Navigation und Routen-Guards; Session-/CSRF-Handling im API-Client.

**Verifiziert**
- `pnpm build` (inkl. `vendor-swagger.mjs`) erzeugte `internal/web/dist` mit gehashten Assets; `pnpm typecheck` (`tsc --noEmit`) ist als Skript vorhanden und wurde ausgeführt.
- Das Go-Binary bettet den Build ein und liefert die SPA inklusive SPA-Fallback und `/swagger/` aus.
- Kein Browser-E2E-Test (Playwright o. Ä.); die UI-Verifikation stützt sich auf Typecheck/Build und den API-Smoke-Test, nicht auf automatisierte Klicks.

## Phase 6 – Vorlagen und Import

**Umgesetzt**
- Deklaratives Vorlagenformat (`format_version: 1`) mit Metadaten, `custom_fields[]` und `asset_types[]` inklusive Feldzuweisung (`field`, `required`, `position`).
- Strukturvalidierung: Key-Muster, doppelte Keys, unbekannte Feldreferenzen, Pflichtnamen, Tabellenspalten, Default-Werte.
- Builtin-Vorlage `standard-infrastructure` (12 Asset-Typen, 31 Felder) über `templates/*.json` eingebettet, ID `builtin:standard-infrastructure`, nicht löschbar.
- Import mit Transaktion, Konflikterkennung und Auflösung `reuse`/`skip`/`overwrite`; Asset-Typen über `type:<key>`; `validate` rollt die Transaktion zurück; `save` legt die Vorlage ab.
- Export ausgewählter Asset-Typen als Vorlage; Import-/Export-Rundlauf über die API.
- CSV-/JSON-Import als zweiter, datenorientierter Weg (siehe Phase 4).

**Verifiziert**
- Integrationstests `TestTemplateConflicts`: Konflikt bei abweichender Felddefinition, Auflösung per `skip`/`reuse`/`overwrite`, Asset-Typ-Konflikt, Rollback bei unbehandelten Konflikten.
- Smoke-Test: Setup mit `builtin:standard-infrastructure`, Abruf von Asset-Typen und Custom Fields.
- Importpfad über `TestTemplateConflicts` und den Setup-Import im Smoke-Test abgedeckt; der Konfliktfall liefert `409 template_conflicts` mit Report. Ein separater manueller Import mit `resolutions` wurde nicht durchgeführt.

## Phase 7 – Backup und Betrieb

**Umgesetzt**
- Backup-Paket: ZIP mit SQLite-Snapshot via `VACUUM INTO`, Anhängen, effektiver YAML-Konfiguration und `manifest.json` (Formatversion 1, App-/Schema-Version, Zeitstempel, Anzahl der Anhang-Einträge).
- Automatischer Scheduler gemäß Fünf-Feld-Cron in lokaler Zeit (Prüfung alle 30 s, Dedupe pro Minute, 10-Minuten-Timeout), Retention über `backup.retention_count`.
- CLI `backup create|list|restore` und Admin-API `GET/POST/DELETE /backups` plus Download.
- Restore mit Archivvalidierung (sichere Pfade, Manifest, DB vorhanden, Formatversion), `PRAGMA integrity_check`, Sicherheitskopie `pre-restore-*.db`, atomarem Datenbanktausch inkl. Entfernen von `-wal`/`-shm`, Ersetzen der Anhänge und Migrationslauf beim nächsten Start; Lock-Datei verhindert Restore bei laufendem Server.
- Housekeeping: abgelaufene Sessions und History-Retention beim Start und alle 6 Stunden.
- Health-Endpoint (`/health`) mit DB-Ping und Schema-Version; Docker-Healthcheck im Image.

**Verifiziert**
- Integrationstest `TestBackupCreateAndRestore`: Backup erzeugen, Manifest prüfen, Daten verändern, Restore ausführen, Datenbestand und Schema nach dem Restore prüfen.
- Manueller CLI-Durchlauf: `backup create`, `backup list`, `backup restore` bei gestopptem Server, anschließender Neustart mit erfolgreicher Migration und `/health` mit erwarteter `schema_version`.
- Retention/Prune über die CLI beim Erstellen; Scheduler-Trigger wurde nicht mit verkürztem Cron end-to-end getestet.

## Phase 8 – Abschluss und Dokumentation

**Umgesetzt**
- Beispielkonfiguration `assetkit.example.yaml` (alle Schlüssel und Env-Overrides), README, dieses Fortschrittslog.
- Dokumentation `docs/configuration.md`, `docs/backup-restore.md`, `docs/field-types.md`, `docs/templates.md`.
- Dockerfile (Node-Build, Go-Build, Alpine-Runtime, Non-Root, `/data`-Volume) und `.dockerignore`; `.gitignore` für Laufzeitdaten, Caches und lokale Binaries.

**Verifiziert**
- `go build` und `go test ./...` (siehe Verifikationsbasis), Vite-Produktionsbuild, PowerShell-Smoke-Test, CLI-Backup/Restore.
- Cross-Compile für `linux/amd64`, `linux/arm64`, `windows/amd64` und `windows/arm64` mit `CGO_ENABLED=0` erfolgreich.
- Docker-Image wurde in dieser Umgebung nicht gebaut (kein Docker verfügbar); die Stages orientieren sich an `go.mod` (Go 1.26+) und dem pnpm-Lockfile (Version 9, pnpm 11). Der Dockerfile-Build ist damit **nicht** verifiziert.

## Verifikationsbasis

| Verfahren | Umfang | Ergebnis |
|---|---|---|
| Go-Integrationstests (`internal/api/api_test.go`, `httptest`) | 10 Tests: Setup/Auth/Permissions, Validierung/partielle Updates, Upsert/Historie, Filter/Referenzen/Merge, Vorlagenkonflikte, CSV-Import/-Export, Backup/Restore, Setup mit eigener Vorlage, Feldtypwechsel/Regelprüfung, Admin-Schutz/API-Tokens | im Abschlusslauf über `go test ./...` grün |
| PowerShell-Smoke-Test (`.smoke/smoke.ps1`) | Start, Health, Setup, Login/CSRF, Stammdaten, Asset-CRUD, partielles Update, Upsert create/update, Referenzen/Backlinks, Filter, Historie, Statistik, Exporte, Validierungsfehler | vollständig durchgelaufen („SMOKE DONE“) |
| Frontend | `pnpm build` (Vite + Swagger-Vendoring), `pnpm typecheck` (`tsc --noEmit`) | Produktionsbuild in `internal/web/dist` vorhanden (gehashte Assets) |
| Go-Build | `CGO_ENABLED=0 go build ./cmd/assetkit` | Binary `assetkit.exe` vorhanden und gestartet |
| Backup/Restore | CLI: Backup erzeugen, validieren, bei gestopptem Server zurückspielen, neu starten | erfolgreich; Migration und Health nach Neustart geprüft |

Einschränkung der Aussagekraft: Die Tests decken die API und zentrale Abläufe ab, nicht die React-Oberfläche im Browser, nicht den Docker-Build und nicht den automatischen Backup-Scheduler mit echtem Cron-Zeitfenster. Last-, Mehrinstanz- und Wiederherstellungs-Tests unter realen Ausfallbedingungen wurden nicht durchgeführt.

## Bekannte Einschränkungen

- **Single-Instance:** SQLite im WAL-Modus, keine gemeinsame Datenbank, kein horizontales Skalieren; max. 4 Verbindungen, `busy_timeout` 10 s. Parallele schreibende Instanzen auf derselben Datei sind nicht unterstützt.
- **Restore offline:** Nur bei gestopptem Server; keine Online-Wiederherstellung. Die Lock-Datei `.assetkit-running` ist eine Empfehlung, keine harte Sperre – nach einem Absturz kann sie veraltet sein und blockiert den Restore, bis sie manuell entfernt wird.
- **Restore-Umfang:** Die im Archiv enthaltene Konfiguration wird nicht angewendet; sie dient der Dokumentation. Anhänge werden immer vollständig durch den im Backup enthaltenen Satz ersetzt (auch leer); nur referenzierte Anhänge werden gesichert. `pre-restore-*.db`-Sicherheitskopien unterliegen nicht der Retention und sammeln sich an.
- **Schema-Version:** Ein Backup mit neuerer Schema-Version als die lokale Installation erzeugt nur eine Warnung; Migrationen können dann fehlschlagen. Ein Downgrade ist nicht vorgesehen.
- **OpenAPI:** Die vollständige Spezifikation liegt in `docs/openapi.yaml` (eingebettet, unter `/api/openapi.yaml` und `/swagger/` verfügbar).
- **Konfiguration:** `server.public_url`/`ASSETKIT_PUBLIC_URL` werden geladen, aber nicht verwendet; die öffentliche URL ist eine Datenbank-Einstellung. `server.read_timeout_seconds` hat keinen Env-Override. `logging.format` wird nicht validiert (alles außer `json` wird Text).
- **Historie:** Retention gilt global pro Installation, Cleanup nur beim Start und alle 6 Stunden. Kein Per-Feld-Retention, kein Restore einzelner Historieneinträge.
- **Feldtypen:** Typwechsel nur verlustfrei; beim Vorlagen-`overwrite` ist ein Typwechsel ausgeschlossen. Alle bestehenden Werte werden gegen neue Regeln geprüft. Tabellen unterstützen nur Text, Textarea, Integer, Decimal, Boolean, Date, Select und Asset-Ref als Spaltentypen.
- **Suche/Filter:** `LIKE`-basiert, kein Volltextindex; Filter auf Tabellen/JSON arbeiten auf dem JSON-Text. Maximal 50 Filter pro Anfrage.
- **Mengenlimits:** Body 32 MB (Default), Upload 50 MB (Default), CSV-Import 10.000 Zeilen, JSON-Import 5.000 Assets, Bulk-Upsert 1.000, Listen max. 200 pro Seite; Custom Fields/Vorlagen werden ungepaginated geliefert.
- **Sicherheit/Features:** Kein TLS, kein SSO/OIDC, keine 2FA, kein Per-Asset-ACL, keine verschlüsselten Backups, kein Virenscan für Anhänge, keine Anhang-Versionierung, keine Benachrichtigungen.
- **Docker:** Image und `.dockerignore` sind geschrieben, aber in dieser Umgebung nicht gebaut/getestet. Das Image nutzt `golang:1.27-alpine` für ein `go.mod` mit Go 1.26.0.
