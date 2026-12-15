# ADR 0033: Tests für Workflows und Pipelines

- **Status:** Angenommen
- **Datum:** 2026-12-14
- **Bezug:** [ADR 0014 – Descriptor und Schema](0014-action-descriptor-schema.md), [ADR 0019 – Plugin-Protokoll](0019-plugin-protokoll.md),
  [ADR 0020 – Relative Pfade](0020-relative-pfade.md), [ADR 0022 – Connections und Secrets](0022-connections-secrets.md),
  [ADR 0026 – Run-Historie](0026-run-historie.md), [ADR 0027 – Fehler-Workflow](0027-fehler-workflow.md),
  [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md), [ADR 0032 – Einheitliche Dateien und Namen](0032-einheitliche-dateien-und-namen.md),
  [ADR 0034 – Zusammengesetzte Bausteine](0034-zusammengesetzte-bausteine.md); Issues #593 (S117), #629

## Kontext

Workflows und Pipelines lassen sich heute nur prüfen (`runnel validate`) oder echt ausführen. Ob eine Pipeline nach
einer Änderung noch dieselben Daten liefert oder ein Workflow noch denselben Weg nimmt, sieht man erst im Betrieb. Bei
gewachsenen Projekten traut sich dann niemand mehr an Änderungen. Apache Hop löst das mit „Unit Tests“: feste
Eingabedaten, erwartete Ausgaben, Vergleich.

Ein Test darf dabei nichts nach außen bewirken: keine Mail senden, keine Tabelle ändern, keine Datei überschreiben.
Er soll ohne echte Secrets laufen, damit er auch in einer CI (GitHub Actions, Azure DevOps) läuft.

Der Maintainer hat Ansatz und offene Fragen am 2026-12-12 in #593 entschieden. Diese ADR hält sie fest und legt die
Einzelheiten fest, die die Umsetzung (S117a–c, Editor nach Mockup) braucht.

## Entscheidung

### 1. Datei und Art

- **Datei** `<name>.test.yaml` mit `kind: Test` an beliebiger Stelle im Projekt (ADR 0032, neue Zeile der Tabelle);
  `tests/` ist nur ein Vorschlag. Name aus dem Dateinamen, eindeutig unter den Tests.
- **Eine Datei ist ein Test.** Mehrere Fälle für dasselbe Ziel sind mehrere Dateien; eine Liste von Fällen in einer
  Datei lässt sich später additiv ergänzen.
- **Ziel über den Namen** wie beim Trigger: `workflow: <name>` **oder** `pipeline: <name>`, genau eines. Ein Pfad statt
  eines Namens ist ein Fehler mit Hinweis (ADR 0032, Abschnitt 3).
- **Eingaben des Laufs:** `params` (geprüft wie bei `runnel run`) und `environment` (Name; ohne Angabe das
  `defaultEnvironment` des Projekts). Variablen kommen nur aus dem Environment.
- **Testdaten** liegen frei im Projekt; Pfade sind relativ zum Projektordner (ADR 0020) und bleiben in ihm.
- `description` (Text) und `timeout` (Dauer, Standard `5m`) sind optional.

```yaml
# tests/numbers-even.test.yaml
apiVersion: runnel/v1
kind: Test
description: Keeps only even numbers.
pipeline: numbers
params:
  LIMIT: 10
inputs:
  read-numbers:
    file: tests/data/numbers.csv
  read-limits:
    path: tests/data/limits.xlsx   # read by excel.input with its own settings
expect:
  write-even:
    file: tests/data/even.csv
    order: any
    tolerance: 0.001
    ignore: [loadedAt]
```

```yaml
# tests/archive-empty-day.test.yaml
apiVersion: runnel/v1
kind: Test
workflow: daily-archive
params:
  DAY: "2026-12-01"
mocks:
  list-files:
    output: []
  notify:
    output: { status: sent }
expect:
  status: success
  outputs:
    archived: 0
    note: "{{ value startsWith 'nothing' }}"
  ran: [start, list-files, notify]
  skipped: [zip, upload]
```

### 2. Austausch vor dem Start, Engines unverändert

`runnel test` bereitet den Lauf wie `runnel run` vor (gemeinsam über `internal/runs/prepare`) und tauscht danach
einzelne Bausteine aus. Die Engines kennen keine Testläufe.

**Pipelines:**

