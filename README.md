<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="design/logo/runnel-logo-inverse.svg">
    <img src="design/logo/runnel-logo.svg" alt="Runnel" height="64">
  </picture>
</p>

<p align="center"><strong>Leicht. Lokal. Im Fluss.</strong></p>

# Runnel

Leichtgewichtige Workflow- und Datenintegrations-Plattform für Windows – eine Alternative zu n8n, Make & Co.,
inspiriert vom Modell von Apache Hop: Workflows und Pipelines aus Actions bzw. Transforms, verbunden durch Links.

- **Editor** – visuelles Designen von Workflows und Pipelines im Browser bzw. WebView2-Fenster
- **Runner** – Ausführung per CLI, als Server mit Scheduler oder als Windows-Dienst
- **Eine `runnel.exe`**, keine Runtime, keine externe Datenbank, Definitionen als YAML (Git-freundlich)

Konzept und technische Architektur: [docs/KONZEPT.md](docs/KONZEPT.md) · Umstieg von Apache Hop: [docs/VON-HOP.md](docs/VON-HOP.md) · Roadmap: [docs/ROADMAP.md](docs/ROADMAP.md) · Testplan: [docs/TESTPLAN.md](docs/TESTPLAN.md) · Mitarbeiten: [CONTRIBUTING.md](CONTRIBUTING.md) · Entscheidungen: [docs/adr](docs/adr/README.md) · Corporate Design: [design/](design/README.md) · Sicherheit: [SECURITY.md](SECURITY.md)

## Verwendung

Version 1.2 – was Runnel kann (Überblick im [Changelog](CHANGELOG.md)):

- **Workflows** aus Actions: Dateien und Ordner (`file.*`), ZIP-Archive (`archive.*`), Programme und PowerShell
  (`shell.*`), HTTP-Anfragen (`http.request`), Mails (`mail.*`), SQL (`db.*`), Austausch über SFTP, FTPS, FTP,
  SMB, WebDAV, S3, SharePoint Online und OneDrive (`transfer.*`; zum Entwickeln auch mit einem Ordner statt Server),
  Werte des Rechners wie freier Platz und Auslastung (`system.*`), gemerkte Werte zwischen Läufen (`core.get-state`,
  `core.set-state`), Unter-Workflows und Pipelines als Schritt, eigene Actions aus Bausteinen (`project.*`), JavaScript
  (`core.script`); Bedingungen an Links, parallele Zweige, `forEach`, Retry, Timeouts und ein Fehler-Workflow.
- **Pipelines** aus Transforms: CSV, Excel, JSON, XML und Datenbanktabellen (SQLite, SQL Server, PostgreSQL, MySQL,
  MariaDB) lesen und schreiben, REST-APIs lesen (`http.input`, `http.lookup`); filtern, berechnen, umwandeln, sortieren, gruppieren, Dubletten entfernen, nachschlagen und
  zusammenführen – als Strom, auch für große Dateien; andere Pipelines und Workflows je Datensatz oder Gruppe aufrufen.
- **Tests** für Workflows und Pipelines mit Testdaten und Mocks (`runnel test`).
- **Ausdrücke** `{{ … }}` mit Funktionen für Texte, Zahlen, Datumswerte und Listen (`runnel catalog --expressions`).
- **Editor** im Browser (`runnel serve`), **Trigger** (Zeitplan, Intervall, Ordner, HTTP, nach einem anderen Lauf,
  neue Mails) und der Betrieb als **Windows-Dienst**; Run-Historie, Connections und Secrets je Environment, Plugins.

Die vollständige Liste der Bausteine zeigt `runnel catalog`.

```bash
runnel init demo
runnel validate demo
runnel run demo/workflows/hello.workflow.yaml
```

`runnel init [ordner]` legt ein neues Projekt an (ohne Ordner im aktuellen Verzeichnis; fehlende Ordner werden
erstellt): `project.yaml`, die Ordner `workflows/`, `pipelines/`, `triggers/`, `environments/` und `connections/`, das
Environment `dev` (`environments/dev.environment.yaml`), den Beispiel-Workflow `workflows/hello.workflow.yaml` und eine `.gitignore`. Der Name des Projekts
kommt aus dem Ordnernamen (klein geschrieben, andere Zeichen als Buchstaben, Ziffern, `-`, `_` und `.` werden zu `-`)
oder aus `--name`. Einen nicht leeren Ordner (außer `.git`) lehnt der Befehl mit Exit-Code 2 ab; mit `--force` ergänzt
er nur die fehlenden Dateien und überschreibt nichts. Danach öffnet `runnel serve demo` das Projekt im Editor.

