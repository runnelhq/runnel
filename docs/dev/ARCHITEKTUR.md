# Architektur: Schichten der Pakete

Die Go-Pakete unter `internal/` bilden acht Schichten. Ein Paket importiert nur Pakete seiner eigenen oder einer
tieferen Schicht. `golangci-lint` prüft das mit `depguard` (`.golangci.yml`, Q-Layers, #764); was die einzelnen
Pakete tun, steht in der Struktur-Tabelle von [AGENTS.md](../../AGENTS.md#struktur).

```mermaid
flowchart TB
  frontends["Oberfläche (frontends)<br/>server, server/*, cli (darüber cmd/runnel)"]
  runs["Läufe (runs)<br/>runs, runs/prepare, testrun, triggers"]
  checks["Prüfung (checks)<br/>check"]
  execution["Ausführung (execution)<br/>engine/workflow, engine/pipeline, composite, plugin, stepdata"]
  blocks["Bausteine (blocks)<br/>actions/*, transforms/*, connections, sqldb, httpapi, jsonrecord, conntest"]
  interfaces["Schnittstellen (interfaces)<br/>action, transform, connection"]
  model["Modell (model)<br/>model, yamledit, scaffold"]
  foundation["Grundlagen (foundation)<br/>record, vars, expr, format, schema, paths, …"]
  frontends --> runs --> checks --> execution --> blocks --> interfaces --> model --> foundation
```

Ein Pfeil heißt „darf importieren“ und gilt auch über mehrere Schichten hinweg: `server` darf `model` importieren,
`model` aber nie `server`.

## Schichten

| Schicht (Name in `.golangci.yml`) | Pakete unter `internal/` | Aufgabe |
|---|---|---|
| Grundlagen (`foundation`) | `record`, `vars`, `expr`, `format`, `paths`, `schema`, `version`, `textenc`, `httpx`, `jsonrpc`, `logfile`, `pagination`, `proc`, `engine/runid`, `fileops`, `filelock`, `atomicfile`, `lru`, `sysinfo`, `tlscert`, `oauth`, `msgraph`, `script`, `xlsx`, `search`, `secretstore`, `plugintrust`, `history`, `state`, `templates`, `update`, `webui`, `winsvc` | Werkzeuge ohne Wissen über Dateiformate: Datensätze, Ausdrücke, Kodierungen, Prozesse, Speicher |
| Modell (`model`) | `model`, `yamledit`, `scaffold` | Dateiformate lesen, prüfen und zeilengenau ändern |
| Schnittstellen (`interfaces`) | `action`, `transform`, `connection` | Verträge zwischen Engines und Bausteinen, Registries |
| Bausteine (`blocks`) | `actions`, `actions/*`, `transforms`, `transforms/*`, `connections`, `sqldb`, `httpapi`, `jsonrecord`, `conntest` | eingebaute Actions, Transforms und Connection-Typen |
| Ausführung (`execution`) | `engine/workflow`, `engine/pipeline`, `composite`, `plugin`, `stepdata` | Workflows, Pipelines, zusammengesetzte Actions und Plugins ausführen |
| Prüfung (`checks`) | `check` | statische Prüfungen ohne Lauf |
| Läufe (`runs`) | `runs`, `runs/prepare`, `testrun`, `triggers` | Läufe vorbereiten, starten, verwalten und auslösen |
| Oberfläche (`frontends`) | `server`, `server/*`, `cli` (und `cmd/runnel`) | HTTP-API für den Editor und Befehle |

Innerhalb einer Schicht ist die Richtung frei, solange kein Kreis entsteht (den verbietet Go selbst). Dazu kommt eine
Regel innerhalb einer Schicht: `check` importiert `stepdata` nicht, Prüfungen laufen ohne Lauf und seine Daten. Dass
`runs/prepare` den Manager (`runs`) nicht kennt und `check` die Läufe (`runs`) nicht, braucht keine Regel: `runs`
importiert beide, ein Import in die Gegenrichtung wäre ein Kreis.

Tests (`_test.go`) sind ausgenommen: Sie dürfen höhere Schichten nutzen, z. B. die Tests von `connections` die Prüfung
aus `check`.

## Neues Paket

1. Schicht wählen: die tiefste, deren Pakete für die Aufgabe reichen. Ein Werkzeug ohne Wissen über Dateiformate gehört
   zu den Grundlagen, eine neue Action in ihren Namensraum unter `actions/`.
2. In `.golangci.yml` unter `depguard` eintragen: den Ordner in `files` der Regel seiner Schicht und, wenn das Paket
   nicht schon über einen Präfix erfasst ist (z. B. `internal/actions`), seinen Pfad in `deny` aller tieferen Schichten.
   Ein Paket, das in keiner Regel steht, prüft niemand.
3. Struktur-Tabelle in [AGENTS.md](../../AGENTS.md#struktur) ergänzen.

In `deny` steht ein Präfix: `internal/runs` trifft auch `internal/runs/prepare`. Ein `$` am Ende trifft nur das Paket
selbst (`internal/action$` trifft nicht `internal/actions`, `internal/plugin$` nicht `internal/plugintrust`).

## Prüfen

`make lint` meldet einen Import gegen die Schichten mit der Regel und der Schicht, z. B.:

```text
internal/textenc/x.go:4:2: import 'github.com/runnelhq/runnel/internal/model' is not allowed from list 'foundation': layer model is above layer foundation (depguard)
```

Muss ein Paket etwas aus einer höheren Schicht nutzen, ist meist eine Schnittstelle in der tieferen Schicht der
Ausweg: Die höhere Schicht erfüllt sie, der Aufrufer übergibt sie.
