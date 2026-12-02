# AssetKit × Ansible

Dieses Beispiel synchronisiert Linux-Server aus einem Ansible-Inventar per
`POST /api/v1/assets/upsert` nach AssetKit. Es ist als Vorlage gedacht und
verändert ausschließlich AssetKit-Daten – auf den Zielhosts wird nichts
installiert oder konfiguriert.

## Voraussetzungen

- AssetKit 1.x, erreichbar vom Ansible-Controller
- Ansible Core 2.15 oder neuer (Controller)
- Die Vorlage **Standard Infrastructure** wurde importiert
  (`builtin:standard-infrastructure`), sodass der Asset-Typ
  `physical_server` und die unten verwendeten Custom Fields existieren
- Rolle `editor` oder `admin` für den Benutzer, dem der API-Token gehört
- Collection `community.general` für den `json_query`-Filter:

```bash
ansible-galaxy collection install community.general
# json_query benötigt zusätzlich die Python-Bibliothek jmespath:
python3 -m pip install jmespath
# optional, wird von diesem Playbook nicht benötigt:
# ansible-galaxy collection install ansible.posix
```

Prüfen:

```bash
ansible --version
ansible-galaxy collection list | grep community.general
```

## API-Token erzeugen

Der Token wird nur einmal angezeigt. Er gehört zu einem Benutzer mit
Schreibrechten; ein Token mit Scope `write` benötigt mindestens die Rolle
`editor`.

**WebUI:** Anmelden → Benutzer/Profil → API-Tokens → „Neuen Token erstellen“,
Scope `write` wählen.

**Per API** (Session + CSRF):

```bash
BASE=http://127.0.0.1:8080
curl -sS -c cookies.txt -X POST "$BASE/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"…"}'
CSRF=$(curl -sS -b cookies.txt "$BASE/api/v1/auth/me" | jq -r .csrf_token)

curl -sS -b cookies.txt -X POST "$BASE/api/v1/tokens" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d '{"name":"ansible","scope":"write","expires_at":"2027-01-01T00:00:00Z"}'
```

Den Wert aus `token` (`ak_…`) sicher hinterlegen, z. B. in einem
CI-Secret-Store oder Ansible Vault. **Nicht** ins Repository schreiben.

## Aufruf

```bash
export ASSETKIT_TOKEN='ak_…'
ansible-playbook -i inventory.ini assetkit.yml \
  -e assetkit_url=https://assetkit.example.com
```

Bei einem selbstsignierten Zertifikat (nur Testumgebung):

```bash
ansible-playbook -i inventory.ini assetkit.yml \
  -e assetkit_url=https://assetkit.example.com \
  -e assetkit_validate_certs=false
```

Das Playbook bricht mit einer klaren Meldung ab, wenn `ASSETKIT_TOKEN` fehlt.
Der Token wird durch `no_log: true` nicht in der Task-Ausgabe angezeigt.

## Variablen

| Variable | Default | Bedeutung |
|---|---|---|
| `assetkit_url` | `http://127.0.0.1:8080` | Basis-URL der AssetKit-Instanz |
| `assetkit_validate_certs` | `true` | TLS-Zertifikat des Servers prüfen |
| `assetkit_asset_type` | `physical_server` | Asset-Typ für alle Hosts |
| `assetkit_source` | `ansible` | Wert des Feldes `source` (Upsert-Schlüssel) |
| `assetkit_tags` | `[ansible, <os_family>]` | Tags am Asset |

Der Upsert-Schlüssel ist `source=ansible` + `external_id=<inventory_hostname>`.
Der Asset-Name ist ebenfalls `inventory_hostname`. Ein erneuter Lauf
aktualisiert dasselbe Asset; es entstehen keine Duplikate.

## Ablauf

1. `gather_facts: true` sammelt die Standard-Fakten (`ansible_facts`).
2. `package_facts` liest installierte Pakete (auf nicht unterstützten Systemen
   wird der Schritt übersprungen).
