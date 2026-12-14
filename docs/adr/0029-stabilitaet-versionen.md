# ADR 0029: Stabilität und Versionen ab 1.0

- **Status:** Angenommen
- **Datum:** 2026-11-26
- **Bezug:** [ADR 0014 – Descriptor und Schema](0014-action-descriptor-schema.md), [ADR 0018 – HTTP-Trigger](0018-http-trigger.md),
  [ADR 0019 – Plugin-Protokoll](0019-plugin-protokoll.md), [ADR 0025 – Einheitliche Parameter](0025-einheitliche-parameter.md),
  [ADR 0026 – Run-Historie](0026-run-historie.md); Roadmap Phase 1.0, E15a

## Kontext

Bis 1.0 ändert Runnel Formate und Namen frei, zuletzt mit ADR 0025 (`overwrite` → `ifExists`, `mustExist` →
`ifMissing`, `as` → `format`). Die Hinweise auf die alten Namen wurden wenige Tage später wieder entfernt. Ab dem
ersten stabilen Release hängen andere davon ab:

- **Anwender:** Workflows, Pipelines, Trigger und Skripte der Aufgabenplanung, die Exit-Codes auswerten.
- **Plugin-Autoren:** das Plugin-Protokoll, das Go- und das Rust-SDK, die offiziellen Plugins.
- **Website und Werkzeuge:** `runnel-catalog.json` und `runnel-expressions.json` aus jedem Release (E15a).
- **Systeme, die Runnel aufrufen:** HTTP-Trigger, Überwachung über `GET /api/v1/health` und `runnel health` (S43a),
  Metriken über `GET /api/v1/metrics` (S43b, Nachtrag).

Gesucht ist eine klare Grenze: was zugesagt ist, was sich in 1.x ändern darf und wie etwas wegfällt.

## Entscheidung

### 1. Versionen nach SemVer

Die Zusagen gelten ab `v1.0.0`. Vorabversionen (`-alpha`, `-beta`, `-rc`) sagen nichts zu.

| Version | Darf enthalten |
|---|---|
| Patch (`1.4.1` → `1.4.2`) | nur Fehlerbehebungen; kein neues Feld, kein neues Verhalten |
| Minor (`1.4` → `1.5`) | Neues, das nichts Bestehendes ändert (Abschnitt 3); Abkündigungen (Abschnitt 4) |
| Major (`1.x` → `2.0`) | Brüche an einer Zusage aus Abschnitt 2, mit Hinweisen zur Umstellung |

### 2. Was zugesagt ist

| Bereich | Zusage |
|---|---|
| **Dateiformate** `apiVersion: runnel/v1` | Workflow, Pipeline, Project, Environment, Trigger, Connection, Plugin (`plugin.yaml`; seit [ADR 0032](0032-einheitliche-dateien-und-namen.md) `<name>.plugin.yaml`, Endungen `.<art>.yaml` und Namen aus dem Dateinamen): Felder, Werte, Standardwerte und ihre Bedeutung; die Typnamen der eingebauten Actions, Transforms und Connection-Typen mit ihren Feldern und Ergebnissen (`result.output`, gesetzte Felder) |
| **Ausdrücke** `{{ … }}`, Variablen `${…}` | Namen im Kontext (`params`, `results`, `record`, `run` …), Funktionen mit Namen, Parametern und Ergebnis; Formate von Zahlen und Datum (`#.##0,00`, `dd.MM.yyyy`) |
| **Ausführung** | Semantik von Links, Join, Retry, Timeout, Fehler-Links, Fehler-Workflow; Typen der Datensätze (ADR 0007) |
| **Plugin-Protokoll** v1 (ADR 0019) | Methoden, Nachrichten, Felder und Wertetypen; Kredite; Fehlercodes. `protocolVersion: 1` bleibt für alle 1.x |
| **CLI** | Befehle, Flags und ihre Bedeutung; Exit-Codes (`runnel run`: 0 Erfolg, 1 Lauf fehlgeschlagen, 2 nicht gestartet, 130 abgebrochen; `runnel health`: 0–3; falsche Aufrufe siehe Nachtrag R5a); Ausgaben mit `--json` |
| **HTTP-Trigger** (ADR 0018) | Adressen, Authentifizierung, Statuscodes und Antworten (`response`) |
| **Öffentliche HTTP-API** unter `/api/v1` | Abschnitt 5 |
| **Release-Dateien** | Aufbau von `runnel-catalog.json` und `runnel-expressions.json` |

