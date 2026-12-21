# ADR 0021: Unter-Pipelines in Pipelines – Mapping und Executor

- **Status:** Angenommen
- **Datum:** 2026-11-22
- **Bezug:** [ADR 0008 – Ausführungsvarianten](0008-ausfuehrungsvarianten.md) (Executor-Transforms, Mappings,
  Ergebnis-Datensätze, Nachtrag S25b), [ADR 0017 – Sub-Workflows](0017-sub-workflows.md),
  [ADR 0007 – Typsystem](0007-typsystem-pipelines.md), [ADR 0013 – Typnamen](0013-typnamen-namensraeume.md),
  [ADR 0009 – Begriff Link](0009-begriff-link.md), Roadmap S25 (Teil)

## Kontext

ADR 0008 plant zwei Arten, eine Pipeline **aus einer Pipeline** heraus auszuführen:

- **Executor-Transforms** (`core.pipeline-executor`, `core.workflow-executor`, Roadmap S25): eine Unter-Pipeline bzw.
  ein Unter-Workflow **je Datensatz oder Gruppe**, mit den Ausgängen `main`, `results`, `output` und `error`.
- **Mappings** („später“): eine wiederverwendbare Unter-Pipeline mit definiertem Ein- und Ausgang, im Editor als ein
  Transform dargestellt.

Beide berühren dieselben Fragen. Wie erhält eine Unter-Pipeline Datensätze, und wie gibt sie sie zurück? Wie hängt
sie an Engine, Prüfung, Typsystem und Log? Wie erscheint sie im Canvas? Wird der Executor zuerst gebaut, legt er
Antworten fest, die für Mappings nicht passen. Diese ADR entscheidet beides gemeinsam.

Stand heute:

- **Aufrufe aus Workflows:** `core.run-pipeline` ruft eine Pipeline aus einem Workflow auf (ADR 0017, Nachtrag S18).
  Datensätze gehen über `records` und `core.from-result` hinein und über `core.to-result` und `output.records` heraus
  (bis R5b `rows` und `output.rows`). Beide
  Richtungen sind Listen im Speicher (ADR 0008, Nachtrag S24a).
- **Ziele:** Sie liegen immer im Projektordner und lassen sich mit `allowedTargets` einschränken (ADR 0008, Nachtrag
  S25b).
- **Pipeline-Engine:** eine Goroutine je Transform, gepufferte Kanäle mit Batches und Backpressure.
- **Links:** Es gibt Daten- und Fehler-Links. `info` ist für Lookups (S23) reserviert (umgesetzt mit S23b1, siehe Nachtrag, Abschnitt „Info-Links“). Verschiedene Ausgänge eines
  Transforms gibt es bisher nur bei `core.switch`: Felder mit `format: runnel-target` (`to:`) nennen die Transforms,
  zu denen ein Daten-Link führt.

## Entscheidung

### 1. Zwei Arten, ein Unterbau

| | Mapping | Pipeline-Executor |
|---|---|---|
| Läufe der Unter-Pipeline | **einer** je Lauf der äußeren Pipeline | **einer je Datensatz oder Gruppe** |
| Datensätze | strömen durch (Backpressure wie zwischen Transforms) | je Lauf eine Liste (Datensatz bzw. Gruppe) |
| Parameter | fest bzw. aus Variablen | je Lauf, auch aus dem Datensatz (`{{ record.kdnr }}`) |
| typischer Zweck | wiederverwendbarer Baustein, z. B. „Adressen bereinigen“ | z. B. je Kunde eine Detail-Pipeline |

Beide nutzen denselben Unterbau in `internal/runs`:

- Das Ziel wird aufgelöst und abgesichert (S25b).
- Die Parameter werden geprüft (wie `CheckGivenParams`).
- Ein Selbstaufruf wird erkannt, auch über andere Pipelines (wie bei Workflows).
- Log und Zähler werden an den Aufrufer weitergereicht.

### 2. Ein- und Ausgang: `core.from-result` und `core.to-result`

Eine Unter-Pipeline erhält ihre Datensätze über **`core.from-result`** und gibt sie über **`core.to-result`** zurück,
egal ob sie aus einem Workflow, als Mapping oder von einem Executor aufgerufen wird. So bleibt eine Pipeline in allen
drei Fällen dieselbe Datei und lässt sich auch einzeln starten.