3. Die Tabellenzeilen für `installed_software`, `disks` und
   `network_interfaces` werden aus den Fakten gebaut.
4. `uri` sendet den Body an `/api/v1/assets/upsert`. Akzeptiert werden
   HTTP 200 (aktualisiert/unverändert) und 201 (neu angelegt).

## Mapping der Fakten auf Felder

| AssetKit-Feld | Typ | Ansible-Fakt |
|---|---|---|
| `manufacturer` | text | `ansible_facts.system_vendor` |
| `model` | text | `ansible_facts.product_name` |
| `serial_number` | text | `ansible_facts.product_serial` |
| `cpu` | text | `ansible_facts.processor` (ohne reine Kernnummern) |
| `cpu_cores` | integer | `ansible_facts.processor_cores` |
| `ram_mb` | integer | `ansible_facts.memtotal_mb` |
| `os` | text | `ansible_facts.distribution` |
| `os_version` | text | `ansible_facts.distribution_version` |
| `ip_address` | ip | `ansible_facts.default_ipv4.address` |
| `mac_address` | mac | `ansible_facts.default_ipv4.macaddress` |
| `firmware` | text | `ansible_facts.bios_version` |
| `installed_software` | table | `ansible_facts.packages` → `name`, `version`, `architecture` |
| `disks` | table | `ansible_facts.devices` → `name`, `size_gb`, `serial` |
| `network_interfaces` | table | `ansible_facts.interfaces` → `name`, `mac`, `ip`, `speed_mbit` |

Die Tabellenfelder haben die Spalten aus
[`templates/standard-infrastructure.json`](../../templates/standard-infrastructure.json):

- `installed_software`: `name`, `version`, `architecture`
- `disks`: `name`, `size_gb`, `kind`, `serial` (`kind` wird nicht befüllt)
- `network_interfaces`: `name`, `mac`, `ip`, `speed_mbit`

Fehlende optionale Werte werden per `omit` weggelassen. Insbesondere leere
IP-/MAC-Adressen werden nicht gesendet, weil die Feldtypen `ip`/`mac` sonst mit
HTTP 422 abgelehnt würden.

## Idempotenz und Teil-Updates

`/assets/upsert` aktualisiert vorhandene Assets partiell: Nur die im Body
enthaltenen Felder werden geändert, nicht gesendete Felder bleiben erhalten.
Das Playbook sendet bei jedem Lauf den kompletten erfassten Satz; dadurch
werden Änderungen an der Hardware erkannt. `200` bedeutet „aktualisiert oder
unverändert“, `201` „neu angelegt“. Das Playbook meldet nur bei `201` ein
`changed`.

## Typische Fehler

| Status | Ursache / Lösung |
|---|---|
| `401` | `ASSETKIT_TOKEN` fehlt, abgelaufen oder widerrufen |
| `403` | Token-Scope zu klein (write nötig) oder Benutzer deaktiviert |
| `409` | Asset-Typ darf per Upsert nicht geändert werden; Typ prüfen |
| `422` | unbekanntes Feld, Feld nicht dem Asset-Typ zugewiesen, ungültiger Wert oder fehlendes Pflichtfeld |
| `422` mit `unknown asset type` | Vorlage nicht importiert oder `assetkit_asset_type` falsch |

Bei `422` liefert AssetKit `error.details` mit `field` und `message`. Häufigste
Ursache: Die Standard-Vorlage wurde nicht importiert, oder es werden Felder
gesendet, die dem gewählten Asset-Typ nicht zugewiesen sind. Unbekannte
Top-Level-Properties werden ebenfalls mit 422 abgelehnt.

## Sicherheit

- Token nur über die Umgebungsvariable `ASSETKIT_TOKEN` übergeben.
- `no_log: true` auf Assert und Request-Task verhindert die Anzeige des Tokens.
- Für Produktion `assetkit_validate_certs=true` beibehalten und AssetKit über
  HTTPS betreiben.
- Token regelmäßig rotieren (`PATCH /api/v1/tokens/{id}` oder neu anlegen und
  alten löschen).