### 3. Was in einer Minor-Version erlaubt ist

- Neue Actions, Transforms, Connection-Typen, Trigger-Arten und Funktionen in Ausdrücken.
- Neue **optionale** Felder mit einem Standardwert, der das bisherige Verhalten beibehält.
- Neue Werte in einer Auswahl (z. B. `ifExists: rename`), wenn die bisherigen gleich bleiben.
- Neue Schlüssel in JSON-Ausgaben, Antworten der API, Nachrichten des Plugin-Protokolls und den Release-Dateien.
  Leser müssen unbekannte Schlüssel ignorieren, so wie schon im Plugin-Protokoll; für Werte siehe den Nachtrag
  „Unbekannte Werte in Ausgaben“ (offene und geschlossene Wertemengen).
- Neue Befehle, Flags, Endpunkte und Methoden des Protokolls; neue `validate`-Warnungen.
- Neue Exit-Codes nur für neue Befehle oder für Fälle, die vorher kein Ergebnis hatten.

**Nicht** in 1.x:
- ein Feld, einen Wert, einen Befehl, ein Flag, einen Endpunkt oder eine Funktion umbenennen oder entfernen;
- einen Standardwert oder die Bedeutung eines Werts ändern;
- ein optionales Feld zur Pflicht machen;
- einen Typ in einer Ausgabe ändern (z. B. `decimal` von Text zu Zahl);
- einen Exit-Code umdeuten.

Ein Fehler darf behoben werden, auch wenn sich dadurch Verhalten ändert. Das gilt aber nur, wenn das bisherige
Verhalten der Doku widersprach. Der Changelog nennt das unter „Behoben“.

### 4. Abkündigen

Was wegfallen soll, wird **mindestens eine Minor-Version** vorher abgekündigt und erst mit der nächsten Major-Version
entfernt:

- `validate` und der Editor melden eine Warnung mit Ersatz: `field "overwrite" is deprecated: use ifExists: replace
  (removed in 2.0)`. Das ist der Mechanismus aus ADR 0025 (`Renamed` in den Definitionen), dauerhaft statt nur bis 1.0.
- Ein umbenanntes Feld gilt in der ganzen 1.x unter beiden Namen. Stehen beide in einer Datei, ist das ein Fehler.
- Im Katalog tragen abgekündigte Felder, Typen und Funktionen `deprecated` mit Ersatz. Website und Hilfe im Editor
  zeigen es an.
- Der Changelog führt die Abkündigung unter „Abgekündigt“ mit der Version, in der sie kommt.

### 5. Öffentliche und interne HTTP-API

Die API des Servers dient vor allem dem Editor, der eingebettet ist und immer zur Version passt. Seine Endpunkte
bleiben **intern** und dürfen sich in jeder Version ändern. **Öffentlich** und zugesagt sind nur:

| Endpunkt | Zweck |
|---|---|
| `GET /api/v1/version` | Version des Servers |
| `GET /api/v1/health` | Zustand für Überwachung (S43a) |
| `GET /api/v1/metrics` (auch `GET /metrics`) | Metriken für Prometheus (S43b, siehe Nachtrag S43b) |
| `GET /api/v1/catalog` | Bausteine wie `runnel catalog --json` |
| `GET /api/v1/expressions` | Referenz der Ausdrücke |
| `POST /api/v1/runs`, `GET /api/v1/runs`, `GET /api/v1/runs/{id}`, `POST /api/v1/runs/{id}/cancel` | Läufe starten, auflisten, abfragen, abbrechen |

- Alle anderen Endpunkte sind intern: Dateien, Ordner, Umbenennen, Verweise, Schemas, Variablen, Connections, Secrets,
  `validate`, Bearbeiten, Kopieren, Felder, Vorschau, Plugins, Trigger, Projekt und `/events`.
- `docs/dev/API.md` kennzeichnet jeden Endpunkt als öffentlich oder intern.
- Ein interner Endpunkt wird öffentlich nur durch einen Nachtrag zu dieser ADR.
- Die Prüfungen von Host und Origin gelten für alle Endpunkte gleich; „öffentlich“ heißt zugesagt, nicht im Netz
  erreichbar.

