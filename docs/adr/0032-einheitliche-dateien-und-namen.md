# ADR 0032: Einheitliche Dateien und Namen der Bausteine

- **Status:** Angenommen
- **Datum:** 2026-12-08
- **Bezug:** [ADR 0013 – Typnamen und Namensräume](0013-typnamen-namensraeume.md),
  [ADR 0017 – Sub-Workflows](0017-sub-workflows.md), [ADR 0018 – HTTP-Trigger](0018-http-trigger.md),
  [ADR 0019 – Plugin-Protokoll](0019-plugin-protokoll.md), [ADR 0020 – Relative Pfade](0020-relative-pfade.md),
  [ADR 0022 – Connections und Secrets](0022-connections-secrets.md), [ADR 0027 – Fehler-Workflow](0027-fehler-workflow.md),
  [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md);
  [Zusammengesetzte Bausteine](../ZUSAMMENGESETZTE-BAUSTEINE.md); Roadmap R7

## Kontext

Die Dateien eines Projekts werden heute nach vier verschiedenen Regeln erkannt, benannt und verwiesen:

| Baustein | Erkannt an | Name | Verweis |
|---|---|---|---|
| Workflow, Pipeline | Endung `.workflow.yaml` / `.pipeline.yaml`, jeder Ordner | Feld `name`, frei | **Pfad** (`core.run-workflow`, `core.run-pipeline`, `target` im Trigger, `onError`) |
| Environment | `environments/<name>.yaml`, ohne Unterordner | Dateiname, `name` muss passen | **Name** |
| Connection | `connections/<name>.yaml`, ohne Unterordner | Dateiname, `name` muss passen | **Name** |
| Trigger | jede `.yaml` unter `triggers/`, auch in Unterordnern | Feld `name`, frei, eindeutig | – (verweist selbst mit `target`) |
| Plugin | `plugins/<name>/plugin.yaml` | Ordnername, `name` muss passen | **Namensraum** |

Für Anwender heißt das: zwei Arten zu verweisen (Pfad oder Name), feste Ordner für manche Bausteine und freie für
andere, Unterordner mal erlaubt und mal nicht. Ein Fachthema (z. B. „CRM“) lässt sich nicht in einem Ordner
zusammenhalten, weil seine Connection in `connections/` und seine Trigger in `triggers/` stehen müssen. Verschieben
eines Workflows ändert seine Verweise, Verschieben einer Connection ist nicht möglich.

Mit den zusammengesetzten Bausteinen kommen zwei weitere Arten dazu (`<name>.action.yaml`, `<name>.transform.yaml`,
Name aus dem Dateinamen, Unterordner erlaubt, Verweis über `project.<name>`). Das Konzept dort ist schon die Regel, die
dieser Entscheid für alle Bausteine einführt.

Vor `v1.0.0` sind Brüche der Dateiformate noch möglich (ADR 0029, wie R5a–R5c); danach nur über Abkündigung bis 2.0.
Der Maintainer hat am 2026-12-08 Weg A gewählt: eine einheitliche Regel **vor dem Release Candidate**, und die offenen
Punkte des Entwurfs entschieden (Muster der Namen, `kind` als Pflicht, freier Ort für Plugins, Editor ohne Mockup,
kein `runnel migrate`).

## Entscheidung

### 1. Art an der Endung, Ordner frei

Jeder Baustein ist eine Datei `<name>.<art>.yaml` an beliebiger Stelle im Projekt:

| Art | Endung | `kind` |
|---|---|---|
| Workflow | `.workflow.yaml` | `Workflow` |
| Pipeline | `.pipeline.yaml` | `Pipeline` |
| Environment | `.environment.yaml` | `Environment` |
| Connection | `.connection.yaml` | `Connection` |
| Trigger | `.trigger.yaml` | `Trigger` |
| Plugin | `.plugin.yaml` | `Plugin` |
| zusammengesetzte Action / zusammengesetzter Transform (später) | `.action.yaml` / `.transform.yaml` | `Action` / `Transform` |
| Test (seit S117a3, [ADR 0033](0033-tests-workflows-pipelines.md)) | `.test.yaml` | `Test` |

- **Der Ordner hat keine Bedeutung.** `runnel init` legt weiter `workflows/`, `pipelines/`, `triggers/`,
  `environments/` und `connections/` an, als Vorschlag; ebenso gut steht alles eines Themas in einem Ordner
  (`crm/erp.connection.yaml`, `crm/sync.workflow.yaml`, `crm/nightly.trigger.yaml`).
