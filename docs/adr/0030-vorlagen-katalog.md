# ADR 0030: Vorlagen aus einem Katalog

- **Status:** Angenommen (2026-12-12, siehe Nachträge)
- **Datum:** 2026-11-30
- **Bezug:** [ADR 0019 – Plugin-Protokoll](0019-plugin-protokoll.md) (Freigabe fremder Inhalte),
  [ADR 0020 – Relative Pfade](0020-relative-pfade.md), [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md);
  Roadmap E32 (Vorlagen für neue Dateien)

## Kontext

„New workflow“ und „New pipeline“ legen heute eine fast leere Datei an (`web/src/files.ts`): einen `core.start` bzw. einen
`core.generate-rows`. Wer eine übliche Aufgabe lösen will – CSV in eine Datenbank, einen Ordner überwachen, eine API nach
Excel –, sucht sich die Bausteine selbst zusammen oder schaut in die Beispiele unter `examples/`, die im Editor nicht
erreichbar sind.

Vorlagen sollen das abkürzen – nicht nur für eine einzelne Datei, sondern auch für **ganze Lösungen** aus mehreren
Dateien (z. B. Trigger, Workflow, Pipeline und Connection für „Webhook von GitHub empfangen“). Die Rezepte im Kochbuch
der Website (z. B. `kochbuch-webhook-github`) beschreiben solche Lösungen heute als Text mit YAML-Ausschnitten, die man
von Hand übernimmt. Dabei gelten zwei Wünsche des Maintainers (2026-11-30):

- `runnel.exe` soll **nicht** um die Vorlagen wachsen; sie gehören in ein eigenes Repository und werden bei Bedarf geholt.
- **Keine lokalen Vorlagen** (Ordner `templates/` im Projekt oder beim Benutzer): Um eine vorhandene Datei als Ausgangspunkt
  zu nehmen, gibt es schon Kopieren und Einfügen (E16) und Duplizieren im Explorer.

Bisher stellt `runnel serve` keine eigenen Anfragen ins Internet. Ein Katalog aus dem Netz ist damit eine **neue Netzwerk-
und Sicherheitsgrenze** und braucht diese ADR.

## Entscheidung

### 1. Katalog in einem eigenen Repository

Die Vorlagen liegen im Repository `runnelhq/templates`:

```
index.json                 # Liste der Vorlagen mit Prüfsummen
csv-to-database/
  template.yaml            # Name, Beschreibung, Art, minVersion, Dateien, Variablen
  recipe.md                # Rezept: Erklärung für Kochbuch und Editor
  files/
    pipelines/import.pipeline.yaml
webhook-github/
  template.yaml
  recipe.md
  files/
    triggers/github.trigger.yaml
    workflows/github-push.workflow.yaml
  …
```

*(Nachtrag 2026-12-12: Pfade unter `files/` enthalten `{name}`, Format von `index.json` mit `format` – siehe unten.)*

`index.json` nennt je Vorlage `id`, `name`, `description` (englisch, ADR 0015), `kind` (`workflow`, `pipeline` oder
`solution` für mehrere Dateien), `minVersion` (kleinste Runnel-Version, die alle verwendeten Bausteine und Felder kennt)
und je Datei Pfad, Größe und SHA-256.

**Rezepte:** Zu jeder Vorlage gehört `recipe.md`, eine Erklärung in Markdown (englisch): wofür die Vorlage ist, was sie anlegt, was
danach einzustellen ist (Connection, Secret, Variablen) und wie man sie ausprobiert. Das **Kochbuch der Website** wird aus
dem Katalog erzeugt statt von Hand gepflegt: ein Rezept ist eine Vorlage mit Erklärung. So gibt es für jede Lösung nur
eine Quelle; die CI des Katalogs prüft, dass das YAML im Rezept dem der Vorlage entspricht.

### 2. Fester Stand je Release

Jede Version von Runnel liest einen **festen Stand** des Katalogs: einen Tag des Repositorys, z. B. `v1` für alle 1.x. Neue
und verbesserte Vorlagen erscheinen, sobald der Tag weiterwandert – ohne neues Release von Runnel. Vorlagen mit
`minVersion` über der laufenden Version werden nicht angeboten. Eine Vorlage verwendet nur Bausteine und Felder, die
ADR 0029 zusagt; die CI des Katalogs prüft jede Vorlage mit `runnel validate` gegen die kleinste genannte Version.

### 3. Der Server holt, nicht der Browser

`runnel serve` lädt `index.json` und die Dateien über HTTPS (Go `net/http`, System-Proxy und Zertifikate des Systems) und
reicht sie dem Editor über die eigene API (`GET /api/v1/templates`, `GET /api/v1/templates/{id}`). Die Content Security
Policy des Editors bleibt unverändert (`'self'`).