### 6. Nicht zugesagt

- Go-Pakete unter `internal/` (Runnel ist kein Go-Modul zum Einbinden; Plugins nutzen das Protokoll).
- Oberfläche und Bedienung des Editors, menschenlesbare Ausgaben der CLI (Text, Spalten, Farben) und Log-Texte.
- Aufbau der Datei der Run-Historie (Runnel migriert sie selbst, ADR 0026) und der Dateien der Plugin-Freigaben.
- Leistung, Speicherbedarf und Grenzwerte, solange sie nicht als Feld zugesagt sind (z. B. `maxSize`).
- Eingebaute Plugins oder Beispiele unter `examples/`. Sie dienen aber als Prüfung der Zusagen (Abschnitt 7).

### 7. Prüfung im Projekt

- **Golden-Dateien als Vertrag:** Für `catalog.golden.json`, `catalog-expressions.golden.json`, die Schemas der
  Dateiarten und die JSON-Ausgaben der CLI dürfen in 1.x nur Zeilen hinzukommen. Ein Test vergleicht sie dafür mit
  dem Stand des letzten Release-Tags.
- **Beispiele von 1.0:** Die Beispiele aus `v1.0.0` müssen mit jeder 1.x durch `validate` gehen und gleich laufen.
- **Plugin-Protokoll:** Feste Transkripte unter `testdata/protocol/`, dieselben wie in den SDKs.
- **CHANGELOG.md** mit den Abschnitten „Neu“, „Behoben“, „Abgekündigt“ und „Bruch“ (nur in Major-Versionen); jede
  Version ab dem ersten Release Candidate.
- **PRs:** Die Vorlage fragt „Ändert dieser PR eine Zusage aus ADR 0029?“. Ein Ja braucht einen Nachtrag oder eine
  neue ADR und wartet auf die nächste Major-Version, außer es ist eine Abkündigung.
- **Plugins:** `requires` in `plugin.yaml` (Mindestversion von Runnel) wird mit dem ersten Minor-Release nach 1.0
  nötig, damit Plugins neue Felder voraussetzen können (umgesetzt mit S88, siehe Nachtrag).

## Konsequenzen

- Anwender und Plugin-Autoren können auf 1.x aktualisieren, ohne Dateien oder Skripte anzupassen.
- Namen und Standardwerte sind ab 1.0 schwer zu ändern. Deshalb sehen wir sie vor dem Release Candidate ein letztes Mal
  durch (eigener Qualitäts-PR).
- Neues kommt nur additiv dazu. Abgekündigtes bleibt bis 2.0 im Code; das kostet etwas Pflege, wie bei ADR 0025.
- Der Editor bleibt frei, weil seine Endpunkte intern sind. Wer Runnel automatisieren will, nutzt CLI, HTTP-Trigger
  oder die öffentlichen Endpunkte.
- Die Prüfungen aus Abschnitt 7 kommen als eigene Schritte vor bzw. mit dem Release Candidate.

Umsetzung (Roadmap Phase 1.0): Kennzeichnung öffentlich/intern in `docs/dev/API.md`; `deprecated` im Katalog und
dauerhafter Mechanismus für umbenannte Felder; Test für Golden-Dateien gegen den letzten Tag; CHANGELOG und PR-Vorlage.

## Nachtrag 2026-11-26 (R4, Umsetzung)

**Abkündigen (Abschnitt 4):**
- `Deprecated` in `action.Definition` und `transform.Definition` (Typ `action.Deprecated`): altes Feld (`overwrite`,
  in Listen `fields[].rename`, in Zuordnungen `auth.user`), neuer Name (`RenamedTo`, leer für ein nur abgekündigtes Feld),
  optional `Convert` für den Wert und `Schema` für den alten Typ, Ersatz (`Use`) und `RemovedIn`. Connection-Typen
  haben den Mechanismus noch nicht; er kommt, wenn einer gebraucht wird.
- `Register` bildet das alte Feld vor `New` (bei Transforms auch vor `DetectFields`) auf das neue ab. Texte mit `${…}`
  oder `{{ … }}` wandelt `Convert` erst nach dem Auflösen um.
- Warnung mit Position am alten Feld in `runnel validate`, im Editor (`/validate`) und vor dem Lauf (`runnel run`):
  `action "copy": field "overwrite" is deprecated: use ifExists: replace (removed in 2.0)`. Altes und neues Feld
  zusammen sind ein Fehler an `with`: `fields "overwrite" and "ifExists" cannot be used together; …`.
