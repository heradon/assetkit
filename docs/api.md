# AssetKit REST API – Kurzanleitung

Die vollständige, maschinenlesbare Referenz ist [openapi.yaml](openapi.yaml). Sie
wird in die AssetKit-Binary eingebettet und ist zur Laufzeit unter
`GET /api/openapi.yaml` sowie über die Swagger-UI unter `/swagger/` abrufbar.

## Basis-URL und Format

- Standard: `http://127.0.0.1:8080`, API-Präfix `/api/v1`
- Health-Check: `GET /health` (öffentlich, liefert `status`, `version`, `database`)
- Alle Antworten sind JSON (`application/json; charset=utf-8`), Zeitstempel sind
  RFC 3339 in UTC.
- Es gibt keine API-Versionierung über Header; die Version steckt im Pfad.

## Authentifizierung

### Session-Cookie (WebUI)

```http
POST /api/v1/auth/login
Content-Type: application/json

{"username": "admin", "password": "..."}
```

Die Antwort enthält `user` und `csrf_token`; zusätzlich werden die Cookies
`assetkit_session` (HttpOnly) und `assetkit_csrf` gesetzt. Bei **allen
schreibenden Requests** (POST, PATCH, PUT, DELETE), die per Cookie
authentifiziert sind, muss der CSRF-Token zusätzlich im Header stehen:

```http
X-CSRF-Token: <csrf_token aus Login/Antwort oder assetkit_csrf-Cookie>
```

`POST /api/v1/auth/logout` beendet die Session. `GET /api/v1/auth/me` liefert
den aktuellen Benutzer, `via` (`session`/`token`), die konfigurierten Statuswerte
und den CSRF-Token (bei Bearer-Auth leer).

### Bearer-Token (Automatisierung)

API-Tokens werden über `POST /api/v1/tokens` erzeugt (Session + CSRF oder ein
bereits vorhandenes Bearer-Token). Der Klartext-Token wird **nur einmal** in der
Antwort (`token`) angezeigt. Danach:

```http
Authorization: Bearer ak_...
```

Bearer-Requests benötigen keinen CSRF-Header. Bei gleichzeitigem Cookie und
Bearer-Header hat der Bearer-Header Vorrang.

Token-Scopes werden auf Rollen abgebildet: `read` → `viewer`, `write` →
`editor`, `admin` → `admin`. Ein Token kann nie mehr Rechte als sein Besitzer
haben. Für einen Schreib-Token (z. B. Ansible) braucht der Benutzer daher
mindestens die Rolle `editor`.

### Rollen

| Rolle | Rechte |
|---|---|
| `viewer` | Lesen, Exportieren, eigene Tokens und eigene gespeicherte Ansichten verwalten |
| `editor` | zusätzlich Assets anlegen/ändern/löschen, Upsert, Bulk-Upsert, Import, Tags und Anhänge |
| `admin` | zusätzlich Benutzer, Einstellungen, Asset-Typen, Custom Fields, Vorlagen und Backups verwalten |

### Ersteinrichtung

`GET /api/v1/meta` und `GET /api/v1/setup` sind öffentlich. Solange kein
Benutzer existiert, liefern alle geschützten Endpunkte `409 setup_required`.
`POST /api/v1/setup` legt den ersten Admin an, importiert optionale Vorlagen und
meldet den Admin direkt an.

## Fehlerformat

Alle Fehler haben dieselbe Hülle:

```json
{
  "error": {
    "code": "validation_error",
    "message": "validation failed",
    "details": [
      {"field": "ram_mb", "message": "must be greater than or equal to 0"}
    ]
  }
}
```

| Status | `code` (typisch) | Bedeutung |
|---|---|---|
| 400 | `bad_request` | ungültiges JSON, leerer Body, fehlender Multipart-Teil |
| 401 | `unauthorized` | Session/Token fehlt, ungültig oder abgelaufen |
| 403 | `forbidden`, `csrf_failed`, `account_disabled`, `invalid_password` | Rolle, CSRF oder Konto |
| 404 | `not_found` | Ressource oder Endpunkt existiert nicht |
| 409 | `conflict`, `setup_required`, `field_in_use`, `template_conflicts`, `merge_conflicts` | Zustandskonflikt; `details` enthält ggf. Struktur |
| 413 | `payload_too_large` | Body/Upload überschreitet das konfigurierte Limit |
| 422 | `validation_error` | Validierung; `details` ist eine Liste von `{field,column,message}` |
| 429 | `rate_limited` | zu viele Login-Versuche pro IP |
| 500 | `internal_error` | unerwarteter Serverfehler |