- **Andere `.yaml`-Dateien** sind keine Bausteine, sondern Daten (z. B. Konfigurationen, die ein Workflow liest), und
  werden nicht geöffnet.
- **Versteckte Ordner und Dateien** (Name beginnt mit `.`) zählen nicht, wie heute.
- **`kind` bleibt Pflicht** und muss zur Endung passen: Eine Datei bleibt auch allein (kopiert, angehängt) lesbar, die
  Prüfung fängt falsch benannte Dateien ab. `apiVersion: runnel/v1` bleibt Pflicht.

### 2. Name aus dem Dateinamen

- **Der Name ist der Dateiname ohne Endung:** `crm/erp.connection.yaml` → Connection `erp`. Unterordner gehen nicht in
  den Namen ein; Verschieben ändert ihn nicht.
- **Muster** wie bei Typnamen und Plugins: Kleinbuchstaben, Ziffern und `-`, beginnend mit einem Buchstaben
  (`^[a-z][a-z0-9-]*$`). Damit gibt es keine Unterschiede zwischen Windows und Linux bei Groß- und Kleinschreibung und
  keine Zeichen, die in YAML, URLs oder Typnamen (`project.<name>`) stören.
- **Eindeutig je Art im Projekt:** Zwei Connections `erp` in verschiedenen Ordnern sind ein Fehler an beiden Dateien.
  Gleiche Namen verschiedener Arten sind erlaubt (Workflow `import` und Pipeline `import`), wie Actions und
  Transforms getrennte Namensräume haben (ADR 0013).
- **Das Feld `name` entfällt** in allen Bausteinen (als unbekanntes Feld ein Fehler mit Hinweis). Für Text zum Anzeigen
  gibt es weiter `description`. In `project.yaml` bleibt `name` (der Name des Projekts).

### 3. Verweise über Namen

Bausteine verweisen untereinander nur noch über Namen, nie über Pfade:

| Stelle | heute | neu |
|---|---|---|
| `core.run-workflow` | `workflow: workflows/import.workflow.yaml` | `workflow: import` |
| `core.run-pipeline` | `pipeline: pipelines/count.pipeline.yaml` | `pipeline: count` |
| Trigger | `target: workflows/import.workflow.yaml` | `workflow: import` **oder** `pipeline: count` (genau eines; `target` entfällt) |
| `onError` (Projekt, Workflow, Pipeline) | `onError: workflows/on-error.workflow.yaml` | `onError: on-error` (immer ein Workflow); `none` bleibt |
| `connection:` | `connection: erp` | unverändert |
| Environment | `--environment prod`, `defaultEnvironment: prod`, `environment:` im Trigger | unverändert |
| Plugin | Typ `iban.validate` über `namespace` | unverändert |

- **Ein Pfad statt eines Namens** ist ein Fehler mit Hinweis, z. B. `workflow "workflows/import.workflow.yaml" is a
  path; use the name: import`.
- **Namen mit `${…}` oder `{{ … }}`** werden wie heute Pfade erst beim Ausführen aufgelöst (ADR 0017); ein unbekannter
  Name lässt die Action scheitern.
- Beim Trigger ersetzt die Wahl zwischen `workflow:` und `pipeline:` die Unterscheidung über die Endung des Pfads.
  Dieselbe Form ist für den späteren Trigger-Typ `run` (S74) vorgesehen.

### 4. Pfade nur für Dateien von außen

Wer **eine Datei** startet oder liest, nennt weiter ihren Pfad: `runnel run <datei>`, `runnel validate <pfade>`,
`POST /api/v1/runs` mit `path`, die Datei-API des Editors, die Run-Historie (Spalte `path`). Der Pfad ist dort die
Identität der Datei, nicht ein Verweis innerhalb des Projekts. `POST /runs` mit `trigger` nennt den Pfad der
Trigger-Datei wie heute.

Relative Pfade in Actions und Transforms (Eingabedateien, Ordner) beziehen sich weiter auf den Projektordner
(ADR 0020); daran ändert sich nichts.

### 5. Plugins

- Ein Plugin ist ein Ordner mit einer Datei `<name>.plugin.yaml`; der Ordner muss wie heute `<name>` heißen. Wo der
  Ordner liegt, ist frei (Vorschlag weiter `plugins/<name>/`).