- Im Schema steht ein umbenanntes Feld hinter dem neuen, als Kopie von dessen Schema (oder `Schema`), mit
  `"deprecated": true` (JSON Schema) und `"x-runnel-replacement": "use ifExists: replace (removed in 2.0)"`; ein nur
  abgekündigtes Feld bekommt dieselben Schlüssel. `runnel catalog <typ>` zeigt `deprecated: …`. Abgekündigte Typen und
  Funktionen folgen, wenn es die erste gibt.

**Golden-Dateien als Vertrag (Abschnitt 7):**
- Basis in `internal/cli/testdata/contract/`: `catalog.golden.json`, `catalog-expressions.golden.json`,
  `schema-project.golden.json`, `schema-environment.golden.json`, `schema-trigger.golden.json`,
  `schema-connection.golden.json`, `schema-plugin.golden.json`. Weitere JSON-Ausgaben der CLI (`version`, `runs`,
  `health` mit `--json`) haben keine Golden-Datei und werden von ihren Tests feldweise geprüft. *(Überholt, siehe
  Nachtrag 2026-12-13: Die JSON-Ausgaben der CLI gehören zur Basis.)*
- `TestContractGoldens` (`internal/cli/contract_test.go`): Jeder Pfad der Basis besteht mit gleichem JSON-Typ; `type`
  und `default` behalten ihren Wert; Werte aus `enum` und `x-runnel-connection` bleiben; kein Feld kommt zu `required`
  hinzu. Frei sind Texte sowie `example`, `examples`, `limits`, `x-runnel-only`, `x-runnel-group`. Listen von Objekten
  werden nach `name` bzw. `type` verglichen.
- Die Basis ändert nur der Release-Prozess ([docs/dev/RELEASE.md](../dev/RELEASE.md)), nicht `-update`. Vor `v1.0.0`
  darf ein PR mit bewusstem Bruch (z. B. R5) die Basis mit Begründung mitändern.

## Nachtrag 2026-11-26 (R5a): Exit-Codes bei falschem Aufruf

- Ein falscher Aufruf (unbekannter Befehl oder Flag, Flag ohne Wert, fehlendes oder überzähliges Argument,
  widersprüchliche Flags) beendet **jeden Befehl mit 2**, `runnel health` mit **3** (Zustand unbekannt, wie
  Monitoring-Werkzeuge es erwarten). Nichts wird gestartet. Vorher war es 1 – bei `run` „Lauf fehlgeschlagen“, bei
  `validate` „Fehler gefunden“.
- `runnel validate`: 0 keine Fehler, 1 Fehler gefunden (mit `--strict` auch Warnungen), 2 nichts geprüft (falsche
  Argumente, Pfad fehlt, keine Dateien gefunden, ungültiges `--param` oder `--environment`). `runnel triggers`: 1 Fehler in
  Trigger-Dateien, 2 kein Projekt oder falscher Aufruf.
- Umsetzung in `internal/cli/root.go`: Fehler von Cobra beim Lesen der Flags (`SetFlagErrorFunc`) und beim Prüfen der
  Argumente und Flag-Gruppen (`Args` jedes Befehls) sind Aufruffehler; die Hilfe jedes Befehls nennt die Exit-Codes.

## Nachtrag 2026-11-29 (S43b): Metriken

- `GET /api/v1/metrics` und derselbe Inhalt unter `GET /metrics` (Standardpfad von Prometheus, außerhalb von
  `/api/v1`) sind **öffentlich**, wie `/health`. Zugesagt sind das Textformat 0.0.4, die Namen der Metriken, ihr Typ,
  die Namen der Labels mit ihren Werten (`status`: `succeeded`, `failed`, `cancelled`; `trigger`: `editor`, `cron`,
  `interval`, `file`, `http`, `error`, `other`; `state`: `enabled`, `disabled`, `error`) und die Grenzen des
  Histogramms `runnel_run_duration_seconds`.
- Additiv (in jeder Minor-Version erlaubt): neue Metriken, neue Werte eines Labels (z. B. ein neuer Trigger-Typ),
  neue Labels nur an neuen Metriken. Ein neues Label an einer bestehenden Metrik oder andere Grenzen des Histogramms
  sind ein Bruch, weil sie die Zeitreihen der Nutzer ändern.
