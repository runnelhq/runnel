# Zusammengesetzte Bausteine – Konzept

- **Stand:** Beschlossen mit [ADR 0034](adr/0034-zusammengesetzte-bausteine.md) (2026-12-14); die Entscheidungen
  stehen dort. Diese Datei ist die Vorgeschichte mit Begründungen, Skizzen und Beispielen. In **Version 1.1** kommen nur
  zusammengesetzte **Actions** (Entscheidung des Maintainers 2026-12-12), ohne Pipeline als Inhalt; diese und die
  Transforms sind zurückgestellt, bis ein Fall sie braucht (#612, #617; Entscheidung des Maintainers 2026-12-21).
  Offene Schritte stehen in den Issues (#524 mit Teilung und Reihenfolge).
- **Zweck dieser Datei:** Alles zu diesem Thema an einer Stelle; die [Roadmap der Plugins](PLUGINS-ROADMAP.md)
  verweist hierher. Bei einem Widerspruch gilt die ADR.

## Ziel

Eigene **Actions aus einem Workflow** und eigene **Transforms aus einer Pipeline**, aufgebaut aus Kern-Bausteinen, mit
Name, Schema der Parameter, Outputs und Hilfe. Im Editor erscheinen sie wie eingebaute Bausteine – statt
`core.run-workflow` mit `params` bzw. einem Mapping, das man als Unter-Pipeline erkennt.

Typische Fälle:

- **Im Projekt:** wiederkehrende Abläufe als ein Baustein, z. B. `project.clean-address` (Transform) oder
  `project.archive-and-notify` (Action).
- **In Plugins:** vorkonfigurierte Kern-Bausteine mit etwas Zusatzlogik, ohne dass das Plugin HTTP, Anmeldung und
  Paginierung selbst mitbringen muss – z. B. `msgraph.upload` aus `http.request` mit einer Connection `m365` (S94, [#549](https://github.com/runnelhq/runnel/issues/549); vorher `http`),
  `msgraph.upload-chunk` aus dem Programm des Plugins und `core.check`.

## Einordnung

| Weg | Was es ist | Stand |
|---|---|---|
| `core.run-workflow`, `core.run-pipeline` (Action) | Aufruf einer Datei mit `params`; Ergebnis `outputs` bzw. Zähler und `records` | umgesetzt ([ADR 0017](adr/0017-sub-workflows.md), S11, S18) |
| Mapping (Transform `core.run-pipeline`) | Unter-Pipeline als ein Transform, Datensätze strömen über `core.from-result`/`core.to-result` | geplant: S56, S56b, S56c ([ADR 0021](adr/0021-unter-pipelines.md)) |
| Plugins mit Programm | eigene Actions, Transforms und Connection-Typen über JSON-RPC | umgesetzt ([ADR 0019](adr/0019-plugin-protokoll.md), [PLUGINS.md](dev/PLUGINS.md)) |
| **A. Zusammengesetzte Bausteine** | Workflow bzw. Pipeline mit Kopf als eigener Typ, aus Projekt oder Plugin | **dieses Konzept** |
| B. Rückruf an den Host (`host.execute`) | ein Plugin-Programm lässt eine Kern-Action ausführen | Idee, nach 1.0 additiv möglich, eigene ADR ([PLUGINS-ROADMAP.md](PLUGINS-ROADMAP.md#abhängigkeiten-vom-kern)) |
| C. Kern als Go-Bibliothek (`pkg/`) | – | nicht verfolgt: hilft nur Go-Plugins, koppelt die Versionen |

A ist die Empfehlung für Plugins: lesbar im Editor, ohne neue Sicherheitsgrenze im Protokoll. Für Transforms baut A auf
dem Mapping (S56) auf.

## Festlegungen

Aus der Backlog-Zeile und der Plugin-Roadmap; vom Maintainer am 2026-12-03 bestätigt, mit den genannten Änderungen.

### Dateien und Quellen

- **Dateien:** `<name>.action.yaml` und `<name>.transform.yaml` an beliebiger Stelle im Projekt, nach der Regel für
  alle Bausteine ([ADR 0032](adr/0032-einheitliche-dateien-und-namen.md)): Die Endung bestimmt die Art, der Ordner hat
  keine Bedeutung; `actions/` und `transforms/` sind nur Vorschläge (bis 2026-12-08 als feste Ordner geplant).
- **Zwei Quellen:**
  - **Projekt:** sichtbar und bearbeitbar, zum Entwickeln; keine Freigabe, weil Teil des Projekts.
  - **Plugins:** dieselben Dateien im Ordner des Plugins (beliebige Unterordner; der Ordner ist abgeschlossen, seine
    Dateien zählen nicht als Bausteine des Projekts, ADR 0032 Abschnitt 5). Im Editor lesbar, nicht bearbeitbar (eine Änderung hebt die
    Freigabe über den Hash auf). Vor der Freigabe prüfbar, z. B. auf `shell.run`.
- **Plugins ohne Programm:** `executable` in `<name>.plugin.yaml` wird optional – ein Plugin nur mit YAML-Bausteinen, nur mit
  Programm oder beides. YAML-Bausteine nutzen Kern-Bausteine und die Actions des eigenen Programms; Runnel kennt sie,
  ohne den Prozess zu starten. Auch ein Plugin nur mit YAML braucht die Freigabe.
- **Gemeinsame Bausteine für mehrere Projekte** kommen über Plugins (vormals Backlog „Bibliotheken“): mit Version,
  Namensraum und Freigabe, bewusst je Projekt aktualisiert statt aus einem zentralen Ordner. Workflows anderer Projekte
  direkt aufzurufen bleibt ausgeschlossen (S25b).
- **Kein eigener Befehl zum Verpacken,** keine Kopierfunktion ins Projekt (geht von Hand).
- **Der Kern** könnte dasselbe Format später intern nutzen – für Anwender ohne Unterschied zu Go-Bausteinen; nicht Teil
  der ersten Umsetzung und keine Zusage.

### Begriffe und `kind` (Entscheidung des Maintainers 2026-12-02)

| Ebene | Name |
|---|---|
| Oberfläche (englisch, ADR 0015) | **composite action**, **composite transform**; Oberbegriff **composite building blocks** |
| Doku (deutsch) | zusammengesetzte Action, zusammengesetzter Transform; Oberbegriff zusammengesetzte Bausteine |
| `kind` in der Datei | **`Action`** bzw. **`Transform`** – passend zu `.action.yaml` / `.transform.yaml`; die Datei legt eine Action bzw. einen Transform fest wie eine Connection-Datei eine Connection |

- **Eigenes `kind`** statt Workflow bzw. Pipeline mit Kopf: Die Datei lässt sich nicht versehentlich als Workflow
  starten oder von einem Trigger aufrufen.
- **„Composite“** beschreibt, wie der Baustein gebaut ist (aus vorhandenen Bausteinen, als ein Schritt aufgerufen),
  nicht woher er kommt – passt für Projekt und Plugin. Derselbe Begriff wie bei GitHub Actions.
- **Nicht verwendet**, um Verwechslungen zu vermeiden: Template (Vorlagen, ADR 0030), Mapping (S56), Module (`require`
  in `core.script`), Function (Funktionen in Ausdrücken), Snippet (Kopieren und Einfügen), Custom action (träfe
  Plugin-Bausteine nicht), Macro, Subflow, Component.

### Namen

- **Im Projekt** fester Namensraum `project`, reserviert wie `core` (kein Plugin darf ihn nennen; schon vor der
  Umsetzung reserviert, damit kein Plugin ihn belegt).
- **Name aus dem Dateinamen:** `actions/clean-address.action.yaml` → `project.clean-address`; Kleinbuchstaben, Ziffern,
  `-`. Der Ordner geht nicht in den Namen ein (Verschieben ändert den Typ nicht); zwei Dateien derselben Art mit
  demselben Namen sind ein Fehler – wie bei allen Bausteinen (ADR 0032).
- **Actions und Transforms** haben getrennte Namensräume ([ADR 0013](adr/0013-typnamen-namensraeume.md)):
  `project.clean` darf es als Action und als Transform geben.
- **In Plugins** der Namensraum des Plugins; derselbe Name aus Programm und YAML ist ein Fehler.
- Beim Umzug eines Bausteins vom Projekt in ein Plugin ändert sich der Name einmal; das Anpassen der Aufrufer gehört zu
  Punkt 8 („Umbenennen“).

### Anzeige im Lauf

- **Log und Fehlermeldungen beim Lauf** mit Präfix `<äußere Action>/<innerer Schritt>: …`, z. B.
  `send/pack: folder "out" is empty` (siehe „Lauf“ unter 2.).
- **Historie und Daten je Schritt** zeigen zunächst nur die äußere Action mit Input und Output; das Hineinschauen folgt
  mit Punkt 7.
- **Fehler beim Laden** mit Position in der Datei des Bausteins (`datei:zeile:spalte: error|warning: text`), bei
  Bausteinen aus Plugins mit dem Pfad im Plugin-Ordner, und dazu eine Meldung an der Zeile des Aufrufers.

## Fragen und Entscheidungen

Ursprünglich offene Fragen, inzwischen alle mit einer Entscheidung des Maintainers (Datum am Punkt). Die Punkte 1–5
gehen in die ADR; 6–10 präzisieren die Umsetzungsschritte.

### 1. Dateiformat

**Festgelegt (Maintainer 2026-12-02):** Der Kopf liefert die vollständige **Definition des Bausteins**, so wie ein
eingebauter Baustein seinen Descriptor liefert (`internal/action/action.go`, [ADR 0014](adr/0014-action-descriptor-schema.md),
Referenz nach E15b) und ein Plugin `describe`: Name, Felder unter `with:`, Beschreibung, Beispiel, Outputs, Fehler,
Grenzen. Katalog, Editor, Hilfe, Schema-Prüfung und Website behandeln ihn dann wie jeden anderen Baustein. Die
`parameters` eines Workflows reichen dafür nicht: Sie kennen weder Format (Pfad, Connection, Secret, Ziel), Beispiel
noch mehrzeiligen Text.

| Descriptor | Im Kopf | Bemerkung |
|---|---|---|
| `type` | – | aus Namensraum und Dateiname (`project.<name>` bzw. `<plugin>.<name>`) |
| `label`, `description`, `category` | `label`, `description`, `category` | wie bei eingebauten Bausteinen; Texte englisch; `category` siehe unten |
| `schema` (Felder unter `with:`) | `with:` | je Feld Typ, Beschreibung, Pflicht, Standardwert, Auswahl, Format, Beispiel |
| `example` | `example` | YAML-Ausschnitt eines Aufrufs |
| `outputs` | `outputs` | Action: Felder von `result.output` mit Typ, Beschreibung und Wert (Ausdruck); Transform: Felder, die er setzt |
| `records` | `records` | nur Transform |
| `errors`, `limits` | `errors`, `limits` | Text bzw. Liste |
| – | `internal` | `true`: nur für Bausteine desselben Namensraums, nicht in Palette und Reference (siehe 1.) |

Skizze:

```yaml
apiVersion: runnel/v1
kind: Action
label: Archive and Mail
description: Packs the files of a folder into a ZIP archive and sends it by mail
category: files
with:
  folder:
    type: string
    required: true
    format: path
    description: Folder to pack, relative to the project folder
    example: out
  to:
    type: string
    required: true
    description: Addresses, separated by commas
  mail:
    type: string
    format: connection
    connectionTypes: [smtp]
    description: Connection of the mail server
outputs:
  path:
    type: string
    description: Path of the archive
    value: "{{ results.pack.output.path }}"
errors: Fails when the folder is empty or the mail cannot be sent.
example: |
  type: project.archive-and-mail
  with:
    folder: out
    to: team@example.com
    mail: office
actions:
  - id: start
    type: core.start
  - id: pack
    type: archive.create
    with:
      source: "{{ with.folder }}/*"
      target: "archive/{{ formatDate(now(), 'yyyyMMdd') }}.zip"
  - id: send
    type: mail.send
    with:
      connection: "{{ with.mail }}"
      to: "{{ with.to }}"
      attachments: ["{{ results.pack.output.path }}"]
links:
  - { from: start, to: pack }
  - { from: pack, to: send }
```

**Schreibweise der Felder (Entscheidung des Maintainers 2026-12-02):** kompakt wie in der Skizze; daraus erzeugt
Runnel das JSON Schema – nicht JSON Schema direkt wie bei Plugins. Dieselben Formate wie bei den eingebauten Bausteinen
(`path`, `connection`, `secret`, `target`, `field`, mehrzeiliger Text, Ausdrücke erlaubt) und Regeln nach
[ADR 0025](adr/0025-einheitliche-parameter.md); Listen und verschachtelte Felder (`fields[]`) erst, wenn ein Fall sie
braucht.

**`category`:** nur eine der festen Kategorien – Actions `general`, `execution`, `files`, `network`, `database`;
Transforms `input`, `transform`, `flow`, `execution`, `combine`, `output`. Sie bestimmt die Gruppe in der Palette und
die Farbe der Kachel auf dem Canvas. Bei Transforms hat sie Folgen: `input` hat keinen Eingang (kein Anschluss auf dem
Canvas, kann nicht zwischen zwei Schritte gelegt werden), `output` keinen Ausgang (die Vorschau führt ihn nicht aus).
Ohne oder mit unbekannter Kategorie steht der Baustein in einer eigenen Gruppe (Projekt bzw. Plugin, wie heute bei
Plugins) mit der allgemeinen Farbe.

**Kategorie und Inhalt bei Transforms (Entscheidung des Maintainers 2026-12-03): geprüft, für die Vorschau
abgeleitet.** Nur ableiten reicht nicht – bei einem Transform mit Ein- und Ausgang wählt der Autor die Gruppe
(`transform`, `flow`, `combine` …). Nur prüfen reicht auch nicht – ein Baustein mit `category: transform` und einem
`csv.output` im Inhalt würde sonst in der Vorschau schreiben.

| Fall | Regel |
|---|---|
| `category: input` | kein `core.from-result` im Inhalt; der Baustein erzeugt die Datensätze selbst |
| jede andere Kategorie (auch ohne) | genau ein `core.from-result` |
| ohne `core.to-result` | nur mit `category: output` – ein Endpunkt wie das Mapping ohne Rückgabe ([ADR 0021](adr/0021-unter-pipelines.md)) |
| `category: output` mit `core.to-result` | erlaubt – schreibt und gibt weiter wie `csv.output` |
| Widerspruch | Fehler beim Laden mit Hinweis, z. B. `transform has no core.from-result; set category: input` |
| Vorschau | überspringt jeden Baustein, der innen (auch verschachtelt) einen Transform der Kategorie `output` enthält – unabhängig von der angegebenen Kategorie, von Runnel abgeleitet |

So passen die Anschlüsse auf dem Canvas immer zum Inhalt, und die Vorschau schreibt nie.

**Icon (Entscheidung des Maintainers 2026-12-02):** Der Kopf hat kein `icon`. Alle zusammengesetzten Bausteine zeigen
im Editor ein festes, gemeinsames Symbol. Eigene Icons sind eine übergreifende Frage und bekommen
später eine gemeinsame Lösung für Plugins und zusammengesetzte Bausteine; Plugins können heute ebenfalls keine Icons liefern
([ADR 0019](adr/0019-plugin-protokoll.md): später nur SVG-Pfaddaten, bis dahin das allgemeine Symbol).

**Vorschlag für eigene Icons (noch nicht entschieden, eigener Schritt außerhalb dieses Themas):** ein gemeinsames Feld
`icon` im Descriptor – gleich für Plugins (`describe`) und den Kopf zusammengesetzter Bausteine –, in zwei Stufen:

1. **Eingebautes Icon über seinen Namen** (`icon: database` oder `icon: csv.input`): eine Auswahl der Icons, die der
   Editor schon hat, nach Motiven benannt (Datenbank, Datei, Mail, Globus, Zahnrad …), aufgelistet in der Reference
   und mit `runnel catalog --icons`. Ein unbekannter Name ergibt eine Warnung und das allgemeine Symbol. Bleibt im
   Corporate Design, ohne Sicherheitsfrage, und reicht für die meisten Fälle.
2. **Eigene Pfaddaten** (`icon: { path: "M4 6h16M4 12h10" }`), wie in ADR 0019 vorgesehen: nur `d`-Daten in einer
   24×24-Fläche, gezeichnet als Linie in `currentColor` mit der Strichstärke der eingebauten Icons, höchstens 4 KB;
   erlaubt sind nur Pfadbefehle, Zahlen und Trennzeichen – keine SVG-Datei, kein HTML, keine Attribute, keine
   Verweise. Der Editor zeichnet sie im eigenen Rahmen als `<path>`; Code lässt sich so nicht einschleusen.

In beiden Stufen bestimmt `category` weiter die Farbe der Kachel (Kennfarben nach dem Corporate Design, ADR 0011);
ohne `icon` bleibt das feste Symbol. Beides ist additiv. Weg: Nachtrag zu ADR 0019 (Namen, Format der Pfaddaten),
Mockup (Auswahl in Reference und Formular), Stufe 1 auch vor den zusammengesetzten Bausteinen für Plugins möglich.

**Zugriff im Inhalt (Entscheidung des Maintainers 2026-12-02):** `{{ with.<feld> }}` – derselbe Name wie beim
Aufruf. Dafür gibt es einen neuen Wurzelnamen `with` für Ausdrücke ([ADR 0006](adr/0006-ausdruckssprache.md)), nur im Inhalt
zusammengesetzter Bausteine; anstelle von `params`, das es dort nicht gibt. In Workflows und Pipelines ist `with` ein
Fehler mit Hinweis.

**Outputs (Entscheidung des Maintainers 2026-12-02):** eine Map nach Namen wie `with:`, je Output Typ, Beschreibung
und Wert an einer Stelle (Skizze). Die Namen stehen **ohne** Präfix `output.`: Ein Output `path` liest der Aufrufer als
`{{ results.<id>.output.path }}`, Katalog und Hilfe zeigen ihn wie bei eingebauten Actions als `output.path`. Ein
Baustein schreibt nur in `output` – wie jede Action (`action.Result.Output`); die übrigen Felder eines Ergebnisses
(`id`, `type`, `status`, `success`, `error`, `durationMs`; [ADR 0006](adr/0006-ausdruckssprache.md)) setzt die
Engine. Erfolg oder Fehler steuert der Baustein über sein Ende (siehe „Ende und Ergebnis“ unter 2.). `output` ist damit
immer ein Objekt; ein ganzer Wert als `output` (z. B. eine Liste wie bei `file.copy`) erst, wenn ein Fall ihn braucht –
das lässt sich ohne Bruch ergänzen.

**Artenrein (festgehalten 2026-12-03):** Eine zusammengesetzte Action besteht nur aus Actions (Inhalt wie ein
Workflow), ein zusammengesetzter Transform nur aus Transforms (Inhalt wie eine Pipeline). Das folgt aus dem
Dateiformat und den getrennten Namensräumen ([ADR 0013](adr/0013-typnamen-namensraeume.md)): Ein Transform-Typ in einer
Action ist ein unbekannter Typ und umgekehrt. Mischen geht nur über die vorhandenen Brücken:

| Richtung | Brücke | Baustein im Projekt | Baustein aus einem Plugin |
|---|---|---|---|
| Action → Pipeline | `core.run-pipeline` mit dem Namen einer Pipeline | ja | nein (der Name meint eine Pipeline des Projekts, siehe Typen unter 3.) |
| Action → Pipeline | Action mit Pipeline als Inhalt (unten) | ja | ja |
| Transform → Workflow | Workflow Executor als Transform (`core.workflow-executor`, S25e1) | ja | nein (Workflows des Projekts) |
| Transform → Workflow | Transform mit Workflow als Inhalt (unten) | später | später |

Ein Plugin, das dieselbe Logik als Action und als Transform anbieten will, liefert zwei Bausteine mit demselben Namen
(z. B. `tax.add-vat` als `add-vat.action.yaml` und als `add-vat.transform.yaml`).

**Action mit Pipeline als Inhalt (Entscheidung des Maintainers 2026-12-03; zurückgestellt am 2026-12-21, #612):** Eine zusammengesetzte
Action darf statt `actions:` eine Pipeline als Inhalt haben (`transforms:` und `links:`); beides zugleich ist ein
Fehler. Sie läuft einmal je Ausführung der Action, wie `core.run-pipeline`: Datensätze kommen bei Bedarf über ein Feld
unter `with:` als Liste zu `core.from-result` hinein und gehen über `core.to-result` als `output.records` heraus, mit
denselben Grenzen wie dort (`maxRows`). Es ist kein neues `kind`, nur eine zweite Art von Inhalt einer Action. So
können auch Bausteine aus Plugins Pipelines nutzen – ohne Pfad ins Projekt.

Abläufe, die Actions und Pipelines mischen, entstehen durch **Zusammensetzen**: ein Workflow-Baustein ruft
Pipeline-Bausteine über ihren Typ auf. Beispiel – zwei Actions, zwei Pipelines, eine zusammenfassende Action:

```yaml
# actions/sync-orders.action.yaml → project.sync-orders (Inhalt: Workflow)
apiVersion: runnel/v1
kind: Action
label: Sync Orders
description: Fetches the export, loads orders and customers and reports the counts
category: database
with:
  url: { type: string, required: true, description: Address of the export }
  db: { type: string, format: connection, connectionTypes: [sqlserver, postgres], required: true }
  to: { type: string, required: true, description: Addresses of the report }
  mail: { type: string, format: connection, connectionTypes: [smtp], required: true }
outputs:
  orders: { type: integer, description: Orders loaded, value: "{{ results.orders.output.count }}" }
actions:
  - { id: start, type: core.start }
  - id: fetch                                   # Action 1
    type: http.request
    with: { url: "{{ with.url }}", saveTo: "in/export.zip" }
  - id: unpack                                  # Action 2
    type: archive.extract
    with: { source: in/export.zip, target: in/export }
  - id: orders                                  # Pipeline 1
    type: project.load-orders
    with: { file: in/export/orders.csv, db: "{{ with.db }}" }
  - id: customers                               # Pipeline 2
    type: project.load-customers
    with: { file: in/export/customers.csv, db: "{{ with.db }}" }
  - id: report                                  # fasst zusammen
    type: mail.send
    join: all
    with:
      connection: "{{ with.mail }}"
      to: "{{ with.to }}"
      subject: Sync done
      text: "{{ results.orders.output.count }} orders, {{ results.customers.output.count }} customers"
links:
  - { from: start, to: fetch }
  - { from: fetch, to: unpack }
  - { from: unpack, to: orders }
  - { from: unpack, to: customers }
  - { from: orders, to: report }
  - { from: customers, to: report }
```

```yaml
# actions/load-orders.action.yaml → project.load-orders (Inhalt: Pipeline)
apiVersion: runnel/v1
kind: Action
label: Load Orders
description: Reads the orders of a CSV file into the database
category: database
internal: true
with:
  file: { type: string, format: path, required: true }
  db: { type: string, format: connection, connectionTypes: [sqlserver, postgres], required: true }
outputs:
  count: { type: integer, description: Orders written, value: "{{ transforms.save.written }}" }
transforms:
  - { id: read, type: csv.input, with: { path: "{{ with.file }}" } }
  - { id: save, type: db.table-output, with: { connection: "{{ with.db }}", table: orders } }
links:
  - { from: read, to: save }
```

Die Feldnamen der Skizze (`saveTo`, `source`, `target`, der Ausdruck für die Zahl geschriebener Datensätze) zeigen das
Prinzip; die genaue Form klärt die Umsetzung. Vorteile gegenüber einer Pipeline direkt im Workflow-Baustein: jede Datei
hat eine Art von Inhalt, der Editor braucht keinen Canvas im Canvas, Meldungen bleiben bei zwei Ebenen
(`orders/read: …`), die Teile lassen sich einzeln ausprobieren, und die Engine braucht nichts Neues (Bausteine in
Bausteinen sind entschieden: Tiefe 10, kein Selbstaufruf).

**Interne Bausteine (Entscheidung des Maintainers 2026-12-03):** `internal: true` im Kopf. Ein interner Baustein
erscheint nicht in Palette und Reference und darf nur von Bausteinen desselben Namensraums genutzt werden (nicht von
Workflows und Pipelines des Projekts); Kopf, Felder und Prüfung wie bei jedem Baustein. Für Hilfsteile wie
`project.load-orders` oben, vor allem in Plugins.

**Nicht vorgesehen:** eine Pipeline direkt eingebettet in einen Schritt eines Workflow-Bausteins
(`core.run-pipeline` mit `pipeline:` statt `path:`). Das brächte verschachteltes YAML, einen Canvas im Canvas, eine
dritte Ebene für Meldungen und Daten je Schritt und eine eigene Prüfung – ohne Fall, den Zusammensetzen mit internen
Bausteinen nicht abdeckt.

**Transform mit Workflow als Inhalt (Entscheidung des Maintainers 2026-12-03, später, nicht Teil von 1.1):** Die
Umkehrung ist denkbar und lässt sich ohne Bruch ergänzen: ein Baustein `kind: Transform` mit `actions:` als Inhalt. Der
innere Workflow läuft je Datensatz (später auch je Gruppe), wie der Workflow Executor aus S25 – nur mit festem Inhalt
statt Pfad, daher auch in Plugins möglich. Die Werte unter `with:` werden je Datensatz ausgewertet
(z. B. `{{ record.customerId }}`), die `outputs` werden zu Feldern des Datensatzes, ein Fehler im Inneren schickt den
Datensatz über den Fehler-Link des Transforms; `internal` gilt wie oben. Voraussetzung ist der Workflow Executor mit
Parallelität (`copies`), Grenzen und Zeitlimit je Ausführung (S25c–e); ein Workflow je Datensatz ist teuer, und die
häufigen Fälle (eine Anfrage, eine Mail je Datensatz) decken die Transforms der Namensräume wie `http.*` und `mail.*`
besser ab.

**Erlaubte Teile des Inhalts (Entscheidung des Maintainers 2026-12-02):** nur der Ablauf und die Anordnung im Editor,
kein `settings`. Was den Lauf als Ganzes steuert, übernimmt die äußere Action bzw. der äußere Lauf; so verhält sich ein
Baustein überall gleich, und es gibt keine zwei Stellen für dieselbe Einstellung.

| Feld | Action (aus `*.workflow.yaml`) | Transform (aus `*.pipeline.yaml`) |
|---|---|---|
| `actions` bzw. `transforms`, `links`, `layout` | erlaubt | erlaubt |
| `description` | erlaubt (Teil des Kopfs) | erlaubt (Teil des Kopfs) |
| `name` | nicht erlaubt – `label` und Name aus der Datei | ebenso |
| `parameters` | nicht erlaubt – `with:` | ebenso |
| `outputs` als Liste | nicht erlaubt – Map im Kopf | – |
| `settings.timeout` | nicht erlaubt – `timeout` der äußeren Action | – |
| `settings.onError` | nicht erlaubt – Fehler der äußeren Action, Fehler-Workflow des äußeren Laufs | ebenso |
| `settings.maxConcurrentRuns` | nicht erlaubt – kein eigener Lauf | – |
| `settings.bufferSize`, `batchSize`, `strict` | – | nicht erlaubt – es gelten die der äußeren Pipeline |
| `settings.maxErrors` | – | nicht erlaubt – Fehler zählen zur äußeren Pipeline |

In den Schritten sind alle ihre Optionen erlaubt (`with`, `timeout`, `retry`, `continueOnError`, `join`, `forEach`
bzw. die der Transforms), dazu `core.success` und `core.abort` (siehe „Ende und Ergebnis“ unter 2.). Ein verbotenes
Feld meldet `validate` mit dem Ersatz, z. B. `settings.timeout is not allowed in a composite action; set timeout on
the action that uses it`. Einzelne Einstellungen lassen sich später ohne Bruch erlauben, wenn ein Fall sie braucht.
Welche Typen ein Baustein nutzen darf, ist eine eigene Frage (Punkt 3).

**Skizze eines Transforms** (Dateiname `transforms/add-vat.transform.yaml`, Typ `project.add-vat`):

```yaml
apiVersion: runnel/v1
kind: Transform
label: Add VAT
description: Adds the VAT and the gross amount to every record
category: transform
with:
  amount:
    type: string
    required: true
    format: field
    description: Field with the net amount
    example: net
  rate:
    type: number
    default: 19
    description: VAT rate in percent
outputs:
  vat:
    type: number
    description: VAT of the record, rounded to cents
  gross:
    type: number
    description: Net amount plus VAT
records: Passes every record on with vat and gross.
errors: A record whose amount is not a number goes to the error link; without one, the pipeline stops.
example: |
  type: project.add-vat
  with:
    amount: net
    rate: 7
transforms:
  - id: in
    type: core.from-result
  - id: calc
    type: core.calculate
    with:
      fields:
        - { name: vat, value: "{{ round(record[with.amount] * with.rate) / 100 }}" }
        - { name: gross, value: "{{ record[with.amount] + record.vat }}" }
  - id: out
    type: core.to-result
links:
  - { from: in, to: calc }
  - { from: calc, to: out }
```

Ein- und Ausgang sind wie beim Mapping (S56, [ADR 0021](adr/0021-unter-pipelines.md)) `core.from-result` und
`core.to-result` – im Editor „Records from Caller“ bzw. „Records to Caller“. `outputs` nennt beim Transform die
Felder, die er setzt (wie „Fields set“ im Katalog); ohne `value`, denn die Werte setzen die Schritte. Ein Datensatz, den ein
innerer Schritt ohne eigenen Fehler-Link nicht verarbeiten kann (hier `core.calculate`), soll an den Fehler-Link des
äußeren Transforms gehen (siehe 6.).

**Ändern, Entfernen und Umbenennen bei Transforms (Entscheidung des Maintainers 2026-12-02):**

- **Im Inhalt:** wie in jeder Pipeline über die inneren Schritte – ändern mit `core.calculate` oder `core.convert` und
  dem Namen eines vorhandenen Felds, entfernen mit `core.select-fields` (`remove`), fest umbenennen mit
  `core.select-fields` (`fields[].as`).
- **Schema:** Welche Felder am Ausgang ankommen, ergibt sich aus den inneren Schritten – das Schema bei `core.to-result`
  ([ADR 0021](adr/0021-unter-pipelines.md), Typsystem). Editor, `validate` und die Vorschläge für `record.` sehen
  geänderte und entfernte Felder ohne Angabe im Kopf.
- **Kopf:** beschreibt nur, wie bei eingebauten Transforms: `outputs` nennt neue und geänderte Felder mit Typ; was
  entfällt, steht im Text unter `records` (wie bei `core.select-fields`; der Descriptor hat kein Feld für entfernte
  Felder). `validate` warnt, wenn ein Feld aus `outputs` nicht bei `core.to-result` ankommt.
- **Namen durch den Aufrufer:** ein Feld unter `with:` mit Standardwert (wie `into` bei `core.split-field`); in
  `outputs` steht der Name in spitzen Klammern, wie im Katalog der eingebauten Transforms (`<into>`), im Inhalt als
  Ausdruck:

  ```yaml
  with:
    vatField:
      type: string
      default: vat
      description: Name of the field for the VAT
  outputs:
    <vatField>:
      type: number
      description: VAT of the record, rounded to cents
  # im Inhalt:
  #   - { name: "{{ with.vatField }}", value: "{{ round(record[with.amount] * with.rate) / 100 }}" }
  ```

  **Voraussetzung im Kern (S83, umgesetzt):** Felder, die Namen von Feldern bestimmen, werten Ausdrücke mit Werten
  aus, die für den Lauf gleich bleiben (`params`, `vars`, `env`, später `with`), vor dem Start der Pipeline
  ([ADR 0006, Nachtrag S83](adr/0006-ausdruckssprache.md#nachtrag-2026-12-03-s83)); vorher ergab
  `name: "{{ params.x }}"` ein Feld mit genau diesem Namen (K21). Für `with` kommt nur der Name zu `expr.NameRoots`
  hinzu.

### 2. Ausführung

- **Lauf (Entscheidung des Maintainers 2026-12-03):** kein eigener Lauf – der Baustein läuft unsichtbar in der
  äußeren Action, wie eine eingebaute Action: keine eigene Lauf-ID, kein eigener Eintrag in der Historie. Abbrechen,
  `timeout` und `retry` der äußeren Action gelten für den ganzen Inhalt. Im Log erscheinen die inneren Schritte mit
  Präfix (`send/pack: …`, wie bei `core.run-workflow`, [ADR 0017](adr/0017-sub-workflows.md)), Start und Ende als
  Debug. Historie und Daten je Schritt zeigen zunächst nur die äußere Action (siehe „Anzeige im Lauf“); das
  Hineinschauen folgt mit Punkt 7. Läuft die äußere Action mit `forEach` parallel, hat jede Ausführung ihren eigenen
  inneren Zustand. Ein eigener Lauf je Verwendung (wie `core.run-workflow`, K10) wäre zu schwer – mit `forEach` über
  1.000 Einträge wären es 1.000 Läufe.
- **Optionen der äußeren Action:** `forEach`, `retry`, `timeout` und `onError` der äußeren Action wirken auf den ganzen
  Baustein; `settings` gibt es in der Datei des Bausteins nicht (siehe „Erlaubte Teile des Inhalts“ unter 1.).
- **Unabhängig vom Projekt (Entscheidung des Maintainers 2026-12-03):** Im Baustein gelten nur die Standardwerte von
  Runnel, nicht die Einstellungen des Projekts (z. B. `join: all` statt `defaultJoin`) – für Bausteine im Projekt wie
  aus Plugins, damit sich ein Baustein beim Umzug ins Plugin nicht anders verhält. Anderes Verhalten steht am inneren
  Schritt (z. B. `join`).
- **Alles kommt über `with:` (Entscheidung des Maintainers 2026-12-03):** Ein Baustein sieht von außen nur, was der
  Aufrufer unter `with:` übergibt – einheitlich für Bausteine im Projekt und aus Plugins. Eingebaute Bausteine lesen
  intern auch keine Variablen, Umgebungsvariablen oder Secrets; so ist ein Baustein in sich geschlossen, seine
  Abhängigkeiten stehen im Kopf, und er verhält sich überall gleich.
- **Ausdrücke im Baustein (Entscheidung des Maintainers 2026-12-03):**

  | Wurzel | im Baustein |
  |---|---|
  | `with` | die Felder des Aufrufs |
  | `result`, `results`, `action` | nur die inneren Schritte |
  | `row` | nur das `forEach` eines inneren Schritts; das `row` der äußeren Action kommt über `with:` (`folder: "{{ row.path }}"`) |
  | `run` | der äußere Lauf (`run.id`, `run.startedAt` …) – es gibt nur einen Lauf |
  | `params` | gibt es nicht – ersetzt durch `with` |
  | `vars`, `${NAME}` | nein – über `with:` |
  | `env`, `${env:…}` | nein – über `with:` (siehe 3.) |
  | `${secret:…}` | nein – über Connections oder ein Feld mit `format: secret` (siehe 3.) |
  | `request` | nein – über `with:` (`customer: "{{ request.body.customer }}"`) |

  Ein Verweis auf eine nicht erlaubte Wurzel ist ein Fehler beim Laden mit Hinweis auf `with:`.
- **Selbstaufruf (Entscheidung des Maintainers 2026-12-03):** ein Fehler beim Laden. `type` enthält keine Ausdrücke,
  Runnel findet jeden Kreis also vollständig, auch über mehrere Bausteine, und nennt ihn
  (`project.a calls itself: project.a → project.b → project.a`). Dazu eine Tiefe von höchstens 10 beim Lauf als
  Sicherung, für Bausteine aus Projekt und Plugins zusammen.
- **Ende und Ergebnis (Entscheidung des Maintainers 2026-12-02):** wie bei einem Workflow – `core.success` und
  `core.abort` sind nicht nötig. Folgt auf eine Action kein Link mehr, entscheidet ihr Ergebnis; ein nicht behandelter
  Fehler lässt den Baustein und damit die äußere Action fehlschlagen (dort greifen `retry`, `onError` und Fehler-Links).
  `core.success` und `core.abort` beenden nur den Baustein, nicht den äußeren Workflow; die Meldung von `core.abort`
  wird zur Fehlermeldung der äußeren Action. Kann ein Wert unter `outputs` nicht berechnet werden, weil ein Schritt,
  auf den er sich bezieht, nicht gelaufen ist (z. B. nach `core.success` in einem anderen Zweig), schlägt die äußere
  Action fehl – mit Name des Outputs und des Schritts in der Meldung.

### 3. Sicherheit bei Bausteinen aus Plugins

- **Erlaubte Typen (Entscheidung des Maintainers 2026-12-02):**

  | Typen im Inhalt | Baustein im Projekt | Baustein aus einem Plugin |
  |---|---|---|
  | eingebaute Typen (`core.*`, `file.*`, `http.*`, `db.*` …) | ja | ja |
  | eigener Namensraum (`project.*` bzw. `<plugin>.*`, auch Plugin-Typen mit Programm) | ja | ja |
  | freigegebene Plugins des Projekts | ja | nein (Punkt 5) |
  | `project.*` aus einem Plugin | – | nein – das Plugin hängt nicht vom Inhalt eines Projekts ab |
  | `core.run-workflow`, `core.run-pipeline` | ja | nein – ihre Namen meinen Workflows und Pipelines des Projekts; stattdessen eigene Bausteine |
  | `http.response` | nein | nein – die Antwort an den HTTP-Aufrufer ist eine Wirkung nach außen; sie gibt der Workflow selbst (Entscheidung 2026-12-03) |
  | `shell.*`, `core.script` | ja | ja, bei der Freigabe hervorgehoben |

  Ein Baustein im Projekt darf alle Typen nutzen, die ein Workflow des Projekts nutzen kann (geprüft werden nur Selbstaufruf und Tiefe 10). Ein
  Baustein aus einem Plugin muss in jedem Projekt gleich funktionieren. Ein nicht erlaubter Typ ist ein Fehler beim
  Laden, z. B. `type core.run-workflow is not allowed in a composite action of a plugin; use a composite action of the
  plugin instead`. Lockerungen (z. B. eine Liste anderer Plugins in `<name>.plugin.yaml`) lassen sich ohne Bruch ergänzen.
- **Typen bei der Freigabe anzeigen:** `type` enthält keine Ausdrücke, Runnel liest die genutzten Typen also vollständig
  aus den Dateien – das Plugin muss sie nicht angeben. `runnel plugins` und die Freigabe zeigen sie, hervorgehoben
  `shell.*`, `core.script` und Datei-Actions. Eine geänderte YAML-Datei ändert den Hash des Plugin-Ordners und braucht
  eine neue Freigabe ([ADR 0019](adr/0019-plugin-protokoll.md)).
- **Secrets (Entscheidung des Maintainers 2026-12-02, 2026-12-03 auf alle Bausteine ausgedehnt): wie
  Umgebungsvariablen.** Kein Baustein liest keine Secrets des Projekts per Name (`${secret:…}` im Inhalt ist ein Fehler beim Laden). Zugangsdaten
  kommen über Connections (siehe 4.) oder über ein Feld unter `with:` mit `format: secret`, das der Aufrufer mit
  `${secret:NAME}` füllt – wie heute nur in Feldern dieses Formats erlaubt (S39a). Im Inhalt darf ein solches Feld nur
  in Felder mit `format: secret` der inneren Schritte gehen; der Wert bleibt im Log und in den Daten je Schritt
  maskiert.
- **Umgebungsvariablen (Entscheidung des Maintainers 2026-12-02, 2026-12-03 auf alle Bausteine ausgedehnt):** Kein
  Baustein liest Umgebungsvariablen selbst – weder `${env:…}` noch `{{ env.… }}`; eingebaute Bausteine tun das intern
  auch nicht. Braucht er einen Wert daraus, kommt er über ein Feld unter `with:`, das der Aufrufer z. B. mit
  `${env:EXPORT_DIR}` füllt. Ein Verweis im Inhalt ist ein Fehler beim Laden mit diesem Hinweis. Gilt für Bausteine im
  Projekt wie aus Plugins (siehe „Alles kommt über `with:`“ unter 2.).
- **Dateien außerhalb des Projekts (Entscheidung des Maintainers 2026-12-03): nur über `with:`.** Ein fester Pfad im
  Baustein (nicht aus `with:`) muss relativ sein und im Projektordner bleiben, Code eines Plugins im Plugin-Ordner
  (siehe „Pfade“ unter 4.). Ein absoluter Pfad (`C:\…`, `\\server\…`) oder ein `..`, das hinausführt, ist ein Fehler
  beim Laden, z. B. `fixed path "C:\temp" leaves the project folder; pass it as a field under with:`. Einheitlich für
  Bausteine im Projekt und aus Plugins – die Ordner des Rechners kennt nur der Aufrufer. Pfade aus `with:` sind nicht
  beschränkt: Der Aufrufer darf heute schon überall hin (z. B. UNC-Freigaben); eine Grenze im Baustein schützte nichts.
- **Adressen (Entscheidung des Maintainers 2026-12-03): feste Hosts erlaubt, bei der Freigabe angezeigt.** Ein Verbot
  passt nicht (ein msgraph-Plugin ruft immer `graph.microsoft.com` auf). Runnel liest die festen Hosts wie die Typen aus
  den Dateien; `runnel plugins` und die Freigabe zeigen sie (z. B. `graph.microsoft.com, login.microsoftonline.com`),
  Hosts aus `with:` oder einer Connection als „Host vom Aufrufer“. Beim Lauf erzwingt Runnel nichts – das bräuchte einen
  Proxy oder eine Sandbox, eine neue Sicherheitsgrenze mit eigener ADR; auch Plugins mit Programm erreichen heute
  beliebige Hosts. Eine Liste erlaubter Hosts in `<name>.plugin.yaml`, beim Lauf geprüft, lässt sich ohne Bruch ergänzen.
  Bausteine im Projekt: keine Anzeige und keine Grenze, wie bei Workflows (Hosts sind keine Eingabe von außen).
- Gehört in den Abschnitt „Sicherheit“ der ADR (neue Angriffsfläche nach [AGENTS.md](../AGENTS.md#sicherheit)).

### 4. Connections, Variablen und Pfade

- **Connections als Parameter (Entscheidung des Maintainers 2026-12-02):** wie in der Skizze – ein Feld unter `with:`
  mit `format: connection` und `connectionTypes` (daraus wird `format: runnel-connection` mit `x-runnel-connection`
  im Schema, wie bei Plugins, [ADR 0022](adr/0022-connections-secrets.md)). Der Aufrufer gibt den Namen einer Connection des
  Projekts an; der Editor bietet nur Connections der erlaubten Typen an. Im Inhalt reicht der Baustein ihn weiter
  (`connection: "{{ with.mail }}"`). `validate` prüft beim Aufrufer, dass die Connection existiert und ihr Typ passt,
  und im Baustein, dass `connectionTypes` zu den Typen des inneren Schritts passt. Über Connections kommen auch
  Zugangsdaten in einen Plugin-Baustein (siehe „Secrets“ unter 3.); für den msgraph-Fall zentral.
- **Variablen des Projekts und Environments (Entscheidung des Maintainers 2026-12-03):** Kein Baustein sieht sie –
  anders als ein Sub-Workflow ([ADR 0017](adr/0017-sub-workflows.md)). Der Aufrufer übergibt Werte über `with:`, z. B.
  `folder: ${EXPORT_DIR}` (siehe „Alles kommt über `with:`“ unter 2.).
- **Pfade (Entscheidung des Maintainers 2026-12-03):**

  | Pfad | Bezug |
  |---|---|
  | Daten (`source`, `target`, `path` …), relativ | Projektordner wie für jeden Workflow ([ADR 0020](adr/0020-relative-pfade.md)); Pfade aus `with:` meint der Aufrufer ebenso |
  | Code eines Bausteins im Projekt (`file:` bei `core.script` und `shell.powershell`, `require`) | Projektordner, wie heute (`scripts/…`) |
  | Code eines Bausteins aus einem Plugin | Plugin-Ordner – das Plugin bringt seine Skripte mit; der Pfad muss darin bleiben, `require` liest aus `scripts/` des Plugins |

  Felder mit Code erkennt Runnel an einem eigenen Format für Code-Dateien im Schema, nicht an einer Ausnahme je Action.
  Die Dateien liegen im Plugin-Ordner und sind damit vom Hash und der Freigabe erfasst.

### 5. Bausteine anderer Plugins

Abhängigkeiten zwischen Plugins. Entschieden (Tabelle unter 3.): zunächst nur Kern und der eigene Namensraum.

### 6. Transforms aus einer Pipeline

- **Grundlage:** das Mapping (S56).
- **Felder:** entschieden – das Schema ergibt sich aus den inneren Schritten, `outputs` beschreibt sie (siehe „Ändern,
  Entfernen und Umbenennen“ unter 1.).
- **Eingänge und Ausgänge (Entscheidung des Maintainers 2026-12-03):** zunächst genau ein Eingang und höchstens ein
  Ausgang, wie beim Mapping (S56); Regeln zur Kategorie unter 1. Mehrere Eingänge (wie `core.merge-join`), Info-Links
  (S23b) und Ziele (`runnel-target`) erst, wenn ein Fall sie braucht – ohne Bruch ergänzbar (die Engine kennt benannte
  Eingänge seit S23c, das Mapping noch nicht).
- **Fehler eines Datensatzes (Entscheidung des Maintainers 2026-12-03):** Ein Datensatz, den ein innerer Schritt ohne
  eigenen Fehler-Link nicht verarbeiten kann, geht an den Fehler-Link des äußeren Transforms; ohne einen stoppt die
  Pipeline wie bei eingebauten Transforms. Die Meldung nennt den inneren Schritt (`vat/calc: …`). Fehler-Links im
  Baustein sind erlaubt und fangen Fehler schon dort ab. Gezählt wird für `maxErrors` der äußeren Pipeline (siehe
  „Erlaubte Teile des Inhalts“ unter 1.).
- **Leistung:** keine Entscheidung nötig. Der Umsetzungs-PR misst mit einem Benchmark (`-benchmem`) den Aufwand je
  Datensatz – Baustein gegenüber denselben Schritten direkt in der Pipeline; Nachweis ohne Grenzwert (AGENTS.md).
  Erwartet ist wenig Aufwand, da die inneren Transforms in derselben Engine laufen; dazu kommt nur der Übergang über
  `core.from-result` und `core.to-result`.

### 7. Fehlermeldungen und Hineinschauen (Entscheidung des Maintainers 2026-12-03)

- **Meldungen:** mit äußerem und innerem Schritt, entschieden unter „Anzeige im Lauf“.
- **Baustein öffnen:** Doppelklick oder „Open definition“ öffnet die Datei des Bausteins – im Projekt bearbeitbar, aus
  Plugins nur lesbar.
- **Daten der inneren Schritte:** Der Recorder (E23) speichert sie schon in der ersten Umsetzung unter
  `<äußere Action>/<innerer Schritt>`, mit denselben Grenzen wie heute; die API wird später nur ergänzt. Sie im Editor zu
  zeigen, wenn man den Baustein aus dem Lauf heraus öffnet (bei `forEach` je Eintrag), ist ein eigener Editor-Schritt
  nach dem ersten.

### 8. Änderungen und Abhängigkeiten (Entscheidung des Maintainers 2026-12-03)

- **Aufrufer prüfen:** fast ohne Eigenes – der Kopf liefert den Descriptor mit Schema, der Baustein steht im Katalog des
  Projekts wie jede Action. Die vorhandene Prüfung der Felder unter `with:` greift damit von selbst (unbekannte Felder,
  fehlende Pflichtfelder, Typen, Connection-Typen). Ändert sich die Datei eines Bausteins, prüft der Editor die Aufrufer
  neu, wie bei geänderten Plugins.
- **Umbenennen im Projekt:** Beim Umbenennen der Datei bietet der Editor wie bei E12 an, `type:` in allen Aufrufern
  anzupassen.
- **Umzug ins Plugin:** keine automatische Anpassung (zwei Quellen), aber eine Meldung, die hilft:
  `unknown type project.add-vat; plugin "tax" provides tax.add-vat`.
- **`requires` in `<name>.plugin.yaml`:** für alle Plugins, nicht nur für YAML-Bausteine (z. B. `requires: ">=1.2"`); beim
  Laden mit klarer Meldung abgelehnt statt mit einer Kette von „unknown type“. Steht in der
  [Plugin-Roadmap](PLUGINS-ROADMAP.md#abhängigkeiten-vom-kern); ein eigener kleiner Schritt vor den Plugin-Bausteinen.

### 9. Editor (Entscheidung des Maintainers 2026-12-03)

Mockup vor der Umsetzung (AGENTS.md, „Oberfläche“). Reihenfolge:

1. **Anzeige und Kopf:** in Palette und Reference in seiner Kategorie, mit festem Symbol und Hinweis auf die Quelle
   („Project“ bzw. Name des Plugins). Die Datei hat dieselben Ansichten wie ein Workflow bzw. eine Pipeline: **Canvas**
   für den Inhalt und **YAML**. Der Kopf (`label`, `description`, `category`, Felder unter `with:`, `outputs`) steht im
   Panel „Properties“, wenn nichts ausgewählt ist – dort, wo ein Workflow heute seine Parameter und Outputs zeigt. Ob
   der Kopf mit vielen Feldern stattdessen eine dritte Ansicht **Formular** braucht, klärt das Mockup.
2. **Ausprobieren:** den Baustein für sich laufen lassen, mit einem Formular für die Werte unter `with:` (vorbelegt aus
   `example`); der Lauf erscheint im Editor wie andere Läufe aus dem Editor.
3. **Daten der inneren Schritte** aus dem Lauf heraus (Punkt 7).
4. **„Save as building block“ (niedrigste Priorität, zuletzt):** ausgewählte Knoten in einen Baustein verschieben und
   durch einen Knoten ersetzen. Am aufwendigsten – Runnel muss erkennen, welche Werte von außen kommen und als Felder
   unter `with:` hineingehen.

### 10. Berührung mit anderen Entscheidungen (Entscheidung des Maintainers 2026-12-03)

- **Vorlagen ([ADR 0030](adr/0030-vorlagen-katalog.md)):** Vorlagen dürfen `.action.yaml`- und `.transform.yaml`-Dateien
  mitbringen – es sind gewöhnliche Dateien des Projekts. Es gelten die vorhandenen Regeln: vorhandene Dateien werden nie
  überschrieben, `minVersion` der Vorlage deckt die Runnel-Version ab.
- **Stabilität ([ADR 0029](adr/0029-stabilitaet-versionen.md)):** geplant als erstes Feature für **Version 1.1**; die
  Entwicklung beginnt nach 1.0, diese Datei ist das ausführliche Konzept dafür. Als neue Dateiart in einer
  Minor-Version ist das additiv. Das Dateiformat wird mit 1.1 eine Zusage; vorher keine halben Stände in einem
  Release (AGENTS.md, „Lauffähig nach jedem PR“) – Teile, die vor dem Release fertig sind, bleiben bis dahin nicht
  freigeschaltet.
- **Nicht Teil dieses Themas:** MCP (S53). Ob Bausteine dort als Tools erscheinen, entscheidet S53; da der Kopf ein
  vollständiger Descriptor ist, ließe sich das ohne Bruch ergänzen.

## Reihenfolge

Teilung des Maintainers vom 2026-12-12 (#524), als erstes Feature für 1.1:

1. #610: ADR 0034 (Punkte 1–5, Abschnitt „Sicherheit“).
2. #611: zusammengesetzte Actions aus dem Projekt (Laden, Prüfung, Katalog, Ausführung).
3. #659: interne Bausteine (`internal: true`), abgeteilt aus #612.
4. #613 Mockup, dann #614: Editor (Punkt 9, Schritte 1–3).
5. #615: Plugins als weitere Quelle (`executable` optional, Freigabe mit Anzeige der Typen und Hosts). **Pilot:** P19
   `plugin-backup` ([Plugin-Roadmap](PLUGINS-ROADMAP.md#sicherung-plugin-backup)) im eigenen Repository, nur aus
   YAML-Bausteinen und einem Skript (`archive.*`, `file.*`, `transfer.*`, `db.execute`, `core.script`); prüft Plugins
   ohne `executable`, Connections über `with:`, interne Bausteine, die Hervorhebung bei der Freigabe, Maskierung und
   Fehlermeldungen. Feste Hosts hat es nicht; die prüfen die Tests im Kern (S129b). Bis 2026-12-15 war P16
   `plugin-notify` der Pilot. Danach P10 `plugin-msgraph` mit
   YAML und Programm. `requires` in `<name>.plugin.yaml` ist schon umgesetzt.
6. #616: „Save as building block“ (Punkt 9, Schritt 4; eigenes Mockup).

Mapping (S56, #480, #481) ist mit 1.1 umgesetzt. #612 Action mit Pipeline als Inhalt und #617 zusammengesetzte
Transforms sind zurückgestellt, ohne Milestone (Entscheidung des Maintainers 2026-12-21): Mapping, Executors und
Bausteine mit `core.run-pipeline` decken das meiste ab, und kein geplantes Plugin braucht sie. Beide brauchen denselben
Umbau der Pipeline-Engine (Werte unter `with` in Transforms); er gehört zum ersten Schritt, der wieder aufgenommen wird.
Bis dahin rufen Bausteine im Projekt Pipelines mit `core.run-pipeline` auf. Ausdrücke in Feldnamen (S83)
sind umgesetzt. Ein Transform mit Workflow als Inhalt käme erst danach; bis dahin dient der Workflow-Executor (S25e).

Der Namensraum `project` ist seit 1.0 reserviert.

## Verlauf

- **Backlog-Zeile** „Zusammengesetzte Bausteine“ in der Roadmap: Dateien, Quellen, Namen, offene Punkte (Fehlermeldungen,
  Hineinschauen, Pfade, Variablen und Secrets, Bausteine anderer Plugins), Reihenfolge.
- **Plugin-Roadmap**, Abschnitt „Abhängigkeiten vom Kern“: Wege A, B und C; Empfehlung A.
- **2026-12-02:** Prüfung des Konzepts (Punkte 1–4 und 6–10 ergänzt); Zusammenführung in diese Datei auf Wunsch des
  Maintainers; Begriffe „composite action/transform“ und `kind: Action`/`Transform` entschieden; Kopf liefert die vollständige Definition des Bausteins (Descriptor); festes Icon für alle zusammengesetzten Bausteine; kompakte Schreibweise der Felder; Ende und Ergebnis; Zugriff mit `with`; Outputs als Map ohne Präfix `output.`; erlaubte Teile des Inhalts; Skizze eines Transforms; Ändern, Entfernen und Umbenennen bei Transforms; erlaubte Typen; Umgebungsvariablen und Secrets eingeschränkt; Connections als Parameter.
- **2026-12-03:** Ausführung ohne eigenen Lauf, Standardwerte von Runnel, alles über `with:` (auch für Bausteine im
  Projekt: keine Variablen, Umgebungsvariablen und Secrets), Ausdrücke im Baustein, Selbstaufruf; `request` über `with:`, `http.response` in keinem Baustein; Dateien und Pfade (feste Pfade bleiben im Projekt- bzw. Plugin-Ordner),
  Adressen (feste Hosts bei der Freigabe angezeigt); Festlegungen zu Dateien, Quellen, Namen und Anzeige im Lauf
  bestätigt – damit Punkte 1–5 geklärt; Kategorie und Inhalt bei Transforms, Punkt 6 (Eingänge und Ausgänge, Fehler
  eines Datensatzes, Leistung); Punkte 7–10 (Hineinschauen, Änderungen, Editor, Vorlagen, Stabilität: erstes Feature
  für 1.1; MCP nicht Teil des Themas) – damit alle offenen Fragen entschieden. Artenreinheit mit Brücken festgehalten;
  Action mit Pipeline als Inhalt, Zusammensetzen mit Beispiel und `internal: true` für 1.1, keine eingebetteten
  Pipelines; Transform mit Workflow als Inhalt später nach S25.
- **2026-12-03:** `plugin-notify` (P16) als Pilot für Plugins mit zusammengesetzten Bausteinen vorgemerkt.
- **2026-12-03:** Vorschlag für eigene Icons (Name eines eingebauten Icons, später Pfaddaten) aufgenommen, noch nicht
  entschieden.
- **2026-12-08:** An [ADR 0032](adr/0032-einheitliche-dateien-und-namen.md) angepasst: `.action.yaml` und
  `.transform.yaml` an beliebiger Stelle (`actions/` und `transforms/` nur Vorschläge), `<name>.plugin.yaml`, Verweise
  von `core.run-workflow`/`core.run-pipeline` über Namen statt Pfade.
- **2026-12-12:** Teilung: in 1.1 nur Actions (#610–#616), Transforms später (#617).
- **2026-12-14:** Beschluss mit [ADR 0034](adr/0034-zusammengesetzte-bausteine.md); `requires` war schon umgesetzt.
- **2026-12-14:** Action mit Pipeline als Inhalt (#612) nach 1.2, zusammen mit Mapping und Transforms; `internal: true`
  bleibt als #659 in 1.1.
- **2026-12-15:** Pilot für Plugins mit zusammengesetzten Bausteinen ist P19 `plugin-backup` statt P16
  `plugin-notify`: Benachrichtigungen hängen zu wenig zusammen und kommen als einzelne Bausteine in `examples/` bzw.
  als Vorlage.
- **2026-12-21:** #612 (Pipeline als Inhalt) und #617 (Transforms) zurückgestellt ohne Milestone, bis ein Fall sie
  braucht ([ADR 0034, Nachtrag](adr/0034-zusammengesetzte-bausteine.md#nachtrag-2026-12-21-pipeline-als-inhalt-und-transforms-zurückgestellt)).
