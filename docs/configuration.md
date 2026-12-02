# Konfiguration

AssetKit liest eine YAML-Datei (Standard: `assetkit.yaml` im Arbeitsverzeichnis, per `serve -config <pfad>` änderbar) und überlagert sie mit Umgebungsvariablen.

**Reihenfolge:** eingebaute Defaults → YAML → `ASSETKIT_*`-Umgebungsvariablen → `serve -listen` (nur die Bind-Adresse).

Fehlt die Datei, startet AssetKit mit Defaults und schreibt beim `serve`-Start automatisch eine Default-Konfiguration an den angegebenen Pfad. Eine vorhandene, aber unlesbare Datei oder ungültiges YAML bricht den Start ab. Unbekannte YAML-Schlüssel werden derzeit ignoriert.

## Schlüssel

| Schlüssel | Default | Umgebungsvariable | Hinweise |
|---|---|---|---|
| `server.listen` | `127.0.0.1:8080` | `ASSETKIT_LISTEN` | Bind-Adresse; `http://`/`https://`-Präfix wird entfernt. Leer = Fehler. |
| `server.public_url` | `""` | `ASSETKIT_PUBLIC_URL` | Wird geladen, aber **nicht angewendet**. Die öffentliche URL ist die Datenbank-Einstellung `public_url`. |
| `server.secure_cookies` | `false` | `ASSETKIT_SECURE_COOKIES` | `Secure`-Flag für Session- und CSRF-Cookie; bei HTTPS aktivieren. |
| `server.read_timeout_seconds` | `60` | – | Nur YAML. Write-Timeout 5 min, Idle 120 s, Header 15 s sind fest. |
| `server.request_body_limit_mb` | `32` | `ASSETKIT_BODY_LIMIT_MB` | JSON-Body-Limit; wird auf `uploads.max_file_size_mb + 4` angehoben, wenn nötig. |
| `storage.data_dir` | `./data` | `ASSETKIT_DATA_DIR` | Basis für DB, Anhänge, Backups; wird beim Start angelegt. |
| `storage.database` | `""` | `ASSETKIT_DATABASE` | Leer = `<data_dir>/assetkit.db`. |
| `storage.attachments_dir` | `""` | `ASSETKIT_ATTACHMENTS_DIR` | Leer = `<data_dir>/attachments`. |
| `logging.level` | `info` | `ASSETKIT_LOG_LEVEL` | `debug`, `info`, `warn`, `error`; andere Werte = Startfehler. |
| `logging.format` | `text` | `ASSETKIT_LOG_FORMAT` | `json` oder `text`; nur `json` wird speziell behandelt, alles andere ist Text. |
| `history.retention_days` | `365` | `ASSETKIT_HISTORY_RETENTION_DAYS` | `0` = unbegrenzt; negativ = Startfehler. |
| `backup.enabled` | `true` | `ASSETKIT_BACKUP_ENABLED` | Nur der Scheduler; manuelle Backups bleiben möglich. |
| `backup.directory` | `""` | `ASSETKIT_BACKUP_DIR` | Leer = `<data_dir>/backups`. |
| `backup.schedule` | `0 3 * * *` | `ASSETKIT_BACKUP_SCHEDULE` | Fünf-Feld-Cron, lokale Serverzeit; `*`, Listen, Ranges, Steps. |
| `backup.retention_count` | `7` | `ASSETKIT_BACKUP_RETENTION_COUNT` | Minimum 1; älteste `*.zip` werden gelöscht. |
| `uploads.max_file_size_mb` | `50` | `ASSETKIT_MAX_FILE_SIZE_MB` | Pro Datei; Body-Limit wird automatisch angepasst. |
| `auth.session_hours` | `168` | `ASSETKIT_SESSION_HOURS` | Sitzungsdauer; `<= 0` fällt auf 168 zurück. |
| `auth.login_attempts_per_minute` | `10` | `ASSETKIT_LOGIN_RATE_LIMIT` | Pro Client-IP; `<= 0` fällt auf 10 zurück. |

Boolesche Env-Variablen akzeptieren die üblichen Schreibweisen (`true/false`, `1/0`, `t/f`); ungültige Werte werden stillschweigend ignoriert. Zahlen werden per `strconv.Atoi` gelesen, ebenfalls stillschweigend ignoriert, wenn ungültig.

### Abgeleitete Pfade

| Zweck | Effektiver Pfad |
|---|---|
| Datenbank | `storage.database`, sonst `<data_dir>/assetkit.db` |
| Anhänge | `storage.attachments_dir`, sonst `<data_dir>/attachments` |
| Backups | `backup.directory`, sonst `<data_dir>/backups` |
| Runtime-Lock | `<data_dir>/.assetkit-running` (PID, solange der Server läuft) |