- **Adresse:** Standard ist die feste Adresse des Katalogs (Rohdateien des Tags). Sie lässt sich mit einer Option des
  Servers bzw. der Umgebungsvariablen `RUNNEL_TEMPLATES_URL` ändern, z. B. auf einen Spiegel im Firmennetz; `off`
  schaltet den Katalog ab. Nur `https://` (Ausnahme: `http://127.0.0.1`/`localhost` für Tests).
- **Grenzen:** Zeitlimit je Anfrage (10 s), höchstens 256 KiB für `index.json`, höchstens 1 MiB je Datei, höchstens
  200 Vorlagen; Weiterleitungen nur auf denselben Host.
- **Prüfsummen:** Jede Datei muss die SHA-256 aus `index.json` haben, sonst wird die Vorlage nicht angeboten. Eine
  Signatur von `index.json` ist für später vorgesehen (offener Punkt).

### 4. Zwischenspeicher und ohne Netz

Geholte Dateien liegen im Datenordner des Benutzers (neben der Run-Historie, ADR 0026) und werden höchstens einmal am Tag
neu geprüft (`ETag`). Ohne Netz zeigt der Editor den zwischengespeicherten Stand mit Hinweis; ohne Netz und ohne
Zwischenspeicher nur „Empty“ und einen Satz, warum der Katalog fehlt. Ein Fehler beim Holen erscheint im Server-Log mit
Details, im Editor ohne interne Angaben.

### 5. Eine Vorlage legt eine oder mehrere Dateien an

Eine Vorlage erzeugt eine Datei (Workflow oder Pipeline) **oder eine ganze Lösung** aus mehreren Dateien: Workflows,
Pipelines, Trigger, Connections, Environments, Skripte unter `scripts/` und Markdown-Dokumente. Die Pfade in
`template.yaml` sind relativ zum Projekt (ADR 0020) und dürfen einen Namen enthalten, den der Benutzer beim Anlegen
wählt (`{name}`, z. B. `workflows/{name}.workflow.yaml`), damit eine Vorlage mehrmals angelegt werden kann.

*(Nachtrag 2026-12-12, Lösungen: keine Environments in Vorlagen; Connections immer neu, Umstellen von Hand – siehe unten.)*

- **Nichts wird überschrieben:** Gibt es eine Zieldatei schon, zeigt der Dialog das vor dem Anlegen; der Benutzer wählt
  einen anderen Namen. Angelegt wird nur ganz oder gar nicht.
- **Verweise:** Dateien einer Lösung verweisen untereinander mit denselben Platzhaltern (`{name}`), z. B. der Trigger
  auf den Workflow; nach dem Ersetzen prüft `validate` die Lösung wie jede andere Datei.
- **Trigger** werden immer mit `enabled: false` angelegt; der Benutzer schaltet sie ein, wenn er die Lösung geprüft hat.
- **Connections** enthalten nie Werte von Secrets, nur Verweise (`${secret:NAME}`); das Setzen der Werte zeigt der
  Editor wie bei jeder Connection (S39f).
- **Variablen:** Braucht eine Lösung Variablen (z. B. `INPUT`), nennt `template.yaml` sie mit Beschreibung und
  Standardwert. Fehlt eine Variable in `project.yaml`, legt der Editor sie dort an (zeilengenau über `internal/yamledit`,
  Kommentare bleiben); vorhandene Variablen werden nie geändert.
- **Was danach zu tun ist** (Secret setzen, Connection testen, Trigger einschalten), zeigt der Editor aus `recipe.md` und
  im Problems-Tab. Es gibt keinen Assistenten mit eigenen Eingabefeldern außer dem Namen.

### 6. Inhalt vor dem Anlegen zeigen

Vorlagen werden **nie ausgeführt**, nur als Dateien angelegt. Der Dialog zeigt vor dem Anlegen die Liste aller Dateien
und die Änderungen an `project.yaml`, dazu das Rezept. Weil Vorlagen trotzdem Programme (`shell.run`,
`shell.powershell`) oder JavaScript (`core.script`) enthalten können, zeigt der Dialog vor dem Anlegen den Inhalt
(Bausteine, YAML) und hebt solche Bausteine hervor. Eine eigene Freigabe wie bei Plugins (ADR 0019) ist nicht nötig, da
nichts ausgeführt wird, bevor der Benutzer die Datei geprüft und gestartet hat.

### 7. Was nicht dazugehört