- **`inputs`:** Transform-ID → `file` (CSV mit Kopfzeile in UTF-8, oder JSON als Liste von Objekten; erkannt an der
  Endung) oder `records` (Liste von Objekten in der Testdatei). Der Transform liest dann nicht von außen, sondern gibt
  diese Datensätze mit seinem bisherigen Ausgangsschema weiter; Werte werden in die Typen des Schemas umgewandelt,
  ein nicht umwandelbarer Wert ist ein Fehler mit Zeile und Feld. Erlaubt für Transforms ohne eingehenden Datenlink
  und für Transforms, die beim Lauf von außen nachschlagen (z. B. `db.lookup`, dann als Tabelle der
  Nachschlagedaten).
- **`inputs` mit `path` (nur Dateiquellen):** Statt fester Datensätze liest eine Quelle, die eine Datei liest
  (`csv.input`, `excel.input`, `json.input`, `xml.input` und weitere mit einem Feld `path`), mit ihren eigenen
  Einstellungen (Blatt, Kodierung, Trenner, Datums- und Zahlenformate, `fields`) eine Testdatei:
  `read-orders: { path: tests/data/orders.xlsx }`. Ersetzt wird nur der Wert von `path`; so prüft der Test auch, wie
  die Datei gelesen wird. Welche Quellen das erlauben, sagt ein Merkmal im Descriptor (S117a). `path` schließt `file`
  und `records` aus; für `expect` gibt es `path` nicht.
- **`expect`:** Transform-ID → `file` oder `records`, dazu `order` (`exact` Standard, oder `any`), `tolerance` (absolute
  Abweichung für Zahlen, Standard `0`) und `ignore` (Felder, die nicht verglichen werden). Runnel fängt die Datensätze
  ab, die dieser Transform weitergibt. Ein Ziel (Kategorie `output`) schreibt dabei nicht, sondern übergibt seine
  Eingabe dem Vergleich.
- **Ziele ohne Eintrag in `expect` verwerfen ihre Daten** (Entscheidung 1 vom 2026-12-12). Ein Test schreibt nie in
  echte Dateien, Tabellen oder Mappen.
- Quellen ohne Eintrag in `inputs`, die von außen lesen, brauchen eine Freigabe (`allowExternal`, Abschnitt 3); sonst
  scheitert der Test vor dem Start mit klarer Meldung.

**Workflows:**

- **`mocks`:** Schritt-ID → `output` (beliebiger Wert, wird `results.<id>.output`) oder `error` (Text; der Schritt
  scheitert damit, `onError` des Schritts und die Links verhalten sich wie im Lauf). Der Schritt wird nicht
  ausgeführt; `forEach` ruft den Mock je Eintrag auf.
- **`expect`:** `status` (`success` oder `failed`), `outputs` (Name → Wert oder Ausdruck), `ran` und `skipped` (Listen
  von Schritt-IDs, der genommene Pfad; ein nicht genannter Schritt wird nicht geprüft). Ein Ausdruck in `outputs`
  ist eine Bedingung mit der Wurzel `value` (erhaltener Wert) und muss `true` ergeben.
- Jede Angabe in `expect` ist optional; ohne `status` wird `success` erwartet.

### 3. Wirkung nach außen

- **Merkmal im Descriptor:** `external: true` (ADR 0014, additiv) bei Actions und Transforms, die nach außen wirken
  oder von außen lesen: z. B. `mail.send`, `db.*`, `transfer.*`, `http.*`, `shell.*`, Datei-Actions, Quellen und Ziele
  mit Dateien oder Datenbanken. Die Liste der eingebauten Typen legt S117a fest; der Vertragstest prüft, dass jeder Typ
  das Merkmal bewusst setzt.
- **Zusammengesetzte Actions und Aufrufe** (`core.run-workflow`, `core.run-pipeline`) wirken nach außen, wenn ein
  Schritt ihres Inhalts es tut; ein Name aus einem Ausdruck gilt als „nach außen“.
- **Plugin-Typen gelten als „nach außen“**, solange das Plugin in `describe` nicht `external: false` erklärt
  (Erweiterung des Plugin-Protokolls, additiv; ADR 0019).
- **Ohne Mock bzw. Testdaten und ohne Freigabe scheitert der Test** vor dem Start, mit allen betroffenen Schritten in
  einer Meldung. Eine echte Ausführung ist nur über die Testdatei freigegeben: `allowExternal: [<id>, …]`
  (Entscheidung 2). Einen Schalter auf der Kommandozeile gibt es nicht.

