# ADR 0034: Zusammengesetzte Bausteine

- **Status:** Angenommen
- **Datum:** 2026-12-14
- **Bezug:** [ADR 0006 – Ausdruckssprache](0006-ausdruckssprache.md), [ADR 0013 – Typnamen und Namensräume](0013-typnamen-namensraeume.md),
  [ADR 0014 – Descriptor und Schema](0014-action-descriptor-schema.md), [ADR 0017 – Sub-Workflows](0017-sub-workflows.md),
  [ADR 0019 – Plugin-Protokoll](0019-plugin-protokoll.md), [ADR 0020 – Relative Pfade](0020-relative-pfade.md),
  [ADR 0021 – Unter-Pipelines](0021-unter-pipelines.md), [ADR 0022 – Connections und Secrets](0022-connections-secrets.md),
  [ADR 0025 – Einheitliche Parameter](0025-einheitliche-parameter.md), [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0032 – Einheitliche Dateien und Namen](0032-einheitliche-dateien-und-namen.md);
  Konzept mit Vorgeschichte und Beispielen: [Zusammengesetzte Bausteine](../ZUSAMMENGESETZTE-BAUSTEINE.md); Issues #524, #610

## Kontext

Wiederkehrende Abläufe lassen sich heute nur als eigene Datei mit `core.run-workflow` bzw. `core.run-pipeline` und
`params` wiederverwenden. Der Aufruf sieht im Editor nicht wie ein Baustein aus: Er hat kein Schema der Parameter, keine
Hilfe, keine Formate (Pfad, Connection, Secret), und jeder Aufruf ist ein eigener Lauf. Plugins können eigene Bausteine
nur mit einem Programm liefern, das HTTP, Anmeldung und Paginierung selbst mitbringt, obwohl Runnel all das schon hat.

Das Konzept [ZUSAMMENGESETZTE-BAUSTEINE.md](../ZUSAMMENGESETZTE-BAUSTEINE.md) hat dafür drei Wege verglichen:
zusammengesetzte Bausteine aus YAML (A), einen Rückruf des Plugins an den Host (B) und den Kern als Go-Bibliothek (C).
Der Maintainer hat A gewählt und zwischen 2026-12-02 und 2026-12-12 alle offenen Fragen entschieden. ADR 0032 hat die
Dateien (`<name>.action.yaml`, `<name>.transform.yaml`) und ADR 0013 den Namensraum `project` schon vorbereitet.

