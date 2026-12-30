# Beispiele

Relative Pfade in den Beispielen beziehen sich auf den jeweiligen Projektordner ([ADR 0020](../docs/adr/0020-relative-pfade.md)); Ausgaben landen unter `out/` im Projekt (in Git ignoriert). Die Befehle unten funktionieren deshalb aus jedem Ordner, sofern der Pfad zur Datei stimmt. Die Bausteine liegen in den üblichen Ordnern (`workflows/`, `pipelines/`, `triggers/`, `environments/`, `connections/`); der Ordner ist frei, die Art bestimmt die Endung (`*.trigger.yaml` …) und der Dateiname den Namen, über den die Bausteine aufeinander verweisen ([ADR 0032](../docs/adr/0032-einheitliche-dateien-und-namen.md)).

| Ordner | Inhalt |
|---|---|
| [`hello/`](hello/) | Kleines Projekt mit zwei Environments (`dev`, `prod`); Workflows: `hello` (Variablen, Outputs), `parallel` (parallele Zweige, Join, Fehlerpfad), `collector` (`core.dummy` als Sammelpunkt), `program` (`shell.run` startet `hostname`, S60), `powershell` (`shell.powershell` zählt Dateien und antwortet mit JSON, S61); Trigger `morning` (Cron, S37), `hourly` (Intervall, S38), `greet` und `greet-default` (HTTP, S38a: `curl -X POST http://127.0.0.1:7301/greet/Moin`), `answer` mit dem Workflow `answer` (HTTP mit Antwort aus dem Workflow, S38b1: `curl -i http://127.0.0.1:7301/answer/Anna`), `after-hello` mit dem Workflow `goodbye` (nach jedem Lauf von `hello` aus einem Trigger, S74b; Status und Gruß über `trigger.run`, S74c) |
| [`expressions/`](expressions/) | Ausdrücke `{{ … }}` (ADR 0006): Bedingungs-Links abhängig von einem Parameter und einer Projektvariable, Standardwert per Ausdruck (gestriges Datum), Outputs aus den Ergebnissen der Actions; `monthly-report`: benannte Werte mit `core.set` (Zeitraum eines Monatsberichts, S133a); `file-name`: Teile eines Dateinamens mit `matchRegex` und `matchAllRegex` (S157) |
| [`files/`](files/) | Datei-Actions (S09): Bestellungen aus `inbox/` (nur `*.csv`) in einen Archivordner je Tag kopieren, Dateiliste mit Größen auswerten, leeren Eingang über einen Fehler-Link melden; Trigger `orders` (S38) startet mit `runnel serve examples/files` den Workflow `arrived` für jede neue Datei `orders-*.csv` in `inbox/`; `bundle` (S54) packt den Eingang in ein ZIP (`archive.create`) und entpackt daraus nur die CSV-Dateien (`archive.extract`); `handover` schreibt einen Bericht nach `out/drop/` (`file.write`), wartet, bis die Datei fertig geschrieben ist (`file.wait`), und verschiebt sie nach `out/done/` (`file.move`); `daily-archive` ruft die zusammengesetzte Action `project.archive-day` (`actions/archive-day.action.yaml`, ADR 0034) zweimal auf: Bestellungen und Einstellungen landen je in einem Ordner des Tages, die Action gibt Ordner und Anzahl der Dateien zurück; den Ordner des Tages legt sie mit dem internen Hilfsbaustein `project.day-folder` an (`internal: true`, S136) |
| [`http/`](http/) | HTTP-Request (S10): `release` fragt die GitHub-API nach der neuesten Version eines Repositorys (`http.request`, JSON-Antwort als Wert), prüft mit `core.check`, ob sie Dateien hat, und meldet Fehler über Fehler-Links; Trigger `release` (HTTP mit Token `${secret:release-token}`, Secret im Klartext unter `secrets:` in `project.yaml`, S39a2); Connection `github` (S63a) mit Basis-Adresse und Headern, der Workflow `issues` listet über sie die neuesten offenen Issues (`url` relativ zur Connection), `labels` liest alle Labels Seite für Seite (`paginate` mit dem Header `Link`, S63c); die Pipeline `repo-labels` liest sie mit `http.input` als Datensätze und schreibt die mit Beschreibung nach `out/labels.csv` (S108a), ihr Test `tests/repo-labels.test.yaml` läuft ohne die API; `repo-details` ergänzt eine Liste von Repositorys mit `http.lookup` um Sterne, Sprache und Lizenz, eine Anfrage je Datensatz (S108b) |
| [`database/`](database/) | Connections und SQL (S20a): `connections/shop.connection.yaml` ist eine SQLite-Datenbank unter `out/`; der Workflow `orders` legt die Tabelle an, fügt eine Bestellung mit Parametern `@name` ein (`db.execute`) und behält die letzten fünf; der Workflow `check` (S59) liest mit `db.query` die Anzahl der Bestellungen und die letzten drei für `forEach`; die Pipeline `report` (S20b) liest die Bestellungen eines Kunden mit `db.table-input` und schreibt sie als CSV; die Pipeline `totals` (S21) summiert je Kunde und schreibt mit `db.upsert` in die Tabelle `totals`; die Pipeline `enrich` (S23a) hängt mit `db.lookup` die Summen an Bestellungen an; der Workflow `import` legt die Tabelle `customers` an und ruft die Pipeline `import-customers` auf, die `data/customers.csv` mit `db.table-output` einfügt; der Workflow `sync-orders` (S104a) kopiert nur die Bestellungen, die seit dem letzten Lauf neu sind (Pipeline `copy-orders`), und merkt sich die letzte `id` mit `core.get-state` und `core.set-state` |
| [`mail/`](mail/) | Mail senden (S62a): `connections/mail.connection.yaml` ist ein Mail-Server für Tests auf diesem Rechner (Port 1025, ohne Verschlüsselung und Anmeldung, z. B. [Mailpit](https://mailpit.axllent.org)); der Workflow `report` sendet einen Bericht mit Text, HTML und `data/report.csv` als Anhang (`mail.send`) und meldet über einen Fehler-Link, wenn der Server nicht erreichbar ist. `fetch-invoices` (S101b2) listet die Mails mit PDF-Anhang eines IMAP-Postfachs (`mail.list`) und ruft je Mail `process-invoice` auf: Anhänge speichern (`mail.save-attachments`), dann die Mail nach `INBOX/Done` verschieben (`mail.move`); eine Mail mit einem Fehler bleibt im Posteingang und hält die anderen nicht auf. Der Trigger `invoice-mail` (S102a, ausgeschaltet) startet `process-invoice` stattdessen für jede neue Mail, versucht es nach einem Fehler erneut und legt die Mail zuletzt nach `INBOX/Failed` |
| [`monitoring/`](monitoring/) | Rechner überwachen (S97): der Workflow `watch` misst freien Platz, Auslastung und Arbeitsspeicher (`system.disk`, `system.cpu`, `system.memory`), vergleicht sie mit den Grenzen in `project.yaml` und meldet nur, wenn sich die Probleme seit dem letzten Lauf geändert haben (`core.get-state`, `core.set-state`); `watch.trigger.yaml` startet ihn alle 15 Minuten |
| [`transfer/`](transfer/) | Dateitransfer mit SFTP (S57a), FTPS (S57c), SMB (S90), S3 (S87), WebDAV (S91) und einem lokalen Ordner (S155): `connections/partner-sftp.connection.yaml` ist ein SFTP-Server mit Passwort aus der Umgebung (`SFTP_PASSWORD`) und Fingerprint des Hostschlüssels (`SFTP_HOST_KEY`); `fetch` listet die CSV-Dateien in `/outgoing` (`transfer.list`), verschiebt sie auf dem Server in einen Ordner des Tages unter `/outgoing/archive/` (`transfer.move`, S57b) und lädt sie von dort nach `inbox/` (`transfer.download`), `send` lädt `outbox/*.csv` nach `/incoming` (`transfer.upload`); `cleanup` legt `/outgoing/archive` an (`transfer.mkdir`), wartet auf `/outgoing/ready.txt` (`transfer.wait`), leert das Archiv, wenn es etwas enthält (`transfer.exists`, `transfer.delete`), und löscht `ready.txt`; `send-ftps` tut dasselbe über `connections/partner-ftps.connection.yaml`, einen FTPS-Server mit Passwort aus `FTPS_PASSWORD` (S57c). Braucht einen eigenen Server, z. B. OpenSSH unter Windows (Testplan W68) bzw. FileZilla Server (W69). Über `connections/sharepoint.connection.yaml` (`type: m365`, S92) lädt `sharepoint-zips` alle ZIP-Dateien eines Ordners einer SharePoint-Bibliothek herunter, `sharepoint-list` listet alle Ordner und Dateien der Bibliothek mit Unterordnern im Log auf (Größe, Änderungszeit; Ausgaben `FOLDERS`, `FILES`, `ENTRIES`); braucht eine App-Registrierung in Microsoft Entra (Testplan W79). `send-smb` lädt `outbox/*.csv` über `connections/fileserver.connection.yaml` (`type: smb`, S90) nach `exports/` auf einer Windows-Freigabe, angemeldet mit eigenem Benutzer (`SMB_HOST`, `SMB_SHARE`, `SMB_DOMAIN`, `SMB_USER`, `SMB_PASSWORD`; Testplan W80). `send-s3` lädt `outbox/*.csv` über `connections/archive-bucket.connection.yaml` (`type: s3`, S87) in einen Ordner des Tages unter `exports/` in einem Bucket bei AWS (`S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`; Testplan W81). `send-webdav` lädt sie über `connections/cloud-archive.connection.yaml` (`type: webdav`, S91) in einen Ordner des Tages in einem WebDAV-Ordner, z. B. in Nextcloud (`WEBDAV_URL`, `WEBDAV_USER`, `WEBDAV_PASSWORD`; Testplan W82). `handover` braucht keinen Server (S155): Es lädt `outbox/*.csv` hoch, listet, verschiebt, wartet und räumt auf, über die Variable `PARTNER`. Sie ist im Environment `dev` (Standard) `connections/partner-local.connection.yaml` (`type: local`, der Ordner `out/partner`), in `prod` der SFTP-Server |
| [`sub-workflows/`](sub-workflows/) | Sub-Workflows (S11): `nightly` ruft `import-region` je Region mit eigenen Parametern auf (für den Süden über den Parameter `IMPORT`, eingeschränkt mit `allowedTargets`, S25b) und summiert dessen Outputs; zu viele Bestellungen lassen das Kind abbrechen, der Fehler-Link meldet es |
| [`pipelines/`](pipelines/) | Mit einer `README.md` (öffnet im Editor beim Start, E17) und dem Bild `docs/customers.png`. Pipelines: `numbers` (S13) erzeugt Datensätze, kopiert sie auf zwei Zweige, führt sie zusammen und schreibt jeden 250. ins Log; `orders` (S15, S16a) liest eine CSV-Datei im deutschen Format (`;`, `1.234,50`, `19.11.2026`), behält Bestellungen ab einem Mindestbetrag (`core.filter`) und schreibt sie mit Komma, ISO-Daten und Punkt als Dezimaltrennzeichen; `customers` (S16b) bereitet Kunden für einen CRM-Import auf: Typen umwandeln (`core.convert`), filtern, Felder auswählen und umbenennen (`core.select-fields`), Quelle und Batch-Nummer ergänzen (`core.constant`); Kunden mit ungültigen Werten gehen über einen Fehler-Link (S17a) in eine eigene Datei; `segments` (S17b) verteilt Kunden mit `core.switch` nach Umsatz auf zwei Dateien; `parallel` (S17c) filtert in vier parallelen Kopien, verteilt reihum (`distribute`) und läuft im strikten Modus mit größeren Batches; der Workflow `import` (S18) ruft `customers` mit `core.run-pipeline` auf und wertet die Zähler aus; `daily` (S22) gruppiert die Bestellungen nach Tag (`core.group-by`) und sortiert nach Umsatz (`core.sort`); der Workflow `files` (S24a) gibt einer Pipeline eine Dateiliste mit (`rows`, `core.from-result`) und bekommt die großen Dateien zurück (`core.to-result`); der Workflow `each-file` (S24b) startet für jede Datei aus `inbox/` eine Pipeline (`forEach`, `parallel: 2`) und fasst die Summen zusammen; `contacts` (S16c) bereinigt eine Kontaktliste aus `crm/`: E-Mail-Adressen vereinheitlichen und Bruttobeträge berechnen (`core.calculate`), doppelte Kontakte entfernen (`core.dedupe`) und durchnummerieren (`core.sequence`, S16d); `api-orders` (S19) liest Bestellungen aus der JSON-Antwort einer API (`api/orders.json`, `records: data.items`, Felder aus verschachtelten Objekten) und schreibt die bezahlten als NDJSON (`json.output`); `people` (S16f) ersetzt Status-Codes durch Namen (`core.map-values`), teilt Namen in Nach- und Vorname und Schlagworte in je einen Datensatz (`core.split-field`); `inventory` (S55) liest die Dateien eines Ordners als Datensätze (`file.list`) und zählt Dateien und Bytes je Endung; `orders-enrich` (S23b1) ergänzt Bestellungen um Kundennummer und Ort aus `customers.csv` über einen Info-Link (`core.stream-lookup`); `orders-join` (S23c) sortiert Bestellungen und Kunden nach dem Namen und verbindet sie mit `core.merge-join`; `customer-api` mit dem Trigger `customer` (S38c) ist ein kleiner REST-Dienst: `GET /api/customers/{KDNR}` antwortet mit dem Kunden als JSON oder `404` (`http.response`, `runnel serve examples/pipelines`); `customers-city` (S56) gibt die Kunden durch die Pipeline `clean-city` als Mapping (`core.run-pipeline` als Transform): `ort` geht als `city` hinein, kommt bereinigt als `ort` und `hasCity` zurück; `customer-letters` (S25c1) schreibt mit `core.pipeline-executor` je Kunde eine Datei über die Pipeline `customer-letter` (`KDNR` aus dem Datensatz, `copies: 2`): die zurückgegebenen Datensätze gehen an `sent`, die Kunden an `done`, gescheiterte an `failed`; `customer-checks` (S25e1) führt mit `core.workflow-executor` je Kunde den Workflow `customer-check` aus (`KDNR` und `ORT` aus dem Datensatz): seine Outputs gehen an `checked`, ein Datensatz je Lauf an `runs` |
| [`tests/`](tests/) | Tests von Pipelines (ADR 0033): die Pipeline `orders` behält Bestellungen ab einem Mindestbetrag und ergänzt den Bruttobetrag; `tests/large-orders.test.yaml` gibt ihr Testdaten aus einer CSV-Datei und vergleicht, was beim Ziel ankommt, mit einer zweiten (`file`), `read-file` lässt die Quelle eine Testdatei mit ihren eigenen Einstellungen lesen (`path`) und vergleicht nach dem Filter in beliebiger Reihenfolge (`order: any`), `wrong-gross` scheitert absichtlich und zeigt die Unterschiede; `runnel test examples/tests` endet deshalb mit Exit-Code 1 |
| [`broken/`](broken/) | Absichtlich fehlerhafte Workflows und zwei Pipelines (Tippfehler, Zyklus, unbekanntes Feld), um die Meldungen von `runnel validate` zu zeigen |

```bash
runnel validate examples/hello
```

```bash
runnel validate --environment prod examples/hello
```

```bash
runnel test examples/tests
```

```bash
runnel run -v --param ORDERS=25 examples/expressions/workflows/orders.workflow.yaml
runnel run -v --param MONTH=2026-02 examples/expressions/workflows/monthly-report.workflow.yaml
runnel run -v --param FILE=RE-4711_20261230.pdf examples/expressions/workflows/file-name.workflow.yaml
```

```bash
runnel run -v examples/files/workflows/archive.workflow.yaml
```

```bash
runnel run -v examples/files/workflows/bundle.workflow.yaml
```

```bash
runnel run -v examples/files/workflows/handover.workflow.yaml
```

```bash
runnel run -v examples/files/workflows/daily-archive.workflow.yaml
```

```bash
runnel run -v examples/http/workflows/release.workflow.yaml
```

```bash
runnel run -v examples/mail/workflows/report.workflow.yaml
```

```bash
runnel run -v examples/mail/workflows/fetch-invoices.workflow.yaml
```

```bash
runnel run -v examples/monitoring/workflows/watch.workflow.yaml
```

```bash
runnel run -v examples/transfer/workflows/fetch.workflow.yaml
```

```bash
runnel run -v examples/transfer/workflows/cleanup.workflow.yaml
```

`examples/http` hat außerdem einen HTTP-Trigger mit Token aus einem Secret (`secretStore: inline`, S39a2): nach
`runnel serve examples/http` mit Token aufrufen (ohne Token oder mit einem anderen kommt `401`):

```bash
curl -X POST -H "Authorization: Bearer example-token-0123456789abcdefghij" "http://127.0.0.1:7301/release?REPO=cli/cli"
```

```bash
runnel run -v --param CUSTOMER=Ada examples/database/workflows/orders.workflow.yaml
```

```bash
runnel run -v --param CUSTOMER=Ada examples/database/pipelines/report.pipeline.yaml
```

```bash
runnel run -v examples/database/pipelines/totals.pipeline.yaml
```

```bash
runnel run -v examples/database/pipelines/enrich.pipeline.yaml
```

```bash
runnel run -v examples/database/workflows/import.workflow.yaml
```

```bash
runnel run -v examples/database/workflows/sync-orders.workflow.yaml
```

```bash
runnel run -v examples/sub-workflows/workflows/nightly.workflow.yaml
```

```bash
runnel run --param ROWS=10000000 examples/pipelines/pipelines/numbers.pipeline.yaml
```

```bash
runnel run examples/pipelines/pipelines/orders.pipeline.yaml
```

```bash
runnel run -v examples/pipelines/pipelines/orders-enrich.pipeline.yaml
```

```bash
runnel run -v examples/pipelines/pipelines/orders-join.pipeline.yaml
```

```bash
runnel run --param BATCH=42 examples/pipelines/pipelines/customers.pipeline.yaml
```

```bash
runnel run examples/pipelines/pipelines/segments.pipeline.yaml
```

```bash
runnel run --param ROWS=10000000 examples/pipelines/pipelines/parallel.pipeline.yaml
```

```bash
runnel run -v examples/pipelines/workflows/import.workflow.yaml
```

```bash
runnel run examples/pipelines/pipelines/daily.pipeline.yaml
```

```bash
runnel run -v examples/pipelines/workflows/files.workflow.yaml
```

```bash
runnel run -v examples/pipelines/workflows/each-file.workflow.yaml
```

```bash
runnel run -v examples/pipelines/pipelines/customers-city.pipeline.yaml
```

```bash
runnel validate examples/broken
```

Die Beispiele werden in den Tests geprüft (`internal/cli/validate_test.go`), damit sie aktuell bleiben.