Die Ordner sind nur ein Vorschlag ([ADR 0032](docs/adr/0032-einheitliche-dateien-und-namen.md)): Jeder Baustein ist
eine Datei `<name>.<art>.yaml` an beliebiger Stelle im Projekt (`.workflow.yaml`, `.pipeline.yaml`,
`.environment.yaml`, `.connection.yaml`, `.trigger.yaml`, `.plugin.yaml`); der Name ist der Dateiname ohne Endung
(Kleinbuchstaben, Ziffern und `-`) und je Art eindeutig. Bausteine verweisen über diesen Namen aufeinander, z. B.
`workflow: import` in einem Trigger oder in `core.run-workflow`; Verschieben in einen anderen Ordner ändert nichts.

Es geht auch ohne Terminal-Befehl zum Anlegen: `runnel serve` in einem leeren Ordner startet den Server trotzdem, und
der Editor zeigt „No project here“ mit „Create project“ – das legt dieselben Dateien wie `runnel init` im Ordner des
Servers an und öffnet danach den Beispiel-Workflow.

```bash
runnel run --environment prod examples/hello/workflows/hello.workflow.yaml
```

```
23:28:01.493 INFO  workflow "hello" started (environment prod), run 01M7RFT6ENA57HPBJSHRWN0YV6
23:28:01.493 INFO  [greet] Hello, Production! (production on SRV01, files in \\fileserver\exchange\runnel-hello)
23:28:02.494 INFO  workflow "hello" succeeded in 1s
```

`runnel run <datei>` führt einen Workflow oder eine Pipeline aus (bei Pipelines mit den Zählern je Transform): `--environment` wählt das Environment des Projekts, `--param KEY=VALUE` setzt
Parameter, `-v` (oder `--log-level debug`) zeigt zusätzlich Debug-Meldungen und jeden Action-Start; `--log-level warn`
zeigt nur Warnungen und Fehler, `--log-format json` gibt jede Zeile als JSON-Objekt aus (z. B. für Splunk oder ELK). Exit-Code: `0` erfolgreich, `1` fehlgeschlagen,
`2` nicht gestartet (ungültiger Workflow oder Aufruf), `130` abgebrochen – passend für die Windows-Aufgabenplanung.
Strg+C bricht einen Lauf sauber ab (laufende Actions werden gestoppt); ein zweites Strg+C beendet sofort.
Scheitert der Lauf und nennt `project.yaml` (oder die Datei selbst) unter `settings.onError` einen Fehler-Workflow,
läuft dieser danach im selben Environment ([ADR 0027](docs/adr/0027-fehler-workflow.md)); der Exit-Code bleibt der des
Laufs, `--no-on-error` schaltet ihn ab. Ein Beispiel ist `examples/hello/workflows/on-error.workflow.yaml`; im Editor
heißt die Einstellung „On error“.