## Pagination und Suche

Listen-Endpunkte akzeptieren `page` (Default 1) und `per_page` (Default 25,
Maximum 200; größere Werte werden gekappt). Die Antwort ist:

```json
{"items": [], "total": 0, "page": 1, "per_page": 25, "pages": 0}
```

`GET /api/v1/assets` unterstützt:

| Parameter | Bedeutung |
|---|---|
| `q` | Volltextsuche über Name, Beschreibung, externe IDs, Feldwerte und Tags |
| `type` | Asset-Typ (Key oder UUID) |
| `status` | exakter Status |
| `tag` | exakter Tag-Name (case-insensitive) |
| `filters` | URL-kodiertes JSON-Array `[{"field":"ram_mb","op":"gte","value":16}]`, max. 50 Einträge |
| `sort` | Feldname, z. B. `name`, `updated_at` oder ein Custom-Field-Key; `-field` = absteigend |
| `order` | `asc` oder `desc` |

Unterstützte Filter-Operatoren: `eq`, `neq`, `contains`/`contains_value`,
`not_contains`, `is_empty`, `is_not_empty`, `gt`/`after`, `gte`, `lt`/`before`,
`lte`, `between`/`range` (Wert `[von, bis]`) und `has`/`ref_eq`/`in` für
JSON-Array-Felder. Kernfelder sind `id`, `name`, `description`, `status`,
`created_at`, `updated_at`, `last_inventory_at`, `asset_type` und `tags`; alle
anderen Felder müssen Custom-Field-Keys sein.

## Assets

Ein Asset besteht aus festen Kernfeldern (`name`, `asset_type`, `description`,
`status`, `tags`, `external_identifiers`) und einem `fields`-Objekt mit den
Custom-Field-Werten des jeweiligen Asset-Typs.

- `POST /api/v1/assets` legt an (`201`); `name` und `asset_type` sind Pflicht.
- `PATCH /api/v1/assets/{id}` ändert nur die übergebenen Felder. Ein Feldwert
  `null` löscht den Wert.
- `POST /api/v1/assets/upsert` identifiziert über `source` + `external_id`:
  unbekannt → anlegen (`201`), vorhanden → partiell aktualisieren (`200`,
  `updated` oder `unchanged`).
- `POST /api/v1/assets/bulk-upsert` verarbeitet bis zu 1000 Assets; jedes Asset
  läuft in einer eigenen Transaktion. Die Antwort ist immer `200`, Fehler stehen
  pro Eintrag in `results[].error`.
- `GET /api/v1/assets/{id}` akzeptiert UUID oder exakten Asset-Namen.
- `DELETE /api/v1/assets/{id}` liefert `409`, wenn noch Referenzen zeigen; mit
  `?detach_refs=true` werden diese gelöst.

Unbekannte Top-Level-Properties und Custom-Field-Keys, die dem Asset-Typ nicht
zugewiesen sind, werden mit `422` abgelehnt. Das ist besonders bei
Automatisierungs-Playbooks die häufigste Fehlerursache.

Weitere Asset-Endpunkte: `/history` (paginiert), `/references`, `/backlinks`,
`/merge`, `/identifiers` (GET/POST/DELETE) und `/attachments` (GET/POST).

## Import und Export

| Endpunkt | Beschreibung |
|---|---|
| `GET /api/v1/export/assets.csv` | CSV-Export; Alias: `GET /api/v1/export/csv` |
| `GET /api/v1/export/assets.json` | JSON-Export; Alias: `GET /api/v1/export/json` |
| `GET /api/v1/export/template?asset_type_ids=...` | Template-Dokument als Download (GET-Alias zu `POST /api/v1/templates/export`) |
| `POST /api/v1/templates/export` | Template-Dokument per Body/Query exportieren |
| `POST /api/v1/import/csv/preview` | CSV-Vorschau (Multipart, erste 10 Zeilen) |
| `POST /api/v1/import/csv` | CSV-Import (Multipart `file` + JSON-`options`) |
| `POST /api/v1/import/json` | JSON-Import (Array oder `{"assets":[...]}`) |