- Keine lokalen Vorlagen und kein Ordner `templates/` (siehe Kontext).
- Keine Vorlagen aus Plugins (möglich, wenn das Plugin-Protokoll es später anbietet; eigene Entscheidung).
- Keine ganzen Projekte; `runnel init` bleibt unverändert (eine Lösung wird in ein bestehendes Projekt gelegt).
- Ein CLI-Befehl (`runnel new … --template`) ist möglich, aber nicht Teil der ersten Umsetzung.

## Sicherheit

- **Neue ausgehende Verbindung:** nur vom Server, nur zur eingestellten Adresse, nur HTTPS, nur auf Anfrage des Editors
  (Öffnen des Dialogs), nie aus Läufen oder Triggern. Mit `off` gibt es keine Verbindung.
- **Integrität:** SHA-256 je Datei aus `index.json`; der Katalog wird über HTTPS geladen. Wer die Adresse ändert, vertraut
  diesem Spiegel.
- **Größe und Zeit:** feste Grenzen (Abschnitt 3), dazu höchstens 50 Dateien und 4 MiB je Vorlage; zu große oder
  langsame Antworten werden abgebrochen.
- **Inhalt:** nur Text-Dateien mit den Endungen `.yaml`/`.yml`, `.md` und `.js` (nur unter `scripts/`); Pfade ohne `..`,
  ohne absolute Pfade und ohne Laufwerke, angelegt wird nur im Projekt (ADR 0020), ganz oder gar nicht. Trigger sind
  ausgeschaltet, Connections enthalten keine Werte von Secrets. Nichts wird ausgeführt.
- **Datenschutz:** Die Anfrage enthält keine Angaben über das Projekt; der `User-Agent` nennt nur `runnel/<version>`.
- **Tests der Ablehnungen:** falsche Prüfsumme, zu große Datei, Zeitüberschreitung, Weiterleitung auf anderen Host, Pfad
  mit `..`, `http://` auf fremden Host.

## Begründung

- Die Vorlagen bleiben aus der Binärdatei heraus und lassen sich ohne Release verbessern; Beiträge laufen über PRs im
  Katalog-Repository.
- Der feste Stand je Release (Tag plus `minVersion`) verhindert Vorlagen mit Feldern, die die installierte Version nicht
  kennt.
- Der Server als einziger Abrufer hält die CSP des Editors streng und nutzt Proxy und Zertifikate des Systems, wie in
  Firmennetzen üblich.

## Konsequenzen

**Positiv**
- Neue Benutzer kommen schneller zu einer laufenden Pipeline; die Beispiele werden im Editor sichtbar.
- Das Kochbuch der Website und die Vorlagen im Editor haben eine Quelle; ein Rezept lässt sich mit einem Klick anlegen.
- Firmen können einen eigenen Spiegel mit eigenen Vorlagen betreiben (`RUNNEL_TEMPLATES_URL`).

**Negativ / zu beachten**
- Ein zweites Repository mit eigener CI (Prüfung gegen `minVersion`, Abgleich mit den Rezepten) muss gepflegt werden;
  die Website erzeugt das Kochbuch daraus.
- Ohne Netz und ohne Zwischenspeicher gibt es keine Vorlagen.
- Die Adresse des Katalogs und das Format von `index.json` werden mit 1.0 Teil der Zusagen (ADR 0029, Nachtrag bei der
  Umsetzung).

## Entschieden (Maintainer 2026-12-01)

- **Repository:** `runnelhq/templates`; Runnel 1.x liest den Tag `v1`. Das Repository legt der Maintainer an.
- **Erste Vorlagen:** die Rezepte des Kochbuchs (z. B. Webhook von GitHub) als Lösungen, dazu CSV → Datenbank, Ordner
  überwachen, API → Excel, Datenbank → CSV mit `{{ transform.id }}`, E-Mail mit Anhang, Fehlerbehandlung mit `onError`.
- **Sprache der Rezepte:** nur Englisch – im Editor wie im Kochbuch der Website (passend zu ADR 0015). Es gibt keine
  deutsche Fassung der Rezepte.
- **Umzug des Kochbuchs:** als eigener Schritt im Repository der Website, nachdem der Katalog steht; das Kochbuch wird
  dann aus den Rezepten des Katalogs erzeugt.

## Später (Entscheidung des Maintainers 2026-12-01)

- **Signatur von `index.json`:** nicht in der ersten Umsetzung. Bis dahin schützen HTTPS und die Prüfsummen je Datei;
  eine Signatur folgt als Nachtrag, ohne das Format von `index.json` zu brechen (zusätzliches Feld bzw. Datei daneben).
