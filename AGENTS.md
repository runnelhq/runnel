# AGENTS.md – Hinweise für KI-Agenten

Kompakte Projektregeln für KI-Coding-Agenten (Claude Code, Copilot, Codex u. a.) und Menschen. **Diese Datei ist die
einzige verbindliche Quelle der Regeln;** [CONTRIBUTING.md](CONTRIBUTING.md) beschreibt den Ablauf, die
[Roadmap](docs/ROADMAP.md) ist ein Archiv der erledigten Phasen; offene Schritte stehen in den Issues.

## Projekt

**Runnel** – leichtgewichtige Workflow- und Datenintegrations-Plattform für Windows (Alternative zu n8n/Make, Modell
nach Apache Hop): eine `runnel.exe` in Go, Workflows/Pipelines als YAML. Konzept: [docs/KONZEPT.md](docs/KONZEPT.md),
Entscheidungen: [docs/adr/](docs/adr/README.md), offene Schritte: [Issues](https://github.com/runnelhq/runnel/issues) (Milestones), erledigte Phasen: [docs/ROADMAP.md](docs/ROADMAP.md).

## Befehle

| Zweck | Befehl |
|---|---|
| Bauen | `make build` → `bin/runnel` (mit Editor; Node 22 nötig) · `make build-go` (nur Go) |
| Tests (mit Race-Detector) | `make test` |
| Lint (golangci-lint v2.15.0) | `make lint` (prüft Linux- und Windows-Code, `GOOS=windows`) |
| Formatieren | `make fmt` (oder `golangci-lint fmt ./...`) |
| Fuzzing | `make fuzz FUZZTIME=1m` |
| Benchmarks | `make bench` |
| Testabdeckung | `make cover` → `bin/cover.html` (Go, auch über Paketgrenzen; misst nur das Betriebssystem, auf dem es läuft) |
| Editor | `make web` (Build) · `make e2e` (Playwright) · `make lint-web` (Oxlint) · `make test-web` (Unit-Tests mit Vitest) · in `web/`: `npm run dev`, `npm run typecheck`, `npm run lint`, `npm run test` |
| Golden-Dateien neu erzeugen | `go test ./internal/<paket> -update` – nur das betroffene Paket, nie `./... -update`; danach Diff prüfen (Pakete mit Golden-Dateien: `cli`, `model`, `scaffold`, `schema`, `server`, `transforms/csv`); die Basis des Vertragstests in `internal/cli/testdata/contract/` (mit den Beispielen von 1.0 in `contract/v1/`) ändert nur der Release ([docs/dev/RELEASE.md](docs/dev/RELEASE.md)) |
| Ausprobieren | `bin/runnel init demo` (Ordner außerhalb des Repositorys, z. B. unter `%TEMP%`) · `bin/runnel validate examples` · `bin/runnel run -v examples/hello/workflows/hello.workflow.yaml` · `bin/runnel run examples/pipelines/pipelines/numbers.pipeline.yaml` · `bin/runnel run -v examples/files/workflows/daily-archive.workflow.yaml` (zusammengesetzte Action) · `bin/runnel test examples/tests` (zwei Tests scheitern absichtlich, Exit-Code 1; `--update` nur an einer Kopie) · `bin/runnel catalog core.log` · `bin/runnel catalog --expressions` · `bin/runnel schema trigger` · `bin/runnel triggers examples/hello` · `bin/runnel runs examples/hello` · `bin/runnel state list examples/database` (dazu `get`, `set`, `delete`, `export`, `import`) · `bin/runnel plugins examples/hello` · `bin/runnel serve examples/hello` · `bin/runnel health` (bei laufendem Server) · `bin/runnel update --check` (nur ein Build mit Version, z. B. `make build-go VERSION=v1.2.0`) · `RUNNEL_MASTER_KEY=$(openssl rand -base64 32) bin/runnel secret set NAME demo` (Wert über stdin), `bin/runnel secret list demo`, `bin/runnel secret missing demo` (Exit-Code 1, wenn eines fehlt), `bin/runnel secret delete NAME demo`, `bin/runnel secret copy --to-service demo` (nur Windows, als Administrator) |

**Vor jedem Push:** `make lint` und `make test` müssen grün sein. Bei Änderungen am Editor zusätzlich in `web/`
`npm run typecheck`, `npm run lint`, `npm run test` und die betroffenen Playwright-Tests (`npx playwright test e2e/<datei>`); vollständig prüft die CI.
Ist das lokale golangci-lint zu alt für die Go-Version (z. B. in Agent-Umgebungen), mit
`go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...` (für Windows-Code mit `GOOS=windows`).
Temporäre Dateien, Profile und Test-Binaries nicht im Repository ablegen (z. B. `go test -c -o bin/…`).

## Struktur

Die Pakete bilden Schichten; ein Paket importiert nur Pakete seiner oder einer tieferen Schicht (geprüft von
`make lint` mit `depguard`). Schichten, Regeln und wo ein neues Paket hingehört: [docs/dev/ARCHITEKTUR.md](docs/dev/ARCHITEKTUR.md).

| Pfad | Inhalt |
|---|---|
| `cmd/runnel/` | Einstiegspunkt, Signalbehandlung |
| `internal/cli/` | Befehle (`version`, `init`, `validate`, `run`, `runs`, `state`, `catalog`, `schema`, `serve`, `triggers`, `service`, `plugins`, `health`, `secret`, `test`, `update`) |
| `internal/model/` | Dateiformate (Workflow, Pipeline, Project, Environment, Trigger, Connection, Plugin, Action), Laden, Feld- und Graph-Prüfung, Namensräume; Bausteine an der Endung `<name>.<art>.yaml` erkennen, Name aus dem Dateinamen, ein Durchlauf des Projekts mit Grenze (`files.go`: `ScanProject`, `Blocks`; ADR 0032; `ScanPlugin` für die Bausteine im Plugin-Ordner), Verweise über Namen auflösen mit Vorschlägen (`refnames.go`), zusammengesetzte Actions `<name>.action.yaml` lesen und prüfen (`composite.go`; ADR 0034), Testdateien `<name>.test.yaml` lesen und prüfen (`test.go`; ADR 0033) |
| `internal/yamledit/` | Dateien für den Editor zeilengenau ändern, Kommentare bleiben: Canvas von Workflows und Pipelines (`edit.go`: Änderungen anwenden; `edit_check.go`: prüfen; `edit_set.go`: Felder setzen; `edit_items.go`: Schritte und Links einfügen und entfernen; `edit_rename.go`: umbenennen; `edit_lines.go`: Zeilen und Knoten; `edit_pipeline.go`: Pipelines; `edit_action.go`: zusammengesetzte Actions mit Kopf und den Zuordnungen `with` und `outputs`), Listen wie Parameter und Outputs (`edit_entries.go`), Formulare für Connections, Trigger, Environments und `project.yaml` (`edit_file.go`), ein neues Feld für „Insert“ der Reference (`insert.go`), Kopieren und Einfügen von Knoten (`clipboard.go`), erwartete Datensätze einer Testdatei ersetzen (`test_records.go`, für `runnel test --update`), Auswahl eines Workflows in eine zusammengesetzte Action auslagern mit Feldern, Outputs und Links (`extract.go`, `extract_refs.go`, `extract_build.go`, Typen aus dem Katalog in `extract_types.go`; E45); liest die Dateien über `internal/model` |
| `internal/vars/` | `${…}`-Variablen und Ebenen |
| `internal/paths/` | Relative Pfade von Actions und Transforms auflösen: Bezugsordner eines Laufs im Kontext (Projektordner, ADR 0020); Ordner für Code-Dateien (`CodeBase`: der Plugin-Ordner im Inhalt eines Plugin-Bausteins, ADR 0034); Schlüssel des Projektordners für Historie, Secret-Store und Freigaben und gemeinsamer Durchlauf des Projektordners ohne Verstecktes und Links (`project.go`) |
| `internal/expr/` | Ausdrücke `{{ … }}` (expr-lang), Funktionsbibliothek, Dokumentation für den Editor, Teile einer Bedingung mit ihren Werten (`parts.go`; E23d1), Grenzen je Text und Budget je Auswertung mit Abbruch über den Kontext (`limit.go`, `budget.go`), Annahmen über das Innere von expr-lang gebündelt in `exprlang_internals.go` (geprüft von `TestExprLangAssumptions`) |
| `internal/format/` | Zahlen- und Datumsformate (z. B. `#.##0,00`, `dd.MM.yyyy`), Typvorschlag für „Felder ermitteln“ (`propose.go`) |
| `internal/schema/` | JSON Schema aus Konfigurations-Structs (Tags `json`, `doc`, `schema`; ADR 0014) und aus den Dateiformaten in `internal/model` (`ForFile`, Namen aus `yaml`; S58); Felder vom Typ `any` mit bekannter Form über `Types` und Maps mit `,inline` als `additionalProperties` (z. B. `expect` der Testdatei; S117c) |
| `internal/engine/workflow/` | Workflow-Engine (`engine.go`: Prepare/Run, `scheduler.go`: Parallelität, Join, Timeouts) |
| `internal/engine/runid/` | Lauf-IDs (ULID) |
| `internal/server/` | HTTP-API für den Editor (`runnel serve`): Aufbau und Routen (`server.go`), Ordner ohne Projekt mit Startseite und Wechsel ins neue Projekt (`host.go`, R10), Läufe mit Server-Sent Events (`runs.go`), Zustand zwischen Läufen (`state.go`; S104c2), Windows-Dienste des Projekts nur zum Anzeigen (`services.go`, gefunden von `internal/cli/service_list.go`; S161), Health und Metriken (`health.go`), Oberfläche (`ui.go`, `servicepage.go`); Unterpakete: `editing` (Prüfen und Bearbeiten für den Editor: Katalog, Schemas, Prüfung von Dateien, Canvas und Formulare, Kopieren, Auswahl als Baustein speichern (`extract.go`, E45), Felder ermitteln, Vorschau, Tests ausführen (`tests.go`, E46b), Ausdrücke ausprobieren, Connections testen), `files` (Dateien und Ordner des Projekts für den Editor: Baum, Lesen und Schreiben mit ETag, Ordner, Umbenennen und Verschieben mit Verweisen, Variablen, Suche im Projekt; E11, E12, E18a, E28a), `health` (Zustand für Monitoring aus einem `State` des Servers, S43a: `health.go`; Metriken für Prometheus, S43b: `metrics.go`), `plugins` (Plugins des Projekts für den Editor: Freigabe, Typen, Verwendung, Neuladen; S52a), `project` (Projektordner: Pfadprüfung, Lesen und atomares Schreiben über `os.Root`, Sperre für Änderungen, Laden im Environment des Servers, Durchlauf der YAML-Dateien mit Grenzen, `Problem`), `reply` (JSON-Antworten, Fehler mit Status und Code), `secrets` (Secrets des Projekts für den Editor: Verwendung, Zustand je Environment, Setzen und Löschen im lokalen Store; S39); Doku in `docs/dev/API.md` |
| `internal/triggers/` | Trigger: Scheduler im Server (Zeitpunkte, Intervalle, Ordner-Überwachung in `files.go`, HTTP-Trigger mit eigenem Listener in `http.go`, Signaturen (HMAC) in `hmac.go` und Antworten in `respond.go`, Start nach einem beendeten Lauf (`after`, Ketten bis 10) in `after.go`, neue Mails mit neuen Versuchen und Weglegen nach dem Lauf in `mail.go` (ADR 0037; Postfach über `mail.OpenWatch`), `overlap`, Neuladen geänderter Dateien), Prüfung gegen das Projekt in `check.go` |
| `internal/winsvc/` | Windows-Dienst: Installieren, Steuern, Ausführen, Ereignisanzeige (`*_windows.go`; sonst `ErrNotSupported`) |
| `internal/proc/` | Programme starten für `shell.*` (ADR 0023): ohne Shell, Timeout mit Prozessbaum (Job Object/Prozessgruppe), Grenzen der Ausgabe, Kodierung, Prüfung von Batch-Argumenten |
| `internal/script/` | JavaScript für `core.script` (ADR 0028) mit goja: Laufzeit ohne Zugriff auf den Rechner, Werte Go ↔ JS, `console.*` mit Grenzen, `require` nur aus `scripts/` des Projekts, Abbruch über den Kontext, Sitzung für den Transform (`session.go`: Zeitlimit je Aufruf, Rückgabe als Datensätze) |
| `internal/xlsx/` | Excel-Arbeitsmappen (`.xlsx`) lesen für `excel.input` (S67a): Blätter, Zeilen als Strom mit Zelltypen und Datumsformaten, Grenzen für entpackte Teile (Schreiben: `excel.output` mit `excelize`, S67b) |
| `internal/textenc/` | Kodierung von Eingabedateien (UTF-8 mit/ohne BOM, UTF-16, Windows-1252) für `csv.input`, `json.input` und die Suche im Projekt; Zeile einer CSV-Datei ohne Verlust einzelner `\r` schreiben (`csvrow.go`) |
| `internal/logfile/` | Log-Datei mit Rotation nach Größe und mehreren alten Dateien (Dienst), Handler für das Server-Log im Format `text` oder `json` (S71) |
| `internal/secretstore/` | Lokaler Secret-Store, Quelle `local` (S39d1, ADR 0022): eine JSON-Datei je Projekt im Ordner des Benutzers, Werte einzeln mit AES-256-GCM (an Projekt und Namen gebunden), Schlüssel aus `RUNNEL_MASTER_KEY` oder unter Windows per DPAPI (`dpapi_windows.go`, Datei `key.dpapi`; S39d2), Sperre für Änderungen aus mehreren Prozessen (`<datei>.lock` über `internal/filelock`; K18), Quelle des Stores (`Source`, kein globaler Zustand: `User` für die Befehle, `Fixed` mit dem Store des Windows-Dienstes in `%ProgramData%`, `Machine`); `Source` öffnet den Store bei jedem Zugriff und erfüllt die Schnittstelle `model.LocalSecrets`, die der Aufrufer ausdrücklich weitergibt (`server.Options.Secrets`, `prepare.Spec.Secrets`, `triggers.Options.Secrets`, Parameter von `triggers.CheckTrigger` und `prepare.ConnectionResolver`) |
| `internal/templates/` | Vorlagen-Katalog für den Editor (E32a1, ADR 0030): `index.json` und Dateien über HTTPS vom Tag `v1` holen (`fetch.go`: nur https oder Loopback, Weiterleitungen nur zum selben Host, Grenzen und Zeitlimit), prüfen (`index.go`: Format, Pfade, Größen, SHA-256, `minVersion`), Zwischenspeicher im Datenordner mit `ETag` und Prüfung einmal am Tag (`cache.go`), `template.yaml` lesen mit Variablen und Hauptdatei (`template.go`), `{name}` ersetzen, Namen und Trigger prüfen (`render.go`; E32a2); Endpunkte `GET /templates` und `GET /templates/{id}` in `internal/server/templates.go`, Anlegen mit `POST /templates/{id}` in `internal/server/templates_create.go` |
| `internal/oauth/` | Tokens nach OAuth 2.0 Client Credentials für Connections (z. B. `smtp` mit Office 365): Abruf, Zwischenspeicher bis kurz vor Ablauf |
| `internal/msgraph/` | Microsoft Graph für die Connection `m365` (S92): Anfragen mit Token (nur an den Host von Graph), Wiederholen bei 429/503/504, Fehler mit Grund, Bibliothek einer Site bzw. OneDrive finden (`drive.go`); Dateien über Graph in `internal/actions/transfer/graph.go` |
| `internal/search/` | Suche im Projekt für den Editor (E28): Text oder regulärer Ausdruck (RE2) mit Groß/klein und ganzem Wort, Filter aus Mustern mit `**` und `!` (`filter.go`), Kodierungen wie im Editor, Grenzen für Dateigröße, Treffer, Dateien und Zeit; Endpunkt `GET /search` in `internal/server/files/search.go` |
| `internal/pagination/` | Seiten einer HTTP-API lesen (`link`, `url`, `cursor`, `page`, `offset`): Liste je Seite, nächste Adresse, Grenzen, gleicher Host (S63c; für `http.request` und `http.input`) |
| `internal/httpx/` | gemeinsame HTTP-Helfer von Server und Trigger-Listener (`IsLoopback`, JSON-Antworten) |
| `internal/tlscert/` | Zertifikate des Trigger-Listeners: selbst erzeugt und wiederverwendet, eigene PEM-Dateien mit Neuladen; Zertifikat eines Servers mit `serverName` und `fingerprint` prüfen (`pin.go`, für `ftps` und `imap`) |
| `internal/check/` | Statische Prüfungen ohne Lauf für `validate`, Editor und Trigger, vor dem Lauf auch von `internal/runs/prepare` genutzt: Workflows und Pipelines über ihre Felder hinaus (`validate.go`: Typen, Secrets, SQL, Programme, Skripte, abgekündigte Felder), Aufrufe anderer Workflows und Pipelines mit festem Pfad und ihre Parameter (`calls.go`, Pfade in `paths.go`), Connections und ihre Verwendung in Schritten (`connections.go`), `settings.onError` (`onerror.go`), Typen der freigegebenen Plugins (`plugins.go`), Pipelines von Mappings finden und prüfen (`mappings.go`: Selbstaufruf, Tiefe, `core.from-result`, Parameter, Schema am Ausgang; ADR 0021), Workflows des Workflow-Executors (`executors.go`: Kette der Aufrufe über Workflows und Pipelines, Parameter, Schema der Outputs), ob eine Datei den Zustand nutzt, auch über Aufrufe (`usesstate.go`); importiert weder `internal/runs` noch `internal/stepdata` |
| `internal/runs/` | Läufe im Speicher für den Server und `runnel run` (`manager.go`: Manager, Historie, Beenden; `start.go`: Starten mit Grenzen; `events.go`: Ereignisse und Aufräumen; `query.go`: Abfragen, Warten, Abbrechen), Historie schreiben (`record.go`), Queue der Fehler-Workflows (`onerror.go`), Zähler der beendeten Läufe für `/metrics` (`metrics.go`), Zugriff auf die Schrittdaten des letzten Laufs aus dem Editor (`steps.go`; Daten in `internal/stepdata`); Unterpaket `prepare`: Läufe vorbereiten (gemeinsam für `runnel run` und Server; Prüfungen aus `internal/check`), Parameter prüfen, Aufrufe anderer Workflows und Pipelines, Connections, Secrets und Plugins eines Laufs, Vorschau, Texte der Lauf-Ereignisse (`describe.go`), Zwischenspeicher geprüfter Dateien, Pipelines von Mappings zum Lauf vorbereiten (`mappings.go`), Workflows des Workflow-Executors (`executors.go`); kennt den Manager nicht |
| `internal/stepdata/` | Daten je Schritt des letzten Laufs aus dem Editor (`Recorder`, `steps.go`; E23a): Eingabe und Ausgabe je Ausführung und Eintrag von forEach, maskiert, Grenzen in `steplimit.go`; Ergebnis der Links (`links.go`; E23d1) und Kontext von Ausdrücken zum Ausprobieren (`exprcontext.go`; E25a), Daten der inneren Schritte zusammengesetzter Actions je Aufruf (`calls.go`; E44b4a) |
| `internal/jsonrpc/` | JSON-RPC 2.0 über zwei Ströme, eine Nachricht je Zeile (Plugins, später MCP): Anfragen mit Zuordnung der Antworten, Notifications, `$/cancelRequest`, Grenze 16 MiB |
| `internal/testrun/` | Tests von Pipelines ausführen (ADR 0033): Pipeline vor dem Start umbauen (`rewrite.go`: Quellen mit Testdaten, Ziele verwerfen oder fangen, `external` ohne Freigabe ablehnen; über `prepare.PipelineSpec.Rewrite`), Testdaten aus CSV, JSON oder der Testdatei mit Grenzen (`data.go`), Werte in die Typen des Schemas (`convert.go`), Vergleich mit Reihenfolge, Toleranz und `ignore` (`compare.go`), Prüfung ohne Lauf für `validate` (`check.go`: Ziel, IDs, Dateien), Erhaltenes als neue Erwartung schreiben für `--update` (`update.go`: CSV, JSON oder `records` der Testdatei, nur im Projektordner; `Changes` liefert die Änderung ohne Schreiben für den Editor), Zeilen erwartet/erhalten je Transform für den Editor (`Records` in `compare.go`); Workflows (`workflow.go`: Schritte durch Mocks ersetzen über `prepare.Spec.Rewrite`, Reichweite von Aufrufen und Bausteinen; `runcompare.go`: Status, Outputs, `ran` und `skipped`; `--update` schreibt Outputs der Testdatei); ohne Historie, Trigger und Fehler-Workflow; Befehl `runnel test` in `internal/cli/testcmd.go` |
| `internal/plugin/` | Plugins ausführen (ADR 0019): Prozess mit Prozessbaum, Handshake, `describe`, `action.execute`, Transforms als Strom mit Krediten (`stream.go`), zusammengesetzte Actions aus dem Plugin-Ordner (`blocks.go`: `Actions`, `Blocks`; ADR 0034), stderr als Log, Maskierung; Test-Plugin in `plugintest/`; Transkripte des Protokolls von 1.0 in `testdata/protocol/`, dieselben wie in den SDKs (`transcript_test.go`) |
| `internal/plugintrust/` | Freigabe von Plugins je Projekt und Rechner (ADR 0019): Hash über den Plugin-Ordner, Dateien der Freigaben für Benutzer und Dienst |
| `internal/history/` | Run-Historie (ADR 0026): SQLite-Datei je Projekt im Datenordner, Migrationen, Läufe, Status je Knoten, Log, Lebenszeichen und abgebrochene Läufe; Format einer Datei und Sicherung für ein Update, auch für den Zustand (`backup.go`); geschrieben vom Manager in `internal/runs/record.go` |
| `internal/state/` | Zustand zwischen Läufen (ADR 0036): Werte eines Laufs vormerken, je Aufruf getrennt (`state.go`: `State`, `Call`, `Done`), am Ende des erfolgreichen äußeren Laufs gemeinsam speichern (`Finish`, aufgerufen von den Engines) mit Vergleich gelesener Schlüssel; SQLite-Datei `state.db` neben der Run-Historie (`store.go`), Werte ohne Verlust als Text (`value.go`), Ändern von Hand mit Export und Import (`manage.go`); genutzt von `core.get-state`, `core.set-state` und `runnel state` |
| `internal/webui/` | eingebetteter Editor-Build (`go:embed`; `dist/` nicht im Repository) |
| `internal/scaffold/` | Neues Projekt anlegen (`runnel init`, R9; der Editor über `POST /api/v1/project`, R10): Dateien und Ordner, Name aus dem Ordner, nicht leere Ordner ablehnen, vorhandene Dateien nie überschreiben |
| `internal/update/` | Andere Versionen von Runnel finden, prüfen und installieren für `runnel update` (ADR 0038): Liste der Releases von der GitHub-API und neueste Version derselben Major-Version (`update.go`, S169a), Archive laden oder von einer Datei lesen, mit `SHA256SUMS` prüfen und das Programm auspacken (`archive.go`), Programm neben dem alten ablegen, tauschen und zurücktauschen (`program.go`; S169b), Formate einer anderen Version und ihre Prüfung eines Projekts (`project.go`; S169c, Ablauf mit Windows-Diensten in `internal/cli/update_services.go`, Sicherung von Historie und Zustand in `update_data.go`; S169d); Archive für Tests in `updatetest/`; nur der Befehl nutzt es, nie Server, Dienst oder Trigger |
| `internal/version/` | Versionsinformationen (`runnel version`, `/api/v1/version`), Versionen nach SemVer lesen und vergleichen (`number.go`) |
| `internal/action/` | Schnittstelle Engine ↔ Actions, Registry, Descriptors |
| `internal/fileops/` | Gemeinsamer Kern der Datei-Actions (Q-FileFS, #511): Schnittstelle `FS` mit Fähigkeiten (`Caps`, z. B. `FoldCase`) und optional `DirMaker` für Ordner als Präfixe (S3), `Tree` mit Suchen über Muster, Durchlaufen, Auflisten, Löschen mit Inhalt, Ordner anlegen und Verschieben mit Prüfung der Ziele vorab; POSIX-Pfade oder die des Betriebssystems (`OSPaths`, `paths.go`); genutzt von `transfer.*` und `file.*` (lokales Dateisystem, Suche mit Links und Schreiben über eine temporäre Datei `file.Dest` in `internal/actions/file/local.go`) |
| `internal/atomicfile/` | Dateien von Actions und Transforms im Ganzen schreiben: temporäre Datei daneben, `Commit` ersetzt das Ziel mit dessen Rechten und versucht es unter Windows bei belegter Datei erneut, `Discard` verwirft |
| `internal/lru/` | Zwischenspeicher mit fester Größe für die zuletzt benutzten Ergebnisse (`db.lookup`, `http.lookup`) |
| `internal/sysinfo/` | Werte des Rechners für `system.*` (S97): freier Platz, lokale Laufwerke, Auslastung, Arbeitsspeicher, System und Konto; Windows-API bzw. `/proc` (`proc.go`, auf jedem System getestet), sonst `ErrNotAvailable`; der freie Platz auch für den Zustand des Servers |
| `internal/filelock/` | Kleine Dateien, die mehrere Prozesse ändern (Secret-Store, Freigaben der Plugins): exklusive Sperre neben der Datei (`LockFileEx` bzw. `flock`), Ersetzen im Ganzen, erneuter Versuch bei belegter Datei unter Windows |
| `internal/actions/` | eingebaute Actions: `actions.go` (`Builtin()`), je Namensraum ein Paket, eine Datei je Action |
| `internal/composite/` | Zusammengesetzte Actions (ADR 0034): Descriptor und Schema aus dem Kopf, Prüfung gegen die Registry (verbotene Typen, Secrets nur als `{{ with.<feld> }}` in Feldern für Secrets, Connections mit passenden Typen), Kreise zwischen Bausteinen; Ausführung (`run.go`: Inhalt mit der Workflow-Engine im Lauf der äußeren Action, Werte unter `with`, Secrets nur unmittelbar, Outputs, Log mit Präfix, Tiefe höchstens 10); Registry je Projekt mit den Typen `project.<name>` (`load.go`: `Load`, für Plugins `LoadActions` mit `Origin`, Aufrufer zuerst prüfen, Kreise und Bausteine mit Fehlern; im Projekt sind Pfade außerhalb eine Warnung; `internal: true` nur für Bausteine, Meldung `InternalUse`); was die Bausteine eines Plugins nutzen, aus den Dateien gelesen (`usage.go`: Typen, hervorgehobene, feste Hosts; S129b) |
| `internal/connection/` | Schnittstelle zu den Connection-Typen (ADR 0022): Registry mit Schema je Typ, aufgelöste Connection (`Resolved`) |
| `internal/connections/` | eingebaute Connection-Typen: `connections.go` (`Builtin()`), eine Datei je Typ (z. B. `sqlite.go`) |
| `internal/conntest/` | Connections testen für den Editor (S39c1): Tabelle je Typ aus `sqldb.Types()` (`sqldb.Check`: Ping und Version), `transfer.Builtin().Types()` (`transfer.Check`), `http` (`httpapi.Check`) und `smtp` (`Check` der Action); nichts wird geschrieben oder gesendet |
| `internal/sqldb/` | Datenbanken der Connections: Registry je Datenbank (`engine.go`: Treiber, Verbindungsangaben, Dialekt, Test), öffnen (Pool je Datenbank), Parameter `@name` im SQL erkennen und übergeben, Zeilen lesen mit den Werten des Datenmodells (`rows.go`: `Query`, `QueryPrepared`), Zeilen in einer Transaktion einfügen oder aktualisieren (`target.go`: `Target`), SQL zum Schreiben (`write.go`), MySQL und MariaDB (`mysql.go`), Schlüssel im Typ ihrer Spalte (`keys.go`); genutzt von allen `db.*`-Bausteinen |
| `internal/httpapi/` | Anfragen an HTTP-APIs (Q-HTTPKern, #943): Connection `http` oder `m365` mit Basisadresse, Headern und Anmeldung (`connection.go`: `Connect`, `API`), Anfragen mit Zeitlimit, Grenze der Antwort und Wiederholen nach `Retry-After` (`call.go`: `Call`, `Answer`), Body und Antwort als Werte (`body.go`), Test einer Connection (`check.go`); Anfragen über die Zeit verteilen und gemeinsam pausieren (`pace.go`: `Pace`); genutzt von `http.request`, `http.input` und `http.lookup` |
| `internal/jsonrecord/` | Objekte aus JSON als Datensätze (S108a): Lesen als Strom mit Reihenfolge der Schlüssel und genauen Zahlen (`values.go`), `fields` mit Pfad und Typ (`fields.go`), Vorschläge für „Felder ermitteln“ (`detect.go`); genutzt von `json.input`, `http.input` und `http.lookup` |
| `internal/engine/pipeline/` | Pipeline-Engine: Goroutine je Transform, gepufferte Kanäle, Batches, Zähler (`engine.go`: Typen und Prepare; `graph.go`: Struktur der Links, einmal je Pipeline; `schema.go`: Schemas der Links; `expand.go`: `${…}` in der Konfiguration; `run.go`: Lauf, Zähler, Stichproben, Ergebnis; `node.go`: ein Transform mit Ein- und Ausgängen) |
| `internal/record/` | Record: geordnete Felder (ADR 0007) |
| `internal/transform/` | Schnittstelle Engine ↔ Transforms, Registry, Descriptors, Mappings mit Strom zum Aufrufer (`mapping.go`; ADR 0021), Workflows des Workflow-Executors (`workflow.go`), Zähler und Log der Eingabe-Transforms (`readcount.go`), Warnung für Felder, die csv.output und excel.output nicht schreiben (`unwritten.go`) |
| `internal/transforms/` | eingebaute Transforms: `transforms.go` (`Builtin()`), Aufbau wie `internal/actions/` |
| `web/` | Editor (React, Vite, TypeScript, Tailwind); Anleitung `docs/dev/EDITOR.md` |
| `examples/` | Beispiele, in Tests mitgeprüft |
| `docs/` | Konzept, Roadmap (dazu `PLUGINS-ROADMAP.md` für offizielle Plugins und SDKs, `ZUSAMMENGESETZTE-BAUSTEINE.md` für das Konzept der zusammengesetzten Bausteine), ADRs, Testplan, Langzeittest als Windows-Dienst (`LANGZEITTEST.md`), Bedrohungsmodell (`BEDROHUNGSMODELL.md`), Entwickleranleitungen (`docs/dev/`) |

## Konventionen

- **Sprache:** Code, Kommentare, CLI-Ausgaben, Fehlermeldungen und alle Texte der Oberfläche **englisch** (ADR 0015); Dokumentation, ADRs, PR-Beschreibungen **deutsch**.
- **Neue Action:** genau nach [docs/dev/ACTIONS.md](docs/dev/ACTIONS.md) (eine Datei je Action, `register.go`, Vertragstest).
- **Neuer Transform:** nach [docs/dev/TRANSFORMS.md](docs/dev/TRANSFORMS.md) (ergänzt ACTIONS.md um `Process`, Records, Backpressure).
- **Typnamen:** `<namensraum>.<name>`; Actions und Transforms haben getrennte Namensräume, **kein** `-transform`-Suffix (ADR 0013).
- **Fehlermeldungen in Dateien** mit Position: `datei:zeile:spalte: error|warning: text`; für Anwender verständlich, ohne Go-Typnamen.
- **Tests:** Golden-Files für Formate und Ausgaben, `t.TempDir()` statt echter Pfade, plattformunabhängig (Linux und Windows in CI).
  Geänderte Golden-Dateien im PR-Text begründen (welche Datei, warum).
- **Fuzzing:** Ein neuer Parser für Dateien oder Netzwerkeingaben bekommt im selben PR ein `Fuzz…`-Ziel, eingetragen in
  `make fuzz` (läuft wöchentlich in der CI).
- **Leistung:** Für Pfade mit Last je Datensatz oder je Anfrage (Engine, Transforms, Server, Trigger) ein Benchmark
  (`Benchmark…`, `-benchmem`) im selben PR; Werte vorher/nachher im PR-Text. Kein CI-Grenzwert, nur Nachweis.
- **Komplexität und Duplikate:** Neuer Code bleibt unter den Grenzen von `make lint` (`gocognit` 30, `dupl` 100; Tests
  ausgenommen). Ausnahmen für einzelne Funktionen gibt es nicht mehr; eine neue nur mit
  Begründung im PR. Im Editor gelten die Grenzen von `npm run lint` (`complexity` 40, `max-lines-per-function` 300,
  `max-lines` 800 ohne Leerzeilen und Kommentare; Tests ausgenommen); Ausnahmen für einzelne Dateien gibt es seit
  #763 nicht mehr, eine neue nur mit Begründung im PR.
- **Windows-first:** Pfade über `path/filepath`, UNC-Pfade, Kodierungen (BOM, UTF-16), CRLF berücksichtigen.
- **Kein Vorgriff:** nur umsetzen, was der aktuelle Schritt (sein Issue) verlangt; Nicht-Unterstütztes klar melden statt still ignorieren.

## Sicherheit

Gilt für alles, was auf Anfragen von außen reagiert (Server, HTTP-Trigger, später Plugins und MCP):

- **Standard nur lokal** (`127.0.0.1`); im Netz nur mit TLS und Authentifizierung – Ausnahmen nur mit ausdrücklichem
  Schalter und Warnung (z. B. `--triggers-insecure`). Anfragen aus Webseiten (`Origin`) und DNS-Rebinding abwehren.
- **Grenzen für jede Eingabe:** Größe (Body, Zeilen, Datensätze im Speicher), Zeit (Timeouts) und gleichzeitige Läufe.
- **Geheimnisse:** Tokens zeitkonstant vergleichen, nie loggen, nie in Dateien des Projekts (nur `${env:…}` bzw. später
  Secret-Store); nicht an Läufe weitergeben, die sie nicht brauchen.
- **Fehlerantworten** ohne interne Details (Pfade, Stacktraces, Go-Typen); die Details stehen im Server-Log.
- **Tests für Ablehnungen** (z. B. `401`, `403`, `413`, Timeout) gehören zum PR.
- Neue Angriffsfläche → Abschnitt „Sicherheit“ in der ADR und Eintrag im [Bedrohungsmodell](docs/BEDROHUNGSMODELL.md). Schwachstellen meldet man nach [SECURITY.md](SECURITY.md).

## Oberfläche (UI)

Gilt für alles Sichtbare: Editor, Website, Installer, Tray, Grafiken, Dokumente – und sinngemäß für CLI-Ausgaben.

- **Corporate Design anwenden** ([ADR 0011](docs/adr/0011-corporate-design.md), [design/README.md](design/README.md)):
  Farben, Schriften, Radien und Abstände nur über die Tokens (`design/tokens/`), **keine Hex-Werte** im Code; Logos aus
  `design/logo/`; Funktionsfarben nur mit fester Bedeutung und nie ohne Symbol; Texte nach Kap. 7 (Sprache und Ton).
- **Erst Mockup, dann Umsetzung:** Vor jeder neuen oder deutlich geänderten Oberfläche ein Mockup unter
  `design/mockups/` anlegen (statisches HTML mit `design/tokens/runnel.css`, hell und dunkel, dazu PNG-Screenshots für
  den PR) und als **eigenen PR** vorlegen. Umgesetzt wird erst, wenn der Maintainer das Mockup freigegeben (gemergt) hat.
- **Umsetzung folgt dem Mockup;** Abweichungen erst im Mockup ändern und erneut freigeben lassen. Der Umsetzungs-PR
  verweist auf das freigegebene Mockup.

## Arbeitsweise

- **Arten von PRs:** Schritt (ein Issue `<Nr.>: …`), Mockup (vor einer Oberfläche), ADR, Roadmap, Fix,
  Qualität (Doku, Regeln, Refactoring ohne neue Funktion). Jeder PR hat genau eine Art.
- **Ein Schritt = ein PR.** Richtwert: **≤ ca. 800 geänderte Zeilen Produktivcode** (Go, TS/TSX); Tests,
  Golden-Dateien, Doku, Beispiele, Mockups, generierte Dateien und Lockfiles zählen nicht mit. Gesamt-Diff über ca.
  2.000 Zeilen nur nach Absprache. Zeichnet sich ein größerer Schritt ab, wird er **vor** der Umsetzung geteilt
  (`S38b1`, `S38b2` …; Kern vor Erweiterungen, Server vor Editor) und die Teilung als Sub-Issues vermerkt.
- **Lauffähig nach jedem PR:** `main` baut, alle Tests sind grün, nichts ist „halb fertig“ freigeschaltet; jeder Schritt
  nennt unter „Prüfen“, wie man das Ergebnis ausprobiert (bei Bedarf mit Beispiel unter `examples/`).
- **Doku im selben PR:** betroffene Stellen in Konzept, ADRs, README, `docs/dev/`;
  für Anwender sichtbare Änderungen ein Eintrag in [CHANGELOG.md](CHANGELOG.md) unter „Unveröffentlicht“ (Neu,
  Behoben, Abgekündigt, Bruch; ADR 0029). Neue Pakete, Befehle oder Make-Ziele → Struktur- und Befehlstabelle in
  dieser Datei; ein neues Paket zusätzlich in seine Schicht in `.golangci.yml` ([ARCHITEKTUR.md](docs/dev/ARCHITEKTUR.md#neues-paket)).
- **Stabilität (ADR 0029):** Ab `v1.0.0` nur additive Änderungen an den Zusagen (Dateiformate, Ausdrücke, CLI mit
  Exit-Codes und `--json`, Plugin-Protokoll, HTTP-Trigger, öffentliche Endpunkte in `docs/dev/API.md`); Umbenennen
  oder Entfernen nur über Abkündigung bis zur nächsten Major-Version. Die PR-Vorlage fragt danach.
  Fehler kommen mit der nächsten Minor-Version; ein Patch-Release über einen Branch `release/1.<n>` nur bei Bedarf
  (Fix auf `main`, dann Cherry-Pick, [docs/dev/RELEASE.md](docs/dev/RELEASE.md#3-patch-release)).
- **ADR nötig** bei: neuem Dateityp oder `kind`, geänderter Ausführungssemantik, neuer Laufzeitabhängigkeit, neuer
  Netzwerk- oder Sicherheitsgrenze, Namens- oder Sprachregeln, Abkehr von einer bestehenden ADR. **Nicht nötig** bei
  neuen Actions/Transforms nach bestehenden Regeln, neuen Optionen und Editor-Funktionen nach freigegebenem Mockup.
  Neue ADR: nächste freie Nummer, in `docs/adr/README.md` eintragen, vorher mit dem Maintainer abstimmen. Präzisierungen
  bei der Umsetzung als Nachtrag nach [docs/adr/README.md](docs/adr/README.md#nachträge).
- **Neue Abhängigkeiten** nur mit Begründung im PR; Lizenz muss MIT-kompatibel sein (ADR 0004); Versionen fest pinnen.
- **Manuelle Tests** ([TESTPLAN](docs/TESTPLAN.md)) nur für das, was sich nicht automatisieren lässt (Windows-Dienst,
  Netzlaufwerk, Excel, zweiter Rechner, Browser-Vielfalt); dann mit Begründung im Bereich des Testplans.
- **Issues sind die einzige Quelle für offene Schritte** (seit 2026-12-09; die [Roadmap](docs/ROADMAP.md) ist ein
  Archiv der Phasen bis 1.0 und wird nicht fortgeschrieben). Jeder offene Schritt und jede Sammlung von Ideen hat ein
  Issue: Titel `<Nr.>: <Schritt>` (nächste freie Nummer der Reihe), Labels `art: …`, `bereich: …`, bei Bedarf
  `mockup nötig`; Milestone `1.0`, `1.1` … oder keiner (nach Bedarf). Im Issue stehen Inhalt, „Prüfen“, „Hängt ab
  von“, Stand und Diskussion; eine Reihenfolge innerhalb eines Milestones, wenn nötig, in dessen Beschreibung. Ein
  neuer Schritt ist nur ein Issue, ohne PR. Der PR eines Schritts schließt sein Issue mit `Closes #…`; wird ein
  Schritt geteilt, bekommen die Teile Sub-Issues; verschobene Teile bleiben als Issue mit „(Teil)“ im Titel offen.
  Fehler meldet man als Issue mit Label `bug`.
- **Commit-Nachrichten und PR-Titel deutsch**, Format `<Art oder Schritt>: <Inhalt>`, z. B. `S38c: …`, `Mockup E7c: …`,
  `ADR 0019: …`, `Fix: …`, `Q-Doku: …`.
- **Nicht tun:** Tests überspringen oder abschwächen, um CI grün zu bekommen; Golden-Dateien ohne Prüfung überschreiben;
  Secrets in Code, Tests oder Logs; Änderungen an Release-/CI-Workflows ohne Auftrag.