- **Der Ordner eines Plugins ist abgeschlossen:** Dateien darin zählen nicht als Bausteine des Projekts (die
  zusammengesetzten Bausteine eines Plugins bekommen später dessen Namensraum, nicht `project`); Runnel sucht darin
  nicht weiter, ein Plugin im Ordner eines Plugins wird nicht gefunden (Nachtrag 2026-12-08; im Entwurf: „ist ein
  Fehler“). Die Freigabe hasht weiter den ganzen Ordner (ADR 0019).

### 6. Ausnahmen

- **`project.yaml`** bleibt fester Dateiname im Wurzelordner: Sie ist der Anker, an dem Runnel den Projektordner
  findet (Suche vom Startordner aufwärts).
- **`scripts/`** bleibt fest: `require` in `core.script` lädt nur `.js` aus diesem Ordner (ADR 0028). Das ist eine
  Sicherheitsgrenze, keine Ablage von Bausteinen.

### 7. Laden

- Runnel durchläuft den Projektordner einmal (ohne versteckte Ordner, ohne Ordner von Plugins, ohne symbolische Links),
  liest dabei nur Verzeichnisse und öffnet nur Dateien mit einer der Endungen aus Abschnitt 1. Grenze: 100.000
  Einträge; darüber ein Fehler, der sagt, wie viele es sind (große Datenordner gehören nicht in den Projektordner).
- Der Server hält das Ergebnis als Verzeichnis der Bausteine (Art, Name, Pfad) und erneuert es bei Änderungen, wie
  heute beim Neuladen der Trigger.

### 8. Umstellung von Hand, ohne Übergang

Entscheidung des Maintainers (2026-12-08): **Kein Befehl `runnel migrate` und keine Erkennung des alten Layouts.**
Vor 1.0 gibt es keine Zusagen; 1.0 soll keine Zwischenstände aus der Entwicklung mitschleppen. Umgestellt werden von
Hand und im Zuge der Schritte:

- die Beispiele, `runnel init`, die Tests und die Doku im Repository des Kerns,
- die Website,
- die drei bestehenden offiziellen Plugins (`<name>.plugin.yaml` statt `plugin.yaml`, zeitgleich mit dem Release).

Dateien im alten Layout sind danach einfach keine Bausteine mehr (z. B. `connections/erp.yaml`). Verweise auf sie
scheitern mit den üblichen Meldungen (z. B. `connection "erp" not found (no file erp.connection.yaml in the project; …)`). Das CHANGELOG nennt unter „Bruch“ eine Tabelle
alt → neu für eigene Projekte aus den Test-Releases.

### 9. Editor

- Der Explorer erkennt die Art an der Endung; „New …“ legt die Datei im gewählten Ordner an (Vorschlag: der
  Standardordner der Art).
- **Umbenennen** ändert den Namen und bietet wie heute an, die Verweise anzupassen (E12) – jetzt über den Namen.
  **Verschieben** ändert keine Verweise mehr.
- Auswahlfelder für Workflows, Pipelines, Connections und Environments zeigen Namen (mit Ordner als Zusatz).
- Die Änderungen folgen den vorhandenen Dialogen und Feldern, **ohne Mockup** (Entscheidung des Maintainers
  2026-12-08).

## Konsequenzen

- **Eine Regel für alle Bausteine:** Endung bestimmt die Art, Dateiname den Namen, Verweise über Namen. Die
  zusammengesetzten Bausteine fügen sich ohne Sonderregel ein (das Konzept wird angepasst: `actions/` und
  `transforms/` sind nur Vorschläge).
- **Projekte nach Themen ordnen:** Alle Dateien eines Themas können in einem Ordner liegen.
- **Verschieben ist folgenlos,** Umbenennen ändert Verweise. Die Prüfung von Pfaden in Verweisen (`..`, absolute Pfade,
  Endung) entfällt.
- **Bruch vor 1.0:** Alle bestehenden Projekte müssen von Hand umgestellt werden (Abschnitt 8). Betroffen sind die
  Beispiele, die Golden-Dateien, die Basis des Vertragstests (bewusst mitgeändert wie bei R5a), die Schemas der
  Dateiarten, `runnel init`, die Doku und der Testplan. R7 verschiebt sich um diese Schritte.
- **Run-Historie:** Läufe bleiben über den Pfad der Datei zugeordnet. Eine verschobene Datei beginnt wie heute eine
  neue Reihe in der Historie.
- **Eindeutige Namen** sind eine neue Bedingung für Workflows und Pipelines: Zwei `orders.workflow.yaml` in
  verschiedenen Ordnern eines Projekts müssen umbenannt werden.
