# Backup und Restore

AssetKit sichert den kompletten Anwendungszustand in ein ZIP-Archiv. Backups können automatisch nach Zeitplan, manuell über die CLI oder über die Admin-API erstellt werden. Wiederhergestellt wird ausschließlich über die CLI bei gestopptem Server.

## Format

- **Formatversion:** `1` (`backup.FormatVersion`)
- **Dateiname:** `assetkit-backup-YYYYMMDD-HHMMSS.zip` (UTC-Zeitstempel, z. B. `assetkit-backup-20260101-030000.zip`)
- **Ablage:** `backup.directory`, sonst `<data_dir>/backups`

Inhalt des Archivs:

| Eintrag | Inhalt |
|---|---|
| `assetkit.db` | Konsistenter SQLite-Snapshot, erzeugt mit `VACUUM INTO` |
| `manifest.json` | Metadaten (siehe unten) |
| `assetkit.yaml` | Effektive Konfiguration (`yaml.Marshal` der geladenen Config, Dateimodus `0600`) |
| `attachments/<name>` | Genau die in der Datenbank referenzierten Anhänge (Dateinamen wie auf der Platte: UUID + `.bin`) |

`manifest.json` hat folgende Struktur:

```json
{
  "format_version": 1,
  "app_version": "1.0.0",
  "schema_version": 1,
  "created_at": "2026-01-01T03:00:00Z",
  "attachments": 12,
  "includes": ["database", "attachments", "config", "manifest"]
}
```

`attachments` zählt die im Snapshot referenzierten Anhangsdateien, `schema_version` ist die höchste angewendete Migration. `includes` ist beschreibend und wird beim Restore nicht ausgewertet.

Das Archiv wird mit Deflate komprimiert und mit Modus `0600` angelegt. Es ist **nicht verschlüsselt** und enthält die komplette Datenbank inklusive Passwort-Hashes sowie alle Anhänge.

## Automatische Backups

- Aktiv, solange `backup.enabled: true` und `backup.schedule` gesetzt ist; Standard `0 3 * * *` (täglich 03:00 Uhr **lokale Serverzeit**).
- Der Scheduler prüft alle 30 Sekunden, führt pro Minute höchstens ein Backup aus und bricht nach 10 Minuten ab (`context`-Timeout).
- Unterstützt werden fünf Felder (Minute, Stunde, Tag im Monat, Monat, Wochentag) mit `*`, Listen (`1,15`), Ranges (`1-5`) und Steps (`*/15`). Sind Tag-im-Monat und Wochentag beide eingeschränkt, genügt ein Treffer (Standard-Cron-Verhalten).
- Nach jedem Backup (automatisch, CLI, API) läuft `Prune`: Es bleiben die neuesten `backup.retention_count` Dateien erhalten; gelöscht werden nur `*.zip` im Backup-Verzeichnis. `pre-restore-*.db`-Sicherheitskopien werden nicht gepruned.
- Ein ungültiger Cron-Ausdruck führt beim Start zu einem `error`-Log; der Scheduler läuft dann nicht, manuelle Backups bleiben möglich. Fehler werden geloggt, aber nicht benachrichtigt. Ein fehlgeschlagenes Backup blockiert den Betrieb nicht.

## Manuelle Backups

**CLI** (kein laufender Server nötig):

```bash
assetkit backup create -config /etc/assetkit/assetkit.yaml
# gibt den vollständigen Pfad des erzeugten Archivs aus und wendet die Retention an

assetkit backup list -config /etc/assetkit/assetkit.yaml
# Name, Größe, Schema-Version und Erstellungszeit; neueste zuerst
```

**API** (nur Rolle `admin`):

```bash
# Erstellen
curl -sS -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/v1/backups

# Auflisten (Verzeichnis + Items mit Manifest, sofern das Archiv valide ist)
curl -sS -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/v1/backups

# Herunterladen / Löschen
curl -sS -OJ -H "Authorization: Bearer $TOKEN" \
  http://127.0.0.1:8080/api/v1/backups/assetkit-backup-20260101-030000.zip/download
curl -sS -X DELETE -H "Authorization: Bearer $TOKEN" \
  http://127.0.0.1:8080/api/v1/backups/assetkit-backup-20260101-030000.zip
```

Die API erstellt Backups im laufenden Betrieb; `VACUUM INTO` liefert dabei einen konsistenten Datenbankstand. Anschließend werden genau die im Snapshot referenzierten Anhangsdateien kopiert. Fehlt eine referenzierte Datei, bricht das Backup mit einem Fehler ab, statt ein inkonsistentes Archiv zu erzeugen; nicht mehr referenzierte Waisen werden ignoriert.

## Restore

**Voraussetzungen:** Server gestoppt, Schreibrechte auf Daten-, Anhangs- und Backup-Verzeichnis, ausreichend Platz für eine Sicherheitskopie.

