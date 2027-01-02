# Runnel – Roadmap der Plugins und SDKs

Ideen und Plan für offizielle Plugins und SDKs. Sie liegen in eigenen Repositorys mit eigenem Release-Takt
(`runnelhq/plugin-<name>`, `runnelhq/sdk-<sprache>`; ADR 0013 und [ADR 0019](adr/0019-plugin-protokoll.md)).

**Abgrenzung:** Alles, was Runnel selbst ändert – Plugin-Protokoll, Schlüssel in `describe`, Freigabe und Verteilung
von Plugins, `secrets.get` –, steht als Schritt in der [Roadmap](ROADMAP.md). Diese Datei verweist darauf
(Abschnitt [Abhängigkeiten vom Kern](#abhängigkeiten-vom-kern)). Für die Arbeit in den Plugin-Repositorys gelten
[AGENTS.md](../AGENTS.md) und [docs/dev/PLUGINS.md](dev/PLUGINS.md) sinngemäß; jedes Repository hat eigenes README und
CHANGELOG.

**Zeitpunkt:** Mit 1.0 sagt Runnel das Plugin-Protokoll stabil zu ([ADR 0029](adr/0029-stabilitaet-versionen.md)).
Neue Plugins beginnen mit 1.1; bis zum Release von 1.0 werden nur bestehende Plugins und SDKs gepflegt.

## Kern oder Plugin

Entscheidung des Maintainers 2026-11-26:

- **In den Kern** gehört Allgemeines, das viele brauchen: `http` mit starker Anmeldung (OAuth mit Zertifikat bzw.
  signierter Client-Assertion), Dateitransfer, SMTP, IMAP, verbreitete Datenbanken.
- **Als offizielles Plugin** kommt Herstellerspezifisches mit eigenem Release-Takt (z. B. Microsoft 365, Google, ELO,
  SAP, DATEV) und alles, was nicht in den Kern gehört (z. B. Testdaten erzeugen).
- **Präzisierung 2026-12-07:** Dateien und Mail von Microsoft 365 kommen über Microsoft Graph doch in den Kern, als
  Connection `m365` für die vorhandenen `transfer.*`-Actions und `mail.send` (S92, S93 in der
  [Roadmap](ROADMAP.md)): Sie bedienen nur vorhandene Actions über ein anderes Protokoll, wie S3, SMB und WebDAV.
  Was nicht in diese Actions passt, bleibt im Plugin (P10).

## Übersicht

| Repository | Art | Sprache | Stand | Inhalt |
|---|---|---|---|---|
| [`runnelhq/sdk-go`](https://github.com/runnelhq/sdk-go) | SDK | Go | veröffentlicht (S51) | Handshake, `describe` mit Schema aus Struct-Tags, Actions, Transforms, Connections, Test-Hilfen |
| [`runnelhq/sdk-rust`](https://github.com/runnelhq/sdk-rust) | SDK | Rust | v0.4.0 | wie das Go-SDK, idiomatisch in Rust |
| [`runnelhq/plugin-iban`](https://github.com/runnelhq/plugin-iban) | Plugin | Go | veröffentlicht (S51) | IBAN prüfen |
| [`runnelhq/plugin-ldap`](https://github.com/runnelhq/plugin-ldap) | Plugin | Go | veröffentlicht (S51) | Verzeichnisse abfragen (LDAP, Active Directory) |
| [`runnelhq/plugin-faker`](https://github.com/runnelhq/plugin-faker) | Plugin | Rust | v0.4.0 | Testdaten erzeugen und pseudonymisieren |
| [`runnelhq/plugin-pdf`](https://github.com/runnelhq/plugin-pdf) | Plugin | Rust | umgesetzt (P13) | PDF lesen, bearbeiten und erzeugen |
| [`runnelhq/plugin-einvoice`](https://github.com/runnelhq/plugin-einvoice) | Plugin | Go | umgesetzt (P18) | E-Rechnungen (XRechnung, ZUGFeRD/Factur-X) lesen und prüfen |
| [`runnelhq/plugin-backup`](https://github.com/runnelhq/plugin-backup) | Plugin | YAML, ohne Programm | v0.1.0 (P19) | Ordner und SQL-Server-Datenbanken sichern, prüfen, auslagern und nach Generationen aufräumen |

Die aktuellen Versionen stehen in den Releases der Repositorys.

## Offene Arbeiten an bestehenden Plugins und SDKs

| Nr. | Thema | Inhalt | Hängt ab von |
|---|---|---|---|
| P1 | Referenz in `describe` | `outputs`, `records`, `errors`, `limits` in beiden SDKs anbieten und in den offiziellen Plugins füllen, damit Editor und Website die volle Hilfe zeigen (Format: Nachtrag E15b zu ADR 0014) | E15b ✅ |
| P2 | IDs im Go-SDK | Prüfung der JSON-RPC-IDs wie im Rust-SDK (ganze Zahl im Bereich von int64 oder Text, sonst `-32600`; Nachtrag zu ADR 0019) | – |
| P3 ✅ | Ideen für `plugin-ldap` | `ldap.lookup` je Datensatz (Transform), Passwörter in Active Directory setzen | – |
| P4 ✅ | Datei nach ADR 0032 | `plugin.yaml` der drei offiziellen Plugins in `<name>.plugin.yaml` umbenennen und `name:` entfernen ([ADR 0032](adr/0032-einheitliche-dateien-und-namen.md), Abschnitt 8); zeitgleich mit dem Release von Runnel, das ADR 0032 enthält | U1 ✅ |
| P5 | Transkripte aus Runnel | `handshake.txt`, `action.txt` und `stream.txt` aus `internal/plugin/testdata/protocol/` von Runnel in `testdata/protocol/` beider SDKs kopieren (sie ersetzen die älteren gleichen Namens, `errors.txt` bleibt); für `cancel.txt` in `golden` eine Action, die bis `$/cancelRequest` wartet (`golden.echo` mit `wait`, Antwort `-32800`). Abgleich bei jeder neuen Version des Protokolls ([PLUGINS.md](dev/PLUGINS.md#transkripte-des-protokolls)). Stand Dezember 2026: `sdk-rust` erledigt (v0.4.0), `sdk-go` offen | [#622](https://github.com/runnelhq/runnel/issues/622) |

## Ideen für neue Plugins (nach 1.0)

| Nr. | Plugin | Inhalt | Hängt ab von |
|---|---|---|---|
| P10 | `plugin-msgraph` | Microsoft 365 über Microsoft Graph, soweit nicht im Kern: Dateien (SharePoint, OneDrive) sind seit S92 als Connection `m365` im Kern, Mail senden ist als S93 geplant, Mail abrufen ebenfalls im Kern; Teams-Nachrichten in einen Kanal gehen über einen Webhook von „Workflows“ mit `http.request` (Beispiel). Übrig bleiben z. B. Listen in SharePoint (Einträge lesen und schreiben), Kalender, Teams mit delegierter Anmeldung | Connection `m365` (S92); `http.request` mit `m365` (S94, [#549](https://github.com/runnelhq/runnel/issues/549)) für Bausteine aus YAML wie `msgraph.libraries` |
| P11 | `plugin-google` | Google Drive, Gmail | – |
| P12 | `plugin-elo` | ELO ECM/DMS | – |
| P13 ✅ | `plugin-pdf` | Umgesetzt in [`runnelhq/plugin-pdf`](https://github.com/runnelhq/plugin-pdf). PDF lesen, bearbeiten und erzeugen: Text, Formulare und Anhänge lesen (auch die XML einer ZUGFeRD-Rechnung), zusammenführen, aufteilen, stempeln, verschlüsseln, Berichte und Vorlagen als PDF; Bausteine und Notizen unter [PDF](#pdf-plugin-pdf) | – |
| P14 | SAP, DATEV | Anbindung je nach Bedarf | – |
| P15 | Tresore | z. B. Azure Key Vault als Secret-Quelle | `secrets.get` im Protokoll |
| P16 | `plugin-notify` | **Zurückgestellt (2026-12-15):** Benachrichtigungen (`notify.teams`, `notify.slack`, `notify.webhook`, `notify.mail`, `notify.run-failed`) hängen zu wenig zusammen für ein Plugin – wer nur Teams informieren will, holt nicht alle Kanäle ins Projekt. Sie kommen als einzelne `.action.yaml` in `examples/` bzw. als Vorlage (ADR 0030), die man ins Projekt kopiert. Pilot für Plugins ohne `executable` ist jetzt P19 | – |
| P17 | `plugin-azure` | Azure Blob Storage (nicht S3-kompatibel, daher nicht im Kern wie S3 mit S87): Dateien auflisten, hoch- und herunterladen, löschen, verschieben in eigenen Actions; Anmeldung mit Schlüssel, SAS oder Entra ID; ggf. zusammen mit Azure Key Vault (P15) | – |
| P19 ✅ | `plugin-backup` | Umgesetzt in [`runnelhq/plugin-backup`](https://github.com/runnelhq/plugin-backup). Sicherung und Aufbewahrung nur aus YAML-Bausteinen, ohne Programm: Ordner und SQL-Server-Datenbanken sichern, prüfen, auf einen Server laden und nach Generationen aufräumen; Bausteine und Notizen unter [Sicherung](#sicherung-plugin-backup). Pilot für Plugins ohne `executable` (statt P16) | S96 ([#569](https://github.com/runnelhq/runnel/issues/569)) für Prüfsummen; S138 ([#723](https://github.com/runnelhq/runnel/issues/723)) für Tests im Plugin-Ordner |
| P18 ✅ | `plugin-einvoice` | Umgesetzt in [`runnelhq/plugin-einvoice`](https://github.com/runnelhq/plugin-einvoice). E-Rechnungen (XRechnung, ZUGFeRD/Factur-X) lesen und prüfen, später schreiben; unabhängig von PDF, die XML aus einer ZUGFeRD-PDF holt P13; Bausteine und Notizen unter [E-Rechnungen](#e-rechnungen-plugin-einvoice) | P13 nur für ZUGFeRD-PDFs |

## Ideen für weitere Bausteine

Notizen zu Actions und Transforms, die als Plugin kommen könnten. Eine Zeile je Thema; Actions liefern einen Wert für
den Workflow, Transforms Datensätze für Pipelines (z. B. eine Zeile je Laufwerk oder Dienst).

### Windows-Dienste (`plugin-services`)

Windows-Dienste abfragen, bedienen und einstellen. Hervorgegangen aus der früheren Idee `plugin-system`
(Entscheidung des Maintainers 2026-12-10):

- P30–P32 (Laufwerke, CPU, Speicher) sind im Kern (`system.*`): [S97, #570](https://github.com/runnelhq/runnel/issues/570).
- P36 (Prüfsumme) kommt in den Kern: [S96, #569](https://github.com/runnelhq/runnel/issues/569).
- P35 (erweiterte Angaben zu Dateien) ist gestrichen, weil zu speziell. Einzelne Angaben wie `created` oder
  Attribute später nach Bedarf als Option von `file.list`; Besitzer, Berechtigungen und Versionen bleiben Aufgabe von
  `shell.powershell`.

**Abgrenzung:** `plugin-services` beobachtet und bedient Dienste. Bleibende Änderungen am übrigen Rechner (Registry,
Software, Konfigurationsdateien) gehören in [`plugin-machine`](#konfiguration-des-rechners-plugin-machine), mit
eigener Freigabe. Die Einstellungen eines Dienstes (P46) liegen trotzdem hier, weil sie zum Thema gehören und
dieselben Rechte brauchen wie Starten und Stoppen.

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P33 | `service.list` | Action, Transform | Windows-Dienste nach Namen oder Muster (`MSSQL*`): `name`, `displayName`, `state`, `startType` |
| P34 | `service.start`, `service.stop`, `service.restart` | Action | Dienst starten, stoppen bzw. neu starten und warten, bis er läuft bzw. steht (`timeout`); Output der Zustand danach; abhängige Dienste nur mit ausdrücklicher Option |
| P46 | `service.config` | Action | Starttyp, Konto und Beschreibung eines Dienstes setzen (bisher `machine.service-config`); Passwort des Kontos nur als `${secret:…}`; Output `changed`, `before`, `after` wie in `plugin-machine` |
| P37 | `service.events` | Action, Transform | Einträge der Windows-Ereignisanzeige lesen (Protokoll wie `System` oder `Application`, Quelle, Ebene, Ereignis-ID, Zeitraum), z. B. „Fehler eines Dienstes in der letzten Stunde“; als Transform ein Datensatz je Eintrag (`time`, `level`, `source`, `id`, `message`), mit Grenze für die Anzahl |
| P38 | `service.write-event` | Action | Eintrag in die Ereignisanzeige schreiben (Quelle, Ebene, Ereignis-ID, Text), damit Überwachungen wie SCOM oder Checkmk Fehler eines Workflows sehen; eine eigene Quelle anzulegen braucht einmal Administratorrechte |

- **Plattformen:** nur Windows, über die Windows-API (`golang.org/x/sys/windows/svc/mgr`), ohne PowerShell; auf
  anderen Systemen eine klare Meldung. systemd unter Linux (`systemctl` bzw. D-Bus) wäre eine Option für später,
  erst auf Nachfrage; deshalb heißt das Plugin allgemein `plugin-services`.
- **Alternative zu P34:** eine Action `service.control` mit `do: start|stop|restart` statt drei Actions. Drei getrennte
  Namen sind leichter zu finden und zu dokumentieren (Katalog, Hilfe, Icons); eine Action hält die gemeinsamen Optionen
  (`timeout`, abhängige Dienste) an einer Stelle. Entschieden wird bei der Umsetzung.
- **Rechte:** Abfragen gehen ohne Administratorrechte, auch im Dienst als LocalService. Starten, Stoppen, Neustart und
  Einstellungen brauchen das Recht am jeweiligen Dienst (meist Administrator); fehlt es, eine verständliche Meldung
  (Testplan unter Windows). Einen Dienst zu stoppen kann einen Server lahmlegen; das steht in der Hilfe der Actions.
- **Ereignisanzeige (P37, P38)** (ergänzt 2026-12-11): liegt hier, weil sie nur unter Windows sinnvoll ist und meist zusammen mit Diensten gebraucht wird; die Namen folgen dem einen Namensraum je Plugin (`service.*`). Lesen geht über `golang.org/x/sys/windows` (`EvtQuery`), ohne PowerShell; das Protokoll `Security` braucht besondere Rechte und bleibt außen vor, bis es jemand braucht. Unter Linux wäre das Gegenstück das Journal von systemd, zusammen mit systemd für P33/P34.
- **Nur der eigene Rechner;** andere Rechner (Remote-SCM, WMI) wären ein eigenes Thema.
- **Sprache:** Go mit `sdk-go`. Gemeinsamer Code für die Windows-API mit `plugin-machine`: beide Plugins können in
  einem Repository liegen (zwei Plugin-Ordner, ein gemeinsames Go-Paket, ein Release) oder in zwei; entschieden wird
  bei der Umsetzung.

### Konfiguration des Rechners (`plugin-machine`)

Idee des Maintainers 2026-12-04: Den eigenen Rechner einrichten und pflegen wie mit Ansible oder PowerShell DSC, aber als
Schritte eines Workflows – Software installieren und entfernen, Registry setzen, Konfigurationsdateien anpassen. Zielgruppe
sind kleinere Umgebungen ohne solche Werkzeuge und Aufgaben, die an Daten oder Ereignisse gebunden sind (z. B. die INI
einer Fachanwendung vor einem Import anpassen, nach einer neuen Datei eine Software aktualisieren). Name und Namensraum
(`machine.*`) sind vorläufig.

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P40 | `machine.registry` | Action | Schlüssel bzw. Wert unter `HKLM`/`HKCU` (`path`, `name`, `type`: `string`, `expandString`, `dword`, `qword`, `multiString`, `binary`; `view: 64\|32`) mit `state: present\|absent` |
| P41 | `machine.package` | Action | Software installieren bzw. entfernen: MSI (`msiexec` mit Protokoll, erkannt am ProductCode bzw. an Name und Version), EXE-Installer mit Argumenten und Erkennung über den Uninstall-Eintrag der Registry, später `winget`; `state: present\|absent`, `version`; Output mit `rebootRequired` (Exit-Code 3010) |
| P42 | ~~`machine.packages`~~ | – | Gestrichen (2026-12-10, zu speziell); die Liste der installierten Software braucht nur P41 intern, um den Sollzustand zu prüfen |
| P43 | `machine.ini`, `machine.json-set`, `machine.xml-set` | Action | Einen Wert in einer Konfigurationsdatei setzen oder entfernen (Abschnitt und Schlüssel, JSON-Pfad, XPath); Kodierung, BOM und Zeilenenden bleiben, Kommentare in INI und XML auch; Sicherung der alten Datei auf Wunsch |
| P44 | `machine.line` | Action | Eine Zeile in einer Textdatei sicherstellen oder entfernen (wie `lineinfile`: Muster, Position) |
| P45 | `machine.env` | Action | Umgebungsvariable des Systems bzw. Benutzers setzen oder entfernen, `PATH` als Liste (Eintrag hinzufügen/entfernen) |
| P46 → `plugin-services` | ~~`machine.service-config`~~ | – | Verschoben nach [`plugin-services`](#windows-dienste-plugin-services) als `service.config` |

- **Sollzustand statt Befehl:** Jede Action prüft zuerst und ändert nur bei Abweichung (idempotent). Output einheitlich
  `changed` (bool), `before` und `after` (für Secrets nur maskiert), damit Workflows mit `core.check` bzw. Links darauf
  reagieren können.
- **Probelauf:** `check: true` je Action meldet, was sich ändern würde, ohne zu ändern. Ein Probelauf für einen ganzen
  Workflow wäre eine Änderung am Kern (Schritt mit ADR) und gehört nicht dazu.
- **Rechte und Sicherheit:** Fast alles braucht Administratorrechte, der Dienst als LocalService reicht nicht. Damit
  kann ein Workflow den ganzen Rechner ändern; zusammen mit dem Editor ohne Anmeldung wäre das B1 des
  [Bedrohungsmodells](BEDROHUNGSMODELL.md) in verschärfter Form. Vor der Umsetzung daher: Eintrag im Bedrohungsmodell,
  Freigabe nur je Rechner (ADR 0019), Empfehlung „nur im Dienst ohne `--editor`“, und eine Eingrenzung in der
  Freigabe bzw. in `with:` (erlaubte Registry-Pfade, Ordner, Paketquellen), damit eine Änderung im Projekt nicht
  beliebige Stellen des Rechners erreicht. Ob die Eingrenzung den Kern braucht (Feld in `<name>.plugin.yaml`), klärt eine ADR.
- **Umsetzung:** Go mit `sdk-go` über die Windows-API (`golang.org/x/sys/windows/registry`, `msiexec`), ohne
  PowerShell; die Dateibausteine (P43, P44) auch unter Linux. Zu prüfen: Microsoft DSC v3 (`dsc.exe`, eigene Lizenz
  prüfen) als Grundlage mit vielen fertigen Ressourcen – mehr Umfang, aber eine weitere Laufzeitabhängigkeit auf dem
  Rechner und für viele Ressourcen PowerShell.
- **Abgrenzung:** Kein Ersatz für Ansible, DSC oder Intune bei vielen Rechnern; nur der eigene Rechner, keine
  Fernsteuerung anderer Rechner. Was heute schon geht: `shell.powershell` – das Plugin bringt Formulare, Prüfung vor
  dem Lauf, `changed` und den Probelauf.
- **Teilung:** zuerst P40 und P43 (häufig, ohne Installer-Eigenheiten), dann P41, dann der Rest.

### PDF (`plugin-pdf`)

Notizen 2026-12-10 zu P13, vor der Umsetzung in [`runnelhq/plugin-pdf`](https://github.com/runnelhq/plugin-pdf); maßgeblich sind jetzt README und CHANGELOG dort. Typische Aufgaben: Dokumente zusammenstellen (zusammenführen, aufteilen, stempeln, mit
Passwort versenden), Berichte und Briefe aus Daten erzeugen, Text aus PDFs lesen und die XML einer ZUGFeRD-Rechnung
herausholen. Mit dem Inhalt einer Rechnung macht das Plugin nichts; das ist P18
([E-Rechnungen](#e-rechnungen-plugin-einvoice)).

**Lesen**

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P50 | `pdf.info` | Action | Seiten, Titel, Autor, Datum, verschlüsselt, PDF/A, hat Text (oder nur Scan), Formularfelder, Anhänge |
| P51 | `pdf.text` | Action, Transform | Text je Seite; als Transform ein Datensatz je Seite (`file`, `page`, `text`); Werte wie Rechnungsnummer oder Betrag danach mit Ausdrücken (`replaceRegex`) |
| P52 | `pdf.attachments` | Action | Eingebettete Dateien auflisten bzw. in einen Ordner schreiben; erkennt ZUGFeRD/Factur-X und gibt Profil und Pfad der XML zurück |
| P53 | `pdf.form-read` | Action, Transform | Felder eines PDF-Formulars als Datensatz |

**Bearbeiten**

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P54 | `pdf.merge` | Action | Mehrere Dateien bzw. Seitenbereiche zu einer PDF |
| P55 | `pdf.split` | Action | Je Seite, nach Bereichen oder alle n Seiten |
| P56 | `pdf.pages` | Action | Seiten auswählen, sortieren, drehen |
| P57 | `pdf.stamp` | Action | Text oder Bild als Stempel bzw. Wasserzeichen, mit Ausdrücken (z. B. `Bezahlt am {{ … }}`) |
| P58 | `pdf.encrypt`, `pdf.decrypt` | Action | Passwort nur als `${secret:…}` |
| P59 | `pdf.form-fill` | Action | Formular füllen, wahlweise ohne weitere Bearbeitung (flatten) |
| P60 | `pdf.metadata` | Action | Titel, Autor usw. setzen |

**Erzeugen**

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P61 | `pdf.output` | Transform | Wie `excel.output`: Datensätze als Tabelle mit Spalten, Formaten (`#.##0,00`), Kopf- und Fußzeile, Seitenzahlen, Hoch- oder Querformat; ohne Vorlage, für schnelle Berichte |
| P62 | `pdf.render` | Action, Transform | Vorlage mit Daten; als Transform eine PDF je Datensatz (Serienbrief, Lieferschein, Mahnung) |

- **Vorlagen für P62:** [Typst](https://typst.app) (Apache 2.0) als Bibliothek: ohne Browser und ohne Netz, bei
  gleichen Daten immer dasselbe Ergebnis, Tabellen, Schriften und Logos. Vorlagen nur aus `templates/` des Projekts
  (wie Skripte nur aus `scripts/`). Alternative HTML/CSS über Microsoft Edge im Headless-Modus (auf jedem Windows
  vorhanden): bekannter, aber ein fremder Prozess mit Browser-Engine und schwerer abzusichern; höchstens später als
  Option.
- **Nicht in der ersten Version:** Texterkennung (OCR) für Scans (Tesseract ist groß und schwer zu verteilen; eigenes
  Plugin oder später), digitale Signaturen (PAdES, braucht Zertifikate und Zeitstempel), Tabellen aus PDFs erkennen
  (unzuverlässig; Text je Seite mit regulären Ausdrücken deckt die meisten Fälle ab), Drucken (eher
  ein eigenes Plugin), ZUGFeRD erzeugen (XML an PDF/A-3 anhängen; zusammen mit dem Schreiben in
  P18, wenn danach gefragt wird).
- **Sicherheit:** PDFs von außen sind nicht vertrauenswürdig. Grenzen für Dateigröße, Seiten, entpackte Streams,
  Anzahl der Objekte und Zeit (wie `internal/xlsx`); JavaScript in der PDF wird nie ausgeführt, Links nie aufgerufen;
  ein Fuzz-Ziel für das Lesen; Passwörter maskiert; Typst-Vorlagen laden nur Dateien aus dem Projekt.
- **Sprache und Bibliotheken:** Lizenz MIT-kompatibel (ADR 0004), damit fallen iText und MuPDF (AGPL) und Poppler
  (GPL) weg. Rust: `typst` (Erzeugen, sehr gut), `lopdf` (Bearbeiten), `pdf-extract` (Text, mittel). Go: `pdfcpu`
  (Bearbeiten sehr vollständig: Zusammenführen, Aufteilen, Stempel, Passwort, Formulare, Anhänge), `go-pdf/fpdf`
  (Erzeugen ohne Vorlagen), Text lesen schwach. **Empfehlung:** Rust mit `sdk-rust`, vor allem wegen Typst. Vorher
  eine kurze Machbarkeitsprüfung, wie gut der Text deutscher Rechnungen herauskommt (Umlaute, Spalten); ist er zu
  schwach, kommt pdfium (BSD) als Bibliothek infrage.
- **Teilung:** P13a Lesen (P50–P53, größter Nutzen), P13b Bearbeiten (P54–P60), P13c Erzeugen (zuerst P61, dann P62).
- **Beispiel:** Eingangsrechnungen als ZUGFeRD-PDF zusammen mit P18 (siehe dort).

### E-Rechnungen (`plugin-einvoice`)

Notizen 2026-12-10 zu P18, vor der Umsetzung in [`runnelhq/plugin-einvoice`](https://github.com/runnelhq/plugin-einvoice); maßgeblich sind jetzt README und CHANGELOG dort. Seit 2025 müssen Firmen in Deutschland E-Rechnungen empfangen können, ab 2027 bzw. 2028
auch senden. Die XRechnung ist reines XML ohne PDF, bei ZUGFeRD/Factur-X steckt dasselbe XML in einer PDF/A-3. Deshalb
ein eigenes Plugin, unabhängig von PDF: Bei ZUGFeRD holt `pdf.attachments` (P52) die XML heraus, danach ist der Weg
für beide Formen gleich.

**Warum nicht `xml.input`:** Es gibt zwei Syntaxen (CII bei ZUGFeRD/Factur-X und XRechnung, UBL bei XRechnung und
Peppol), in denen dasselbe Feld an ganz verschiedenen Stellen steht, viele Ebenen und Namensräume und mehrere Profile
(MINIMUM bis EXTENDED, XRECHNUNG) mit unterschiedlichen Pflichtfeldern. Mit `xml.input` müsste jeder Anwender
Dutzende Pfade selbst pflegen.

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P70 | `einvoice.detect` | Action | Format (CII oder UBL), Profil und Version; Unbekanntes klar melden statt still falsch zu lesen |
| P71 | `einvoice.read` | Action | Kopf der Rechnung als Output, mit denselben Feldnamen für CII und UBL nach den Begriffen der EN 16931 (siehe unten) |
| P72 | `einvoice.lines`, `einvoice.taxes` | Transform | Ein Datensatz je Position (Artikel, Menge, Einheit, Preis, Betrag, Steuersatz) bzw. je Steuersatz |
| P73 | `einvoice.check` | Action | Vereinfachte Prüfung ohne Java (siehe unten): `valid` und eine Liste von Meldungen mit Regel und Text |
| P74 | `einvoice.view` | Action | Lesbare Ansicht als HTML bzw. mit `pdf.render` (P62) als PDF, für Freigabe und Archiv |
| P75 | `einvoice.write` | Action | Später: aus Kopf und Positionen eine XRechnung (CII oder UBL); mit P13 zusätzlich ZUGFeRD (PDF/A-3 mit angehängter XML) |

Felder von P71 (Auswahl, in Klammern der Begriff der EN 16931):

| Bereich | Felder |
|---|---|
| Kopf | `number` (BT-1), `date` (BT-2), `dueDate` (BT-9), `currency` (BT-5), `buyerReference` bzw. Leitweg-ID (BT-10), Bestellnummer (BT-13) |
| Verkäufer | Name (BT-27), USt-IdNr. (BT-31), Steuernummer (BT-32), Adresse |
| Zahlung | IBAN (BT-84), Verwendungszweck (BT-83), Zahlungsbedingungen bzw. Skonto als Text (BT-20) |
| Summen | netto (BT-109), Steuer (BT-110), brutto (BT-112), zu zahlen (BT-115) |

- **Prüfung (P73):** Rechnen (Summe der Positionen gleich netto, Steuer je Satz, netto plus Steuer gleich brutto),
  Pflichtfelder je Profil, Datumsformate, IBAN (gemeinsamer Code mit `plugin-iban` prüfen). Die vollständige amtliche
  Prüfung (KoSIT-Validator mit Schematron) läuft nur in Java; das Plugin nennt seine Prüfung deshalb ausdrücklich
  „vereinfacht“. Wer die amtliche braucht, ruft den Validator über `shell.run` auf.
- **Nicht Teil des Plugins:** Buchen, Freigabe-Abläufe, Abgleich mit Bestellungen, Export nach DATEV (P14). Das sind
  Workflows aus vorhandenen Bausteinen.
- **Beispiel für `examples/`:** Ordner bzw. Postfach → `pdf.attachments` (bei PDF) → `einvoice.read` →
  `einvoice.check` → `db.lookup` des Kreditors über die USt-IdNr. → `db.upsert` ins Eingangsbuch → Ansicht und
  Original nach SharePoint (Connection `m365`) → bei Fehlern `mail.send` an die Buchhaltung.
- **Sicherheit:** Rechnungen kommen von außen. XML ohne externe Entitäten (kein XXE) und ohne Nachladen von Schemas aus
  dem Netz; Grenzen für Größe, Tiefe und Anzahl der Positionen; ein Fuzz-Ziel für beide Syntaxen.
- **Sprache:** Go mit `sdk-go` oder Rust mit `sdk-rust`; das XML ist in beiden einfach zu lesen. Gemeinsamer Code mit
  `plugin-iban` spricht für Go.
- **Teilung:** zuerst Lesen und Prüfen (P70–P73), dann die Ansicht (P74), das Schreiben (P75) erst mit der Pflicht zum
  Senden bzw. auf Nachfrage; es ist aufwendiger (Pflichtfelder, Codelisten, PDF/A).

### Sicherung (`plugin-backup`)

Notizen 2026-12-15 zu P19, vor der Umsetzung in [`runnelhq/plugin-backup`](https://github.com/runnelhq/plugin-backup)
(v0.1.0, braucht Runnel 1.2); maßgeblich sind jetzt README und CHANGELOG dort. Dazugekommen sind dort `backup.check-space`
(P88, freier Platz vor der Sicherung) und die Connection `local` für die Bausteine mit Server (P87); die Prüfsummen
(`.sha256`) fehlen in v0.1.0 noch und folgen mit S96. Ziel sind die Sicherungsskripte kleiner Windows-Umgebungen: `robocopy` mit Datum im
Ordnernamen, `forfiles /D -30 … del` zum Aufräumen, Sicherungen von SQL Server Express (ohne SQL Server Agent) über
die Aufgabenplanung. Runnel hat alle Teile im Kern (`archive.*`, `file.*`, `transfer.*`, `db.execute`, Trigger); was
fehlt, sind die Regeln dazwischen – Namen, Aufbewahrung, Prüfung, Überwachung. Das Plugin ist nur YAML und ein
Skript für `core.script`, ohne Programm.

**Warum ein Plugin, keine Vorlage:** Die Bausteine hängen zusammen (wer sichert, will auch aufräumen, auslagern und
überwachen) und teilen sich die Auswahl nach Generationen (P86). Ein Fehler in der Aufbewahrung kostet Daten; das
spricht für Version, Tests und Release statt einer kopierten Datei je Projekt. **Warum nicht im Kern:** Regeln für die
Aufbewahrung und SQL Server sind zu speziell; der Kern bleibt bei den allgemeinen Teilen.

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P80 | `backup.folder` | Action | Ordner oder Dateien als Archiv mit Zeitstempel im Namen (`<prefix>-yyyyMMdd-HHmmss.zip` bzw. `.tar.gz`), Prüfsumme als `.sha256` daneben; Output `path`, `size`, `hash`. Aus `archive.create`, `file.hash` (S96), `file.write` |
| P81 | `backup.sqlserver` | Action | `BACKUP DATABASE … WITH CHECKSUM` über eine Connection `sqlserver` aus `with:`, danach `RESTORE VERIFYONLY`; Optionen `copyOnly`, `compression` (Standard aus, Express kann es nicht); Name der Datei wie bei P80; Output `path`. Aus `db.execute` |
| P82 | `backup.rotate` | Action | Aufbewahrung nach Generationen in einem lokalen Ordner: `keepLast`, `daily`, `weekly`, `monthly`, `yearly`, `dryRun`; Output `kept`, `deleted`. Aus `file.list`, `backup.select`, `file.delete` mit `forEach` |
| P83 | `backup.offsite` | Action | Sicherung samt `.sha256` auf einen Server laden (SFTP, FTPS, FTP, SharePoint/OneDrive über `m365`; Connection aus `with:`), Größe danach mit `transfer.list` vergleichen, dort wie P82 aufräumen. Aus `transfer.upload`, `transfer.list`, `backup.select`, `transfer.delete` |
| P84 | `backup.verify` | Action | Prüfsumme gegen die `.sha256`, Archiv zur Probe in einen Arbeitsordner aus `with:` entpacken und wieder löschen; Output `ok`, `files`. Aus `file.hash`, `archive.extract`, `file.delete` |
| P85 | `backup.check-age` | Action | Für die Überwachung: Die neueste Sicherung in einem Ordner (lokal, mit `connection` auf einem Server) ist höchstens `maxAge` alt, sonst Fehler mit Text für einen Fehler-Workflow (ADR 0027); Output `newest`, `age`. Aus `file.list` bzw. `transfer.list`, `core.check` |
| P86 | `backup.select` | Action, `internal: true` | Listet die Sicherungen eines Ordners (`file.list`) und wählt nach Generationen: was bleibt, was weg kann, mit Grund je Datei. Felder unter `with:` sind nur Text, Zahl und Boolean, deshalb listet der Baustein selbst statt eine Liste zu bekommen; für Server später mit `connection` (`transfer.list`). Regeln in `scripts/select.js` (CommonJS ohne Node-APIs, mit `node --test` getestet); von P82, später P83 und P85 genutzt |

- **Zeitpunkt einer Sicherung:** aus dem Zeitstempel im Namen, nicht aus `modified` (ändert sich beim Hochladen auf
  manche Server); Dateien ohne Zeitstempel im Namen bleiben unberührt. Der Zeitstempel ist die lokale Zeit des Laufs;
  die Woche beginnt am Montag (ISO 8601).
- **Repository und Release-Archiv** nach der Regel für Plugins ohne Programm in
  [PLUGINS.md](dev/PLUGINS.md#namen-und-veröffentlichung): Plugin-Ordner `backup/` im Repository, ein Archiv
  `runnel-plugin-backup_<version>.zip` für alle Systeme.
- **Löschen nur, was das Plugin kennt:** P82 und P83 berücksichtigen nur Dateien nach dem Muster
  `<prefix>-yyyyMMdd-HHmmss.<endung>` (und die zugehörige `.sha256`); andere Dateien im Ordner bleiben unberührt. Die
  neueste Sicherung wird nie gelöscht, auch wenn alle Werte 0 sind. `dryRun` liefert die Auswahl ohne zu löschen.
  Die Freigabe hebt `file.delete`, `transfer.delete` und `core.script` hervor – hier gewollt: Wer das Plugin freigibt,
  soll sehen, dass es löscht.
- **SQL Server:** Der Pfad in P81 ist ein Pfad **auf dem Rechner des SQL Servers** und muss für dessen Dienstkonto
  schreibbar sein; läuft Runnel auf einem anderen Rechner, eine Freigabe (UNC), die beide erreichen. Das steht in der
  Hilfe des Bausteins. Datenbank und Pfad gehen als Parameter (`@database`, `@file`) ins SQL, nie als verketteter
  Text; ob der Treiber `BACKUP` mit Parametern annimmt, wird bei der Umsetzung geprüft. Lange Sicherungen brauchen
  `timeout` am Schritt des Aufrufers.
- **Nicht Teil des Plugins:** Wiederherstellen (bleibt Handarbeit mit Anleitung im README), Verschlüsselung der
  Archive (erst, wenn `archive.create` ein Passwort kann – eigener Schritt im Kern), PostgreSQL über `pg_dump` mit
  `shell.run` (auf Nachfrage), Sicherung geöffneter Dateien über Schattenkopien (VSS).
- **Was der Pilot prüft:** Plugin ohne `executable`; Connections über `with:` (`sqlserver`, `sftp`, `m365`) mit
  Maskierung in Log und Schrittdaten; interne Bausteine (#659) und Bausteine, die Bausteine nutzen; `core.script` mit
  Code im Plugin-Ordner; hervorgehobene Typen bei der Freigabe; Fehlermeldungen mit Präfix aus inneren Schritten;
  Tests im Plugin-Ordner (S138) – vor allem für P86, dessen Fehler Daten kosten. **Nicht geprüft** werden feste Hosts
  (das Plugin hat keine); sie bleiben durch die Tests im Kern (S129b) und später durch P10 abgedeckt.
- **Beispiel für `examples/` bzw. das README:** Trigger jede Nacht um 2 Uhr → `backup.sqlserver` → `backup.verify` →
  `backup.offsite` → `backup.rotate`; ein zweiter Workflow morgens mit `backup.check-age`, bei Fehler `mail.send` an
  die IT.
- **Teilung:** zuerst P80, P82, P86 (lokal, ohne Server) als v0.1.0; dann P81, P84, P85; zuletzt P83. Ohne S96 kommt
  die erste Version ohne `.sha256`, P84 prüft dann nur durch Entpacken.

## Ideen für neue SDKs (nach 1.0)

| Nr. | SDK | Repository |
|---|---|---|
| P20 | Python | `runnelhq/sdk-python` |
| P21 | C#/.NET | `runnelhq/sdk-dotnet` |
| P22 | Node | `runnelhq/sdk-node` |

## Abhängigkeiten vom Kern

Diese Punkte ändern Runnel selbst und werden als Schritt in der [Roadmap](ROADMAP.md) geplant:

- **`secrets.get`:** Methode im Plugin-Protokoll für Secret-Quellen aus Plugins (ADR 0022, „später“; Backlog-Zeile
  „Secret-Quellen“ der Roadmap).
- ✅ **Mindestversion von Runnel in `plugin.yaml` (seit ADR 0032 `<name>.plugin.yaml`):** `requires: ">=1.2"`, damit ein Plugin ältere Versionen klar
  ablehnt (S88, [PLUGINS.md](dev/PLUGINS.md)). Die SDKs und ihre Vorlagen sollten das Feld in ihren Beispielen zeigen.
- **`example` und `errors` für Connection-Typen aus Plugins:** Eingebaute Typen haben sie seit E15e; `describe` nimmt
  sie bei Connection-Typen noch nicht an ([PLUGINS.md](dev/PLUGINS.md)).
- **Mehrere Programme je Plugin** (Idee 2026-12-10, erst, wenn ein Plugin es braucht): Heute nennt `executable` genau
  ein Programm je Betriebssystem, alle Typen eines Namensraums gehen dorthin. Ein Plugin, dessen Teile in
  verschiedenen Sprachen am besten zu bauen sind (z. B. P13: Erzeugen mit Typst in Rust, Bearbeiten mit `pdfcpu` in
  Go), muss heute in zwei Plugins mit zwei Namensräumen zerfallen oder selbst ein Hilfsprogramm starten (und
  Abbruch, Prozessbaum, Logs und Grenzen neu lösen); Wege ohne Kern wären auch eine Bibliothek über C (cgo, erschwert
  das Bauen für Windows) oder WebAssembly mit `wazero` (nicht jede Bibliothek läuft dort). Vorschlag: `parts` als
  Alternative zu `executable` in `<name>.plugin.yaml`, je Teil `name` und `executable` (wie heute je Betriebssystem),
  ein Namensraum, eine Version und ein `requires` für das ganze Plugin:
  - Runnel fragt jeden Teil mit `describe` und führt die Typen zusammen; meldet ein Typ in zwei Teilen, wird das
    Plugin nicht geladen (Meldung nennt beide Teile). Connection-Typen meldet nur ein Teil; den Wert löst Runnel
    selbst auf und gibt ihn jedem Teil, der ihn braucht.
  - Aufrufe gehen an den Teil, der den Typ gemeldet hat; ein Teil startet erst, wenn ein Lauf einen seiner Typen
    braucht. Protokoll und SDKs bleiben gleich: Jeder Teil ist ein normales Plugin-Programm.
  - Freigabe unverändert (der Hash über den Ordner deckt alle Programme ab); Logs und Fehlermeldungen nennen den Teil;
    `runnel plugins` und die Plugin-Ansicht im Editor zeigen die Teile (Oberfläche erst mit Mockup).
  - Additiv, nach 1.0 möglich (ADR 0029); braucht einen Nachtrag zu ADR 0019 und ADR 0032 bzw. eine ADR.
  - Kosten für das Plugin: zwei Toolchains in der CI, zwei Programme je Release (unter Windows zweimal Virenscanner
    und später Signatur). Für P13 zuerst prüfen, ob Rust allein reicht (`lopdf` statt `pdfcpu`).
- **Kern-Bausteine in Plugins nutzen** (Idee, noch kein Beschluss): Viele Plugins wären vorkonfigurierte Kern-Bausteine
  mit etwas Zusatzlogik (z. B. `plugin-msgraph` um `http.request`). Heute geht das nicht; ein Plugin muss HTTP,
  Anmeldung und Paginierung selbst mitbringen. Wege:
  - **A. Zusammengesetzte Bausteine** ohne Code (gewählt, [ADR 0034](adr/0034-zusammengesetzte-bausteine.md)): Ein
    Plugin bringt YAML-Bausteine (`<name>.action.yaml`, `<name>.transform.yaml`) mit, lesbar im Editor; `executable`
    wird optional. Plugins übernehmen damit die Aufgabe der früher geplanten Bibliotheken. Konzept:
    [ZUSAMMENGESETZTE-BAUSTEINE.md](ZUSAMMENGESETZTE-BAUSTEINE.md). Pilot: P19
    `plugin-backup` (bis 2026-12-15 P16 `plugin-notify`), danach P10 `plugin-msgraph` als Fall mit YAML und Programm.
  - **B. Rückruf an den Host:** Methode wie `host.execute` im Protokoll, mit der ein Plugin eine Kern-Action ausführen
    lässt und `output` zurückbekommt; erlaubte Typen in `<name>.plugin.yaml` und bei der Freigabe angezeigt, Connections nur
    über den Namen (ohne Werte), Grenzen für Tiefe und Zeit, zunächst nur Actions. Neue Sicherheitsgrenze, braucht eine
    ADR; nach 1.0 additiv möglich, daher erst, wenn ein Plugin es braucht.
  - **C. Kern als Go-Bibliothek** (`pkg/`): nicht verfolgt – hilft nur Go-Plugins und koppelt die Versionen.
