# AssetKit

**Small by design. Flexible by nature.**

AssetKit ist ein schlankes, selbst gehostetes Asset-Management-System: ein einzelnes Go-Binary mit eingebetteter React-Oberfläche, SQLite-Datenbank (WAL) und einer REST-API unter `/api/v1`. Asset-Typen und Felder werden zur Laufzeit definiert – ohne Schema-Migration und ohne externen Dienst; UI, Swagger-UI und Vorlagen sind eingebettet.

## Funktionen

- **Dynamisches Datenmodell:** globale Custom Fields, 17 Feldtypen (u. a. Text, Zahl, Datum, Auswahl, JSON, Tabellen, Asset-Referenzen, Anhänge), Zuordnung zu Asset-Typen inklusive Pflichtfeld und Reihenfolge.
- **Assets:** feste Kernfelder (Name, Typ, Status, Beschreibung, Tags, externe Identifikatoren, Inventar-Zeitstempel) plus freie Feldwerte; Änderungshistorie pro Feld.
- **Suchen und Filtern:** Volltextsuche, Filter nach Typ/Status/Tag, strukturierte Feld-Filter (`eq`, `contains`, `gt`, `between`, `is_empty`, …), Sortierung, Pagination, gespeicherte Ansichten.
- **Beziehungen:** `asset_ref`/`asset_refs` mit Referenz- und Backlink-Ansicht, Löschschutz bei bestehenden Referenzen (`?detach_refs=1`), Zusammenführen von Assets.
- **Anhänge:** Upload pro Asset, optional an ein Anhang-Feld gebunden, Download über die API, Grenzen pro Feld (`allowed_extensions`, `max_size_mb`) und global (`uploads.max_file_size_mb`).
- **Import/Export:** CSV- und JSON-Export, CSV-Import mit Spaltenzuordnung/Vorschau/Dry-Run, JSON-Import, idempotenter Upsert über `source` + `external_id`.
- **Vorlagen:** Asset-Typen und Custom Fields als versionierte JSON-Vorlage importieren/exportieren; mitgelieferte Vorlage „Standard Infrastructure“; Konfliktauflösung `reuse`/`skip`/`overwrite`.
- **Benutzer und Zugriff:** Rollen `admin`, `editor`, `viewer`; Argon2id-Passwörter; Sessions mit CSRF-Schutz; scoped API-Tokens (`read`/`write`/`admin`), die nie mehr dürfen als ihr Besitzer; Login-Rate-Limit.
- **Betrieb:** automatische und manuelle ZIP-Backups (Datenbank-Snapshot, Anhänge, effektive Konfiguration, Manifest), CLI-Restore, Health-Endpoint, Graceful Shutdown, versionierte SQLite-Migrationen.

## Schnellstart (natives Binary)

