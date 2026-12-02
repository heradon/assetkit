# AssetKit – curl-Beispiele

Alle Beispiele verwenden eine lokale Instanz. Ersetze `BASE` und die
Zugangsdaten durch die eigenen Werte. Für die JSON-Auswertung wird `jq`
verwendet; die Aufrufe funktionieren auch ohne `jq`, dann entfällt die
Variablen-Extraktion.

```bash
BASE=http://127.0.0.1:8080
```

## 1. Login, Session-Cookie und CSRF-Token

```bash
# Login: speichert assetkit_session und assetkit_csrf in cookies.txt.
curl -sS -c cookies.txt -X POST "$BASE/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-me-please"}'

# CSRF-Token für alle schreibenden Cookie-Requests holen.
CSRF=$(curl -sS -b cookies.txt "$BASE/api/v1/auth/me" | jq -r '.csrf_token')
echo "$CSRF"

# Beispiel für einen schreibenden Request mit Session + CSRF.
curl -sS -b cookies.txt -X POST "$BASE/api/v1/tags" \
  -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' \
  -d '{"name":"demo"}'
```

Ohne `X-CSRF-Token` antwortet AssetKit bei Cookie-Auth mit `403 csrf_failed`.
Der Token steht auch im lesbaren Cookie `assetkit_csrf`.

## 2. API-Token erzeugen und per Bearer verwenden

Der Benutzer braucht mindestens die Rolle `editor`, damit ein Token mit Scope
`write` erlaubt ist. Der Klartext-Token wird nur einmal angezeigt.

```bash
TOKEN=$(curl -sS -b cookies.txt -X POST "$BASE/api/v1/tokens" \
  -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' \
  -d '{"name":"curl-example","scope":"write","expires_at":"2027-01-01T00:00:00Z"}' \
  | jq -r '.token')

echo "$TOKEN"   # ak_...
```

Ab hier genügt der Bearer-Header; CSRF ist nicht mehr nötig:

```bash
curl -sS -H "Authorization: Bearer $TOKEN" "$BASE/api/v1/auth/me"
```

## 3. Asset per Upsert anlegen oder aktualisieren

`source` + `external_id` bilden den stabilen Schlüssel. Ein neues Asset wird mit
`201` angelegt, ein vorhandenes mit `200` aktualisiert (oder bleibt unverändert).
Beim Anlegen sind `name` und `asset_type` Pflicht.

```bash
curl -sS -X POST "$BASE/api/v1/assets/upsert" \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -w '\nHTTP %{http_code}\n' \
  -d '{
    "name": "srv-web-01",
    "asset_type": "physical_server",
    "source": "curl-example",
    "external_id": "srv-web-01",
    "description": "Webserver, Rack 12",
    "status": "in_use",
    "tags": ["production", "rack-12"],
    "fields": {
      "manufacturer": "Dell",
      "model": "PowerEdge R650",
      "serial_number": "ABC1234",
      "cpu": "Intel Xeon Gold 6338",
      "cpu_cores": 32,
      "ram_mb": 131072,
      "os": "Debian GNU/Linux",
      "os_version": "12",
      "ip_address": "10.0.0.11",
      "mac_address": "aa:bb:cc:dd:ee:ff",
      "firmware": "2.15.1",
      "installed_software": [
        {"name": "nginx", "version": "1.26.1", "architecture": "amd64"},
        {"name": "openssh-server", "version": "9.2p1", "architecture": "amd64"}
      ],
      "disks": [
        {"name": "/dev/sda", "size_gb": 960, "kind": "SSD", "serial": "S123"}
      ],
      "network_interfaces": [
        {"name": "eth0", "mac": "aa:bb:cc:dd:ee:ff", "ip": "10.0.0.11", "speed_mbit": 1000}
      ]
    }
  }'
```

Unbekannte Felder oder Custom-Field-Keys, die dem Asset-Typ nicht zugewiesen
sind, führen zu `422 validation_error`.

## 4. Asset partiell aktualisieren

`PATCH` ändert nur die übergebenen Felder. `null` löscht einen Feldwert.
`name`, `asset_type` usw. müssen nicht erneut gesendet werden.

```bash
ASSET_ID=$(curl -sS -H "Authorization: Bearer $TOKEN" \
  "$BASE/api/v1/assets?q=srv-web-01" | jq -r '.items[0].id')

curl -sS -X PATCH "$BASE/api/v1/assets/$ASSET_ID" \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "status": "repair",
    "description": "Netzteil defekt, Ersatz bestellt",
    "fields": {
      "ram_mb": 65536,
      "firmware": null
    }
  }'
```

Mit Session-Cookie statt Bearer zusätzlich `-b cookies.txt` und
`-H "X-CSRF-Token: $CSRF"` verwenden.

## 5. Assets filtern und sortieren

`filters` ist URL-kodiertes JSON. `sort` akzeptiert Kernfelder und
Custom-Field-Keys; ein führendes `-` sortiert absteigend.

```bash
curl -sS -G "$BASE/api/v1/assets" \
  -H "Authorization: Bearer $TOKEN" \
  --data-urlencode 'q=web' \
  --data-urlencode 'type=physical_server' \
  --data-urlencode 'status=in_use' \
  --data-urlencode 'tag=production' \
  --data-urlencode 'filters=[{"field":"ram_mb","op":"gte","value":16384},{"field":"manufacturer","op":"contains","value":"Dell"}]' \
  --data-urlencode 'sort=-updated_at' \
  --data-urlencode 'page=1' \
  --data-urlencode 'per_page=50' \
  | jq '{total, page, per_page, items: [.items[] | {id, name, asset_type, status}]}'
```

Unterstützte Operatoren: `eq`, `neq`, `contains`, `not_contains`, `is_empty`,
`is_not_empty`, `gt`/`after`, `gte`, `lt`/`before`, `lte`, `between`/`range`,
`has`/`ref_eq`/`in`. Maximal 50 Filter pro Request.

## 6. Export

CSV mit festen Spalten plus ausgewählten Custom Fields:

```bash
curl -sS -H "Authorization: Bearer $TOKEN" \
  -o assets.csv \
  "$BASE/api/v1/export/assets.csv?type=physical_server&columns=manufacturer,model,ram_mb"

head -n 3 assets.csv
```

JSON-Export (alle Treffer, ohne Pagination):

```bash
curl -sS -H "Authorization: Bearer $TOKEN" \
  -o assets.json \
  "$BASE/api/v1/export/assets.json?status=in_use"

jq '.count' assets.json
```

Kurz-Aliase: `GET /api/v1/export/csv` und `GET /api/v1/export/json` liefern
dasselbe Ergebnis.

Template-Dokument als Download (GET-Alias zu `POST /api/v1/templates/export`):

```bash
curl -sS -H "Authorization: Bearer $TOKEN" \
  -o assetkit-template.json \
  "$BASE/api/v1/export/template?asset_type_ids=physical_server,switch"
```

## Hinweise

- Login ist pro IP rate-limitiert (`429 rate_limited`, Default 10 Versuche/Minute).
- Passwörter müssen 10–512 Zeichen lang sein.
- Vor dem ersten Benutzer liefern alle geschützten Endpunkte `409 setup_required`;
  die Ersteinrichtung erfolgt über `POST /api/v1/setup`.
- Vollständige Feld- und Statuscodes: [OpenAPI-Spezifikation](../../docs/openapi.yaml).
