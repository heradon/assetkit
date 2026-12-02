# Feldtypen

Custom Fields werden global definiert (`custom_fields`) und einem Asset-Typ zugeordnet (`asset_type_fields`). Die Definition beschreibt Key, Label, Typ, Validierung, Default, Einheit, Tabellenspalten und History-Verhalten. Der **Wert** eines Assets liegt als JSON-Text in `asset_values.value`; alle Eingabewege (WebUI, REST-API, CSV-/JSON-Import, Vorlagen) laufen durch dieselbe Normalisierung in `internal/fields`.

Ein Wert wird beim Schreiben kanonisiert (z. B. MAC-Adresse kleingeschrieben, Datum als `YYYY-MM-DD`, Datetime als UTC-RFC3339). Gespeichert wird das Ergebnis von `json.Marshal` des kanonisierten Werts.

## Übersicht

| Typ | JSON-Speicherung | Validierungsschlüssel | Besonderheiten |
|---|---|---|---|
| `text` | String | `min_length`, `max_length`, `regex` | Länge in Unicode-Zeichen; JSON-Zahlen/-Booleans werden in Textform übernommen |
| `textarea` | String | wie `text` | identische Validierung, nur UI-Darstellung unterscheidet sich |
| `integer` | JSON-Zahl (int64) | `min`, `max` | keine Nachkommastellen; numerische Strings akzeptiert |
| `decimal` | JSON-Zahl (float64) | `min`, `max`, `decimals` | muss endlich sein (kein NaN/Inf) |
| `boolean` | `true`/`false` | – | akzeptiert auch `1/0`, `yes/no`, `ja/nein` |
| `date` | String `YYYY-MM-DD` | `min`, `max` (Datumsstrings) | RFC3339-Eingaben werden auf das Datum reduziert |
| `datetime` | String, UTC-RFC3339 | `min`, `max` (Datetime-Strings) | Eingaben ohne Zone gelten als UTC |
| `select` | String | `options` (Pflicht) | Wert muss exakt einer Option entsprechen |
| `multiselect` | Array von Strings | `options`, `max_items` | Duplikate werden entfernt |
| `url` | String | `schemes` | absolute URL mit Schema und Host; Default `http`, `https` |
| `ip` | String | `version` (`ipv4`/`ipv6`) | kanonische Schreibweise via `net.ParseIP` |
| `mac` | String | – | sechs Hex-Gruppen, `:`-getrennt, lowercase; `-` wird akzeptiert |
| `json` | beliebiges JSON | – | keine weitere Prüfung; Rohwert wird gespeichert |
| `asset_ref` | UUID-String | `allowed_asset_types` | referenziertes Asset muss existieren |
| `asset_refs` | Array von UUIDs | `allowed_asset_types`, `max_items` | Duplikate entfernt, jedes Asset geprüft |
| `table` | Array von Objekten | Spaltendefinitionen | jede Zelle wird nach ihrem Spaltentyp validiert |
| `attachment` | Array von Attachment-IDs | `allowed_extensions`, `max_size_mb` | IDs müssen zum Asset und ggf. zum Feld gehören |

## Einzelne Typen

### Text und Textarea
Erwartet einen String; Zahlen und Booleans werden über ihre Textform akzeptiert. `min_length`/`max_length` zählen Runen, `regex` wird bei der Definition kompiliert und beim Wert geprüft. Es gibt keine eingebaute Maximallänge – ohne `max_length` ist die Feldlänge nur durch das Request-Limit begrenzt.

### Integer und Decimal
`integer` akzeptiert Ganzzahlen als JSON-Zahl, `int` oder numerischen String; `3.0` ist nur als Zahl mit exaktem Ganzzahlwert gültig, `3.5` wird abgelehnt. `decimal` akzeptiert Zahlen und numerische Strings, lehnt `NaN`/`Inf` ab. `decimals` begrenzt die Anzahl Nachkommastellen (ermittelt aus der Dezimaldarstellung). `min`/`max` gelten inklusiv; bei der Definition wird `min > max` abgelehnt.

### Boolean
Akzeptiert `true`/`false`, `1`/`0`, `yes`/`no`, `ja`/`nein` (case-insensitiv) und numerische `1`/`0`. Alles andere ist ein Validierungsfehler.

### Date und Datetime
`date` akzeptiert `YYYY-MM-DD` sowie RFC3339 und speichert nur den Datumsteil. `datetime` akzeptiert RFC3339/RFC3339Nano, `YYYY-MM-DDTHH:MM[:SS]`, `YYYY-MM-DD HH:MM:SS` und `YYYY-MM-DD`; zonenlose Eingaben werden als UTC interpretiert und als `YYYY-MM-DDTHH:MM:SSZ` gespeichert. `min`/`max` werden als Datums- bzw. Datetime-Strings definiert und geparst; ungültige Grenzen sind Definitionsfehler.

### Select und Multiselect
`select` speichert einen String, der exakt in `options` enthalten sein muss. `multiselect` speichert ein Array; ein einzelner String wird als einelementige Liste akzeptiert, Duplikate werden entfernt, unbekannte Optionen sind Fehler, `max_items` begrenzt die Anzahl. Beide Typen verlangen mindestens eine nicht-leere Option; doppelte Optionen sind ein Definitionsfehler.

### URL, IP und MAC
`url` verlangt ein absolutes URL mit Schema und Host. Erlaubt sind standardmäßig `http` und `https`; `schemes` überschreibt die Liste (das Schema des Werts wird kleingeschrieben verglichen, Optionen daher klein schreiben). `ip` nutzt `net.ParseIP` (IPv4/IPv6) und speichert die kanonische Form; `version: ipv4` bzw. `ipv6` schränkt ein. `mac` akzeptiert sechs Hex-Gruppen mit `:` oder `-`, normalisiert auf `aa:bb:cc:dd:ee:ff`.