- **Kosten beim Laden:** ein Durchlauf des Projektordners statt einzelner Ordner; begrenzt (Abschnitt 7) und im Server
  zwischengespeichert. Ein Benchmark gehört zum ersten Schritt.

### Umsetzung in Schritten

Jeder Schritt lässt `main` lauffähig (Beispiele und Tests im selben PR mit umgestellt). Umgesetzt wurden U1–U4 auf
Wunsch des Maintainers in **einem** PR, mit je einem Commit je Schritt:

1. **U1 – Erkennen und Laden:** Endungen, Name aus dem Dateinamen, Muster, Eindeutigkeit, `kind` gegen die Endung,
   `name` entfällt, Verzeichnis der Bausteine mit Grenze; Server (`files.Kind`, Baum,
   Formulare), `runnel init`, Beispiele, Schemas.
2. **U2 – Verweise über Namen:** `core.run-workflow`, `core.run-pipeline`, `workflow`/`pipeline` im Trigger, `onError`;
   Prüfung (`internal/check`), Vorbereitung (`internal/runs/prepare`), Trigger, Verweise und Umbenennen im Server.
3. **U3 – Editor** (ohne Mockup): Explorer, „New …“, Auswahlfelder, Umbenennen und Verschieben.
4. **U4 – Doku:** Konzept, Anleitungen, Testplan, Konzept der zusammengesetzten Bausteine, CHANGELOG unter „Bruch“ mit
   der Tabelle alt → neu.

Außerhalb des Repositorys, abgestimmt mit dem Release: Website und die drei offiziellen Plugins.

## Betrachtete Alternativen

- **Art nur über `kind`, jede `.yaml` überall:** Runnel müsste jede YAML-Datei öffnen; Datendateien würden zu
  Fehlern oder bräuchten Ausschlüsse. Verworfen.
- **Feste Ordner für alle Arten,** Verweise über Pfade: ebenfalls einheitlich, aber Verweise wie
  `connection: connections/erp.yaml` werden umständlich, Verschieben bleibt teuer, und `project.<name>` bräuchte
  trotzdem Namen. Verworfen.
- **Name im Feld `name` statt aus dem Dateinamen:** zwei Stellen für dieselbe Angabe, die auseinanderlaufen können
  (heute bei Connections und Environments nur deshalb geprüft). Verworfen.
- **Freieres Muster für Namen** (Großbuchstaben, `_`): bequemer beim Umstellen, aber Unterschiede zwischen Windows und
  Linux und Sonderfälle in Typnamen. Verworfen (Entscheidung des Maintainers 2026-12-08).
- **Additiv in 1.x (Weg B):** neue Form zusätzlich, alte abgekündigt bis 2.0. Kein Druck auf das Release, aber zwei
  Regeln nebeneinander bis 2.0. Vom Maintainer zugunsten von Weg A verworfen.
- **Plugins weiter fest unter `plugins/`:** wäre die einzige Art mit festem Ordner. Verworfen; der Ordner des Plugins
  bleibt die Einheit, nur seine Lage ist frei.
- **`kind` weglassen,** weil die Endung die Art bestimmt: Verworfen; eine Datei soll auch allein lesbar bleiben.
- **Befehl `runnel migrate` und Erkennung des alten Layouts:** Bequem für bestehende Projekte, aber ein zugesagter
  Befehl bis 2.0 nur für Zwischenstände vor 1.0. Verworfen (Entscheidung des Maintainers 2026-12-08); betroffen sind
  nur die eigenen Projekte, Beispiele, Website und Plugins, die von Hand umgestellt werden.

## Sicherheit

Keine neue Angriffsfläche. Verweise sind Namen nach festem Muster statt Pfaden; damit entfallen Pfade mit `..` oder
absoluten Angaben in Verweisen. Der Durchlauf des Projekts folgt keinen symbolischen Links und ist in der Zahl der
Einträge begrenzt. Der Ordner eines Plugins bleibt abgeschlossen und mit Freigabe über den Hash geschützt (ADR 0019).

## Nachtrag 2026-12-08 (U1–U3)

Beim Umsetzen festgelegt:

- **Probleme mit Namen** (ungültig, doppelt): Bei Workflows, Pipelines und Triggern stehen sie an der Datei; die
  übrigen Dateien des Projekts bleiben nutzbar, nur die betroffene nicht. Bei Environments, Connections und Plugins
  sind sie Fehler des Projekts, wie bisher jeder Fehler in diesen Dateien. Die Meldung an einem doppelten Namen nennt
  die anderen Dateien (`connection name "erp" is also used by crm/erp.connection.yaml; names must be unique per kind in
  the project`).