### 4. Vergleich und Ausgabe

- **Werte** werden nach dem Typ verglichen: Zahlen mit `tolerance`, Zeitpunkte als Zeitpunkt (unabhängig von der
  Zeitzone der Schreibweise), Texte genau, Listen und Objekte rekursiv. Felder, die nur auf einer Seite stehen, sind
  ein Unterschied.
- **`order: any`** vergleicht die Datensätze als Multimenge; die Ausgabe nennt fehlende und überzählige Datensätze.
- **Ausgabe je Unterschied** mit Transform bzw. Output, Zeile, Feld, erwartet und erhalten; im Text höchstens 20 je
  Test, mit `--json` alle bis zur Grenze aus Abschnitt 6.

### 5. CLI

- **`runnel test [pfad]`:** eine Testdatei oder ein Ordner (alle `*.test.yaml` darunter); ohne Pfad der aktuelle Ordner.
  Tests laufen nacheinander. `--environment` überschreibt das Environment aller Tests.
- **Exit-Codes** wie `validate`: `0` alle Tests bestanden, `1` mindestens ein Test gescheitert oder fehlerhaft, `2`
  nichts getestet (falsche Argumente, Pfad fehlt, keine Tests gefunden).
- **`--json`:** je Test Datei, Ziel, Ergebnis (`passed`, `failed`, `error`), Dauer, Probleme und Unterschiede; dazu die
  Summen.
- **`--update`** schreibt die erhaltenen Daten als neue Erwartung: in die Datei unter `file` (im selben Format) bzw. in
  `records` und feste Werte unter `outputs` der Testdatei (Kommentare bleiben, `internal/yamledit`). Ausdrücke,
  `status`, `ran` und `skipped` ändert `--update` nicht. Tests, die vor dem Vergleich scheitern, schreiben nichts.
- `runnel validate` prüft auch Testdateien (Ziel vorhanden, IDs in `inputs`, `expect`, `mocks`, `allowExternal`
  vorhanden und passend, Pfade im Projekt).

### 6. Ablauf eines Testlaufs

- **Ohne Run-Historie** (auch nicht als eigene Art), **ohne Trigger, ohne Fehler-Workflow** (Entscheidung 3);
  `settings.history` und `onError` auf Ebene von Projekt, Workflow und Pipeline wirken nicht.
- **Secrets und Connections** werden nur für Schritte und Transforms aufgelöst, die wirklich ausgeführt werden. Ein
  Test mit Mocks und Testdaten läuft ohne Secrets; fehlt ein Secret für einen freigegebenen echten Aufruf, nennt die
  Meldung den Schritt und das Secret (ADR 0022).
- **Grenzen:** `timeout` je Test; Testdaten höchstens 64 MiB je Datei und 100 000 Datensätze je Eintrag in `inputs`
  bzw. `expect`; abgefangene Datensätze ebenso höchstens 100 000 je Transform (darüber scheitert der Test mit
  Hinweis). Die übrigen Grenzen des Laufs (Zeitlimits, Puffer, Ausdrücke) gelten unverändert.
- Logs der Schritte erscheinen mit `-v`, sonst nur bei gescheiterten Tests.

## Sicherheit

Keine neue Angriffsfläche von außen: `runnel test` ist ein lokaler Befehl, der Dateien des Projekts liest, wie
`runnel run`. Die Regeln verhindern, dass ein Test unbemerkt wirkt:

- **Nichts nach außen ohne ausdrückliche Freigabe in der Datei:** Ziele verwerfen ihre Daten, Typen mit `external`
  brauchen Mock, Testdaten oder `allowExternal`; Plugin-Typen gelten ohne Erklärung als „nach außen“. Wer einen Test
  in der CI startet, sieht an der Testdatei, was er wirklich ausführt.
- **Testdaten und `--update`** lesen und schreiben nur im Projektordner (ADR 0020); Pfade außerhalb sind ein Fehler.
- **Secrets** werden nur für echte Aufrufe aufgelöst und bleiben in Log, Unterschieden und `--json` maskiert. Erwartete
  Daten mit maskierten Werten vergleichen nicht gegen das Secret.