### JSON
Jeder gültige JSON-Wert (Objekt, Array, Skalar) wird unverändert übernommen; `null` löscht den Feldwert. Es gibt keine Schema-Validierung; Filter und Suche arbeiten auf dem JSON-Text. `json` ist nur Ziel von Typwechseln, nicht Ausgangspunkt (siehe unten).

### Asset-Referenzen
`asset_ref` speichert die UUID eines anderen Assets. Beim Schreiben wird geprüft, dass das Asset existiert; `allowed_asset_types` schränkt die erlaubten Typ-Keys ein (Prüfung gegen den Key des referenzierten Assets). `asset_refs` speichert ein Array von UUIDs, entfernt Duplikate, prüft jede Referenz und begrenzt über `max_items`. Löschen eines referenzierten Assets ist nur mit `DELETE /api/v1/assets/{id}?detach_refs=1` möglich; dabei werden Einzelreferenzen auf `null` gesetzt und aus Listen entfernt.

### Tabellen
`table` speichert ein Array von Zeilenobjekten. Jede Zeile darf nur die definierten Spalten-Keys enthalten; unbekannte Spalten sind Fehler. Pflichtspalten (`required: true`) müssen je Zeile einen nicht-leeren Wert haben. Zellen werden nach dem Spaltentyp normalisiert und validiert. Zeilen, deren Zellen alle leer sind, werden verworfen. Ein Tabellenfeld ohne Spalten ist ein Definitionsfehler.

Erlaubte Spaltentypen: `text`, `textarea`, `integer`, `decimal`, `boolean`, `date`, `select`, `asset_ref`. Nicht erlaubt sind u. a. `datetime`, `ip`, `mac`, `json`, `multiselect`, `table` und `attachment`. `select`-Spalten benötigen `options`.

### Anhänge
`attachment` speichert ein Array von Attachment-IDs. Beim Setzen wird geprüft, dass jedes Attachment existiert, zum selben Asset gehört und – wenn es einem Feld zugeordnet ist – zu diesem Feld passt. Dateien werden über `POST /api/v1/assets/{id}/attachments` (multipart, Feld `file`, optional `field=<key>`) hochgeladen; der Upload hängt die neue ID automatisch an den Feldwert. Die Upload-Prüfung nutzt `allowed_extensions` (Liste ohne Punkt) und `max_size_mb` aus der Felddefinition sowie das globale `uploads.max_file_size_mb`.

## Pflichtfelder, Defaults und Historie

- `required` ist eine Eigenschaft der **Zuordnung** zum Asset-Typ, nicht des globalen Felds.
- Pflichtfelder werden beim Anlegen und beim Update geprüft. Ein Pflichtfeld kann nicht auf `null` gesetzt werden; leere Strings, leere Arrays und leere Objekte gelten als „kein Wert“.
- `default_value` wird nur beim **Anlegen** eines Assets angewendet, wenn das Feld nicht übermittelt wurde. Der Default wird bereits bei der Felddefinition normalisiert und validiert und kanonisch gespeichert.
- `history_enabled` (Default `true`) steuert, ob Änderungen an diesem Feld in `history` protokolliert werden. Kernfelder (Name, Beschreibung, Status, Typ, Tags, Identifikatoren) werden unabhängig davon protokolliert.
- Felder mit Werten oder Zuordnungen können nicht ohne `?force=1` gelöscht werden (`409 field_in_use`); `force` entfernt Werte, Zuordnungen und zugehörige Anhänge.

## Typwechsel

Ein Typwechsel über `PATCH /api/v1/custom-fields/{id}` ist nur erlaubt, wenn **alle** vorhandenen Werte verlustfrei konvertierbar sind. Geprüft werden alle Werte des Feldes; bei Fehlern antwortet die API mit `422 validation_error` und bis zu zehn betroffenen Assets, ohne etwas zu ändern.

Unterstützte Konvertierungen (Auszug):

| Von | Nach | Bedingung |
|---|---|---|
| `text`, `textarea`, `url`, `ip`, `mac`, `select` | jeweils andere Textfamilie | String-Wert |
| `integer`, `decimal`, `boolean`, `date`, `datetime` | Textfamilie | Wert als String darstellbar |
| `decimal` | `integer` | Wert ist ganzzahlig |
| `text`, `textarea` | `integer`/`decimal` | String ist parsebar |
| `integer` | `decimal` | immer |
| `text`, `textarea` | `boolean` | nur `"true"`/`"false"` |
| `date`/`datetime`/`text` | `date`/`datetime` | String; `date`→`datetime` ergänzt `T00:00:00Z`, `datetime`→`date` schneidet die ersten 10 Zeichen |
| beliebig | `json` | jeder Wert ist gültiges JSON |

Nicht unterstützt werden insbesondere Konvertierungen von/zu `table`, `attachment`, `asset_ref` und `asset_refs`, von `json` in andere Typen sowie Array-/Objektwerte in skalare Typen. Ein nicht möglicher Wechsel wird mit einer verständlichen Meldung abgelehnt („cannot convert … without data loss“).

Beim Import einer Vorlage mit `overwrite` ist ein Typwechsel grundsätzlich ausgeschlossen; die Meldung verweist auf die manuelle Migration unter **Custom Fields**. Bei gleichem Typ werden alle bestehenden Werte gegen die neue Definition geprüft.