- **Als Mapping** sind beide Transforms Stromanschlüsse: Was beim Mapping ankommt, gibt `core.from-result` batchweise
  weiter. Was `core.to-result` erreicht, gibt das Mapping weiter. Die Grenze `maxRows` gilt dabei nicht, denn es wird
  nichts gesammelt.
- **Aus Workflow und Executor** bleibt es bei Listen wie seit S24a.
- Die Beschriftungen werden allgemeiner: „Records from Caller“ und „Records to Caller“ statt „… Workflow“. Typnamen und
  Dateien bleiben unverändert.
- Eine Unter-Pipeline für ein Mapping hat **genau ein** `core.from-result` und **höchstens ein** `core.to-result`.
  Ohne `core.to-result` ist das Mapping ein Endpunkt, z. B. eine Pipeline, die nur schreibt.

### 3. Mapping: Transform `core.run-pipeline`

Das Mapping ist der **Transform `core.run-pipeline`**. ADR 0013 erlaubt denselben Typnamen für Action und Transform.
Die Bedeutung ist dieselbe: Diese Pipeline ausführen, hier mit dem Datenstrom als Ein- und Ausgang.

```yaml
- id: clean
  type: core.run-pipeline
  with:
    pipeline: pipelines/clean-addresses.pipeline.yaml
    params:
      COUNTRY: DE
```

Seit ADR 0032 nennt `pipeline` den Namen (`clean-addresses`), siehe Nachtrag, Abschnitt „Ziele über Namen“.

- **Engine:** Die Unter-Pipeline läuft im selben Prozess als eigener Lauf mit eigener Lauf-ID. `parent_run_id` folgt
  mit S26. Die Kanäle des Mappings werden mit `core.from-result` bzw. `core.to-result` der Unter-Pipeline verbunden,
  die Backpressure bleibt durchgehend. Ein Abbruch des äußeren Laufs bricht die Unter-Pipeline ab. Scheitert die
  Unter-Pipeline, scheitert der Transform.
- **Fehler-Link:** Datensätze, die in der Unter-Pipeline auf einen Fehler-Link gehen, bleiben dort. Das Mapping hat
  selbst keinen Fehler-Link; Fehler werden in der Unter-Pipeline behandelt.
- **Typsystem:** Das Schema am Ausgang ist das Schema, das bei `core.to-result` der Unter-Pipeline ankommt. `Init` der
  Unter-Pipeline läuft mit dem eingehenden Schema des Mappings als Schema von `core.from-result`. Damit melden
  Tippfehler in Feldnamen auch durch die Unter-Pipeline hindurch (ADR 0007).
- **Zähler und Log:** Am Knoten stehen die Zähler des Mappings: gelesen, geschrieben. Das Log der Unter-Pipeline
  erscheint mit Präfix `<mapping-id>/<transform>: `, wie bei Aufrufen aus Workflows (umgesetzt als `<pipeline>/<transform>: `
  im Log des Mappings, siehe Nachtrag).

### 4. Pipeline-Executor: `core.pipeline-executor`

Wie in ADR 0008 (Abschnitt 3a), mit diesen Festlegungen:

- `groupBy: none | size | field`, `groupSize`, `groupField`. Je Gruppe läuft die Unter-Pipeline einmal, ihre
  Datensätze kommen als Liste über `core.from-result`.
- `params` werden je Lauf ausgewertet. `record` ist der erste Datensatz der Gruppe.
- **Ausgänge wie bei `core.switch`:** Die Konfigurationsfelder `results` und `rows` (`format: runnel-target`) nennen
  die Transforms, zu denen ein Daten-Link führt. `results` erhält einen Datensatz je Lauf (`runId`, `status`, `rows`,
  `durationMs`, `error` und die Parameter). `rows` erhält die Datensätze aus `core.to-result`. Alle übrigen
  Daten-Links erhalten die Eingangsdatensätze unverändert (`main`). Gruppen, deren Lauf scheitert, gehen auf den
  Fehler-Link.
  - Pipeline-Links brauchen so **keine neue Link-Art und kein neues Feld**.
  - Der Canvas beschriftet die Links mit dem Namen des Ausgangs; dafür ist vorher ein Mockup nötig.