- **Grenzen** für Größe, Anzahl und Zeit wie in Abschnitt 6.
- **Tests für Ablehnungen** gehören zu den Umsetzungsschritten: Typ mit `external` ohne Mock, Pfad außerhalb des
  Projekts, zu große Testdaten, Zeitlimit, `--update` ohne Vergleich.

Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md) mit S117a.

## Konsequenzen

- Neue Dateiart `kind: Test`, neuer Befehl `runnel test` mit Exit-Codes und `--json`, neues Merkmal `external` im
  Descriptor und in `describe`: additiv in einer Minor-Version, mit dem Release Zusagen nach ADR 0029.
- Die Engines bleiben unverändert; der Austausch liegt in der Vorbereitung des Laufs.
- **Teilung:** S117a Pipelines in der CLI (Austausch, Vergleich, `--json`, `--update`, Beispiel mit grünem und rotem
  Test), S117b Workflows mit Mocks, Pfad und Outputs, S117c Schema der Testdatei für Editor und YAML-Vervollständigung,
  danach Mockup und Editor (Tests anzeigen und ausführen, Unterschiede erwartet/erhalten).
- Nicht Teil dieser Entscheidung: mehrere Fälle je Datei, eigene Variablen je Test, parallele Tests, Abdeckung. Alles
  lässt sich ohne Bruch ergänzen.

## Betrachtete Alternativen

- **Beliebiger Transform als Quelle der Testdaten** (`inputs: read: { type: excel.input, with: … }`): am
  flexibelsten, macht Testdateien aber umfangreicher und die Prüfung aufwendiger; `path` für Dateiquellen deckt den
  häufigen Fall ab. Lässt sich später additiv ergänzen.
- **Testmodus in den Engines** (jeder Transform und jede Action kennt „Test“): mehr Code in jedem Baustein, Plugins
  müssten mitziehen; der Austausch vor dem Start leistet dasselbe ohne Änderung der Bausteine.
- **Echte Aufrufe per Schalter** (`--allow-external`): bequem, aber eine Testdatei sähe dann nicht mehr, was sie
  bewirkt; vom Maintainer abgelehnt.
- **Testläufe in der Historie als eigene Art:** vom Maintainer abgelehnt; Tests sind kein Betrieb.
- **Tests im Workflow bzw. in der Pipeline selbst:** vermischt Betrieb und Prüfung und macht jede Teständerung zu einer
  Änderung am Workflow.

## Abstimmung

Ansatz und Entscheidungen 1–4 des Maintainers vom 2026-12-12 in #593. Die Einzelheiten (Format der Testdaten mit
`path` für Dateiquellen, Namen der Felder, Exit-Codes, Grenzen, `--update`) hat der Maintainer am 2026-12-14 im PR
zu #629 bestätigt.

## Nachtrag 2026-12-15 (S117a2): Ablauf eines Pipeline-Tests

Bei der Umsetzung (`internal/testrun`) präzisiert:

- **Austausch über `prepare.PipelineSpec.Rewrite`:** Die Pipeline wird nach dem Prüfen ihrer Dateien umgebaut; Quellen
  mit Testdaten und abfangende Ziele sind eigene Typen (`core.test-input`, `core.test-capture`), die nur in der
  Registry eines Testlaufs stehen. Connections und Secrets werden danach nur für die Transforms aufgelöst, die
  laufen. Das gilt seitdem auch für die Datenvorschau (S44): Ziele, die sie durch `core.dummy` ersetzt, brauchen ihre
  Connection nicht mehr.
- **Ziele verwerfen immer:** Auch mit `allowExternal` schreibt ein Ziel nicht; `allowExternal` gilt nur für
  Transforms, die lesen oder nachschlagen.
- **Abfangen außerhalb von Zielen:** Für einen Transform in `expect`, der kein Ziel ist, hängt Runnel einen weiteren
  Datenlink an. Bei `distribution: roundRobin` ist das noch nicht möglich (Fehler). Transforms, die über `to:` an
  bestimmte Links verteilen (z. B. `core.switch`), geben dem zusätzlichen Link nur die Datensätze ohne eigenes Ziel;
  `expect` gehört dann an die folgenden Transforms.
- **`inputs` mit Testdaten** gibt es zunächst nur für Transforms ohne eingehende Links. Testdaten als Tabelle der
  Nachschlagedaten von `db.lookup` folgen in einem eigenen Schritt; bis dahin braucht ein `db.lookup` im Test
  `allowExternal`.