Diese ADR hält die Entscheidungen für **Actions und Transforms** fest, damit sie später nicht wieder geöffnet werden
muss. Umgesetzt werden in 1.1 nur Actions (#611, #659, #614, #615, #616); die Action mit Pipeline als Inhalt (#612) und die
Transforms (#617) sind zurückgestellt, bis ein Fall sie braucht (Nachtrag vom 2026-12-21).

## Entscheidung

### 1. Datei, Art und Name

- **Dateien** `<name>.action.yaml` mit `kind: Action` und `<name>.transform.yaml` mit `kind: Transform`, an beliebiger
  Stelle (ADR 0032; `actions/` und `transforms/` sind nur Vorschläge). Ein eigenes `kind` statt eines Workflows mit
  Kopf: Die Datei lässt sich nicht versehentlich starten oder von einem Trigger aufrufen.
- **Begriffe:** Oberfläche *composite action*, *composite transform*, Oberbegriff *composite building blocks*; Doku
  „zusammengesetzte Action“, „zusammengesetzter Transform“, „zusammengesetzte Bausteine“.
- **Typ** `<namensraum>.<name>`, der Name aus dem Dateinamen (Kleinbuchstaben, Ziffern, `-`), der Ordner geht nicht
  ein. Namensraum im Projekt `project` (reserviert, ADR 0013), in einem Plugin der des Plugins. Actions und Transforms
  haben getrennte Namensräume: `project.clean` darf es als Action und als Transform geben.
- **Fehler:** zwei Dateien derselben Art mit demselben Namen (ADR 0032); in einem Plugin derselbe Name aus Programm und
  YAML.

### 2. Kopf als Descriptor

Der Kopf liefert die vollständige Definition, wie der Descriptor eines eingebauten Bausteins (ADR 0014) oder
`describe` eines Plugins. Katalog, Editor, Hilfe, Schema-Prüfung und Website behandeln den Baustein wie jeden anderen.

| Feld | Inhalt |
|---|---|
| `label`, `description` | Texte, englisch (ADR 0015) |
| `category` | eine der festen Kategorien: Actions `general`, `execution`, `files`, `network`, `database`; Transforms `input`, `transform`, `flow`, `execution`, `combine`, `output`. Ohne oder unbekannt: eigene Gruppe (Projekt bzw. Plugin) mit der allgemeinen Farbe |
| `with` | Map der Felder, kompakt geschrieben: je Feld `type`, `description`, `required`, `default`, `enum`, `format` (`path`, `connection` mit `connectionTypes`, `secret`, `target`, `field`, mehrzeiliger Text), `example`. Runnel erzeugt daraus das JSON Schema; Regeln nach ADR 0025. Listen und verschachtelte Felder erst, wenn ein Fall sie braucht |
| `outputs` | Map nach Namen, ohne Präfix `output.`. Action: je Output `type`, `description` und `value` (Ausdruck); der Aufrufer liest `{{ results.<id>.output.<name> }}`. Transform: die Felder, die er setzt, ohne `value`; ein Name vom Aufrufer in spitzen Klammern (`<vatField>`) |
| `records` | nur Transform: Text, was mit den Datensätzen geschieht |
| `errors`, `limits`, `example` | wie bei eingebauten Bausteinen |
| `internal` | `true`: nicht in Palette und Reference, nur von Bausteinen desselben Namensraums nutzbar |

Es gibt **kein `icon`**: Alle zusammengesetzten Bausteine zeigen ein festes, gemeinsames Symbol. Eigene Icons sind
eine übergreifende Frage für Plugins und Bausteine und kommen, wenn überhaupt, additiv mit einem eigenen Schritt.

### 3. Inhalt

- **Artenrein:** Eine Action enthält Actions (Inhalt wie ein Workflow), ein Transform Transforms (Inhalt wie eine
  Pipeline). Ein Typ der anderen Art ist ein unbekannter Typ.
- **Action mit Pipeline als Inhalt:** Eine Action darf statt `actions:` eine Pipeline enthalten (`transforms:`,
  `links:`); beides zugleich ist ein Fehler. Sie läuft einmal je Ausführung der Action wie `core.run-pipeline`:
  Datensätze kommen bei Bedarf über ein Feld unter `with:` zu `core.from-result` und gehen über `core.to-result` als
  `output.records` heraus, mit denselben Grenzen. Kein neues `kind`. Wie `outputs` dort die Zähler der Transforms
  lesen, legt die Umsetzung fest (#612).
- **Transform mit Workflow als Inhalt** (je Datensatz) ist möglich und lässt sich ohne Bruch ergänzen, ist aber nicht
  Teil dieser Entscheidung; Voraussetzung ist der Workflow Executor (S25c–e).
- **Nicht vorgesehen:** eine Pipeline eingebettet in einen Schritt (`core.run-pipeline` mit `pipeline:` statt Name).
  Zusammensetzen mit internen Bausteinen deckt dieselben Fälle ab, ohne Canvas im Canvas.
- **Erlaubte Teile:** `actions` bzw. `transforms`, `links`, `layout`, `notes` (Notizen, E41). Nicht erlaubt sind `name` (Name aus der Datei),
  `parameters` (statt dessen `with`), `outputs` als Liste (statt dessen die Map im Kopf) und **jedes** `settings`
  (`timeout`, `onError`, `maxConcurrentRuns`, `bufferSize`, `batchSize`, `strict`, `maxErrors`): Was den Lauf steuert,
  übernimmt die äußere Action bzw. Pipeline. `validate` nennt den Ersatz (`settings.timeout is not allowed in a
  composite action; set timeout on the action that uses it`). In den Schritten sind alle ihre Optionen erlaubt.
- **Transforms und ihre Anschlüsse:** genau ein `core.from-result`, außer bei `category: input` (dann keines); ohne
  `core.to-result` nur bei `category: output`. Ein Widerspruch ist ein Fehler mit Hinweis (`transform has no
  core.from-result; set category: input`). Die Vorschau überspringt jeden Baustein, der innen, auch verschachtelt,
  einen Transform der Kategorie `output` enthält. Zunächst ein Eingang und höchstens ein Ausgang; weitere Eingänge,
  Info-Links und Ziele erst, wenn ein Fall sie braucht.

### 4. Ausführung

- **Kein eigener Lauf:** Der Baustein läuft in der äußeren Action wie eine eingebaute: keine eigene Lauf-ID, kein
  eigener Eintrag in der Historie. Abbrechen, `timeout`, `retry`, `forEach` und `onError` der äußeren Action gelten für
  den ganzen Inhalt; jede Ausführung (auch parallel mit `forEach`) hat ihren eigenen inneren Zustand.
- **Standardwerte von Runnel**, nicht die Einstellungen des Projekts (z. B. `join: all` statt `defaultJoin`): Ein
  Baustein verhält sich im Projekt und im Plugin gleich.
- **Alles kommt über `with:`.** Ein Baustein sieht nur, was der Aufrufer übergibt.

  | Wurzel im Inhalt | Bedeutung |
  |---|---|
  | `with` | die Felder des Aufrufs (neuer Wurzelname nach ADR 0006, nur hier; in Workflows und Pipelines ein Fehler mit Hinweis) |
  | `result`, `results`, `action`, `row` | nur die inneren Schritte; das `row` der äußeren Action kommt über `with:` |
  | `record`, `transform` | im Transform bzw. in der Pipeline als Inhalt wie in jeder Pipeline |
  | `run` | der äußere Lauf |
  | `params`, `vars`, `${NAME}`, `env`, `${env:…}`, `${secret:…}`, `request` | nicht erlaubt – Fehler beim Laden mit Hinweis auf `with:` |

- **Ende und Ergebnis** wie bei einem Workflow: Folgt auf eine Action kein Link, entscheidet ihr Ergebnis; ein nicht
  behandelter Fehler lässt die äußere Action fehlschlagen. `core.success` und `core.abort` beenden nur den Baustein; die
  Meldung von `core.abort` wird zur Fehlermeldung der äußeren Action. Kann ein Output nicht berechnet werden, weil sein
  Schritt nicht gelaufen ist, schlägt die äußere Action mit Name des Outputs und des Schritts fehl. Der Baustein schreibt
  nur `output`; die übrigen Felder des Ergebnisses setzt die Engine.
- **Fehler eines Datensatzes** (Transform): Kann ein innerer Schritt ohne eigenen Fehler-Link einen Datensatz nicht
  verarbeiten, geht er an den Fehler-Link des äußeren Transforms, sonst stoppt die Pipeline. Er zählt für `maxErrors`
  der äußeren Pipeline.
- **Selbstaufruf** ist ein Fehler beim Laden. `type` enthält keine Ausdrücke, Runnel findet also jeden Kreis über
  mehrere Bausteine und nennt ihn (`project.a calls itself: project.a → project.b → project.a`). Beim Lauf gilt
  zusätzlich eine Tiefe von höchstens 10 für Bausteine aus Projekt und Plugins zusammen.
- **Meldungen:** Log und Fehler beim Lauf mit Präfix `<äußere Action>/<innerer Schritt>: …`; innere Start- und
  Endmeldungen als Debug. Fehler beim Laden mit Position in der Datei des Bausteins (`datei:zeile:spalte: …`, bei
  Plugins mit dem Pfad im Plugin-Ordner) und einer Meldung an der Zeile des Aufrufers. Historie und Daten je Schritt
  zeigen die äußere Action; der Recorder speichert die inneren Schritte unter `<äußere Action>/<innerer Schritt>` mit
  denselben Grenzen, gezeigt werden sie in einem späteren Schritt des Editors.

### 5. Connections, Secrets, Variablen und Pfade

- **Connections** über ein Feld mit `format: connection` und `connectionTypes` (im Schema `runnel-connection` mit
  `x-runnel-connection`, ADR 0022). `validate` prüft beim Aufrufer Existenz und Typ der Connection, im Baustein, dass
  `connectionTypes` zum inneren Schritt passt.
- **Secrets** nur über Connections oder über ein Feld mit `format: secret`, das der Aufrufer mit `${secret:NAME}`
  füllt. Im Inhalt darf ein solches Feld nur in Felder mit `format: secret` gehen; der Wert bleibt maskiert.
- **Variablen und Umgebungsvariablen** des Projekts sieht kein Baustein, anders als ein Sub-Workflow (ADR 0017).
- **Pfade:** Daten relativ zum Projektordner (ADR 0020), auch aus `with:`. Ein fester Pfad im Baustein muss relativ
  sein und im Projektordner bleiben; ein absoluter Pfad oder ein `..` hinaus ist ein Fehler beim Laden (`fixed path
  "C:\temp" leaves the project folder; pass it as a field under with:`). Pfade aus `with:` sind nicht beschränkt.
  Code-Dateien (`file:` bei `core.script` und `shell.powershell`, `require`) eines Plugin-Bausteins liegen im
  Plugin-Ordner und bleiben darin; Runnel erkennt solche Felder an einem eigenen Format im Schema.

### 6. Zwei Quellen

- **Projekt:** sichtbar und bearbeitbar, ohne Freigabe (Teil des Projekts). Ein Baustein im Projekt darf alle Typen
  nutzen, die ein Workflow bzw. eine Pipeline des Projekts nutzen kann, außer `http.response`.
- **Plugins:** dieselben Dateien im Ordner des Plugins (der Ordner ist abgeschlossen, ADR 0032 Abschnitt 5); im Editor
  lesbar, nicht bearbeitbar. `executable` in `<name>.plugin.yaml` wird optional: ein Plugin nur mit YAML, nur mit
  Programm oder beides. Runnel kennt die YAML-Bausteine, ohne den Prozess zu starten. Auch ein Plugin nur aus YAML
  braucht die Freigabe; `requires` gilt wie für jedes Plugin.
- **Erlaubte Typen:**

  | Typen im Inhalt | im Projekt | aus einem Plugin |
  |---|---|---|
  | eingebaute Typen | ja | ja |
  | eigener Namensraum (auch Typen des Plugin-Programms) | ja | ja |
  | freigegebene Plugins des Projekts | ja | nein |
  | `project.*` | ja | nein – ein Plugin hängt nicht vom Projekt ab |
  | `core.run-workflow`, `core.run-pipeline` | ja | nein – ihre Namen meinen Dateien des Projekts |
  | `http.response` | nein | nein – die Antwort an den Aufrufer gibt der Workflow selbst |
  | `shell.*`, `core.script` | ja | ja, bei der Freigabe hervorgehoben |

  Ein nicht erlaubter Typ ist ein Fehler beim Laden (`type core.run-workflow is not allowed in a composite action of a
  plugin; use a composite action of the plugin instead`). Lockerungen lassen sich ohne Bruch ergänzen.
- **Gemeinsame Bausteine für mehrere Projekte** kommen über Plugins (Version, Namensraum, Freigabe). Ein zentraler
  Ordner oder Aufrufe in andere Projekte sind nicht vorgesehen; ebenso kein Befehl zum Verpacken.

### 7. Änderungen und Umzug

- Der Kopf ist ein Descriptor, die Prüfung der Felder unter `with:` beim Aufrufer greift also von selbst. Ändert sich
  ein Baustein, prüft der Editor die Aufrufer neu.
- Umbenennen der Datei im Editor bietet an, `type:` in allen Aufrufern anzupassen (wie E12).
- Beim Umzug ins Plugin ändert sich der Name einmal; die Meldung hilft (`unknown type project.add-vat; plugin "tax"
  provides tax.add-vat`).

## Sicherheit

Neue Angriffsfläche ist der Inhalt von Plugins ohne Programm: YAML, das in fremden Projekten Kern-Bausteine mit den
Rechten des Kontos ausführt. Bausteine im Projekt bringen keine neue Fläche – sie können nichts, was ein Workflow des
Projekts nicht auch kann (Restrisiko R1 im Bedrohungsmodell).

- **Freigabe wie bei Plugins mit Programm** (ADR 0019): SHA-256 über den ganzen Plugin-Ordner, also auch über die
  YAML-Dateien und Skripte; jede Änderung hebt die Freigabe auf. Ohne Freigabe werden die Bausteine weder geladen noch
  geprüft.
- **Anzeige vor der Freigabe:** `type` enthält keine Ausdrücke; Runnel liest die genutzten Typen vollständig aus den
  Dateien. `runnel plugins` und die Freigabe zeigen sie, hervorgehoben `shell.*`, `core.script` und Datei-Actions.
  Ebenso die **festen Hosts** (z. B. `graph.microsoft.com`); Hosts aus `with:` oder einer Connection erscheinen als
  „Host vom Aufrufer“. Beim Lauf erzwingt Runnel keine Hosts – das bräuchte einen Proxy oder eine Sandbox, eine neue
  Sicherheitsgrenze mit eigener ADR; auch Plugins mit Programm erreichen beliebige Hosts. Eine Liste erlaubter Hosts in
  `<name>.plugin.yaml` lässt sich ohne Bruch ergänzen.
- **Keine Geheimnisse ohne den Aufrufer:** Kein Baustein liest Secrets, Variablen oder Umgebungsvariablen per Name. Ein
  Plugin-Baustein bekommt Zugangsdaten nur über Connections oder Felder mit `format: secret`, die der Aufrufer
  ausdrücklich füllt; die Werte bleiben in Log, Fehlern und Daten je Schritt maskiert.
- **Dateien:** feste Pfade bleiben im Projektordner, Code im Plugin-Ordner; Pfade außerhalb kommen nur vom Aufrufer.
- **Keine Wirkung auf den äußeren Lauf:** kein `settings`, kein `http.response`, kein Fehler-Workflow; `core.abort`
  beendet nur den Baustein.
- **Grenzen:** Tiefe 10, Kreise beim Laden abgelehnt; Abbruch, Zeitlimits und Grenzen der äußeren Action gelten für
  den Inhalt. Eine Pipeline als Inhalt hat die Grenzen von `core.run-pipeline` (`maxRows`).
- **Tests für Ablehnungen** gehören zu den Umsetzungsschritten: verbotene Typen und Wurzeln, feste Pfade außerhalb,
  Kreise und Tiefe, Secrets außerhalb von `format: secret`, Plugin-Bausteine ohne Freigabe.

Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md), Abschnitt 4.5.

## Konsequenzen

- Zwei neue Dateiarten und der Wurzelname `with` in Ausdrücken; additiv in einer Minor-Version (ADR 0029). Mit dem
  Release von 1.1 werden das Format der Action und `with` eine Zusage, das Format des Transforms erst mit seiner
  Umsetzung. Bis zum Release ist nichts Halbes freigeschaltet: Dateien `.action.yaml` erkennt Runnel erst ab dem
  Schritt, der sie vollständig ausführt.
- Die Engine braucht keine neue Art von Lauf; der Baustein läuft als Action bzw. als Teil der Pipeline. Für Transforms
  ist das Mapping (S56, ADR 0021) die Grundlage.
- Plugins ohne Programm (`executable` optional) ändern `<name>.plugin.yaml` additiv; ältere Runnel-Versionen lehnen
  ein solches Plugin über `requires` mit klarer Meldung ab.
- Der Editor braucht ein Mockup (Anzeige und Kopf, Ausprobieren, Daten der inneren Schritte; später „Save as building
  block“), bevor er umgesetzt wird.
- Vorlagen (ADR 0030) dürfen `.action.yaml`- und `.transform.yaml`-Dateien mitbringen; es gelten deren Regeln.
- Nicht Teil dieser Entscheidung: MCP (S53), eigene Icons, Rückruf an den Host (Weg B), Transform mit Workflow als
  Inhalt. Alles lässt sich ohne Bruch ergänzen.

## Abstimmung

Entscheidungen des Maintainers vom 2026-12-02, 2026-12-03 und 2026-12-12 (Teilung: in 1.1 nur Actions), gesammelt im
Konzept; die ADR fasst sie zusammen und wird mit dem PR zu #610 abgestimmt.

## Nachtrag 2026-12-14 (S127a): Secrets und Prüfung

- **Secrets im Inhalt:** Ein Feld `format: secret` des Bausteins darf nur in ein Feld für Secrets einer inneren Action,
  und zwar genau als `{{ with.<feld> }}`. Die Engine setzt den Wert dort unmittelbar ein; er wird nie Teil der Werte
  von Ausdrücken. In jedem anderen Feld, in `forEach`, in Bedingungen von Links und in `outputs` ist ein solches Feld
  ein Fehler, ebenso `{{ with }}` als Ganzes, wenn der Baustein Secrets hat.
- **Connections im Inhalt:** Ein Feld `format: connection` darf nur in ein Feld für Connections; seine
  `connectionTypes` müssen angegeben und eine Teilmenge der Typen sein, die die innere Action annimmt.
- **Feste Pfade** im Inhalt: siehe Nachtrag S127c.
- **Unbekannte Kategorie** ist eine Warnung; der Baustein steht dann in der Gruppe seines Projekts oder Plugins.

## Nachtrag 2026-12-14 (S127c): Feste Pfade

- **Erkennen:** Felder mit lokalen Dateien oder Ordnern tragen im Schema `x-runnel-path: true` (Option `path`, ADR
  0014), auch die Code-Dateien (`file` von `core.script` und `shell.powershell`). Nicht dazu gehören Pfade auf einem
  Server (`transfer.*`) und Programme (`program` von `shell.run`, Format `runnel-program`): Ein Programm liegt oft
  außerhalb des Projekts und nimmt keine Ausdrücke an. Plugin-Actions können die Option ebenfalls setzen.
- **Regel:** Ein Pfad im Inhalt darf nicht absolut sein (auch `C:\…`, `C:…`, `\\server\…` und `\…`, auf jedem
  System geprüft) und nicht mit `..` über den Projektordner hinaus führen. Ein Teil mit `{{ … }}` zählt als ein
  Ordner. Beginnt der Pfad mit einem Ausdruck auf `with`, `result`, `results`, `action` oder `row`, darf dieser Teil
  absolut sein (Pfad des Aufrufers oder eines inneren Schritts); ein folgendes `..` darf ihn nicht verlassen. Ein
  Ausdruck am Anfang ohne solche Werte (z. B. `{{ 'C:/temp' }}`) ist ein Fehler.
- **Leitplanke, keine Grenze:** Die Prüfung wertet nichts aus und fängt Versehen ab; einen berechneten Pfad kann sie
  nicht ausschließen. Die Grenze für Bausteine aus Plugins bleibt die Freigabe (Abschnitt Sicherheit).

## Nachtrag 2026-12-14 (S127b1): Ausführung

- **Ablauf:** Je Ausführung der äußeren Action (auch je Eintrag von `forEach` und je Versuch von `retry`) bereitet
  Runnel den Inhalt mit der Workflow-Engine vor und führt ihn aus – ohne eigene Lauf-ID, ohne Historie, mit den
  Standardwerten von Runnel (kein `defaultJoin` des Projekts). Abbruch und `timeout` der äußeren Action wirken über den
  Kontext. Prozesse von Plugins gehören zum äußeren Lauf und bleiben offen. Der Mehraufwand je Aufruf liegt bei etwa
  0,1 ms (`BenchmarkCompositeCall`).
- **Werte unter `with`:** Standardwerte aus dem Kopf, dann Typen nach dem Kopf (`integer` als ganze Zahl, `number`,
  `boolean`, `datetime`, Listen und Objekte); ein Wert, der nicht passt oder nicht in `enum` steht, lässt die äußere
  Action mit Name des Feldes scheitern. Fehlende Pflichtfelder und unbekannte Felder meldet schon die Prüfung vor dem
  Lauf. `run` ist der äußere Lauf; `run.lastError` beginnt leer und zeigt Fehler innerer Schritte.
- **Ende:** Die `outputs` werden nach einem erfolgreichen Ende (auch über `core.success`) berechnet; ein Wert, der
  genau ein Ausdruck ist, behält seinen Typ und wird nach dem Typ im Kopf umgewandelt. `core.abort` lässt die äußere
  Action mit seiner Meldung scheitern, ein nicht behandelter Fehler eines inneren Schritts mit
  `action "<innerer Schritt>" failed: …`.
- **Meldungen:** Ein Log-Eintrag eines inneren Schritts erscheint als Log der äußeren Action mit Präfix
  `<innerer Schritt>: …`; die äußere Action steht wie bei jeder Meldung davor (das ergibt `<äußere Action>` und
  `<innerer Schritt>` aus Abschnitt 4). Start und Ende innerer Schritte kommen als Debug. Die Maskierung des äußeren
  Laufs gilt, weil alles über dessen Log geht.
- **Tiefe:** Die Kette der Bausteine liegt im Kontext; bei mehr als 10 scheitert die äußere Action mit der Kette
  (`composite actions are nested more than 10 deep: project.a → …`).
- **Noch nicht freigeschaltet:** Runnel erkennt `.action.yaml` erst mit S127b2; bis dahin ist die Ausführung nur über
  Tests erreichbar. Daten je Schritt (Recorder) der inneren Schritte folgen mit dem Editor.

## Nachtrag 2026-12-14 (S127b2): Freischaltung im Projekt

- **Erkennen:** `ScanProject` liest `<name>.action.yaml` in jedem Ordner des Projekts wie die anderen Bausteine;
  derselbe Name zweimal ist ein Fehler an beiden Dateien. Eine Datei mit dieser Endung, aber anderer `kind`, bekommt
  dieselbe Meldung wie bei den anderen Arten (umbenennen).
- **Registry je Projekt:** Auf die eingebauten Actions und die freigegebenen Plugins kommen die Typen
  `project.<name>` (`composite.Load`, aufgerufen über `check.ProjectActions`) – für `runnel run`, `runnel validate`,
  den Server (Katalog, Prüfung, Läufe) und `runnel catalog` im Projektordner (dort ohne Plugins zu starten). Ein
  Baustein mit Fehlern (Kopf, Inhalt, Prüfung aus S127a, Kreis) bleibt als Typ bekannt, damit ein Aufrufer statt
  „unknown action type“ die Ursache sieht: `the composite action project.<name> cannot be used because of errors in
  <datei>`. Die Fehler selbst meldet `runnel validate` an der Zeile in der Datei des Bausteins. Bausteine, die andere
  aufrufen, werden nach diesen geprüft; ein Kreis macht alle Bausteine darin unbrauchbar.
- **Feste Pfade (Entscheidung des Maintainers vom 2026-12-14):** Im Projekt ist ein Pfad außerhalb des Projektordners
  (Nachtrag S127c) eine **Warnung** mit dem Hinweis, den Pfad als Feld unter `with:` zu übergeben; erst Bausteine aus
  Plugins machen daraus einen Fehler. Der Baustein läuft im Projekt also weiter, bricht aber beim Umzug in ein Plugin.
- **Änderungen:** Der Server baut die Registry je Vorbereitung eines Laufs neu; eine geänderte `.action.yaml` wirkt
  also beim nächsten Lauf. Der Zwischenspeicher geprüfter Dateien hängt nur am Inhalt der Datei selbst und muss nicht
  geleert werden. Der Scheduler der Trigger nimmt die Bausteine in seinen Stand auf und lädt die Trigger bei einer
  Änderung neu.
- **Editor:** Bausteine stehen ohne Neuladen in Palette und Reference (Gruppe „Project“, solange der Kopf keine
  `category` nennt) und haben das Formular aus ihrem Kopf; der Baum kennt die Art `action`. Prüfen im Editor
  (`POST …/validate`) lehnt eine `.action.yaml` ab (400); das übernimmt `runnel validate`. Eigenes Symbol, Anzeige des
  Inhalts, Ausprobieren und Daten innerer Schritte folgen nach einem Mockup.
- **Historie und Schrittdaten** zeigen nur die äußere Action.

## Nachtrag 2026-12-14: Pipeline als Inhalt mit 1.2

Überholt durch den Nachtrag vom 2026-12-21 (zurückgestellt ohne Version).

Die Action mit Pipeline als Inhalt (Abschnitt 3, #612) kommt nicht mit 1.1, sondern mit 1.2 zusammen mit dem Mapping
(#480, #481) und den zusammengesetzten Transforms (#617): Alle drei brauchen denselben Umbau der Pipeline-Engine, damit
Transforms Werte unter `with` auswerten. Die Entscheidungen in Abschnitt 3 bleiben. Bis dahin rufen Bausteine im
Projekt Pipelines mit `core.run-pipeline` auf; Bausteine aus Plugins (#615) können in 1.1 keine Pipelines nutzen.
`internal: true` (Abschnitt 2) bleibt in 1.1 (#659). Entscheidung des Maintainers.

## Nachtrag 2026-12-14 (S136): Interne Bausteine

- **Prüfung:** Ein Workflow, der einen Baustein mit `internal: true` nutzt, bekommt einen Fehler an der Zeile des Typs
  (`action "g": project.load-orders is internal; only composite actions of the project can use it`) – bei
  `runnel validate`, im Editor und vor jedem Lauf. Bausteine des Projekts dürfen die internen Bausteine des Projekts
  nutzen; Bausteine aus Plugins (#615) nur die internen ihres Plugins.
- **Katalog:** `GET /catalog` und `runnel catalog --json` liefern interne Bausteine mit `"internal": true`, damit der
  Editor ihre Felder auch innerhalb anderer Bausteine kennt. Palette, „Insert step…“, die Suche der Hilfe und die
  Vervollständigung im YAML-Editor lassen sie weg, ebenso die Liste von `runnel catalog`; `runnel catalog
  project.<name>` zeigt einen internen Baustein mit Hinweis.

## Nachtrag 2026-12-14 (E44b4a): Daten der inneren Schritte

- **Je Aufruf statt Präfix:** Der Recorder eines Laufs aus dem Editor hält die inneren Schritte nicht unter
  `<äußere Action>/<innerer Schritt>`, sondern je Aufruf: je Ausführung der äußeren Action und je Eintrag von
  `forEach` ein eigener Recorder für den Inhalt, bei `retry` der des letzten Versuchs. So bleiben mehrere Aufrufe und
  Einträge getrennt, und ein Baustein in einem Baustein bekommt seinen Recorder ebenso. Alle teilen die Sperre, die
  Maskierung und die Grenze von 20 MB des Laufs.
- **Weitergabe:** Die Engine gibt der Action über den Kontext eine Funktion, die den Recorder für den Inhalt anlegt
  (`workflow.CallSteps`); nur eine zusammengesetzte Action nutzt sie. Aufgerufene Workflows (`core.run-workflow`)
  bekommen sie nicht.
- **API:** `GET /runs/{id}/steps` und `/steps/{action}` wählen den Aufruf mit
  `call=<action>[:<run>[:<entry>]]`, Ebenen mit `/` (`docs/dev/API.md`).

## Nachtrag 2026-12-14 (S129a): Bausteine aus Plugins

- **Laden:** `ScanPlugin` sucht `<name>.action.yaml` in allen Unterordnern eines Plugin-Ordners (andere Dateien sind
  dort keine Bausteine); derselbe Name zweimal ist ein Fehler an beiden („unique per kind in the plugin“). Runnel liest
  die Dateien erst nach der Freigabe; ohne Programm startet es keinen Prozess, mit Programm erst `describe` und dann die
  Dateien. Nennt `describe` denselben Typ wie eine Datei, gilt der des Programms, und die Datei bekommt einen Fehler.
- **Prüfung:** Die Regeln aus Abschnitt 6 gelten beim Laden; ein nicht erlaubter Typ ist ein Fehler an der Zeile von
  `type`. Ein Baustein mit Fehlern bleibt als Typ bekannt wie im Projekt. `runnel validate` meldet die Fehler an der
  Datei im Plugin-Ordner; Plugins mit Programm prüfen die Bausteine gegen dessen Typen.
- **Code-Dateien:** `file` von `core.script` und `shell.powershell` (Format `runnel-script` mit `x-runnel-path`) muss in
  einem Plugin-Baustein fest sein (ohne `{{ … }}`) und im Plugin-Ordner bleiben. Beim Lauf löst Runnel Code-Dateien und
  `require` relativ zum Plugin-Ordner auf (`paths.CodeBase` im Kontext des Inhalts); Daten bleiben relativ zum
  Projektordner.
- **Anzeige:** `runnel plugins` nennt die Bausteine unter „Types of …“, `runnel catalog` liest die Bausteine
  freigegebener Plugins, ohne ein Programm zu starten. `GET /api/v1/plugins` führt sie unter `types.actions` und lässt
  `program` und `executable` bei Plugins ohne Programm weg. Genutzte Typen und feste Hosts folgen mit S129b (#683),
  der Editor mit S129c und S129d (#684, #685).

## Nachtrag 2026-12-14 (S129b): Genutzte Typen und Hosts

- **Quelle:** Runnel liest die Bausteine eines Plugins dafür aus den Dateien, auch ohne Freigabe, und startet nichts.
  `type` enthält keine Ausdrücke, die Liste der Typen ist also vollständig. Hervorgehoben sind `shell.*`,
  `core.script`, `file.*` und `archive.*`.
- **Hosts:** Adressen der eingebauten Actions stehen in 1.1 nur in `url` von `http.request`. Ein Host ist fest, wenn
  zwischen `http(s)://` und dem ersten `/`, `?` oder `#` kein `{{` steht; Runnel zeigt ihn kleingeschrieben ohne Port.
  Sonst, bei einer Adresse relativ zu einer Connection oder bei einem Feld mit `format: connection` unter `with:` eines
  Schritts gilt „Host vom Aufrufer“ (`callerHosts`). Hosts in Connections, Skripten oder Programmen erfasst die Anzeige
  nicht; sie bleibt ein Hinweis (Abschnitt Sicherheit).
- **Ausgabe:** `runnel plugins` und `runnel plugins trust` (Zeilen `uses` und `hosts`), `runnel plugins --json` (neu,
  Feld `composite`) und `GET /api/v1/plugins` (Feld `composite`, additiv).

## Nachtrag 2026-12-14 (S129c): Bausteine aus Plugins im Editor

- **Katalog:** Der Descriptor eines Bausteins aus einem Plugin hat das Feld `file` (Datei relativ zum Projektordner,
  mit `/`), additiv in `GET /api/v1/catalog`. Daran erkennt der Editor Bausteine anderer Namensräume als `project`.
- **Nur lesen:** Eine `.action.yaml` im Ordner eines Plugins öffnet im Editor ohne Speichern und ohne Änderungen am
  Canvas oder im Panel; eine Änderung würde den Hash und damit die Freigabe ändern. Wer den Baustein ändern will,
  ändert das Plugin außerhalb des Editors und gibt es neu frei.
- **Fehler und Verwendung:** `POST /validate` meldet für eine solche Datei die Fehler wie `runnel validate`; „Used by“
  kommt aus `uses` von `GET /api/v1/plugins`.

## Nachtrag 2026-12-14 (S129d): Typen und Hosts bei der Freigabe im Editor

- Umsetzung nach dem Mockup `design/mockups/s129d-plugin-uses.html` (freigegeben mit PR #689): Übersicht des Plugins
  und Dialog der Freigabe zeigen die Listen aus S129b; hervorgehobene Typen tragen „!“ und eine Legende.
- `GET /api/v1/plugins` bekommt additiv `types.actions[].file` (Datei des Bausteins) und `composite.files` (Zahl der
  gelesenen Bausteine); `runnel plugins --json` gibt `files` ebenso aus.

## Nachtrag 2026-12-21: Pipeline als Inhalt und Transforms zurückgestellt

Die Action mit Pipeline als Inhalt (Abschnitt 3, #612) und die zusammengesetzten Transforms (#617) kommen nicht mit
1.2, sondern erst, wenn ein Fall sie braucht; beide Issues bleiben ohne Milestone offen. Entscheidung des Maintainers.

- **Grund:** Im Projekt decken das Mapping (`core.run-pipeline` als Transform, #480, #481), die Executors (#482 bis
  #485) und zusammengesetzte Actions mit `core.run-pipeline` das meiste ab: Parameter mit Typen, Formular, Hilfe,
  Strom mit Backpressure, Umbenennen an Ein- und Ausgang. Kein geplantes Plugin braucht Pipelines in Bausteinen oder
  Transforms ohne Programm.
- **Kosten**, die damit entfallen: Umbau der Pipeline-Engine (Wurzel `with` in Transforms), neue Inhalte im
  Dateiformat (`transforms:` in `.action.yaml`, `kind: Transform`), die mit dem Release Zusagen werden (ADR 0029),
  und eigene Mockups.
- **Was bleibt:** Die Entscheidungen in Abschnitt 3 und zu Transforms gelten weiter, wenn die Schritte wieder
  aufgenommen werden. Der Umbau der Engine gehört dann zum ersten Schritt, der ihn braucht. Bausteine aus Plugins
  (#615) können bis dahin keine Pipelines nutzen.
- **Wieder aufnehmen:** #612, wenn ein Plugin eine Pipeline als Inhalt braucht; #617, wenn ein Plugin Transforms ohne
  Programm liefern will. Fehlen nur die Fehler-Links eines Mappings, wird das ein eigener kleiner Schritt am Mapping.

## Nachtrag 2026-12-30: Ausdrücke in SQL, Programmen und Skripten

Felder, die unverändert übergeben werden (SQL-Anweisungen, `program` von `shell.run`, PowerShell-Skripte, Skriptdateien;
[ADR 0022](0022-connections-secrets.md), [ADR 0023](0023-programme-powershell.md)), dürfen auch in einer zusammengesetzten
Action kein `{{ … }}` enthalten. Bisher fehlte dort die Meldung, und der Text ging wörtlich an Datenbank oder Shell.
`validate`, Editor und Lauf melden es jetzt wie in einem Workflow als Fehler; Werte kommen über `params` bzw. `args`.