```bash
# 1) Server stoppen (systemd, Docker, Prozessmanager)
systemctl stop assetkit

# 2) Prüfen, dass keine Lock-Datei mehr existiert
ls -la /var/lib/assetkit/.assetkit-running

# 3) Archiv validieren und wiederherstellen.
#    -config darf vor oder nach dem Archivpfad stehen.
assetkit backup restore -config /etc/assetkit/assetkit.yaml \
  /var/lib/assetkit/backups/assetkit-backup-20260101-030000.zip

# 4) Server starten; Migrationen laufen automatisch
systemctl start assetkit
curl -sS http://127.0.0.1:8080/health
```

Ablauf von `backup restore`:

1. **Lock-Prüfung:** Existiert `<data_dir>/.assetkit-running`, bricht der Befehl ab. Die Datei wird beim Serverstart geschrieben und beim Shutdown entfernt; nach einem Absturz kann sie veraltet sein. Erst nach Prüfung, dass kein Prozess läuft, manuell löschen.
2. **Validierung:** ZIP öffnen, Pfade auf Traversal/absolute Pfade prüfen, `manifest.json` und `assetkit.db` verlangen, `format_version == 1` erzwingen. Fehlerhafte Archive werden vor jeder Änderung abgelehnt.
3. **Schema-Vergleich:** Ist das Backup-Schema neuer als die lokale Datenbank, erscheint nur eine Warnung; der Restore läuft weiter.
4. **Entpacken** in ein temporäres Verzeichnis unterhalb des Backup-Verzeichnisses; pro Datei maximal 8 GiB.
5. **Datenbankprüfung:** `PRAGMA integrity_check` muss `ok` liefern, die Tabelle `users` muss existieren.
6. **Sicherheitskopie:** Die aktuelle Datenbank wird (falls vorhanden) als `pre-restore-YYYYMMDD-HHMMSS.db` im Backup-Verzeichnis gesichert.
7. **Austausch:** Die neue DB wird als `<db>.restore` kopiert, `-wal`/`-shm` werden entfernt, die alte DB gelöscht und die neue atomar umbenannt.
8. **Anhänge:** Das Anhangsverzeichnis wird immer gelöscht, neu angelegt und mit genau den im Archiv enthaltenen Dateien befüllt (auch wenn das Archiv keine Anhänge enthält).
9. **Migrationslauf:** Beim nächsten `serve`-Start werden fehlende Migrationen angewendet. Ein Downgrade auf eine ältere Schema-Version findet nicht statt.

Die im Archiv liegende `assetkit.yaml` wird **nicht** angewendet. Konfiguration (Ports, Pfade, Backup-Zeitplan, Cookies) muss separat gepflegt werden; das Archiv dient hier nur der Dokumentation.

## Rollback nach einem Restore

Wenn der wiederhergestellte Stand nicht passt:

```bash
systemctl stop assetkit
# Sicherheitskopie zurückspielen (Pfad aus dem Backup-Verzeichnis)
cp /var/lib/assetkit/backups/pre-restore-20260101-031500.db /var/lib/assetkit/assetkit.db
rm -f /var/lib/assetkit/assetkit.db-wal /var/lib/assetkit/assetkit.db-shm
systemctl start assetkit
```

Alternativ ein älteres valides Archiv erneut einspielen. Die Sicherheitskopien sammeln sich an und müssen bei Bedarf manuell aufgeräumt werden.

## Sicherheit und Grenzen

- **Nur offline:** Es gibt keinen Online-Restore und keinen Restore-Endpunkt in der API. Das ist Absicht, weil Datenbank und Anhänge konsistent ersetzt werden müssen.
- **Ein Prozess:** Restore und laufender Server dürfen nie parallel auf dieselbe Datenbank zugreifen. Die Lock-Datei ist eine Empfehlung, keine harte Sperre (z. B. bei anderem Datenverzeichnis oder NFS).
- **Archiv ist sensibel:** unverschlüsselt, enthält Passwort-Hashes und alle Anhänge. Zugriffsrechte einschränken, verschlüsselt transportieren, offsite kopieren und Aufbewahrung regeln.
- **Anhänge-Waisen:** Nach einem Restore können Dateien im Anhangsverzeichnis liegen, die keine DB-Referenz haben (und umgekehrt, wenn das Archiv keine Anhänge enthielt). Es gibt keinen automatischen Abgleich.
- **Konfiguration:** `server.public_url` ist auch im Backup wirkungslos; die öffentliche URL liegt in der DB und wird mitgesichert. `storage.database` wird beim Restore für den Sicherheitsvergleich der Schema-Version ignoriert (es wird `<data_dir>/assetkit.db` gelesen) – bei abweichendem DB-Pfad ist die Schema-Warnung daher unzuverlässig.
- **Retention:** Nur `*.zip` wird gepruned. Backup-Verzeichnis und `pre-restore-*.db` können wachsen; Monitoring/regelmäßige Prüfung einplanen.
- **Tests:** Wiederherstellungen sollten regelmäßig geübt werden (Archiv in eine Testinstanz einspielen, Health prüfen, Login und Stichproben-Assets verifizieren).