- Labels tragen nie Pfade, Namen von Dateien, Workflows oder Triggern, Parameter oder Secrets.

## Nachtrag 2026-12-06 (S88): Mindestversion von Runnel für Plugins

- `plugin.yaml` kennt das optionale Feld `requires`, z. B. `requires: ">=1.2"` oder `">=1.2.3"`: die älteste Version
  von Runnel, mit der das Plugin läuft. Nur `>=` mit zwei oder drei Zahlen ist erlaubt; andere Formen (`^1.2`,
  Bereiche, Obergrenzen) sind ein Fehler. So kann eine spätere Version weitere Formen additiv zulassen.
- Geprüft wird beim Lesen der Datei (`model.ReadPlugin`), also an einer Stelle für `validate`, Editor, `runnel run`,
  Server, Dienst und `runnel plugins`. Ist Runnel älter, ist das ein Fehler an `requires` und das Plugin wird nicht
  geladen, wie bei jedem anderen Fehler in `plugin.yaml`.
- Eine Vorabversion zählt als ihre Version: `v1.2.0-rc.1` und Builds zwischen zwei Tags (`v1.2.0-rc.1-12-g0fce864`)
  erfüllen `>=1.2`, damit Plugins schon im Release Candidate getestet werden können. Ein Build ohne lesbare Version
  (`dev`) prüft nicht und warnt nur.
- Eine Obergrenze gibt es nicht: Inkompatible Major-Versionen trennt `protocolVersion` im Handshake (ADR 0019).
- Die Mindestversion für ein Projekt (`project.yaml`) ist ein eigenes Thema und nicht Teil davon.

## Nachtrag 2026-12-06 (S89): Mindestversion von Runnel für Projekte

- `project.yaml` kennt `requires` mit derselben Form und denselben Regeln wie `plugin.yaml` (Nachtrag S88). Ist Runnel
  älter, ist das ein Fehler an `requires` beim Laden des Projekts: `validate` meldet ihn, `runnel run` startet nicht
  (Exit-Code 2), der Server startet keine Trigger und meldet den Fehler in `/api/v1/health` (`degraded`), wie bei jedem
  anderen Fehler in `project.yaml`.
- `runnel init` und das Anlegen eines Projekts im Editor tragen `requires` mit Major- und Minor-Version des laufenden
  Runnel ein (`v1.2.3` → `">=1.2"`); ein Build ohne Version (`dev`) lässt das Feld weg. Wer neuere Funktionen nutzt,
  hebt den Wert von Hand an. Eine Warnung, wenn ein Projekt Felder oder Typen nutzt, die neuer sind als `requires`,
  bräuchte die Version je Feld und kommt später, falls nötig.
- Weil die Dateien streng sind, muss das Feld schon in 1.0 lesbar sein: Ein erst später eingeführtes `requires` hätte
  Runnel 1.0 nur als unbekanntes Feld gemeldet.

## Nachtrag 2026-12-06: Unbekannte Werte in Ausgaben

Abschnitt 3 erlaubt neue Werte in einer Auswahl und verlangt von Lesern, unbekannte **Schlüssel** zu ignorieren. Für
Ausgaben von Runnel (JSON der CLI wie `runnel runs --json`, öffentliche Endpunkte, Release-Dateien) gilt das ebenso für **Werte**; dafür
unterscheiden wir offene und geschlossene Wertemengen.

- **Offen** – neue Werte dürfen in jeder Minor-Version dazukommen: `trigger` eines Laufs (neue Trigger-Arten),
  `status` und `reason` einer Action in `GET /runs/{id}`, die Namen der Prüfungen in `/health` (`checks[].name`), die
  Typen im Katalog. Für die internen Endpunkte (z. B. Ergebnis der Links) gilt ohnehin keine Zusage.
  Leser behandeln einen unbekannten Wert als „anderer“, zeigen ihn unverändert an und brechen nicht ab.
- **Geschlossen** – ein neuer Wert ist ein Bruch und kommt nur mit einer Major-Version: `status` eines Laufs
  (`running`, `succeeded`, `failed`, `cancelled`), der Gesamtstatus von `/health` und der Status jeder Prüfung (`ok`,
  `degraded`, `fail`) mit ihren Statuscodes, die Exit-Codes. Darauf bauen Skripte und Monitoring Entscheidungen. Ein
  neuer Zwischenzustand eines Laufs (z. B. „wartet auf einen freien Platz“) bleibt `running` und kommt als neuer
  Schlüssel dazu.