- `copies` (Standard 1) begrenzt die gleichzeitigen Läufe.
- `core.workflow-executor` folgt demselben Muster, mit den `outputs` des Workflows statt `rows`.

### 5. Grenzen und Prüfung

- **Verschachtelung:** höchstens 10 Ebenen (Mapping in Mapping in …). Ein Selbstaufruf ist ein Fehler, schon bei
  `validate`, wenn die Pfade fest sind.
- **Feste Ziele** prüft `validate` vollständig: Datei, Parameter, genau ein `core.from-result` bei Mappings, Schema.
  Dynamische Ziele (S25b) prüft der Lauf; das Mapping nennt seine Pipeline nur fest (siehe Nachtrag, Abschnitt
  „Umsetzung des Mappings“).
- **Executor:** Die Zahl der Läufe ist nur durch die Eingabe begrenzt. Jeder Lauf hat die Grenzen seiner Pipeline.
  `results` und `rows` liegen nicht im Speicher, sondern strömen weiter.

### Sicherheit

Es entsteht keine neue Netzwerk- oder Sicherheitsgrenze. Ziele folgen S25b: nur Dateien des Projekts, bei dynamischen
Zielen `allowedTargets`. Neu ist, dass Parameter aus **Datensätzen** kommen können (Executor), also aus Dateien oder
Antworten von außen. Dynamische Ziele des Executors ohne `allowedTargets` meldet `validate` deshalb wie bei Actions als
Warnung. Grenzen gegen unbeschränkte Läufe: Verschachtelungstiefe und `copies`.

## Betrachtete Alternativen

Abgestimmt mit dem Maintainer am 2026-11-22.

- **Eigener Name `core.mapping`** (wie in Hop und ADR 0009): verworfen. `core.run-pipeline` als Transform passt zur
  gleichnamigen Action und sagt, was geschieht. Im Text heißt der Baustein weiter „Mapping“.
- **Eigene Ein- und Ausgänge `core.mapping-input`/`core.mapping-output`** mit fest deklarierten Feldern (wie Hop):
  verworfen. Sie wären strenger, aber eine Pipeline wäre dann nicht mehr zugleich aus Workflows und vom Executor
  aufrufbar.
  Felder umbenennen am Ein- und Ausgang wie in Hop regelt der Nachtrag, Abschnitt „Felder umbenennen“, am Transform selbst.
- **Executor als Option des Mappings** (`core.run-pipeline` mit `per: all | record | group`): verworfen. Ausgänge,
  Parallelität und Parameter je Lauf unterscheiden sich deutlich. Die Executor-Namen bleiben wie in ADR 0009.

## Reihenfolge der Umsetzung

1. Mapping (Engine und Prüfung)
2. Mockup für Mapping-Knoten und Executor-Ausgänge
3. Mapping im Editor
4. Executor je Datensatz
5. Gruppen und `results`
6. Workflow-Executor

Die Schritte und ihre Nummern stehen in der Roadmap.

## Konsequenzen

**Positiv**
- Eine Pipeline ist an einer Stelle definiert und auf drei Wegen aufrufbar: aus Workflows, als Mapping, vom Executor.
- Keine neue Link-Art: Ausgänge folgen dem bekannten Muster von `core.switch`.
- Feldprüfung und Typen gehen durch Mappings hindurch; Fehler fallen beim Entwerfen auf, nicht erst im Lauf.

**Negativ / zu beachten**
- `core.from-result`/`core.to-result` haben je nach Aufrufer zwei Betriebsarten (Liste bzw. Strom). Das muss in Doku
  und Panel klar erkennbar sein.
- Verschachtelte Läufe machen Log und Zähler tiefer. Bis S26 (Lauf-Historie mit `parent_run_id`) sieht man die
  Unter-Pipeline nur über das Log.
- Mapping und Executor im Canvas brauchen ein Mockup, bevor Editor-Teile umgesetzt werden.

## Nachtrag (zusammengefasst 2026-12-20)

