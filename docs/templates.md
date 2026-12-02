# Vorlagen

Eine Vorlage ist ein deklaratives JSON-Dokument, das globale Custom Fields und Asset-Typen (inklusive Feldzuordnung) beschreibt. Sie enthält **keine** Assets und keine Feldwerte. Vorlagen werden im Setup-Assistenten, über die UI oder per API importiert; der Import ist transaktional und meldet Konflikte, statt bestehende Definitionen stillschweigend zu überschreiben.

## Dateiformat
Unterstützt wird `format_version: 1`. Fehlt die Angabe, wird sie als `1` interpretiert; jede andere Version wird abgelehnt.

```json
{
  "format_version": 1,
  "name": "Meine Infrastruktur",
  "description": "Server und Netzwerk",
  "author": "Beispiel GmbH",
  "version": "1.0.0",
  "custom_fields": [
    {
      "key": "manufacturer",
      "label": "Hersteller",
      "type": "text",
      "validation": { "max_length": 120 },
      "position": 10
    }
  ],
  "asset_types": [
    {
      "key": "physical_server",
      "name": "Physischer Server",
      "position": 10,
      "fields": [
        { "field": "manufacturer", "required": true, "position": 10 }
      ]
    }
  ]
}
```

### Kopfdaten

| Feld | Pflicht | Bedeutung |
|---|---|---|
| `format_version` | nein (Default 1) | unterstützt wird ausschließlich `1` |
| `name` | ja | Anzeigename; nicht leer |
| `description` | nein | Freitext |
| `author` | nein | Autor/Herausgeber |
| `version` | nein | Version der Vorlage (String, z. B. `1.0.0`) |

### `custom_fields[]`

| Feld | Pflicht | Bedeutung |
|---|---|---|
| `key` | ja | API-Key, Muster `^[a-z][a-z0-9_]{0,62}$`, innerhalb der Vorlage eindeutig |
| `label` | ja | Anzeigename |
| `type` | ja | einer der 17 Feldtypen (siehe [field-types.md](field-types.md)) |
| `description` | nein | Beschreibung |
| `help_text` | nein | Hilfetext im Formular |
| `unit` | nein | Einheit, z. B. `MB` |
| `default_value` | nein | JSON-Wert; wird gegen Typ und Regeln validiert |
| `validation` | nein | Objekt mit typspezifischen Regeln (`options`, `min`, `max_length`, …) |
| `columns` | nur `table` | Spaltendefinitionen `{key,label,type,required,validation}` |
| `history_enabled` | nein (Default `true`) | Historie für dieses Feld |
| `position` | nein | Sortierposition; `0` wird unverändert übernommen |

Die Felddefinition wird mit denselben Regeln geprüft wie bei der manuellen Anlage: gültiger Key, Label, Typ, gültige Validierungswerte, Default-Wert, Tabellenspalten (erlaubte Spaltentypen, Pflicht-Optionen bei `select`). `allowed_asset_types` darf Typen aus derselben Vorlage oder bereits vorhandene Typ-Keys referenzieren.

### `asset_types[]`

| Feld | Pflicht | Bedeutung |
|---|---|---|
| `key` | ja | Muster `^[a-z][a-z0-9_]{0,62}$`, innerhalb der Vorlage eindeutig |
| `name` | ja | Anzeigename |
| `description` | nein | Beschreibung |
| `icon` | nein | Icon-Name für die UI |
| `position` | nein | Sortierposition; `0` → `MAX(position)+10` |
| `fields` | nein | Liste `{field, required, position}`; darf leer sein |

`fields[].field` muss auf ein in derselben Vorlage deklariertes Feld zeigen; unbekannte Referenzen und doppelte Zuweisungen werden abgelehnt. Fehlt `position` einer Zuweisung oder ist sie `0`, wird `(Index+1)*10` verwendet.

## Import und Validierung
```bash
# Nur prüfen (Transaktion wird zurückgerollt)
curl -sS -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data @template-body.json http://127.0.0.1:8080/api/v1/templates/validate

# Importieren (Standard: Vorlage wird zusätzlich gespeichert)
curl -sS -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data @template-body.json http://127.0.0.1:8080/api/v1/templates/import
```

Der Request-Body ist `{"content": <Vorlagenobjekt>, "resolutions": {...}, "save": true}`. `content` kann als Objekt oder als eingebetteter JSON-Rohwert übergeben werden; `save` ist standardmäßig `true` und legt die Vorlage unter `(name, author)` ab bzw. aktualisiert sie. `validate` führt denselben Import in einer Transaktion aus und rollt sie immer zurück; die Antwort enthält `valid`, `template`, `report` und `conflicts`. Die Import-Antwort ist `{"status":"imported","report":{...}}`; der Report listet `created_fields`, `reused_fields`, `overwritten_fields`, `skipped_fields`, `created_asset_types`, `reused_asset_types`, `skipped_asset_types` und `conflicts`.

Bei Konflikten antwortet der Import mit `409 template_conflicts` und dem Report; es wird **nichts** übernommen (Transaktion). Erst `resolutions` setzen und erneut importieren.