- Labels der Metriken regelt der Nachtrag S43b; neue Werte dort sind schon additiv.
- `docs/dev/API.md` fasst das in den Grundsätzen zusammen (Zeile „Werte“) und kennzeichnet die geschlossenen
  Wertemengen dort, wo sie beschrieben sind. Was nicht als geschlossen gekennzeichnet ist, ist offen.

## Nachtrag 2026-12-13: JSON-Ausgaben der CLI in der Basis (#620)

- Die Basis in `internal/cli/testdata/contract/` umfasst auch die JSON-Ausgaben der CLI: je Befehl mit `--json` eine
  Datei `cli-*.golden.json` (`run`, `runs`, `health`, `version`, `service install`, `service status`, `secret copy`).
  `TestCLIOutputGoldens` erzeugt sie aus den Typen, die die Befehle ausgeben, mit einem Beispielwert in jedem Feld.
- Verglichen werden nur Schlüssel und JSON-Typen. `type`, `default` und Werte in Listen sind in diesen Dateien
  Beispiele; neue Werte regelt der Nachtrag „Unbekannte Werte in Ausgaben“. Geschlossene Wertemengen prüft der Test
  nicht, sie sind in `docs/dev/API.md` beschrieben.
- Erste Basis ist der Stand von `v1.0.0-rc.2`, an dem sich bis `v1.0.0` nichts an den Ausgaben ändert; der Release
  von 1.0 erneuert sie wie die übrigen Dateien.

## Nachtrag 2026-12-13: Beispiele von 1.0 im Vertragstest (#621)

- Die Beispiele von 1.0 liegen als feste Kopie in `internal/cli/testdata/contract/v1/examples/` (Stand
  `v1.0.0-rc.2`, an dem sich bis `v1.0.0` nichts ändert). Die Beispiele unter `examples/` dürfen sich in 1.x weiter
  ändern; geprüft wird die Kopie.
- `validate`: Dieselben Fehler bleiben an derselben Stelle, kein neues Problem; neu erlaubt ist nur eine Warnung zu
  Abgekündigtem (Abschnitt 4). Texte zählen nicht.
- „Gleich laufen“ heißt: derselbe Status (`succeeded`, `failed`, `notStarted`) und dieselben Outputs je Workflow und
  Pipeline in fester Reihenfolge, dieselben angelegten Dateien. Ordner, Datum und Dauer sind ersetzt. Beispiele, die
  vom Betriebssystem abhängen (`powershell`, `program`), Netz oder Server brauchen (`http`, `mail`, `transfer`)
  oder mit Absicht Fehler haben (`broken`), laufen nicht mit; `validate` prüft sie.
- Die Kopie und ihre Ergebnisse ändern sich nur mit einer Major-Version ([RELEASE.md](../dev/RELEASE.md)).

## Nachtrag 2026-12-14: Transkripte des Plugin-Protokolls (#622)

- Die Transkripte liegen in `internal/plugin/testdata/protocol/` (`handshake.txt`, `action.txt`, `stream.txt`,
  `cancel.txt`), Stand `v1.0.0` (an `internal/plugin` und `internal/jsonrpc` hat sich seit `v1.0.0-rc.2` nichts
  geändert). Format und Plugin (`golden`) sind die der SDKs, damit es wirklich dieselben Dateien sind: Das Go- und das
  Rust-SDK bestehen `handshake.txt`, `action.txt` und `stream.txt` unverändert; `cancel.txt` braucht in ihrem Plugin
  `golden` noch eine wartende Action.
- `TestTranscripts` spielt die Seite des Plugins ab und prüft die Nachrichten des Hosts: Jeder Schlüssel des
  Transkripts muss da sein, mit gleichem Wert; neue Schlüssel sind erlaubt. Werte, die vom Rechner abhängen, stehen
  als `"<any>"`.
- Runnel hält das Original; die SDKs kopieren es (offene Arbeit P5 in `docs/PLUGINS-ROADMAP.md`). Die Transkripte
  ändern sich nur mit einer neuen Version des Protokolls.
