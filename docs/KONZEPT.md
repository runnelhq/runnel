# Runnel – Konzept & technische Architektur

> Leichtgewichtige Workflow- und Datenintegrations-Plattform für Windows.
> Eine einzige ausführbare Datei, kein Docker, keine Java-/Node-Runtime, keine externe Datenbank.

Status: Stand von 1.2 (Januar 2027) · offene Schritte in den [Issues](https://github.com/runnelhq/runnel/issues)

---

## 1. Ziele & Abgrenzung

### 1.1 Vision

Runnel verbindet die **visuelle Einfachheit von n8n/Make** mit dem **sauberen Modell von Apache Hop**
(Workflows für Ablaufsteuerung, Pipelines für Datenströme) – betrieben als **eine schlanke Windows-Anwendung**,
die man per Doppelklick startet oder als Windows-Dienst installiert.

### 1.2 Kernziele

| Ziel | Messbares Kriterium |
|---|---|
| Kein Overhead | Eine `runnel.exe` (< 40 MB), keine Abhängigkeiten, Start < 1 s, < 60 MB RAM im Leerlauf |
| Windows-first | Läuft als Dienst, nutzt DPAPI für Secrets, PowerShell-Integration, Pfade/Freigaben (UNC) |
| Zwei Komponenten | **Editor** (Designen) und **Runner** (Ausführen) – getrennt nutzbar, gleiche Dateiformate |
| Git-freundlich | Workflows/Pipelines als lesbare YAML-Dateien, diff- und reviewbar |
| Erweiterbar | Plugins in beliebiger Sprache (Prozess-Protokoll) oder als JavaScript |
| Headless betreibbar | Runner per CLI ohne UI ausführbar (CI, Aufgabenplanung, Server) |

### 1.3 Nicht-Ziele (v1)

- Kein Multi-Tenant-SaaS, **keine Benutzer-/Rollenverwaltung** (wie bei Apache Hop; s. [ADR 0005](adr/0005-mehrbenutzerbetrieb.md))
- Kein Cluster / verteilte Ausführung (Remote-Runner erst in späterer Phase, s. Roadmap)
- Kein Big-Data-Backend (kein Spark/Beam/Flink wie bei Apache Hop) – Fokus auf Datenmengen bis ca. einige Mio. Zeilen pro Lauf
- Keine 400+ SaaS-Konnektoren wie Make/n8n – stattdessen starke generische Bausteine (HTTP, SQL, Dateien, Skript) plus Plugin-Modell

### 1.4 Positionierung

| | n8n | Make | Apache Hop | **Runnel** |
|---|---|---|---|---|
| Runtime | Node.js (+DB) | Cloud | Java (JVM) | **Native Binary** |
| Betrieb Windows | möglich, aufwendig | – (SaaS) | möglich, schwergewichtig | **Doppelklick / Dienst** |
| Modell | Item-basierter Graph | Szenario | Workflow + Pipeline | **Workflow + Pipeline** |
| Datenstrom/ETL | eingeschränkt | eingeschränkt | stark | **mittel–stark** |
| Speicherformat | DB (JSON export) | Cloud | XML-Dateien | **YAML-Dateien** |
| Footprint | ~300 MB+ | – | ~500 MB+ | **~40 MB** |

---

## 2. Fachliches Modell (Konzepte)

Das Modell (Workflow/Pipeline) lehnt sich an Apache Hop an; die Begriffe sind bewusst allgemein gehalten – Verbindungen heißen **Links** ([ADR 0009](adr/0009-begriff-link.md)).

```mermaid
classDiagram
    Project "1" --> "*" Workflow
    Project "1" --> "*" Pipeline
    Project "1" --> "*" Environment
    Project "1" --> "*" Connection
    Project "1" --> "*" SecretStore
    Project "1" --> "*" Plugin
    Project "1" --> "*" Trigger
    Project "1" --> "*" RunConfig
    Workflow "1" --> "*" Action
    Workflow "1" --> "*" Link
    Pipeline "1" --> "*" Transform
    Pipeline "1" --> "*" Link
    Action ..> Pipeline : "Run Pipeline"
    Action ..> Workflow : "Run Workflow"
    Trigger ..> Workflow : startet
    Trigger ..> Pipeline : startet
    RunConfig ..> Workflow : "wie ausführen"
    RunConfig ..> Pipeline : "wie ausführen"
    Transform ..> Pipeline : "Mapping, Pipeline Executor"
    Connection ..> SecretStore : "Secrets"
    Plugin ..> Action : "bietet an"
    Plugin ..> Transform : "bietet an"
    Transform ..> Connection : nutzt
    Action ..> Connection : nutzt
```

### 2.1 Project

Ein Ordner im Dateisystem – die Einheit für Versionierung (Git), Deployment und Berechtigungen.

```
my-project/
├─ project.yaml                        # Name, Version, Default-Environment (fester Name im Wurzelordner)
├─ environments/
│   ├─ dev.environment.yaml            # Variablen je Umgebung
│   └─ prod.environment.yaml
├─ connections/
│   └─ erp-sql.connection.yaml         # DB-/HTTP-/SMTP-/SFTP-/FTPS-Verbindungen (ohne Klartext-Secrets, ADR 0022)
├─ secret-stores/
│   └─ company-vault.yaml              # Secret-Quellen, z. B. ein Tresor (ohne Werte, ADR 0022; geplant)
├─ triggers/
│   └─ nightly-import.trigger.yaml     # Cron, HTTP, Datei-Überwachung, Intervall
├─ run-configs/
│   └─ local-fast.yaml                 # Wie wird ausgeführt (Puffer, Logging, Sampling …; geplant)
├─ workflows/
│   └─ nightly-import.workflow.yaml
├─ pipelines/
│   └─ customers-to-crm.pipeline.yaml
├─ actions/
│   └─ archive-day.action.yaml         # zusammengesetzte Action project.archive-day (ADR 0034, seit 1.1)
├─ crm/                                # oder alles eines Themas in einem Ordner:
│   ├─ crm.connection.yaml
│   ├─ sync.workflow.yaml
│   └─ sync-hourly.trigger.yaml
├─ plugins/
│   └─ sap-rfc/                        # sap-rfc.plugin.yaml + ausführbare Datei (ADR 0019)
└─ scripts/                            # gemeinsam genutzte JS-/PowerShell-Skripte (fester Ordner für require, ADR 0028)
```

Seit [ADR 0032](adr/0032-einheitliche-dateien-und-namen.md) ist jeder Baustein eine Datei `<name>.<art>.yaml` an
beliebiger Stelle im Projekt (`.workflow.yaml`, `.pipeline.yaml`, `.environment.yaml`, `.connection.yaml`,
`.trigger.yaml`, `.plugin.yaml`; seit 1.1 `.action.yaml`, [ADR 0034](adr/0034-zusammengesetzte-bausteine.md)):

- **Die Endung bestimmt die Art,** der Ordner hat keine Bedeutung. `runnel init` legt `workflows/`, `pipelines/`,
  `triggers/`, `environments/` und `connections/` nur als Vorschlag an. `kind` bleibt Pflicht und muss zur Endung
  passen. Andere `.yaml`-Dateien sind Daten und werden nicht geöffnet.
- **Der Name ist der Dateiname ohne Endung** (`crm/crm.connection.yaml` → Connection `crm`): Kleinbuchstaben, Ziffern
  und `-`, beginnend mit einem Buchstaben (`^[a-z][a-z0-9-]*$`), eindeutig je Art im Projekt; gleiche Namen
  verschiedener Arten sind erlaubt. Ein Feld `name` gibt es in den Bausteinen nicht (nur in `project.yaml`).
  Ungültige oder doppelte Namen meldet die Prüfung bei Workflows, Pipelines und Triggern an der Datei, bei
  Environments, Connections und Plugins als Fehler des Projekts.
- **Verweise nennen Namen, nie Pfade:** `core.run-workflow` (`workflow: import`), `core.run-pipeline`
  (`pipeline: count`), Trigger (`workflow:` oder `pipeline:`), `settings.onError`, `connection:`, Environments.
  Verschieben einer Datei ändert nichts, Umbenennen ändert den Namen.
- **Plugins** sind ein Ordner `<name>` mit der Datei `<name>.plugin.yaml`, an beliebiger Stelle (Vorschlag
  `plugins/<name>/`); was darin liegt, zählt nicht als Baustein des Projekts.
- Runnel durchläuft den Projektordner je Lauf einmal, ohne versteckte Dateien und Ordner (`.…`), ohne symbolische Links und
  ohne die Ordner von Plugins; höchstens 100.000 Einträge. Ab 50.000 warnen `runnel validate`, das Server-Log (einmal
  am Tag) und `/health`; große Datenordner und wachsende Archive gehören nicht in den Projektordner.
- **Fest** bleiben nur `project.yaml` im Wurzelordner und `scripts/` (Sicherheitsgrenze für `require`, ADR 0028).

### 2.2 Workflow (Ablaufsteuerung)

- Ein **gerichteter Graph aus Actions**, verbunden durch **Links**.
- Actions laufen **sequenziell entlang der Links** (optional parallel verzweigt).
- Jede Action liefert ein **Result**: `success | failure` plus Ergebnisdaten (Variablen, Dateiliste, Zeilenanzahl, Exit-Code …).
- Links tragen eine **Bedingung**:
  - `success` (grün) – nur wenn Vorgänger erfolgreich
  - `failure` (rot) – nur wenn Vorgänger fehlgeschlagen
  - `always` (schwarz) – unabhängig vom Ergebnis
  - `expression` (blau) – frei formulierte Bedingung, z. B. `{{ result.rows > 0 }}`
- Typische Actions: Start, Pipeline ausführen, Sub-Workflow ausführen, PowerShell, HTTP, Datei-Operationen, Mail, Warten, SQL ausführen, Erfolg/Abbruch.
- Schleifen sind erlaubt, aber nur explizit (Link zurück mit Bedingung oder „Loop“-Action) und durch `maxIterations` begrenzt.
  Links aus der Schleife werden in jedem Durchlauf ausgewertet; ein Join dahinter sieht schon Zwischenergebnisse
  (ADR 0003, Nachtrag K4), `runnel validate` warnt davor.

### 2.3 Pipeline (Datenfluss)

- Ein **gerichteter, azyklischer Graph aus Transforms**.
- **Alle Transforms laufen gleichzeitig** (wie in Apache Hop) und reichen **Records** über Links (gepufferte Kanäle) weiter → Streaming, konstanter Speicherverbrauch.
- Ein Record ist ein **geordnetes, JSON-artiges Objekt** (Feldname → Wert). Pipelines sind **schemalos mit optionalen Typen** (string, int, decimal, float, bool, date, datetime, binary, json) – Details: [ADR 0007](adr/0007-typsystem-pipelines.md).
- Links in Pipelines:
  - Normaler **Daten-Link**
  - **Fehler-Link**: fehlerhafte Records werden mit Fehlerinfos (`_error`, `_errorField`, `_errorTransform`) umgeleitet statt die Pipeline abzubrechen
  - **Info-Link**: Nebeneingang (z. B. Lookup-Daten für „Stream Lookup“, seit S23b1), wird vor den Daten-Links vollständig gelesen
- Verteilungsmodus bei mehreren Ausgängen: `copy` (jeder Ausgang bekommt jeden Record) oder `roundRobin` (reihum; bis R5b `distribute`), wie in Apache Hop.
- Transforms können mit **mehreren Kopien** (Parallelität) laufen, z. B. für teure Skripte; `http.lookup` sendet stattdessen selbst mehrere Anfragen gleichzeitig und behält die Reihenfolge.

### 2.4 Link

Verbindung zwischen zwei Knoten. Im Workflow = Kontrollfluss mit Bedingung, in der Pipeline = Datenkanal.
Links können deaktiviert werden (bleiben im Design, werden nicht ausgeführt).

### 2.5 Environment & Variablen

- Variablen werden über Ebenen aufgelöst (spätere Ebene überschreibt):
  0. Eingebaut: `PROJECT_DIR` – absoluter Pfad des Projektordners ([ADR 0020](adr/0020-relative-pfade.md))
  1. Standardwerte der Workflow-Parameter (`parameters[].default`)
  2. Project (`project.yaml`, Abschnitt `variables`)
  3. Environment (`<name>.environment.yaml`; Auswahl per `--environment`, sonst `defaultEnvironment` des Projekts;
     auf einem Server mit `--environment` dessen Environment statt `defaultEnvironment`, seit S84,
     [ADR 0031](adr/0031-environment-des-servers.md))
  4. Beim Start übergebene Parameter (CLI `--param KEY=VALUE`, HTTP-Anfrage, Trigger, aufrufende Action). Sie sind
     **Daten** (seit K22): `${…}` in ihnen wird nicht aufgelöst und `{{ … }}` nicht ausgewertet; innerhalb von `{{ … }}`
     ist `${NAME}` mit so einem Wert nur für Zahlen und `true`/`false` erlaubt, sonst `{{ params.NAME }}` verwenden.
     Die `params` einer Trigger-Datei stammen vom Autor des Projekts; `${…}` in ihnen wird aufgelöst
     ([ADR 0006, Nachtrag K22](adr/0006-ausdruckssprache.md#nachtrag-2026-12-03-k22))
  5. Zur Laufzeit gesetzte Variablen (Action „Set Variables“, ab S08)
- Syntax:
  - `${NAME}` – Variable aus den Ebenen oben (kompatibel zu Apache Hop); Werte dürfen selbst Variablen enthalten
    (z. B. `INBOX: ${BASE}\inbox`), Zyklen sind ein Fehler
  - `${env:NAME}` – Umgebungsvariable des Betriebssystems, z. B. `${env:COMPUTERNAME}`, `${env:TEMP}`
  - `${secret:NAME}` bzw. `${secret:QUELLE/NAME}` – Secret aus einer Secret-Quelle; Standardquelle je Environment
    (`secretStore:`), sonst der lokale Store. Nur in Connections, Secret-Quellen, Feldern mit `format: runnel-secret`
    und als Token von HTTP-Triggern erlaubt, nie über eine Variable ([ADR 0022](adr/0022-connections-secrets.md),
    Kap. 8). Seit S39a gibt es die Quelle `env` (Umgebungsvariablen, `secretStore: env`), seit S39a2 `inline` (Klartext unter
    `secrets:` im Environment, mit Warnung; für Entwicklung und einfache APIs), seit S39d1 `local` (lokaler Store je
    Projekt, gepflegt mit `runnel secret`)
  - `${NAME:-text}` bzw. `${env:NAME:-text}` – Standardwert (seit K1): `text`, wenn die Variable nicht gesetzt oder
    leer ist (wie in der Shell), z. B. `${env:TEMP:-C:\Temp}`. Der Standardwert ist wörtlicher Text ohne `}` und ohne
    weitere `${…}`; ein Verweis mit Standardwert gilt in der Prüfung nie als fehlende Variable. Secrets haben keinen
    Standardwert (`${secret:NAME:-…}` ist ein Fehler), damit kein Secret in einer Datei des Projekts landet
  - `$${` – ein wörtliches `${`
  - `{{ expression }}` – Ausdruck in [`expr-lang`](https://github.com/expr-lang/expr), z. B. `{{ formatDate(now(), 'yyyyMMdd') }}`, `{{ record.amount * 1.19 }}` – Details und Funktionsbibliothek: [ADR 0006](adr/0006-ausdruckssprache.md); nutzbar sind nur die Funktionen der Referenz (`runnel catalog --expressions`, seit R5a). Die eigene ID steht seit S78 in `{{ action.id }}` (Workflow: `with` und `forEach` einer Action, nicht in Link-Bedingungen) bzw. `{{ transform.id }}` (Pipeline, gleich für alle Kopien), dazu jeweils `type`. Im `path` der Ausgabe-Transforms (`csv.output`, `excel.output`, `json.output`, `xml.output`) werden `{{ … }}` seit S79 einmal je Lauf ausgewertet, ohne `record`, z. B. `path: "out/{{ transform.id }}.csv"` – wie schon im `path` der Datei-Actions. Listen verbindet seit S81 `{{ append(results.listCsv.output, results.listTxt.output) }}` (z. B. für `forEach` über die Dateien zweier Ordner; `+` verbindet keine Listen). `result` ist in Link-Bedingungen das Ergebnis der Quelle des Links und in `with` und `forEach` einer Action das Ergebnis der Action, deren Link sie gestartet hat; führen Links von mehreren Actions zu ihr (Join `all`/`allSucceeded`), ist das die zuletzt fertige – `validate` warnt dann und empfiehlt `results.<id>` ([Nachtrag 2026-12-02](adr/0006-ausdruckssprache.md#nachtrag-2026-12-02-result-in-actions-und-meldungen-bei-operatoren))
- Das Projekt wird über `project.yaml` im Ordner des Workflows oder einem übergeordneten Ordner gefunden (wie `.git`).
- **Relative Pfade** in allen Actions, Transforms und Triggern beziehen sich auf den Projektordner, ohne Projekt auf den
  Ordner der Workflow- bzw. Pipeline-Datei – nie auf das Arbeitsverzeichnis von Runnel
  ([ADR 0020](adr/0020-relative-pfade.md)).
- `runnel validate` meldet nicht definierte Variablen als Warnung – je Environment des Projekts, damit z. B. eine nur in
  `dev` gesetzte Variable für `prod` auffällt.
- `requires: ">=1.2"` nennt die älteste Version von Runnel, mit der das Projekt läuft. Eine ältere meldet einen
  Fehler an dieser Zeile, statt an unbekannten Feldern zu scheitern; `runnel init` trägt die eigene Version ein (S89,
  [ADR 0029](adr/0029-stabilitaet-versionen.md), Nachtrag).

```yaml
# project.yaml
kind: Project
apiVersion: runnel/v1
name: my-project
requires: ">=1.0"
defaultEnvironment: dev
variables:
  BASE: D:\data
  INBOX: ${BASE}\inbox
```

```yaml
# environments/prod.environment.yaml – der Name prod kommt aus dem Dateinamen
kind: Environment
apiVersion: runnel/v1
variables:
  BASE: \\fileserver\data
```

### 2.6 Connection & Credentials

Wiederverwendbare Metadaten-Objekte (DB, HTTP-API, SMTP, SFTP, KI-Anbieter, MCP-Server …), festgelegt in
[ADR 0022](adr/0022-connections-secrets.md):

```yaml
# connections/erp-sql.connection.yaml – Name erp-sql
kind: Connection
apiVersion: runnel/v1
type: sqlserver
with:
  host: ${ERP_HOST}               # Unterschiede je Environment über Variablen
  database: ERP
  user: runnel_read
  password: ${secret:erp-sql-password}
```

- `type` wählt die Art; ihre Felder beschreibt ein Schema (Prüfung bei `validate`, Formular im Editor).
- Bausteine nennen sie mit `connection: <name>`; `validate` prüft Existenz und passenden Typ.
  Eine andere Connection je Environment wählt eine Variable (`connection: ${PARTNER}`); `validate` prüft sie seit 1.1 je
  Environment (ADR 0022, Nachtrag E57).
- Secrets werden **nie im Klartext in YAML** gespeichert, sondern referenziert. Woher sie kommen, bestimmen
  **Secret-Quellen** (`secret-stores/*.yaml`, Standardquelle je Environment): der lokale, verschlüsselte Store
  (`local`, seit S39d1; `shared` später), Umgebungsvariablen (`env`) und später Tresore wie Azure Key Vault oder HashiCorp Vault (Kap. 8).
- SQL bekommt Werte nur als Parameter (`@name`), nie als Text im SQL; Dateitransfer läuft über den Namensraum
  `transfer` mit dem Protokoll in der Connection.

### 2.7 Trigger

| Typ | Beschreibung |
|---|---|
| `manual` | Start über UI oder CLI (kein Typ in Trigger-Dateien) |
| `cron` | Zeitplan (Cron-Syntax + Zeitzone), Option `overlap` (kein paralleler Lauf), `catchUp: latest` holt beim Start des Servers den jüngsten verpassten Zeitpunkt einmal nach (seit S37b) |
| `http` | (seit S38a) HTTP-Endpunkt mit Methode und Pfad (`/api/customers/{id}`); Pfad, Query und Body werden zu Parametern. Als Webhook sofort `202` (`response: accepted`) oder als Dienst mit Antwort aus dem Lauf (`response: run`, Action bzw. Transform `http.response`) – [ADR 0018](adr/0018-http-trigger.md) |
| `file` | Ordner-Überwachung (Ordner + Pattern), z. B. neue CSV im Eingangsordner: ein Lauf je neuer Datei oder einer für alle neuen Dateien; der Ordner wird abgefragt (Polling), damit Netzlaufwerke und UNC-Pfade gleich funktionieren |
| `interval` | fester Abstand, z. B. alle 15 Minuten; der erste Lauf nach dem ersten Abstand |
| `after` | nach einem beendeten Lauf eines anderen Workflows oder einer Pipeline – [ADR 0035](adr/0035-trigger-nach-lauf.md) |
| `mail` | (seit S102a) neue Mails in einem Postfach (`imap` oder `m365`): ein Lauf je Mail, die nach einem erfolgreichen Lauf verschoben oder als gelesen markiert wird, sonst neuer Versuch – [ADR 0037](adr/0037-trigger-neue-mails.md) |

Trigger können sowohl Workflows als auch Pipelines direkt starten.

### 2.8 Ausführungsvarianten

Details: [ADR 0008](adr/0008-ausfuehrungsvarianten.md).

| Variante | Umsetzung |
|---|---|
| Workflow oder einzelne Pipeline direkt ausführen | CLI, Editor, API, Trigger |
| **Run-Konfiguration** (wie wird ausgeführt; S42, Backlog) | Metadaten-Objekt `RunConfig` (`local`, später `remote`): Puffergrößen, Parallelität, Sampling, Log-Level, Timeout. Auswahl per CLI, Editor, Trigger oder aufrufender Action |
| Dynamisches Ziel | `pipeline: "import-${MANDANT}"` (Name, aufgelöst beim Ausführen, seit ADR 0032), immer im Projekt, optional eingeschränkt über `allowedTargets` (seit S25b) |
| Ausführung pro Datensatz (Pipeline) | `core.pipeline-executor`, `core.workflow-executor` – pro Datensatz, pro Gruppe fester Größe oder pro Feldwechsel (`groupBy`), höchstens `copies` Läufe gleichzeitig; Ausgänge wie bei `core.switch`: `results` (ein Datensatz je Lauf), `rows` (Datensätze aus `core.to-result`) bzw. `outputs` (die Outputs des Workflows, ein Datensatz je erfolgreichem Lauf), alle übrigen Daten-Links die Eingangsdatensätze ([ADR 0021](adr/0021-unter-pipelines.md), S25c–e) |
| Ausführung pro Datensatz (Workflow) | `forEach` an jeder Action (seit S24b), optional `parallel`, z. B. an `core.run-pipeline` / `core.run-workflow` |
| Datensätze zwischen Pipelines weitergeben | `core.to-result` / `core.from-result` |
| Teilausführung | Editor: „Ab hier ausführen“, „Nur diese Action ausführen“, Pipeline-Vorschau bis Transform X |
| Mapping (wiederverwendbare Unter-Pipeline) | Transform `core.run-pipeline`: Datensätze strömen durch eine andere Pipeline, Felder lassen sich am Ein- und Ausgang umbenennen (`input`, `output`; [ADR 0021](adr/0021-unter-pipelines.md), seit S56) |
| Später | Remote-Ausführung |

### 2.9 KI-Funktionen

Details: [ADR 0012](adr/0012-ki-faehigkeit.md).

| Baustein | Umsetzung |
|---|---|
| Sprachmodelle | Action `ai.chat`; Anbieter (Anthropic, OpenAI-kompatibel, Ollama lokal) als Connection, Schlüssel per `${secret:…}` |
| Agenten | Action `ai.agent`: Schleife Modell → Werkzeug → Modell innerhalb der Action; Werkzeuge per Positivliste (`with.tools`) |
| Werkzeug-Vertrag | Workflows mit typisierten `parameters` (`type`, `enum`, `description`) und `outputs` – gilt für Sub-Workflows, Agenten, MCP und HTTP-Trigger |
| MCP | Server: `runnel mcp` stellt Workflows als Tools bereit; Client: Action `mcp.call-tool`; MCP-Server als Plugin-Quelle |
| RAG | Pipelines mit `ai.chunk`, `ai.embed` und Vektor-Ausgabe (pgvector, Qdrant) |
| Leitplanken | Positivliste, Freigabe-Action `core.approval`, Protokollierung jedes Modell-/Werkzeugaufrufs, Maskierung von Secrets, Schritt-, Rate- und Kostenlimits |

---

## 3. Systemarchitektur

### 3.1 Überblick

```mermaid
flowchart LR
    subgraph EXE["runnel.exe (ein Prozess)"]
        direction TB
        API["HTTP-Server<br/>REST + Server-Sent Events<br/>+ eingebettete Web-UI"]
        SCHED["Scheduler &<br/>Trigger-Manager"]
        QUEUE["Run-Queue<br/>(Concurrency-Limits)"]
        WFE["Workflow-Engine"]
        PLE["Pipeline-Engine"]
        REG["Plugin-Registry<br/>(Actions / Transforms)"]
        STORE["Store<br/>SQLite + Dateisystem"]
        API --> QUEUE
        SCHED --> QUEUE
        QUEUE --> WFE
        WFE --> PLE
        WFE --> REG
        PLE --> REG
        WFE --> STORE
        PLE --> STORE
        API --> STORE
    end
    Browser["Editor<br/>(Browser / WebView2)"] <--> API
    CLI["runnel run …<br/>(CLI, ohne Server)"] --> WFE
    REG <--> EXT["Externe Plugins<br/>(Prozesse, JSON-RPC)"]
    WFE --> SYS["Dateien, DBs, APIs,<br/>PowerShell, SMTP …"]
```

### 3.2 Die zwei Kernkomponenten

**Runner / Executor** (`runnel run`, `runnel serve`)
- Lädt Workflow-/Pipeline-YAML, validiert, löst Variablen auf, führt aus.
- Funktioniert **vollständig ohne Editor und ohne Server** (`runnel run workflows/x.workflow.yaml --environment prod`) – ideal für Windows-Aufgabenplanung oder CI.
- Im Server-Modus zusätzlich: Scheduler, Trigger, Ausführungshistorie, Live-Status.

**Editor**
- Web-Single-Page-App, **in die exe eingebettet** (`go:embed`) und unter `http://localhost:7300` erreichbar.
- Optional als Desktop-Fenster: `runnel desktop` öffnet die UI in einem **WebView2**-Fenster (in Windows 10/11 bereits vorhanden) – fühlt sich an wie eine native App, ohne Electron.
- Der Editor arbeitet direkt auf den Projektdateien (über die REST-API des lokalen Servers) → was man im Editor speichert, ist sofort per CLI ausführbar.

### 3.3 Betriebsmodi

| Modus | Befehl | Einsatz |
|---|---|---|
| Neues Projekt | `runnel init [ordner] [--name <name>] [--force]` (seit R9) | Legt `project.yaml`, die Ordner `workflows/`, `pipelines/`, `triggers/`, `environments/`, `connections/` (Vorschläge, ADR 0032), das Environment `dev` (`environments/dev.environment.yaml`), einen Beispiel-Workflow und `.gitignore` an. Exit-Code: 0 angelegt, 1 Datei nicht schreibbar, 2 nichts angelegt (Ordner nicht leer, ungültiger Name, falscher Aufruf); `--force` ergänzt nur fehlende Dateien |
| Einmal-Ausführung | `runnel run <datei> [--environment prod] [--param k=v] [--params-file p.json] [--json]` (`--run-config` mit S42, Backlog) | Aufgabenplanung, CI, Skripte. Exit-Code: 0 erfolgreich, 1 fehlgeschlagen, 2 nicht gestartet (auch bei falschem Aufruf, seit R5a), 130 abgebrochen |
| Server | `runnel serve [projektordner] [--port 7300] [--triggers 127.0.0.1:7301] [--stop-timeout] [--no-triggers] [--templates-url]` | Editor + Scheduler + HTTP-Trigger (eigener Listener). Ohne Projekt im Ordner und darüber startet er trotzdem; der Editor zeigt „No project here“ und legt mit „Create project“ ein Projekt wie `runnel init` im Ordner des Servers an, danach bedient der Server es ohne Neustart (seit R10). `--no-triggers`: Trigger nur anzeigen, nicht starten – zum Bearbeiten, während der Windows-Dienst sie ausführt. `--environment prod` (seit S84, [ADR 0031](adr/0031-environment-des-servers.md)): Läufe ohne Environment nutzen `prod`, Trigger anderer Environments sind nicht aktiv. `--templates-url` (seit E32a1, [ADR 0030](adr/0030-vorlagen-katalog.md)): Adresse des Vorlagen-Katalogs für den Editor, `off` schaltet ihn ab; ohne Option gilt `RUNNEL_TEMPLATES_URL`, sonst der Tag `v1` von `runnelhq/templates` |
| Desktop | `runnel desktop` (geplant) | Server + WebView2-Fenster (Einzelplatz) |
| Windows-Dienst | `runnel service install/start/stop/status/uninstall` (seit S41) | Dauerbetrieb auf Server; auf `--port` nur Zustand und Metriken, der Editor nur mit `--editor` |
| Validierung | `runnel validate <datei/ordner>` (Workflows, Pipelines, Trigger, zusammengesetzte Actions, Tests) | Lint/Prüfung in CI. Exit-Code: 0 keine Fehler, 1 Fehler gefunden (mit `--strict` auch Warnungen), 2 nichts geprüft (falscher Aufruf, Pfad fehlt; seit R5a) |
| Tests | `runnel test [datei/ordner] [--environment <name>] [-v] [--json] [--update]` (seit S117a3, `--update` seit S117a4, Workflows seit S117b2) | Tests von Pipelines und Workflows (`*.test.yaml`, [ADR 0033](adr/0033-tests-workflows-pipelines.md)) in CI und lokal: Testdaten statt Quellen, Ziele schreiben nichts, Vergleich mit den erwarteten Datensätzen; Workflows mit Mocks statt Schritten, Vergleich von Status, Outputs, `ran` und `skipped`; `--update` schreibt das Erhaltene als neue Erwartung (bei Workflows nur feste Werte unter `outputs`). Exit-Code: 0 alle bestanden (mit `--update`: oder alle Unterschiede geschrieben), 1 ein Test gescheitert oder fehlerhaft, 2 nichts getestet |
| Trigger anzeigen | `runnel triggers [projektordner] [--environment <name>]` | Trigger mit Zeitplan und nächstem Zeitpunkt; mit `--environment` wie auf einem Server mit diesem Environment (andere als `inactive`, seit S84) |
| Läufe anzeigen | `runnel runs [projektordner] [lauf-id] [--status] [--path] [--trigger] [--before] [--limit] [--json]` (seit S26b) | Läufe aus der Run-Historie (Server, Dienst, `runnel run`), einer mit Knoten und Log |
| Zustand zwischen Läufen | `runnel state list\|get\|set\|delete\|export\|import [projektordner] [--environment <name>] [--history-dir <ordner>]` (seit S104b, [ADR 0036](adr/0036-zustand-zwischen-laeufen.md)); `list` und `get` mit `--json`, `set` mit `--type`, `export` mit `--output` | Werte aus `core.set-state` ansehen, ändern, löschen und in ein anderes Projekt oder auf einen anderen Rechner übertragen |
| Katalog | `runnel catalog [typ] [--json]` · `runnel catalog --expressions [--json]` | Actions, Transforms und Connection-Typen mit Schema (Connection-Typen seit E15e auch mit Beispiel, Fehlern und Angabe zu „Test connection“) · Namen und Funktionen der Ausdrücke; als JSON mit `version` auch an jedem Release (`runnel-catalog.json`, `runnel-expressions.json`, seit E15a) |
| Schemas der Dateien | `runnel schema <art>` | JSON Schema von `project.yaml`, Environments, Triggern, Connections, Plugins (`<name>.plugin.yaml`) und Testdateien (`<name>.test.yaml`; seit S58, S49a bzw. S117c), z. B. für VS Code mit `# yaml-language-server: $schema=…` |
| Secrets | `runnel secret set <name> [projektordner] [--from-file <datei>] [--base64]` · `runnel secret list [projektordner]` · `runnel secret delete <name> [projektordner]` (seit S39d1) · `runnel secret missing [projektordner]` (seit S39d2) · `runnel secret copy --to-service [name…] [projektordner] [--overwrite] [--json]` (seit S122) · `set`, `list`, `delete`, `missing` jeweils mit `--service` für den Store des Windows-Dienstes (seit S39d2, als Administrator) | Lokalen Secret-Store des Benutzers bzw. Dienstes pflegen (Wert verdeckt von der Konsole, von stdin oder aus einer Datei, nie als Argument; Schlüssel unter Windows per DPAPI, sonst bzw. wenn gesetzt aus `RUNNEL_MASTER_KEY`); `missing` nennt je Environment die nicht gesetzten Secrets des Projekts, Exit-Code 1, wenn eines fehlt, 2, wenn das Projekt nicht gelesen werden kann; `copy` übernimmt Secrets vom Benutzer in den Store des Dienstes, neu verschlüsselt ([ADR 0022](adr/0022-connections-secrets.md)) |
| Plugins | `runnel plugins [trust\|untrust] [projektordner] [--plugin <name>] [--yes] [--service]` (seit S49a) | Plugins anzeigen (freigegebene mit ihren Typen, seit S49b1) und für das Projekt auf diesem Rechner freigeben ([ADR 0019](adr/0019-plugin-protokoll.md), Nachtrag; [docs/dev/PLUGINS.md](dev/PLUGINS.md)) |
| Zustand | `runnel health [--addr 127.0.0.1:7300] [--service-name <name>] [--json]` (seit S43a) | Zustand des laufenden Servers bzw. Dienstes für Monitoring. Exit-Code: 0 `ok`, 1 `degraded`, 2 `fail`, 3 nicht erreichbar oder falscher Aufruf |
| Aktualisieren | `runnel update [--prerelease \| --version <version> \| --from <archiv> \| --rollback] [--json]` (seit S169b) · `runnel update --check [--prerelease] [--json]` (seit S169a, [ADR 0038](adr/0038-runnel-update.md)) | Lädt die neueste stabile Version derselben Major-Version, prüft `SHA256SUMS`, fragt nach und tauscht die exe; die vorige bleibt als `runnel-old.exe`. Windows-Dienste, die sie starten, werden gestoppt, neu gestartet und über `/health` geprüft; läuft einer nicht, kommt die alte exe zurück (S169c). Hebt die neue Version das Format von Historie oder Zustand an, werden die Dateien vorher gesichert und beim Rückweg zurückgespielt (S169d). `--check` nennt nur installierte und neueste Version. Exit-Code: 0 aktualisiert oder aktuell, 1 gescheitert, 2 nicht begonnen bzw. nicht geprüft, 3 Archiv abgelehnt, 4 nur `--check`: neuere Version vorhanden |
| Portable (geplant) | `runnel.exe` + `runnel.portable` im Ordner | Alle Daten neben der exe, z. B. USB / Netzlaufwerk |

---

## 4. Technologie-Stack

### 4.1 Entscheidung: Go für Backend/Runner

| Kriterium | Go | .NET 9 (AOT) | Node/Electron | Rust |
|---|---|---|---|---|
| Single-Binary ohne Runtime | ✅ nativ | ✅ (AOT mit Einschränkungen bei Reflection) | ❌ | ✅ |
| Nebenläufigkeit für Pipelines | ✅ Goroutinen + Channels ideal | ✅ Channels/Tasks | ⚠️ Single-Thread | ✅ (komplexer) |
| Windows-Dienst | ✅ `x/sys/windows/svc` | ✅ | ⚠️ | ✅ |
| DB-Treiber ohne CGO | ✅ MSSQL, Postgres, MySQL, Oracle, SQLite | ✅ | ✅ | ⚠️ |
| Entwicklungsgeschwindigkeit | ✅ hoch | ✅ hoch | ✅ hoch | ⚠️ mittel |
| Cross-Compile Linux/macOS | ✅ trivial | ✅ | ⚠️ | ✅ |

**Entscheidung: Go** ([ADR 0002](adr/0002-go-backend.md)). Das Goroutine/Channel-Modell bildet Links in Pipelines 1:1 ab,
die Binary ist klein und ohne CGO cross-kompilierbar. .NET 9 wurde als Alternative betrachtet und verworfen.

### 4.2 Bibliotheken (Backend)

Eingesetzt (fest gepinnt in `go.mod`): `goccy/go-yaml`, `expr-lang/expr`, `shopspring/decimal`, `robfig/cron/v3`,
`spf13/cobra` (CLI), `golang.org/x/text` (Kodierungen) und `golang.org/x/sys` (Windows-Dienst, Ereignisanzeige). Die
übrigen Einträge sind geplant und kommen mit ihrem Roadmap-Schritt; die Lizenz jedes Treibers und jeder Bibliothek wird
im PR geprüft und in den `THIRD_PARTY_NOTICES` geführt (ADR 0004, ADR 0022).

| Zweck | Bibliothek |
|---|---|
| CLI | `spf13/cobra` |
| HTTP-Router | `net/http` (Go 1.22+ Routing) |
| Live-Events | Server-Sent Events mit `net/http` ([ADR 0016](adr/0016-live-events-sse.md)) |
| SQLite (Connections seit S20a, Run-Historie seit S26a) | `modernc.org/sqlite` (pure Go, kein CGO, BSD-3) |
| YAML | `goccy/go-yaml` (Fehlermeldungen mit Zeilennummer, zeilengenaues Bearbeiten über den AST) |
| JSON Schema | eigenes Paket `internal/schema` (Schemas aus Konfigurations-Structs, ADR 0014); Validierung über Schemas bei Bedarf später |
| Ausdrücke | `expr-lang/expr` (kompiliert, schnell, ohne Seiteneffekte) |
| Skript-Bausteine | `dop251/goja` (JavaScript, eingebettet, sandboxbar; seit S73a, [ADR 0028](adr/0028-javascript-core-script.md)) |
| Exakte Dezimalzahlen | `shopspring/decimal` |
| Cron | `robfig/cron/v3` |
| Dateiüberwachung | keine Bibliothek: Polling des Ordners (S38), damit Netzlaufwerke und UNC-Pfade gleich funktionieren |
| Windows-Dienst / DPAPI / EventLog | `golang.org/x/sys/windows`, `.../svc`, `.../svc/eventlog` |
| SQL Server (seit S20c) | `microsoft/go-mssqldb` (inkl. Windows-Authentifizierung) |
| PostgreSQL (seit S20c) | `jackc/pgx/v5` |
| Oracle | `sijms/go-ora` (pure Go) |
| MySQL/MariaDB (seit S153) | `go-sql-driver/mysql` (MPL-2.0, unverändert genutzt) – Nachträge 2026-12-22 und S153 zu [ADR 0022](adr/0022-connections-secrets.md) |
| ODBC (optional, Access, Legacy) | `alexbrainman/odbc` |
| Excel | Lesen mit eigenem Reader (`internal/xlsx`: `archive/zip`, `encoding/xml`, seit S67a), Schreiben mit `xuri/excelize/v2` (seit S67b) – [ADR 0024](adr/0024-excel-lesen-schreiben.md) |
| CSV | `encoding/csv`, Kodierungen mit `golang.org/x/text` (Windows-1252, UTF-16) |
| SFTP (seit S57a) | `pkg/sftp` v1.13.12 (BSD-2-Clause, mit `kr/fs`, BSD-3-Clause) + `golang.org/x/crypto/ssh` (BSD-3-Clause) |
| SMB 2/3 (seit S90) | `cloudsoda/go-smb2` (BSD-2-Clause, gepflegter Fork von `hirochachacha/go-smb2`, mit Kerberos-Modulen von `jcmturner`, Apache-2.0, und `hashicorp/go-uuid`, MPL-2.0) – Nachtrag S90 zu [ADR 0022](adr/0022-connections-secrets.md) |
| S3 (seit S87) | `aws-sdk-go-v2/service/s3` (Apache-2.0, nur der S3-Client ohne `config`, mit `smithy-go`) – Nachtrag S87 zu [ADR 0022](adr/0022-connections-secrets.md) |
| FTP/FTPS (seit S57c) | `jlaffaye/ftp` v0.2.4 (ISC); für Tests `fclairamb/ftpserverlib` v0.32.7 (MIT) mit `spf13/afero` v1.15.0 (Apache-2.0), nicht in der exe |
| Mail | Go-Standardbibliothek (`net/smtp`, `mime`, seit S62a); OAuth2 (Client Credentials, `XOAUTH2`) für Office 365 seit S62b ohne Bibliothek (`internal/oauth`); Lesen über IMAP mit `emersion/go-imap` v2 (seit S101a1, [ADR 0022](adr/0022-connections-secrets.md#nachtrag-2026-12-29-s101-934-mails-lesen-mit-imap)) |
| Logging | `log/slog` (strukturiert, JSON) |
| WebView2-Fenster | `jchv/go-webview2` oder Wails v2 |

### 4.3 Frontend (Editor)

| Zweck | Wahl |
|---|---|
| Framework | **React 19 + TypeScript**, Build mit **Vite** |
| Graph-Canvas | **React Flow (xyflow)** – Knoten, Links, Zoom; Auto-Layout mit `@dagrejs/dagre` (MIT; `elkjs` scheidet wegen EPL-2.0/GPL-3.0 aus) |
| Formulare | Automatisch aus JSON-Schema der Action/Transform erzeugt, eigene Lösung ohne Bibliothek (`web/src/components/properties/`) |
| Code-/Ausdruckseditor | **CodeMirror 6** (Autovervollständigung für Variablen, Felder, Funktionen; S35, Nachtrag in ADR 0006) |
| Zustand | React-Hooks ohne Bibliothek; Text und Undo/Redo je Datei in `fileview/document.ts`, Daten vom Server über `load.ts` |
| Datenvorschau | Einfache Tabelle (höchstens 1.000 Zeilen, S44); virtualisiert (`@tanstack/react-table` + `react-virtual`) erst bei Bedarf |
| UI-Kit | Eigene Bausteine (`web/src/components/ui/`) mit **Tailwind**; von shadcn/ui ist nur das Schema der CSS-Variablen übernommen |
| Gestaltung | Design Tokens aus [`design/tokens`](../design/README.md) (Farben, Schriften, Radien, hell/dunkel) – [ADR 0011](adr/0011-corporate-design.md) |

Ziel-Bundle: < 3 MB gzip, wird in die exe eingebettet. Schriften (Inter, JetBrains Mono) liegen lokal unter
`design/fonts/`. Weitere Bibliotheken der Tabelle werden erst mit dem Schritt aufgenommen, der sie braucht – mit
Begründung im PR. Entwicklung: [docs/dev/EDITOR.md](dev/EDITOR.md).

---

## 5. Dateiformate

YAML, menschenlesbar, stabil sortiert (minimale Git-Diffs). Layout-Informationen (Koordinaten) liegen im selben Dokument,
aber in einem eigenen `layout`-Block, damit Logik-Diffs nicht vom Verschieben eines Knotens überlagert werden.

### 5.1 Workflow

```yaml
# workflows/nightly-import.workflow.yaml – Name nightly-import
kind: Workflow
apiVersion: runnel/v1
description: Lädt Kunden aus dem ERP und überträgt sie ins CRM
parameters:
  - name: IMPORT_DATE
    default: "{{ formatDate(addDays(today(), -1), 'yyyy-MM-dd') }}"
settings:
  timeout: 2h
  maxConcurrentRuns: 1

actions:
  - id: start
    type: core.start

  - id: wait-file
    type: file.wait
    with:
      path: "${INBOX}\\customers_${IMPORT_DATE}.csv"
      maxWait: 30m

  - id: load
    type: core.run-pipeline
    with:
      pipeline: customers-to-crm          # Name der Pipeline (ADR 0032)
      params:
        FILE: "${INBOX}\\customers_${IMPORT_DATE}.csv"
    retry: { attempts: 3, backoff: 1m }

  - id: archive
    type: file.move
    with:
      source: "${INBOX}\\customers_${IMPORT_DATE}.csv"
      target: "${ARCHIVE}\\"

  - id: notify-error
    type: mail.send
    with:
      connection: smtp-office365
      to: "${ADMIN_MAIL}"
      subject: "Import fehlgeschlagen: {{ run.id }}"
      body: "{{ run.lastError }}"

  - id: abort
    type: core.abort

links:
  - { from: start,     to: wait-file }
  - { from: wait-file, to: load,         when: success }
  - { from: load,      to: archive,      when: success }
  - { from: wait-file, to: notify-error, when: failure }
  - { from: load,      to: notify-error, when: failure }
  - { from: notify-error, to: abort }

layout:                 # Pixel, linke obere Ecke des Knotens (Karte 176 × 52 px)
  start:        { x: 40,  y: 120 }
  wait-file:    { x: 280, y: 120 }
  load:         { x: 520, y: 120 }
  archive:      { x: 760, y: 120 }
  notify-error: { x: 520, y: 280 }
  abort:        { x: 760, y: 280 }

notes:                  # Notizen auf dem Canvas, ohne Wirkung auf den Lauf (E41)
  - x: 520
    y: 376
    width: 320          # ohne Angabe 240; height ohne Angabe nach dem Text
    style: warning      # info oder warning; ohne Angabe schlicht
    text: |
      **Notify-error** schreibt an den Bereitschaftsdienst.
```

Regeln des Workflow-Formats (umgesetzt in `internal/model`):

- Pflichtfelder: `kind: Workflow`, `apiVersion: runnel/v1`, `name`; je Action `id` und `type`; je Link `from` und `to`.
- Notizen (`notes`, seit E41a, auch in Pipelines und zusammengesetzten Actions): je Eintrag `x`, `y` und `text`
  (Markdown ohne HTML, Links auf Dateien ab dem Projektordner), optional `width`, `height` (40–4.000 Pixel) und
  `style` (`info`, `warning`). Höchstens 100 je Datei und 4.000 Zeichen je Text. Sie erklären nur: Ausdrücke und `${…}` darin wertet Runnel nicht aus.
- Action-IDs: Buchstaben, Ziffern, `-` und `_`, beginnend mit einem Buchstaben. Action-Typen: `<namespace>.<name>`, z. B. `file.copy`.
- Parameternamen: Buchstaben, Ziffern und `_`, nicht mit einer Ziffer beginnend (für `${NAME}`).
- Parameter und Outputs können einen Typ haben, dieselben wie Felder in Pipelines (`type`: `string` – Standard –, `int`,
  `decimal`, `float`, `bool`, `date`, `datetime`, `json`; ADR 0007, Nachtrag R5c), Parameter auch erlaubte Werte
  (`enum`); Standardwerte und beim Start übergebene Werte werden dagegen geprüft (Zahlen als `1234.5`, Datum als
  `2026-11-20`). Als Variable `${NAME}` bleibt der Wert Text, in Ausdrücken (`params.NAME`) hat er den Typ.
- `outputs` (Name, optional Typ und Beschreibung, `value`) bilden das Ergebnis eines Workflows; sie werden nur bei
  erfolgreichem Ende ausgewertet. Parameter und Outputs sind der Werkzeug-Vertrag für Sub-Workflows, Agenten und MCP
  ([ADR 0012](adr/0012-ki-faehigkeit.md)).
- Link-Bedingung `when`: `success` (Standard, wenn nicht angegeben), `failure`, `always` oder ein Ausdruck `{{ … }}`.
- Zeitangaben: Go-Syntax mit Einheit, z. B. `30s`, `5m`, `2h`, `1h30m`.
- Unbekannte Felder sind ein Fehler (Schutz vor Tippfehlern); gemeldet werden alle auf einmal, nach Position sortiert,
  mit Vorschlag bei ähnlichem Namen (`unknown field "tpye" (did you mean "type"?)`). Fehler werden mit Datei, Zeile und Spalte gemeldet;
  alle Feldfehler einer Datei auf einmal.
- Eine Datei enthält genau ein YAML-Dokument.
- Graph (`runnel validate`): genau eine Action vom Typ `core.start` ohne eingehende Links; eindeutige Action-IDs;
  Links nur zwischen existierenden Actions; Zyklen nur über Links mit `loop: true`.
  Warnungen: vom Start aus unerreichbare Actions, doppelte Links, `loop: true` ohne Rücksprung,
  `joinTimeout` bei `join: first/each` (wirkt nur bei `all` und `allSucceeded`), Layout-Einträge für unbekannte Actions.

### 5.2 Pipeline

```yaml
# pipelines/customers-to-crm.pipeline.yaml – Name customers-to-crm
kind: Pipeline
apiVersion: runnel/v1
parameters:
  - name: FILE
settings:
  bufferSize: 10000          # Records pro Link-Puffer (Backpressure)

transforms:
  - id: read
    type: csv.input
    with:
      path: "${FILE}"
      delimiter: ";"
      encoding: windows-1252
      header: true
      fields:
        - { name: kdnr,   type: int }
        - { name: name,   type: string }
        - { name: umsatz, type: decimal, format: "#.##0,00" }

  - id: only-active
    type: core.filter
    with:
      condition: "{{ record.umsatz > 0 }}"

  - id: map
    type: core.select-fields
    with:
      fields:
        - { name: kdnr, as: externalId }
        - { name: name, as: companyName }

  - id: stamp
    type: core.constant
    with:
      fields:
        - { name: importedAt, value: "{{ run.startedAt }}" }

  - id: to-crm
    type: http.request
    copies: 4                # 4 parallele Instanzen
    with:
      connection: crm-api
      method: POST
      url: /api/accounts
      body: "{{ record }}"

  - id: rejected
    type: csv.output
    with:
      path: "${ARCHIVE}\\rejected_${IMPORT_DATE}.csv"

links:
  - { from: read,        to: only-active }
  - { from: only-active, to: map }
  - { from: map,         to: stamp }
  - { from: stamp,       to: to-crm }
  - { from: to-crm,      to: rejected, type: error }
```

Regeln des Pipeline-Formats (umgesetzt in `internal/model`, Stand S12; das Beispiel oben zeigt den Zielumfang):

- Pflichtfelder: `kind: Pipeline`, `apiVersion: runnel/v1`, `name`; je Transform `id` und `type`; je Link `from` und `to`.
  Dazu `description`, `parameters` (wie bei Workflows, ohne `outputs`) und je Transform `with`.
- Transform-IDs wie Action-IDs; Typen `<namespace>.<name>` in einem eigenen Namensraum ([ADR 0013](adr/0013-typnamen-namensraeume.md)).
  Ob ein Typ existiert und seine Konfiguration passt, prüfen `runnel validate` und der Start eines Laufs (seit S13b).
- Links sind Daten-Links (`type: data`, Standard). **Fehler werden nur über Links behandelt** (`type: error`, seit S17a),
  nicht über ein Feld am Transform – wie die Fehlerpfade (`when: failure`) bei Workflows. Ein Datensatz, den ein
  Transform nicht verarbeiten kann, geht mit `_error` (Meldung), `_errorField` (Feld, sonst leer) und `_errorTransform`
  (ID) über alle Fehler-Links des Transforms (ab dem zweiten als Kopie); ohne Fehler-Link bricht die Pipeline ab. Der
  Datensatz ist der eingehende, unverändert (bei `csv.input` die Werte der Zeile als Text). Fehler-Links nutzen
  `csv.input`, `csv.output`, `core.convert` und `core.filter`; an anderen Transforms warnt `runnel validate`, dass der
  Link nie genutzt wird. Das Schema eines Fehler-Links ist das eingehende mit den drei Feldern. Info-Links (`type: info`,
  seit S23b1) bringen Nachschlagedaten zu Transforms, die sie annehmen (`core.stream-lookup`): je einer, Pflicht; der
  Transform liest sie vollständig, bevor er seine Daten-Links liest. Sie dürfen nicht aus demselben Transform stammen
  wie die Daten-Links (auch nicht weiter vorn), sonst würde die Pipeline blockieren – `runnel validate` meldet das.
- Graph: mindestens ein Transform, eindeutige IDs, Links nur zwischen vorhandenen Transforms, keine Links auf sich
  selbst und **keine Zyklen** (Datensätze fließen nur vorwärts). Warnungen: doppelte Links, Transforms ohne Verbindung.
- Je Transform `copies: n` (1–64 parallele Instanzen, die sich die eingehenden Datensätze teilen; nur für Transforms,
  die jeden Datensatz für sich verarbeiten – nicht für Ein- und Ausgaben) und `distribution: copy | roundRobin` (seit
  S17c) sowie `maxErrors: n` (seit S17d: mehr als n Records auf den Fehler-Links brechen die Pipeline ab; Zahl ≥ 0,
  auch als Text oder `${…}`; ohne Fehler-Link wirkungslos, `runnel validate` warnt). `settings:` der Pipeline:
  `batchSize` (Standard 500), `bufferSize` (Datensätze je Link, Standard 10.000, mindestens `batchSize`), `strict`
  (ADR 0007) und `maxErrors` (Grenze über alle Transforms zusammen, S17d). `layout` (Koordinaten je Transform-ID für den Editor) gibt es
  seit S25a1a, `notes` (Notizen auf dem Canvas, wie im Workflow) seit E41a; `disabled` ist noch ein unbekanntes Feld.
- `runnel validate` prüft `*.pipeline.yaml` mit; `runnel run` führt Pipelines aus und zeigt am Ende je Transform, wie viele
  Records er gelesen und geschrieben hat (seit S13b).

### 5.3 Trigger

```yaml
# triggers/nightly-import.trigger.yaml – Name nightly-import
kind: Trigger
apiVersion: runnel/v1
type: cron
workflow: nightly-import   # Name des Workflows; oder pipeline: <name> (genau eines)
environment: prod          # leer: Environment des Servers bzw. Standard-Environment des Projekts;
                           # auf einem Server mit anderem --environment nicht aktiv (ADR 0031)
params:                    # Werte für die Parameter des Ziels (fest oder ${…})
  DAYS: 3
enabled: true              # false: bleibt im Projekt, startet aber nichts
with:
  schedule: "0 2 * * 1-5"  # Minute Stunde Tag Monat Wochentag, oder @daily, @hourly …
  timezone: Europe/Berlin  # leer: Zeitzone des Rechners
  overlap: skip            # skip (Standard) | allow
  catchUp: latest          # none (Standard) | latest: verpassten Zeitpunkt beim Start nachholen
  catchUpWithin: 24h       # höchstens so alt (Standard 24h, höchstens 168h)
```

Trigger-Dateien enden auf `.trigger.yaml` und liegen in einem beliebigen Ordner des Projekts (Vorschlag `triggers/`;
versteckte Ordner `.…` zählen nicht); ihr Name ist der Dateiname ohne Endung und im ganzen Projekt eindeutig (ADR 0032).
Bis ADR 0032 nannte `target:` den Pfad des Ziels. Gestartet wird nur, solange `runnel serve` läuft; geänderte Dateien
übernimmt der Server ohne Neustart. Ein Trigger mit Fehlern (auch im Ziel oder wegen eines fehlenden Secrets) startet nichts,
bis die Ursache behoben ist; das bemerkt der Server von selbst. Verpasste Zeitpunkte (Server lief nicht) werden ohne `catchUp` nicht nachgeholt. `runnel triggers`
listet die Trigger mit ihrem nächsten Zeitpunkt, `runnel validate` prüft sie (Zeitplan, Ziel, Environment, Parameter).
`overlap: skip` startet keinen Lauf, solange der vorige dieses Triggers läuft. Felder unter `with:`, die der Typ nicht
kennt (z. B. `schedule` bei `interval`), sind ein Fehler. `runConfig` (S42) und `overlap: queue` stehen im Backlog.

Verpasste Zeitpunkte nachholen (seit S37b, nur `cron`): Mit `catchUp: latest` sieht der Server (auch der Dienst) beim
**Start** in der Run-Historie nach dem letzten Lauf dieses Triggers (Auslöser `cron:<name>`). Liegt danach mindestens
ein Zeitpunkt des Zeitplans, der höchstens `catchUpWithin` alt ist, startet er **einen** Lauf für den jüngsten davon,
nicht einen je Zeitpunkt; ältere entfallen. Der Lauf trägt den Auslöser `cron:<name>` und zusätzlich `catchUp` mit dem
verpassten Zeitpunkt (`GET /runs`, `runnel runs --json`, Server-Log „to catch up …“); `overlap` gilt wie sonst, der
nächste reguläre Zeitpunkt folgt normal. Nachgeholt wird nur beim Start, nicht nach dem Neuladen geänderter Dateien.
Ohne Historie (Server ohne Historie, Trigger noch nie gelaufen) wird nichts nachgeholt; `history: none` oder `errors`
behält nicht jeden Lauf, deshalb warnt `runnel validate` bei `catchUp: latest` damit, und der Server holt nichts
nach. Zeitpunkte, die wegen `overlap: skip` entfielen, stehen nicht in der Historie und zählen beim nächsten Start als
verpasst. Zeitzone und Sommerzeit wie beim Zeitplan selbst. `interval` holt nichts nach: Sein erster Lauf kommt einen
Abstand nach dem Start, einen verpassten Zeitpunkt gibt es dort nicht.

Intervall (seit S38) – der erste Lauf kommt einen Abstand nach dem Start des Servers, danach je ein Abstand nach dem
fälligen Zeitpunkt; ein unveränderter Trigger behält beim Neuladen seinen nächsten Zeitpunkt:

```yaml
type: interval
with:
  every: 15m               # mindestens 1s
  overlap: skip
```

Datei-Überwachung (seit S38):

```yaml
type: file
workflow: import
with:
  folder: inbox            # Ordner (bis R5a: path): relativ zum Projekt oder absolut, auch \\server\freigabe\eingang
  pattern: "orders-*.csv"  # Dateiname, Groß-/Kleinschreibung egal; Standard *
  interval: 10s            # Abstand der Abfragen; Standard 10s, mindestens 1s
  param: FILE              # Parameter des Ziels, der den Pfad bekommt
  mode: each               # each (Standard): ein Lauf je Datei | batch: ein Lauf für alle neuen Dateien
  existing: process        # process (Standard): beim Start vorhandene Dateien verarbeiten | ignore
  overlap: skip
```

- Der Ordner wird im Abstand `interval` gelesen (Polling, keine Benachrichtigungen des Dateisystems): Das funktioniert
  auf Netzlaufwerken und UNC-Pfaden gleich, kostet aber je Abfrage ein Lesen des Ordners. Unterordner werden nicht
  durchsucht.
- **Neu** ist eine Datei, die vorher nicht da war oder sich seit dem Start ihres Laufs geändert hat (Größe oder
  Änderungszeit). **Bereit** ist sie, wenn sie bei zwei Abfragen nacheinander unverändert ist – so wird eine Datei, die
  noch geschrieben wird, nicht halb verarbeitet. Eine neue Datei wird also frühestens nach `interval` gestartet.
- **Verarbeitet** ist eine Datei, sobald ihr Lauf gestartet wurde – nicht erst, wenn er erfolgreich war. Das Verschieben
  oder Löschen der Datei ist Sache des Workflows (z. B. `file.move` ins Archiv). Wird der Start übersprungen
  (`overlap: skip`) oder abgelehnt (`settings.maxConcurrentRuns`), bleibt die Datei neu und wird bei der nächsten
  Abfrage erneut versucht; die Meldung dazu steht nur einmal im Log.
- `mode: each` gibt den absoluten Pfad an den Parameter `param` (Typ `string`). Mit `overlap: skip` läuft immer nur ein
  Lauf: Die übrigen bereiten Dateien folgen nacheinander, je eine pro Abfrage. Für viele Dateien eignet sich
  `overlap: allow` (begrenzt durch `settings.maxConcurrentRuns`) oder `mode: batch`.
- `mode: batch` gibt die Pfade aller bereiten Dateien einer Abfrage als JSON-Liste an `param` (Typ `json`), z. B. für
  `forEach: "{{ params.FILES }}"`.
- Welche Dateien verarbeitet sind, weiß nur der laufende Server: Nach einem Neustart gilt `existing` erneut. Das
  Ändern der Trigger-Datei (außer `folder`, `pattern` und `existing`) und ein vorübergehender Fehler in ihr oder im
  Ziel ändern daran nichts; ein gelöschter oder abgeschalteter Trigger beginnt von vorn.

Ziel-Parameter prüft `runnel validate`: `param` muss das Ziel deklarieren (`string` bzw. `json`, ohne `enum`) und darf
nicht zusätzlich unter `params` stehen. Ein Trigger startet Workflows und Pipelines gleich; Pipelines bekommen den Pfad
ebenso als Parameter (z. B. für `csv.input`).

HTTP-Trigger (seit S38a; Grundlage [ADR 0018](adr/0018-http-trigger.md)) – ein Aufruf startet einen Lauf:

```yaml
type: http
workflow: import
params: { MODE: full }       # feste Werte; die Anfrage kann sie nicht ändern
with:
  method: POST               # GET, POST, PUT, PATCH, DELETE
  path: /hooks/import/{DAYS} # Platzhalter {name} werden zu Parametern des Ziels
  auth: { token: "${env:IMPORT_TOKEN}" }   # oder: auth: none, oder auth: { hmac: … } (seit S38d)
  response: accepted         # sofort 202 mit der Lauf-ID; run: Antwort aus dem Lauf (seit S38b1)
  timeout: 30s               # nur bei run: so lange wartet der Aufrufer höchstens (Standard 30s)
  maxConcurrentRuns: 5       # laufende Runs dieses Triggers, darüber 429; Standard 4 (seit R5a), 0: kein eigenes Limit; bis R5b maxConcurrent
  history: all               # all | errors | none – welche Läufe behalten werden (seit S38b2)
```

- **Listener:** HTTP-Trigger laufen auf einem eigenen Listener, getrennt vom Editor: `--triggers` bei `runnel serve`
  und `runnel service install`, Standard `127.0.0.1:7301`. Er öffnet sich erst, wenn ein HTTP-Trigger aktiv ist.
  Anfragen aus Webseiten (`Origin`-Header) werden mit `403` abgelehnt, bei einem lokalen Listener auch Anfragen an
  fremde Host-Namen (DNS-Rebinding).
- **Im Netz (seit S40a):** z. B. `--triggers 0.0.0.0:7301` – dann nur mit HTTPS:
  - `--triggers-tls auto`: selbst erzeugtes Zertifikat (ECDSA P-256, 2 Jahre, für `localhost`, den Rechnernamen und
    die IP-Adressen des Rechners). Es wird einmal erzeugt und wiederverwendet, 30 Tage vor Ablauf oder nach einer
    Umbenennung des Rechners neu erzeugt. Ablage: beim Dienst `%ProgramData%\runnel\tls\` (nur für Dienstkonto,
    Administratoren und SYSTEM lesbar), sonst `%LOCALAPPDATA%\runnel\tls\`, nie im Projekt. Das Log nennt Namen,
    Ablauf und SHA-256-Fingerabdruck; Aufrufer vertrauen ihm, indem sie `triggers.crt` importieren.
  - `--triggers-cert` und `--triggers-key`: eigenes Zertifikat als PEM-Dateien (z. B. von der Firmen-CA); ein
    erneuertes Zertifikat wird ohne Neustart übernommen (Prüfung höchstens jede Minute).
  - Reines HTTP im Netz nur mit `--triggers-insecure` (Warnung im Log bei jedem Start), denn Tokens und Daten gingen
    im Klartext. Für Trigger mit `auth: none` warnt das Log ebenfalls, wenn der Listener im Netz lauscht.
- **Routing:** Methode und Pfad sind im Projekt eindeutig; feste Teile ohne Rücksicht auf Groß-/Kleinschreibung.
  Überschneidungen (`/a/{x}` und `/a/b`) meldet `runnel validate`, der spätere Trigger bleibt inaktiv. Unbekannter
  Pfad oder deaktivierter Trigger: `404`, falsche Methode: `405`.
- **Absicherung:** `auth: { token: "${env:NAME}" }` erwartet `Authorization: Bearer <token>` (sonst `401`). Das Token steht
  nur in einer Umgebungsvariablen, nie in der Datei; fehlt sie beim Laden, ist der Trigger inaktiv. `auth: none` ist
  ausdrücklich anzugeben.
- **Signatur (HMAC, seit S38d):** `auth: { hmac: … }` prüft eine HMAC-Signatur über den rohen Body, wie sie viele
  Dienste für Webhooks senden. Die Felder sind nach dem Verfahren benannt, nicht nach Anbietern:

  ```yaml
  auth:
    hmac:
      secret: ${secret:github-webhook}   # Pflicht; nur ${secret:…} oder ${env:…}
      header: X-Hub-Signature-256        # Pflicht; Header mit der Signatur
      algorithm: sha256                  # sha256 (Standard) | sha512
      encoding: hex                      # hex (Standard, Groß/Klein egal) | base64
      prefix: "sha256="                  # Text vor der Signatur (optional)
      key: v1                            # Header ist eine Liste k=v,k=v; Signaturen = Werte mit diesem Schlüssel (optional)
      payload: "{body}"                  # was signiert wird: {body} genau einmal, dazu {timestamp} (Standard {body})
      timestamp:                         # nur zusammen mit {timestamp} in payload
        header: X-Request-Timestamp      # Unix-Sekunden in eigenem Header – oder key: t im Listen-Header (mit hmac.key)
        maxAge: 5m                       # Standard 5m, höchstens 1h; gilt in beide Richtungen
  ```

  - Ablauf: Route und Methode, dann wird der Body gelesen (Grenze 1 MiB, `413`), dann die Signatur geprüft, dann
    werden die Parameter gelesen. Fehlt der Header, passt keine Signatur (auch: falsch kodiert), ist der Zeitstempel
    fehlend, ungültig oder weiter als `maxAge` von der Uhr des Servers entfernt, oder fehlt das Secret: `401` mit einer
    Meldung, die nur die Header nennt (z. B. `missing or wrong signature (expected the header X-Hub-Signature-256)`).
    Verglichen wird zeitkonstant; mit `key` genügt eine passende von mehreren Signaturen (z. B. beim Wechsel des
    Secrets).
  - Der Zeitstempel ist Teil der signierten Daten und wehrt Wiederholungen alter Anfragen ab; gegen Wiederholungen
    innerhalb von `maxAge` hilft er nicht.
  - **Rezepte** (Formate der Anbieter, nur als Beispiele; maßgeblich ist deren Doku):

    | Anbieter | `auth.hmac` |
    |---|---|
    | GitHub | `{ secret: …, header: X-Hub-Signature-256, prefix: "sha256=" }` |
    | Shopify | `{ secret: …, header: X-Shopify-Hmac-Sha256, encoding: base64 }` |
    | Stripe | `{ secret: …, header: Stripe-Signature, key: v1, payload: "{timestamp}.{body}", timestamp: { key: t } }` |
    | Slack | `{ secret: …, header: X-Slack-Signature, prefix: "v0=", payload: "v0:{timestamp}:{body}", timestamp: { header: X-Slack-Request-Timestamp } }` |

    Beispiel: `examples/http/triggers/github.trigger.yaml` mit einem `curl`-Aufruf, dessen Signatur `openssl` berechnet.
- **Parameter:** Pfad-Platzhalter, Query und Body (JSON-Objekt oder Formular `application/x-www-form-urlencoded`) werden
  zu Parametern des Ziels; bei gleichem Namen gilt Pfad vor Query vor Body. Nicht deklarierte Felder werden ignoriert,
  feste `params` des Triggers gewinnen. JSON-Werte, die kein Text sind, kommen als JSON-Text an (für Parameter vom Typ
  `json`). Fehlt ein Pflichtparameter oder passt ein Typ nicht: `400` mit der Meldung, ohne Lauf. Andere Formate:
  `415`, Body über 1 MiB: `413`.
- **Antwort bei `accepted`:** `202` mit `{ "runId": … }`; den Lauf zeigt der Editor bzw. `GET /api/v1/runs/{id}` auf
  dem Rechner des Servers (bis R5a stand dieser Pfad zusätzlich in `status`).
- **Antwort bei `run` (seit S38b1):** Der Aufrufer wartet auf den Lauf, höchstens `timeout`.
  - Die erste ausgeführte Action **`http.response`** antwortet (`status`, `headers`, `body` mit Ausdrücken; ein Text geht
    als Text, andere Werte als JSON); spätere schreiben eine Warnung ins Log. Der Workflow arbeitet nach der Antwort
    weiter. Auch eine `http.response` in einem aufgerufenen Workflow (`core.run-workflow`) antwortet. Ohne wartenden
    Aufrufer (Editor, `runnel run`, andere Trigger) tut sie nichts.
  - Ohne `http.response`: Endet der Lauf erfolgreich, sind die `outputs` als JSON-Objekt die Antwort (`200`; bei einer
    Pipeline die Zähler der Transforms); scheitert er, `500` mit der Lauf-ID, ohne Details (die stehen im Log).
  - **Pipelines (seit S38c):** Der Transform **`http.response`** antwortet mit den Datensätzen, die er erhält, als
    JSON – eine Liste, mit `single: true` der erste Datensatz als Objekt (ohne Datensätze `null`). Felder in ihrer
    Reihenfolge, Dezimalzahlen als Zahl, Datum als `yyyy-mm-dd`; höchstens `maxRecords` (Standard 10.000) im Speicher.
    Er antwortet, wenn seine Eingabe endet und er Datensätze erhalten hat; der erste gilt. Mit **`whenEmpty: true`**
    ist er die Rückfallantwort: Sie geht – mit oder ohne Datensätze – erst am Ende des Laufs hinaus und nur, wenn kein
    anderer `http.response` geantwortet hat. So entsteht z. B. „Kunde gefunden → `200`, sonst `404`“ mit zwei
    `http.response` hinter demselben Filter (`examples/pipelines/pipelines/customer-api.pipeline.yaml`). Die Datensätze
    gehen weiter; ohne wartenden Aufrufer tut er nichts.
  - **Datensätze aus dem Body (seit S38c):** Ist das Ziel eine Pipeline, darf der Body eine JSON-Liste von Objekten
    sein; sie kommt wie `records` bei `core.run-pipeline` als Datensätze an (`core.from-result`, Felder nach Namen
    sortiert). Parameter kommen dann aus Pfad und Query.
  - Kommt bis `timeout` keine Antwort: `504`; der Lauf läuft weiter.
- **Historie und Last (seit S38b2):**
  - `history` bestimmt, welche Läufe nach dem Ende behalten werden: `all`, `errors` (nur gescheiterte) oder `none`
    (keine; der Lauf erzeugt auch keine Ereignisse für den Editor). Standard: `all` bei `accepted`, `errors` bei `run`.
    Seit S26c gilt `history` auch für Cron-, Intervall- und Datei-Trigger (Standard `all`).
  - Läufe von HTTP-Triggern haben im Lauf-Speicher ein eigenes Limit (die letzten 100), damit viele Anfragen die Läufe
    aus Editor und Zeitplänen nicht verdrängen.
  - Geprüfte Workflows und Pipelines (nach Inhalt der Datei), das Projekt (nach Stand von `project.yaml` und
    den Environments) und übersetzte Ausdrücke werden zwischengespeichert; eine geänderte Datei wird beim nächsten Start
    neu geprüft. Aufgerufene Workflows werden beim Aufruf geprüft. Richtwert: ein kleiner Workflow mit Antwort braucht
    etwa 0,23 ms je Anfrage auf einem Kern, parallel auf vier Kernen etwa 0,08 ms
    (`go test ./internal/server -run XXX -bench HTTPTrigger`).
  - Bei `response: run` trägt jede Antwort den Header `Runnel-Run-Id`.
- **`request` in Ausdrücken (seit S38b1):** `request.method`, `.path`, `.headers`, `.query`, `.body` (JSON-Wert oder
  Felder des Formulars) und `.client`; ohne HTTP-Aufrufer ist `request` leer (`nil`), z. B.
  `{{ request?.body?.name ?? 'none' }}`. Der Header `Authorization` steht nicht darin. Aufgerufene Workflows sehen
  denselben `request`.
  `maxConcurrentRuns` des Triggers oder `settings.maxConcurrentRuns` des Projekts erreicht: `429`; Server wird beendet: `503`. Der Lauf trägt
  `trigger = http:<name>` und die Adresse des Aufrufers (`client`).

Nach einem anderen Lauf (seit S74a geprüft, seit S74b ausgelöst; Grundlage [ADR 0035](adr/0035-trigger-nach-lauf.md)) – startet das Ziel,
wenn ein Lauf eines anderen Workflows oder einer anderen Pipeline des Projekts geendet hat:

```yaml
type: after
workflow: send-report          # Ziel wie bei jedem Trigger
with:
  workflow: nightly-import     # der Lauf, auf den der Trigger wartet, über den Namen; oder pipeline: <name>
  status: [succeeded, failed]  # succeeded | failed | cancelled; Standard [succeeded]
  overlap: skip
```

- **Was auslöst (seit S74b):** jeder beendete Lauf eines Triggers im Server oder Dienst (Zeitplan, Intervall, Ordner,
  HTTP und `after` selbst), dessen Datei der Auslöser ist und dessen Status in `status` steht. **Nicht** auslösen:
  Läufe aus dem Editor (auch „Run“ eines Triggers), Fehler-Workflows, `runnel run` und aufgerufene Workflows, Pipelines
  und zusammengesetzte Actions (es zählt nur der äußere Lauf). Ein Lauf eines Triggers, der nicht startete (z. B.
  fehlendes Secret oder Parameter), löst mit `failed` aus; an Grenzen gleichzeitiger Läufe (`maxConcurrentRuns`) und
  beim Beenden des Servers abgewiesene Starts lösen nicht aus (wie beim Fehler-Workflow).
- Hören mehrere Trigger auf denselben Lauf, startet jeder sein Ziel, jeder nach seinem `overlap`; unabhängig davon
  startet bei einem Fehler der Fehler-Workflow (`settings.onError`). Das Ziel läuft im Environment des Triggers und
  unter den Grenzen des Servers für gleichzeitige Läufe.
- Der gestartete Lauf trägt den Trigger `after:<name>` und als Eltern-Lauf (`parent`) den Auslöser; die Liste der
  Läufe findet ihn mit `GET /api/v1/runs?parent=<id>`. Das Server-Log meldet `trigger "<name>": started workflow x
  after run <id>, run <id>`.
- **Ketten** sind höchstens 10 Läufe lang (`triggers.MaxChain`, der erste mitgezählt): Der Lauf, der der elfte wäre,
  startet nicht; das Server-Log nennt die Kette (`a chain of after triggers has at most 10 runs: workflow a → … →
  workflow k`), `GET /triggers` zeigt sie unter `last.error`.
- **`trigger.run` in Ausdrücken (seit S74c):** Das Ziel bekommt den auslösenden Lauf als Wurzel `trigger` in
  Workflows und Pipelines und in `params:` des `after`-Triggers: `trigger.run.id`, `.name`, `.path`, `.status`,
  `.trigger` (Trigger des Auslösers, z. B. `cron:nightly`), `.started`, `.finished` (Datum), `.action` und `.error`
  (nur bei `failed`; der Fehlertext maskiert wie im Log), `.outputs` (Outputs eines Workflows, maskiert wie in der
  Historie) und `.counts` (bei Pipelines die Zähler je Transform: `read`, `written`, `errors`). Aufgerufene Workflows
  und Pipelines sehen dasselbe `trigger`. Ohne auslösenden Lauf (andere Trigger, Editor, „Run“ eines Triggers, `runnel run`)
  ist `trigger` `nil`; Ausdrücke prüfen das mit `{{ trigger?.run?.status ?? 'none' }}`. Die Werte sind Daten und
  werden nie als `${…}` oder Ausdruck ausgewertet.
- **Ausdrücke in `params:`** gibt es nur bei `after`- und `mail`-Triggern; sie sehen nur `trigger` und werden beim Start
  ausgewertet (das Ergebnis als Text wie ein beim Start übergebener Wert). Ein Fehler dabei zählt wie ein Start, der
  nicht gelingt (Server-Log, Fehler-Workflow, `after` mit `failed`); „Run“ eines Triggers wertet sie mit `trigger` = `nil`
  aus und antwortet bei einem Fehler mit `422`. Bei anderen Triggern ist `{{ … }}` in `params:` ein Fehler.
- **Fehler-Workflows** (`settings.onError`, ADR 0027) bekommen den fehlgeschlagenen Lauf ebenfalls als `trigger.run`
  (ohne `outputs`); die Parameter `FAILED_…` bleiben unverändert.
- Der Lauf, auf den der Trigger wartet, steht unter `with.workflow` bzw. `with.pipeline` (genau eines) und muss im
  Projekt liegen; `status` ist eine Liste ohne doppelte Werte, eine leere Liste ist ein Fehler.
- **Kreise** sind ein Fehler: Startet ein `after`-Trigger einen Lauf, nach dem (über weitere `after`-Trigger) wieder
  sein eigener Auslöser startet, nennt die Meldung den Kreis, z. B. `workflow import → workflow report → workflow
  import`, und die `after`-Trigger seiner Schritte (seit S74d, z. B. `…; remove one of the after triggers of this
  cycle: import-after-report or report-after-import`). Es zählen die eingeschalteten Trigger, die auf dem Server
  laufen (ohne `--environment` alle, sonst die ohne Environment und die des Servers); jeder Trigger des Kreises wird
  nicht aktiv.
- Umbenennen oder Verschieben im Editor passt `with.workflow` bzw. `with.pipeline` an wie die anderen Verweise.
- **Im Editor (seit S74d):** Typ „After a run“ im Formular mit „Wait for“ (Workflow oder Pipeline über den Namen),
  „When it ended“ als Schalter und der **Kette** der Läufe, die die `after`-Trigger des Projekts um diesen Trigger
  starten (bei einem Kreis rot, mit den Triggern des Kreises); „New → Trigger“ fragt zusätzlich, worauf der Trigger
  wartet. Die Liste der Läufe zeigt den Chip `after:<name>` und verknüpft beide Richtungen: „after run …“ beim
  gestarteten Lauf, „started … (Trigger)“ beim auslösenden.

Für neue Mails (seit S102a; Grundlage [ADR 0037](adr/0037-trigger-neue-mails.md)) – startet das Ziel einmal für jede Mail, bis
ein Lauf gelingt:

```yaml
type: mail
workflow: process-invoice
params:
  MAIL: "{{ trigger?.mail?.id }}"
with:
  connection: invoices         # imap oder m365 (mit mailbox); auch ${MAILBOX} je Environment
  folder: INBOX                # Standard INBOX
  from: "@example.com"         # Filter wie bei mail.list, auch subject
  attachments: "*.pdf"
  interval: 1m                 # Abstand der Abfragen, mindestens 10s
  after: move                  # Standard; oder read: als gelesen markieren
  moveTo: INBOX/Done           # Pflicht bei move
  retry:                       # Standard
    attempts: 3
    backoff: 5m
    strategy: fixed            # oder exponential
  failedTo: INBOX/Failed       # nach dem letzten Versuch; ohne bleibt die Mail liegen
  overlap: skip
```

- **Erledigt** ist eine Mail erst, wenn ihr Lauf mit `succeeded` geendet hat. Dann verschiebt der Trigger sie nach `moveTo` oder
  markiert sie als gelesen. Hat der Workflow sie selbst verschoben oder gelöscht, gilt sie ebenfalls als erledigt. Scheitert nur
  das Verschieben, wiederholt der Trigger nur dieses.
- **`moveTo` und `failedTo` müssen im Postfach vorhanden sein.** Fehlt ein Ordner, startet nichts; der Grund steht im Server-Log und
  bei `GET /triggers`. `connection` darf eine Variable nennen, die übrigen Felder nicht.
- **Reihenfolge:** die älteste Mail zuerst. Mit `overlap: skip` folgt die nächste, sobald der vorige Lauf geendet hat; mit
  `allow` laufen mehrere, begrenzt durch `settings.maxConcurrentRuns`. Eine Abfrage startet höchstens 100 neue Mails.
- **Nach `failed` oder `cancelled`** bleibt die Mail liegen und kommt nach `backoff` wieder dran; andere warten nicht darauf. Nach dem
  letzten Versuch geht sie nach `failedTo`. Ohne `failedTo` übergeht der Trigger sie bis zum Neustart des Servers und meldet
  das einmal. Wer sie erneut verarbeiten will, verschiebt sie zurück in den Ordner.
- **Startet der Lauf nicht** (Fehler in einer Datei, fehlendes Secret, zu viele Läufe), zählt das nicht als Versuch; der Trigger
  probiert es bei der nächsten Abfrage erneut und meldet den Grund einmal.
- **`after: read`** betrachtet nur ungelesene Mails: Öffnet jemand eine Mail zuerst, wird sie nie verarbeitet. `validate` warnt davor.
- **Mindestens einmal, nicht genau einmal:** Endet der Server zwischen dem Ende des Laufs und dem Verschieben, läuft die Mail
  noch einmal. Beim geordneten Beenden wartet er darauf. Schreibt der Workflow in eine Datenbank, eignet sich `db.upsert` mit
  `trigger.mail.messageId` als Schlüssel. Versuche zählt der Server im Speicher; nach einem Neustart beginnen sie von vorn.
- **Je Environment ein eigenes Postfach oder ein eigener Ordner:** Zwei Server am selben Ordner verarbeiten Mails doppelt.
- **`trigger.mail`** steht im Ziel und in `params:` bereit: `id` (für `mail.read` und die anderen `mail.*`-Actions), `messageId`,
  `from`, `fromName`, `to`, `cc`, `subject`, `received` (Datum) und `attachments` (`name`, `size`, `type`). Ohne Mail ist es `nil`,
  `trigger.run` ebenso bei einem Mail-Trigger. Für Läufe aus dem Editor ist ein Parameter wie `MAIL` besser, weil man ihn dort
  ausfüllen kann.
- **Der Absender ist fälschbar:** `from` ist ein Filter, keine Prüfung. Auf dem Mailserver sollten SPF, DKIM und DMARC
  durchgesetzt sein. Die Texte der Mail sind Daten und werden nie als `${…}` oder Ausdruck ausgewertet. Im Server-Log stehen nur
  Trigger und Lauf-ID.
- Der Lauf trägt den Trigger `mail:<name>`. Ein Postfach, das nicht erreichbar ist, meldet das Server-Log einmal; der Trigger
  versucht es im Abstand `interval` weiter.
- **Im Editor (seit S102b):** Typ „Mailbox“ im Formular mit Connection, Filtern, `retry` und den Ordnern; „New → Trigger“
  fragt zusätzlich nach dem Postfach. Umbenennen der Connection passt den Trigger an.

| | Ordner (`file`) | Mails (`mail`) |
|---|---|---|
| verarbeitet | sobald der Lauf gestartet ist | erst nach einem erfolgreichen Lauf |
| nach einem Fehler | kein neuer Versuch | neuer Versuch nach `retry`, dann `failedTo` |
| Weglegen | Sache des Workflows | der Trigger mit `after` |
| nach einem Neustart | `existing` entscheidet über vorhandene Dateien | alle Mails, die noch im Ordner liegen |
| Daten im Lauf | Pfad im Parameter `param` | `trigger.mail` |

---

## 6. Ausführungs-Engine

### 6.1 Workflow-Engine

```mermaid
stateDiagram-v2
    [*] --> Queued
    Queued --> Running
    Running --> Running: Action fertig → nächste Actions per Link-Bedingung
    Running --> Succeeded: keine offenen Actions, kein Fehler / core.success
    Running --> Failed: unbehandelter Fehler / core.abort
    Running --> Cancelled: Abbruch durch Benutzer / Timeout
    Failed --> Running: Resume ab fehlgeschlagener Action
    Succeeded --> [*]
    Failed --> [*]
    Cancelled --> [*]
```

Ablauf:
1. **Laden & Validieren**: YAML parsen, gegen JSON-Schema prüfen, Action-Typen in der Registry auflösen, Graph prüfen (Start vorhanden, keine unerreichbaren Knoten, Zyklen nur mit Limit).
2. **Kontext aufbauen**: Variablen-Scopes, Credentials (lazy entschlüsselt), Logger, `context.Context` für Abbruch/Timeout.
3. **Ausführen**: Ab `start` werden Actions in eine Ready-Queue gelegt. Jede Action läuft in einer Goroutine; nach Abschluss werden die ausgehenden Links ausgewertet und Nachfolger „bereit“ gesetzt.
   - **Parallelität**: Hat eine Action mehrere erfüllte ausgehende Links, laufen die Nachfolger parallel.
   - **Fehler in einem Zweig**: Die anderen Zweige laufen zu Ende; ein von keinem Link behandelter Fehler lässt den Workflow danach fehlschlagen. `core.success`/`core.abort` beenden sofort und brechen laufende Zweige ab.
   - **Join**: Konfigurierbar pro Action (`join: all | allSucceeded | first | each`), Projektstandard `all`: Eine Action mit mehreren eingehenden Links startet einmal, sobald alle Vorgänger fertig sind, die noch ein Signal liefern können (Dead-Path-Elimination; nicht durchlaufene Actions erhalten den Status `skipped`); mit `allSucceeded` nur, wenn jeder eingehende Link gefeuert hat, sonst wird sie übersprungen. Details: [ADR 0003](adr/0003-join-semantik.md).
4. **Fehlerbehandlung je Action**: `retry` (`attempts` = Versuche insgesamt, `backoff` = Wartezeit vor dem zweiten Versuch, `strategy: fixed|exponential`), `timeout` (gilt je Versuch), `continueOnError`. `settings.timeout` begrenzt den ganzen Workflow; ein Abbruch (Strg+C) stoppt laufende Actions, folgt keinen Fehler-Links und endet mit Status `cancelled`. Zeitangaben (`timeout`, `joinTimeout`, `backoff`, `settings.timeout`) dürfen `${…}` enthalten, z. B. `timeout: ${IMPORT_TIMEOUT}`; eine Variable wird beim Start des Laufs aufgelöst und geprüft (K2).
   **Ergebnis des Workflows:** `core.success` beendet ihn erfolgreich, `core.abort` als fehlgeschlagen (ohne Fehler-Links). Folgt auf eine Action kein Link mehr, entscheidet ihr Ergebnis: Ein Fehler, den kein Fehler- oder Immer-Link behandelt, lässt den Workflow fehlschlagen. Enthält der Workflow ein `core.success`, das im Lauf nicht erreicht wurde (z. B. wegen eines deaktivierten Links), endet er trotzdem erfolgreich, aber mit der Warnung `workflow ended without reaching its end action "…"` im Log. Eine Action darf höchstens 10.000-mal je Lauf ausgeführt werden (Schutz vor Endlosschleifen).
5. **Persistenz**: Jeder Statuswechsel wird in SQLite geschrieben (Run, ActionRun, Ergebnis, Dauer) → Live-Anzeige im Editor und **Resume** nach Absturz/Fehler ab der fehlgeschlagenen Action.

Schnittstelle einer Action (Go):

```go
type Action interface {
    // Wird beim Laden aufgerufen – Konfiguration prüfen, Defaults setzen.
    Init(cfg ActionConfig) error
    // Führt die Action aus. ctx wird bei Abbruch/Timeout gecancelt.
    Execute(ctx context.Context, ec *ExecContext) (Result, error)
}

type Result struct {
    Success   bool
    ExitCode  int
    Rows      int64
    Files     []string
    Variables map[string]any   // werden für Nachfolger sichtbar
    Output    any               // beliebiges JSON-Ergebnis
}
```

### 6.2 Pipeline-Engine

```mermaid
flowchart LR
    A["csv.input<br/>(Goroutine)"] -- "chan Record<br/>Puffer 10k" --> B["core.filter"]
    B --> C["core.select-fields"]
    C --> D1["http.request #1"]
    C --> D2["http.request #2"]
    C --> D3["http.request #3"]
    D1 -. error .-> E["csv.output"]
    D2 -. error .-> E
    D3 -. error .-> E
```

- Jeder Transform (bzw. jede Kopie) ist eine **Goroutine**, jeder Link ein **gepufferter Channel** von Record-Batches.
- **Batching**: Records werden intern in Batches (z. B. 500) übertragen, um Channel-Overhead zu minimieren; für den Transform-Entwickler unsichtbar.
- **Backpressure** entsteht automatisch: Volle Puffer blockieren den Erzeuger → konstanter Speicher auch bei großen Dateien.
- **Ende-Signal**: Schließen des Channels propagiert durch den Graphen; die Pipeline ist fertig, wenn alle Transforms beendet sind.
- **Fehler**: Pro Record → Fehler-Link (falls vorhanden), sonst Pipeline-Abbruch (alle Goroutinen via Context gecancelt). Die Zähler zeigen die Fehler je Transform (`read 4, written 3, errors 1`). Eine Schwelle begrenzt die Fehler-Links (seit S17d): `maxErrors: n` am Transform bricht die Pipeline ab, sobald er (alle Kopien zusammen) mehr als n Records auf seine Fehler-Links schickt; `settings.maxErrors` gilt für alle Transforms zusammen. Der Record über der Grenze zählt in `errors`, geht aber nicht mehr auf den Link. Ohne Angabe unbegrenzt.
- **Metriken** je Transform: gelesen/geschrieben/Fehler/Records pro Sekunde/Puffer-Füllstand – live per Server-Sent Events im Editor (vergleichbar mit dem „Metrics“-Tab in Apache Hop).
- **Transaktionen**: DB-Outputs mit `commitSize`; optional „Unique Connection“-Modus (eine Transaktion über die ganze Pipeline, Rollback bei Fehler).

Schnittstelle eines Transforms (Go, umgesetzt mit S13a in `internal/transform`):

```go
type Transform interface {
    // Process liest die Batches von in, bis der Kanal geschlossen ist, und gibt Records
    // mit out.Emit weiter. Ein Fehler hält die ganze Pipeline an.
    Process(ctx context.Context, in <-chan Batch, out *Output) error
}

// Output: Emit(record) – blockiert bei vollen Puffern (Backpressure), meldet den Abbruch;
// Logf(level, …) – Meldung ins Lauf-Log.
```

- **Mehrere Eingänge** eines Transforms werden zu einem Strom gemischt (Reihenfolge zwischen den Zweigen nicht
  festgelegt); **mehrere Ausgänge** bekommen jeden Record (`copy`), alle außer dem letzten als Kopie, damit Zweige sich
  nicht gegenseitig verändern. Mit `distribution: roundRobin` (bis R5b `distribute`) bekommen die Daten-Links die Records reihum (Fehler-Links
  und `EmitTo` bleiben davon unberührt).
- **Kopien** (`copies: n`): n Goroutinen mit je einer eigenen Instanz des Transforms lesen aus demselben Eingang und
  schreiben in dieselben Links; die Reihenfolge der Records ist danach nicht mehr festgelegt. Zähler und Ereignisse
  gelten für den Transform als Ganzes, Log-Meldungen schreibt jede Kopie selbst. Schlägt eine Kopie fehl, bricht die
  Pipeline ab. Erlaubt nur, wo die Definition es zulässt (`Parallel`).
- **Reihenfolge** (Zusage): Alle Transforms arbeiten gleichzeitig, aber jeder Link ist eine Warteschlange. Auf einem Weg
  ohne zusammengeführte Links und ohne `copies` kommen die Records deshalb in der Reihenfolge an, in der sie
  weitergegeben wurden – auch in jedem Zweig nach einer Verzweigung, nach `core.filter` und `core.switch` und mit
  `distribution: roundRobin` je Link. **Nicht festgelegt** ist sie nach dem Zusammenführen mehrerer Links in einen
  Transform (innerhalb eines Zweigs bleibt sie) und nach einem Transform mit `copies`. Transforms wie `core.sort` und
  `core.group-by` legen ihre Reihenfolge selbst fest; Transforms aus Plugins bestimmen, was sie ausgeben. Wer die
  ursprüngliche Reihenfolge nach dem Zusammenführen braucht, nummeriert davor mit `core.sequence` und sortiert danach
  mit `core.sort`.
- Batches zu 500 Records, Puffer je Link 10.000 Records; je Pipeline änderbar mit `settings.batchSize` und
  `settings.bufferSize` (S17c).
- Hört ein Transform vor dem Ende seiner Eingabe auf zu lesen, verwirft die Engine den Rest, damit die Transforms davor
  fertig werden. Eine Panik in einem Transform wird zum Fehler der Pipeline.
- **Zähler** je Transform: gelesen, geschrieben (Ereignis `transform.finished`, Ergebnis des Laufs).
- **Schema und Werttypen** (S14, ADR 0007 mit Nachtrag): Transforms können `Init(ic) → Schema` umsetzen; die Engine
  leitet die Schemas vor dem Lauf durch den Graphen ab, prüft verwendete Felder (`ic.Use`) und meldet Tippfehler mit
  Datei, Zeile und Spalte – als Fehler bei geschlossenem, als Warnung bei offenem Schema. `Process` bleibt unverändert;
  einfache Transforms wie `core.filter` (S16a) kommen mit einer Schleife in `Process` aus. Eigene Basistypen
  (`RowMapper`, `RowFilter`) werden erst eingeführt, wenn sich das Muster in mehreren Transforms wiederholt.
- **Ausdrücke je Datensatz** (S16a, ADR 0006): `record` und die Werte des Laufs (`vars`, `params`, `env`, `run`,
  seit S78 `transform` mit `id` und `type` des eigenen Transforms);
  Dezimalzahlen exakt, Rechnen mit `null` ergibt `null`, Größenvergleiche mit `null` sind `false`.

**Sammeln oder strömen** – zwei Arten, Datensätze an eine andere Pipeline zu geben:

- **Sammeln im Speicher** (Action `core.run-pipeline` mit `rows`, S24a): Der Workflow übergibt alle Datensätze auf
  einmal, die Pipeline liest sie mit `core.from-result`, sammelt das Ergebnis in `core.to-result` und gibt es erst am
  Ende als `output.rows` zurück. Alles liegt gleichzeitig im Speicher (50.000 Datensätze zu je 2 KB: rund 100 MB, hinein
  und heraus); daher die Grenze `maxRecords` (Standard 100.000). Gut für einige tausend Datensätze, nicht für Millionen.
- **Strömen mit Backpressure** (Transform `core.run-pipeline`, „Mapping“, seit S56, [ADR 0021](adr/0021-unter-pipelines.md)):
  Die Unter-Pipeline sitzt wie ein Rohrstück mitten in der Pipeline; die Datensätze fließen in Batches durch die
  Puffer fester Größe, wie zwischen zwei Transforms. Im Speicher liegt immer nur ein kleiner Ausschnitt, gleich ob
  1.000 oder 10 Millionen Datensätze durchlaufen.
- **Backpressure** (Gegendruck) heißt: Ist ein Baustein weiter hinten langsamer, laufen die Puffer vor ihm voll, und
  der Baustein davor wartet, bis wieder Platz ist – der Rückstau reicht bis zum Anfang, `csv.input` pausiert also mit
  dem Lesen, statt die Datei in den Speicher zu laden. Beispiel: 2 Millionen Zeilen gehen durch die Unter-Pipeline
  „Adresse bereinigen“ in `db.table-output`; schreibt die Datenbank langsam, staut es sich bis zum Lesen der Datei
  zurück, der Speicherbedarf bleibt klein und gleich, nichts geht verloren.

### 6.3 Datenvorschau & Debugging (Editor)

- **Preview**: Pipeline bis zu einem gewählten Transform mit `limit: 100` ausführen, Records je Link anzeigen (Tabelle + JSON).
- **Sampling im Lauf**: Bei jedem Lauf werden die ersten N Records pro Link gespeichert (abschaltbar) → nachträgliche Fehlersuche.
- **Breakpoints** (Phase 2): Pause bei Bedingung, z. B. `{{ record.kdnr == 4711 }}`.
- **Daten je Schritt im Workflow** (seit E23a, Editor mit E23b): Für den letzten im Editor gestarteten Lauf hält der
  Server je Schritt Input (`with:` nach Variablen und Ausdrücken, mit Quelle; Secret-Felder als Referenz), aufgelöste
  Connection, Output bzw. Fehler, Versuche und die Einträge von `forEach` – nur im Speicher, je Ausführung bzw. Eintrag
  bis 1 MB, je Lauf bis 20 MB, darüber gekürzt; bekannte Secret-Werte maskiert wie im Log. Nicht für Trigger, CLI und
  Dienst, nie in der Run-Historie ([ADR 0026](adr/0026-run-historie.md#nachtrag-zusammengefasst-2026-11-29), Nachtrag, Punkt „Daten je Schritt nur im Speicher“ (E23a); API in `docs/dev/API.md`).
  Seit E23d1 (Editor mit E23d2) dazu je Link das Ergebnis der letzten Auswertung – gefolgt, nicht gefolgt oder nicht
  ausgewertet, mit Grund (Status der Quelle, Wert von `when`, Fehler, Quelle übersprungen, Join abgelaufen, Lauf
  beendet) und bei Ausdrücken den Werten ihrer Teile (Operanden von `&&`/`||`/`!` und ihre Pfade, höchstens 10, Werte
  bis 200 Zeichen) – sowie je Ausführung eines Schritts der Link, der sie gestartet hat. Gleiche Regeln wie die
  Daten je Schritt; Läufe ohne Editor werten nichts zusätzlich aus. Der Editor (E23d2) zeigt die Ergebnisse an den
  Links (Linienform und Zeichen, Karte mit den Werten), im Tab „Data“ für übersprungene Schritte und Joins; für Läufe
  aus der Historie leitet er sie aus dem Status der Schritte ab, ohne Werte.
- **Ausdrücke ausprobieren** (seit E25a, Editor mit E25b; Mockup E25): Der Server wertet einen Wert mit `{{ … }}` für
  den Ausdruckseditor aus, ohne Lauf – mit dem Kontext des Felds im letzten Lauf aus dem Editor (so, wie die Engine
  ihn sah: `params`, `vars`, `run`, `results` nur der Schritte davor, `result` der Quelle, `row` eines Eintrags von
  `forEach`) oder mit Daten des Editors (eigene Daten, ein `record` der Vorschau). Antwort: Wert mit Typ, Teile wie
  auf der Karte eines Links (für Felder dazu jedes `{{ … }}`, Bedingung und Zweig von `?:`, verschachtelte Aufrufe),
  Fehler mit Zeile, Spalte und Vorschlag eines ähnlichen Schlüssels, Hinweise auf gekürzte Daten. `${secret:…}` wird
  nie aufgelöst, `env` ist leer (außer in eigenen Daten), nichts wird behalten oder geloggt; Grenzen für Größe,
  Zeit (1 s) und gleichzeitige Auswertungen ([ADR 0006](adr/0006-ausdruckssprache.md), Nachtrag E25a).
- **Teilausführung im Workflow**: „Ab hier ausführen“ (optional mit Ergebnissen des letzten Laufs) und „Nur diese Action ausführen“ (s. [ADR 0008](adr/0008-ausfuehrungsvarianten.md)).

### 6.4 Run-Queue & Ressourcen

- Globales Limit gleichzeitiger Runs (`settings.maxConcurrentRuns` in `project.yaml`), zusätzlich pro Workflow
  (`settings.maxConcurrentRuns`). Seit S37 wird ein Start über dem Limit abgelehnt (Editor/API: `429`, Trigger: Meldung
  im Server-Log); eine Warteschlange, die ihn später startet, steht im Backlog.
  Fehler-Workflows (6.5) zählen nicht mit und werden nicht abgelehnt.
- Prioritäten (manuell > HTTP-Trigger > zeitgesteuerte Trigger) – mit der Run-Queue (Backlog).
- Graceful Shutdown: Dienst-Stopp wartet konfigurierbar auf laufende Runs (`--stop-timeout`, beim Dienst Standard 30 s,
  bei `runnel serve` 0), startet in der Zeit keine neuen und bricht danach ab – Status `cancelled` (seit S41; Fortsetzen
  abgebrochener Runs folgt mit der Run-Historie).

### 6.5 Fehler-Workflow

Festgelegt in [ADR 0027](adr/0027-fehler-workflow.md) (seit S72a): `settings.onError` in `project.yaml` nennt einen
Workflow des Projekts über seinen Namen (fest, ohne `${…}` und `{{ … }}`; bis ADR 0032 ein Pfad), der nach jedem fehlgeschlagenen Lauf startet; ein Workflow oder eine
Pipeline kann unter `settings.onError` einen anderen nennen oder mit `none` abschalten.

```yaml
# project.yaml
settings:
  onError: fehler-melden     # Name des Workflows
```

- **Wann:** Ein Lauf aus einem Trigger, dem Dienst oder `runnel run` endet mit `failed` – auch, wenn er schon vor dem
  Start scheitert (z. B. fehlendes Secret oder Parameter), sobald die Datei bekannt ist. Nicht bei `cancelled`, nicht
  für Läufe aus dem Editor (auch nicht „Run“ eines Triggers), nicht für Unterläufe (`core.run-workflow`,
  `core.run-pipeline`; deren Fehler meldet der Aufrufer) und nie für einen Fehler-Lauf selbst. Ein Start über
  `settings.maxConcurrentRuns` und das Beenden des Servers lösen ihn nicht aus.
- **Parameter:** Nur die, die der Fehler-Workflow deklariert: `FAILED_RUN` (leer, wenn der Lauf nicht startete),
  `FAILED_PATH`, `FAILED_NAME`, `FAILED_ACTION` (erste fehlgeschlagene Action bzw. Transform), `FAILED_ERROR` (maskiert),
  `FAILED_TRIGGER`, `FAILED_STARTED`, `FAILED_FINISHED` (RFC 3339). Er läuft im Environment des fehlgeschlagenen Laufs;
  dessen Parameter gehen nicht über.
  Seit S74c sieht er den fehlgeschlagenen Lauf auch als `trigger.run` in Ausdrücken (ohne `outputs`; ADR 0035).
- **Server und Dienst:** höchstens ein Fehler-Lauf gleichzeitig, bis zu 20 Fehler warten; weitere werden mit der
  Warnung `on-error queue full: …` im Server-Log verworfen. Beim Beenden läuft ein laufender Fehler-Lauf wie andere
  Läufe zu Ende (`--stop-timeout`), wartende werden verworfen und im Log genannt. `settings.maxConcurrentRuns` zählt
  Fehler-Läufe nicht.
- **`runnel run`:** Der Fehler-Workflow läuft danach synchron im selben Prozess (stderr: `on error: started …` und das
  Ergebnis); der Exit-Code bleibt der des Laufs. `--no-on-error` schaltet ihn ab.
- **Historie:** Auslöser `error`, Eltern-Lauf (`parent`, Spalte `parent_id`) ist der fehlgeschlagene Lauf.
- **Prüfung:** `validate` und der Editor melden an `settings.onError`: unbekannter Name (mit Vorschlag, z. B. „… is a pipeline“), ein Pfad statt eines Namens, weitere
  Pflichtparameter, `FAILED_*` mit anderem Typ als `string`; ein Workflow, der sich selbst nennt, bekommt eine
  Warnung (dort gilt dann die Einstellung des Projekts).
- **Editor (S72b):** Feld „On error“ im Formular von `project.yaml` und in den Einstellungen von Workflow und Pipeline
  (Auswahl der Workflows des Projekts, dazu „Project default“ bzw. „None“). Die Liste der Läufe verbindet beide Läufe:
  am Fehler-Lauf „for run …“, am fehlgeschlagenen „reported by …“; der Trigger-Filter kennt „Error workflow“.
- **Beispiel:** `examples/hello/workflows/on-error.workflow.yaml` schreibt Datei, Lauf und Fehler ins Log und zeigt im
  Kommentar, wie `mail.send` eine Mail schickt.

---

## 7. Erweiterbarkeit (Plugins)

Drei Stufen – von einfach bis mächtig:

### 7.1 Stufe 1: Skript-Actions/-Transforms (JavaScript, eingebettet)

Regeln: [ADR 0028](adr/0028-javascript-core-script.md).

- Action `core.script` (Workflow, seit S73a) und Transform `core.script` (Pipeline, seit S73b) führen JS in **goja** aus
  (`internal/script`). JavaScript gibt es nur hier; `{{ … }}`-Ausdrücke nutzen `expr-lang`
  ([ADR 0006](adr/0006-ausdruckssprache.md)). Faustregel: Ausdrücke für Werte und Bedingungen, `core.script` für
  Logik über mehrere Schritte (Schleifen, Zwischenwerte, verschachteltes JSON umbauen).
- Action: Code aus `script` oder aus einer `.js`-Datei (`file`, relativ zum Projekt). Der Code ist der Rumpf einer
  Funktion: Werte kommen nur über `params` hinein (mit `${…}` und `{{ … }}`; ein eigener Wert darf `${secret:…}` sein
  und wird in Log, Fehlern und Ergebnis maskiert), `return` liefert `result.output`, `console.log`/`warn`/`error`
  schreiben ins Log des Laufs, eine Exception lässt die Action fehlschlagen (Meldung mit Zeile im Skript).
  Im Code sind `${…}` und `{{ … }}` nur Text (z. B. Template-Literale) und werden weder ersetzt noch geprüft.
- Transform: derselbe Code (`script` oder `file`) läuft **je Datensatz** mit `record` (Felder in ihrer Reihenfolge)
  und `params` (nur `${…}`, ein eigener Wert darf `${secret:…}` sein). Rückgabe: ein Objekt ist der neue Datensatz
  (Felder in der Reihenfolge des Objekts), eine Liste von Objekten mehrere, `null`/`undefined` keiner. Eine Exception
  oder eine Überschreitung von `maxRecordTime` (Standard 1 s) schickt den Datensatz unverändert auf den Fehler-Link
  (`record 3: script, line 2: …`), ohne Fehler-Link endet die Pipeline. `init` läuft einmal vor dem ersten Datensatz
  auf oberster Ebene (seine Variablen und Funktionen sehen `script` und `end`), `end` nach dem letzten und darf weitere
  Datensätze zurückgeben (z. B. Summen); beide begrenzt `timeout` (Standard 1 min je Teil, seit R5b), darüber endet
  die Pipeline. `fields: [{ name, type }]` wandelt die Werte in die Typen um (wie
  `core.convert`) und ergibt ein geschlossenes Schema; nicht aufgeführte Eigenschaften entfallen mit einer Warnung.
  Ohne `fields` folgen die Typen den Werten (ganze Zahl → `int`, `Date` → `datetime`, `Uint8Array` → `binary`, Objekt
  oder Liste → `json`), das Schema ist offen. `copies` ist erlaubt, je Kopie eine eigene Laufzeit (globale Variablen
  gelten je Kopie). Beispiel `examples/pipelines/pipelines/script.pipeline.yaml`.
- Editor (seit S73c): Code-Feld mit JavaScript-Hervorhebung, Zeilennummern und Vorschlägen für `record` (Felder des
  eingehenden Schemas), `params` (Schlüssel aus `params`), `console` und `require('./scripts/…')`; Syntaxfehler meldet
  schon die Prüfung (`runnel validate`, Editor) am Feld und an der Zeile.
- Werte: Text, Zahlen, Boolean, Listen und Objekte wie in JSON; `decimal` und `date` kommen als Text (`"12.50"`),
  ganze Zahlen über ±2^53 als `BigInt`, Zeitpunkte als `Date`. Ganze Zahlen kommen als `int` zurück, andere als `float`.
- Sandbox: kein Zugriff auf Dateisystem, Netzwerk, Prozesse und Umgebungsvariablen; `http`/`fs` im Skript gibt es in
  dieser Fassung nicht (ADR 0028). Zeitlimit der Action über ihr Feld `timeout` (Standard 1 min, seit R5b) und das
  `timeout` der Action im Workflow, Abbruch des Laufs unterbricht das Skript sofort; höchstens 1.000 Zeilen `console.*` je Ausführung der Action bzw. je Lauf des Transforms (je Zeile 8 KB),
  Rückgabewert höchstens 16 MiB als JSON.
  Speicher lässt sich nicht hart begrenzen.
- Wiederverwendbare Skripte in `scripts/` werden über `require('./scripts/utils.js')` geladen: nur `.js`-Dateien in
  `scripts/` des Projekts (Pfad relativ zum Projekt, kein `..`, keine Links aus `scripts/` heraus, keine npm-Module),
  jedes Modul einmal je Ausführung.

### 7.2 Stufe 2: PowerShell / Shell

- Regeln für beide (ohne Shell, Timeout mit Prozessbaum, Grenzen, Secrets nur in `env`): [ADR 0023](adr/0023-programme-powershell.md); `shell.run` startet Programme mit einer Argumentliste (seit S60).
- `shell.powershell` (seit S61) mit Übergabe von Werten als benannte Parameter (`params`, mit Typen) und Rückgabe von JSON (`ConvertTo-Json`) als Action-Ergebnis (`format: json` → `output.value`, seit R5b; vorher `json: true` → `output.json`); das Skript selbst enthält keine `${…}`/`{{ … }}`.
- Output beider: `exitCode`, `stdout`, `stderr`, `truncated` und `durationMs` (Laufzeit in Millisekunden, seit R5b; vorher `duration` als Text).
- Bevorzugt `pwsh.exe` (PowerShell 7), Fallback `powershell.exe` (5.1); wählbar mit `edition`.
- In Pipelines: Transform `shell.powershell` – Records als NDJSON über stdin/stdout.

### 7.3 Stufe 3: Externe Plugins (beliebige Sprache)

Go-eigene Plugins (`plugin`-Paket) funktionieren unter Windows nicht – deshalb ein **prozessbasiertes Protokoll**
([ADR 0019](adr/0019-plugin-protokoll.md)); `hashicorp/go-plugin` wird bewusst nicht verwendet (Lizenz, Port unter
Windows, gRPC für andere Sprachen).

- Plugin = Ordner `<name>` im Projekt mit `<name>.plugin.yaml` (`kind: Plugin`) und ausführbarer Datei; der Ordner
  liegt an beliebiger Stelle (Vorschlag `plugins/<name>/`, ADR 0032), was darin liegt, zählt nicht als Baustein des
  Projekts. Plugins gibt es nur im Projekt.
- Jedes Plugin hat **einen eigenen Namensraum** (`namespace:`) und bietet nur Typen darin an; die Namensräume der
  eingebauten Bausteine sind reserviert ([ADR 0013](adr/0013-typnamen-namensraeume.md)). Welche Typen es anbietet,
  meldet es mit `describe`.
- Kommunikation: **JSON-RPC 2.0 über stdin/stdout** (eine Nachricht je Zeile), Logs über stderr; Handshake mit
  Protokollversion (`initialize`).
- Methoden:
  - `describe` → Descriptoren der Actions/Transforms inkl. JSON-Schema der Eigenschaften (Kap. 7.4)
  - `action.execute` → einmaliger Aufruf, `outputs` zurück
  - `transform.open` / `transform.batch` / `transform.end`, vom Plugin `transform.emit` / `transform.closed` →
    Streaming von Record-Batches; Feldkopf einmal, Records als Arrays, Flusssteuerung über Kredite (`$/ack`)
- **Ein Prozess je Plugin und Lauf**; unter Windows in einem Job Object, damit beim Abbruch auch Kindprozesse enden.
  Absturz eines Plugins lässt die Bausteine scheitern, nicht den Server.
- Plugins nutzen **keine Dienste des Hosts**: Variablen, Ausdrücke und Secrets löst der Host vorher in der `config` auf.
- **Freigabe je Projekt:** Ein Plugin startet erst, wenn es auf dem Rechner für das Projekt freigegeben ist
  (`runnel plugins trust`, Hash über den Plugin-Ordner, gespeichert außerhalb des Projekts). Ein fremdes Projekt führt
  so beim Prüfen oder Öffnen keinen Code aus ([ADR 0019](adr/0019-plugin-protokoll.md), Nachtrag).
- Weitere Ausgänge wie bei `core.switch` (Ziel-IDs in der `config`), optional `transform.init` für das Schema und
  `transform.detectFields`; Arbeitsverzeichnis des Plugins ist der Projektordner.
- Connections eingebauter Typen stehen aufgelöst in der `config`; Plugins können eigene Connection-Typen anbieten
  (S49c). Secrets, die ein Plugin bekommt, maskiert der Host in allem, was zurückkommt.
- Actions freigegebener Plugins stehen seit S49b2 in Workflows und in der Palette bereit; nicht freigegebene meldet die
  Prüfung an der Action. Connection-Typen der Plugins (S49c) prüft Runnel gegen ihr Schema, das Formular zeigt ihre
  Felder, `connection.test` testet sie. Transforms der Plugins (S50a) laufen als Strom mit Krediten in Pipelines; mit `transform.init` kennt die
  Prüfung ihre Felder, mit `transform.detectFields` bieten sie „Felder ermitteln“ (S50b).
- Protokoll ab `protocolVersion: 1`, Änderungen darin nur additiv; `executable` je Betriebssystem; ein Plugin
  bearbeitet ohne Angabe von `concurrency` eine Anfrage nach der anderen.
- `requires: ">=1.2"` in `<name>.plugin.yaml` nennt die älteste Version von Runnel, mit der das Plugin läuft; eine ältere
  lädt es nicht (S88, [ADR 0029](adr/0029-stabilitaet-versionen.md), Nachtrag).
- SDKs in eigenen Repositorys: Go (Referenz, `runnelhq/sdk-go`, S51: Actions, Connection-Typen und Transforms), später Python, C#/.NET, Rust, Node – jeweils dünne Wrapper;
  verbindlich ist die Beschreibung des Protokolls in `docs/dev/PLUGINS.md`.

```yaml
# plugins/sap-rfc/sap-rfc.plugin.yaml – Name sap-rfc (= Ordner)
kind: Plugin
apiVersion: runnel/v1
version: 1.0.0
namespace: sap
executable: sap-rfc-plugin.exe
requires: ">=1.0"   # optional
```

### 7.4 Registry & UI-Integration

Alle Bausteine (eingebaut, JS, extern) beschreiben sich über denselben **Descriptor**
([ADR 0014](adr/0014-action-descriptor-schema.md)):

```json
{
  "type": "http.request",
  "kind": "transform",
  "category": "network",
  "label": "HTTP Request",
  "description": "Sends an HTTP request for each record",
  "schema": { "$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "properties": { "...": {} } },
  "example": "url: https://api.example.com/customers/{{ record.id }}",
  "recordErrors": true,
  "parallel": true
}
```

`type` bis `schema` gibt es seit E1 (`runnel catalog --json`); `example` (Hilfe im Panel, E14b), bei Transforms
`recordErrors` (Fehler-Link erlaubt), `parallel` (`copies` erlaubt) und `detectFields` (S46) sind optional. Seit E15b
beschreiben `outputs` (Teile von `result.output` bzw. gesetzte Felder), `records` (nur Transforms: weitergegebene
Datensätze und Links), `errors` und `limits` Ergebnis, Fehlerverhalten und Grenzen ([ADR 0014](adr/0014-action-descriptor-schema.md)); der Editor zeigt sie seit E15d1 in der Hilfe je Baustein. Es gibt
**keine Ports**: Pipeline-Links sind Daten- oder Fehler-Links, weitere Ausgänge nennen Felder mit
`format: runnel-target` (wie `to:` bei `core.switch`, [ADR 0021](adr/0021-unter-pipelines.md)). Eigene Icons von
Plugins kommen erst als SVG-Pfaddaten (höchstens 4 KB, ADR 0019 Nachtrag); bis dahin zeigt der Editor das allgemeine Symbol. Eingebaute Bausteine erzeugen `schema` aus ihrem Konfigurations-Struct (Tags `json`, `doc`,
`schema`), Plugins liefern es fertig mit.

Der Editor rendert Palette und Eigenschaftsdialog **vollständig aus dem Descriptor** – neue Plugins brauchen keinen Frontend-Code.

**Typnamen** haben die Form `<namensraum>.<name>`. Actions und Transforms haben getrennte Registries: Derselbe Name
kann als Action (in Workflows) und als Transform (in Pipelines) existieren, z. B. `http.request`. Ein Namensraum gehört
genau einem Anbieter – Runnel selbst, einem Plugin oder einer MCP-Connection (`mcp-<connection>`)
([ADR 0013](adr/0013-typnamen-namensraeume.md)).

### 7.5 Zusammengesetzte Actions (seit 1.1)

Eine Datei `<name>.action.yaml` (`kind: Action`) im Projekt ist eine eigene Action aus Kern-Bausteinen
([ADR 0034](adr/0034-zusammengesetzte-bausteine.md)): Der Kopf (`label`, `description`, `category`, `with` mit den
Feldern, `outputs`, `errors`, `example`) ist ihr Descriptor, der Inhalt (`actions`, `links`, `layout`) ein Workflow
ohne Parameter. Workflows des Projekts rufen sie als `project.<name>` auf; Palette, Reference und Formular im Editor,
`runnel catalog` und `runnel validate` behandeln sie wie eingebaute Actions. Innen stehen die Werte unter
`{{ with.<feld> }}`; `${…}`, `settings` (auch kein Fehler-Workflow) und `http.response` gibt es dort nicht. Workflows
und Pipelines des Projekts ruft ein Baustein wie gewohnt mit `core.run-workflow` bzw. `core.run-pipeline` auf (nur in
Bausteinen aus Plugins nicht erlaubt); eine Pipeline als Inhalt ist zurückgestellt (#612). Fehler eines Bausteins
meldet `runnel validate` in seiner Datei, ein Aufrufer bekommt einen Hinweis darauf. Ein fester Pfad außerhalb des
Projektordners ist im Projekt eine Warnung. Ein Baustein mit `internal: true` ist ein Hilfsteil: Nur andere Bausteine
dürfen ihn nutzen, Palette und `runnel catalog` zeigen ihn nicht. Beispiel: `examples/files/actions/archive-day.action.yaml`
mit dem internen Hilfsbaustein `day-folder.action.yaml`.

---

## 8. Sicherheit

| Thema | Lösung |
|---|---|
| Netzwerk | Server bindet standardmäßig nur an `127.0.0.1` und nimmt nur Anfragen an `localhost`/`127.0.0.1` ohne fremden `Origin` an (Schutz vor DNS-Rebinding und Anfragen fremder Webseiten). Für Netzzugriff auf den Editor später `--listen 0.0.0.0:7300` + TLS (S40b, Backlog). HTTP-Trigger haben einen eigenen Listener, im Netz nur mit TLS (seit S40a) |
| Authentifizierung | **Keine Benutzerverwaltung** ([ADR 0005](adr/0005-mehrbenutzerbetrieb.md)). Lokal-Modus ohne Zugangsschutz, deshalb bietet der Windows-Dienst den Editor nur mit `--editor` an (B1 des [Bedrohungsmodells](BEDROHUNGSMODELL.md)); im Netzmodus (S40b) ein gemeinsamer Zugangsschlüssel für den Server (+ TLS), gleichzeitig nutzbar als API-Token. HTTP-Trigger: Token je Trigger oder `auth: none` (seit S38a), HMAC-Signatur über den Body (seit S38d) |
| Mehrere Browser | Ein Server, beliebig viele Editoren; Konfliktschutz per ETag, Live-Hinweis bei Änderungen anderswo, Zusammenarbeit über Git |
| Secrets | Über Secret-Quellen ([ADR 0022](adr/0022-connections-secrets.md)): lokaler Store je Projekt außerhalb des Projektordners, verschlüsselt mit AES-256-GCM, Schlüssel aus `RUNNEL_MASTER_KEY` (seit S39d1), unter Windows ohne ihn seit S39d2 per **DPAPI** (Benutzer bzw. Rechner für den Dienst, dessen Ordner nur Administratoren, SYSTEM und das Konto des Dienstes lesen); ein gesetzter `RUNNEL_MASTER_KEY` hat auch unter Windows Vorrang, etwa für Umzug, portablen Betrieb oder CI, schützt aber schwächer als DPAPI); dazu Umgebungsvariablen und später Tresore. `${secret:…}` nur in Connections, Secret-Quellen und `secret`-Feldern; Pflege mit `runnel secret`, im Editor nur setzen und löschen, nie anzeigen (API seit S39g1: nur `local`, nicht beim Windows-Dienst, später im Netzbetrieb nur mit `--allow-secret-changes`) |
| Secrets im Log | Automatische Maskierung aller aufgelösten Secret-Werte in Logs, Fehlermeldungen, Vorschauen und Ergebnissen (exakter Wert, ab 4 Zeichen) |
| HTTP-Trigger | Eigener Listener, getrennt vom Editor (Standard nur lokal; im Netz nur mit TLS – eigenes oder selbst erzeugtes Zertifikat – oder ausdrücklich `--triggers-insecure`, seit S40a); je Trigger ein Token (`Authorization: Bearer`), eine HMAC-Signatur über den Body (seit S38d) oder ausdrücklich `auth: none`; Body-Limit, `maxConcurrentRuns` ([ADR 0018](adr/0018-http-trigger.md)) |
| Plugins | Start erst nach Freigabe je Projekt auf dem Rechner (`runnel plugins trust`, SHA-256 über den Plugin-Ordner, gespeichert außerhalb des Projekts; jede Änderung macht sie ungültig). Ohne Freigabe kein Code, auch nicht beim Prüfen oder Öffnen ([ADR 0019](adr/0019-plugin-protokoll.md), Nachtrag) |
| Datenbanken | Werte nur als Parameter (`@name`), Ausdrücke im SQL-Text sind ein Fehler; Bezeichner nur über geprüfte Felder; TLS mit Zertifikatsprüfung, Abschalten nur ausdrücklich mit Warnung ([ADR 0022](adr/0022-connections-secrets.md)) |
| Connections | Zugangsdaten einer HTTP-Connection nur an deren Host; SFTP nur mit bekanntem Hostschlüssel; FTPS nur mit vertrauenswürdigem Zertifikat oder dessen Fingerprint, TLS ab 1.2; Microsoft 365 (`m365`) Token nur an Microsoft Graph, Download- und Upload-Adressen ohne Token und nur mit https; FTP ohne TLS nur mit `insecure: true` und Warnung; „Test connection“ nur für gespeicherte Connections, 15 s |
| Skripte | `core.script`: JavaScript ohne Zugriff auf Dateien, Netz und Prozesse, mit Zeitlimit; keine harte Speichergrenze ([ADR 0028](adr/0028-javascript-core-script.md)). `shell.run`/`shell.powershell` ohne Freigabe-Schalter: wer Projektdateien schreiben darf, darf Programme starten ([ADR 0023](adr/0023-programme-powershell.md)) |
| Dienstkonto | Empfehlung: dedizierter Dienstbenutzer mit minimalen Rechten (bzw. gMSA in Domänen) |
| Audit | Dateiänderungen über den Editor, manuelle Starts und Abbrüche werden mit Client-Informationen (IP, Rechnername, User-Agent) protokolliert |

Nach Angriffsfläche geordnet, mit Befunden und Restrisiken: [Bedrohungsmodell](BEDROHUNGSMODELL.md).

---

## 9. Persistenz & Logging

### 9.1 Was liegt wo?

| Daten | Ort | Format |
|---|---|---|
| Workflows, Pipelines, Trigger, Connections, Secret-Quellen, Plugins | Projektordner | YAML (Git); Plugins mit ausführbarer Datei |
| Run-Historie: Läufe, Status je Action/Transform, Log (seit S26a, [ADR 0026](adr/0026-run-historie.md)) | `%ProgramData%\runnel\history\<projekt>-<hash>\runs.db` (Dienst) bzw. `%LOCALAPPDATA%\runnel\history\…` (`runnel serve`); anderer Ordner mit `--history-dir` | SQLite (WAL-Modus) |
| Zustand zwischen Läufen: Werte von `core.set-state` (seit S104a, [ADR 0036](adr/0036-zustand-zwischen-laeufen.md)) | `state.db` im selben Ordner wie die Run-Historie; entsteht mit dem ersten gespeicherten Wert | SQLite |
| Secrets (lokaler Store) | `%LOCALAPPDATA%\runnel\secrets\` (sonst `<Konfigurationsordner>/runnel/secrets/`) bzw. `%ProgramData%\runnel\secrets\` (Dienst, seit S39d2), eine JSON-Datei je Projekt, nie im Projekt, unter Windows dazu der mit DPAPI geschützte Schlüssel `key.dpapi` (ADR 0022, Nachtrag S39d) | Werte einzeln verschlüsselt (AES-256-GCM) |
| Dienst-Ereignisse | Windows-Ereignisanzeige (Anwendung) | Quelle = Dienstname (Standard `runnel`): Start, Stopp, Warnungen, Fehler (seit S41) |
| Server-Log des Dienstes | `%ProgramData%\runnel\logs\<dienst>.log` oder `--log-file` | Text oder JSON (`--log-format`, seit S71), Level mit `--log-level`; Rotation bei 10 MB (`--log-max-size`) nach `<dienst>.log.1` …, 5 alte Dateien (`--log-files`); je beendetem Lauf eine Zeile mit Lauf-ID, Pfad, Trigger, Status, Dauer, Fehler (seit S41, Optionen seit S71) |
| Freigaben der Plugins | `<Konfigurationsordner>\runnel\trusted-plugins.json` (Benutzer) bzw. `%ProgramData%\runnel\trust\plugins.json` (Dienst, nur Administratoren), nie im Projekt (ADR 0019, Nachtrag) | JSON |
| Selbst erzeugtes Zertifikat der HTTP-Trigger | `%ProgramData%\runnel\tls\` (Dienst) bzw. `%LOCALAPPDATA%\runnel\tls\` | `triggers.crt`, `triggers.key` (PEM, seit S40a) |

Standardpfade: `%ProgramData%\runnel\` (Dienst) bzw. `%LOCALAPPDATA%\runnel\` (Desktop) bzw. neben der exe (portabel).

### 9.2 Run-Historie (seit S26a)

Eine SQLite-Datei je Projekt im Datenordner, nie im Projektordner ([ADR 0026](adr/0026-run-historie.md)): Tabellen
`runs` (Lauf mit Pfad, Trigger, Status, Zeiten, Fehler, Hash der Datei, Lebenszeichen und dem Lauf als JSON, wie die
API ihn zeigt), `nodes` (Status je Action bzw. Transform) und `log` (höchstens 5.000 Zeilen je Lauf, je Zeile 8 KB).
Version in `PRAGMA user_version`, Migrationen nur vorwärts. Geschrieben wird in einer eigenen Goroutine, gesammelt in
Transaktionen; die Historie bremst und stoppt keinen Lauf, Schreibfehler stehen höchstens einmal je Minute im
Server-Log. Server, Dienst und CLI dürfen dieselbe Datei öffnen; ein Lauf ohne Lebenszeichen seit 2 Minuten gilt als
abgebrochen (`failed`, „runnel stopped while the run was running“). **Aufbewahrung (seit S26c):** `settings.history`
in `project.yaml` mit `keepDays` (Standard 30) und `maxRuns` (Standard 10.000 je Projekt); ältere bzw. überzählige
beendete Läufe entfernt der Server beim Start und danach stündlich, `runnel run` nach seinem Lauf, in kleinen
Transaktionen; laufende Läufe bleiben. `history: all|errors|none` gilt an allen Triggern. Samples (S45) folgen.

### 9.3 Observability

- **Zustand (seit S43a):** `GET /api/v1/health` am Server bzw. Dienst, wie die übrige API nur lokal (`127.0.0.1`,
  ohne Token), nicht auf dem Listener der HTTP-Trigger. Antwort `ok`, `degraded` (`200`) oder `fail` (`503`) mit
  Prüfungen und Grund je Prüfung: `fail`, wenn der Scheduler der Trigger nicht läuft oder die Run-Historie nicht
  schreibbar ist; `degraded`, wenn eine Trigger-Datei Fehler hat, der letzte Lauf eines aktiven Triggers fehlschlug,
  im Datenordner weniger als 1 GiB (auf kleinen Laufwerken 5 %) frei ist, der Projektordner mehr als 50.000 Dateien und
  Ordner enthält, der Listener der HTTP-Trigger nicht offen ist
  oder sein Zertifikat in weniger als 14 Tagen abläuft. Dazu Version, Laufzeit, Projekt, laufende Läufe, letzter
  fehlgeschlagener Lauf, Warteschlange der Fehler-Workflows, Größe der Historie, freier Platz. Die Antwort kommt aus
  dem Speicher, ohne Abfragen an die Datenbank. `runnel health` fragt sie ab und endet mit 0 `ok`, 1 `degraded`,
  2 `fail`, 3 nicht erreichbar – die Codes, die Monitoring-Plugins (Nagios, Checkmk, PRTG) erwarten
  ([API](dev/API.md#zustand-health)).
- **Metriken (seit S43b):** `GET /api/v1/metrics` (gleich auch `GET /metrics`, der Standardpfad von Prometheus) im
  Textformat 0.0.4 von Prometheus, von Hand geschrieben, ohne Client-Bibliothek; Schutz wie `/health`. Zähler und
  Histogramm der beendeten Läufe seit dem Start des Prozesses nach `status` und Art des Auslösers (`editor`, `cron`,
  `interval`, `file`, `http`, `after`, `error`, `other`), laufende Läufe, Scheduler, Trigger nach Zustand, Warteschlange der
  Fehler-Workflows, Historie, freier Platz, Listener und Ende des Zertifikats – aus denselben Quellen wie `/health`.
  Labels mit wenigen Werten: keine Pfade, keine Namen von Workflows oder Triggern, keine Parameter oder Secrets.
  Zählen am Ende eines Laufs mit atomaren Zählern ([API](dev/API.md#metriken-metrics)).
- Benachrichtigungen bei Fehlschlag: global konfigurierbarer „Error-Workflow“ (wie n8n), der bei jedem fehlgeschlagenen Run mit dessen Kontext gestartet wird.

---

## 10. API (Server-Modus)

REST unter `/api/v1`, JSON. Der Editor nutzt ausschließlich diese API – damit ist alles auch skriptbar.
Umgesetzte Endpunkte mit Statuscodes und Beispielen: [docs/dev/API.md](dev/API.md).

| Methode | Pfad | Zweck |
|---|---|---|
| GET | `/projects/current` · `/projects/current/tree` | Projekt (Name, Ordner) · Dateibaum des Projekts |
| GET/PUT/DELETE | `/files/{path}` | Workflow/Pipeline/Trigger lesen, speichern (mit ETag gegen Überschreiben) |
| POST | `/validate` | Definition prüfen (auch ungespeicherten Inhalt), Fehler mit Zeilen- und Knotenbezug (YAML-Pfad) |
| POST | `/workflows/edit` · `/pipelines/edit` | Änderung vom Canvas zeilengenau auf den YAML-Text anwenden (verschieben, löschen, anlegen, umbenennen, Links), Kommentare bleiben erhalten (seit E6a/E6b, Pipelines seit S25a) |
| GET | `/catalog` | Alle verfügbaren Actions/Transforms (Descriptors) |
| GET | `/schemas/{kind}` | JSON Schema einer Dateiart: `project`, `environment`, `trigger` (seit S58) |
| GET | `/variables` | Genutzte und definierte Variablen mit Fundstellen und Werten je Ebene (seit E18a) |
| GET | `/expressions` · `/version` | Wurzeln, Funktionen und Variablen für den Ausdruckseditor · Version des Servers |
| POST | `/expressions/eval` | Ausdruck ausprobieren: Wert, Typ, Teile und Fehler mit dem Kontext des letzten Laufs aus dem Editor oder mit eigenen Daten (seit E25a, intern) |
| GET | `/health` | Zustand für Monitoring: Scheduler, Trigger-Dateien, Läufe, Historie, Platz, Listener (seit S43a, `503` bei `fail`) |
| GET | `/metrics` | Metriken für Prometheus: Läufe nach Status und Auslöser, Dauer, Trigger, Historie, Platz, Listener (seit S43b; auch `/metrics` ohne Präfix) |
| POST | `/runs` | Run starten `{ path, environment, params }`; später `runConfig`, `startAt`, `only`, `reuseResultsFrom` |
| GET | `/runs?status=&path=&trigger=&before=&limit=` | Läufe: laufende aus dem Speicher, beendete aus der Run-Historie (seit S26a), Filter und Seiten (seit S26b) |
| GET | `/runs/{id}` | Details inkl. Knotenstatus und Log |
| POST | `/runs/{id}/cancel` · `/runs/{id}/resume` | Steuern (`resume` mit S29, Backlog) |
| GET | `/runs/{id}/steps` · `/runs/{id}/steps/{action}` | Daten je Schritt des letzten Laufs aus dem Editor (seit E23a) |
| GET | `/runs/{id}/links` | Ergebnis der Links im letzten Lauf aus dem Editor (seit E23d1) |
| POST | `/preview` | Pipeline-Vorschau bis Transform X (S44, `docs/dev/API.md`) |
| GET | `/secrets` | Namen der Secrets mit Änderungszeit und Ablauf, nie Werte (geplant, S39g) |
| PUT/DELETE | `/secrets/{name}` | Secret setzen bzw. löschen, Wert nie lesbar zurück (geplant, S39g; im Netzbetrieb standardmäßig aus) |
| POST | `/connections/{name}/test` | Gespeicherte Connection für ein Environment testen, Zeitgrenze 15 s, Meldung ohne Secret-Werte (geplant, S39c) |
| GET | `/triggers` | Trigger mit nächstem Zeitpunkt, letztem Ergebnis und Problemen (seit S37); ein-/ausschalten über die Datei (`enabled`) |
| ANY | Pfade der HTTP-Trigger | auf dem eigenen Listener der Trigger, nicht unter `/api/v1` ([ADR 0018](adr/0018-http-trigger.md)) |
| GET | `/events?since=&run=` | Live-Events als Server-Sent Events ([ADR 0016](adr/0016-live-events-sse.md)): `run.started`, `run.finished`, `action.waiting`, `action.started`, `action.finished`, `action.skipped`, `log`, `reset`; später Metriken und `file.changed` |

---

## 11. Editor – UX-Konzept

Die Oberfläche ist englisch ([ADR 0015](adr/0015-sprache-oberflaeche.md)).

```
┌────────────────────────────────────────────────────────────────────────────────┐
│ Runnel      Project: my-project ▾   Env: dev ▾            ▶ Run  ⏸  ⟲  💾     │
├───────────────┬──────────────────────────────────────────────┬─────────────────┤
│ Explorer      │                                              │ Properties      │
│ ▸ workflows   │    (Start)──▶[Wait for file]──✔──▶[Pipeline] │ HTTP Request    │
│ ▸ pipelines   │                    │✖           │✔           │ URL: ________   │
│ ▸ triggers    │                    ▼            ▼            │ Method: POST ▾  │
│ ▸ connections │              [Send mail]    [Archive]        │ Body: {{ … }}   │
│───────────────│                                              │ Retry: 3        │
│ Palette 🔍    │                                              │                 │
│ ▸ General     │                                              │                 │
│ ▸ Files       │                                              │                 │
│ ▸ Database    │                                              │                 │
│ ▸ Network     │                                              │                 │
├───────────────┴──────────────────────────────────────────────┴─────────────────┤
│ Logs │ Metrics │ Preview │ Problems │ History                                    │
│ 14:02:11 load        ✔  12,430 rows   1.8 s                                     │
└────────────────────────────────────────────────────────────────────────────────┘
```

Kernfunktionen:
- Drag & Drop aus der Palette, Links per Ziehen zwischen Ports, Link-Typ per Klick umschalten (✔/✖/∞/ƒ)
- Live-Status auf dem Canvas (Knotenfarbe, Zeilenzähler an Links)
- Inline-Validierung (rote Markierung am Knoten und am Feld im Panel „Properties“ + Tab „Problems“)
- Feld-Autovervollständigung: Der Editor kennt das Ausgabeschema jedes Transforms (aus `Init`) und schlägt Feldnamen vor
- Copy/Paste von Knoten als YAML (zwischen Instanzen und in Tickets/Chats teilbar)
- Tastatur-Shortcuts, Undo/Redo, Auto-Layout, Gruppierung/Notizen auf dem Canvas
- Dateiänderungen von außen (z. B. `git pull`) werden per `file.changed` erkannt und neu geladen

---

## 12. Mitgelieferte Bausteine (Zielumfang)

Actions und Transforms haben getrennte Typ-Namensräume ([ADR 0013](adr/0013-typnamen-namensraeume.md)); gleiche Namen
in beiden Listen (z. B. `http.request`, `core.log`) sind beabsichtigt.

### 12.1 Workflow-Actions

| Kategorie | Actions |
|---|---|
| Allgemein | Start, Erfolg, Abbruch, Warten, Dummy (`core.dummy` – Sammelpunkt für Zweige), Werte benennen (`core.set`, seit S133a; keine veränderlichen Variablen), Werte bis zum nächsten Lauf merken (`core.get-state`, `core.set-state`, seit S104a, [ADR 0036](adr/0036-zustand-zwischen-laeufen.md)), Bedingung prüfen (`core.check`, seit S10), Log schreiben, Schleife (ForEach über Liste/Dateien), Werte des Rechners (`system.info`, `system.disk`, `system.cpu`, `system.memory`, seit S97) |
| Ausführung | Pipeline ausführen, Workflow ausführen (jeweils mit `forEach`, seit S24b), JavaScript (`core.script`, seit S73a, [ADR 0028](adr/0028-javascript-core-script.md)), PowerShell (`shell.powershell`, seit S61), Programm starten (`shell.run`, seit S60, [ADR 0023](adr/0023-programme-powershell.md)) |
| Dateien | Existiert, Warten auf Datei, Kopieren, Verschieben, Löschen, Umbenennen, Ordner anlegen, Archiv packen/entpacken (ZIP, TAR, TAR.GZ), Dateiliste |
| Netzwerk | HTTP-Request (`http.request`, seit S10; mit `http`-Connection für Basis-Adresse und Anmeldung seit S63a, `Retry-After` seit S63b, Paginierung mit `paginate` seit S63c, Download als Datei mit `saveTo` seit S63d, mit `m365`-Connection an Microsoft Graph seit S94, Site und Bibliothek der Connection als `{{ connection.site }}` und `{{ connection.drive }}` seit S95), HTTP-Antwort (`http.response`, seit S38b1), Dateitransfer SFTP/FTPS/FTP (`transfer.*`, Protokoll in der Connection: `transfer.upload`, `transfer.download` und `transfer.list` über eine `sftp`-Connection seit S57a, `transfer.delete`, `transfer.move`, `transfer.mkdir`, `transfer.exists` und `transfer.wait` seit S57b, über `ftps`- und `ftp`-Connections seit S57c, über `m365`-Connections für SharePoint Online und OneDrive seit S92, über `smb`-Connections für Windows-Freigaben mit eigener Anmeldung seit S90, über `s3`-Connections für Buckets bei AWS und S3-kompatiblen Speichern seit S87, über `webdav`-Connections für Nextcloud, ownCloud und andere WebDAV-Server seit S91, über `local`-Connections mit einem Ordner anstelle eines Servers seit S155), Mail senden (`mail.send`, seit S62a: über eine `smtp`-Connection, Text und HTML, Anhänge; über eine `m365`-Connection mit Microsoft Graph bis 3 MB seit S93), Mails eines Postfachs auflisten (`mail.list` über eine `imap`-Connection, seit S101a2) und ihre Anhänge speichern (`mail.save-attachments`, seit S101b1), Mails markieren und verschieben (`mail.mark`, `mail.move`, seit S101b2), Inhalt einer Mail als Text und HTML (`mail.read`, seit S101d), alle fünf auch über `m365` (seit S101c) |
| Datenbank | SQL ausführen (`db.execute`, seit S20a: über eine Connection, Werte nur als `@name`), Abfrage in den Workflow (`db.query`, seit S59: Zeilen, Anzahl, erster Wert – deckt auch „Tabelle existiert“ und „Zeilen zählen“ ab) |

**Datei-Actions (umgesetzt mit S09):** `file.exists`, `file.wait`, `file.copy`, `file.move`, `file.delete`,
`file.mkdir`, `file.list`, seit S66 `file.read` (kleine Textdatei mit `format` als Text, Zeilen oder JSON-Wert in den Workflow,
`maxSize` 10 MB, Kodierung wie `csv.input`) und `file.write` (Text oder Wert als JSON; `replace` über eine temporäre
Datei, `append`, `fail`; Kodierung mit oder ohne BOM, Windows-1252, UTF-16; Zeilenenden); Umbenennen ist `file.move` mit neuem Dateinamen als Ziel. Packen und Entpacken übernehmen
seit S54 die Archiv-Actions (siehe unten).

- **Pfade:** Platzhalter `*`, `?` und `[abc]` sind im letzten Teil des Pfads erlaubt (`C:\in\*.csv`); unter Windows
  ohne Unterscheidung von Groß- und Kleinschreibung wie im Explorer. UNC-Pfade (`\\server\share\…`) funktionieren wie
  lokale; relative Pfade beziehen sich auf den Projektordner ([ADR 0020](adr/0020-relative-pfade.md)); Ergebnisse nennen den
  absoluten Pfad.
- **Ziel bei Kopieren/Verschieben:** Bei Platzhaltern, einem Ziel mit `\` am Ende oder einem vorhandenen Ordner landen
  die Dateien im Ordner; eine einzelne Datei kann auch unter neuem Namen abgelegt werden. Fehlende Ordner werden
  angelegt.
- **Konflikte:** Vorhandene Dateien im Ziel: `ifExists: fail` (Standard), `replace` oder `skip` (die Datei bleibt, die
  Quelle wird nicht kopiert bzw. verschoben und steht nicht im Ergebnis; ADR 0025). Bei `fail` werden alle Ziele **vor**
  dem ersten Kopieren geprüft, damit ein Konflikt keinen halb erledigten Vorgang hinterlässt. Kopiert wird über eine temporäre
  Datei im Zielordner, der Änderungszeitpunkt bleibt erhalten; ein Abbruch des Laufs stoppt zwischen zwei Blöcken.
  Verschieben benennt innerhalb eines Laufwerks um, sonst kopiert es und löscht danach die Quelle.
- **Sicherheit beim Löschen:** Ordner nur mit `recursive: true` (sonst wird gar nichts gelöscht); nichts zu löschen ist kein Fehler (außer mit
  `ifMissing: fail`).
- **Ergebnis (`result.output`):** die gefundenen bzw. geschriebenen Pfade als Liste, bei `file.mkdir` der Pfad, bei
  `file.list` je Eintrag `path`, `name`, `size`, `modified` und `folder` – z. B.
  `{{ sum(map(results.list.output, .size)) }}`.
- **Warten:** `file.wait` prüft alle `interval` (Standard 5 s), gibt nach `maxWait` auf (Standard 1 h seit R5b, `0`:
  bis zum `timeout` der Action oder zum Ende des Laufs) und wartet mit `stableFor`, bis sich die Größe nicht mehr
  ändert (Datei fertig geschrieben).
- **Art der Einträge:** `file.exists` zählt mit `include: all` (Standard), `files` oder `folders` dieselben Einträge
  wie `file.list` (bis R5b `kind: any|file|folder`).

**HTTP-Request und Bedingung prüfen (umgesetzt mit S10):**

- **`http.request`** ruft eine Adresse mit `http://` oder `https://` auf (GET, POST, PUT, PATCH, DELETE, HEAD).
  `query` hängt Parameter kodiert an, `headers` setzt Header – Tokens kommen aus Variablen wie `${env:API_TOKEN}`,
  nie aus der Datei. `body`: ein Text geht als Text (als `application/json`, wenn er gültiges JSON ist), Maps und Listen
  gehen als JSON. Ergebnis: `status`, `headers` (Namen klein geschrieben) und `body`; eine JSON-Antwort wird zum Wert
  (`{{ results.fetch.output.body.items }}`), sonst bleibt sie Text. Status ab 400 lässt die Action scheitern, die
  Meldung nennt den Anfang der Antwort; mit `failOnError: false` steht der Status nur im Ergebnis.
- **Grenzen:** `timeout` je Anfrage (Standard 60 s; der `timeout` der Action begrenzt alle Versuche mit `retry`
  zusammen), `maxSize` für die Antwort (Standard 10 MB). Proxys kommen aus der Umgebung (`HTTPS_PROXY`), Zertifikate
  werden immer geprüft. Log und Fehlermeldungen nennen Methode, Host und Pfad, aber weder Query noch Header, da diese
  oft Schlüssel enthalten. Verbindungen über HTTP-Connections mit hinterlegten Zugangsdaten folgen mit den Connections.
- **`core.check`** scheitert mit `message`, wenn `condition` falsch ist, z. B. `{{ len(results.list.output) > 0 }}`.
  Anders als ein Bedingungs-Link endet damit die Action als Fehler: Der Fehler-Link meldet es, ohne einen endet der
  Workflow als fehlgeschlagen.
- **`core.set`** (seit S133a) benennt Werte für die folgenden Actions: `values` ist eine Liste wie die Outputs eines
  Workflows (`name`, `type`, `description`, `value`). Jeder Wert wird einmal ausgewertet, der Reihe nach, und in seinen
  Typ umgewandelt wie ein Parameter; der Wert eines Eintrags darf die Werte darüber nutzen
  (`{{ addDays(values.from, 30) }}`). Danach liest man sie als `{{ results.<id>.output.<name> }}`; einen unbekannten
  Namen meldet `runnel validate` mit Vorschlag. Bewusst keine veränderlichen Variablen: Ein Wert wird einmal gesetzt,
  parallele Zweige können sich nicht stören. Beispiel: `examples/expressions/workflows/monthly-report.workflow.yaml`. Im Editor (S133b) schlagen die Felder die Namen mit Typ vor.
- **`core.get-state` und `core.set-state`** (seit S104a, [ADR 0036](adr/0036-zustand-zwischen-laeufen.md)) merken einen
  Wert bis zum nächsten Lauf, z. B. bis zu welchem Zeitpunkt Datensätze geladen sind. Ein neuer Wert gilt erst, wenn der
  ganze Lauf erfolgreich war; scheitert er, bleibt der alte, und der nächste Lauf lädt dieselben Daten noch einmal.
  Schlüssel gelten im ganzen Projekt, je Environment getrennt. Tests und `runnel run --no-state` speichern nichts, Läufe
  aus dem Editor nur, wenn es im Run-Dialog so gewählt ist („State“: `Read only`, `Read and save`, `Start empty`; seit
  S104c1). Muster für inkrementelles Laden:
  1. alten Stand lesen, dann die obere Grenze festlegen (`MAX(…)`), **bevor** geladen wird;
  2. nur dazwischen laden (`> @since AND <= @until`) und mit `db.upsert` schreiben, weil Daten doppelt kommen können;
  3. `core.set-state` hinter den letzten Schritt setzen, der gelungen sein muss.

  Mehrere Werte liest und setzt eine Action mit der Liste `values` (seit S166), beim Lesen je Eintrag mit einem Namen:
  `values: [{ name: since, key: orders.changed, type: datetime }]` ergibt `{{ results.<id>.output.values.since }}`, dazu
  `found` und `updated` nach demselben Namen. Beim Setzen gelten alle Werte der Liste oder keiner.

  Mit einer Zeitgrenze können Zeilen fehlen, die erst später sichtbar werden (offene Transaktion, gleicher Zeitstempel,
  abweichende Uhr). Dagegen hilft eine Überlappung, z. B. `{{ addHours(results.since.output.value, -1) }}`, oder eine
  fortlaufende Nummer. Beispiel: `examples/database/workflows/sync-orders.workflow.yaml`.

**Archiv-Actions (umgesetzt mit S54):** `archive.create` packt Dateien und Ordner in ein Archiv, `archive.extract`
entpackt eines. Formate: ZIP, TAR und TAR.GZ; `format: auto` wählt nach der Endung (`.zip`, `.tar`, `.tar.gz`, `.tgz`),
beim Entpacken ohne bekannte Endung nach dem Inhalt. Der Namensraum heißt `archive` statt `zip`, damit weitere Formate
ohne neue Typnamen hinzukommen können ([ADR 0013](adr/0013-typnamen-namensraeume.md), Nachtrag).

- **Packen:** `source` wie bei den Datei-Actions (mit Platzhaltern); ein Ordner wird mit seinem Inhalt unter eigenem
  Namen gepackt, leere Ordner bleiben erhalten, Verknüpfungen und Geräte nicht (Warnung im Log). Geschrieben wird über
  eine temporäre Datei; ein vorhandenes Archiv wird erst ersetzt, wenn das neue fertig ist (`ifExists: replace`,
  Standard) oder der Lauf schlägt fehl (`fail`). Ergebnis: `path`, `count` (Zahl der Einträge; bis R5b `files`) und
  `size`.
- **Entpacken:** in den Ordner `target`, mit `pattern` nur passende Dateien (z. B. `*.csv`). Vorhandene Dateien:
  `ifExists: fail` (Standard, geprüft bevor etwas geschrieben wird), `replace` oder `skip`. Ergebnis: die entpackten
  Pfade als Liste. Änderungszeitpunkte bleiben erhalten. Dateinamen in ZIP-Archiven ohne UTF-8-Kennzeichen werden
  wie vom Windows-Explorer geschrieben als Codepage 437 gelesen.
- **Sicherheit beim Entpacken:** Archive kommen oft von außen. Einträge, die aus dem Zielordner hinausführen würden
  (`..`, absolute Pfade, Laufwerksbuchstaben, reservierte Namen unter Windows), brechen die Action ab, **bevor** etwas
  geschrieben wird („Zip Slip“). Verknüpfungen und besondere Dateien werden nicht entpackt. Grenzen: `maxSize`
  (Gesamtgröße der entpackten Dateien, Standard 1 GB; gegen „Zip-Bomben“, beim Schreiben erneut gezählt, da ein
  Archiv weniger angeben kann, als es enthält) und `maxFiles` (Einträge, Standard 10.000).

**Sub-Workflows (umgesetzt mit S11, [ADR 0017](adr/0017-sub-workflows.md)):** `core.run-workflow` ruft einen anderen
Workflow des Projekts auf und wartet auf sein Ende.

```yaml
- id: north
  type: core.run-workflow
  with:
    workflow: import-region      # Name des Workflows (ADR 0032), nicht der Pfad
    params:
      REGION: north
      ORDERS: "{{ params.LIMIT }}"
```

- Das Kind erhält nur die Werte aus `params` (nicht deklarierte sind ein Fehler) sowie die Variablen von Projekt und
  Environment; seine `outputs` sind `result.output` der Action, z. B. `{{ results.north.output.IMPORTED }}`.
- Scheitert das Kind, scheitert die Action; ein Abbruch bricht auch das Kind ab.
- Meldungen des Kinds erscheinen im Log der Action als `import-region/check: …`.
- Feste Aufrufe prüft schon `runnel validate` (Name, Parameter, Typen, Selbstaufruf); ein Pfad statt eines Namens ist
  ein Fehler mit Hinweis (`workflow "workflows/import.workflow.yaml" is a path; use the name: import`), ein unbekannter
  Name bekommt einen Vorschlag. Namen mit `${…}`/`{{ … }}` werden erst beim Lauf aufgelöst; ohne Projekt im Ordner der
  aufrufenden Datei. Für mehrere Aufrufe dient `forEach` (seit S24b); `runConfig:` folgt mit S42 (Backlog).
- **Ziele absichern (seit S25b):** Aufgerufen werden nur Workflows des Projekts über ihren Namen. Steht das Ziel erst
  beim Lauf fest (z. B. aus einem Parameter eines HTTP-Triggers), schränkt `allowedTargets: [import-*]` (Muster für
  Namen; ein Muster wie ein Pfad ist ein Fehler) es weiter ein; ohne meldet `runnel validate` eine Warnung.
  Gilt ebenso für `core.run-pipeline` ([ADR 0008](adr/0008-ausfuehrungsvarianten.md), Nachtrag S25b).

**Pipelines aus Workflows (umgesetzt mit S18):** `core.run-pipeline` ruft eine Pipeline des Projekts auf, mit denselben
Regeln wie `core.run-workflow` (nur `params`, Name statt Pfad, Log mit Präfix
`customers/<transform>: …`, Prüfung fester Aufrufe vorab, Abbruch bricht die Pipeline ab).

```yaml
- id: prepare
  type: core.run-pipeline
  with:
    pipeline: customers
    params:
      BATCH: ${BATCH}
```

- `result.output` sind die Zähler der Transforms: `output.transforms.<id>.read`, `.written`, `.errors`, dazu
  `output.errors` (alle Datensätze auf Fehler-Links), z. B. `{{ results.prepare.output.transforms.write.written }}` oder
  ein Link mit `when: "{{ results.prepare.output.errors > 0 }}"`.
- Datensätze auf Fehler-Links lassen die Action nicht scheitern; eine Pipeline, die abbricht, schon.
- **Datensätze hinein und heraus (S24a, [ADR 0008](adr/0008-ausfuehrungsvarianten.md), Nachtrag):** `records: "{{ … }}"` (bis R5b `rows`)
  gibt der Pipeline eine Liste mit (z. B. die Dateiliste von `file.list`), die `core.from-result` als Datensätze
  weitergibt; was `core.to-result` erreicht, kommt als `output.records` zurück (bis R5b `output.rows`; höchstens `maxRecords`, Standard 100.000).

**Wiederholung je Eintrag (umgesetzt mit S24b, [ADR 0008](adr/0008-ausfuehrungsvarianten.md), Nachtrag):** Jede
Action kann sich für jeden Eintrag einer Liste wiederholen – neben `retry` und `timeout`:

```yaml
- id: totals
  type: core.run-pipeline
  forEach: "{{ results.list.output }}"   # eine Liste aus einem Ausdruck
  parallel: 2                            # Einträge gleichzeitig, Standard 1 (höchstens 64)
  continueOnEntryError: true             # Standard false (bis R5a: stopOnError, umgekehrt)
  with:
    pipeline: total
    params:
      FILE: "{{ row.path }}"             # row = aktueller Eintrag
```

- `with` wird je Eintrag ausgewertet; `row` ist nur in Actions mit `forEach` erlaubt (sonst meldet `runnel validate`
  „unknown name row“). `retry` und `timeout` gelten je Eintrag; Log-Meldungen beginnen mit `[2/5] `.
- `result.output`: `items` (je Eintrag in Reihenfolge der Liste: `row`, `success`, `output`, `error`), `succeeded`,
  `failed`. Standardmäßig beendet der erste Fehler die übrigen Einträge und lässt die Action scheitern; mit
  `continueOnEntryError: true` laufen alle, die Action scheitert am Ende, wenn einer fehlschlug (je Fehler eine Warnung
  im Log). `stopOnError` (bis R5a) ist ein unbekanntes Feld.
- Eine leere Liste ist erfolgreich (`items` leer); ein Wert, der keine Liste ist, ist ein Fehler.

**Werte des Rechners (umgesetzt mit S97):** `system.info` (Name, System mit Version, Konto des Laufs, letzter Start),
`system.disk`, `system.cpu` und `system.memory` liefern den Stand im Moment des Laufs. Sie lesen nur, brauchen keine
Administratorrechte und laufen auch im Windows-Dienst.

- `system.disk` misst mit `path` ein Laufwerk, einen Ordner oder eine Freigabe (`\\server\share`, nur Windows). Ohne
  `path` stehen alle eingebauten Laufwerke in `output.drives`; `free`, `total` und `percentFree` sind dann die Summe.
  Ein nicht lesbares Laufwerk fehlt mit einer Warnung.
- `system.cpu` wartet `duration` (Standard 5 s, 100 ms bis 1 min) und gibt die mittlere Auslastung dieser Zeit aus.
- Prozentwerte haben eine Nachkommastelle. Was ein System nicht liefert, ist ein Fehler, nie 0.
- Grenzwerte prüft der Workflow (`core.check`, Bedingungen an Links), Änderungen erkennt er mit `core.get-state` und
  `core.set-state` (Beispiel `examples/monitoring`).

### 12.2 Pipeline-Transforms

| Kategorie | Transforms |
|---|---|
| Eingabe | CSV, Excel (`excel.input`, seit S67a), JSON/NDJSON, XML (`xml.input`, seit S68a), Fixed-Width, Tabelleneingabe (SQL, `db.table-input` seit S20b), REST-Eingabe (`http.input`, seit S108a, mit Paging), Zeilen generieren, Dateiliste (`file.list`, seit S55: wie die gleichnamige Action, je Eintrag ein Datensatz mit `path`, `name`, `extension`, `size`, `modified`, `folder`) |
| Transformation | Felder auswählen/umbenennen, Filter, Berechnen (Ausdruck), Wertzuordnung, Feld teilen, Typ konvertieren, String-Funktionen, Datum-Funktionen, JavaScript (`core.script`, seit S73b, Kap. 7.1), Konstante hinzufügen, Sequenz |
| Fluss | Switch/Case, Kopieren/Verteilen, Anhängen (Append), Dummy, Blockieren bis fertig |
| Ausführung | Mapping (`core.run-pipeline`: Datensätze strömen durch eine andere Pipeline, seit S56), Pipeline Executor, Workflow Executor ([ADR 0021](adr/0021-unter-pipelines.md)), In Ergebnis kopieren (`core.to-result`), Aus Ergebnis lesen (`core.from-result`) |
| Kombination | Stream-Lookup (`core.stream-lookup`, seit S23b1), DB-Lookup (`db.lookup`, seit S23a), HTTP-Lookup (`http.lookup`, seit S108b), Merge-Join (`core.merge-join`, inner/left/full, seit S23c), Sortieren, Gruppieren/Aggregieren, Duplikate entfernen, Pivot/Unpivot |
| Ausgabe | CSV, Excel (`excel.output`, seit S67b), JSON, XML (`xml.output`, seit S68b), Tabellenausgabe (`db.table-output`, seit S21), Insert/Update (`db.upsert`, seit S21), Löschen, REST-Ausgabe, HTTP-Antwort (`http.response`, seit S38c), Log |

Umgesetzt (Stand S16f): `core.generate-rows`, `core.dummy`, `core.log`, `core.filter`, `core.select-fields`,
`core.constant`, `core.convert`, `core.calculate`, `core.sequence`, `core.map-values`, `core.split-field`, `core.switch`, `core.sort`, `core.group-by`, `core.dedupe`,
`core.from-result`, `core.to-result`, `csv.input`, `csv.output`, `json.input`, `json.output` und `http.response`:

- **`core.sort`** sortiert stabil nach `fields: [{ name, descending, ignoreCase }]`; leere Werte zuletzt (auch absteigend),
  Zahlen exakt über `int`, `decimal` und `float` hinweg, Text nach Unicode-Codepunkten (Großbuchstaben zuerst) oder mit
  `ignoreCase`. Alle Werte eines Feldes müssen von einer Art sein (Zahl, Text, Wahrheitswert, Datum, Zeitpunkt); ein
  Datensatz mit anderer Art geht auf den Fehler-Link. Hält alle Datensätze im Speicher.
- **`core.group-by`** fasst Datensätze mit gleichen Werten in `groupBy` zu einem zusammen, in der Reihenfolge des ersten
  Auftretens (im Speicher, er wächst mit der Zahl der Gruppen). `aggregates: [{ name, function, field }]` mit `count`
  (ohne `field`: Datensätze, mit: Werte), `countDistinct`, `sum`, `avg`, `min`, `max`, `first`, `last`, `concat`
  (`separator`, Standard „, “). Leere Werte zählen nicht mit (wie SQL); `sum`/`avg` ohne Werte sind leer. `sum` bleibt
  bei ganzen Zahlen `int`, sonst exakt `decimal` (mit `float` dabei `float`); `avg` ganzer Zahlen ist `decimal`.
  Zahlen gruppieren über Typen hinweg (`1` = `1.0`). Ohne `groupBy` entsteht genau ein Datensatz, auch ohne Eingabe
  (`count` 0). Ein Wert, der nicht passt (Text in `sum`), geht auf den Fehler-Link und zählt in keiner Gruppe.
- **`core.dedupe`** gibt den ersten Datensatz jeder Kombination von Werten in `fields` weiter und verwirft die
  Wiederholungen (ohne `fields`: alle Felder, unabhängig von ihrer Reihenfolge); `ignoreCase` vergleicht Text ohne Groß-
  und Kleinschreibung. Gleichheit wie bei `core.group-by` (`1` = `1.0`, leere Werte sind gleich). Die Datensätze gehen
  sofort weiter; im Speicher bleiben nur die gesehenen Kombinationen (er wächst mit ihrer Zahl). Das Log nennt die
  entfernten Duplikate.

- **`core.switch`** gibt jeden Datensatz an genau einen Daten-Link weiter: `cases: [{ when: "{{ … }}", to: <id> }]` in
  Reihenfolge, der erste wahre Fall entscheidet, sonst `else` (wie bei `core.filter`; bis R5b `default`); ohne `else`
  werden die übrigen verworfen und im Log gezählt (`key-accounts 1, standard 1, dropped 1`). `runnel validate` prüft,
  dass zu jedem `to` und zu `else` ein
  Daten-Link führt (mit Vorschlag), und warnt bei Links, zu denen kein Fall führt. Lässt sich eine Bedingung nicht
  auswerten, geht der Datensatz auf den Fehler-Link.

- **`core.filter`** reicht die Datensätze weiter, für die `condition` wahr ist (`{{ record.betrag > 0 }}`, die
  Klammern dürfen fehlen); die anderen werden verworfen, das Log nennt die Anzahl. Mit `else: <id>` gehen sie statt dessen
  an diesen Transform (wie „Send false data to“ in Apache Hop; ein Daten-Link muss dorthin führen), die übrigen an alle
  anderen Daten-Links. Lässt sich die Bedingung nicht auswerten, geht der Datensatz auf den Fehler-Link.
- **`core.select-fields`** behält mit `fields:` nur die genannten Felder, in dieser Reihenfolge, wahlweise umbenannt
  (`{ name: kdnr, as: externalId }`, geschlossenes Schema); fehlt ein Feld im Datensatz, ist es leer. Mit `remove:`
  werden die genannten Felder entfernt und alle anderen behalten. Beides zusammen ist ein Fehler.
- **`core.constant`** setzt Felder mit demselben Wert in jedem Datensatz (ein vorhandenes Feld behält seine Position).
  Werte dürfen `${…}` und `{{ … }}` enthalten; Ausdrücke werden einmal beim Start ausgewertet (`vars`, `params`, `env`,
  `run`, `transform`, ohne `record`) und behalten ihren Typ. Werte je Datensatz berechnet `core.calculate`.
- **`core.calculate`** setzt Felder je Datensatz auf das Ergebnis eines Ausdrucks: `fields: [{ name, value: "{{ … }}" }]`
  mit `record`, `params`, `vars`, `env`, `run`, `transform`, in Reihenfolge – ein späteres Feld kann ein früheres nutzen. Ein Ausdruck
  allein behält den Typ seines Ergebnisses (Rechnen mit `decimal` bleibt exakt), Text um `{{ … }}` ergibt Text. Ohne
  `{{ … }}` ist der Wert fest (seit S65): Zahl, `true`/`false` oder Text, z. B. `{ name: route, value: unpaid }`. Ein
  vorhandenes Feld behält seine Position. Den Typ kennt das Schema schon vor dem Lauf bei einer Kopie eines Felds
  (`{{ record.preis }}`, wie „Set field value“ in Apache Hop), einem festen Wert und Text um `{{ … }}`; sonst steht er
  erst beim Lauf fest (bei Bedarf danach `core.convert`). Lässt sich ein Ausdruck nicht auswerten, geht der Datensatz unverändert auf den Fehler-Link.
- **`core.sequence`** nummeriert die Datensätze in der Reihenfolge, in der sie ankommen: Feld `name` (`int`), ab `start`
  (Standard 1) im Abstand `step` (Standard 1, auch negativ; beide dürfen `${…}` sein). Mit `groupBy` zählt jede
  Kombination von Werten für sich ab `start`, ohne dass die Datensätze sortiert sein müssen (Positionen je Bestellung);
  dafür bleibt je Gruppe ein Zähler im Speicher. Für eine Rangliste davor `core.sort`.
- **`http.input`** liest die Objekte einer REST-API als Datensätze (S108a), ohne Umweg über eine Datei. Anfrage und
  Anmeldung wie bei `http.request` (`connection` mit `http` oder `m365`, `query`, `headers`, `retryAfter`), aber nur `GET`
  und `POST`; `records` und `fields` wie bei `json.input`, mit genauen Dezimalzahlen und „Detect fields“ (fragt nur die
  erste Seite ab). `paginate` kennt dieselben Arten wie `http.request`, liest aber als Strom: Es ist immer nur eine Seite
  im Speicher, deshalb gelten `timeout` und `maxSize` je Seite, und `maxPages` steht auf 10.000. Leere Seiten beenden das
  Lesen nicht, solange die API eine nächste nennt; bei `page` und `offset` sind sie das Ende. Kommt dieselbe Seite zweimal
  hintereinander, stoppt die Pipeline, denn dann kennt die API den Parameter nicht. Scheitert eine spätere Seite, sind die
  Datensätze davor schon weitergegeben; zum Schreiben eignet sich deshalb `db.upsert`. Beispiel:
  `examples/http/pipelines/repo-labels.pipeline.yaml`.
- **`http.lookup`** ergänzt jeden Datensatz um Werte aus einer REST-API (S108b), mit einer Anfrage je Datensatz, wie
  `db.lookup` aus einer Tabelle. `url`, `query`, `headers` und `body` werten `{{ … }}` je Datensatz aus. Werte in `url`
  sind immer kodiert und bleiben ein Teil der Adresse; `.` und `..` sind ein Fehler des Datensatzes, ein leerer Wert
  zählt ohne Anfrage als nicht gefunden. `records` ist der Pfad zum Treffer, `return` nennt die Felder (`from`, `as`,
  `type`, `format`, `default`), `notFound` (`keep`, `drop`, `error`; auch für Status 404 und leere Listen) und
  `multiple` (`first`, `error`) wie bei `db.lookup`. Statt `copies` gibt es `maxConcurrentRequests` (Standard 4), die
  Reihenfolge bleibt; dafür sind höchstens zehnmal so viele Datensätze gleichzeitig unterwegs.
  `maxRequestsPerSecond` (Standard 10) schont die API. `cache` merkt sich die letzten 1.000 Ergebnisse, dieselbe
  Anfrage geht nur einmal hinaus. `retry` wiederholt ohne Antwort und bei 429, 502, 503 und 504 (bei `POST` nur, wenn
  angegeben); nach `Retry-After` warten alle Anfragen gemeinsam. 401 und 403 stoppen die Pipeline, ebenso 20 Anfragen
  hintereinander ohne brauchbare Antwort; andere Fehler gehen auf den Fehler-Link. Für große Mengen ist es der falsche
  Weg (10 je Sekunde: 1.000 Schlüssel in 2 Minuten, 100.000 in 3 Stunden); dann die Liste mit `http.input` lesen und mit
  `core.stream-lookup` verbinden. Beispiel: `examples/http/pipelines/repo-details.pipeline.yaml`.
- **`json.input`** liest JSON und NDJSON (S19): bei `format: json` die Einträge von Arrays und einzelne Objekte, auch
  mehrere Dokumente hintereinander, mit `records: data.items` das Array innerhalb des Dokuments (z. B. die Antwort einer
  API); bei `ndjson` (Standard für `.ndjson` und `.jsonl`) ein Objekt je Zeile, eine kaputte Zeile geht mit ihrem Text
  auf den Fehler-Link. Schlüssel behalten ihre Reihenfolge, ganze Zahlen werden `int`, andere exakt `decimal`,
  verschachtelte Objekte und Listen bleiben (`json`). `fields` wählt Felder aus, auch aus verschachtelten Objekten
  (`from: address.city`), und wandelt sie mit `type`/`format` um wie `core.convert`. Gelesen wird als Strom (große
  Dateien passen nicht in den Speicher); Kodierung wie bei CSV (UTF-16 von PowerShell 5 wird erkannt). „Detect fields“
  schlägt Typen aus den Werten vor.
- **`xml.input`** liest die Elemente einer XML-Datei, die Datensätze sind (S68a): `records` ist ein Pfad aus
  Elementnamen (`Bestellungen/Bestellung`), verglichen mit dem Ende des Pfads eines Elements (`/` am Anfang: ab der
  Wurzel); leer sind es die Kinder der Wurzel. Ohne `fields` werden Attribute zu `@name`, Kind-Elemente mit Text zu
  Text, solche mit Kindern oder Attributen zu Objekten, wiederholte zu Listen und der eigene Text zu `#text`. `fields`
  wählt Werte mit `from` (`Kunde/Name`, `@nr`, `Kunde/@id`, `#text`) und wandelt sie mit `type`/`format` um wie
  `csv.input`; ein Element mit Attributen (`<Betrag waehrung="EUR">12.50</Betrag>`) liefert dabei seinen Text. Ein
  Wert, der nicht passt, schickt den Datensatz mit Zeile auf den Fehler-Link; kaputtes XML hält mit Zeile an.
  Namensräume werden ohne Präfix verglichen. Die Kodierung kommt aus dem BOM oder der Deklaration (UTF-8, UTF-16,
  Windows-1252, ISO-8859-1/-15). Gelesen wird als Strom; externe Entities werden nicht aufgelöst, ein Datensatz hat
  höchstens 16 MiB und 256 Ebenen. „Detect fields“ schlägt Typen vor und nennt, wenn `records` leer ist und tiefer
  liegende Elemente sich häufiger wiederholen, deren Pfad.
- **`xml.output`** schreibt die Datensätze als Elemente (S68b): `<root>` (Standard `records`) mit einem `<record>` je
  Datensatz (Standard `record`), UTF-8 mit Deklaration, eingerückt, gestreamt; wie `json.output` über eine temporäre
  Datei (`ifExists: replace|fail`). Ohne `fields` wird jedes Feld ein Kind-Element, mit `fields` bestimmt `as` den
  Ort: ein Kind, ein Pfad (`Kunde/Name` und `Kunde/@id` teilen sich ein `<Kunde>`), ein Attribut (`@nr`) oder `#text`.
  Dezimalzahlen exakt, Datumswerte in ISO 8601 oder mit `format` als Text; Listen werden wiederholte Elemente, Objekte
  verschachtelt (`@x` als Attribut, `#text` als Text). Leere Werte entfallen oder werden mit `nulls: empty` leere
  Elemente. Namen ohne Namensraum-Präfix; ungültige Namen (z. B. mit Leerzeichen), Steuerzeichen und doppelte Attribute
  schicken den Datensatz auf den Fehler-Link.
- **`json.output`** schreibt ein Array mit einem Datensatz je Zeile oder NDJSON (Standard für `.ndjson`/`.jsonl`), UTF-8
  ohne BOM, Schlüssel in der Reihenfolge der Felder; Dezimalzahlen exakt, Daten in ISO 8601, mit `format` als Text.
  `fields[].as` setzt den Schlüssel, mit Punkten verschachtelt (`total.amount`), so wie `json.input` mit `from` liest.
  Wie `csv.output` über eine temporäre Datei, die die alte erst am Ende ersetzt (`ifExists: replace|fail`).
- **`core.map-values`** ersetzt die Werte eines Feldes über eine Tabelle `values: [{ from, to }]` (z. B. Codes durch
  Namen), wahlweise in ein anderes Feld (`as`). Verglichen wird als Text (`1` = `"1"`), mit `ignoreCase` ohne Groß-
  und Kleinschreibung; ein leeres `from` trifft leere Werte, ein fehlendes `to` leert. Werte, die nicht in der Tabelle
  stehen, bekommen `default` oder bleiben, wie sie sind.
- **`core.split-field`** teilt den Text eines Feldes an `separator`: mit `into: [a, b]` in Felder desselben Datensatzes
  (mehr Teile als Felder bleiben im letzten zusammen, fehlende sind leer), mit `asRecords: true` in einen Datensatz je Teil
  (wahlweise mit `numberField` für die Position; bis R5b `rows` und `indexField`; leere Teile nur mit `keepEmpty`; ein Datensatz ohne Wert geht einmal
  weiter). `trim` entfernt Leerzeichen um die Teile. Beides zugleich ist ein Fehler; nacheinander mit zwei Transforms.
- **`core.convert`** wandelt Felder in einen anderen Typ um: Text mit Format (`"1.234,56"` → `decimal`, `"20.11.2026"` →
  `date`), in Text mit Format (`decimal` → `"1.234,56"`), Zahlen ineinander und `date` ↔ `datetime`. Was nicht passt,
  geht unverändert auf den Fehler-Link oder bricht mit Datensatz und Feld ab (`1.5` ist kein `int`; es wird nicht
  gerundet). Die
  Formate teilen sich `csv.input`, `csv.output` und `core.convert` (Paket `internal/format`).

- **`csv.input`** liest alle Spalten als Text (offenes Schema) oder mit `fields:` nur die genannten, mit Typ und Format
  (geschlossenes Schema). Spalten werden über die Kopfzeile gefunden (`fields[].from`, wenn die Spalte anders heißt
  als das Feld; S70b), ohne Kopfzeile über die Position. Eine Zeile mit
  anderer Zahl von Werten oder ein Wert, der nicht passt, geht mit Datei, Zeile und Spalte auf den Fehler-Link; ohne
  Fehler-Link hält die Pipeline an. `encoding: auto` erkennt UTF-8 und UTF-16 am BOM und
  liest sonst UTF-8; ungültiges UTF-8 wird mit dem Hinweis auf `windows-1252` gemeldet.
- **`excel.input`** liest ein Blatt einer Arbeitsmappe (`.xlsx`, `.xlsm`; S67a), nach Name (ohne Groß- und
  Kleinschreibung, wie Excel) oder Nummer, sonst das erste. Die Tabelle beginnt bei `range` (`A3`; mit letzter Spalte
  `A3:F`, mit letzter Zeile `B2:D100`) oder in der ersten Zeile mit Werten; ohne letzte Spalte endet sie mit der letzten
  Zelle der ersten Zeile. Leere Zeilen werden übersprungen oder beenden die Tabelle (`emptyRows: stop`, z. B. vor einer
  Summe darunter). Die Zellen behalten ihren Typ: Text, ganze Zahlen als `int`, andere exakt als `decimal` (mit
  höchstens 15 gültigen Stellen wie in Excel, `0,30000000000000004` wird `0,3`), `true`/`false`, Datumswerte nach dem
  Zellformat als `date` oder `datetime` (Ortszeit, Datumssystem 1900 oder 1904), reine Uhrzeiten als Text `08:30:00`.
  Formeln liefern den Wert, den Excel zuletzt berechnet hat; Runnel rechnet nicht. Ein Fehlerwert wie `#N/A` schickt
  die Zeile mit der Zelle in `_error` auf den Fehler-Link. `fields` wählt Spalten über die Kopfzeile (`from` für einen
  anderen Spaltennamen; ohne Kopfzeile
  über die Position) und wandelt sie um wie `core.convert`; Zahlen in einer Datumsspalte gelten als Datum nach Excel.
  Gelesen wird als Strom; jeder Teil der Mappe hat eine Grenze für seine entpackte Größe (Blatt 4 GB, Texte 256 MB),
  `.xls`, `.xlsb` und Mappen mit Passwort werden mit Hinweis abgelehnt. „Detect fields“ schlägt die Typen aus den Zellen
  vor.
- **`excel.output`** schreibt die Datensätze in ein Blatt (`sheet`, Standard `Sheet1`) einer Arbeitsmappe (`.xlsx`,
  `.xlsm`; S67b) und gibt sie weiter. Spalten wie bei `csv.output` aus `fields:`, dem geschlossenen Schema oder dem ersten
  Datensatz, `fields[].as` für einen anderen Namen in der Kopfzeile; `format` ist wie bei den anderen Ausgaben ein Runnel-Muster
  (`#.##0,00`, `dd.MM.yyyy HH:mm`; S70c), das Runnel in ein Zahlenformat von Excel übersetzt (`#,##0.00`,
  `dd.mm.yyyy hh:mm`); Excel zeigt Trenner und Monatsnamen in der Sprache des Benutzers. Eigene Excel-Codes (`0.0%`,
  Farben, Einheiten) stehen in `excelFormat`. Zahlen, `true`/`false` und Datumswerte behalten ihren Typ (`date` als
  Kurzdatum, `datetime` mit Uhrzeit, als Wanduhrzeit ohne Zeitzone); Listen und Objekte werden JSON-Text; Text wird nie
  als Formel geschrieben (`=1+1` bleibt Text). Die Kopfzeile ist fett und fixiert, die Spaltenbreiten richten sich nach
  den ersten 100 Datensätzen. `ifExists: replace` schreibt über eine temporäre Datei, `fail` bricht ab, `sheet` ersetzt
  nur das Blatt einer vorhandenen Mappe (andere Blätter, Diagramme und Formeln bleiben; Excel rechnet beim Öffnen neu).
  Was Excel nicht fassen kann (mehr als 32.767 Zeichen in einer Zelle, Datum vor 1900, `NaN`), geht auf den Fehler-Link;
  mehr als 1.048.576 Zeilen brechen ab. Hat Excel die Datei geöffnet, meldet Windows das beim Ersetzen mit Hinweis.
  Die Blattdaten werden über temporäre Dateien gestreamt, die fertige Mappe (gepackt) entsteht am Ende im Speicher.
- **`csv.output`** schreibt die Felder aus `fields:` (Reihenfolge, Format, `as` für den Namen in der Kopfzeile), sonst
  die des geschlossenen Schemas oder des ersten Records; Zeilenende CRLF, Standard-Kodierung UTF-8 mit BOM (damit Excel
  Umlaute erkennt), außerdem `utf-8`, `windows-1252` und `utf-16` (Little Endian mit BOM, S70b). `ifExists: replace`
  schreibt in eine temporäre Datei und ersetzt die alte erst am Ende – bei einem Fehler bleibt sie unverändert;
  `append` hängt ohne zweite Kopfzeile an, `fail` bricht ab. Zeichen, die es in Windows-1252 nicht gibt, sind ein Fehler.
- **Ordner der Ausgaben:** `csv.output`, `excel.output`, `json.output` und `xml.output` legen fehlende Ordner in `path`
  vor dem ersten Datensatz an, wie die Datei-Actions.
- **Pfad der Ausgaben** (S79): `path` von `csv.output`, `excel.output`, `json.output` und `xml.output` darf neben
  `${…}` Ausdrücke `{{ … }}` enthalten, die **einmal je Lauf** ausgewertet werden, bevor die Datei geöffnet wird – mit
  `vars`, `params`, `env`, `run` und `transform`, z. B. `out/{{ transform.id }}.csv`,
  `out/orders-{{ formatDate(today(), 'yyyy-MM-dd') }}.csv` oder `out/{{ run.id }}.json`. `record` gibt es dort nicht
  (eine Datei je Lauf; „record is not available in path; the path is evaluated once per run“ beim Prüfen, an der
  Position von `path`). Ergibt der Pfad nichts oder einen Zeilenumbruch bzw. ein anderes Steuerzeichen, oder scheitert
  der Ausdruck, bricht der Lauf beim Start des Transforms ab; danach gelten die Regeln wie für einen festen Pfad
  (relativ zum Projektordner, `.xlsx`/`.xlsm` bei `excel.output`, `auto` bei `json.output` nach der Endung des
  ausgewerteten Pfads). Meldungen im Log nennen den ausgewerteten Pfad.
- **Feldnamen** (S83): Felder, die Namen von Feldern bestimmen (`name` bei `core.calculate`, `core.constant` und
  `core.sequence`, `as` bei `core.select-fields`, `into` bei `core.split-field`, `fields[].name` der Eingaben,
  vorhandene Felder wie `name` bei `core.sort` …), werten `{{ … }}` **einmal vor dem Start** der Pipeline aus, mit
  `params`, `vars` und `env`, z. B. `name: "{{ params.vatField }}"`; so stehen die Felder jedes Links fest, bevor der
  erste Datensatz fließt. `record`, `run` und `transform` gibt es dort nicht, `{{ … }}` und `${…}` lassen sich nicht
  mischen (`{{ vars.NAME }}` statt `${NAME}`); `runnel validate` prüft Syntax und Namen an der Position des Felds.
- **Formate:** Zahlenmuster aus `#`, `0` und Trennzeichen (`#.##0,00`, `#,##0.00`, `#'##0.00`); Datumsmuster wie bei
  `formatDate` (`dd.MM.yyyy HH:mm`). Ohne Format: `1234.5` und ISO-Daten. Leere Werte sind `null`, außer bei Text.
  Trennzeichen, die nicht zum Muster passen, sind ein Fehler: `12.5` bei `#.##0,00`, `1.234` bei `0,00`.

Sortieren/Gruppieren großer Datenmengen: externes Sortieren mit temporären Dateien bei Überschreiten eines Speicherlimits
(Backlog; seit S22 im Speicher).

---

## 13. Windows-Betrieb im Detail

- **Installation**: ZIP entpacken und starten (portabel); als Dienst mit `runnel service install` (siehe unten). Ein
  Installer (MSI, `winget`) ist für 1.0 nicht vorgesehen (Roadmap S48, Backlog).
- **Dienst** (seit S41): `runnel service install D:\flows` registriert über den Service Control Manager einen Dienst,
  der das Projekt wie `runnel serve` bedient und seine Trigger ausführt. `runnel service start|stop|status|uninstall`
  steuern ihn; Installieren, Entfernen, Starten und Stoppen brauchen eine Konsole „als Administrator“,
  `status` nicht (seit 1.2).
  - **Ohne Editor:** Der Dienst bietet auf `--port` nur `/api/v1/health`, `/api/v1/version` und `/metrics`. Die
    Editor-API hat keine Anmeldung; im Dienst könnte jeder Prozess des Rechners darüber Workflows mit den Rechten des
    Dienstkontos ändern und starten ([Bedrohungsmodell](BEDROHUNGSMODELL.md), B1). Bearbeitet wird mit
    `runnel serve --no-triggers --port 7310` unter dem eigenen Konto; der Dienst übernimmt geänderte Dateien ohne
    Neustart. `--editor` schaltet den Editor im Dienst ein (nur auf Rechnern ohne weitere Benutzer).
  - **Im Editor** (seit 1.2, S161): Die Statusleiste zeigt, ob ein Dienst das Projekt ausführt und ob er läuft, mit
    Konto, Port, Log und dem Befehl zum Starten oder Stoppen. Sie warnt, wenn niemand die Trigger startet oder Dienst
    und Editor sie doppelt starten. `project.yaml` nennt ohne Dienst die Befehle zum Einrichten; Environment,
    Konto, Start, HTTP-Trigger, Name, Port und Editor wählt man dort aus (S164). Ausführen muss man die Befehle selbst
    in einer Konsole „als Administrator“: Der Editor hat keine Anmeldung und bekommt diese Rechte nicht.
  - **Environment** (seit S84, [ADR 0031](adr/0031-environment-des-servers.md)): `--environment test` bzw. `prod`
    sagt dem Dienst, welches Environment er ist. Läufe ohne Environment (auch Trigger ohne `environment:`) nutzen es,
    Trigger eines anderen Environments sind geladen, aber nicht aktiv. So läuft ein Projekt aus Git auf Test- und
    Produktivrechner mit derselben `project.yaml`.
  - **Erneut installieren** (seit S85): `runnel service install` passt einen vorhandenen Runnel-Dienst gleichen Namens
    an (Programm, Optionen, Konto, Starttyp, Anzeigename, Beschreibung) und meldet die Änderungen, mit `--json` als
    `changed` und `changes`. Ein laufender Dienst startet nur bei geändertem Programm, Optionen, Konto oder Passwort
    neu (`--no-restart` verhindert das). Das Passwort eines Benutzerkontos wird nur beim Anlegen, bei einem anderen
    Konto oder mit `--update-password` gelesen (ohne Konsole aus stdin). Einen Dienst gleichen Namens, der nicht
    `runnel service run` ausführt, ändert es nicht. `runnel service status --json` liefert den Ist-Zustand. So eignen
    sich beide Befehle für Werkzeuge mit Soll-Zustand wie Ansible oder PowerShell DSC (Anleitung: S86).
  - **Name:** `--name` (Standard `runnel`) unterscheidet mehrere Dienste, z. B. einen je Projekt mit eigenem `--port`
    und – wenn das Projekt HTTP-Trigger hat – eigenem `--triggers` (Standard `127.0.0.1:7301`).
  - **Konto:** standardmäßig `NT AUTHORITY\LocalService` (wenige Rechte, kein Passwort; Netzfreigaben nur, wenn sie
    für jeden lesbar sind). `--account` wählt `NetworkService`, `LocalSystem`, ein Benutzerkonto `DOMAIN\user` (das
    Passwort wird ohne Anzeige abgefragt; das Konto braucht das Recht „Als Dienst anmelden“) oder ein gMSA
    `DOMAIN\name$`. Das Konto muss den Projektordner lesen können.
  - **Start:** `--start delayed` (Standard: automatisch, kurz nach dem Hochfahren), `auto` oder `manual`.
  - **Wiederherstellung:** Neustart 10 s, 1 min und 5 min nach einem Fehler, auch wenn der Server mit Fehler endet (z. B.
    Port belegt); der Zähler beginnt nach einem Tag ohne Fehler neu.
  - **Stopp:** keine neuen Läufe mehr (Trigger und API: `503`), laufende Runs bekommen `--stop-timeout` (Standard 30 s),
    danach werden sie abgebrochen. Beim Herunterfahren von Windows kann die Zeit kürzer sein.
  - **Log:** vollständig in `%ProgramData%\runnel\logs\<name>.log` (der Ordner wird beim Installieren für das Konto
    beschreibbar gemacht), Start, Stopp, Warnungen und Fehler zusätzlich in der Ereignisanzeige.
  - Der Dienst startet die `runnel.exe`, mit der er installiert wurde; nach dem Verschieben neu installieren.
  - **Überwachung:** `runnel health --service-name <name>` (Port aus der Befehlszeile des Dienstes) bzw. ein Monitoring-Agent
    auf demselben Rechner mit `GET http://127.0.0.1:<port>/api/v1/health` (seit S43a, Kap. 9.3), Prometheus mit
    `GET http://127.0.0.1:<port>/metrics` (seit S43b).
- **Code-Signing** der exe (Authenticode) – wichtig, damit SmartScreen/Virenscanner nicht anschlagen.
- **Pfade**: UNC-Pfade (`\\server\share`) und lange Pfade (`\\?\`) werden unterstützt; Encoding-Unterstützung für `windows-1252`/`UTF-16` bei Dateien.
- **Updates**: `runnel update` lädt neue Version, prüft Signatur, ersetzt exe über Rename-Trick und startet Dienst neu.
  Stufen, Prüfungen und Rückweg: [ADR 0038](adr/0038-runnel-update.md).
- **Ressourcen**: Leerlauf ~30–60 MB RAM, keine Hintergrund-CPU-Last außer Scheduler-Tick.
- **Tray-Icon** (Desktop-Modus, optional): Status, „Editor öffnen“, letzte Fehler.

Linux/macOS: dank Go ohne Mehraufwand mitgebaut (systemd statt Dienst, Keychain/Masterkey statt DPAPI) – aber nicht Fokus.

---

## 14. Code-Struktur (Monorepo)

Entscheidung und Begründung: [ADR 0001 – Monorepo](adr/0001-monorepo.md).

Repository: `github.com/runnelhq/runnel` · Go-Modul: `github.com/runnelhq/runnel` ([ADR 0010](adr/0010-projektname-runnel.md)).

```
runnel/
├─ cmd/runnel/              # main.go – Einstieg, Signalbehandlung
├─ internal/
│  ├─ cli/                  # Befehle (cobra): version, validate, run, catalog, serve, triggers, service
│  ├─ model/                # Workflow, Pipeline, Projekt, Environment, Trigger – Laden, Prüfen, zeilengenaues Bearbeiten
│  ├─ schema/               # JSON Schema aus Konfigurations-Structs (ADR 0014)
│  ├─ vars/                 # ${…}-Variablen, Ebenen
│  ├─ expr/                 # Ausdrücke (expr-lang), Funktionsbibliothek, Dokumentation für den Editor
│  ├─ format/               # Zahlen- und Datumsformate (z. B. #.##0,00, dd.MM.yyyy)
│  ├─ record/               # Record: geordnete Felder, Werttypen, Schemas (ADR 0007)
│  ├─ engine/
│  │  ├─ workflow/          # Workflow-Engine: Links, Join, Parallelität, Retry, Timeout, forEach
│  │  ├─ pipeline/          # Pipeline-Engine: Goroutine je Transform, Kanäle, Batches, Zähler
│  │  └─ runid/             # Lauf-IDs (ULID)
│  ├─ action/               # Schnittstelle Engine ↔ Actions, Registry, Descriptors
│  ├─ actions/              # eingebaute Actions: core/, file/, http/ (eine Datei je Action), actiontest/
│  ├─ transform/            # Schnittstelle Engine ↔ Transforms, Registry, Descriptors
│  ├─ transforms/           # eingebaute Transforms: core/, csv/, http/, transformtest/
│  ├─ runs/                 # Läufe vorbereiten (CLI und Server), Lauf-Speicher, Ereignisse, Zwischenspeicher
│  ├─ triggers/             # Scheduler (cron, interval), Ordner-Überwachung, HTTP-Trigger mit eigenem Listener
│  ├─ server/               # API für den Editor, Server-Sent Events, Zugangsschutz
│  ├─ webui/                # eingebetteter Editor-Build (go:embed)
│  ├─ httpx/                # gemeinsame HTTP-Helfer (Server, Trigger-Listener)
│  ├─ tlscert/              # Zertifikate des Trigger-Listeners (selbst erzeugt oder eigene)
│  ├─ logfile/              # Log-Datei mit Rotation (Dienst)
│  ├─ winsvc/               # Windows-Dienst, Ereignisanzeige (build tag windows)
│  ├─ version/              # Versionsinformationen
│  ├─ secretstore/          # lokaler Secret-Store (S39d1, S39d2): Datei je Projekt, AES-256-GCM, DPAPI oder RUNNEL_MASTER_KEY
│  ├─ templates/            # Vorlagen-Katalog (E32a1, ADR 0030): holen über HTTPS, SHA-256, Grenzen, Zwischenspeicher
├─ web/                     # Editor (React + Vite + TypeScript; Build → internal/webui/dist, per go:embed eingebettet)
├─ examples/                # Beispielprojekte
├─ docs/                    # Konzept, Roadmap, ADRs, Testplan, Entwickleranleitungen (docs/dev/)
├─ design/                  # Corporate Design: Logos, Design Tokens, Mockups
│                           # geplant: build/ (Signierung); SDKs in eigenen Repositorys
```

**Build**: `make build` → `web` wird mit Vite gebaut, nach `internal/webui/dist` geschrieben, per `go:embed` eingebettet,
dann `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"`. CI über GitHub Actions
(Windows-Runner für Tests von Dienst/DPAPI/PowerShell).

**Tests**:
- Unit-Tests je Action/Transform (Tabellen-Tests)
- Golden-File-Tests: Beispiel-Pipelines mit Eingabedateien → erwartete Ausgabedateien
- Engine-Tests: Link-Bedingungen, Join, Parallelität, Abbruch, Resume (mit `-race`)
- E2E Editor: Playwright gegen `runnel serve`

---

## 15. Roadmap

Die Phasen sind in **kleine, einzeln prüfbare Schritte** (je ein Pull Request) zerlegt: [docs/ROADMAP.md](ROADMAP.md).

| Phase | Schritte | Ergebnis |
|---|---|---|
| **0.1 – Runner-Basis** ✅ | S01–S07, S05a, Q1–Q4: Projektgerüst, Workflow-Format & Validierung, Variablen, typisierte Parameter & Outputs, Engine (sequenziell, parallel/Join, Retry/Timeout/Abbruch), Core-Actions | Workflows per CLI / Aufgabenplanung |
| **0.2 – Editor-Grundlage** ✅ | E1–E8: Action-Descriptor & Schema, Server mit Datei- und Run-API, Live-Events, Editor (Canvas, Bearbeiten, Eigenschaften, Ausführen) | Workflows visuell bauen und testen |
| **0.3 – Workflow-Ausbau** ✅ | S08, S09, S11, S35: Ausdrücke, Datei-Actions, Sub-Workflows, Ausdruckseditor | Praxistaugliche Workflows |
| **0.4 – Pipelines** ✅ | S12–S18, S22, S24, S25a: Pipeline-Engine, Typsystem, CSV, Transforms, Workflow ↔ Pipeline, Ausführung pro Datensatz, Pipeline-Canvas | ETL per CLI und Editor |
| **0.5 – Betrieb** ✅ | S37, S38, S41, dann S38a, S40a, S38b1, S38b2, S38c: Cron-, Datei- und Intervall-Trigger, Windows-Dienst; danach HTTP-Trigger (auch als Dienst mit Antwort aus dem Lauf) mit Listener und TLS | Dauerbetrieb auf einem Windows-Rechner, von anderen Systemen per HTTP ansprechbar |
| **0.6 – Komfort** | S44, S46: Datenvorschau, Felder ermitteln | Rund nutzbares Produkt |
| **0.7 – Erweiterbarkeit** ✅ | S49–S52: Plugin-Protokoll, Go-SDK, Plugin-Verwaltung (MCP-Server S53 nach 1.0, Backlog) | Eigene Konnektoren |
| **1.0** | [Phase 1.0 – Stabilisierung](ROADMAP.md#phase-10--stabilisierung): R1–R7 nach [ADR 0029](adr/0029-stabilitaet-versionen.md) (öffentliche API, Changelog, Abkündigen, Vertragstest der Golden-Dateien, Durchsicht der Namen), lokaler Secret-Store (S39d), Release Candidate mit Test unter Windows | Release |
| **Backlog** | Zurückgestellt nach „Tiefe vor Breite“: S20, S21, S23, S56 (Mapping: Engine und Prüfung umgesetzt, Editor offen), S25c–e (Executor), S26, S29, S36, S45, S47, S48; aus dem Betrieb Secret-Quellen (S39b, S39e–g; S39a mit der Quelle `env` sowie S39d1 und S39d2 mit `local` sind umgesetzt), Netzwerkbetrieb des Editors (S40b), Run-Konfigurationen (S42), Wartung & Monitoring (S43: Zustand seit S43a, Metriken seit S43b, Retention seit S26c, Fehler-Workflow seit S72 – erledigt) ([Roadmap](ROADMAP.md#zurückgestellt-tiefe-vor-breite)); KI-Bausteine (LLM, Agenten, MCP-Client, RAG, Freigaben – ADR 0012), Mail, Shell/PowerShell, JavaScript, Excel, XML, SFTP, weitere DB-Treiber und Transforms, SDKs für weitere Sprachen, Remote-Runner u. a. | nach Bedarf, je ein eigener Schritt |

Die Bausteinlisten in Kap. 12 beschreiben den Zielumfang; was davon wann kommt, regelt die Roadmap.

---

## 16. Entscheidungen

Alle ursprünglich offenen Punkte sind entschieden. Übersicht aller Architekturentscheidungen: [docs/adr](adr/README.md).

1. ~~**Go vs. .NET**~~ – entschieden: Go ([ADR 0002](adr/0002-go-backend.md)).
2. ~~**Ausdruckssprache**~~ – entschieden: `expr-lang` für Ausdrücke, JavaScript nur in Skript-Bausteinen ([ADR 0006](adr/0006-ausdruckssprache.md)).
3. ~~**Join-Semantik im Workflow**~~ – entschieden: konfigurierbar, Standard `all` ([ADR 0003](adr/0003-join-semantik.md)).
4. ~~**Typsystem in Pipelines**~~ – entschieden: schemalos mit optionalen Typen ([ADR 0007](adr/0007-typsystem-pipelines.md)).
5. ~~**Mehrbenutzerbetrieb**~~ – entschieden: ein Server, mehrere Browser, keine Benutzerverwaltung ([ADR 0005](adr/0005-mehrbenutzerbetrieb.md)).
6. ~~**Lizenz**~~ – entschieden: MIT ([ADR 0004](adr/0004-lizenz-mit.md)).