- **Option des Servers:** Name (z. B. `--templates-url`) und ob sie in den Einstellungen des Windows-Dienstes steht, wird
  bei der Umsetzung festgelegt; bis dahin gilt `RUNNEL_TEMPLATES_URL`.

## Nachtrag 2026-12-12 (Annahme, E32)

Angenommen vom Maintainer. Der Katalog [`runnelhq/templates`](https://github.com/runnelhq/templates) steht und setzt
die Entscheidung um; seine README ist die Referenz für Format und Regeln. Präzisierungen gegenüber dem Text oben:

- **ADR 0032:** Jede YAML-Datei einer Vorlage ist ein Baustein `<name>.<art>.yaml`; der Name des Bausteins ist der
  Dateiname, ein Feld `name` gibt es nicht. Jeder Pfad enthält `{name}` (z. B. `workflows/{name}.workflow.yaml`),
  Verweise zwischen den Dateien laufen über Namen (`workflow: "{name}"`, `connection: "{name}"`), nie über Pfade. Der
  Ordner ist frei; die Vorlagen nutzen die Ordner, die `runnel init` vorschlägt. Erlaubte Namen für `{name}`:
  Kleinbuchstaben, Ziffern und einzelne Bindestriche, mit einem Buchstaben am Anfang, höchstens 40 Zeichen; `{name}`
  wird nicht ersetzt, wenn es an eine weitere Klammer grenzt (`{{name}}` bleibt ein Ausdruck).
- **`index.json`:** hat ein Feld `format` (zunächst `1`); ein Runnel, das das Format nicht kennt, bietet den Katalog
  nicht an. `files` nennt alle Dateien des Ordners einer Vorlage, auch `template.yaml` und `recipe.md`. Neue Felder
  kommen additiv dazu (ADR 0029), z. B. später die Signatur.
- **Zusammengesetzte Bausteine** ([ZUSAMMENGESETZTE-BAUSTEINE.md](../ZUSAMMENGESETZTE-BAUSTEINE.md), Punkt 10):
  Vorlagen dürfen `.action.yaml`- und `.transform.yaml`-Dateien mitbringen, sobald Runnel sie kennt (über
  `minVersion`); das ist eine Erweiterung der Regeln im Katalog, keine Änderung dieser ADR.
- **Tag `v1`:** wird im Katalog spätestens mit dem Release gesetzt, das E32a enthält (geplant 1.1); `runnel serve`
  holt erst ab dieser Version Vorlagen. Bis dahin prüft die CI des Katalogs gegen Vorabversionen und Releases.
- **Umsetzung in Runnel** geteilt in E32a (Server: holen, prüfen, zwischenspeichern, anlegen), E32b (Mockup) und E32c
  (Editor); siehe [Issue 498](https://github.com/runnelhq/runnel/issues/498). Die Signatur von `index.json` bleibt „Später“.

## Nachtrag 2026-12-12 (Lösungen, E32)

Der Katalog besteht bisher nur aus Lösungen (`kind: solution`, mehrere Dateien im Ordner `{name}/`). Präzisierungen für
die Umsetzung (E32a–c):

- **Einstieg:** Der Haupteinstieg im Editor ist „New from template…“ (Explorer und Menü) mit Vorlagen und Lösungen;
  „New workflow“ und „New pipeline“ verweisen zusätzlich auf die Vorlagen ihrer Art. Abschnitt 5 bleibt inhaltlich
  gleich.
- **Connections einer Lösung** werden immer neu angelegt (`{name}.connection.yaml`). Wer eine vorhandene Connection
  nutzen will, stellt die Verweise nach dem Anlegen von Hand um (Umbenennen mit Verweisen bzw. Feld `connection`) und
  löscht die neue Datei. Eine Wahl „Use existing“ im Dialog ist eine spätere Ausbaustufe (E47,
  [Issue 637](https://github.com/runnelhq/runnel/issues/637)); bis dahin bleibt es bei „keine Eingaben außer dem Namen“.
- **Secrets und Variablen mit festen Namen** (z. B. `${secret:GITHUB_TOKEN}`, `${GITHUB_URL}`) teilen sich alle
  Instanzen einer Lösung im Projekt; das ist gewollt (derselbe Dienst, ein Zugang). Die Vorschau zeigt je Secret und
  Variable, ob es schon gesetzt bzw. in `project.yaml` vorhanden ist; vorhandene Variablen werden weiterhin nie geändert.
- **Keine Environments in Vorlagen:** Environments gelten für das ganze Projekt (`dev`, `prod`) und passen nicht zu
  `{name}`. Abweichend von Abschnitt 5 bietet Runnel eine Vorlage mit `.environment.yaml` nicht an; Werte je Environment
  kommen über `variables`. Die Regel wird im Katalog ergänzt.
- **Nach dem Anlegen** zeigt der Explorer den neuen Ordner, der Editor öffnet die Hauptdatei und zeigt das Rezept. Die
  Hauptdatei ist der erste Workflow in `files`, sonst die erste Pipeline; ein eigenes Feld in `template.yaml` ist nicht
  nötig.

## Nachtrag 2026-12-17 (Umsetzung E32a1, #753)

- **Option des Servers:** `runnel serve --templates-url <adresse>`; ohne Option gilt `RUNNEL_TEMPLATES_URL`, sonst die
  feste Adresse. Der Windows-Dienst hat keine eigene Option; er liest `RUNNEL_TEMPLATES_URL` aus seiner Umgebung. Eine
  ungültige Adresse (z. B. `http://` zu einem anderen Rechner, Benutzer oder Query in der Adresse) verhindert den
  Start.
- **Zwischenspeicher:** im Ordner der Run-Historie unter `templates/` (Standard `%LOCALAPPDATA%\runnel\history\templates`);
  Projektordner dort heißen immer `<name>-<hash>`, der Name ist also frei. Dateien liegen nach ihrer SHA-256 und werden
  beim Lesen erneut geprüft; ein Stand einer anderen Adresse wird nicht genutzt. Ohne Ordner der Historie nur im
  Speicher. Nach einer gescheiterten Prüfung fragt der Server 5 Minuten lang nicht erneut, damit der Dialog ohne Netz
  nicht bei jedem Öffnen 10 s wartet.
- **Proxy:** Go liest den Proxy aus der Umgebung (`HTTPS_PROXY`, `NO_PROXY`), nicht aus den Internetoptionen von
  Windows; die Zertifikate kommen aus dem Speicher des Systems.
- **`minVersion`:** verglichen nach Semantic Versioning mit Vorabversionen (`v0.1.0-alpha.23` < `v1.0.0`); ein Build
  zwischen Releases zählt als seine Version ohne den Zusatz von `git describe`, ein Entwicklungsbuild (`dev`) bietet
  alle Vorlagen an.
- **Fehlerhafte Vorlagen** in `index.json` (Pfade, Grenzen, Prüfsummen ungültig) werden einzeln nicht angeboten und
  im Server-Log genannt; der übrige Katalog bleibt nutzbar. Zu viele Vorlagen oder ein zu großes `index.json` gelten
  als nicht erreichbarer Katalog. `template.yaml` wird ohne Prüfung unbekannter Felder gelesen (neue Felder kommen
  additiv); Pfade dort müssen zu `index.json` passen.
- **API:** `GET /api/v1/templates` antwortet immer `200` mit `templates`, dazu `offline`, `problem` (ein Satz ohne
  interne Angaben) oder `off`; `GET /api/v1/templates/{id}` mit `recipe`, `files`, `variables` und `main` (siehe
  `docs/dev/API.md`). Beide sind intern (ADR 0029). Der Stand je Secret und Variable und das Anlegen folgen mit E32a2
  (#754).

## Nachtrag 2026-12-17 (Umsetzung E32a2, #754)

- **Anlegen:** `POST /api/v1/templates/{id}` mit `name` und `dryRun`. `dryRun` liefert Dateien, neue Variablen,
  den neuen Text von `project.yaml` und Konflikte, ohne zu schreiben; der Dialog (E32c) zeigt damit vorher, was
  entsteht. Konflikte sind vorhandene Dateien und Namen, die ein Baustein derselben Art schon trägt (ADR 0032); dann
  `409` und nichts wird geschrieben. Geschrieben werden erst die Dateien, zuletzt `project.yaml`; scheitert ein
  Schreiben, werden die geschriebenen Dateien und neu angelegten Ordner wieder entfernt.
- **`{name}`:** nicht ersetzt, wenn eine weitere geschweifte Klammer angrenzt (`{{name}}` bleibt ein Ausdruck).
- **Variablen:** fehlende werden mit `default` über die zeilengenaue Bearbeitung ergänzt; vorhandene behalten ihren
  Wert (`exists: true` in `GET`). Ein `project.yaml`, das sich nicht lesen lässt, verhindert das Anlegen (`422`).
- **Secrets:** `GET /api/v1/templates/{id}` nennt die Secrets der Vorlage mit ihrem Zustand je Environment wie
  `GET /secrets`; gesetzt werden sie im Editor wie andere Secrets.
- **Trigger:** Eine Vorlage, deren Trigger nicht `enabled: false` hat, gilt als fehlerhaft und wird nicht angelegt.