- **Feld `name`:** ein unbekanntes Feld mit Hinweis, `unknown field "name" (the name comes from the file name: erp)`.
- **`kind` passt nicht zur Endung:** gemeldet wird allein dieser Fehler an `$.kind` (z. B. `the file name ends with
  .trigger.yaml (a trigger), but the file is a workflow; rename it to x.workflow.yaml`), nicht die Felder, die die
  andere Art nicht kennt.
- **Plugins:** Ein Plugin im Ordner eines Plugins wird nicht gefunden (der Durchlauf steigt nicht in Plugin-Ordner ab),
  statt ein Fehler zu sein; Abschnitt 5 ist angepasst. Fehler sind zwei `.plugin.yaml` in einem Ordner, eine
  `.plugin.yaml` direkt im Projektordner und ein Ordner, der anders heißt als das Plugin.
- **Ein Name, den mehrere Dateien tragen,** ist auch beim Verweis ein Fehler, der die Dateien nennt (`unknown workflow
  "import" (the name is used by more than one file: a/import.workflow.yaml, b/import.workflow.yaml)`). Ein Name der
  anderen Art bekommt den Hinweis `(count is a pipeline)`, sonst ein Vorschlag.
- **`onError`** ist ein fester Name: `${…}` und `{{ … }}` sind dort ein Fehler (`variables and expressions are not
  allowed here`), anders als bei `core.run-workflow` und `core.run-pipeline`.
- **`allowedTargets`** (ADR 0008, Nachtrag S25b) enthält Muster für Namen (`import-*`); ein Muster wie ein Pfad (mit
  `/`, `\` oder `.yaml`) ist ein Fehler.
- **Ohne Projekt** (`runnel run` auf eine Datei ohne `project.yaml` darüber) werden Namen unter den Bausteinen im
  Ordner der aufrufenden Datei aufgelöst.
- **Meldungen** nennen Bausteine mit Namen (`workflow child failed: …`; `runnel triggers` zeigt als Ziel `workflow
  job`). Das Server-Log nennt beim Start eines Triggers `started workflow <name>`.
- **API:** `GET /triggers` liefert `workflow` bzw. `pipeline` (Name) und `target` als aufgelösten Pfad (`""`, wenn
  unbekannt); das Formular des Triggers setzt `workflow`/`pipeline` statt `target`; `/references` liefert Verweise
  über Namen (`field`: `workflow`, `pipeline`, `onError`, `connection`); `ProjectInfo.onError` ist ein Name;
  `POST /runs` mit einem Trigger, dessen Ziel unbekannt ist, antwortet `422` mit der Meldung an `$.workflow` bzw.
  `$.pipeline` ([API.md](../dev/API.md)).
- **Editor (U3):** „New …“ im Kontextmenü eines Ordners legt den Baustein dort an, „New“ im Kopf des Explorers im
  üblichen Ordner der Art; der Name wird gegen das Muster und die Namen derselben Art geprüft. Auswahlfelder zeigen
  „name · ordner/“; das Feld „Name“ von Workflows und Pipelines ist nur lesbar („The name of the file; rename it in
  the explorer“). Umbenennen fragt nach Verweisen nur, wenn sich der Name ändert; Verschieben fragt nichts.

## Nachtrag 2026-12-30 (#911)

- **Ein Durchlauf je Lauf:** Das Verzeichnis der Bausteine wird beim Start gelesen und weitergegeben: an Plugins und
  ihre Connection-Typen, zusammengesetzte Actions und alle aufgerufenen Workflows und Pipelines. Vorher las ein Start den
  Projektordner dreimal und für jeden aufgerufenen Workflow erneut. Ein Baustein, der während des Laufs dazukommt,
  gilt erst für den nächsten; das war bei Aufrufen schon so. Startet ein Lauf den Prozess eines Plugins, wird der Ordner
  dafür noch einmal gelesen, damit Freigabe und auszublendende Variablen aktuell sind.
- **Kein Feld zum Ausnehmen von Ordnern:** Sehr viele Dateien im Projektordner sind ein Problem des Aufbaus. Wachsende
  Archive gehören nach außen, mit absolutem oder UNC-Pfad; die Hilfe der betroffenen Bausteine sagt das. Die Grenze von
  100.000 Einträgen bleibt.