Exporte akzeptieren dieselben Filter wie die Asset-Liste. `columns=feld1,feld2`
ergänzt beim CSV-Export zusätzliche Custom-Field-Spalten; beim JSON-Export hat
der Parameter keine Wirkung, weil Assets dort immer alle Felder enthalten.
CSV hat feste Spalten (`id`, `name`, `asset_type`, `status`, `description`,
`tags`, `created_at`, `updated_at`, `last_inventory_at`) und hängt die gewählten
Custom Fields an.

CSV-Mapping-Ziele: `name`, `description`, `status`, `tags` oder
`field:<customFieldKey>`. Ein Mapping auf `name` ist Pflicht; alle required
Felder des Asset-Typs müssen gemappt sein. `dry_run` prüft nur.

## Wichtige Endpunkte

| Methode | Pfad | Zweck |
|---|---|---|
| GET | `/health` | Health-Check (öffentlich) |
| GET | `/api/v1/meta` | App-Name, Version, Setup-Status (öffentlich) |
| GET/POST | `/api/v1/setup` | Setup-Status / Setup durchführen (öffentlich) |
| POST | `/api/v1/auth/login` | Login (öffentlich) |
| GET | `/api/v1/auth/me` | aktueller Benutzer |
| POST | `/api/v1/auth/logout` | Logout |
| POST | `/api/v1/auth/password` | Passwort ändern |
| GET/POST | `/api/v1/users` | Benutzer (admin) |
| GET/PATCH/DELETE | `/api/v1/users/{id}` | Benutzer (admin) |
| GET/POST | `/api/v1/tokens` | API-Tokens |
| PATCH/DELETE | `/api/v1/tokens/{id}` | Token ändern/löschen |
| GET/PATCH | `/api/v1/settings` | Einstellungen (admin) |
| GET/POST | `/api/v1/asset-types` | Asset-Typen |
| GET/PATCH/DELETE | `/api/v1/asset-types/{id}` | Asset-Typ |
| PUT | `/api/v1/asset-types/{id}/fields` | Feldzuordnung ersetzen |

`GET /api/v1/asset-types/{id}` liefert zu jedem zugeordneten Feld die Render-Metadaten
mit: `columns` (Spaltendefinitionen für `table`-Felder) und `validation`
(Options, Min/Max usw.). Clients können damit dynamische Formulare und
Tabellen ohne zusätzlichen Abruf der globalen Felddefinitionen darstellen.
| GET/POST | `/api/v1/custom-fields` | Custom Fields |
| GET/PATCH/DELETE | `/api/v1/custom-fields/{id}` | Custom Field (ID oder Key) |
| GET/POST | `/api/v1/assets` | Asset-Liste / anlegen |
| POST | `/api/v1/assets/upsert` | Upsert über externe ID |
| POST | `/api/v1/assets/bulk-upsert` | Bulk-Upsert |
| GET/PATCH/DELETE | `/api/v1/assets/{id}` | Asset lesen/ändern/löschen |
| GET/POST | `/api/v1/tags` | Tags |
| GET/POST | `/api/v1/saved-views` | gespeicherte Ansichten |
| GET | `/api/v1/templates` | Vorlagen |
| POST | `/api/v1/templates/validate` | Vorlage prüfen (admin) |
| POST | `/api/v1/templates/import` | Vorlage importieren (admin) |
| GET/POST | `/api/v1/backups` | Backups (admin) |
| GET | `/api/v1/stats` | Dashboard-Statistiken |
| GET | `/api/v1/export/template` | Template-Export als Download |
| GET | `/api/openapi.yaml` | diese Spezifikation (öffentlich) |

## Beispiele

- [curl-Beispiele](../examples/curl/examples.md): Login + CSRF, Token anlegen,
  Upsert, partielles Update, Liste mit Filtern, Export.
- [Ansible-Integration](../examples/ansible/README.md): Inventardaten per
  `POST /api/v1/assets/upsert` synchronisieren.