## Konflikte und Auflösung

Ein Konflikt entsteht, wenn ein Feld-Key oder Asset-Typ-Key bereits existiert, die Definition aber abweicht. Die Auflösung ist ein Objekt im Request:

```json
{
  "content": { "...": "..." },
  "resolutions": {
    "model": "reuse",
    "installed_software": "skip",
    "type:switch": "overwrite"
  }
}
```

| Schlüssel | Werte | Wirkung bei Feldern |
|---|---|---|
| `<field-key>` | `reuse` | bestehende Definition behalten, Feld für Zuweisungen verwenden |
| `<field-key>` | `skip` | bestehende Definition behalten, Feld **nicht** verwenden; Zuweisungen dazu werden übersprungen |
| `<field-key>` | `overwrite` | Definition aktualisieren, wenn der Typ gleich bleibt und alle vorhandenen Werte die neuen Regeln erfüllen |
| `type:<type-key>` | `reuse` | bestehende Zuordnungen behalten und fehlende additiv ergänzen |
| `type:<type-key>` | `skip` | Asset-Typ unverändert lassen |
| `type:<type-key>` | `overwrite` | Name/Beschreibung/Icon aktualisieren und die Zuordnungen **vollständig** durch die Vorlage ersetzen |

Wichtig:

- `reuse` und `skip` bei Feldern sind nur möglich, wenn der Key bereits existiert; bei einem neuen Feld werden sie ignoriert (das Feld wird angelegt).
- `overwrite` bei Feldern mit **abweichendem Typ** ist nicht erlaubt (Meldung: manuelle Migration unter **Custom Fields** nötig). Bei gleichem Typ werden alle bestehenden Werte gegen die neue Definition geprüft.
- Wird ein Feld `skip`ped, aber von einem Asset-Typ referenziert, entsteht ein Asset-Typ-Konflikt („assigned fields were skipped“); ohne Auflösung bricht der Import ab.
- `overwrite` bei einem Asset-Typ entfernt Zuordnungen, die in der Vorlage nicht vorkommen. Assets und Werte bleiben erhalten; Werte nicht mehr zugeordneter Felder sind danach in der UI nicht mehr sichtbar.
- Ist die Definition identisch (kanonisch verglichen: Typ, Label, Einheit, Validierung, Spalten, History), gilt sie als `reused` und erzeugt keinen Konflikt. Ohne `resolutions`-Eintrag bleibt ein abweichender Key ein Konflikt; der Import schlägt fehl.

## Export
```bash
# Alle Asset-Typen exportieren
curl -sS -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{}' http://127.0.0.1:8080/api/v1/templates/export > export.json

# Nur ausgewählte Typen (IDs oder Keys)
curl -sS -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"asset_type_ids":["physical_server","switch"]}' \
  http://127.0.0.1:8080/api/v1/templates/export > export.json
```

Der Export erzeugt `format_version: 1`, den Namen `AssetKit Export`, Autor `AssetKit` und Version `1.0.0`. Enthalten sind die gewählten Asset-Typen mit ihren Zuordnungen sowie jedes zugeordnete Custom Field genau einmal (dedupliziert nach Key). `history_enabled` wird explizit mit exportiert. Der Export ist ein gültiges Import-Dokument; ein Roundtrip in eine leere Instanz ist der vorgesehene Weg, Definitionen zu übertragen.

## Mitgelieferte Vorlagen
- Ablage: `templates/*.json` im Repository; alle Dateien werden per `go:embed` in das Binary aufgenommen.
- ID: `builtin:<Dateiname ohne .json>`, z. B. `builtin:standard-infrastructure`; Auflistung über `GET /api/v1/templates` (mit `builtin: true`), Detail über `GET /api/v1/templates/builtin:standard-infrastructure`.
- Builtin-Vorlagen können nicht gelöscht werden (`409`), aber beliebig oft importiert werden.
- `standard-infrastructure` enthält 12 Asset-Typen und 31 Custom Fields (Server, VM, Container, Clients, Netzwerk, Storage, Monitor, Drucker, USV, Sonstiges) und ist im Setup-Assistenten vorausgewählt.
- Eigene Vorlagen lassen sich über `POST /api/v1/templates/import` speichern und über `DELETE /api/v1/templates/{id}` löschen (nur gespeicherte, nicht Builtins).

## Grenzen
- Vorlagen löschen keine Custom Fields und keine Asset-Typen; sie legen an, ergänzen oder überschreiben. Entfernen erfolgt manuell über die jeweilige Verwaltungsseite.
- Feld-Keys und Typ-Keys sind unveränderlich; Umbenennen erzeugt einen neuen Key und damit einen neuen Konflikt. Ein Typwechsel ist über Vorlagen nicht möglich (siehe oben).
- Es gibt keine Signaturen, Checksummen oder Versionsauflösung für Vorlagen; `author`/`version` sind Freitext und dienen nur der Organisation.
- Der Import läuft vollständig in einer Transaktion; bei sehr großen Vorlagen kann das die SQLite-Schreibsperre entsprechend lange halten.
