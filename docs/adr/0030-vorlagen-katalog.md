# ADR 0030: Vorlagen aus einem Katalog

- **Status:** Vorgeschlagen
- **Datum:** 2026-11-30
- **Bezug:** [ADR 0019 – Plugin-Protokoll](0019-plugin-protokoll.md) (Freigabe fremder Inhalte),
  [ADR 0020 – Relative Pfade](0020-relative-pfade.md), [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md);
  Roadmap E32 (Vorlagen für neue Dateien)

## Kontext

„New workflow“ und „New pipeline“ legen heute eine fast leere Datei an (`web/src/files.ts`): einen `core.start` bzw. einen
`core.generate-rows`. Wer eine übliche Aufgabe lösen will – CSV in eine Datenbank, einen Ordner überwachen, eine API nach
Excel –, sucht sich die Bausteine selbst zusammen oder schaut in die Beispiele unter `examples/`, die im Editor nicht
erreichbar sind.

Vorlagen sollen das abkürzen. Dabei gelten zwei Wünsche des Maintainers (2026-11-30):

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
  template.yaml            # Name, Beschreibung, Art, minVersion, Dateien
  pipeline.yaml            # die Datei, die angelegt wird
watch-folder/
  …
```

`index.json` nennt je Vorlage `id`, `name`, `description` (englisch, ADR 0015), `kind` (`workflow` oder `pipeline`),
`minVersion` (kleinste Runnel-Version, die alle verwendeten Bausteine und Felder kennt) und je Datei Pfad, Größe und
SHA-256.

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

### 5. Eine Vorlage legt eine Datei an

Eine Vorlage erzeugt **eine** Datei – den Workflow oder die Pipeline – im gewählten Ordner, wie „New workflow“ heute. Was
sie zusätzlich braucht (Connection, Trigger, Variablen), steht in `template.yaml` als Hinweis; der Editor zeigt es nach dem
Anlegen im Problems-Tab, wie bei jeder Datei, der etwas fehlt (Platzhalter wie `${INPUT}`, fehlende Connection). Es gibt
keinen Assistenten mit eigenen Eingabefeldern. Vorhandene Dateien werden nie überschrieben (wie `internal/scaffold`).

### 6. Inhalt vor dem Anlegen zeigen

Vorlagen werden **nie ausgeführt**, nur als Datei angelegt. Weil sie trotzdem Programme (`shell.run`,
`shell.powershell`) oder JavaScript (`core.script`) enthalten können, zeigt der Dialog vor dem Anlegen den Inhalt
(Bausteine, YAML) und hebt solche Bausteine hervor. Eine eigene Freigabe wie bei Plugins (ADR 0019) ist nicht nötig, da
nichts ausgeführt wird, bevor der Benutzer die Datei geprüft und gestartet hat.

### 7. Was nicht dazugehört

- Keine lokalen Vorlagen und kein Ordner `templates/` (siehe Kontext).
- Keine Vorlagen aus Plugins (möglich, wenn das Plugin-Protokoll es später anbietet; eigene Entscheidung).
- Keine ganzen Projekte; `runnel init` bleibt unverändert.
- Ein CLI-Befehl (`runnel new … --template`) ist möglich, aber nicht Teil der ersten Umsetzung.

## Sicherheit

- **Neue ausgehende Verbindung:** nur vom Server, nur zur eingestellten Adresse, nur HTTPS, nur auf Anfrage des Editors
  (Öffnen des Dialogs), nie aus Läufen oder Triggern. Mit `off` gibt es keine Verbindung.
- **Integrität:** SHA-256 je Datei aus `index.json`; der Katalog wird über HTTPS geladen. Wer die Adresse ändert, vertraut
  diesem Spiegel.
- **Größe und Zeit:** feste Grenzen (Abschnitt 3); zu große oder langsame Antworten werden abgebrochen.
- **Inhalt:** nur Text-Dateien mit den Endungen `.yaml`/`.yml`; Pfade in `index.json` ohne `..` und ohne absolute Pfade,
  angelegt wird nur im Projekt (ADR 0020). Nichts wird ausgeführt.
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
- Firmen können einen eigenen Spiegel mit eigenen Vorlagen betreiben (`RUNNEL_TEMPLATES_URL`).

**Negativ / zu beachten**
- Ein zweites Repository mit eigener CI (Prüfung gegen `minVersion`) muss gepflegt werden.
- Ohne Netz und ohne Zwischenspeicher gibt es keine Vorlagen.
- Die Adresse des Katalogs und das Format von `index.json` werden mit 1.0 Teil der Zusagen (ADR 0029, Nachtrag bei der
  Umsetzung).

## Offene Punkte (vor der Umsetzung zu klären)

1. Name und Tag des Repositorys (`runnelhq/templates`, Tag `v1`?) und wer es anlegt.
2. Signatur von `index.json` schon in der ersten Umsetzung oder später?
3. Erste Vorlagen: CSV → Datenbank, Ordner überwachen, API → Excel, Datenbank → CSV mit `{{ transform.id }}`, E-Mail mit
   Anhang, Fehlerbehandlung mit `onError`.
4. Option des Servers: Name (`--templates-url`?) und ob sie auch in den Einstellungen des Windows-Dienstes steht.