- **CSV:** Eine leere Zelle ist null und gilt im Vergleich auch als gleich zu einem leeren Text, denn CSV kann beides
  nicht unterscheiden; eine Spalte, die im erhaltenen Datensatz fehlt, ist mit leeren Zellen kein Unterschied.
  Felder aus Objekten (Testdatei, JSON) haben keine Reihenfolge und stehen nach den Feldern des Schemas nach Namen
  sortiert.
- **Ergebnis:** `passed`, `failed` (Lauf gescheitert oder Unterschiede) und `error` (Test konnte nicht laufen: Ziel,
  IDs, `external`, Testdaten, Zeitlimit). Je Transform bleiben höchstens 1000 Unterschiede erhalten; gezählt werden
  alle. Bei `order: any` werden gleiche Datensätze über einen Schlüssel ihrer Werte zugeordnet, die übrigen mit
  `tolerance` paarweise (bis je 1000 übrige Datensätze).

## Nachtrag 2026-12-15 (S117a3): `runnel test` und `validate`

Bei der Umsetzung (`internal/cli/testcmd.go`, `internal/testrun/check.go`) präzisiert:

- **Testdateien sind Bausteine** nach ADR 0032 (Zeile in der Tabelle): `ScanProject` erkennt `.test.yaml`, ein Name,
  den zwei Testdateien tragen, ist ein Fehler. Der Editor öffnet Testdateien bis zum Schritt für den Editor als Text
  (`kind` `other` im Baum; seit S117c `test` und im YAML-Editor, siehe Nachtrag); beim Umbenennen einer Pipeline passt er Verweise aus Tests noch nicht an.
- **`runnel validate`** prüft Testdateien ohne Lauf: Felder, Ziel vorhanden, IDs in `inputs`, `expect` und
  `allowExternal` vorhanden und passend (keine eingehenden Links bei Testdaten, `path` nur bei Dateiquellen, kein
  `roundRobin` in `expect`), Dateien unter `file` und `path` im Projektordner vorhanden (auch über Links nicht
  außerhalb). Fehler der Pipeline selbst meldet `validate` an der Pipeline. Bei Tests von Workflows prüft es bis
  S117b nur das Ziel; `runnel test` meldet sie als `error` („not supported yet“).
- **Ausgabe als Text:** je Test eine Zeile `PASSED|FAILED|ERROR <datei> (pipeline <name>) <dauer>`, darunter Probleme
  mit Position bzw. der Fehler und höchstens 20 Unterschiede (`<transform> row <n> field <feld>: expected <wert>, got
  <wert>`, Werte als JSON, auf 200 Zeichen gekürzt), dann das Log des Laufs für nicht bestandene Tests (mit `-v` für
  alle), am Ende `<n> tests: <p> passed, <f> failed, <e> with errors`. Ein Pfad, der weder Testdatei noch Ordner ist,
  ist ein Aufruffehler (Exit-Code 2); Strg+C beendet mit 130 wie `runnel run`.
- **`--json`:** ein Objekt `{tests: [...], passed, failed, errors}`; je Test `file`, `name`, `target` (`kind`, `name`),
  `status`, `durationMs`, `error`, `problems` (wie bei `runnel run --json`), `diffs` und `diffCount`. In `diffs` stehen
  `expected` und `got` immer, `null` wo die Art keinen Wert hat (z. B. `got` eines fehlenden Datensatzes). Das Log
  steht auf stderr.
- **Meldungen der Pipeline** nennen ihre Datei relativ zum aktuellen Ordner wie bei `runnel run`; die Transforms, die
  ein Test zum Abfangen anhängt, stehen hinter denen der Datei, damit Meldungen an der richtigen Stelle stehen.

## Nachtrag 2026-12-15 (S117a4): `runnel test --update`

Bei der Umsetzung (`internal/testrun/update.go`, `internal/yamledit/test_records.go`) präzisiert:

- **Was geschrieben wird:** nur die Einträge unter `expect`, deren Vergleich Unterschiede hatte, und nur bei Tests, die
  bis zum Vergleich gekommen sind (Ergebnis `failed` ohne Fehler des Laufs). Ein Test, dessen Lauf scheitert, zeigt
  „not updated: the test failed before the comparison“; Tests mit `error` schreiben ebenfalls nichts. Datensätze stehen
  in der Reihenfolge, in der der Transform sie weitergegeben hat, auch bei `order: any`; ignorierte Felder werden mit
  geschrieben. `order`, `tolerance` und `ignore` bleiben.
