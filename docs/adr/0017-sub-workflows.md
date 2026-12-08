# ADR 0017: Sub-Workflows – Aufruf, Parameter, Pfade und Log

- **Status:** Angenommen
- **Datum:** 2026-11-20
- **Bezug:** [ADR 0008 – Ausführungsvarianten](0008-ausfuehrungsvarianten.md), [ADR 0012 – KI-Fähigkeit](0012-ki-faehigkeit.md),
  Roadmap S11

## Kontext

Mit `core.run-workflow` ruft ein Workflow einen anderen auf (Roadmap S11). Offen waren: welche Variablen der aufgerufene
Workflow sieht, worauf sich relative Pfade beziehen, was vom Lauf des Kinds im Log des Aufrufers erscheint und wann
Aufrufe geprüft werden. Apache Hop gibt Variablen standardmäßig an Unter-Workflows weiter; der Werkzeug-Vertrag aus
ADR 0012 beschreibt einen Workflow dagegen über seine `parameters` und `outputs`.

## Entscheidung

- **Nur Parameter:** Der aufgerufene Workflow erhält ausschließlich die Werte aus `with.params` – wie ein
  Funktionsaufruf. Projekt- und Environment-Variablen gelten, weil er im selben Projekt und Environment läuft.
  Parameter, die er nicht deklariert, sind ein Fehler (beim Start von der Kommandozeile bleiben sie erlaubt).
  Werte sind Text wie auf der Kommandozeile; Zahlen, Daten und Listen aus Ausdrücken werden formatiert und vom Kind
  nach dem deklarierten Typ gelesen.
- **Ergebnis:** Die `outputs` des Kinds sind `result.output` der Action (Map, bei keinem Output leer), z. B.
  `{{ results.import.output.ROWS }}`. Scheitert das Kind, scheitert die Action mit dessen Fehler; ein Abbruch des
  Aufrufers bricht das Kind ab.
- **Pfade** sind relativ zum Projektordner (wie in ADR 0008 und in der Datei-API des Editors); ohne Projekt relativ zum
  Ordner der aufrufenden Datei. Seit S25b nur Dateien im Projektordner (ADR 0008, Nachtrag S25b). *Überholt durch
  [ADR 0032](0032-einheitliche-dateien-und-namen.md): Aufgerufen wird über den Namen, nicht über einen Pfad (Nachtrag
  2026-12-08).*
- **Log:** Die Meldungen des Kinds erscheinen im Log der aufrufenden Action mit Präfix `<workflow>/<action>: ` und
  derselben Stufe; Start und Ende der Kind-Actions als Debug. Das Kind hat eine eigene Lauf-ID, erzeugt aber keine
  eigenen Ereignisse für Editor und Server (Lauf-Historie mit `parent_run_id` folgt mit S26).
- **Prüfung:** Aufrufe mit festem Pfad prüfen `runnel validate`, der Editor und der Start eines Laufs vorab: Datei
  vorhanden und lesbar, Parameter deklariert, Pflichtparameter gesetzt, feste Werte passend zum Typ, kein Selbstaufruf
  (auch über andere Workflows). Pfade und Werte mit `${…}` oder `{{ … }}` werden beim Ausführen der Action geprüft;
  auch dort wird ein Selbstaufruf erkannt und abgelehnt. *Seit ADR 0032 Namen statt Pfade (Nachtrag 2026-12-08).*

## Konsequenzen

- Abhängigkeiten zwischen Workflows sind in der Datei sichtbar; ein Kind lässt sich auch einzeln starten und testen.
- Wer Werte weitergeben will, muss sie als Parameter deklarieren – mehr Schreibarbeit als bei Hop, dafür keine
  versteckten Abhängigkeiten.
- Rekursion ist ausgeschlossen. Wird sie gebraucht (z. B. Ordnerbäume), folgt eine eigene Entscheidung.
- Statt `forEachRow` aus ADR 0008 gibt es seit S24b `forEach` an jeder Action (siehe Nachtrag in ADR 0008); `runConfig:`
  folgt mit S42 (Backlog).

## Nachtrag 2026-11-20 (S18): Pipelines

`core.run-pipeline` folgt denselben Regeln (nur Parameter, Pfade, Log mit Präfix `<pipeline>/<transform>: `, Prüfung
fester Aufrufe vorab). Ergebnis sind statt `outputs` die Zähler der Transforms: `output.transforms.<id>.read`,
`.written`, `.errors` und die Summe `output.errors`. Ein Selbstaufruf ist nicht möglich, weil Pipelines nichts aufrufen.

## Nachtrag 2026-12-08 (ADR 0032): Namen statt Pfade

`core.run-workflow` und `core.run-pipeline` nennen das Ziel über seinen **Namen** (Dateiname ohne Endung), nicht über
einen Pfad: `workflow: import-region`, `pipeline: customers` ([ADR 0032](0032-einheitliche-dateien-und-namen.md),
Abschnitt 3). Ein Pfad ist ein Fehler mit Hinweis (`workflow "workflows/import.workflow.yaml" is a path; use the name:
import`), ein unbekannter Name bekommt einen Vorschlag. Namen mit `${…}` oder `{{ … }}` werden wie bisher erst beim
Ausführen aufgelöst. Ohne Projekt gelten die Bausteine im Ordner der aufrufenden Datei. Der Präfix im Log ist der Name
des Kinds (`<workflow>/<action>: `). Die übrigen Regeln (nur Parameter, Ergebnis, Prüfung, kein Selbstaufruf) bleiben.