Zusammengefasst aus den Nachträgen vom 2026-11-23 (S23b1, S23c), 2026-12-08 (ADR 0032) und 2026-12-20 (#789, S56),
ergänzt am 2026-12-21 um die Umsetzung des Mappings (S56); der Anlass steht je Abschnitt in Klammern.

### Info-Links (S23b1)

Abgestimmt mit dem Maintainer (Mockup S23b).

- **Bedeutung:** Ein Info-Link (`type: info`) bringt Nachschlagedaten zu einem Transform, der sie annimmt
  (`InfoInput` in der Definition, z. B. `core.stream-lookup`). Je Transform genau einer; ein Info-Link zu einem anderen
  Transform, ein zweiter oder ein fehlender ist ein Fehler bei `validate` und vor dem Lauf. Der Quell-Transform gibt
  die Datensätze wie über jeden Daten-Link weiter.
- **Ausführung:** Der Info-Link wird nicht mit den Daten-Links zusammengeführt. Der Transform liest ihn über
  `Output.Info()` bis zum Ende, bevor er seine Daten-Links liest; bis dahin warten diese (Backpressure). Kommen
  Nachschlagedaten und Daten-Links aus demselben Transform, auch weiter vorn im Graph, würde der gemeinsame Vorgänger
  bei vollen Puffern stehen bleiben; das ist deshalb ein Fehler. Transforms mit Info-Link laufen nur in einer Kopie.
- **Schema und Zähler:** `Init` erhält das Schema des Info-Links getrennt (`InitContext.Info`, Prüfung mit `UseInfo`);
  `/validate` liefert es als `schemas.<id>.info`. Datensätze über den Info-Link zählen nicht als „read“, sondern als
  `Counts.Info` („lookup N“ im Log); am Link selbst stehen sie wie bei jedem Link.
- **Grenze:** `core.stream-lookup` hält die Nachschlagedaten im Speicher, höchstens `maxRecords` (Standard 100.000);
  mehr hält die Pipeline an. Für größere Tabellen ist `db.lookup` gedacht.

### Getrennte Eingänge (S23c)

- **Bedeutung:** Transforms mit `NamedInputs` (z. B. `core.merge-join`) lesen jeden eingehenden Daten-Link für sich,
  nach der ID des Transforms, von dem er kommt (`Output.Input(from)`), statt alle als einen Strom. Die Konfiguration
  nennt diese Transforms in Feldern mit dem Format `runnel-source` (bei `core.merge-join` `left` und `right`); `Init`
  erhält die Schemas der Eingänge einzeln (`InitContext.Inputs`).
- **Ausführung:** Der Transform liest die Eingänge im Gleichschritt. Kommen zwei Eingänge aus demselben Transform, auch
  weiter vorn im Graph, könnte er an vollen Puffern stehen bleiben; das ist wie bei Info-Links ein Fehler bei `validate`
  und vor dem Lauf.
- **`core.merge-join`:** Beide Eingänge müssen nach den Schlüsseln aufsteigend sortiert sein (wie mit `core.sort`,
  leere Werte zuletzt); sonst hält die Pipeline mit einer Meldung an. Join-Arten `inner`, `left` und `full`; `right`
  gibt es bewusst nicht – dafür die Eingänge tauschen. Gleiche Schlüssel auf beiden Seiten ergeben alle Kombinationen.
  Felder gleichen Namens behalten den Wert des linken Datensatzes.

### Ziele über Namen (ADR 0032)

Die Executor-Transforms und der Transform `core.run-pipeline` (geplant) nennen ihr Ziel wie die Actions über den
**Namen**, nicht über einen Pfad: `pipeline: clean-addresses` statt `pipeline: pipelines/clean-addresses.pipeline.yaml`
([ADR 0032](0032-einheitliche-dateien-und-namen.md), Abschnitt 3; `allowedTargets` mit Mustern für Namen, ADR 0008,
Nachtrag 2026-12-08). Die Beispiele oben mit Pfaden gelten sinngemäß.

### Stand der Engine für Mappings (#789)

Vorbereitet mit dem Umbau der Pipeline-Engine ohne neue Funktion (#765):

- **Struktur einmal je Pipeline:** Die Struktur der Links (Index der Transforms, ein- und ausgehende Links, Info-Links,
  Ziele und Reihenfolge für `Init`) leitet `Prepare` einmal ab (`graph.go`). Ein Lauf legt nur noch Kanäle und Zähler
  an.
- **Ein- und Ausgang zum Aufrufer an einer Stelle:** Was `core.from-result` weitergibt und was `core.to-result` sammelt,
  hält im Lauf ein eigener Typ (`caller` in `run.go`), vorerst als Listen. Das Mapping ersetzt dort die Listen durch
  Ströme; eine blockierende Senke ergibt die Backpressure bis in die äußere Pipeline.
- **Schon vorhanden:** Abbruch über den Kontext des Laufs; Log und Zähler über den `Observer`, mit Präfix wie bei
  Aufrufen aus Workflows (`internal/runs/prepare`).
- **Kommt mit dem Mapping:** Ein- und Ausgang als Strom (dafür ändert sich `Output.Rows`), das Schema des Eingangs für
  `Init` von `core.from-result`, die Tiefe von höchstens 10 Ebenen und der Selbstaufruf in `internal/runs/prepare`.
  Der Executor erzeugt je Lauf neue Instanzen der Transforms über `Prepare`, weil sich die Parameter je Lauf ändern.

### Felder umbenennen am Ein- und Ausgang (S56)

Abgestimmt mit dem Maintainer nach dem Vergleich mit Hop, dessen Simple Mapping Felder am Ein- und Ausgang umbenennt.

- **Zweck:** Eine Unter-Pipeline erwartet ihre Feldnamen (z. B. `street`), die äußere Pipeline hat andere (z. B.
  `kdStrasse`). Ohne Umbenennen am Transform bräuchte es davor und danach je ein `core.select-fields`, und dieses
  entfernt alle nicht genannten Felder.
- **Felder:** Der Transform `core.run-pipeline` erhält die optionalen Felder `input` und `output`, Listen von
  `{ name, as }` wie `fields` von `core.select-fields` (gleiche Formate `runnel-field` und `runnel-new-field`, also
  dieselben Vorschläge im Editor):
  - `input`: `name` ist ein Feld der eingehenden Datensätze, `as` sein Name in der Unter-Pipeline (bei `core.from-result`).
  - `output`: `name` ist ein Feld, das bei `core.to-result` der Unter-Pipeline ankommt, `as` sein Name in der äußeren
    Pipeline.

  ```yaml
  - id: clean
    type: core.run-pipeline
    with:
      pipeline: clean-addresses
      input:
        - { name: kdStrasse, as: street }
        - { name: kdOrt, as: city }
      output:
        - { name: street, as: kdStrasse }
        - { name: city, as: kdOrt }
        - { name: valid, as: addressValid }
  ```

- **Kein Umbenennen zurück von selbst:** `output` nennt jede Rückbenennung ausdrücklich. Hop kann die Namen von
  `input` am Ausgang umkehren; das ist bei uns verworfen, weil die Unter-Pipeline Felder entfernen, ersetzen oder neu
  anlegen kann und die Umkehr dann nicht mehr eindeutig ist. Die Datei zeigt so ohne Wissen über die Unter-Pipeline,
  welche Namen herauskommen.
- **Nur umbenennen:** Nicht genannte Felder gehen unverändert durch. Ein umbenanntes Feld behält seinen Platz in der
  Reihenfolge (ADR 0007). Auswählen und Entfernen bleibt bei `core.select-fields`.
- **Prüfung** (`validate` und vor dem Lauf, mit Position der Zeile):
  - `name` muss im Schema am Eingang (`input`) bzw. bei `core.to-result` der Unter-Pipeline (`output`) vorkommen, wenn
    dieses Schema geschlossen ist; sonst gilt dieselbe Meldung wie bei anderen Feldern mit `runnel-field`.
  - Zwei Einträge mit demselben `name` oder demselben Ergebnis, oder ein `as`, das ein Feld trägt, das nicht selbst
    umbenannt wird, sind Fehler (wie „would exist twice“ bei `core.select-fields`).
- **Typsystem:** `Init` der Unter-Pipeline erhält das Schema des Eingangs mit den Namen aus `input`. Das Schema am
  Ausgang ist das Schema bei `core.to-result` mit den Namen aus `output`. Die Prüfung durch die Unter-Pipeline hindurch
  (Abschnitt 3) bleibt damit erhalten.
- **Im Lauf:** Fehlt einem Datensatz ein genanntes Feld, wird nichts umbenannt; das ist kein Fehler. Ist das Schema
  offen und trägt ein Datensatz schon ein Feld mit dem Namen aus `as`, ersetzt der umbenannte Wert dieses Feld; das
  Log meldet es einmal je Lauf als Warnung. Das Umbenennen geschieht im Anschluss zum Aufrufer (`caller` in `run.go`)
  am Datensatz selbst, ohne Kopie; S56 weist die Kosten je Datensatz mit einem Benchmark nach.
- **Reichweite:** Gilt für das Mapping. Der Pipeline-Executor (Abschnitt 4) übernimmt dieselben Felder für
  `core.from-result` und `rows`, wenn er umgesetzt wird. Die Action `core.run-pipeline` aus Workflows erhält sie
  nicht; dort entstehen die Datensätze in einem Ausdruck und lassen sich dort benennen.
- **Verworfen:**
  - eine Zuordnung `{ alt: neu }` statt der Liste: kürzer, aber anders als `core.select-fields` und ohne Platz für
    spätere Angaben je Feld;
  - deklarierte Felder mit Typ am Eingang der Unter-Pipeline: bleibt verworfen (siehe „Betrachtete Alternativen“).

### Umsetzung des Mappings (S56)

Präzisierungen bei der Umsetzung von Abschnitt 3 und 5 und des Abschnitts „Felder umbenennen“:

- **Nur feste Namen:** Der Transform `core.run-pipeline` nennt seine Pipeline mit festem Namen; `${…}` und `{{ … }}`
  in `pipeline` sind ein Fehler, `allowedTargets` gibt es am Mapping nicht. Abschnitt 5 („Dynamische Ziele prüft der
  Lauf“) gilt damit nur für den Executor: Das Schema durch die Pipeline hindurch muss vor dem Lauf feststehen. In
  `params` wird `${…}` aufgelöst; `{{ … }}` ist ein Fehler, denn es gibt keinen Datensatz, auf den es sich bezöge.
- **Vorbereiten mit dem Aufrufer:** `Init` des Transforms bereitet die Pipeline über `InitContext.Mappings`
  (`transform.Mappings`) mit dem Schema des Eingangs vor; Fehler darin (Datei, Parameter, Schema, genau ein
  `core.from-result`, höchstens ein `core.to-result`, Selbstaufruf, Tiefe) stehen als ein Fehler am Feld `pipeline`.
  `runnel validate` und der Editor nutzen dafür `check.Mappings` ohne Lauf, die Vorbereitung eines Laufs dieselbe
  Prüfung (`check.FindMapping`) und bereitet die Pipeline zusätzlich zum Lauf vor (`internal/runs/prepare`). Die
  Tiefe zählt die Pipelines unterhalb der äußeren: 10 Ebenen sind erlaubt, die elfte ist ein Fehler.
- **Strom statt Listen:** Der Lauf als Mapping bekommt einen `transform.Stream` (`Runner.RunStream`):
  `core.from-result` gibt dessen Batches weiter, `core.to-result` gibt jeden Datensatz an den Transform zurück, ohne
  `maxRecords` und ohne Kopie, wenn danach kein Link folgt.
- **Umbenennen:** `input` geschieht, wenn `core.from-result` den Datensatz übernimmt (`Stream.Received`), `output`,
  wenn er das Mapping verlässt; beides am Datensatz selbst (`Record.Rename`). Benchmark (`BenchmarkRename`, zwei von
  zehn Feldern): rund 190 ns je Datensatz ohne Speicher; `BenchmarkMapping` (100.000 Datensätze, kleine Puffer):
  mit Mapping und Umbenennen so schnell wie dieselben Transforms direkt in der Pipeline (je rund 1 µs je Datensatz).
- **Log:** Die Zeilen der Pipeline stehen im Log des Transforms mit `<pipeline>/<transform>: ` davor, wie bei Aufrufen
  aus Workflows (z. B. `[clean] clean-addresses/upper: read 3, written 3`).
- **Tests (ADR 0033):** Das Mapping wirkt nach außen, wenn seine Pipeline es tut (`Reach: ByContent`); in Tests von
  Pipelines gilt es wie andere Transforms mit Wirkung nach außen und braucht `allowExternal`.

### Umsetzung des Executors (S25c1)

Präzisierungen bei der Umsetzung von Abschnitt 4 für `groupBy: none` (`groupBy`, `groupSize`, `groupField` und
`results` folgen mit S25d):

- **Nur feste Namen:** Wie das Mapping nennt der Executor seine Pipeline mit festem Namen; dynamische Ziele (S25b)
  folgen, wenn nötig, mit einem eigenen Schritt. `validate` prüft damit Datei, Parameter, genau ein
  `core.from-result`, Selbstaufruf, Tiefe und das Schema vor dem Lauf.
- **Parameter je Datensatz:** Ein Wert in `params` mit `{{ … }}` wird je Lauf mit `record` ausgewertet und als Text
  übergeben, wie auf der Kommandozeile; ohne `{{ … }}` ist er fest. Die Prüfung ohne Lauf (`MappingCall.Check`) zählt
  die Parameter aus dem Datensatz als gegeben (`MappingCall.Later`), ohne ihren Wert zu prüfen; Pflicht und
  unbekannte Namen prüft sie wie beim Mapping. Felder in den Ausdrücken müssen im Eingang bekannt sein.
- **Ausgänge:** `rows` muss ein Ziel eines Daten-Links sein (Fehler mit Vorschlag). Die Engine kennt dafür ein Schema
  je Ziel (`InitContext.SchemaTo`): das Ziel von `rows` bekommt die Felder an `core.to-result` unter den Namen von
  `output`, alle übrigen Links die eingehenden Datensätze. `/validate` liefert es unter `targets` in `schemas`.
- **Reihenfolge:** Ein Datensatz geht auf `main`, wenn sein Lauf erfolgreich endete; jedes Ziel bekommt eine eigene
  Kopie. Scheitert ein Lauf (Parameter, Fehler der Pipeline), geht der Datensatz mit `_error` (`record <n>: …`) auf
  den Fehler-Link, ohne Fehler-Link hält die Pipeline an. Datensätze, die der Lauf schon an `rows` gab, bleiben dort.
- **Vorbereitung je Lauf:** Weil sich die Parameter je Datensatz ändern, bereitet jeder Lauf die Pipeline neu vor
  (die Datei liest sie einmal, geprüft und angelegt wird je Lauf). `BenchmarkExecutor` (1.000 Datensätze, `copies: 2`, Pipeline
  mit drei Transforms): rund 0,33 ms und 200 KB je Datensatz. Für große Eingaben ist ein Mapping schneller; der
  Executor lohnt, wenn die Pipeline je Datensatz andere Parameter braucht (Dateinamen, Abfragen).
- **Log:** Jeder Lauf schreibt das Log seiner Pipeline mit `<pipeline>/<transform>: ` davor; am Ende steht je Kopie
  `<n> runs of pipeline <name>: <n> succeeded, <n> failed; <n> records for rows`.
- **Noch nicht:** Zähler der inneren Transforms im Editor und die Beschriftung der Links (S25c2 nach Mockup).

### Gruppen und Ergebnisse des Executors (S25d)

Präzisierungen bei der Umsetzung von Abschnitt 4 für `groupBy`, `groupSize`, `groupField` und `results`:

- **Gruppen:** `size` bildet Gruppen aus `groupSize` aufeinanderfolgenden Datensätzen (die letzte kann kleiner sein),
  `field` aus aufeinanderfolgenden Datensätzen mit demselben Wert von `groupField` (Gleichheit wie bei
  `core.group-by`: 1 = 1.0, `null` eigene Gruppe). Gruppiert wird im Strom, ohne die Eingabe zu sortieren; wer alle
  Datensätze eines Werts zusammen braucht, sortiert vorher. `params` sehen den ersten Datensatz der Gruppe.
- **Speicher:** Eine Gruppe bleibt bis zum Ende ihres Laufs im Speicher, weil ihre Datensätze danach auf `main` oder
  auf den Fehler-Link gehen; höchstens 100.000 Datensätze. `groupSize` darüber ist ein Fehler, eine längere Folge
  gleicher Werte hält die Pipeline mit Meldung an.
- **Kopien:** Jede Kopie (`copies`) bildet ihre eigenen Gruppen. Bei `groupBy: field` mit mehr als einer Kopie warnt
  die Prüfung, weil Datensätze desselben Werts in verschiedene Gruppen geraten können (`InitContext.Copies`).
- **Felder einer anderen Art:** `groupSize` ohne `groupBy: size` und `groupField` ohne `groupBy: field` sind eine
  Warnung, kein Fehler, damit das Umschalten der Gruppe im Editor die Datei gültig lässt.
- **`results`:** ein Datensatz je Lauf, auch für gescheiterte: `runId` (leer, wenn der Lauf nicht starten konnte),
  `status` (`succeeded` | `failed`), `rows` (Datensätze an `rows` aus diesem Lauf), `durationMs`, `error` (leer bei
  Erfolg) und je Parameter aus `params` ein Feld als Text in der Reihenfolge der Namen; ein Parameter mit dem Namen
  eines dieser Felder fehlt dort. Das Schema steht vor dem Lauf fest (`SchemaTo`). `rows` und `results` dürfen nicht
  dasselbe Ziel nennen.
- **Leistung:** `BenchmarkExecutor` (1.000 Datensätze, Pipeline mit drei Transforms): je Datensatz rund 0,4 ms, mit
  `groupSize: 100` rund 10 µs je Datensatz, weil die Pipeline nur einmal je Gruppe vorbereitet wird.

### Workflow-Executor (S25e1)

Präzisierungen bei der Umsetzung von `core.workflow-executor` (Abschnitt 4, letzter Punkt), abgestimmt mit dem
Maintainer am 2026-12-21:

- **Felder:** `workflow` (fester Name wie beim Pipeline-Executor), `params`, `groupBy`, `groupSize`, `groupField`,
  `outputs` und `results`; `copies` begrenzt die gleichzeitigen Läufe. Gruppen, Parameter je Lauf, `results` und die
  übrigen Daten-Links (`main`) verhalten sich wie beim Pipeline-Executor; beide teilen denselben Code.
- **Nur Parameter:** Der Workflow bekommt die Datensätze der Gruppe nicht, nur die Parameter aus ihrem ersten
  Datensatz. Datensätze an einen Workflow zu geben bleibt offen.
- **`outputs` statt `rows`:** Je erfolgreichem Lauf geht ein Datensatz mit den `outputs` des Workflows als Feldern an
  den Transform unter `outputs`, in der Reihenfolge und mit den Typen der Datei des Workflows; das Schema steht vor
  dem Lauf fest. Ein Workflow ohne `outputs` ergibt eine Warnung. `results` hat kein Feld `rows`: `runId`, `status`,
  `durationMs`, `error`, dann die Parameter.
- **Ausführung:** Der Workflow läuft im selben Prozess als eigener Lauf, im Projekt und Environment der Pipeline, mit
  den Secrets und Plugins wie ein Aufruf mit `core.run-workflow`; er wird je Lauf vorbereitet. Sein Log steht mit
  `<workflow>/<action>: ` davor im Log des Transforms. Pipelines bekommen dafür die Registry der Actions
  (`PipelineSpec.Actions`). Ohne sie, in der Vorschau und in Tests von Pipelines, prüft `Init` den Workflow, der Lauf
  des Executors scheitert aber mit „running workflows is not available here“; so führen Vorschau und Tests keine
  Workflows mit Wirkung nach außen aus.
- **Kreise und Tiefe:** Die Kette der Aufrufe enthält Workflows und Pipelines gemeinsam. Ein Workflow, der über eine
  Pipeline sich selbst erreicht (Workflow → `core.run-pipeline` → Executor → derselbe Workflow), ist ein Fehler vor dem
  Lauf („workflow child calls itself (parent → child → main → child)“). Die Grenze von 10 Ebenen gilt für Mappings,
  Executors und Aufrufe von Pipelines aus Workflows über die ganze Kette; Aufrufe von Workflows untereinander
  (`core.run-workflow`) bleiben wie bisher ohne Grenze der Tiefe, nur Kreise sind ein Fehler.
- **Prüfung:** `validate` und der Editor finden den Workflow, prüfen Parameter (unbekannte, fehlende, ungültige feste
  Werte) und das Schema seiner Outputs ohne Lauf (`check.FindWorkflow`, `check.PipelineOptions`).
- **Leistung:** `BenchmarkWorkflowExecutor` (1.000 Datensätze, Workflow mit drei Actions): rund 0,8 ms je Datensatz, mit
  `groupSize: 100` rund 12 µs je Datensatz.