- **Dateien unter `file`:** CSV mit Kopfzeile aus allen Feldern in der Reihenfolge ihres Auftretens, Werte als Text wie
  bei `csv.output` ohne Format, `null` als leere Zelle; JSON als Liste mit einem Objekt je Zeile, Felder in der
  Reihenfolge des Datensatzes. BOM und CRLF der alten Datei bleiben. Geschrieben wird über eine temporäre Datei daneben
  und Umbenennen, über `os.Root` nur im Projektordner (auch über Links nicht außerhalb).
- **`records` in der Testdatei:** nur die Zeilen von `records` werden ersetzt, ein Datensatz je Zeile in Flow-Schreibweise
  (`- { nr: 1, gross: 178.5 }`), eine leere Liste als `records: []`; Kommentare zwischen den alten Datensätzen gehen
  verloren, alle übrigen Zeilen und CRLF bleiben. Ein Eintrag in Flow-Schreibweise (`write: { records: … }`) ist ein
  Fehler; dann die Testdatei von Hand ändern.
- **Werte:** Zahlen als Zahlen; Dezimalzahlen, die ein float64 nicht genau hält, als Text, damit sie beim nächsten
  Vergleich genau gleich sind. Datum und Zeitpunkt als Text nach ISO 8601, Binärdaten als Text, Listen und Objekte als
  JSON. Werte von Secrets bleiben maskiert (`***`); ein Test mit Secrets in den Daten passt danach nicht.
- **Ausgabe und Exit-Code:** je geschriebenem Eintrag `updated the expectation of <transform> in <datei>`, am Ende
  `…, <n> updated`; in `--json` je Test `updated` (`transform`, `file`) und die Summe `updated`. Ein Test, dessen
  Erwartung geschrieben wurde, bleibt `failed`, zählt aber für den Exit-Code nicht: `0`, wenn alle übrigen bestanden
  haben. Scheitert das Schreiben, ist der Test `error` mit „--update: …“.

## Nachtrag 2026-12-15 (S117b1): Tests von Workflows im Kern

Bei der Umsetzung (`internal/testrun/workflow.go`, `internal/testrun/runcompare.go`) präzisiert; `runnel test` führt
Workflow-Tests erst mit S117b2 aus:

- **Austausch:** Der Workflow wird wie bei `runnel run` vorbereitet (`prepare.Spec.Rewrite`); ein Schritt unter `mocks`
  bekommt vor dem Start den Typ `core.test-mock`, der statt der Action `output` zurückgibt oder mit `error` scheitert.
  Feldprüfung, Secrets und Connections des ersetzten Schritts entfallen. `core.start`, `core.success` und `core.abort`
  lassen sich nicht ersetzen; ein Schritt darf nicht zugleich unter `mocks` und `allowExternal` stehen. Aufgerufene
  Workflows laufen unverändert.
- **Wirkung nach außen:** Zusammengesetzte Actions wirken nur dann nicht nach außen, wenn alle Schritte ihres Inhalts
  es nicht tun (rekursiv); Aufrufe von Workflows oder Pipelines im Inhalt zählen vorsichtshalber als „nach außen“,
  ebenso Bausteine mit Fehlern oder Kreisen. Im Katalog steht `external` entsprechend. `core.run-workflow` und
  `core.run-pipeline` mit festem Namen wirken nach außen, wenn ein Schritt bzw. Transform der aufgerufenen Datei es tut.
- **Vergleich:** `status` vergleicht `success` mit einem erfolgreichen Lauf, sonst `failed`. Ein Output vom Typ `text`
  (Standard) passt zu einer Zahl oder einem Wahrheitswert der Testdatei, wenn der Text denselben Wert hat (`"3"` zu
  `3`). Eine Bedingung unter `outputs` sieht den Output als `value` beliebigen Typs. `ran` heißt: der Schritt endete
  erfolgreich oder gescheitert; `skipped`: er wurde übersprungen. Ein Schritt ohne Ereignis gilt als `not reached`.
- **Unterschiede:** die Arten `status`, `output`, `not ran` und `not skipped`, mit `step` statt `transform` und `row`.