Für Skripte und CI: `--params-file <datei>` liest die Parameter aus einem JSON- oder YAML-Objekt (`-` liest von stdin;
Texte, Zahlen und Wahrheitswerte wie geschrieben, Objekte und Listen als JSON-Text; höchstens 1 MiB); `--param` hat
Vorrang. `--json` schreibt nach dem Lauf ein JSON-Objekt auf stdout – dasselbe Format wie `runnel runs --json <id>` und
`GET /api/v1/runs/{id}` (Lauf-ID, Status, Zeiten, Outputs, Zähler je Transform, Fehler je Schritt) – und das Log auf
stderr. Konnte der Lauf nicht starten (Exit-Code `2`), steht dort `"status": "notStarted"` mit `error` und, bei Fehlern
in Dateien, `problems` (Format wie `/validate`). Format und Beispiel: [docs/dev/API.md](docs/dev/API.md#ergebnis-von-runnel-run---json).

```bash
runnel run --json --params-file params.json examples/hello/workflows/hello.workflow.yaml > result.json
```

```bash
runnel validate examples/hello
```

`runnel validate [pfad...]` prüft Workflows, Pipelines und Trigger (`*.workflow.yaml`, `*.pipeline.yaml`,
`*.trigger.yaml`; Ordner werden rekursiv durchsucht) auf
Syntax- und Feldfehler, Links auf unbekannte Actions, Zyklen ohne `loop: true`, unerreichbare Actions, nicht
definierte Variablen sowie – wie vor einem Lauf – unbekannte Action-Typen und ungültige Konfigurationen (`with:`). Das zugehörige Projekt (`project.yaml` im Ordner oder darüber) und seine Environments werden
mitgeprüft; Variablen gegen jedes Environment oder nur gegen eines (`--environment prod`). Mit `--param KEY=VALUE` lassen
sich Startparameter angeben. Meldungen erscheinen als `datei:zeile:spalte: error|warning: text`; bei Fehlern ist der
Exit-Code 1 (mit `--strict` auch bei Warnungen), bei einem falschen Aufruf oder fehlenden Pfad 2. Beispiele liegen unter [`examples/`](examples/).

```bash
runnel test examples/tests
```

`runnel test [pfad]` führt Tests von Pipelines und Workflows aus (`*.test.yaml`, [ADR 0033](docs/adr/0033-tests-workflows-pipelines.md)):
die Pipeline läuft mit Testdaten statt ihrer Quellen, Ziele schreiben nichts, und die Datensätze an den Transforms unter
`expect` werden mit den erwarteten verglichen. Ein Workflow läuft mit Mocks statt der Schritte unter `mocks`; verglichen
werden Status, Outputs und welche Schritte liefen oder übersprungen wurden. Schritte und Transforms, die nach außen
wirken, brauchen Testdaten oder einen Mock, sonst `allowExternal`. Ein Pfad ist eine Testdatei oder ein Ordner (alle Testdateien darunter),
ohne Pfad der aktuelle Ordner. Je Test erscheinen Ergebnis (`PASSED`, `FAILED`, `ERROR`) und Unterschiede mit Transform,
Zeile und Feld (höchstens 20 je Test), bei nicht bestandenen Tests auch das Log des Laufs (mit `-v` bei allen);
`--environment` gilt für alle Tests, `--json` gibt alle Ergebnisse als JSON aus. `--update` schreibt, was ein gescheiterter
Test erhalten hat, als neue Erwartung in die Datei unter `file` bzw. in `records` der Testdatei, bei Workflows als feste
Werte unter `outputs` (Kommentare außerhalb bleiben; Bedingungen, `status`, `ran` und `skipped` ändert es nicht); die
Änderungen vor dem Übernehmen prüfen, z. B. mit `git diff`. Exit-Code 0, wenn alle bestanden haben (mit `--update`: oder
alle ihre Unterschiede geschrieben wurden), 1 bei einem gescheiterten oder fehlerhaften Test, 2, wenn nichts
getestet wurde. `runnel validate` prüft Testdateien mit.

```bash
runnel serve examples/hello
```

`runnel serve [projektordner]` startet den Server für ein Projekt (ohne Projekt im Ordner bietet der Editor an, eines
anzulegen); der Editor ist im Browser unter
`http://127.0.0.1:7300` erreichbar (anderer Port mit `--port`). Er ist nur vom eigenen Rechner aus erreichbar und bietet
die API für den Editor: Projektbaum, Dateien lesen und speichern mit Konfliktschutz, Katalog der Actions und
Transforms, Prüfung von Workflows und Pipelines sowie Läufe starten, abbrechen und live verfolgen – beschrieben in
[docs/dev/API.md](docs/dev/API.md). Mit `--stop-timeout` bekommen laufende Runs beim Beenden Zeit, fertig zu werden.

Das Server-Log von `runnel serve` und des Dienstes (S71): `--log-level debug|info|warn|error` (Standard `info`) und
`--log-format text|json`; je beendetem Lauf eine Zeile mit Lauf-ID, Pfad, Trigger, Status, Dauer und Fehler
(gescheiterte als Warnung, Läufe mit `history: none` ohne Zeile). Beim Dienst zusätzlich `--log-file`,
`--log-max-size` (Standard `10MB`) und `--log-files` (alte Dateien, Standard 5) bei `runnel service install`; geänderte
Einstellungen gelten nach erneutem `service install`.

```bash
runnel runs examples/hello
```

`runnel runs [projektordner] [lauf-id]` listet die Läufe des Projekts aus seiner Run-Historie, neueste zuerst: die von
`runnel serve`, des Dienstes und von `runnel run` (Trigger `cli`). Mit einer Lauf-ID zeigt es den Lauf mit Status je
Action bzw. Transform und Log. Filter: `--status`, `--path`, `--trigger`, `--limit`, nächste Seite mit `--before <lauf-id>`;
`--json` gibt dasselbe aus wie die API. Welche Läufe von `runnel run` bleiben, steht in `project.yaml` unter
`settings.history.cli` (`all`, `errors`, `none`; Standard `all`) und lässt sich mit `runnel run --history` je Aufruf
setzen; bei Triggern mit `history:` unter `with:`. Wie lange Läufe bleiben, steht unter `settings.history.keepDays`
(Standard 30 Tage) und `maxRuns` (Standard 10.000 je Projekt); Ältere entfernen Server und `runnel run` selbst. Die Historie des Dienstes liegt unter `%ProgramData%\runnel\history` (lesen mit `--history-dir`, als
Administrator).

```bash
runnel state list examples/database
```

`runnel state` zeigt und ändert die Werte, die Workflows mit `core.set-state` von einem Lauf zum nächsten merken, z. B.
bis zu welchem Zeitpunkt Bestellungen geladen sind: `get <key>` gibt einen Wert aus, `set <key> <wert>` ändert ihn (Typ
mit `--type`, sonst bleibt der bisherige), `delete <key>` löscht ihn. Diese drei gelten für das Standard-Environment
des Projekts oder das mit `--environment` genannte. `export --output state.json` und `import state.json` übertragen
alle Werte, z. B. auf einen anderen Rechner. Den Stand des Dienstes erreicht man wie bei `runnel runs` mit
`--history-dir "%ProgramData%\runnel\history"` als Administrator. Eine Änderung gilt ab dem nächsten Lauf; ein Lauf, der
den Wert schon gelesen hat und ihn selbst setzt, scheitert, statt die Änderung zu überschreiben.

```bash
runnel triggers examples/hello
```

`runnel triggers [projektordner]` listet die Trigger des Projekts (`*.trigger.yaml` in jedem Ordner) mit Zeitplan, Ziel (z. B. `workflow hello`) und nächstem
Zeitpunkt. Solange `runnel serve` läuft, starten sie ihre Workflows bzw. Pipelines: zu festen Zeiten (Cron-Ausdruck mit
Zeitzone), in einem festen Abstand (`interval`), für neue Dateien in einem Ordner (`file`, z. B.
`runnel serve examples/files`) oder auf Anfrage per HTTP (`http`, eigener Listener auf `127.0.0.1:7301`, z. B.
`curl -X POST http://127.0.0.1:7301/greet/Moin` bei `runnel serve examples/hello`); das Server-Log zeigt jeden Start.
Aus dem Netz erreichbar werden HTTP-Trigger mit HTTPS, z. B. `runnel serve --triggers 0.0.0.0:7301 --triggers-tls auto`
(selbst erzeugtes Zertifikat, Fingerabdruck im Log) oder mit eigenem Zertifikat (`--triggers-cert`, `--triggers-key`).
Mit `response: run` wartet der Aufrufer auf die Antwort des Workflows (Action `http.response` oder die `outputs`), z. B.
`curl http://127.0.0.1:7301/answer/Anna` bei `runnel serve examples/hello`. Pipelines antworten mit Datensätzen
(Transform `http.response`), z. B. `curl http://127.0.0.1:7301/api/customers/4711` bei `runnel serve examples/pipelines`.

```powershell
runnel service install D:\flows
runnel service start
```

`runnel service install [projektordner]` richtet unter Windows einen Dienst ein, der das Projekt wie `runnel serve`
bedient und seine Trigger auch ohne angemeldeten Benutzer ausführt (Konsole „als Administrator“). Standard: Konto
LocalService, verzögerter Autostart, Neustart nach Fehlern, laufende Runs bekommen beim Stoppen 30 s
(`--stop-timeout`). `runnel service status|stop|uninstall` steuern ihn, `--name` unterscheidet mehrere Dienste. Das Log
steht in `%ProgramData%\runnel\logs\<name>.log`, Start, Stopp, Warnungen und Fehler zusätzlich in der Ereignisanzeige.

Der Dienst bietet auf seinem Port (`--port`, Standard 7300) nur Zustand und Metriken für das Monitoring, keinen Editor:
Die Editor-API hat keine Anmeldung, und jeder auf dem Rechner könnte darüber Workflows mit den Rechten des Dienstkontos
ändern und starten. Zum Bearbeiten startet man unter dem eigenen Konto `runnel serve --no-triggers --port 7310 D:\flows`:
Der Editor zeigt die Trigger, startet aber keine, denn das tut der Dienst; Änderungen übernimmt der Dienst ohne
Neustart. Läufe von Hand aus diesem Editor laufen mit den eigenen Rechten und dem eigenen Secret-Store und stehen in der
eigenen Run-Historie. Die Statusleiste zeigt, ob der Dienst des Projekts läuft, mit dem Befehl zum Starten oder Stoppen. Den Editor im Dienst selbst schaltet `runnel service install --editor` ein – nur auf Rechnern,
an denen niemand sonst angemeldet ist.

Läuft dasselbe Projekt auf mehreren Rechnern, sagt `--environment` dem Dienst, welches Environment er ist, z. B.
`runnel service install --environment test D:\flows` auf dem Testrechner und `--environment prod` auf dem
Produktivrechner: Läufe ohne Environment nutzen es, Trigger mit einem anderen `environment:` startet dieser Dienst
nicht. `runnel triggers --environment prod D:\flows` zeigt vorab, welche Trigger dort aktiv sind.

`runnel service install` lässt sich beliebig oft aufrufen, z. B. aus Ansible oder PowerShell DSC: Ist der Dienst schon
installiert, passt es ihn an die Optionen an und meldet, was sich geändert hat (`up to date` bzw. `Changed service …:
options`); ein laufender Dienst startet nur neu, wenn sich Programm, Optionen, Konto oder Passwort geändert haben
(`--no-restart` verhindert das). Das Passwort eines Kontos `DOMAIN\user` wird nur beim ersten Installieren, bei einem
anderen Konto oder mit `--update-password` abgefragt und lässt sich über stdin übergeben. `--json` gibt das Ergebnis
mit `changed` und `changes` aus, `runnel service status --json` den Ist-Zustand mit Konto, Starttyp, Projekt und den
Optionen des Dienstes.

```bash
runnel health
```

`runnel health` fragt den laufenden Server bzw. Dienst auf diesem Rechner nach seinem Zustand (`GET /api/v1/health`):
Scheduler, Trigger-Dateien, fehlgeschlagene Läufe, Run-Historie, freier Platz und Listener der HTTP-Trigger. Exit-Code
0 `ok`, 1 `degraded`, 2 `fail`, 3 nicht erreichbar – wie es Monitoring-Werkzeuge (PRTG, Zabbix, Checkmk) erwarten.
`--addr` (Standard `127.0.0.1:7300`) bzw. `--service-name <name>` (Port aus dem installierten Dienst), `--json` für die
Antwort des Servers.

```bash
runnel catalog core.wait
```

`runnel catalog` listet die verfügbaren Actions und Transforms nach Kategorien und die Connection-Typen,
`runnel catalog <typ>` beschreibt einen Baustein oder Connection-Typ (z. B. `sftp`) mit seinen Feldern (Typ, Pflichtfeld,
erlaubte Werte, Standardwert, Beispiel). `--json` gibt die Descriptors mit JSON Schema aus – dieselben Daten, aus denen
der Editor Palette und Eigenschaftsdialog erzeugt –, dazu `version` und `connectionTypes`. `runnel catalog --expressions`
listet die Namen und Funktionen der Ausdrücke `{{ … }}`, mit `--json` wie der Ausdruckseditor sie erhält.

## Entwicklung

Voraussetzung: [Go](https://go.dev/dl/) (Version laut `go.mod`) und für den Editor [Node.js](https://nodejs.org/)
22 LTS. Für `make lint` zusätzlich [golangci-lint](https://golangci-lint.run/) v2.15.0. Details zum Editor:
[docs/dev/EDITOR.md](docs/dev/EDITOR.md).

| Aufgabe | Mit `make` | Ohne `make` (z. B. Windows/PowerShell) |
|---|---|---|
| Bauen (mit Editor) | `make build` → `bin/runnel` | `cd web; npm ci; npm run build; cd ..; go build -o bin/runnel.exe ./cmd/runnel` |
| Nur Go (ohne Editor-Build) | `make build-go` | `go build -o bin/runnel.exe ./cmd/runnel` |
| Editor-Tests (Playwright) | `make e2e` | – |
| Windows-/Linux-Binaries | `make dist` | `$env:GOOS="windows"; go build -o bin/runnel-windows-amd64.exe ./cmd/runnel` |
| Tests | `make test` (mit Race-Detector) | `go test ./...` |
| Lint (Linux- und Windows-Code) | `make lint` | `golangci-lint run ./...` und `$env:GOOS="windows"; golangci-lint run ./...` |
| Formatieren | `make fmt` | `golangci-lint fmt ./...` |
| Fuzz-Tests (Dateien, Variablen, Ausdrücke, Formate, CSV, HTTP-Anfragen) | `make fuzz` | – |
| Benchmarks | `make bench` | `go test ./... -run '^$' -bench . -benchmem` |
| Bekannte Sicherheitslücken prüfen | `make vulncheck` | `go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...` |
| SBOMs erzeugen | `make sbom` | – |

```bash
bin/runnel version
```

Die CI (`.github/workflows/ci.yml`) führt Lint (Linux- und Windows-Code), `govulncheck`, Tests unter Linux und Windows,
die Editor-Prüfung (Typprüfung, Playwright) sowie Build und Packen
(inkl. SBOMs) für beide Plattformen aus – bei jedem PR, auf `main` und wöchentlich, damit neu bekannt gewordene
Sicherheitslücken auffallen.

## Releases

Fertige Builds gibt es unter [Releases](https://github.com/runnelhq/runnel/releases). Je Version:

| Datei | Inhalt |
|---|---|
| `runnel_<version>_windows_amd64.zip` | `runnel.exe`, `LICENSE`, `README.md`, `THIRD_PARTY_NOTICES.txt` |
| `runnel_<version>_linux_amd64.tar.gz` | `runnel` und dieselben Begleitdateien |
| `runnel_<version>_<os>_amd64.cdx.json` | SBOM (Software-Stückliste) im Format CycloneDX 1.6 |
| `runnel-catalog.json` | Referenz der Bausteine dieser Version: `runnel catalog --json` (Actions, Transforms, Connection-Typen) |
| `runnel-expressions.json` | Referenz der Ausdrücke dieser Version: `runnel catalog --expressions --json` |
| `runnel_<version>.sigstore.json` | signierte Herkunftsbestätigung beider Archive (ab 1.3), siehe [Herkunft prüfen](#herkunft-prüfen) |
| `SHA256SUMS` | Prüfsummen aller Dateien außer der Herkunftsbestätigung |

### Release erstellen

Vorher den Changelog abschließen und die Basis des Vertragstests erneuern, siehe
[docs/dev/RELEASE.md](docs/dev/RELEASE.md).

**Über GitHub (ohne lokales Git):** *Actions → Release → Run workflow*, Branch `main` lassen, Version eintragen
(z. B. `v1.0.0`) und starten. Der Workflow testet, baut, erzeugt das Tag und veröffentlicht das Release; danach lädt er die Archive aus dem Release und prüft Prüfsummen und Herkunft wie unter „Herkunft prüfen“.

**Per Tag:**

```bash
git tag -a v1.0.0 -m "Runnel v1.0.0"
```

```bash
git push origin v1.0.0
```

Versionen mit Bindestrich (z. B. `v1.1.0-rc.1`) werden als Vorabversion veröffentlicht. Ein Patch-Release nach dem
ersten Schritt der nächsten Minor-Version kommt nicht von `main`, sondern per Tag vom Branch `release/1.<n>`, siehe
[Patch-Release](docs/dev/RELEASE.md#3-patch-release). Lokal lassen sich die Archive
mit `make package VERSION=v1.0.0` erzeugen (Ausgabe in `dist/`).

### Herkunft prüfen

Jedes Release-Archiv ist mit einer signierten Herkunftsbestätigung (SLSA Build Provenance) und seiner SBOM verknüpft.
Prüfen mit der [GitHub CLI](https://cli.github.com/):

```bash
gh attestation verify runnel_1.0.0_windows_amd64.zip --repo runnelhq/runnel
```

Ab 1.3 liegt die Herkunftsbestätigung auch als Datei im Release. So lässt sich ein Archiv auf einem Rechner ohne
Internet prüfen. Auf einem Rechner mit Internet dafür einmal die öffentlichen Schlüssel holen:

```powershell
gh attestation trusted-root | Out-File trusted_root.jsonl -Encoding ascii
```

Diese Datei, das Archiv und die Herkunftsbestätigung mitnehmen und dort prüfen:

```bash
gh attestation verify runnel_1.3.0_windows_amd64.zip --repo runnelhq/runnel --bundle runnel_1.3.0.sigstore.json --custom-trusted-root trusted_root.jsonl
```

### Aktualisieren

Ein Update tauscht nur die `runnel.exe`; der Editor steckt in ihr. Projektordner, Logs und Zertifikate bleiben, wo sie
sind.

**Nach einer neuen Version sehen:** `runnel update --check` fragt bei GitHub nach und ändert nichts. Gemeint ist die neueste
stabile Version derselben Major-Version; `--prerelease` bezieht Vorabversionen ein, `--json` gibt das Ergebnis als JSON aus.
Exit-Code 0: aktuell, 4: neuere Version vorhanden, 2: nicht geprüft (z. B. GitHub nicht erreichbar). Eine geplante Aufgabe
kann damit neue Versionen melden. Runnel sucht nie von selbst.

**Mit einem Befehl:** `runnel update` lädt die neueste Version, vergleicht sie mit `SHA256SUMS`, fragt nach und tauscht die
Datei. Mit einem Windows-Dienst oder unter `C:\Program Files` die Konsole „als Administrator“ öffnen.

| Aufruf | Wirkung |
|---|---|
| `runnel update` | neueste stabile Version, mit `--prerelease` auch Vorabversionen |
| `runnel update --version 1.3.0` | genau diese Version, auch eine ältere oder eine andere Major-Version |
| `runnel update --from D:\runnel_1.3.0_windows_amd64.zip` | ein Archiv vom Datenträger; `SHA256SUMS` des Releases liegt daneben |
| `runnel update --rollback` | zurück zum vorigen Programm; es bleibt als `runnel-old.exe` liegen und kennt den Schalter auch selbst |

Startet ein Windows-Dienst diese `runnel.exe`, gehört er zum Update; auch mehrere Dienste sind möglich:

1. Die neue Version prüft die Projekte der Dienste (`validate`). Findet sie Fehler in Dateien, die für die alte fehlerfrei
   sind, endet das Update, bevor etwas geändert ist.
2. Die laufenden Dienste stoppen, die Datei wird getauscht, die Dienste starten wieder. Gestoppte bleiben gestoppt.
3. Jeder Dienst muss mit der neuen Version antworten und darf bei Triggern und Run-Historie keine neuen Probleme melden.
   Sonst kommt die alte Version von selbst zurück.

- Die Herkunft prüft der Befehl noch nicht, nur die Prüfsumme; er nennt den Aufruf dafür (siehe oben).
- Ohne Konsole, z. B. in einer geplanten Aufgabe, bricht er ab.
- `runnel serve` und `runnel run`, die gerade laufen, behalten die alte Version bis zu ihrem Ende.
- Exit-Code 0: aktualisiert oder schon aktuell, 1: gescheitert, 2: nicht begonnen, 3: Archiv abgelehnt, nichts geändert.

- Ändert eine neue Version das Format von Run-Historie oder Zustand, sichert der Befehl diese Dateien der laufenden Dienste
  vor dem Start; reicht der Platz nicht, ändert er nichts. Keine Version 1.x ändert sie bisher.
  - Kommt die alte Version von selbst zurück, bekommt sie ihre Dateien zurück. Läufe der neuen Version fehlen dann in der
    Historie, und ein Lauf kann Daten noch einmal verarbeiten.
  - Nach einem gelungenen Update wird die Sicherung gelöscht. `--rollback` lehnt dann ab, weil die alte Version die Dateien
    nicht mehr lesen kann.

**Von Hand**, z. B. wenn der Befehl ablehnt oder die installierte Version ihn noch nicht kennt (vor 1.3):

**1. Laden und prüfen.** Das ZIP der neuen Version und `SHA256SUMS` aus den
[Releases](https://github.com/runnelhq/runnel/releases) laden. Die Prüfsumme muss mit der Zeile in `SHA256SUMS`
übereinstimmen; die Herkunft prüft `gh attestation verify` (siehe oben).

```powershell
Get-FileHash .\runnel_0.2.0_windows_amd64.zip -Algorithm SHA256
```

**2. Vorher testen.** Das ZIP in einen eigenen Ordner entpacken und das Projekt mit der neuen Version prüfen, während
die alte noch läuft. Neue Meldungen zeigen, was vor dem Wechsel anzupassen ist; die Release-Notizen nennen die
Änderungen.

```powershell
.\runnel_0.2.0_windows_amd64\runnel.exe validate D:\flows
```

**3. Tauschen (Konsole „als Administrator“).** Der Dienst startet immer die `runnel.exe`, mit der er installiert wurde
– `runnel service status` zeigt sie unter `Command`. Genau diese Datei wird ersetzt; die alte bleibt als
`runnel-old.exe` für den Rückweg.

```powershell
runnel service stop
```

```powershell
Rename-Item C:\Runnel\runnel.exe runnel-old.exe
```

```powershell
Copy-Item .\runnel_0.2.0_windows_amd64\runnel.exe C:\Runnel\runnel.exe
```

```powershell
C:\Runnel\runnel.exe service start
```

**4. Kontrollieren.** `C:\Runnel\runnel.exe version` zeigt die neue Version, `runnel service status` den Zustand
`running`; im Log (`%ProgramData%\runnel\logs\<name>.log`) beginnt der neue Start mit der Version
(`Starting runnel v0.2.0 (…)`). Im Browser den Editor neu laden
(Strg+F5), damit er die neue Oberfläche holt; die Statusleiste unten rechts nennt die Version des Servers.

**Gut zu wissen:**

- **Stopp:** `service stop` wartet bis zu 30 s (`--stop-timeout` beim Installieren) auf laufende Runs und bricht sie
  danach ab. Am besten außerhalb der Zeitpläne wechseln.
- **Während des Wechsels:** Zeitpunkte von Cron- und Interval-Triggern entfallen; Cron-Trigger mit `catchUp: latest`
  holen den jüngsten verpassten Zeitpunkt beim Start einmal nach (seit S37b); neue
  Dateien in überwachten Ordnern verarbeitet der Dienst nach dem Start (`existing: process`); Aufrufe von HTTP-Triggern
  scheitern, bis er wieder läuft.
- **Läufe:** Beendete Läufe bleiben in der Run-Historie (`%ProgramData%\runnel\history`, seit S26a) und sind nach dem
  Neustart weiter sichtbar; Läufe, die beim Stopp abgebrochen wurden, stehen dort als `cancelled`.
- **Mehrere Dienste** (`--name`), die dieselbe `runnel.exe` starten, vorher alle stoppen – Windows sperrt die Datei,
  solange einer läuft.
- **Ohne Dienst:** `runnel serve` mit Strg+C beenden, die Datei ersetzen, neu starten.
- **Zurück:** Dienst stoppen, `runnel-old.exe` wieder in `runnel.exe` umbenennen, Dienst starten.
- **Anderer Ordner:** Liegt die neue Version woanders, den Dienst mit ihr neu einrichten (`service uninstall`, dann
  `service install` mit denselben Optionen); er startet sonst weiter die alte Datei.

## Lizenz

[MIT](LICENSE)