Voraussetzung: das gebaute Binary `assetkit` (Linux/macOS) bzw. `assetkit.exe` (Windows) – siehe [Bauen](#aus-quellcode-bauen).

```bash
# im gewünschten Datenverzeichnis starten
./assetkit serve

# optional: eigene Konfiguration und abweichender Port
./assetkit serve -config /etc/assetkit/assetkit.yaml -listen 0.0.0.0:8080
```

Unter Windows: `.\assetkit.exe serve`. Beim ersten Start schreibt `serve` eine Default-Konfiguration nach `assetkit.yaml` (falls nicht vorhanden), legt `./data`, `./data/attachments` und `./data/backups` an und lauscht auf `127.0.0.1:8080`. Danach im Browser `http://127.0.0.1:8080` öffnen; ohne Benutzerkonto startet automatisch der Einrichtungsassistent. `assetkit version` zeigt Version, Commit, Build-Datum und Go-Version.

## Konfiguration

Alle Werte existieren als YAML-Schlüssel **und** als Umgebungsvariable; Umgebungsvariablen überschreiben die Datei. Vollständige Datei: [`assetkit.example.yaml`](assetkit.example.yaml), Details: [`docs/configuration.md`](docs/configuration.md).

| YAML-Schlüssel | Default | Umgebungsvariable |
|---|---|---|
| `server.listen` | `127.0.0.1:8080` | `ASSETKIT_LISTEN` |
| `server.public_url` | `""` | `ASSETKIT_PUBLIC_URL` (derzeit ohne Laufzeitwirkung) |
| `server.secure_cookies` | `false` | `ASSETKIT_SECURE_COOKIES` |
| `server.read_timeout_seconds` | `60` | – (nur YAML) |
| `server.request_body_limit_mb` | `32` | `ASSETKIT_BODY_LIMIT_MB` |
| `storage.data_dir` | `./data` | `ASSETKIT_DATA_DIR` |
| `storage.database` | `""` → `<data_dir>/assetkit.db` | `ASSETKIT_DATABASE` |
| `storage.attachments_dir` | `""` → `<data_dir>/attachments` | `ASSETKIT_ATTACHMENTS_DIR` |
| `logging.level` | `info` | `ASSETKIT_LOG_LEVEL` |
| `logging.format` | `text` | `ASSETKIT_LOG_FORMAT` |
| `history.retention_days` | `365` (`0` = unbegrenzt) | `ASSETKIT_HISTORY_RETENTION_DAYS` |
| `backup.enabled` | `true` | `ASSETKIT_BACKUP_ENABLED` |
| `backup.directory` | `""` → `<data_dir>/backups` | `ASSETKIT_BACKUP_DIR` |
| `backup.schedule` | `0 3 * * *` (5-Feld-Cron, lokale Zeit) | `ASSETKIT_BACKUP_SCHEDULE` |
| `backup.retention_count` | `7` | `ASSETKIT_BACKUP_RETENTION_COUNT` |
| `uploads.max_file_size_mb` | `50` | `ASSETKIT_MAX_FILE_SIZE_MB` |
| `auth.session_hours` | `168` | `ASSETKIT_SESSION_HOURS` |
| `auth.login_attempts_per_minute` | `10` | `ASSETKIT_LOGIN_RATE_LIMIT` |

`request_body_limit_mb` wird automatisch auf `max_file_size_mb + 4` angehoben, wenn es kleiner wäre. `serve -listen` hat Vorrang vor `server.listen`. Fehlt die Konfigurationsdatei, gelten Defaults (kein Fehler); eine vorhandene, aber unlesbare Datei bricht den Start ab.

## Ersteinrichtung

Der Assistent erscheint automatisch, solange kein Benutzer existiert (vier Schritte):

1. **Administrator:** Benutzername (3–64 Zeichen: Buchstaben, Ziffern, `.`, `-`, `_`) und Passwort (mindestens 10 Zeichen).
2. **Einstellungen:** Anwendungsname und öffentliche URL (wird als Datenbank-Einstellung gespeichert).
3. **Vorlagen:** mitgelieferte Vorlagen (standardmäßig vorausgewählt) und/oder eigene JSON-Dateien; Dateien werden vor dem Import validiert.
4. **Abschluss:** Zusammenfassung, automatische Anmeldung.

Nach dem Setup sind `/api/v1/setup` und die Einrichtung gesperrt (409), solange Benutzer existieren. Asset-Status, Anwendungsname und öffentliche URL lassen sich später unter **Einstellungen** ändern; Benutzer und Tokens unter **Benutzer** bzw. **API-Tokens**.

## Aus Quellcode bauen

Voraussetzungen: Go 1.26+ (siehe `go.mod`), Node.js 24 und pnpm 11 (Corepack). Das Frontend wird zuerst gebaut, danach wird es per `go:embed` in das Binary aufgenommen – Ergebnis ist **ein** Binary.

```bash
# 1) Frontend (vendored Swagger-UI + Vite-Build nach internal/web/dist)
cd web
corepack enable
pnpm install --frozen-lockfile
pnpm build
pnpm typecheck        # optional: TypeScript-Prüfung

# 2) Backend (CGO wird nicht benötigt)
cd ..
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.version=1.0.0 -X main.commit=$(git rev-parse --short HEAD) -X main.buildDate=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  -o assetkit ./cmd/assetkit
```

`internal/web/dist` liegt im Repository und wird von `go:embed` benötigt; ein reiner `go build` funktioniert daher auch ohne Node.js. Nach Änderungen an `web/src` muss `pnpm build` erneut laufen. `pnpm build` ruft zuerst `scripts/vendor-swagger.mjs` auf (kopiert die Swagger-UI-Assets) und schreibt dann nach `../internal/web/dist`.

## Docker

Das Image baut Frontend und Backend in getrennten Stages und läuft als nicht-privilegierter Benutzer (UID/GID `10001`); `/data` ist das Daten-Volume, die Konfiguration liegt unter `/data/assetkit.yaml`.

```bash
docker build -t assetkit:1.0.0 .

docker run -d --name assetkit -p 8080:8080 \
  -v assetkit-data:/data \
  -e ASSETKIT_BACKUP_ENABLED=true \
  assetkit:1.0.0
```

- Das Image setzt `ASSETKIT_LISTEN=0.0.0.0:8080`, damit der Container erreichbar ist. Eine eigene Konfiguration nach `/data/assetkit.yaml` mounten; die dortige `listen`-Angabe wird von der Env-Variable überschrieben, wenn sie gesetzt bleibt.
- Bind-Mounts müssen für UID `10001` beschreibbar sein (`chown -R 10001:10001 ./data`), sonst schlagen Datenbank, Anhänge und Backups fehl. Healthcheck: `GET /health`; Logs: `docker logs -f assetkit`.

## Backup und Restore

Backups sind ZIP-Archive mit SQLite-Snapshot (`VACUUM INTO`), Anhängen, effektiver Konfiguration und `manifest.json` (Formatversion 1). Automatische Backups laufen gemäß `backup.schedule`, solange `backup.enabled: true` ist; die Retention behält die neuesten `backup.retention_count` Archive.

```bash
assetkit backup create -config /etc/assetkit/assetkit.yaml
assetkit backup list   -config /etc/assetkit/assetkit.yaml
# Server vorher stoppen! -config darf vor oder nach dem Archivpfad stehen:
assetkit backup restore -config /etc/assetkit/assetkit.yaml /backups/assetkit-backup-20260101-030000.zip
```

Der Restore verweigert die Arbeit, solange die Lock-Datei `.assetkit-running` im Datenverzeichnis liegt (Server läuft noch). Er validiert das Archiv, prüft die Datenbank (`PRAGMA integrity_check`), legt eine Sicherheitskopie als `pre-restore-<Zeitstempel>.db` im Backup-Verzeichnis ab und ersetzt Datenbank und Anhänge; Migrationen laufen beim nächsten Start. Details, Ablauf und Grenzen: [`docs/backup-restore.md`](docs/backup-restore.md).

## API

Basis: `http://127.0.0.1:8080/api/v1`. Authentifizierung entweder per Session-Cookie (WebUI; mutierende Requests brauchen zusätzlich `X-CSRF-Token`) oder per `Authorization: Bearer <token>`. Swagger-UI: `/swagger/`, OpenAPI-YAML: `/api/openapi.yaml`, Health: `/health`.

```bash
# Session anmelden (nach Setup), CSRF-Token aus der Antwort lesen
resp=$(curl -sS -c cookies.txt -X POST http://127.0.0.1:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' -d '{"username":"admin","password":"MeinSicheresPasswort"}')
csrf=$(printf '%s' "$resp" | jq -r .csrf_token)

# API-Token mit Schreibrecht erzeugen (wird nur einmal ausgegeben)
curl -sS -b cookies.txt -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' \
  -d '{"name":"ansible","scope":"write"}' http://127.0.0.1:8080/api/v1/tokens | jq -r .token
```

```bash
TOKEN=ak_...   # Token aus der Antwort bzw. aus dem UI

# Asset anlegen
curl -sS -X POST http://127.0.0.1:8080/api/v1/assets \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"srv-042","asset_type":"physical_server","tags":["prod"],
       "fields":{"manufacturer":"Dell","ram_mb":32768,"ip_address":"10.0.0.42"}}'

# Idempotenter Upsert: source + external_id identifizieren das Asset; nur
# angegebene Felder ändern sich (partielles Update).
curl -sS -X POST http://127.0.0.1:8080/api/v1/assets/upsert \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"source":"ansible","external_id":"srv-042","fields":{"os":"Debian","os_version":"13"}}'

# Filtern, sortieren, paginieren (per_page max. 200)
curl -sS -G -H "Authorization: Bearer $TOKEN" --data-urlencode 'type=physical_server' \
  --data-urlencode 'filters=[{"field":"ram_mb","op":"gt","value":16384}]' \
  --data-urlencode 'sort=name' --data-urlencode 'order=asc' --data-urlencode 'page=1' \
  http://127.0.0.1:8080/api/v1/assets

# Export (CSV oder JSON; columns = Custom-Field-Keys)
curl -sS -H "Authorization: Bearer $TOKEN" -o assets.csv \
  'http://127.0.0.1:8080/api/v1/export/assets.csv?type=physical_server&columns=manufacturer,ram_mb'
```

Weitere Endpunkte u. a.: `/assets/{id}/history`, `/assets/{id}/references`, `/assets/{id}/backlinks`, `/assets/{id}/attachments`, `/assets/{id}/merge`, `/assets/bulk-upsert` (max. 1000), `/import/csv`, `/import/json`, `/templates/*`, `/backups/*`, `/users`, `/tokens`, `/settings`, `/stats`. Fehler kommen als `{"error":{"code":"…","message":"…","details":…}}` mit passendem HTTP-Status (422 Validierung, 409 Konflikt, 401/403 Auth, 429 Rate-Limit).

## Vorlagen importieren

Eine Vorlage beschreibt Custom Fields und Asset-Typen deklarativ (`format_version: 1`). Sie kann im Assistenten, über die UI oder per API importiert werden; Konflikte mit vorhandenen Definitionen werden als `409 template_conflicts` gemeldet und müssen über `resolutions` aufgelöst werden.

```bash
# Importieren; Konflikte gezielt auflösen (optional vorher /templates/validate)
jq -c '{content: ., resolutions: {"model":"reuse","type:switch":"overwrite"}}' \
  templates/standard-infrastructure.json > /tmp/tpl.json
curl -sS -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data @/tmp/tpl.json http://127.0.0.1:8080/api/v1/templates/import
```

Auflösungswerte: `reuse`, `skip`, `overwrite` – für Asset-Typen mit Präfix, z. B. `"type:switch": "overwrite"`. Format, Regeln und Konfliktlogik: [`docs/templates.md`](docs/templates.md).

## Ansible-Integration

Ein eigenes Ansible-Modul oder eine Collection ist nicht Teil dieses Repositories. Die Inventarisierung nutzt die REST-API mit einem Token im Scope `write` und dem `uri`-Modul; `source` + `external_id` machen den Aufruf idempotent, nicht übermittelte Felder bleiben unverändert.

```yaml
- name: AssetKit-Inventar aktualisieren
  uri:
    url: "https://assets.example.com/api/v1/assets/upsert"
    method: POST
    headers: { Authorization: "Bearer {{ assetkit_token }}" }
    body_format: json
    body:
      source: ansible
      external_id: "{{ inventory_hostname }}"
      name: "{{ inventory_hostname }}"
      asset_type: physical_server
      fields: { os: "{{ ansible_distribution }}", ram_mb: "{{ ansible_memtotal_mb | int }}" }
  delegate_to: localhost
```

Für Massenläufe `POST /api/v1/assets/bulk-upsert` (Array oder `{"assets":[…]}`) verwenden; das Token gehört in Ansible Vault o. Ä., nicht in Playbooks. Der Scope `write` erlaubt Asset-Änderungen, aber keine Benutzer-, Feld- oder Backup-Verwaltung.

## CLI

```text
assetkit serve [-config assetkit.yaml] [-listen 127.0.0.1:8080]
assetkit version
assetkit backup create|list  [-config assetkit.yaml]
assetkit backup restore      [-config assetkit.yaml] <backup.zip>
assetkit admin create-user   [-config …] -username NAME [-role admin|editor|viewer] [-display-name NAME] [-password PW]
assetkit admin reset-password[-config …] [-username NAME] [-password PW]
assetkit help
```

Passwörter werden interaktiv ohne Echo abgefragt (mindestens 10 Zeichen); `-password` existiert für Automatisierung, erscheint aber in Shell-History und Prozessliste. `reset-password` invalidiert alle Sessions des Benutzers. Die Backup-Unterbefehle öffnen die Datenbank direkt und benötigen keinen laufenden Server – außer `restore`, das einen gestoppten Server voraussetzt.

## Projektstruktur

```text
cmd/assetkit/          CLI-Einstieg (serve, backup, admin)
internal/api/          REST-Handler, Routing, Auth-/CSRF-Middleware
internal/auth/         Argon2id, Sessions, API-Tokens, Cron-Parser
internal/backup/       Backup/Restore (ZIP, VACUUM INTO)
internal/config/       YAML + ASSETKIT_*-Overrides, Pfadableitung
internal/fields/       17 Feldtypen: Normalisierung, Validierung, Konvertierung
internal/model/        Gemeinsame Datenstrukturen
internal/server/       HTTP-Server, Backup-Scheduler, Housekeeping
internal/store/        SQLite (modernc, WAL) und SQL-Migrationen
internal/tmpl/         Vorlagenformat, Validierung, Builtin-Templates
internal/web/          React-Build (dist) für go:embed
web/                   React-/TypeScript-Quellen (Vite, pnpm)
templates/             Mitgelieferte JSON-Vorlagen
docs/                  Konfiguration, Backup, Feldtypen, Vorlagen, OpenAPI
embed.go               Bettet OpenAPI-Spec und Vorlagen ein
```

## Sicherheit

- **Netzwerk/Erstsicherung:** Standardbindung ist `127.0.0.1:8080`. Für LAN/Internet einen TLS-terminierenden Reverse-Proxy davor setzen, `server.secure_cookies: true` aktivieren (nur mit HTTPS) und `X-Forwarded-For` durchreichen (genutzt für Login-Rate-Limit und Session-IP). Solange kein Benutzer existiert, sind Setup-Endpunkt und Assistent offen – Einrichtung direkt nach dem ersten Start abschließen.
- **Passwörter/CLI:** Argon2id (64 MiB, t=3, p=2), mindestens 10 Zeichen. `admin reset-password` ist der Notfallweg; es gibt kein Self-Service-Reset und keine 2FA. `-password` vermeiden (Prozessliste/History).
- **Sessions/Tokens:** Session-Cookies sind `HttpOnly` und `SameSite=Lax`; CSRF-Token im Cookie plus `X-CSRF-Token`-Header. API-Tokens werden nur als SHA-256-Hash gespeichert, einmal im Klartext ausgegeben und können die Rolle ihres Besitzers nicht überschreiten.
- **Rollen:** global (kein Per-Asset-ACL). `viewer` liest, `editor` ändert Assets/Anhänge/Tags/Importe, `admin` verwaltet Benutzer, Felder, Typen, Vorlagen, Einstellungen und Backups.
- **Anhänge/Backups:** werden unverschlüsselt gespeichert, nicht auf Malware geprüft und als Download mit `Content-Disposition: attachment` ausgeliefert. Backup-Archive enthalten die komplette Datenbank inklusive Passwort-Hashes – entsprechend schützen und offsite kopieren.
- **Transport:** AssetKit bringt kein TLS mit. Kein HSTS; für die Anwendung wird eine strikte Content-Security-Policy gesetzt (Swagger UI ausgenommen, da sie ein Inline-Bootstrap-Skript nutzt). `X-Content-Type-Options`, `X-Frame-Options: SAMEORIGIN` und `Referrer-Policy` werden gesetzt.

## Bekannte Einschränkungen

- **Eine Instanz:** SQLite im WAL-Modus, kein Shared Storage, kein horizontales Skalieren. Ein Serverprozess pro Datenbank; `busy_timeout` 10 s, max. 4 Verbindungen.
- **Restore nur offline:** Der Server muss gestoppt sein; es gibt keinen Online-Restore. Eine veraltete Lock-Datei `.assetkit-running` blockiert den Restore, bis sie nach Prüfung manuell entfernt wird.
- **Anhänge werden vollständig ersetzt:** Ein Restore stellt exakt die im Backup enthaltenen Anhänge wieder her (auch leer). Die effektive Konfiguration liegt im Archiv, wird aber nicht angewendet; Konfiguration separat verwalten.
- **Feldtyp-Wechsel:** nur verlustfreie Konvertierungen; bestehende Werte werden geprüft und der Wechsel ggf. mit 422 abgelehnt. Beim Vorlagen-`overwrite` ist ein Typwechsel nicht erlaubt; alle bestehenden Werte werden gegen die neue Definition geprüft.
- **OpenAPI:** Die vollständige Spezifikation liegt in `docs/openapi.yaml` und wird unter `/api/openapi.yaml` sowie in der Swagger-UI (`/swagger/`) ausgeliefert.
- **`server.public_url`/`ASSETKIT_PUBLIC_URL` ohne Wirkung:** Die öffentliche URL ist eine Datenbank-Einstellung (informativ); die YAML-/Env-Variante wird geladen, aber nicht verwendet.
- **Historie global:** `history.retention_days` gilt für alle Assets; Cleanup läuft beim Start und alle 6 Stunden, nicht sofort. Pro Feld lässt sich Historie nur ein-/ausschalten.
- **Feldtyp-Wechsel:** nur verlustfreie Konvertierungen; bestehende Werte werden geprüft und der Wechsel ggf. mit 422 abgelehnt. Beim Vorlagen-`overwrite` ist ein Typwechsel nicht erlaubt; alle bestehenden Werte werden gegen die neue Definition geprüft.
- **Suche/Limits:** `LIKE`-basiert (kein Volltextindex); Filter auf Tabellen/JSON arbeiten auf dem JSON-Text und können unscharf treffen. Body 32 MB (Default), Upload 50 MB (Default), CSV-Import 10.000 Zeilen, JSON-Import 5.000 Assets, Bulk-Upsert 1.000 Assets, API-Liste max. 200 pro Seite.
- **Kein SSO/2FA/Per-Asset-ACL**, keine Benachrichtigungen, keine verschlüsselten Backups, keine Anhänge-Versionierung. Die UI ist deutschsprachig; API-Antworten und Fehlercodes sind englisch.

## Dokumentation

- [Konfiguration](docs/configuration.md) – Schlüssel, Defaults, Env-Overrides, Reverse Proxy, Logging, Health, Shutdown
- [Backup und Restore](docs/backup-restore.md) – Format, Automatik, CLI, Wiederherstellung, Sicherheit
- [Feldtypen](docs/field-types.md) und [Vorlagen](docs/templates.md) – Speicherung/Validierung, JSON-Format, Konfliktauflösung