## Nachtrag 2026-12-15 (S117b2): `runnel test` für Workflows

Bei der Umsetzung (`internal/cli/testcmd.go`, `internal/testrun/update.go`, `internal/yamledit/test_records.go`)
präzisiert:

- **Ausgabe:** Unterschiede als `status: expected …, got …`, `output <name>: expected …, got …` (oder `missing`),
  `step <id> did not run (<wie er endete>)` und `step <id> was not skipped (…)`; in `--json` mit `kind`, `field` bzw.
  `step`. Das Log zeigt wie bei `runnel run` die Ausgaben der Schritte und die Outputs.
- **`--update`:** schreibt nur Outputs mit festem Wert unter `expect.outputs`, deren Vergleich Unterschiede hatte, als
  Wert in Flow-Schreibweise auf ihrer Zeile (`OPEN: 1`, Listen und Objekte als JSON); Kommentare und übrige Zeilen
  bleiben, CRLF ebenfalls. Bedingungen, `status`, `ran` und `skipped` bleiben unverändert. Endete der Lauf anders als
  erwartet (`status`), schreibt es nichts: die Outputs eines solchen Laufs sind keine Erwartung. In `--json` nennt
  `updated` je Eintrag `output` statt `transform`.
- **Exit-Code mit `--update`:** Ein gescheiterter Test zählt nur dann nicht mehr, wenn alle seine Unterschiede
  geschrieben wurden; bleiben z. B. Unterschiede bei `ran`, meldet die Ausgabe „still failing“ und der Exit-Code ist 1.
  Für Pipeline-Tests ändert sich nichts, da dort alle Unterschiede geschrieben werden.

## Nachtrag 2026-12-15 (S117c): Schema der Testdatei

Bei der Umsetzung (`internal/model/formats.go`, `internal/schema`, `internal/server/editing/validate_files.go`)
präzisiert:

- **Schema:** `runnel schema test` und `GET /api/v1/schemas/test` geben das JSON Schema der Testdatei aus. `expect`
  ist in der Datei je nach Ziel verschieden; das Schema beschreibt beides zugleich: die Felder eines Workflow-Tests
  (`status`, `outputs`, `ran`, `skipped`) als Eigenschaften und für Pipelines die erwarteten Datensätze je Transform
  als `additionalProperties`. Dafür kann ein Dateiformat für Felder vom Typ `any` eine Form nur für das Schema angeben
  (`schema.Types`); gelesen wird die Datei weiter wie bisher.
- **Editor:** Der Baum meldet Testdateien als `kind` `test` (statt `other`). Der Editor öffnet sie im YAML-Editor mit
  Vervollständigung, Hover und Reference aus dem Schema; `/validate` prüft sie wie `runnel validate` (Felder, Ziel,
  IDs, Dateien), die Meldungen stehen an der Zeile und unter Problems. Eine eigene Ansicht (Tests anzeigen und
  ausführen) folgt nach Mockup.

## Nachtrag 2026-12-15 (E46b1): Tests aus dem Editor

- **Endpunkt:** `POST /api/v1/tests/run` (intern, [API.md](../dev/API.md#tests-ausführen-testsrun)) führt eine
  gespeicherte Testdatei aus wie `runnel test`, mit denselben Regeln für Ziele, Mocks und `allowExternal`. Die
  Antwort enthält über `--json` hinaus, was die Ansicht nach Mockup E46a zeigt: für Pipelines die erwarteten und
  erhaltenen Datensätze je Transform Zeile für Zeile (`same`, `diff`, `missing`, `extra`; bei `order: any` gelten
  Paare innerhalb der Toleranz als gleich), für Workflows den Status, die Outputs und wie jeder Schritt endete; dazu
  das Log ohne Details.
- **„Accept actual“:** Mit `accept` liefert der Server die Änderung von `--update` als neuen Inhalt der Dateien, ohne
  zu schreiben (`testrun.Changes`; `testrun.Update` schreibt dieselben Änderungen). Der Editor zeigt sie und speichert
  über `PUT /files` mit ETag – so gelten der Konfliktschutz und die Sperre des Servers wie bei jeder anderen Änderung.
- **Grenzen:** höchstens zwei Tests gleichzeitig, fünf Minuten je Test unabhängig von seinem `timeout`, 500 Zeilen je
  Transform und 500 Zeilen Log in der Antwort.