Relative Pfade beziehen sich auf das Arbeitsverzeichnis des Prozesses. Beim Start werden `data_dir`, Anhangs- und Backup-Verzeichnis mit `0755` angelegt; schlägt das fehl, bricht der Start ab. Das Datenbankverzeichnis wird zusätzlich vom Store angelegt.

## Reverse Proxy und TLS

AssetKit terminiert kein TLS und setzt keine Weiterleitungen. Für HTTPS einen Proxy davorsetzen und AssetKit hinter `127.0.0.1` belassen:

```nginx
server {
    listen 443 ssl http2;
    server_name assets.example.com;

    ssl_certificate     /etc/letsencrypt/live/assets.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/assets.example.com/privkey.pem;

    client_max_body_size 64m;          # >= request_body_limit_mb
    proxy_read_timeout   300s;         # Exporte/Backups können länger dauern

    location / {
        proxy_pass         http://127.0.0.1:8080;
        proxy_set_header   Host              $host;
        proxy_set_header   X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header   X-Forwarded-Proto $scheme;
    }
}
```

- `server.secure_cookies: true` setzen, sobald die Instanz über HTTPS erreichbar ist; sonst bleiben Cookies auf HTTP beschränkt.
- `X-Forwarded-For` wird für das Login-Rate-Limit ausgewertet (erstes Element). Nur vertrauenswürdige Proxys sollten dieses Header-Feld setzen; bei direkter Exposition ist es fälschbar.
- Ein Betrieb ohne Proxy ist nur für `127.0.0.1` oder ein vertrauenswürdiges Netz vorgesehen. Ein eingebauter TLS-/ACME-Support existiert nicht.
- Die öffentliche URL unter **Einstellungen** ist derzeit rein informativ; aus `server.public_url`/`ASSETKIT_PUBLIC_URL` wird sie nicht übernommen.

## Logging

- Ziel ist immer `stdout` (`slog`); Rotation übernimmt die Umgebung (systemd/journald, Docker, Logrotate).
- `text` ist menschenlesbar, `json` maschinenlesbar (ein Objekt pro Zeile).
- `info` loggt Start, Shutdown, Migrationen, Backup-Erstellung und Fehler; HTTP-Requests werden nur auf `debug` protokolliert.
- Unerwartete API-Fehler und Panics werden mit `error` geloggt, der Client erhält `500 internal_error`.
- Logs enthalten keine Passwörter oder Tokens; Fehlermeldungen können Pfade und Asset-Namen enthalten.

## Health-Endpoint

`GET /health` ist öffentlich und ohne Authentifizierung erreichbar:

```json
{"status":"ok","version":"1.0.0","time":"2026-01-01T12:00:00Z","database":"ok","schema_version":1}
```

- `200` bei erfolgreichem DB-Ping und lesbarer Schema-Version.
- `503` mit `status: degraded` und `database: unavailable` bzw. Fehlertext bei Problemen.
- Geeignet für Docker-`HEALTHCHECK`, systemd-Watchdog und Loadbalancer; die Antwort ist bewusst klein.

## Shutdown und Neustart

- `SIGINT`/`SIGTERM` lösen einen Graceful Shutdown aus: keine neuen Requests, laufende Requests bis zu 20 Sekunden, dann `Close`.
- Backup-Scheduler und Housekeeping werden über den Context beendet; ein laufendes Backup kann abgebrochen werden, temporäre Verzeichnisse werden aufgeräumt.
- Die Lock-Datei `.assetkit-running` wird entfernt; die SQLite-Verbindung wird geschlossen (WAL-Dateien können bestehen bleiben und werden beim nächsten Start weiterverwendet).
- Konfigurationsänderungen werden **nicht** im laufenden Betrieb neu geladen – Neustart erforderlich. Ein `SIGHUP`-Reload existiert nicht.

## Betriebshinweise

- Ein Prozess pro Datenbank. SQLite erlaubt keine sinnvolle Mehrinstanz-Nutzung auf gemeinsamem Speicher; max. 4 Verbindungen, `busy_timeout` 10 s, WAL und `synchronous=NORMAL`.
- Verzeichnisse und DB-Datei nur für den Dienstbenutzer lesbar halten; sie enthalten Passwort-Hashes, Asset-Daten und Anhänge.
- Backups nicht auf dasselbe Volume wie die Datenbank legen, wenn Ausfallsicherheit gefragt ist; die Retention löscht nur `*.zip`.
- `assetkit backup restore` benötigt einen gestoppten Server; siehe [backup-restore.md](backup-restore.md).
- In Docker `/data` als Volume mounten und dem Container-UID `10001` Schreibrechte geben; das Image setzt `ASSETKIT_LISTEN=0.0.0.0:8080`.
