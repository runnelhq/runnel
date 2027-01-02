# Changelog

Alle für Anwender sichtbaren Änderungen an Runnel. Aufbau und Regeln nach
[ADR 0029](docs/adr/0029-stabilitaet-versionen.md): Versionen nach SemVer, Zusagen ab `v1.0.0`; je Version die
Abschnitte **Neu**, **Behoben**, **Abgekündigt** (mit der Version, in der das Abgekündigte entfällt) und **Bruch** (nur
in Major-Versionen). Neue Einträge kommen mit dem PR unter „Unveröffentlicht“; beim Release wird daraus die Version.

## Unveröffentlicht

### Neu

- **Runnel aktualisieren:** `runnel update` lädt die neueste Version, prüft sie mit `SHA256SUMS`, fragt nach und tauscht das
  Programm. `--version` nimmt eine bestimmte Version, `--from` ein Archiv vom Datenträger, `--prerelease` auch
  Vorabversionen; `--rollback` kehrt zum vorigen Programm zurück. Windows-Dienste, die dieses Programm starten, hält der Befehl an und
  startet sie neu; läuft einer mit der neuen Version nicht, kommt die alte von selbst zurück, mit Run-Historie und Zustand in
  ihrem Format.
- `runnel version --json` nennt unter `formats` die Versionen der Dateiformate von Run-Historie und Zustand.
- **Nach einer neuen Version sehen:** `runnel update --check` nennt die installierte und die neueste Version und ändert
  nichts. Exit-Code 4 heißt, dass es eine neuere gibt. Runnel sucht nie von selbst.
- **Herkunft ohne Internet prüfen:** Jedes Release enthält die signierte Herkunftsbestätigung der Archive als Datei
  `runnel_<version>.sigstore.json`. Wie man damit prüft, steht in der README unter „Herkunft prüfen“.

### Behoben

- **Zertifikat der HTTP-Trigger:** Ging die Uhr des Rechners beim ersten Start vor, blieb das selbst erzeugte
  Zertifikat auch nach dem Stellen der Uhr in Gebrauch, obwohl es noch nicht galt. Jetzt wird es neu erzeugt.
- **Plugins im Editor:** „Used by“ und die Anzahl je Typ zählen auch Schritte in zusammengesetzten Actions des Projekts.
  Konnten in einem großen Projekt nicht alle Dateien durchsucht werden, steht das jetzt dabei.
- **`runnel run` mit einer Pipeline, die sich selbst aufruft:** Außerhalb des Projektordners gestartet, nannte die Meldung
  den Aufruf doppelt. Jetzt ist sie dieselbe wie im Editor.
- **„Insert“ in der Reference:** Ein Feld kommt auch in Blöcken, die in einer Zeile stehen (`auth: { type: … }`), und in
  anders eingerückten Dateien an die richtige Stelle. Lässt sich die Datei nicht lesen, steht das dabei.

## v1.2.0 – 2027-01-01

Runnel 1.2 holt Mails ab und startet Läufe für neue Mails, liest REST-APIs in Pipelines, merkt sich Werte zwischen
Läufen und arbeitet mit MySQL und MariaDB. Dazu kommen Werte des Rechners für die Überwachung und ein einheitlicher,
ruhigerer Editor. Dieser Abschnitt fasst alles seit `v1.1.0` zusammen; die Einzelheiten stehen unter `v1.2.0-rc.1`.

### Neu

- **Mails abholen:** `mail.list`, `mail.read`, `mail.save-attachments`, `mail.mark` und `mail.move` arbeiten mit einem
  Postfach über IMAP oder Microsoft 365. Der Trigger „Mailbox“ startet einen Lauf für jede neue Mail und legt sie danach
  ab, z. B. für Rechnungen im Anhang.
- **Werte zwischen Läufen merken:** `core.set-state` und `core.get-state` halten z. B. fest, bis wohin Daten geladen
  sind, so dass der nächste Lauf nur Neues holt. Ein Wert gilt erst nach einem erfolgreichen Lauf. Ansehen und ändern
  lassen sie sich im Editor unter „State“ und mit `runnel state`.
- **REST-APIs in Pipelines:** `http.input` liest eine API Seite für Seite als Datensätze, `http.lookup` ergänzt jeden
  Datensatz um Werte aus einer API.
- **MySQL und MariaDB:** Alle `db.*`-Bausteine arbeiten mit der neuen Connection `mysql`.
- **Rechner überwachen:** `system.disk`, `system.cpu`, `system.memory` und `system.info` liefern freien Platz,
  Auslastung, Arbeitsspeicher und Angaben zum Rechner.
- **Dateiaustausch ohne Server entwickeln:** Mit der Connection `local` arbeiten die `transfer.*`-Actions in einem Ordner.
- **Teile eines Textes lesen:** `matchRegex` und `matchAllRegex` holen z. B. eine Rechnungsnummer aus einem Dateinamen.
- **Notizen auf dem Canvas:** Erklärungen mit Markdown und Links stehen neben den Schritten.
- **Windows-Dienst im Editor:** Die Statusleiste zeigt, ob der Dienst des Projekts läuft, und warnt vor doppelten
  Triggern. `project.yaml` zeigt den passenden Befehl zum Einrichten.
- **Editor wie aus einem Guss:** einheitliche Felder, Listen, Tabellen und Dialoge, dazu eine ruhigere Kopfleiste.
- **Schnellerer Start** bei Projektordnern mit vielen Dateien.

### Behoben

- **Sicherheit, Startwerte in den Executors:** Ein Wert von außen, z. B. aus einem HTTP-Trigger, konnte in `params` von
  `core.pipeline-executor` und `core.workflow-executor` als Ausdruck ausgewertet werden. Betroffen ist v1.1.0; wer dort
  Startwerte mit `${NAME}` einsetzt, sollte aktualisieren.
- **Werte in SQL-Abfragen:** `null` in `params` kommt als `NULL` an statt als leerer Text, und Zahlen aus Ausdrücken
  führen nicht mehr zu einem Fehler.
- **SQL, Programme und Skripte in zusammengesetzten Actions:** Ein `{{ … }}` darin ist jetzt ein Fehler, statt wörtlich
  übergeben zu werden.
- **Fehlende Ordner:** `csv.output`, `json.output`, `excel.output` und `xml.output` legen sie an.
- **`http.request`** lässt kodierte Schrägstriche in Adressen unverändert, z. B. für GitLab.
- **Windows-Dienst abfragen** geht ohne Administratorrechte.
- Weitere Korrekturen, vor allem im Editor, siehe `v1.2.0-rc.1`.

### Umstieg von 1.1

Projekte aus 1.1 laufen ohne Änderung weiter, außer in diesen Fällen:

- **`null` in `params` der `db.*`-Bausteine** ist jetzt `NULL` statt eines leeren Texts. Abfragen wie `ort = @ort`
  finden mit einem fehlenden Wert keine Zeile; für den leeren Text schreibt man `{{ … ?? '' }}`.
- **`{{ … }}` in SQL, im `program` von `shell.run` oder in PowerShell-Skripten zusammengesetzter Actions** ist ein
  Fehler. `runnel validate` zeigt die Stellen; Werte gehören in `params` bzw. `args`.
- **Der Namensraum `system`** gehört Runnel. Ein eigenes Plugin mit diesem Namensraum braucht einen anderen.

Wer neue Funktionen nutzt, trägt in `project.yaml` `requires: ">=1.2"` ein; ältere Versionen lehnen das Projekt dann mit
einer klaren Meldung ab.

### Nicht gegen echte Gegenstellen getestet

Postfächer in Microsoft 365 und die Anmeldung mit OAuth 2.0 über `imap` sind nur gegen nachgebildete Server geprüft.

## v1.2.0-rc.1 – 2027-01-01

Erster Release Candidate für 1.2; fasst alles seit `v1.1.0` zusammen, auch `v1.2.0-alpha.1` bis `v1.2.0-alpha.4`, die
keinen eigenen Abschnitt hatten. Neu gegenüber `v1.2.0-alpha.4` sind zwei Korrekturen: `csv.output`, `json.output`,
`excel.output` und `xml.output` legen fehlende Ordner an, und eine zweite Notiz auf dem Canvas überschreibt nicht mehr
die erste, wenn diese noch gespeichert wird. Nicht gegen ein echtes Postfach getestet sind Microsoft 365 und die
Anmeldung mit OAuth 2.0 über `imap`. Ab diesem Stand prüft der Vertragstest jede Änderung gegen diese Version (ADR 0029).

### Neu

- **MySQL und MariaDB:** Der Connection-Typ `mysql` verbindet alle `db.*`-Bausteine mit MySQL (ab 8.0) und MariaDB (ab
  10.11), mit TLS und geprüftem Zertifikat als Standard. `db.upsert` ändert nur Zeilen mit den angegebenen `keys` und
  verlangt dafür einen eindeutigen Index. Zu beachten: `BOOLEAN` ist in MySQL eine Zahl (`1` oder `0`), und Zeiten
  gelten als UTC, auch die von `NOW()`.
- **REST-APIs in Pipelines:** `http.input` liest die Objekte einer API als Datensätze, bei Bedarf Seite für Seite mit
  `paginate`. Es ist immer nur eine Seite im Speicher. Anmeldung über eine Connection (`http` oder `m365`), Felder und
  Typen wie bei `json.input`, auch mit „Detect fields“. `http.lookup` ergänzt jeden Datensatz um Werte aus einer API,
  mit einer Anfrage je Datensatz: mehrere gleichzeitig, die Reihenfolge bleibt, mit Zwischenspeicher, Wiederholungen und
  einer Grenze für Anfragen je Sekunde.
- **Connection `imap`:** Ein Postfach zum Lesen von Mails, mit Passwort oder OAuth 2.0 (Office 365), über TLS oder
  STARTTLS, auch mit eigenem Zertifikat (`fingerprint`). „Test connection“ meldet sich an und öffnet den Posteingang nur
  lesend.
- **Mails auflisten:** `mail.list` listet die Mails eines Ordners über eine `imap`-Connection, älteste zuerst, mit
  Absender, Betreff, Empfängern, Eingang und Anhängen. Filter gibt es nach gelesen/ungelesen, Absender, Betreff, Eingang
  und Namen der Anhänge. Die Mails bleiben ungelesen.
- **Anhänge speichern:** `mail.save-attachments` speichert die Anhänge einer Mail aus `mail.list` in einen Ordner, mit
  Muster für die Namen (`*.pdf`) und Grenze je Datei (`maxSize`, Standard 25 MB). Mit `ifExists: rename` wird aus einer
  zweiten `Rechnung.pdf` `Rechnung (2).pdf`. Bilder aus dem Text, etwa Logos in Signaturen, kommen nur mit
  `inline: true` dazu.
- **Mails markieren und verschieben:** `mail.mark` setzt oder entfernt „gelesen“ und die Kennzeichnung, `mail.move`
  verschiebt Mails in einen vorhandenen Ordner und gibt ihre neuen IDs aus. Fehlt eine der Mails, bleibt alles, wie es
  ist. Beispiel: `examples/mail/workflows/fetch-invoices.workflow.yaml` speichert PDF-Anhänge und verschiebt die
  erledigten Mails.
- **Mails lesen:** `mail.read` gibt den Inhalt einer Mail als `text` und als `html` aus, dazu Absender, Betreff und die
  übrigen Angaben wie `mail.list`. Enthält die Mail nur HTML, entsteht `text` daraus, mit einer Zeile je Absatz und
  Tabellenzeile. Ältere Kodierungen wie Windows-1252 werden umgewandelt. Die Mail bleibt ungelesen.
- **Trigger für neue Mails:** Der Typ `mail` startet einen Workflow oder eine Pipeline für jede neue Mail in einem Ordner
  (`imap` oder Microsoft 365), mit Filtern nach Absender, Betreff und Anhängen. Nach einem erfolgreichen Lauf verschiebt er
  die Mail nach `moveTo` oder markiert sie als gelesen. Scheitert der Lauf, versucht er es nach `retry` erneut und legt sie
  zuletzt nach `failedTo`. Absender, Betreff, ID und Anhänge stehen als `trigger.mail` in Ausdrücken bereit. Im Editor
  gibt es dafür die Karte „Mailbox“, auch beim Anlegen eines Triggers. Beispiel: `examples/mail/triggers/invoice-mail.trigger.yaml`.
- **Postfächer in Microsoft 365:** `mail.list`, `mail.read`, `mail.save-attachments`, `mail.mark` und `mail.move` gehen auch mit einer
  `m365`-Connection über Microsoft Graph, ohne IMAP. Das Postfach steht im neuen Feld `mailbox`, auch ein freigegebenes.
  Die App braucht `Mail.Read`, zum Markieren und Verschieben `Mail.ReadWrite`. Links auf Dateien in der Cloud lädt Runnel
  nicht, das Log nennt sie. Ohne echtes Microsoft-365-Postfach getestet.
- **Werte zwischen Läufen merken:** `core.set-state` merkt einen Wert, z. B. bis zu welchem Zeitpunkt Bestellungen
  geladen sind, und `core.get-state` liest ihn im nächsten Lauf. So lädt ein Workflow nur, was neu ist. Mit der Liste
  `values` lesen und setzen beide Actions mehrere Werte in einem Schritt. Der neue Wert
  gilt erst, wenn der ganze Lauf erfolgreich war, und je Environment getrennt. Tests ändern nichts, ebenso
  `runnel run` mit `--no-state`. Läufe aus dem Editor lesen die Werte nur; im Run-Dialog lässt sich unter „State“
  einstellen, dass ein Lauf sie auch speichert oder mit leerem Stand beginnt. Die Auswahl gilt je Datei und steht neben
  „Run“, solange sie vom Standard abweicht.
- **Gemerkte Werte ansehen und ändern:** `runnel state` zeigt die Werte aus `core.set-state` (`list`, `get`), ändert und
  löscht sie (`set`, `delete`) und überträgt sie in ein verschobenes Projekt oder auf einen anderen Rechner (`export`,
  `import`). Setzt man einen Zeitpunkt zurück, lädt der nächste Lauf von dort an neu.
  Im Editor zeigt der Knopf „State“ neben „Runs“ sie an; dort lassen sie sich auch ändern und löschen. Zu jedem
  Schlüssel steht, welche Schritte ihn setzen und lesen, mit Hinweis, wenn mehrere Dateien ihn setzen oder keine. Das Feld
  `key` schlägt vorhandene Schlüssel vor.
- **Dateiaustausch ohne Server entwickeln:** Der Connection-Typ `local` („Local folder“) lässt alle `transfer.*`-Actions
  mit einem Ordner arbeiten, als wäre er ein Server. Zusammen mit einer Variable je Environment läuft derselbe Workflow
  in der Entwicklung gegen den Ordner und in der Produktion gegen SFTP oder SMB. Kein Pfad führt aus dem Ordner hinaus.
  Anmeldung, Rechte und Eigenheiten eines Servers bildet der Typ nicht nach. Beispiel:
  `examples/transfer/workflows/handover.workflow.yaml`.
- **Rechner überwachen:** `system.disk` misst den freien Platz eines Laufwerks, eines Ordners oder einer Freigabe, ohne
  `path` den aller lokalen Laufwerke. `system.cpu` misst die Auslastung über einige Sekunden (`duration`, Standard 5 s),
  `system.memory` den Arbeitsspeicher. `system.info` nennt Rechnername, Betriebssystem, Konto des Laufs und den letzten
  Start. Grenzwerte prüft der Workflow. Beispiel: `examples/monitoring` prüft alle 15 Minuten und meldet nur, wenn sich
  etwas geändert hat. Der Namensraum `system` ist jetzt reserviert, ein eigenes Plugin kann ihn nicht mehr benutzen.
- **Einheitliche Bedienelemente im Editor:** Die Auswahl im Run-Dialog hat eine eigene Liste, die in jedem Browser
  gleich aussieht, ab acht Einträgen mit Suche. Tooltips der Dateileiste zeigen das Kürzel und erscheinen auch mit der
  Tastatur. Die Formulare von Connections, Triggern, Environments und `project.yaml` haben denselben Kopf und ein
  Feld für die Beschreibung; ihre Auswahllisten zeigen den Ordner rechts neben dem Namen. Das Eigenschaften-Panel
  nutzt dieselben Felder, Knöpfe und Kapitel, ebenso Kopf, Explorer, Palette, Tabs, Dateileiste und Canvas.
  Tabellen in Läufen, State, Problemen, Daten, Tests, Vorschau, Secrets und Plugins haben denselben Kopf und dieselbe Zeilenhöhe;
  eine leere Liste sagt, was fehlt und was man tun kann. Auch Dialoge, Suche, Hilfe, Vorlagen und die Startseite nutzen
  dieselben Knöpfe und Felder; Dateien in der Suche und Variablen in der Referenz klappt man mit der Tastatur auf.
- **Teile eines Textes lesen:** `matchRegex(text, pattern)` liefert den ersten Treffer eines regulären Ausdrucks mit seinen
  Gruppen, z. B. die Rechnungsnummer aus einem Dateinamen: `` {{ matchRegex(name, `^RE-(?P<nr>\d+)`)?.nr }} ``.
  `matchAllRegex` liefert alle Treffer als Liste, höchstens 10.000.
- **Notizen auf dem Canvas:** Erklärungen stehen jetzt neben den Schritten, in Workflows, Pipelines und zusammengesetzten
  Actions: mit der Taste N, dem Knopf neben dem Zoom oder dem Menü der freien Fläche. Der Text ist Markdown mit Links
  auf Dateien des Projekts, dazu gibt es die Aussehen „Info“ und „Warning“. Notizen liegen hinter den Schritten und
  können sie auch einrahmen. Sie stehen als `notes` in der Datei und haben keinen Einfluss auf den Lauf.
- **Schnellerer Start bei vielen Dateien im Projektordner:** Ein Lauf liest den Projektordner nur noch einmal, auch wenn er
  andere Workflows und Pipelines aufruft. Bei 10.000 Dateien dauert ein kleiner Lauf rund 8 statt 22 ms. Die Hilfe
  von `file.copy`, `file.move`, `archive.create`, `transfer.download`, `mail.save-attachments` und der
  Ordner-Überwachung sagt jetzt, dass wachsende Archive außerhalb des Projektordners liegen sollten.
- **Windows-Dienst im Editor:** Die Statusleiste zeigt, ob ein Dienst das geöffnete Projekt ausführt und ob er läuft. Ein
  Klick nennt Konto, Environment, Port und Log-Datei und den Befehl zum Starten oder Stoppen. Der Editor warnt, wenn
  niemand die Trigger startet oder wenn Dienst und Editor sie doppelt starten. In `project.yaml` wählt man
  Environment, Konto, Start und weitere Optionen und bekommt den passenden Befehl zum Einrichten. Der Editor braucht
  dafür keine Administratorrechte; die Befehle führt man selbst aus.
- **Ruhigere Kopfleiste im Editor:** „Runs“ und „State“ stehen ohne Rahmen neben den Schaltern der Panels. Theme,
  „Keyboard shortcuts“ und „Maximize canvas“ sind im Menü „⋯“; alle Tastenkürzel bleiben. Der Ordner des Projekts steht
  im Tooltip am Namen und lässt sich mit „Copy project path“ kopieren.

### Behoben

- **`csv.output`, `json.output`, `excel.output` und `xml.output`** legen fehlende Ordner im Pfad jetzt an, wie die
  Datei-Actions (z. B. `file.write`). Bisher scheiterte die Pipeline, bei Excel erst nach dem letzten Datensatz.
- **`null` in `params` von `db.query`, `db.execute` und `db.table-input`** kommt jetzt als `NULL` in der Datenbank an,
  bisher als leerer Text. Ein Vergleich wie `ort = @ort` trifft damit keine Zeile mehr, wenn der Wert fehlt. Wer den
  leeren Text braucht, schreibt `{{ … ?? '' }}`. Betroffen sind alle bisherigen Versionen.
- **SQL, Programme und Skripte in zusammengesetzten Actions:** Ein `{{ … }}` in `sql`, im `program` von `shell.run` oder
  in einem PowerShell-Skript meldete Runnel dort nicht und übergab es wörtlich, so dass eine Abfrage still ein falsches
  Ergebnis liefern konnte. Jetzt ist es wie in Workflows ein Fehler; Werte gehören in `params` bzw. `args`.
- **SQL- und PowerShell-Felder im Editor** schlagen keine Ausdrücke mehr vor, die dort nicht erlaubt sind.
- **`db.query` und `db.execute`, Zahlen in `params`:** Eine Zahl oder `true`/`false` aus einem Ausdruck, z. B.
  `id: "{{ results.orders.output.value }}"`, führte zum Fehler `expected text, got number`. Solche Werte und Zahlen ohne
  Anführungszeichen in der Datei sind jetzt erlaubt; Texte werden wie bisher übergeben. Betroffen ist v1.1.0.
- **Sicherheit, Startwerte in den Executors:** Ein beim Start übergebener Wert, der mit `${NAME}` in `params` von
  `core.pipeline-executor` oder `core.workflow-executor` steht, wurde als Ausdruck ausgewertet, wenn er `{{ … }}`
  enthielt. Über einen HTTP-Trigger konnte ein Aufrufer so Variablen und Umgebungsvariablen in den Lauf holen. Solche
  Werte bleiben jetzt Text, wie überall sonst; innerhalb von `{{ … }}` sind nur Zahlen und `true`/`false` möglich, für
  andere Werte `params.NAME`. Betroffen ist v1.1.0.
- **`http.request` mit Connection:** Ein kodierter Schrägstrich in `url` (`projects/gruppe%2Fname`, z. B. bei GitLab)
  bleibt kodiert. Bisher wurde daraus `/`, und die Anfrage ging an eine andere Adresse.
- **Name einer neuen Datei im Explorer:** Traf der Dateibaum während des Tippens ein, konnten Tastendrücke verloren gehen
  und die Datei bekam den vorgeschlagenen Namen, z. B. `new-workflow`.
- **Enter in Feldern mit Ausdrücken:** Drückte man direkt nach dem Tippen Enter, hängte der Editor manchmal ein
  Leerzeichen an den Wert, z. B. `"inbox "`. Jetzt übernimmt Enter den Wert unverändert.
- **Meldung bei Listenfunktionen:** Bekommt `map`, `filter`, `sum` oder eine andere Listenfunktion einen Wert, der keine
  Liste ist, steht das jetzt verständlich da, z. B. „expected a list, got a map“, mit dem Hinweis auf `.items` für das
  Ergebnis von `forEach`. Bisher kam eine interne Meldung („reflect: call of reflect.Value.Index …“).
- **„New → Trigger“ direkt nach dem Öffnen des Editors:** War der Dateibaum noch nicht geladen, blieb als Ziel der Workflow
  `main` stehen, auch wenn es ihn nicht gibt. Jetzt ist die Auswahl gesperrt, bis der Baum da ist.
- **Connection eines Schritts:** Solange der Editor die Connections noch lädt, steht hinter dem Namen nicht mehr kurz
  „(not found)“.
- **Offene Tabs nach dem Neuladen:** Ging beim Start des Editors eine Anfrage verloren, kamen die offenen Tabs nicht zurück
  oder wurden nicht gemerkt. Jetzt fragt der Editor nach.
- **„Copy path“ direkt nach dem Öffnen des Editors:** War das Projekt noch nicht geladen, kam nur der Pfad im Projekt in
  die Zwischenablage. Jetzt ist der Knopf bis dahin gesperrt.
- **Windows-Dienst abfragen ohne Administratorrechte:** `runnel service status` und `runnel health --service-name`
  funktionieren jetzt in jeder Konsole. Bisher meldeten sie „access denied“, obwohl sie nur lesen.

### Umstieg von 1.1

Projekte aus 1.1 laufen ohne Änderung weiter, außer in diesen Fällen:

- **`null` in `params` der `db.*`-Bausteine** ist jetzt `NULL` statt eines leeren Texts. Abfragen wie `ort = @ort`
  finden mit einem fehlenden Wert keine Zeile; für den leeren Text schreibt man `{{ … ?? '' }}`.
- **`{{ … }}` in SQL, im `program` von `shell.run` oder in PowerShell-Skripten zusammengesetzter Actions** ist ein
  Fehler. `runnel validate` zeigt die Stellen.
- **Der Namensraum `system`** gehört Runnel. Ein eigenes Plugin mit diesem Namensraum braucht einen anderen.

## v1.1.0 – 2026-12-28

Runnel 1.1 bringt Tests für Workflows und Pipelines, eigene Actions aus Bausteinen, Pipelines, die andere Pipelines und
Workflows aufrufen, Vorlagen und neue Speicher für den Dateiaustausch. Dazu kommen viele Korrekturen, einige davon gegen
stille Datenfehler. Dieser Abschnitt fasst alles seit `v1.0.0` zusammen; die Einzelheiten stehen unter
`v1.1.0-rc.2` und `v1.1.0-rc.3`.

### Neu

- **Tests:** `runnel test` führt Testdateien `<name>.test.yaml` aus. Pipelines lesen Testdaten statt ihrer Quellen und
  schreiben nichts; bei Workflows ersetzen Mocks einzelne Schritte. Im Editor zeigt ein Test die erwarteten und
  erhaltenen Datensätze nebeneinander und übernimmt sie auf Wunsch als neue Erwartung.
- **Eigene Actions aus Bausteinen:** Wiederkehrende Schritte werden mit „Save as building block…“ zu einer Action
  `project.<name>` mit eigenen Feldern und Ergebnissen, in der Palette wie eine eingebaute. Auch Plugins können solche
  Bausteine mitbringen, ganz ohne Programm.
- **Pipelines aus Pipelines:** `core.run-pipeline` gibt Datensätze durch eine andere Pipeline;
  `core.pipeline-executor` und `core.workflow-executor` führen eine Pipeline oder einen Workflow je Datensatz oder
  Gruppe aus.
- **Neu aus Vorlage:** Der Editor legt fertige Workflows und Pipelines aus einem Katalog an, mit Vorschau und den
  nächsten Schritten.
- **Dateiaustausch:** Die `transfer.*`-Actions arbeiten auch mit S3-kompatiblen Speichern, WebDAV (z. B. Nextcloud) und
  Windows-Freigaben mit eigener Anmeldung (SMB).
- **Microsoft 365:** `mail.send` sendet über Microsoft Graph, wenn SMTP im Tenant abgeschaltet ist, und `http.request`
  fragt Graph mit derselben Connection ab.
- **Trigger nach einem anderen Lauf:** Der Typ `after` startet einen Workflow oder eine Pipeline, wenn ein anderer Lauf
  endet, je nach Status.
- **Benannte Werte:** `core.set` rechnet Werte einmal aus und gibt sie mit Namen und Typ weiter.
- **Connection je Environment:** Eine Variable wählt die Connection, z. B. FTP im Test und SMB in der Produktion. Der
  Editor bietet sie zur Auswahl an, und `runnel validate` prüft jedes Environment.
- **Editor:** übersichtlicherer Dialog „New connection“, Typ und Herkunft der Felder beim Zeigen auf `record`, Pfade aus
  „Try it“ einfügen, einheitliche Menüs und Dialoge, die sich mit der Tastatur bedienen lassen.
- **Betrieb:** Runnel warnt, bevor ein Projektordner zu viele Dateien für einen Lauf enthält.

### Behoben

- **Falsche Werte in verzweigten Pipelines:** Überschrieb ein Zweig ein vorhandenes Feld, konnten die geänderten Werte
  auch in den anderen Zweigen ankommen. Das betraf alle Versionen seit 1.0.0.
- **Dateien bei `transfer.move` und `transfer.upload`:** Mit `ifExists: replace` konnte die einzige Kopie verloren gehen,
  wenn Quelle und Ziel dieselbe Datei waren.
- **Trigger:** Nach einem behobenen Fehler laufen sie von selbst weiter, und Datei-Trigger verarbeiten vorhandene Dateien
  nicht noch einmal.
- **SFTP:** Uploads zu entfernten Servern sind viel schneller, und ein Server, der nicht mehr antwortet, hält keinen Lauf
  mehr fest.
- **Angelegte Secrets stehen zur Auswahl:** Die Auswahl an einem Secret-Feld, z. B. dem Passwort einer Connection, zeigte
  nur Secrets, die im Projekt schon irgendwo verwendet wurden. Jetzt bietet sie auch die an, die bisher nur in einem
  Environment, in `project.yaml` oder im lokalen Secret-Store angelegt sind (neu seit `v1.1.0-rc.3`).
- Viele weitere Korrekturen in Editor, Plugins, Windows-Dienst und Run-Historie, siehe `v1.1.0-rc.2` und `v1.1.0-rc.3`.

### Umstieg von 1.0

Projekte aus 1.0 laufen ohne Änderung weiter. In diesen Fällen verhält sich 1.1 durch eine Korrektur anders:

- **Zahlen in falscher Schreibweise sind ein Fehler:** Mit einem Format wie `#.##0,00` las 1.0 `1234.56` still als
  123456. Jetzt geht ein solcher Wert an den Fehler-Link oder hält die Pipeline an. Enthalten die Dateien Werte mit
  Punkt, passt das Format `0.00`.
- **SQLite-Dateien in Ordnern mit `#`, `?` oder `%`:** 1.0 schrieb in eine Datei mit abgeschnittenem Namen, z. B. `C`
  statt `C#/app.db`. Wer eine solche Connection nutzt, benennt die Datei um. Die Run-Historie eines Projekts in einem
  solchen Ordner beginnt neu.
- **Zahlen in Objekten und Listen** stehen in JSON als Zahl statt als Text (`19.99` statt `"19.99"`), z. B. in
  `json.output` und `http.response`.

Wer neue Funktionen nutzt, trägt in `project.yaml` `requires: ">=1.1"` ein; ältere Versionen lehnen das Projekt dann mit
einer klaren Meldung ab.

## v1.1.0-rc.3 – 2026-12-28

Dritter Release Candidate für 1.1; enthält gegenüber `v1.1.0-rc.2` nur Fehlerbehebungen und aktualisierte Bibliotheken.
Alles Neue in 1.1 steht unter `v1.1.0-rc.2`.

### Behoben

- **Fehlende Einträge bei `http.request` mit Seiten:** Mit `paginate` und `style: cursor` hörte das Lesen an einer leeren
  Seite auf, auch wenn die API noch eine nächste nannte; die übrigen Einträge fehlten ohne Fehlermeldung. Jetzt endet es
  erst, wenn kein neuer Cursor mehr kommt.
- **Abschnitte in Formularen lassen sich einklappen:** In den Formularen von Connections, Triggern, Environments und
  `project.yaml` reagierte das Dreieck nur bei wenigen Abschnitten. Jetzt klappt jeder ein und aus; tritt in einem
  eingeklappten ein Problem auf, öffnet er sich. Ebenso die Gruppen im Bereich „Reference“ und „Actions“ bzw.
  „Transforms“ in den Details eines Laufs.
- **Suche im Projekt kurz doppelt:** Beim Öffnen einer Datei bei geöffneter Suche erschien die Suche unten für einen
  Moment zweimal.
- **Markdown-Dokumente mit präpariertem Inhalt:** Ein Dokument mit bestimmten HTML-Tags oder Adressen konnte die Anzeige
  im Editor sehr lange blockieren. Behoben mit `markdown-it` 15.1.1.

## v1.1.0-rc.2 – 2026-12-25

Zweiter Release Candidate für 1.1; fasst alles seit `v1.0.0` (2026-12-13) zusammen, auch `v1.1.0-alpha.1` bis
`v1.1.0-alpha.6` und `v1.1.0-rc.1`, die keinen eigenen Abschnitt hatten. Neu gegenüber `v1.1.0-rc.1` sind die Connection
je Environment (#919, #922), das Einfügen von Pfaden aus „Try it“ (#917) und zwei Korrekturen: der mögliche Absturz unter
Windows bei ungültigem YAML (#799) und Dateien mit einzelnen Wagenrückläufen im Editor. Ab diesem Stand prüft der
Vertragstest jede Änderung gegen diese Version (ADR 0029).

### Neu

- **Connection je Environment im Editor wählen:** Das Feld „Connection“ bietet auch Variablen an, die je Environment eine
  passende Connection nennen, z. B. `${PARTNER}` mit FTP im Test und SMB in der Produktion. Darunter steht für jedes
  Environment, welche Connection gilt und ob sie fehlt oder nicht passt; ein Klick öffnet die Variable (#922).
- **Connection je Environment geprüft:** Wählt eine Variable die Connection (`connection: ${PARTNER}`, z. B. FTP im Test
  und SMB in der Produktion), prüfen `runnel validate` und der Editor sie jetzt für jedes Environment. Tippfehler und
  unpassende Typen fallen vor dem Lauf auf, und „Problems“ nennt auch die fehlenden Secrets dieser Connections (#919).
- **Pfade aus „Try it“ einfügen:** Im großen Ausdruckseditor fügt ein Klick auf einen Wert der Testdaten seinen Pfad am
  Cursor ein, wie bei den Funktionen rechts, z. B. `results.fetch.output.items[0].name`; außerhalb eines Ausdrucks mit
  `{{ }}`. Listen und Objekte klappen beim Klick weiter auf; „Insert“ in ihrer Zeile fügt sie ein (#917).
- **Warnung vor zu vielen Dateien im Projektordner:** Ab 100.000 Dateien und Ordnern startet kein Lauf mehr, etwa wenn
  ein Archiv im Projektordner wächst. Ab 50.000 warnen jetzt `runnel validate`, das Server-Log (einmal am Tag) und
  `runnel health` bzw. `/health` (Prüfung `folder`, `degraded`) und nennen den größten Ordner (#912).
- **Reihenfolge der Datensätze zugesagt:** Auf einem Weg ohne zusammengeführte Links und ohne `copies` bleiben die
  Datensätze einer Pipeline in ihrer Reihenfolge, auch in jedem Zweig nach einer Verzweigung. So war es schon bisher;
  jetzt ist es dokumentiert und durch einen Test abgesichert.
- **`record` im Editor:** Beim Zeigen auf `record.<name>` nennt der Editor Typ und Herkunft des Felds (z. B.
  „record.amount: float – from rows“). `record` ist nur dort hervorgehoben und wird nur dort vorgeschlagen, wo
  Datensätze ankommen; im Pfad der Ausgabe-Transforms und in `core.constant`, die einmal je Lauf ausgewertet werden,
  nicht mehr (#499).
- **Benannte Werte mit `core.set`:** Die Action rechnet Werte einmal aus und gibt sie den folgenden Actions mit Namen
  und Typ (`string`, `int`, `decimal`, `float`, `bool`, `date`, `datetime`, `json`) als
  `{{ results.<id>.output.<name> }}`. Der Wert eines Eintrags darf die Werte darüber nutzen
  (`{{ addDays(values.from, 30) }}`). Passt ein Wert nicht zu seinem Typ, scheitert die Action mit Name und Wert.
  `runnel validate` meldet Verweise auf Werte darunter und unbekannte Namen in `results.<id>.output.<name>` an der
  Zeile, mit Vorschlag. Das Beispiel `monthly-report` zeigt den Zeitraum eines Monatsberichts (#850). Im Editor schlägt das Feld eines Werts nach
  `values.` die Werte darüber vor, andere Felder nach `results.<id>.output.` die Namen; beim Zeigen erscheint der Typ
  (#851).
- **Workflow-Executor:** Der Transform `core.workflow-executor` führt einen Workflow des Projekts je Datensatz oder
  Gruppe aus (`groupBy` wie beim Pipeline-Executor), mit Parametern aus dem ersten Datensatz der Gruppe. Die Outputs
  eines erfolgreichen Laufs gehen als ein Datensatz an den Transform unter `outputs`, ein Datensatz je Lauf an den
  unter `results`, die Datensätze an die übrigen Daten-Links und gescheiterte Läufe auf den Fehler-Link. Ein Workflow,
  der sich über eine Pipeline selbst aufriefe, ist schon vor dem Lauf ein Fehler. Das Beispiel `customer-checks` zeigt
  ihn (#846). Im Editor wie der Pipeline-Executor: der Workflow als Auswahl mit „Open“ und als Chip über dem Knoten,
  „Group“, unter „Outputs“ `results` und `outputs`, die Ausgänge auf den Links und im Link-Menü (`O` für `outputs`) mit
  den Feldern der Outputs am Link (#847).
- **Mapping: eine Pipeline als Schritt einer anderen:** Der Transform `core.run-pipeline` gibt die Datensätze durch
  eine andere Pipeline des Projekts, die sie mit `core.from-result` empfängt und mit `core.to-result` zurückgibt, als
  Strom mit Backpressure und ohne Grenze `maxRecords`. `input` und `output` benennen Felder am Ein- und Ausgang um,
  jedes an seinem Platz; `params` gibt Parameter mit. `runnel validate` und der Editor prüfen die Felder durch die
  Pipeline hindurch, dazu Parameter, genau ein `core.from-result`, Selbstaufrufe und höchstens 10 Ebenen. Das Log der
  Pipeline steht beim Transform mit `<pipeline>/<transform>: ` davor. `core.from-result` und `core.to-result` heißen
  im Katalog „Records from Caller“ und „Records to Caller“ (#480).
- **Mapping im Editor:** Ein `core.run-pipeline` zeigt seine Pipeline als Chip über dem Knoten; das Symbol im Knoten,
  ein Doppelklick, F12 und „Open pipeline“ im Kontextmenü öffnen sie. Das Panel wählt die Pipeline aus denen des
  Projekts, zeigt die Umbenennungen als Tabellen „Fields in“ und „Fields out“ mit Pfeil (für `output` mit den Feldern
  an `core.to-result` der Pipeline als Vorschlag) und die ausgehenden Felder mit ihrer Herkunft. `/validate` liefert
  dafür je Mapping `mapped` in `schemas` (#821).
- **Zähler im Mapping:** Nach einem Lauf zeigt das Panel eines `core.run-pipeline` die Lauf-ID seiner Pipeline und
  unter „Inside <pipeline>“ die Zähler ihrer Transforms; „Open <pipeline> with these counts“ öffnet die Pipeline mit
  Status und Zählern dieses Laufs, einer Leiste mit dem Lauf des Aufrufers und „Close run“ und im Log nur ihren
  Zeilen. Ein Lauf liefert dafür je Mapping `mapping` in `actions` und im Ereignis `action.finished` (#822).
- **Aufrufer einer Pipeline:** Das Panel von `core.from-result` nennt unter „Callers“ die Mappings, die die Pipeline
  aufrufen (ein Klick öffnet die aufrufende Pipeline mit dem Mapping), und unter „Incoming fields“ die Felder, die
  eines davon nach seinen Umbenennungen übergibt; bei mehreren wählt eine Liste. Aus einem Mapping geöffnet, trägt der
  Tab „↳ <id>“ und eine Leiste führt zurück zum Mapping. Neuer Endpunkt `GET /api/v1/pipelines/callers` (#823).
- **Übersichtlicherer Dialog „New connection“:** Die Typen stehen nach Zweck gruppiert (Files, Databases, Web and
  mail, Plugins) in einer kompakten Liste mit Suche; rechts zeigt der gewählte Typ seine Beschreibung, die Felder, die
  die neue Datei vorbelegt, was „Test connection“ prüft, und die Hilfe (F1). Der Katalog (`GET /api/v1/catalog`,
  `runnel catalog --json`) nennt dafür je eingebautem Connection-Typ `group` und `note` (#808).
- **Eine Dateileiste für alle Dateien:** Jede Datei zeigt über ihrem Inhalt wie Workflows und Pipelines nur ihren
  Namen (Pfad im Tooltip) mit „Copy path“ als Symbol daneben, ohne Badge der Art. Tests und Trigger starten mit
  „▶ Run“ (F5) wie Workflows und Pipelines; aus „Run test“ und „Run target now“ wird „Run“ (#804).
- **Vorlagen aus dem Katalog (Server):** `runnel serve` liest auf Anfrage des Editors die Vorlagen und Lösungen aus
  dem Katalog `runnelhq/templates` (Tag `v1`) und gibt sie über `GET /api/v1/templates` und
  `GET /api/v1/templates/{id}` weiter: Dateien, Rezept, Variablen und Hauptdatei. Jede Datei wird gegen ihre SHA-256
  geprüft; Größen- und Zeitgrenzen, Weiterleitungen nur zum selben Host. Der Stand liegt neben der Run-Historie und
  wird höchstens einmal am Tag geprüft; ohne Netz gilt der zwischengespeicherte. `--templates-url` bzw.
  `RUNNEL_TEMPLATES_URL` stellt einen Spiegel ein (nur `https://`), `off` schaltet den Katalog ab. `POST /api/v1/templates/{id}`
  legt eine Vorlage mit einem Namen an: ganz oder gar nicht, ohne etwas zu überschreiben, fehlende Variablen werden in
  `project.yaml` ergänzt, Trigger sind aus; `GET` nennt dazu vorhandene Variablen und den Zustand der Secrets.
- **Neu aus Vorlage (Editor):** „From template…“ oben im Menü „New“ des Explorers öffnet den Katalog: Liste mit Suche
  und Arten, Vorschau mit Rezept, allen Dateien so, wie sie mit dem gewählten Namen geschrieben werden, und den neuen
  Variablen in `project.yaml`; daneben, was die Vorlage braucht (Variablen, Secrets mit ihrem Zustand je
  Environment, Connections, Trigger, die immer aus sind, und Schritte, die Programme starten). Der Name wird beim
  Tippen vom Server geprüft; vergebene Dateien und Namen stehen mit einem Vorschlag daneben. Nach „Create“ zeigt der
  Explorer den neuen Ordner und die Hauptdatei ist offen. Ohne Netz gelten die zwischengespeicherten Vorlagen mit
  Hinweis; ist der Katalog nicht erreichbar oder abgeschaltet, sagt der Dialog das (#758).
  Ein Projekt ohne Workflows und Pipelines bietet „New from template…“, „New workflow“ und „New pipeline“ an. Nach
  dem Anlegen steht das Rezept mit den angelegten Dateien und den nächsten Schritten neben dem Canvas; fehlende
  Secrets, die ein Lauf braucht, nennt der Tab „Problems“ mit „Set secret…“ (#759).
- **Objektspeicher S3:** Der neue Connection-Typ `s3` bringt alle `transfer.*`-Actions auf Buckets bei AWS und bei
  S3-kompatiblen Speichern wie MinIO, Cloudflare R2, Backblaze B2 oder Wasabi (`endpoint`, `region`, `bucket`,
  `pathStyle`, `accessKey`, `secretKey`, `insecure`, `timeout`). Ordner sind Präfixe der Namen: `transfer.mkdir`
  legt einen leeren Ordner als Objekt `<ordner>/` an, Hochladen legt keine Ordner an. Eine Datei erscheint erst
  vollständig, große in Teilen zu 16 MiB. `transfer.move` kopiert auf dem Speicher und löscht danach; das ist nicht
  atomar, ein Ordner höchstens mit 10 000 Objekten. Groß- und Kleinschreibung zählt, die Änderungszeit ist die des
  Hochladens. „Test connection“ listet höchstens ein Objekt des Buckets und schreibt nichts (#507).
- **WebDAV:** Der neue Connection-Typ `webdav` bringt alle `transfer.*`-Actions auf Ordner bei Nextcloud, ownCloud,
  Storage Boxen und anderen WebDAV-Servern (`url`, `user`, `password`, `timeout`). Pfade sind relativ zu `url`.
  Hochladen schreibt erst eine temporäre Datei und benennt sie dann um (`MOVE`); die Änderungszeit setzt der Server.
  `http://` gibt es nur für diesen Rechner, damit das Passwort nie unverschlüsselt reist; Weiterleitungen folgt Runnel
  nicht, die Meldung nennt die neue Adresse. „Test connection“ meldet sich an und listet den Ordner von `url`, ohne
  zu schreiben (#509).
- **Windows-Freigaben mit eigener Anmeldung:** Der neue Connection-Typ `smb` bringt alle `transfer.*`-Actions auf
  Windows-Freigaben und NAS über SMB 2 und 3, angemeldet als eigener Benutzer (`host`, `port`, `share`, `domain`,
  `user`, `password`, `timeout`) statt mit dem Konto, unter dem Runnel läuft. Pfade gelten ab der Wurzel der
  Freigabe, Platzhalter unterscheiden nicht zwischen Groß und klein, Hochladen schreibt über eine temporäre Datei,
  `transfer.move` benennt auf derselben Freigabe um. Runnel verlangt signierte Nachrichten und lässt keinen Gast zu;
  verschlüsselt wird, wenn die Freigabe es verlangt (Windows: `Set-SmbShare -EncryptData $true`). SMB 1 gibt es
  nicht. „Test connection“ meldet sich an, öffnet die Freigabe und liest ihre Wurzel (#508).
- **`http.request` mit Microsoft Graph:** `http.request` nimmt auch eine Connection vom Typ `m365` an. Die Anfrage
  geht mit dem Token der App an Microsoft Graph, `url` ist relativ zu `graphUrl` (z. B.
  `sites/contoso.sharepoint.com:/sites/finance:/drives`); eine volle Adresse lehnen `validate` und der Lauf ab, Seiten
  mit `@odata.nextLink` bleiben auf dem Host von Graph. Eine Connection nur für solche Abfragen braucht `tenant`,
  `clientId` und `clientSecret`; ohne `site` und `user` warnt `validate` jetzt an den `transfer.*`-Schritten statt an
  der Connection, und „Test connection“ prüft dann nur das Token. Beispiel:
  `examples/transfer/workflows/sharepoint-libraries.workflow.yaml` (#549). Seit #550 kennen Ausdrücke in
  `http.request` mit `m365` die Wurzel `connection`: `{{ connection.site }}` (die Site der Connection, z. B.
  `url: "{{ connection.site }}/drives"`) und `{{ connection.drive }}` (ihre Bibliothek bzw. das OneDrive von `user`);
  fehlt der Teil in der Connection, meldet `validate` das am Feld.
- **Mail über Microsoft 365:** `mail.send` sendet auch über eine Connection vom Typ `m365` mit Microsoft Graph, z. B.
  wenn SMTP AUTH im Tenant abgeschaltet ist; ein Workflow wechselt nur die Connection. Die Mail ist dieselbe wie über
  `smtp` (Text und HTML, `cc`, `bcc`, Anhänge, Outputs `messageId`, `recipients`, `size`), höchstens 3 MB; der Absender
  ist `from` der Action oder das neue Feld `from` der Connection, sonst meldet `validate` einen Fehler. Die App braucht
  `Mail.Send`, am besten in Exchange Online auf die nötigen Postfächer beschränkt. Nach einer Zeitüberschreitung wird
  nicht wiederholt; die Meldung sagt, dass die Mail eventuell gesendet wurde (#510).
- **Trigger nach einem anderen Lauf:** Trigger-Dateien kennen den Typ `after` mit `with.workflow`
  bzw. `with.pipeline` (der Lauf, auf den der Trigger wartet) und `with.status` (`succeeded`, `failed`,
  `cancelled`). `runnel validate`, der Editor und der Server prüfen sie, auch auf Kreise zwischen solchen Triggern;
  Umbenennen im Editor passt die Verweise an. Seit #726 starten sie ihr Ziel, wenn ein Lauf eines
  Triggers im Server endet (nicht Läufe aus dem Editor und nicht Fehler-Workflows), mit dem Auslöser als Eltern-Lauf;
  Ketten sind höchstens 10 Läufe lang. Seit #727 sehen Ziel und `params:` des Triggers den auslösenden Lauf als
  `trigger.run` in Ausdrücken (`status`, `outputs`, `error`, bei Pipelines `counts` je Transform u. a.); auch
  Fehler-Workflows bekommen ihn. Beispiel: `examples/hello/triggers/after-hello.trigger.yaml` (ADR 0035, #725,
  #726, #727). Seit #728 im Editor: Typ „After a run“ im Formular mit dem Lauf, auf den der Trigger wartet, den
  Status als Schalter und der Kette der Läufe (ein Kreis rot am Feld), in „New → Trigger“, und in der Liste der Läufe
  mit Chip `after:<name>` und Verweisen in beide Richtungen („after run …“, „started … (Trigger)“); `GET /triggers`
  nennt dazu `after` und `last.parent`. Die Meldung zu einem Kreis nennt die `after`-Trigger des Kreises.
- **Tests von Pipelines:** `runnel test [pfad]` führt Testdateien `<name>.test.yaml` aus: Die Pipeline liest Testdaten
  (CSV, JSON oder Datensätze in der Testdatei) statt ihrer Quellen, Ziele schreiben nichts, und die Datensätze an den
  Transforms unter `expect` werden mit den erwarteten verglichen – mit Reihenfolge, Toleranz und ignorierten Feldern.
  Die Ausgabe nennt je Unterschied Transform, Zeile und Feld; `--json` für CI, Exit-Code 1 bei einem gescheiterten Test.
  `runnel validate` prüft Testdateien mit (Ziel, IDs, Dateien). Beispiel: `examples/tests` (ADR 0033, #703).
  `runnel test --update` schreibt, was gescheiterte Tests erhalten haben, als neue Erwartung: in die CSV- oder
  JSON-Datei unter `file` (im selben Format) bzw. in `records` der Testdatei; Tests, die vor dem Vergleich scheitern,
  schreiben nichts (#704).
- **Tests von Workflows:** Eine Testdatei mit `workflow:` ersetzt Schritte unter `mocks` durch einen festen Output
  oder einen Fehler und vergleicht Status, Outputs (Wert oder Bedingung mit `value`) und welche Schritte liefen
  (`ran`) oder übersprungen wurden (`skipped`). Schritte, die nach außen wirken, brauchen einen Mock oder
  `allowExternal`. `runnel test --update` schreibt Outputs mit Unterschieden als feste Werte in die Testdatei.
  Beispiel: `examples/tests/workflows/open-orders.workflow.yaml` (ADR 0033, #710, #711).
- **Testdateien im Editor:** `runnel schema test` gibt das JSON Schema der Testdatei aus (auch für VS Code). Der
  Editor öffnet `<name>.test.yaml` im YAML-Editor mit Vervollständigung, Hover und Reference und prüft sie beim
  Tippen wie `runnel validate` – Meldungen an der Zeile und unter Problems (#632).
- **Tests im Editor ausführen:** Testdateien öffnen mit der Ansicht „Result“: „Run test“ (F5) führt den Test aus
  und zeigt das Ergebnis mit Zeit, Ziel, Testdaten und Mocks – bei Pipelines die erwarteten und erhaltenen
  Datensätze je Transform in einer Tabelle (= gleich, ≠ Feld unterscheidet sich, + nicht erwartet, − fehlt), bei
  Workflows Status, Outputs und den Pfad des Laufs auf einem kleinen Canvas. Ein Test, der nicht laufen kann, nennt
  den Grund mit Stelle und „Show in YAML“. Testdateien tragen im Explorer einen Kolben und nach dem Lauf ✔, ✖ oder !
  (#718).
- **Erwartungen übernehmen und alle Tests ausführen:** „Accept actual…“ übernimmt bei einem gescheiterten Test die
  erhaltenen Datensätze bzw. Outputs als Erwartung wie `runnel test --update` und zeigt die Änderung der Datei
  vorher; danach läuft der Test auf Wunsch erneut. Der Tab „Tests“ unter einer Pipeline oder einem Workflow listet
  deren Tests (oder alle des Projekts) mit dem letzten Ergebnis und der ersten Abweichung, „Run all“ führt sie
  nacheinander aus, „New test…“ legt eine Testdatei an; „Run tests in folder“ im Kontextmenü des Explorers führt die
  Tests eines Ordners aus (#719).
- **Merkmal `external` im Katalog:** `runnel catalog --json` und `/catalog` kennzeichnen Actions und Transforms, die
  nach außen wirken (Dateien, Netz, Datenbanken, Programme), mit `"external": true`, Quellen aus einer Datei mit
  `"fileSource": true`. Plugins können in `describe` `"external": false` angeben; ohne Angabe gelten ihre Typen als
  „nach außen“. Grundlage für Tests von Pipelines und Workflows (ADR 0033, #701). Zusammengesetzte Actions gelten
  nur als „nach außen“, wenn ein Schritt ihres Inhalts es ist (#710).
- **Eigene Actions aus Bausteinen:** Eine Datei `<name>.action.yaml` im Projekt fasst wiederkehrende Schritte zu einer
  Action zusammen – mit eigenen Feldern unter `with:`, Ergebnissen (`outputs`), Hilfe und Kategorie. Workflows rufen
  sie als `project.<name>` auf; im Editor steht sie in Palette und Reference und hat ein Formular wie eine eingebaute
  Action. `runnel validate` prüft sie mit Zeile und Spalte, `runnel catalog project.<name>` zeigt ihre Beschreibung.
  Beispiel: `examples/files/actions/archive-day.action.yaml` (ADR 0034, #611).
- **Hilfsbausteine:** Mit `internal: true` im Kopf nutzen nur andere Bausteine des Projekts eine Action; Workflows
  bekommen beim Prüfen einen Fehler, Palette und `runnel catalog` zeigen sie nicht (#659).
- **Bausteine im Editor erkennen:** Eigene Actions aus Bausteinen haben ein eigenes Symbol, stehen in der Palette in
  ihrer Kategorie mit der Quelle „Project“ und öffnen ihre Datei über „Open definition“ – in der Hilfe, im Kontextmenü
  des Schritts, mit F12 oder per Doppelklick auf den Schritt (#668).
- **Bausteine im Editor bearbeiten:** Eine Datei `.action.yaml` öffnet auf dem Canvas wie ein Workflow; ohne Auswahl
  zeigt das Panel „Properties“ den Kopf mit Label, Beschreibung, Kategorie, `internal`, den Feldern unter `with`, den
  Outputs, Fehlern und Beispiel. New → Building block legt `actions/<name>.action.yaml` an (#671).
- **Wer nutzt einen Baustein:** Der Kopf einer `.action.yaml` nennt unter „Used by“ die gespeicherten Workflows und
  Bausteine, die ihn aufrufen. Beim Umbenennen der Datei passt der Editor auf Wunsch `type: project.<name>` dort an.
  Ausdrücke im Inhalt schlagen `with.<feld>` vor statt `params`, `vars` und `env` (#672).
- **Bausteine aus Plugins:** Ein Plugin kann Actions aus YAML mitbringen, Dateien `<name>.action.yaml` in seinem
  Ordner, nutzbar als `<namespace>.<name>`; `executable` in `<name>.plugin.yaml` ist dafür optional, ein Plugin nur aus
  YAML startet keinen Prozess. Die Bausteine brauchen die Freigabe des Plugins, dürfen nur eingebaute Typen und die des
  eigenen Plugins nutzen und lesen Code-Dateien aus dem Plugin-Ordner. `runnel validate` meldet ihre Fehler an der
  Datei im Plugin-Ordner, `runnel plugins` und `runnel catalog` nennen sie. `GET /api/v1/plugins` lässt `program` und
  `executable` bei Plugins ohne Programm weg (#682).
- **Auswahl als Baustein speichern:** Im Editor legt „Save as building block…“ im Kontextmenü ausgewählter Actions
  eines Workflows eine Datei `<name>.action.yaml` an und setzt einen Schritt `project.<name>` an ihre Stelle. Der
  Dialog schlägt Felder unter `with`, Outputs und Links vor, zeigt beide Dateien als Vorschau und schreibt erst beim
  Speichern; nicht verschiebbare Auswahlen lehnt er mit Gründen ab (#616, #694).
- **Was Bausteine aus Plugins nutzen:** `runnel plugins` und `runnel plugins trust` zeigen schon vor der Freigabe die
  Typen der Schritte in den Bausteinen eines Plugins (hervorgehoben `shell.*`, `core.script`, `file.*`, `archive.*`)
  und die festen Hosts ihrer Adressen bzw. „host from the caller“. `runnel plugins --json` gibt die Liste als JSON aus;
  `GET /api/v1/plugins` hat dafür das Feld `composite` (#683).
- **Bausteine aus Plugins im Editor:** Sie haben das Symbol der Bausteine, stehen in der Palette mit dem Namen des
  Plugins als Quelle und öffnen ihre Datei über „Open definition“. Die Datei im Plugin-Ordner öffnet nur zum Lesen,
  mit Hinweis auf das Plugin, „Open plugin“ und „Used by“; eine Änderung würde die Freigabe zurücknehmen. Der Katalog
  nennt die Datei im Feld `file` (#684).
- **Was Bausteine aus Plugins nutzen, im Editor:** Die Übersicht eines Plugins und der Dialog „Trust plugin …?“ zeigen
  schon vor der Freigabe die Typen der Schritte in seinen Bausteinen (hervorgehoben mit „!“, was Programme oder Code
  ausführt oder mit Dateien arbeitet) und die festen Hosts bzw. „host from the caller“. Nach der Freigabe stehen die
  Bausteine unter „Types“ mit Link auf ihre Datei. `GET /api/v1/plugins` nennt dafür `file` je Baustein und `files`
  unter `composite`, ebenso `runnel plugins --json` (#685).
- **Innere Schritte von Bausteinen in der API:** `GET /api/v1/runs/{id}/steps` und `/steps/{action}` nehmen
  `call=<action>[:<lauf>[:<eintrag>]]` und liefern die Daten der Schritte im Inhalt einer Action `project.<name>` aus
  dem letzten Lauf des Editors, verschachtelt mit `/` (#678).
- **Innere Schritte von Bausteinen im Editor:** Im Tab „Data“ eines Schritts `project.<name>` öffnet „Open definition“
  den Baustein mit dem Lauf: Status und Daten an seinen Schritten, Eingabe und Ausgabe im Tab „Data“, über dem Canvas
  die Auswahl des Aufrufs (Ausführungen, Einträge von `forEach`) und „Close run“ (#679).
- **Pipeline-Executor:** Der Transform `core.pipeline-executor` führt eine andere Pipeline des Projekts einmal je
  Datensatz aus; `params` mit `{{ record.… }}` werden je Datensatz ausgewertet. Was die Pipeline an `core.to-result`
  gibt, geht an den Transform unter `rows`; die übrigen Daten-Links bekommen den Datensatz unverändert, sobald sein
  Lauf erfolgreich war; gescheiterte Läufe gehen auf den Fehler-Link. `input`, `output` und `copies` wie beim
  Mapping. Beispiel: `examples/pipelines/pipelines/customer-letters.pipeline.yaml` (#841).
- **Pipeline-Executor im Editor:** Ein `core.pipeline-executor` zeigt seine Pipeline wie ein Mapping als Chip über dem
  Knoten und öffnet sie ebenso. Seine Daten-Links tragen ihren Ausgang als Beschriftung (`rows` oder `main`); das
  Link-Menü wählt ihn (`W` für `rows`), das Panel des Links zeigt ihn mit den Feldern, die über den Link kommen. Das
  Panel des Executors nennt unter „Outputs“ das Ziel von `rows`, die Links von `main` und die Fehler-Links.
  `core.from-result` nennt Executors unter „Callers“ wie Mappings (#842).
- **Executor: Gruppen und Ergebnisse:** `groupBy: size` (mit `groupSize`) führt die Pipeline einmal je Gruppe von
  Datensätzen aus, `groupBy: field` (mit `groupField`) einmal je Folge von Datensätzen mit demselben Wert; `params`
  sehen den ersten Datensatz der Gruppe, gescheiterte Gruppen gehen ganz auf den Fehler-Link. Der Ausgang `results`
  bekommt einen Datensatz je Lauf mit `runId`, `status`, `rows`, `durationMs`, `error` und den Parametern. Im Editor
  wählt „Group“ die Art der Gruppe, `results` steht unter „Outputs“, auf den Links und im Link-Menü (`R`) (#484).

### Behoben

- **Dateien mit einzelnen Wagenrückläufen (`\r`) im Editor:** Enden Zeilen einer Datei nur mit `\r` (altes Mac-Format),
  scheiterten Kopieren und „Save as building block“ mit einem internen Fehler, und eine Änderung konnte die falsche
  Zeile treffen. Der Editor lehnt die Änderung jetzt ab und nennt die Zeile.
- **Möglicher Absturz unter Windows bei ungültigem YAML:** Ein Tag ohne Liste, wo eine Liste stehen muss, z. B. `links: !`,
  konnte Runnel unter Windows auf manchen Prozessoren beenden, auch beim Tippen in der YAML-Ansicht. Auslöser ist ein
  Fehler in Go ([golang/go#81238](https://github.com/golang/go/issues/81238)). Runnel meldet solche Stellen jetzt vorher
  mit Zeile und Spalte (#799).
- **Fehlende Secrets von Connections im Editor:** Der Reiter „Problems“ eines Workflows oder einer Pipeline meldet jetzt
  auch Secrets ohne Wert in den Connections der Schritte und in aufgerufenen Workflows, Pipelines und zusammengesetzten
  Actions, mit „Set secret…“. Bisher zeigte er nur die der Datei selbst und ihrer Trigger; der Rest fiel erst beim
  Ausführen auf, etwa nach dem Anlegen aus einer Vorlage.
- **Speichern bei voller Platte oder ohne Rechte:** Der Editor nennt jetzt den Grund (Platte voll, Datei
  schreibgeschützt oder belegt) statt eines internen Fehlers. Ein gescheiterter Versuch lässt keine temporäre Datei `.runnel-….tmp` mehr im Projekt zurück; die alte Datei blieb schon
  bisher unverändert.
- **Hängende SFTP-Server:** Antwortete ein SFTP-Server mitten in einer Übertragung nicht mehr, lief die Action trotz
  `timeout` weiter, und auch der Abbruch des Laufs beendete sie nicht. Beides beendet sie jetzt.
- **SFTP-Uploads zu entfernten Servern sind viel schneller:** `transfer.upload` wartete nach je 32 KB auf die Antwort
  des Servers. Bei 40 ms Laufzeit brauchten 30 MB deshalb 40 s, jetzt 1,4 s; große Dateien konnten am `timeout`
  scheitern.
- **Kopieren und Einfügen in zusammengesetzten Actions:** Kopieren und Ausschneiden endeten auf dem Canvas einer
  zusammengesetzten Action mit „Could not copy“ bzw. „Could not cut“, Einfügen mit „Could not paste“. Alle drei
  funktionieren jetzt wie in Workflows, auch zwischen einem Workflow und einer zusammengesetzten Action.
- **Editor, Palette und Explorer nach dem Speichern:** Ändert man bei einer zusammengesetzten Action Kategorie, Label,
  Felder oder „Internal“, zeigt die Palette das sofort nach dem Speichern; bisher erst nach dem Neuladen der Seite.
  Ebenso zeigt der Explorer den neuen Typ einer gespeicherten Connection.
- **Editor, Läufe verfolgen:** Schließt man einen Tab, während sein Lauf gerade startet, bleibt keine Verbindung zum
  Server mehr offen; mehrere davon konnten den Editor blockieren. Gehen Ereignisse eines Laufs mehrfach verloren, fragt
  der Editor den Server weiterhin nur alle zehn Sekunden nach dem Stand.
- **Editor, Neuladen nach einer Unterbrechung:** Was man eingibt oder speichert, während der Editor eine Datei nach
  dem Verbinden neu lädt, geht nicht mehr verloren: weder wenn das Laden scheitert noch wenn die Antwort älter ist als
  das Speichern. Eine Änderung von außen überschreibt er dabei nicht mehr still, sondern meldet den Konflikt.
- **Geschriebene Dateien:** Unter Linux behält eine ersetzte Datei ihre Rechte, eine neue bekommt die üblichen; bisher
  konnte sie danach nur der eigene Benutzer lesen. Unter Windows wartet das Ersetzen bis zu eine Sekunde, wenn z. B.
  ein Virenscanner die Datei gerade offen hält. Gilt für `csv.output`, `json.output`, `xml.output`, `excel.output`,
  `file.write`, `file.copy`, `transfer.download`, `http.request` mit `saveTo`, `archive.create` und `archive.extract`.
- **Editor, Namen von Variablen:** Das Formular für Environments und `project.yaml` lässt kein „-“ mehr zu; es empfahl
  das Zeichen bisher, und die Datei war danach ungültig.
- **Editor, Referenz:** „Insert“ fügt ein Feld auch in einen Block ein, der in einer Zeile steht, z. B. `with: { a: 1 }`;
  bisher war die Datei danach kein gültiges YAML mehr.
- **Editor, Tasten in Dialogen:** Entf, Rücktaste, Strg+V und F5 wirken bei offenem Dialog nicht mehr auf den Canvas
  dahinter. Im großen Ausdrucks-Editor bleibt Tab im Dialog.
- **Editor, Läufe:** Nach einem Neustart des Servers bleibt ein Lauf nicht mehr auf „Running“ stehen. Mehrere Tabs mit
  laufenden Workflows blockieren den Editor nicht mehr. Gehaltenes oder doppeltes F5 startet einen Lauf statt mehrerer,
  und ein gescheitertes „Cancel“ wird gemeldet.
- **Editor, Explorer und Menüs:** Nach dem Umbenennen behält die Zeile den Fokus, Enter auf „⋯“ öffnet das Menü statt der
  Datei, und Kontextmenüs ragen nicht mehr aus dem Fenster oder dem Canvas.
- **Editor, Rückgängig:** Die erste Änderung an einem Feld nach dem Neuladen einer Datei lässt sich einzeln rückgängig
  machen.
- **OAuth-Tokens:** Antwortet ein Token-Server nicht, blockiert das nicht mehr alle anderen Connections mit OAuth. Die
  Anfrage endet nach 30 Sekunden, auch ohne Zeitlimit am Schritt, und beim Abbrechen des Laufs sofort.
- **Run-Historie:** Konnte das Ende eines Laufs nicht geschrieben werden, z. B. weil ein anderes Programm die Datei
  sperrte, blieb der Lauf dort auf „running“ und galt später als gescheitert. Jetzt holt der Server das Schreiben nach.
- **Nicht lesbare Ordner:** Ein Unterordner ohne Leserecht verhindert nicht mehr, dass der Explorer das Projekt zeigt.
- **Umbenennen und Löschen unter Windows** scheitern nicht mehr, wenn der Server die Datei im selben Moment liest.
- **Vorlagen:** Ein abgebrochener Aufruf des Katalogs lässt ihn nicht mehr fünf Minuten lang als nicht erreichbar gelten.
- **Mehrzeilige Texte im Editor:** Begann ein Text mit einer Leerzeile und danach eingerückten Zeilen, ging die
  Einrückung beim Speichern verloren, oder die Änderung wurde mit einem Syntaxfehler abgelehnt. Solche Texte bleiben
  jetzt genau erhalten.
- **`layout` in geschweiften Klammern:** Stand `layout` von Hand als `{ … }` in der Datei, gingen beim Löschen einer
  Action alle Positionen verloren, und das Verschieben scheiterte. Der Editor schreibt es dann mit einer Zeile je
  Eintrag.
- **Plugins:** Nach einem Absturz bekommt der nächste Versuch oder Schritt im selben Lauf einen neuen Prozess; bisher
  scheiterte er sofort wieder. Ein Wert `NaN` oder unendlich (z. B. nach einer Division durch 0) geht auf den
  Fehler-Link oder hält die Pipeline mit dem Namen des Felds an, statt das Plugin mit „ended unexpectedly“ zu beenden.
- **`runnel test --update`:** Datensätze, deren einziges Feld leer ist, gehen in CSV-Dateien nicht mehr verloren. Lange
  ganze Zahlen in JSON-Werten der Testdaten behalten alle Stellen.
- **`shell.*`:** Enthielt ein Wert aus `env` einen anderen, blieb in Ausgabe und Fehlertext ein Teil sichtbar. Eine
  Ausgabe, die an `maxOutput` mitten in einem Umlaut endet, ist wieder lesbar.
- **`file.write`** mit `ifExists: append` schreibt in eine leere Datei die Byte-Reihenfolge-Marke der gewählten
  Kodierung.
- **Dateien nach einem Fehler nicht doppelt verarbeiten:** War eine Trigger-Datei oder ihr Ziel vorübergehend
  fehlerhaft, startete ein Datei-Trigger danach für alle Dateien im Ordner erneut, und `overlap: skip` und
  `maxConcurrentRuns` übersahen noch laufende Läufe. Der Server merkt sich den Stand jetzt, bis die Trigger-Datei
  gelöscht oder der Trigger abgeschaltet wird.
- **Trigger nach einer Reparatur wieder aktiv:** Ein Trigger, dessen Ziel beim Laden Fehler hatte oder dessen Secret
  fehlte, blieb nach der Behebung inaktiv, bis sich eine Trigger-Datei änderte oder der Server neu startete. Der Server
  bemerkt die Behebung jetzt innerhalb von Sekunden.
- **Falsche Werte in verzweigten Pipelines:** Führten mehrere Links aus einem Transform und überschrieb ein Zweig ein
  vorhandenes Feld (z. B. `core.calculate`, `core.convert`), konnten die geänderten Werte ohne Meldung auch in den
  anderen Zweigen ankommen. Jeder Zweig bekommt jetzt seine Datensätze so, wie sie weitergegeben wurden. Betroffen sind
  alle Versionen seit 1.0.0. Dasselbe gilt für Transforms aus Plugins mit mehreren Ausgängen.
- **Drei stille Datenfehler:** Ein Zahlenformat mit Dezimalkomma und ohne Punkt, z. B. `0,00`, lehnt Werte mit Punkt
  jetzt ab: `1.234` wurde als 1,234 gelesen statt als 1234. Wer damit Werte wie `12.5` liest, nimmt das Format `0.00`;
  bei Punkten zwischen Tausendern `#.##0,00`. `csv.output` und `runnel test --update` behalten ein einzelnes `\r`
  im Text, statt es wegzulassen. In Zeitzonen, die um Mitternacht auf Sommerzeit umstellen (z. B.
  `America/Santiago`), verrutscht ein Datum an diesem Tag nicht mehr auf den Vortag.
- **Editor aus einer Hand, Teil 2:** Alle Menüs sehen gleich aus und lassen sich mit ↑ ↓, Pos1 und Ende bedienen;
  danach ist der Fokus wieder dort, wo er war. Der Explorer ist mit Tab ein einziger Halt, die Pfeiltasten gehen
  durch den Baum und öffnen und schließen Ordner. Tab bleibt im offenen Dialog, Enter in einem Eingabefeld von „Save
  as building block“ und „New from template“ bestätigt. Fokusring, „Add“, Schließen-Knöpfe und Fehlermeldungen sind
  überall gleich, Sekundärtext ist im hellen und Statussymbole sind im dunklen Modus besser lesbar (#881).
- **`transfer.move` und `transfer.upload` mit `ifExists: replace`** löschten über FTP, FTPS und manche SFTP-Server die vorhandene Datei vor dem Umbenennen. Waren Quelle und Ziel dieselbe Datei (über einen Link oder andere Groß-/Kleinschreibung), ging die einzige Kopie verloren; dasselbe drohte auf S3 bei `a.csv` und `/a.csv`. Jetzt wird die vorhandene Datei erst entfernt, wenn die neue an ihrem Platz ist, und sonst zurückgelegt.
- **SMB:** Antwortet ein Server nicht rechtzeitig, nennt die Meldung jetzt immer das Zeitlimit.
- **Umbenennen und Löschen im Editor** übersahen Verweise aus Pipelines (`core.run-pipeline`, `core.pipeline-executor`, `core.workflow-executor`) und aus Testdateien.
- **Server-Log des Dienstes:** Ließ sich die Log-Datei nicht rotieren, z. B. weil ein anderes Programm sie geöffnet hatte, gingen Zeilen und alte Dateien verloren.
- **Mehrere Windows-Dienste mit verschiedenen Konten:** Wer einen zweiten installierte, nahm dem ersten den Zugriff auf Zertifikat und Run-Historie.
- **Freigaben von Plugins,** die gleichzeitig erteilt oder entzogen wurden, überschrieben sich gegenseitig.
- **`shell.*` mit `format: json`** rundete ganze Zahlen über 9.007.199.254.740.992. Ganze Zahlen sind jetzt integer, wie bei `file.read`.
- **HTTP-API:** Zu große Anfragen beantwortet der Server überall mit `413` statt teils mit `400`.
- **Plugins halten keinen Lauf mehr fest:** Liest ein Plugin seine Eingabe nicht oder schreibt es eine einfache Textzeile auf stdout, blieb der Lauf hängen und ließ sich nicht abbrechen. Jetzt endet er mit einer Meldung. Startet ein Plugin zu langsam, versucht Runnel es später wieder, statt es bis zur nächsten Änderung seiner Dateien als defekt zu führen.
- **Zeitlimit und Abbruch mit `continueOnError`:** Endete ein Workflow durch sein Zeitlimit oder einen Abbruch, während seine letzte Action lief, galt er mit `continueOnError` als erfolgreich.
- **`in` mit Dezimalzahlen:** `{{ record.rate in [7.5, 19] }}` war für Werte vom Typ decimal immer falsch, ebenso Bereiche wie `1..10`. Steht in der Liste nur Text, ist das Ergebnis für eine Zahl jetzt `false` statt eines Fehlers.
- **Zusammengesetzte Actions** lehnten Dezimalzahlen und ganze Zahlen über 9.007.199.254.740.992 in Feldern und Outputs ab.
- **`copies`:** Scheitert eine Kopie eines Transforms, stoppen die anderen sofort, statt den Rest der Eingabe zu verarbeiten.
- **Run-Historie:** Ein Lauf mit einer Fehlermeldung über 1 MiB blieb in der Historie ohne Ende, und Log-Zeilen gleichzeitig beendeter Läufe gingen verloren. Die Meldung wird jetzt gekürzt gespeichert.
- **`runnel test`:** Mit `order: any` und mehr als 1.000 Datensätzen galten eine leere Zelle der CSV-Datei und ein leerer Text als verschieden.
- **Editor beschädigte mehrzeilige Texte:** Stand in einem Schritt ein Text in Anführungszeichen, ein Text ohne `|` oder eine Liste in Klammern über mehrere Zeilen, schrieb eine Änderung auf dem Canvas oder im Formular mitten hinein. Kommentare hinter Werten wie `"C:\\data\\"` und `'it''s'` bleiben jetzt ebenfalls stehen.
- **Optionen, die standardmäßig an sind,** zeigte der Editor als aus, und sie ließen sich nicht abschalten: „Header“ bei CSV und Excel und „Fail on error“ bei `http.request`.
- **Eingaben gehen im Editor nicht mehr verloren:** Erreicht eine Änderung in einem Feld den Server nicht, gilt die Datei als ungespeichert, und Speichern holt die Änderung nach. „New from template“ verwirft keine ungespeicherten Änderungen an `project.yaml` mehr. Run und „Preview data“ direkt nach dem Tippen berücksichtigen den letzten Text.
- **Speichern im Editor:** Zweimal schnell Strg+S meldete einen Konflikt, den es nicht gab. Lässt sich eine Datei im Hintergrund beim Schließen nicht speichern, kommt sie nach vorn und zeigt den Grund.
- **Liste der Läufe:** Nachgeladene ältere Läufe verschwanden, sobald ein Lauf startete oder endete.
- **Zahlen in falscher Schreibweise sind ein Fehler:** Mit einem Format wie `#.##0,00` las Runnel `1234.56` als 123456 und `12.5` als 125. Trennzeichen für Tausender müssen jetzt an der richtigen Stelle stehen (`1.234,56`); andere Werte sind ein Fehler und gehen, wenn vorhanden, an den Fehler-Link. Das kann Dateien treffen, die bisher ohne Meldung falsch gelesen wurden.
- **SQLite-Dateien in Ordnern mit `#`, `?` oder `%`:** Der Pfad `C#/app.db` öffnete eine Datei `C`. Wer eine solche Connection nutzt, findet seine Daten in der Datei mit dem abgeschnittenen Namen und benennt sie um. Auch die Run-Historie war betroffen: Projekte in Ordnern wie `C#` teilten sich eine Historie; sie beginnt dort neu.
- **`csv.output`:** `ifExists: append` hängte die erste neue Zeile an die letzte an, wenn die Datei nicht mit einem Zeilenumbruch endete. Ein leerer Wert in einer Datei mit nur einer Spalte ging beim Einlesen verloren.
- **Zahlen in Objekten und Listen** bleiben in JSON Zahlen (`19.99` statt `"19.99"`): in `json.output`, `http.response`, Datenbanken, CSV-Spalten und Ausdrücken. Werte vom Typ `json` behalten alle Stellen großer ganzer Zahlen.
- **Warnung „the field … is not written“** kommt bei `csv.output` und `excel.output` auch, wenn ein Datensatz gleich viele, aber andere Felder hat.
- **Schneller bei vielen Datensätzen und Läufen:** Datumswerte mit Muster (`formatDate`, `parseDate`, Formate von Feldern, z. B. in CSV) sind etwa fünf- bis achtmal so schnell, ganze Zahlen als Text zwei- bis dreimal. Die Liste der Läufe filtert nach Trigger und nach Eltern-Lauf über einen Index und wartet nicht mehr auf andere Prozesse, die gerade in die Historie schreiben. Runnel 1.0 kann die Historie weiter öffnen.
- **Editor aus einer Hand** (E53, Mockup `design/mockups/e53-consistency.html`): ✔ und ✖ überall statt teils ✓ und ✕ (Plugins, Test einer Connection, letzter Lauf eines Triggers, Pfad im Test, Reference, Link-Menü). Schließen- und Entfernen-Knöpfe haben drei feste Größen (Dialog, Panel, Zeile bzw. Chip), immer mit Symbol, Hover und Namen für Screenreader. „Set value“, „New from template“ und „Keyboard shortcuts“ haben den Rahmen der übrigen Dialoge. Meldungen sagen einheitlich „cannot“.
- **Editor, Tastenkürzel:** Die Tooltips von „Run“, „Run with other values…“, der Hilfe und „Delete“ in Listen nennen die Tasten des Betriebssystems (auf dem Mac z. B. ⇧F5 und ⌘Z statt Shift+F5 und Ctrl+Z). Die Übersicht der Tastenkürzel heißt den Eintrag wie den Knopf „Run with other values…“. Der Knopf zum Schließen einer Meldung im Explorer hat einen Namen für Screenreader.
- **Editor:** Nach dem Schließen eines Dialogs (Escape, Abbrechen) hat das Element den Fokus wieder, das ihn vorher hatte; die Tastatur arbeitet dort weiter. Die Auswahl der Connection eines Schritts kennt neue Connections, ohne dass man die Datei neu öffnen muss. „Load older“ in „Runs“ mischt keine Läufe eines vorher gewählten Filters mehr in die Liste. Eine Antwort ohne JSON beim Start eines Laufs (z. B. von einem Proxy) zeigt den Status statt einer Meldung des Parsers. Ein abgebrochener Zug an einer Trennlinie (Touch, Stift) lässt Mauszeiger und Textauswahl nicht mehr verstellt.
- **Server:** Unerwartete Fehler antworten mit einer allgemeinen Meldung; Pfade und Meldungen des Systems stehen nur noch im Server-Log. Zu große kleine Anfragen (Ordner anlegen, Umbenennen, Vorlage anlegen) antworten `413` statt `400`. Unbenutzte Verbindungen des Editors schließt der Server nach 2 Minuten.
- **`core.group-by`, `core.stream-lookup`:** Werte mit einem Nullbyte führen nicht mehr zu falschen Gruppen oder Treffern.
- **`xml.output`:** Ein korrekt kodiertes Ersatzzeichen „�“ (U+FFFD) wird geschrieben statt abgelehnt.
- **Live-Ereignisse:** Nach einem kurzen Verbindungsabbruch während eines Laufs erscheinen die Zeilen im Log nicht
  mehr doppelt. Nach einem Neustart des Servers oder Dienstes aktualisiert sich die Liste der Läufe in offenen
  Editoren wieder sofort statt erst nach vielen neuen Ereignissen. Ein Server ohne Läufe sammelt für offene Editoren
  keine Wartelisten mehr an; das Log eines laufenden Laufs belastet den Browser weniger.
- **Seitenleiste beim Laden einer Datei:** Nach dem Neuladen des Editors und beim Öffnen einer Datei bleibt die
  Palette (bzw. die Reference) stehen, bis die Datei geladen ist, statt kurz zu verschwinden und neu aufgebaut zu
  werden; ein Fokus im Suchfeld der Palette bleibt erhalten (#501).
- **`transfer.download` mit unsicheren Namen:** Bei einem Platzhalter in `source` oder einem Ziel mit `/` am Ende
  prüft die Action die Namen vom Server jetzt, bevor sie den Server erneut fragt. Ein Name wie `..\evil.txt` meldet
  damit immer „is not allowed as a local file name“, auch bei Servern, die solche Pfade selbst bereinigen (bisher
  „disappeared from the server“).
- **Tabelle im Tab „Data“:** Ist die Ausgabe eines Schritts selbst eine Liste von Objekten, nennt die Tabelle jetzt
  `output` und die Pfade der Zellen `results.<id>.output[2].<feld>` statt `output[""][2].<feld>`; „Copy path“ und
  „{{ }}“ kopieren damit einen Pfad, der im Ausdruck funktioniert (#779).
- **Zeitgrenze beim Verbinden:** Scheitert das Verbinden mit `sftp`, `smb` oder `m365` an `timeout` der Connection,
  nennt die Meldung jetzt immer die Zeitgrenze („cannot connect to … within 15s“) statt manchmal nur „context deadline
  exceeded“ (#750).
- **Datenvorschau ohne Secrets der Ziele:** Die Vorschau einer Pipeline löst Connections und Secrets nur noch für die
  Transforms auf, die sie ausführt; ein Ziel mit einer Connection, deren Secret fehlt, verhindert sie nicht mehr (#702).
- **„From last run“ unter „Try it“:** Schaltet man gleich nach dem Öffnen des größeren Editors auf „Own data“, lädt
  der Editor die Daten des letzten Laufs jetzt trotzdem; „From last run“ bleibt nicht mehr ausgegraut (#802).

## v1.0.0 – 2026-12-13

### Überblick

Runnel 1.0 ist die erste stabile Version. Eine einzige `runnel.exe` automatisiert wiederkehrende Aufgaben und
Datenflüsse unter Windows (auch Linux) – ohne Runtime und ohne externe Datenbank. Alle Definitionen sind YAML-Dateien
in einem Projektordner, die sich mit Git verwalten lassen.

- **Workflows** steuern Abläufe aus Schritten: Dateien und Ordner, ZIP-Archive, Programme und PowerShell,
  HTTP-Anfragen, Mails, SQL und der Austausch über SFTP, FTPS, FTP, SharePoint Online und OneDrive. Dazu Bedingungen an
  den Verbindungen, parallele Zweige, Schleifen über Listen, Wiederholen bei Fehlern, Zeitlimits, Unter-Workflows und
  ein Fehler-Workflow, der bei einem Fehlschlag startet.
- **Pipelines** verarbeiten Daten Datensatz für Datensatz: CSV, Excel, JSON, XML und Tabellen in SQLite, SQL Server
  oder PostgreSQL lesen und schreiben; filtern, berechnen, umwandeln, sortieren, gruppieren, Dubletten entfernen,
  nachschlagen und zusammenführen. Große Dateien fließen als Strom durch und müssen nicht in den Speicher passen.
- **Ausdrücke** `{{ … }}` mit einer dokumentierten Bibliothek für Texte, Zahlen, Datumswerte und Listen; für
  Sonderfälle JavaScript.
- **Editor im Browser** (`runnel serve`): Workflows und Pipelines auf einer Arbeitsfläche zeichnen, Formulare mit
  Hilfe zu jedem Baustein, YAML mit Vervollständigung, Prüfung schon beim Tippen, Testlauf mit den Daten jedes
  Schritts, Datenvorschau, Ausdrücke ausprobieren, Suche im Projekt und die Historie der Läufe.
- **Trigger und Betrieb:** Zeitpläne, Intervalle, überwachte Ordner und HTTP-Aufrufe (Webhooks mit Token oder
  Signatur, auf Wunsch mit TLS). Runnel läuft im Vordergrund oder als Windows-Dienst; Historie der Läufe, Zustand für
  das Monitoring (`runnel health`) und Metriken für Prometheus.
- **Connections und Secrets:** Zugangsdaten zentral je Projekt, getrennt nach Umgebungen wie `dev` und `prod`.
  Passwörter und Tokens stehen nie in den Dateien des Projekts, sondern kommen aus Umgebungsvariablen oder dem
  verschlüsselten lokalen Secret-Store (unter Windows mit DPAPI geschützt); in Log und Ergebnissen sind sie maskiert.
- **Erweiterbar:** Plugins in beliebiger Sprache über ein offenes Protokoll (Go-SDK `runnelhq/sdk-go`), freigegeben je
  Projekt.
- **Sicher eingestellt:** Editor und API sind nur vom eigenen Rechner aus erreichbar, HTTP-Trigger im Netz nur mit
  TLS und Anmeldung. Grenzen für Größe, Zeit und gleichzeitige Läufe schützen vor Überlastung; der Windows-Dienst
  bietet keinen Editor an.
- **Für Skripte und CI:** feste Exit-Codes, Ausgabe als JSON (`--json`) und `runnel validate`, das ein Projekt ohne
  Lauf prüft.

**Was ab 1.0 gilt:** Dateien des Projekts, Ausdrücke, Befehle mit Exit-Codes und `--json`, das Plugin-Protokoll,
HTTP-Trigger und die öffentlichen Endpunkte der API funktionieren mit allen Versionen 1.x weiter. Neue Versionen
fügen nur hinzu; was entfallen soll, steht vorher unter „Abgekündigt“ und entfällt frühestens mit 2.0
([ADR 0029](docs/adr/0029-stabilitaet-versionen.md)). Ein Projekt, das neuere Funktionen braucht, nennt die
Mindestversion in `project.yaml` (`requires: ">=1.1"`).

**Erste Schritte:** `runnel init demo` legt ein Projekt mit Beispiel an, `runnel serve demo` öffnet es im Editor.
Mehr im [README](README.md).

**Umstieg von einer Vorabversion:** Vor 1.0 haben sich Dateiformate und Namen noch ohne Übergang geändert. Wer ein
Projekt aus einer Vorabversion weiterverwendet, stellt es einmal von Hand um; `runnel validate` zeigt die Stellen mit
Datei und Zeile. Die wichtigsten Änderungen:

- Dateien heißen `<name>.<art>.yaml` (z. B. `prod.environment.yaml`, `erp.connection.yaml`), der Name kommt aus dem
  Dateinamen, und Verweise nennen Namen statt Pfade (`workflow: import`) – seit `v1.0.0-rc.2`.
- Der Windows-Dienst hat keinen Editor mehr; wer ihn dort braucht, installiert den Dienst mit
  `runnel service install --editor` neu – seit `v1.0.0-rc.2`.
- Umbenannte Felder, Typen und Optionen der CLI (z. B. `--env` → `--environment`, `integer` → `int`) – seit
  `v0.1.0-alpha.13`.

Die Einzelheiten stehen unter „Bruch“ in den Abschnitten der Vorabversionen weiter unten; diese Abschnitte beschreiben
die Entwicklung bis 1.0 und richten sich an Tester der Vorabversionen.

## v1.0.0-rc.2 – 2026-12-11

Zweiter Release Candidate für 1.0; fasst alles seit `v0.1.0-alpha.13` (2026-11-27) zusammen, auch `v0.1.0-alpha.14`
bis `v0.1.0-alpha.25` und `v1.0.0-rc.1`, die keinen eigenen Abschnitt hatten. Neu gegenüber `v1.0.0-rc.1` sind
`runnel run --json` und `--params-file` (S118), `runnel secret copy --to-service` (S122) und der Build mit Go 1.26.12
und `golang.org/x/net` v0.64.0 (Sicherheitskorrekturen). Ab diesem Stand prüft der Vertragstest jede Änderung gegen
diese Version (ADR 0029).

### Neu

- **Eine Dateileiste für alle Dateien:** Jede Datei zeigt über ihrem Inhalt wie Workflows und Pipelines nur ihren
  Namen (Pfad im Tooltip) mit „Copy path“ als Symbol daneben, ohne Badge der Art. Tests und Trigger starten mit
  „▶ Run“ (F5) wie Workflows und Pipelines; aus „Run test“ und „Run target now“ wird „Run“ (#804).
- **Secrets in den Store des Dienstes übernehmen** (S122): `runnel secret copy --to-service [NAME…] [projektordner]`
  kopiert Secrets eines Projekts vom Store des Benutzers in den des Windows-Dienstes auf demselben Rechner (als
  Administrator), ohne sie mit `secret set --service` neu einzugeben. Ohne Namen alle, die der Benutzer gesetzt hat;
  jeder Wert wird für den Store des Dienstes neu verschlüsselt und nie angezeigt. Vorhandene Secrets des Dienstes
  bleiben, `--overwrite` ersetzt sie; Ausgabe je Name `copied`, `skipped` oder `missing`, auch mit `--json`.
- **`runnel run --json` und `--params-file`** (S118): `--json` schreibt nach dem Lauf ein JSON-Objekt auf stdout im
  Format von `runnel runs --json <id>` bzw. `GET /api/v1/runs/{id}` (Lauf-ID, Status, Zeiten, Outputs, Zähler je
  Transform, Fehler je Schritt) und das Log auf stderr; ein Lauf, der nicht starten konnte (Exit-Code 2), meldet
  `"status": "notStarted"` mit den Fehlern der Dateien. `--params-file <datei>` liest die Parameter aus einem JSON- oder
  YAML-Objekt (`-` für stdin, höchstens 1 MiB); `--param` hat Vorrang. Für Skripte, CI und die Aufgabenplanung.
- **Bausteine in jedem Ordner** ([ADR 0032](docs/adr/0032-einheitliche-dateien-und-namen.md)): Workflows,
  Pipelines, Environments, Connections, Trigger und Plugins sind Dateien `<name>.<art>.yaml` an beliebiger Stelle im
  Projekt; die Endung bestimmt die Art, der Dateiname den Namen. So lassen sich alle Dateien eines Themas in einem
  Ordner halten (`crm/erp.connection.yaml`, `crm/sync.workflow.yaml`, `crm/nightly.trigger.yaml`). Verweise gehen über
  den Namen; Verschieben ändert nichts, Umbenennen im Editor bietet an, die Verweise anzupassen. „New …“ im
  Kontextmenü eines Ordners legt den Baustein dort an. Behebt K14 (Environments nur direkt in `environments/`).
- **SharePoint Online und OneDrive für `transfer.*`** (S92): Der neue Connection-Typ `m365` verbindet alle
  `transfer.*`-Actions über Microsoft Graph mit einer Dokumentbibliothek (`site`, optional `library`) oder dem
  OneDrive eines Benutzers (`user`), angemeldet als App aus Microsoft Entra (`tenant`, `clientId`, `clientSecret`;
  empfohlen `Sites.Selected`). Damit gehen Muster und Unterordner, z. B. alle ZIP-Dateien eines Ordners mit
  `transfer.list` (`pattern`, `recursive`) und `transfer.download`. Hochgeladene Dateien entstehen in einem Schritt
  (größere in Teilen), eine ersetzte Datei behält ihre Versionen; `transfer.delete` löscht in den Papierkorb.
  „Test connection“ listet den obersten Ordner. Wildcards vergleichen bei `m365` ohne Groß/klein, wie SharePoint.
  Beispiel: `examples/transfer/workflows/sharepoint-zips.workflow.yaml`.
- **Kategorie und Zeichen der Connection-Typen im Katalog:** `runnel catalog --json` nennt je eingebautem Connection-Typ
  `category` (`database` oder `network`) und `icon` (Zeichen im Editor).
- **Datei schnell öffnen und im Projekt suchen** (E28): Strg+P öffnet ein Feld über alle Dateien des Projekts mit
  unscharfer Suche über Name und Pfad, bei leerem Feld die zuletzt geöffneten Dateien. Strg+Umschalt+F (oder die Lupe
  im Explorer) öffnet den Tab „Search“ im Panel unten: Text oder regulärer Ausdruck, Groß/klein und ganzes Wort, Filter
  für Dateien (`workflows/**`, `!data/**`), Treffer je Datei. Ein Klick öffnet die Datei in der YAML-Ansicht mit dem
  Treffer markiert, F4 und Umschalt+F4 springen zum nächsten und vorigen Treffer. Gesucht wird in den Textdateien des
  Projekts bis 1 MB, höchstens 1.000 Treffer in 200 Dateien.
- **Panels ausblenden und Arbeitsfläche maximieren** (E30): Schalter rechts im Kopf des Editors blenden die
  Seitenleiste (Strg+B), das Panel unter dem Canvas (Strg+J) und die Eigenschaften (Strg+Umschalt+B) aus und ein; der
  Schalter der Eigenschaften steht nicht mehr in der Dateileiste. „Maximize canvas“ (Strg+Umschalt+Enter oder
  Doppelklick auf einen Datei-Tab) zeigt nur den Canvas, ein Hinweis in der Statusleiste stellt die Panels wieder her.
  Ausgeblendete Seitenleiste und Eigenschaften merkt sich der Browser.
- **Übersicht der Tastenkürzel im Editor** (E29): `?`, Strg+/ oder das Tastatur-Symbol im Kopf öffnen eine
  Übersicht aller Kürzel, nach Bereichen gruppiert und durchsuchbar nach Aktion und Taste; unter macOS mit ⌘ ⇧ ⌥.
- **Mindestversion von Runnel für Projekte** (S89, [ADR 0029](docs/adr/0029-stabilitaet-versionen.md), Nachtrag):
  `project.yaml` kennt `requires`, z. B. `requires: ">=1.2"`, mit denselben Regeln wie in `plugin.yaml`. Ein älteres
  Runnel meldet einen Fehler an dieser Zeile, `runnel run` startet nicht. `runnel init` und der Editor tragen beim
  Anlegen die eigene Version ein.
- **Mindestversion von Runnel für Plugins** (S88, [ADR 0029](docs/adr/0029-stabilitaet-versionen.md), Nachtrag):
  `plugin.yaml` kennt das optionale Feld `requires`, z. B. `requires: ">=1.2"`. Ist Runnel älter, meldet
  `runnel validate` einen Fehler an der Zeile und das Plugin wird nicht geladen, statt später mit unbekannten Feldern
  oder Methoden zu scheitern. Ein Release Candidate zählt als seine Version, ein Build ohne Version (`dev`) warnt nur.
- **Warnung bei Joins hinter Schleifen** (K4, [ADR 0003](docs/adr/0003-join-semantik.md), Nachtrag): `runnel validate`
  und der Editor warnen an einem Link, der aus einer Schleife in eine Action mit mehreren eingehenden Links führt. Ein
  solcher Join sieht schon das Ergebnis jedes Durchlaufs, nicht erst das des letzten; das Verhalten bleibt so und ist
  Teil der Zusage. Für die Wiederholung einer Action ist `retry` der einfachere Weg.
- **Dienst erneut installieren** (S85): `runnel service install` passt einen vorhandenen Dienst gleichen Namens an,
  statt mit „already installed“ abzubrechen, und meldet, was sich geändert hat; ein laufender Dienst startet nur bei
  einer Änderung an Programm, Optionen, Konto oder Passwort neu (`--no-restart`). Neu sind `--json` (mit `changed` und
  `changes`), `--update-password` (Passwort ohne Abfrage über stdin) und `runnel service status --json` mit Konto,
  Starttyp, Projekt und Optionen des Dienstes.
- **Environment des Servers** (S84, [ADR 0031](docs/adr/0031-environment-des-servers.md)): `runnel serve`,
  `runnel service install` und `runnel triggers` kennen `--environment <name>`. Ein Server mit `--environment prod`
  nutzt `prod` für jeden Lauf ohne Environment (Trigger ohne `environment:`, Läufe aus dem Editor) statt
  `defaultEnvironment`; Trigger eines anderen Environments sind geladen, aber nicht aktiv (`inactive` in
  `GET /api/v1/triggers`, Zahl in `/api/v1/health`). So läuft ein Projekt aus Git mit einem Dienst je Rechner auf Test
  und Produktion. HTTP-Trigger verschiedener Environments dürfen dieselbe Route haben. Ohne den Schalter ändert sich
  nichts.
- **Hinweis „Triggers off“ im Editor** (E37): Läuft der Editor mit `runnel serve --no-triggers`, zeigt das
  Trigger-Formular statt „Next run“ einen Hinweis, dass ein anderer Server (meist der Windows-Dienst) die Trigger
  ausführt, der Explorer ein Pause-Symbol am Typ und die Statusleiste einen Chip „Triggers off“ mit Erklärung.
  `GET /api/v1/triggers` meldet dann `"off": true`. Der Windows-Dienst ohne `--editor` zeigt im Browser auf
  `http://127.0.0.1:7300` eine Seite mit den Befehlen zum Bearbeiten und zum Einschalten des Editors statt JSON (der Befehl zum Neuinstallieren übernimmt die Schalter des Dienstes; `--account` und `--start` kennt der Dienst nicht, ein Hinweis nennt sie); die
  API unter `/api/v1` antwortet weiter `404` mit `editor_off`.
- **Projekt bearbeiten, während der Dienst läuft:** `runnel serve --no-triggers` lädt und zeigt die Trigger, startet
  aber keine Läufe und öffnet keinen Listener für HTTP-Trigger. So bearbeitet man ein Projekt unter dem eigenen Konto,
  während der Windows-Dienst seine Trigger ausführt, z. B. `runnel serve --no-triggers --port 7310 D:\flows`. Läufe von
  Hand aus dem Editor laufen dann mit den Rechten und Secrets des eigenen Kontos; `GET /api/v1/health` meldet
  `"scheduler": {"off": true, …}` mit Status `ok`.
- **Warnung bei kurzen Tokens der HTTP-Trigger:** Hat ein Token weniger als 32 Zeichen, melden `runnel validate`
  und der Editor `the token has fewer than 32 characters and could be guessed; use a random value of at least 32
  characters`; lauscht der Listener im Netz, steht die Warnung auch im Server-Log. Der Trigger bleibt nutzbar; `runnel validate --strict` endet damit wie bei
  anderen Warnungen mit Exit-Code 1.
- **Ausdrücke in Feldnamen von Transforms** (S83): Felder, die Namen von Feldern bestimmen – neue Felder wie `name`
  bei `core.calculate`, `core.constant`, `core.sequence`, `as` bei `core.select-fields`, `into` bei
  `core.split-field`, und vorhandene wie `name` bei `core.sort` –, werten `{{ … }}` aus, einmal vor dem Start der
  Pipeline, mit `params`, `vars` und `env`, z. B. `name: "{{ params.vatField }}"`. So stehen die Felder jedes Links
  vor dem ersten Datensatz fest. `record`, `run` und `transform` gibt es dort nicht; `runnel validate` und der Editor
  melden sie an der Position des Felds. `{{ … }}` und `${…}` lassen sich in einem Feldnamen nicht mischen. Plugins
  bekommen ihre Konfiguration wie bisher unverändert.
- **Namensraum `project` reserviert:** Er ist für die geplanten zusammengesetzten Bausteine eines Projekts vorgesehen
  (`project.<name>`). Ein Plugin mit `namespace: project` wird beim Laden mit
  `namespace "project" is reserved for the building blocks of a project` abgelehnt.
- **Listen verbinden mit `append`** (S81): `{{ append(results.listCsv.output, results.listTxt.output) }}` liefert
  eine neue Liste mit den Einträgen aller Listen in ihrer Reihenfolge, z. B. für `forEach` über die Dateien zweier
  Ordner. `nil` zählt als leere Liste; ein anderer Wert als eine Liste ist ein Fehler, der das Argument nennt.
- **Tabs im Editor verschieben und merken** (E35): Tabs lassen sich in der Leiste mit der Maus an eine andere Stelle
  ziehen (Esc bricht ab), mit Alt+Shift+← / Alt+Shift+→ oder über „Move left“/„Move right“ im Menü eines Tabs
  verschieben. Der Browser merkt sich je Projekt die offenen Tabs, ihre Reihenfolge, den aktiven Tab und die Ansicht
  je Tab (Canvas, YAML …) und öffnet sie nach dem Neuladen wieder; Dateien, die es nicht mehr gibt, fallen mit einem
  Hinweis in der Statusleiste weg. Ungespeicherte Änderungen und der Zoom werden nicht gemerkt.
- **Ausdrücke im Pfad der Ausgaben** (S79): `path` von `csv.output`, `excel.output`, `json.output` und `xml.output`
  wertet `{{ … }}` einmal je Lauf aus, bevor die Datei geöffnet wird – mit `params`, `vars`, `env`, `run` und
  `transform`, z. B. `path: "out/{{ transform.id }}.csv"` oder `out/orders-{{ formatDate(today(), 'yyyy-MM-dd') }}.csv`,
  auch zusammen mit `${…}`; wie schon im `path` der Datei-Actions. `record` gibt es dort nicht (eine Datei je Lauf),
  `runnel validate` meldet es an der Position von `path`. Ein leerer Pfad oder ein Fehler im Ausdruck bricht den Lauf
  beim Start ab.
- **Panels im Editor in der Größe ändern** (E27): Seitenleiste, Eigenschaften und das Panel unter dem Canvas (Höhe je
  Tab) lassen sich am Rand ziehen, ebenso die Teilung von Input und Output im Tab „Data“ und in „Try it“; mit der
  Tastatur über die Pfeiltasten, Doppelklick stellt den Standard wieder her. Der Browser merkt sich die Größen; in
  kleinen Fenstern geben zuerst die Eigenschaften, dann die Seitenleiste nach.
- **Eigene ID in Ausdrücken** (S78): `{{ transform.id }}` in Pipelines und `{{ action.id }}` in Workflows (in `with`
  und `forEach` einer Action) liefern die ID des eigenen Bausteins, `transform.type` bzw. `action.type` seinen Typ –
  z. B. `{ name: source, value: "{{ transform.id }}" }` in `core.constant`. Kopien eines Transforms (`copies`) haben
  dieselbe ID. In Link-Bedingungen gibt es `action` nicht; dort steht die Quelle in `result`.
- **Text für den Transform `core.log`** (S76): `message` schreibt statt des Datensatzes einen Text ins Log, für jeden
  n-ten Datensatz (`every`), auch über mehrere Zeilen und mit Ausdrücken in `{{ … }}` wie bei `core.calculate`
  (`record.…`, `params`, `vars` …), z. B. `message: "Customer {{ record.kdnr }}: {{ record.name }}"`. Die Datensätze
  gehen unverändert weiter; `fields` wirkt dann nicht (Warnung in `validate`). Lässt sich der Text für einen
  Datensatz nicht auswerten, geht dieser auf den Fehler-Link, ohne einen hält die Pipeline an. Ohne `message` bleibt
  alles wie bisher.
- **Felder des Datensatzes in Ausdrücken** (S77): In Pipelines schlägt der Editor in Ausdrücken eines Transforms mit
  eingehenden Daten `record` vor und nach `record.` die Felder der eingehenden Datensätze mit Typ (z. B. in
  `core.filter`, `core.calculate`, auch im großen Ausdruckseditor und seiner Referenz). Namen mit Leerzeichen werden als
  `record["unit price"]` eingefügt; in `core.calculate` stehen auch die zuvor berechneten Felder zur Wahl.
- **Join-Modus `allSucceeded`** (K3): Eine Action mit `join: allSucceeded` startet nur, wenn alle eingehenden Links
  gefeuert haben; ist einer tot (Vorgänger fehlgeschlagen, Bedingung falsch, Vorgänger übersprungen), wird sie sofort
  übersprungen und ihre ausgehenden Links mit ihr. Auch als Projektstandard `settings.defaultJoin: allSucceeded`;
  `joinTimeout` wirkt wie bei `all`. `all` bleibt Standard und unverändert. Das Ereignis `action.skipped` nennt den
  Grund in `message`.
- **Join-Modus im Editor** (E26): Das Schild über einer Action zeigt den Join mit Symbol (∧ `all`, ∧✔ `allSucceeded`,
  ∨ `first`, ⇉ `each`), nur wenn er vom Standard des Projekts abweicht. Das Eigenschaftsfenster bietet die vier Modi
  mit Erklärung und das Feld „Join timeout“ (`joinTimeout`, bei `all` und `allSucceeded`), das Formular von
  `project.yaml` `allSucceeded` als Standard mit einer Erklärung der Modi. Im Tab „Data“ erklärt ein durch
  `allSucceeded` übersprungener Schritt, welcher Link nicht gefolgt ist und welche Links erst danach feuerten und
  ignoriert wurden. `GET /api/v1/projects/current` liefert dazu `defaultJoin`.
- **Ausdrücke ausprobieren** (E25a, E25b): Der große Ausdruckseditor (⤢ bzw. Strg+Umschalt+E) hat unter dem Ausdruck
  den Bereich „Try it“ und wertet den Ausdruck beim Tippen aus – mit den Daten des letzten im Editor gestarteten
  Laufs, wie der Schritt sie sah („Last run“: nur die Schritte davor, bei `forEach` der gewählte Eintrag, in
  Link-Bedingungen `result` der Quelle), oder mit eigenen Daten als JSON („Own data“, nur in diesem Browser-Tab).
  Ergebnis mit Typ, die Teile mit ihren Werten wie auf der Karte eines Links, die benutzten Werte im Baum markiert,
  Fehler an ihrer Stelle im Ausdruck mit Vorschlag. `${secret:…}` wird beim Ausprobieren nie aufgelöst (`***`),
  Umgebungsvariablen des Servers werden nicht benutzt. „Try it“ lässt sich zuklappen; der Editor merkt sich das.
- **Schwelle für Fehler-Links** (S17d): `maxErrors: n` an einem Transform bricht die Pipeline ab, wenn er mehr
  als n Datensätze auf seine Fehler-Links schickt (Kopien zusammen); `settings.maxErrors` begrenzt die Fehler aller
  Transforms zusammen. Zahl ≥ 0, auch als Text oder `${…}`; ohne Angabe unbegrenzt wie bisher. `runnel validate`
  warnt bei `maxErrors` ohne Fehler-Link. Im Editor das Feld „Max errors“ unter „Execution“ eines Transforms und in
  den Settings der Pipeline (S17e).
- **Metriken für Prometheus** (S43b): `GET /api/v1/metrics` und `GET /metrics` an Server und Dienst liefern im
  Textformat von Prometheus beendete Läufe nach Status und Art des Auslösers (`runnel_runs_total`), ihre Dauer als
  Histogramm, laufende Läufe, Trigger nach Zustand, die Warteschlange der Fehler-Workflows, Größe und Zustand der
  Historie, freien Platz, den Listener der HTTP-Trigger und das Ende seines Zertifikats. Nur lokal wie `/health`, ohne
  Pfade oder Namen in den Labels. Namen und Labels sind ab 1.0 zugesagt (ADR 0029).
- **Verpasste Läufe nachholen** (S37b): Cron-Trigger mit `catchUp: latest` starten beim Start des Servers oder Dienstes
  einen Lauf für den jüngsten Zeitpunkt, der seit ihrem letzten Lauf in der Run-Historie verpasst wurde – einen, nicht
  einen je Zeitpunkt, und nur, wenn er höchstens `catchUpWithin` alt ist (Standard 24h, höchstens 168h). Der Lauf trägt
  `catchUp` mit dem verpassten Zeitpunkt (API, `runnel runs --json`). Standard bleibt `catchUp: none`; mit
  `history: none` oder `errors` warnt `runnel validate`.
- **Signatur (HMAC) im Trigger-Formular** (E24a): „Caller signs in with“ bietet „Signature (HMAC)“ mit Secret, Header, Präfix, Algorithmus, Kodierung, Liste von Werten und signierter Zeit; darunter der Header, den der Aufrufer senden muss, und ein Link auf Beispiele für GitHub, Shopify, Stripe und Slack. Meldungen zu `auth: { hmac: … }` nennen jetzt den Pfad ihres Felds, auch bei fehlenden Pflichtfeldern (z. B. `$.with.auth.hmac.header`); Zeile und Spalte bleiben gleich.
- **HMAC-Signatur für HTTP-Trigger** (S38d): `auth: { hmac: { secret: "${secret:NAME}", header: … } }` nimmt nur
  Anfragen an, deren Signatur über den rohen Body mit dem Secret stimmt – wie sie GitHub, Shopify, Stripe, Slack und
  andere für Webhooks senden. Einstellbar sind Algorithmus (`sha256`, `sha512`), Kodierung (`hex`, `base64`), Präfix,
  Signaturen in einer Liste `k=v,…` (`key`), die signierten Daten (`payload` mit `{body}` und `{timestamp}`) und ein
  Zeitstempel mit `maxAge` gegen Wiederholungen. Sonst `401`. Rezepte in KONZEPT 5.3, Beispiel
  `examples/http/triggers/github.yaml`.
- **Ergebnis der Link-Bedingungen nach dem Lauf** (E23d1, E23d2): Nach einem Lauf aus dem Editor zeigt der Canvas
  an jedem Link, ob er gefolgt ist – durchgezogen, gestrichelt mit ⊘ (nicht gefolgt) oder gepunktet mit – (nicht
  ausgewertet, z. B. weil die Quelle übersprungen wurde); Links mit `when` tragen den Wert („true“, „⊘ false“). Eine
  ausblendbare Legende erklärt die Zeichen, der Kasten des Workflows zählt die Links. Ein Klick auf das Zeichen öffnet
  eine Karte mit der Bedingung, den Werten ihrer Teile (z. B. `result.output.count = 12`) und der Quelle. Der Tab
  „Data“ nennt für einen übersprungenen Schritt seine eingehenden Links und warum sie nicht gefolgt sind, für einen
  Join den Link, der den Schritt gestartet hat. Der Server liefert die Werte über `GET /api/v1/runs/{id}/links` und
  `startedBy` in `/runs/{id}/steps/{action}` – nur im Speicher und nur für den letzten Lauf aus dem Editor; für Läufe
  aus der Historie leitet der Editor die Ergebnisse aus dem Status der Schritte ab, ohne Werte.
- **Daten je Schritt eines Workflows** (E23a, Server): Für den letzten im Editor gestarteten Lauf liefern
  `GET /api/v1/runs/{id}/steps` und `GET /api/v1/runs/{id}/steps/{action}` je Action, was sie bekommen und geliefert hat:
  `with:` nach Variablen und Ausdrücken mit dem Text aus der Datei, Secret-Felder nur als Referenz, die aufgelöste
  Connection, Ausgabe oder Fehler, Versuche, Einträge von `forEach` (`?entry=`) und mehrfache Ausführungen (`?run=`).
  Nur im Speicher, bis 1 MB je Schritt und 20 MB je Lauf (darüber gekürzt, mit Angabe der echten Länge); bekannte
  Secret-Werte sind maskiert. Der Tab „Data“ im Editor folgt mit E23b.
- **Tab „Data“ im Editor** (E23b1): Nach einem Lauf aus dem Editor zeigt der Tab „Data“ unter dem Canvas für den
  gewählten Schritt, was ihn erreicht hat (Input mit Quelle der Werte, Secrets als `***` mit Referenz, aufgelöste
  Connection) und was er geliefert hat (Output als Baum oder JSON, „Copy“), dazu den Pfad eines Werts für Ausdrücke
  („Copy path“, „{{ }}“), den Fehler gescheiterter und den Grund übersprungener Schritte und das Log des Schritts.
  Knoten mit Daten tragen das Zeichen `{ }`; „Show data“ im Panel öffnet den Tab.
- **Tab „Data“: Tabelle und Einträge** (E23b2): Output zusätzlich als Tabelle (erste Liste von Objekten); bei `forEach`
  „All entries“ oder ein einzelner Eintrag mit eigenem Input, Output und Log (‹ ›, Auswahl, Leiste; ein gescheiterter
  Eintrag wird sofort gezeigt), am Knoten die Zahl der Einträge „· N“; mehrfach ausgeführte Schritte „Run N of M“.
  Im Input „+ N defaults“ (Felder mit Standardwert) und lange Texte gekürzt mit „Show all“. Ein Hinweis nennt vom
  Server gekürzte Daten (Grenze je Schritt) und Schritte ohne Daten wegen der Grenze des Laufs.

- **Katalog der Connection-Typen** (E15e, Issue #264): `runnel catalog --json` und `runnel-catalog.json` nennen je
  Connection-Typ zusätzlich `example` (eine vollständige Connection-Datei), `errors` (wann das Verbinden scheitert,
  z. B. unbekannter Host-Key oder nicht vertrautes Zertifikat) und `test` (was „Test connection“ prüft);
  `runnel catalog sftp` zeigt sie als „Errors“, „Test connection“ und „Example“.
- **Hilfe zu Connection-Typen im Editor** (E15g): F1 oder „?“ neben dem Typ im Formular einer Connection öffnet die
  Hilfe des Typs mit Feldern nach den Gruppen des Formulars, „Test connection“, „Errors“ und „Example“ mit „Copy
  example“; „Test connection“ nennt im Tooltip, was der Test prüft. „New → Connection“ zeigt je Typ Beschreibung und
  „Test“ bzw. „No test“ und unter den Karten den Test des gewählten Typs; „?“ an einer Karte und F1 öffnen die Hilfe.
  Das Feld `connection` eines Schritts hat ein „?“ für die Hilfe seines Connection-Typs. Die Suche der Hilfe heißt
  „Search help“ und findet auch Connection-Typen. `GET /api/v1/catalog` liefert dafür `connectionTypes` (mit `plugin`
  bei Typen von Plugins).

- **Secrets über die API setzen und löschen** (S39g1): `PUT /api/v1/secrets/{name}` setzt oder ersetzt einen Wert im
  lokalen Store des Projekts, `DELETE /api/v1/secrets/{name}` löscht ihn – nur für die Quelle `local`, nicht beim
  Windows-Dienst (dort `runnel secret set --service` als Administrator); Werte stehen nie in Antwort oder Log.
  `GET /api/v1/secrets` nennt zusätzlich die Änderungszeit, nicht mehr genutzte Werte und ob der Store lesbar und
  schreibbar ist. Die Oberfläche im Editor folgt mit S39g2.
- **Secrets im Editor setzen** (S39g2): Unter einem Secret-Feld steht je Environment, woher der Wert kommt und was zu
  tun ist – für den lokalen Store „Set value…“, „Replace value…“ und „Delete value“ (mit Rückfrage), für `env` die
  Erklärung, für `inline` die Warnung mit „Open dev.yaml“, bei nicht lesbarem Store die Meldung mit „Check again“. Der
  Dialog „Set value“ zeigt den Wert nie, auch nicht beim Tippen; Einfügen ist erlaubt, Zeilenumbrüche bleiben. Das
  Formular von `project.yaml` zeigt im Abschnitt „Secrets“ alle Secrets mit ihrem Stand je Environment, Filtern „All ·
  Missing · Plain text · Not used“ und nicht mehr genutzte Werte zum Löschen; der Explorer zeigt an `project.yaml` die
  Zahl der fehlenden Werte.
- **Editor startet schneller:** Canvas, Code-Editoren und Markdown-Ansicht werden erst bei Bedarf geladen; der erste
  Abruf ist etwa 60 % kleiner (gzip rund 200 statt 507 kB).

### Behoben

- **Sicherheitslücken in Go und `golang.org/x/net`:** Runnel wird mit Go 1.26.12 und `golang.org/x/net` v0.64.0
  gebaut (GO-2026-7049, GO-2026-7051, GO-2026-7052 in `net/http` bzw. HTTP/2).
- **Abgelehnte Anmeldung am OpenSSH-Server von Windows** (`sftp`) meldete „handshake failed: unexpected message type
  51 (expected 60)“ statt „sign-in … failed: wrong user, password or key“, z. B. bei falschem Passwort oder einem
  Benutzer ohne die Gruppe „OpenSSH Users“. `transfer.wait` versuchte es deshalb bis zum Timeout weiter, statt sofort
  zu enden.
- **Strg+S speicherte nach schneller Änderung einen alten Stand** (#556): Wer in einem Feld eines Formulars
  (Connection, Trigger, Environment, `project.yaml`) oder in den Eigenschaften am Canvas tippte und sofort speicherte,
  speicherte den Stand vor der letzten Änderung. Speichern übernimmt jetzt zuerst das Feld, in dem der Cursor steht,
  und wartet, bis alle Änderungen angekommen sind.
- **„Run“ (F5) tat still nichts** (E39), solange der Editor einen Workflow oder eine Pipeline noch prüfte oder die
  Datei Fehler hatte. „Run“ und ▾ sind dann deaktiviert, der Tooltip nennt den Grund (Anzahl der Fehler und erste
  Zeile); während des ersten Prüfens zeigt die Leiste „Checking…“ auch auf dem Canvas.
- **Klick auf eine Action im Canvas ging verloren**, wenn im selben Moment eine Änderung (z. B. aus einem Feld der
  Eigenschaften) oder das Ende eines Laufs ankam; die vorige Auswahl blieb stehen. Vor allem auf langsamen Rechnern.
- **Speichern im Editor scheiterte unter Windows mit „Access is denied“**, wenn der Server dieselbe Datei im selben
  Moment las (z. B. beim Prüfen des Projekts oder beim Neuladen der Trigger). Das Speichern versucht es jetzt bis zu
  zwei Sekunden lang erneut.
- **Name einer neuen Datei ging verloren** (Explorer): Wählte man „New“, bevor der Explorer die Dateien des Projekts
  geladen hatte, rückte die Zeile für den Namen danach in ihren Ordner (z. B. `docs/`) und vergaß, was schon getippt
  war; angelegt wurde dann `new-document.md` statt des getippten Namens. Der getippte Name bleibt jetzt erhalten.
- **Warnungen in Projektdateien stoppen keine Läufe mehr** (Folge von S88): Eine reine Warnung beim Laden des
  Projekts, z. B. `requires` eines Plugins in einem Build ohne Version (`dev`), ließ `runnel run` mit Exit-Code 2
  abbrechen und galt im Server und bei den Triggern als Problem, obwohl `runnel validate` sie durchließ. Nur Fehler
  halten ein Projekt jetzt auf; `validate` und der Editor zeigen die Warnungen weiter an.
- **Startseite in Firefox:** Das Feld „Project name“ bietet keine früher eingegebenen Namen mehr an. Firefox zeigte
  einen abgelehnten Namen in einer Liste über dem Button, und der nächste Klick auf „Create project“ schloss nur
  diese Liste.
- **Canvas verschwindet nach einer fehlgeschlagenen Prüfung:** Schlug die Prüfung einer Datei im Editor einmal fehl
  (Server kurz nicht erreichbar, Datei gerade geschrieben), war die Canvas bis zur nächsten Änderung leer, ohne
  Meldung. Jetzt bleibt der letzte Stand stehen, und die Prüfung wird bis zu dreimal wiederholt.
- **„Try it“ bei schnellem Tippen:** Eine Auswertung im Ausdruckseditor gab ihren Platz erst kurz nach der Antwort
  frei. Kamen Anfragen schnell hintereinander, konnte eine mit `429` und „other expressions are being evaluated; try
  again“ abgelehnt werden, obwohl keine andere mehr lief. Der Platz ist jetzt frei, sobald die Antwort da ist.
- **Beispiele für `auth` als gültiges YAML:** Die Hinweise in den Meldungen zu `auth` und `hmac`, die Beschreibung im
  Schema (`runnel schema trigger`, Editor) und der Kommentar in `examples/hello/triggers/greet.yaml` zeigten
  `{ token: ${env:NAME} }` ohne Anführungszeichen. Abgeschrieben war die Trigger-Datei kein gültiges YAML und wurde nicht
  geladen. Jetzt stehen die Werte in Anführungszeichen, z. B. `auth: { token: "${env:NAME}" }`.
- **Probleme eines Knotens am unteren Rand des Canvas**: Das Popover mit den Problemen eines Schritts (bei
  ausgeblendetem Panel „Properties“) hing immer unter dem Knoten und ragte bei Knoten im unteren Bereich über den
  Canvas hinaus; „Show in YAML ›“ war dann nicht erreichbar. Jetzt öffnet es oberhalb, wenn dort mehr Platz ist,
  und scrollt, wenn es höher als der Platz ist.
- **Hinweis auf ausgelassene Links beim Einfügen unter Windows**: Kopierte Actions oder Transforms, deren Links zu
  nicht kopierten Schritten fehlen, meldeten beim Einfügen „… link to other transforms left out“ nur in Linux und
  macOS. Unter Windows enthält die Zwischenablage CRLF, und der Editor erkannte seine eigene Kopie nicht mehr. Jetzt
  erscheint der Hinweis in allen Browsern unter Windows.
- **Umlaute in Parametern von `shell.powershell`**: Werte aus `params` mit Zeichen außerhalb von ASCII (z. B. ein
  Ordner „Größe“) kamen unter Windows im Skript verstümmelt an (`Gr├╢├ƒe`), weil das Startskript sie in der Codepage
  der Konsole statt als UTF-8 las. Jetzt kommen sie unverändert an, in PowerShell 7 und Windows PowerShell 5.1.
- **`matches` mit einer Liste** (K20): `{{ vars.list matches 'a' }}` meldet `invalid operation: list matches string;
  to test the entries of a list, use any(list, # matches pattern)` statt eines internen Fehlers von expr-lang
  (`interface conversion: …`); andere Typen entsprechend, z. B. `int matches string`.
- **Werte beim Start werden nicht mehr ausgewertet** (K22, Sicherheit): Ein Parameter, der beim Start übergeben wird
  (`--param`, Anfrage an einen HTTP-Trigger, Datei-Trigger, `POST /api/v1/runs`, Aufruf aus einem anderen Workflow),
  ist Daten. Bisher wurde `{{ … }}` in ihm ausgewertet, wenn die Datei ihn mit `${NAME}` verwendete, und `${…}` in ihm
  aufgelöst – z. B. gab `?P={{ env.HOME }}` an einem HTTP-Trigger den Wert einer Umgebungsvariablen zurück. Jetzt
  bleibt er Text. Innerhalb von `{{ … }}` ist `${NAME}` mit so einem Wert nur für Zahlen und `true`/`false` erlaubt
  (z. B. `{{ ${LIMIT} * 2 }}`), sonst bricht der Lauf mit `use params.NAME or vars.NAME instead of ${NAME}` ab.
  `--param 'DIR=${BASE}\in'` löst `${BASE}` nicht mehr auf; `${…}` in den `params` einer Trigger-Datei schon.
- **Feldnamen mit `{{ … }}` wörtlich genommen** (K21): `name: "{{ params.x }}"` ergab ein Feld mit genau diesem Namen,
  ohne Meldung; jetzt wird der Ausdruck ausgewertet (S83).
- **`result` in der Konfiguration einer Action dokumentiert und geprüft:** In `with` und `forEach` ist `result` das
  Ergebnis der Action, deren Link die Action gestartet hat; bei Links von mehreren Actions (Join `all`,
  `allSucceeded`) die zuletzt fertige. `runnel validate` und der Editor warnen dann und empfehlen `results.<id>`.
- **Verständliche Meldungen bei Operatoren:** Statt `invalid operation: json + json` oder `mismatched types
  []interface {} and int` nennen die Meldungen die Typen `list`, `map`, `datetime` …; `+` auf zwei Listen empfiehlt
  `append(a, b)`.
- **Neue Variablen im Editor sofort vorgeschlagen:** Eine Variable, die man in `project.yaml` oder einem Environment
  hinzufügt und speichert, schlagen die Felder mit `${…}` und der Ausdruckseditor jetzt gleich vor, auch in schon
  geöffneten Workflows und Pipelines; bisher erst nach dem Neuladen der Seite.
- **Variablen in Zeitangaben von Workflows** (K2): `timeout` und `joinTimeout` einer Action, `retry.backoff` und
  `settings.timeout` dürfen `${…}` enthalten, z. B. `timeout: ${IMPORT_TIMEOUT}` oder `${MINUTES}m`, statt mit
  `invalid duration "${T}"` abgelehnt zu werden. Wie bei Zahlenfeldern prüft `runnel validate` einen festen Wert, eine
  Variable der Start des Laufs, mit derselben Meldung und Position. Secrets sind dort nicht erlaubt; Zeitangaben der
  Trigger bleiben feste Werte.
- **Syntaxfehler in `json.input` an der richtigen Stelle** (K17): Ein Fehler in einem verschachtelten Objekt oder
  einer Liste, in einem Teil, den `records:` überspringt, oder in einem Text bzw. einer Zahl wird mit Zeile und Spalte
  der fehlerhaften Stelle gemeldet statt am Anfang des Werts; endet die Datei mitten in einem Wert, nennt die Meldung
  ihr Ende. Spalten zählen Zeichen statt Bytes (z. B. bei ä, € oder Emojis davor). Ein doppelter Schlüssel in einem
  verschachtelten Objekt hält die Pipeline jetzt an wie auf oberster Ebene, statt dass still der letzte gilt (NDJSON:
  die Zeile geht an den Fehler-Link). Ein fehlender Doppelpunkt heißt jetzt „invalid character … after object key“.
- **Meldungen der Workflow-Prüfung:** Zwei Outputs mit demselben ungültigen Namen melden jetzt auch „duplicate
  output“ (ohne Namen bleibt es bei „missing required field“). Die Meldung zu `parallel` nennt, was gilt:
  „between 1 and 64 (0 or missing: 1)“. `parallel` ohne `forEach` ergibt nur noch „only possible with forEach“,
  auch bei negativen Werten. Ein `forEach` ohne `{{ … }}` bleibt ein einziger Fehler; `row` in `with` wird dann
  nicht zusätzlich als unbekannt gemeldet.
- **Typfehler nennen das Feld** (K5): Ein Wert vom falschen Typ in einer Datei des Projekts (Workflow, Pipeline,
  Projekt, Environment, Trigger, Connection, Plugin) nennt jetzt das betroffene Feld, z. B.
  `actions[1].retry.attempts: expected an integer, got a text` statt `expected an integer, got a string`. Die Typen
  heißen wie in den übrigen Meldungen „a text“ und „true or false“ (statt „a string“, „a boolean“); Zeitangaben
  „a duration (e.g. 30s, 5m)“, `maxErrors` „a whole number of 0 or more“. Eine Liste statt einer Zuordnung (oder
  umgekehrt) heißt `actions: expected a list, got a mapping` statt „mapping was used where sequence is expected“,
  eine zu große Zahl `… is out of range (expected an integer)`. `POST /api/v1/validate` liefert dazu den Pfad des
  Felds (`path`), wie bei den übrigen Meldungen.
- **Temporäre Datei nach abgebrochenem Upload** (K15): Brach bei `transfer.upload` die Verbindung ab, war das
  `timeout` einer Datei um oder wurde der Lauf abgebrochen, blieb auf dem Server eine versteckte Datei
  `.<name>.<zufall>.tmp` zurück. Runnel löscht sie jetzt, wenn nötig über eine neue Anmeldung mit derselben Connection
  (einmal, höchstens 15 s); gelingt auch das nicht, nennt die Fehlermeldung die Datei („the temporary file … may remain
  on the server“). Gilt für `sftp`, `ftps` und `ftp`.
- **Gleichzeitiges Setzen von Secrets** (K18): Setzten oder löschten zwei Prozesse gleichzeitig Secrets desselben
  Projekts im lokalen Store (z. B. zwei `runnel secret set`, Konsole und Editor), ging eine der Änderungen verloren.
  Änderungen sperren jetzt die Datei des Projekts und warten aufeinander; nach 10 s meldet Runnel „the local secret
  store is in use by another process; try again“. Legen zwei Prozesse unter Windows gleichzeitig den Schlüssel
  (`key.dpapi`) an, entsteht genau einer.
- **`padLeft` und `padRight` mit riesiger Länge:** `padLeft('x', 2000000000)` belegte Gigabytes Speicher, die das
  Speicherbudget der Ausdrücke nicht zählte – im Lauf wie beim Ausprobieren im Editor. Die Länge ist jetzt höchstens
  1.048.576 Zeichen; darüber meldet der Ausdruck einen Fehler (`padLeft: length … is too large (at most 1048576)`).
- **Länge von Texten in Ausdrücken:** Ein Text, den ein Ausdruck erzeugt, ist höchstens 16 MiB lang; sonst endet die
  Auswertung mit „text would be longer than 16777216 bytes“. Bisher ließ sich ein Text mit Listenfunktionen oder
  `let` immer wieder verdoppeln (`reduce(1..30, #acc + #acc, 'x')` belegte 2 GiB Speicher), ebenso vervielfachten
  `join`, `replace`, `replaceRegex`, `concat`, `toJSON` und `string` ihre Argumente – im Lauf wie beim Ausprobieren
  im Editor. Geprüft wird, bevor der Speicher belegt wird. Texte, die ein Ausdruck nur weitergibt, bleiben unbegrenzt.
- **Speicher und Zeit von Ausdrücken:** Eine Auswertung erzeugt insgesamt höchstens 64 MiB Texte und Listen (sonst
  „the expression creates more than 67108864 bytes of texts and lists“); bisher belegte z. B.
  `map(1..1000, s + 'x')` mit einem Text von 1 MiB ein GiB, `split(s, '')` in einer Listenfunktion viele GiB.
  `==`, `!=`, `in`, `min` und `max` auf Listen, die dieselbe Liste vielfach enthalten, brauchten exponentiell lange;
  jetzt sind es höchstens 10.000.000 Einträge, und ein solches Ergebnis ist ein Fehler. `upper`, `lower`,
  `formatDate` (Muster höchstens 256 Zeichen), `substr`, `left`, `right`, `normalize`, `padLeft`, `padRight`,
  `matches` mit einem Muster aus einem Feld (höchstens 4.096 Zeichen), `keys` und `fromJSON` belegen nicht mehr ein
  Vielfaches ihrer Argumente. Eine Auswertung hält an, wenn der Lauf abgebrochen wird oder seine Zeit (`timeout`)
  um ist, und beim Ausprobieren im Editor nach 1 s – bisher lief sie bis zum Ende weiter. Fehlermeldungen kürzen
  große Werte.
- **Historie beim ersten Start:** Öffneten zwei Prozesse (z. B. der Dienst und `runnel run`) gleichzeitig die noch nicht
  vorhandene Historie eines Projekts, scheiterte oft einer mit „table runs already exists“ oder „database is locked“.
  Die Datei entsteht jetzt in einer temporären Datei und bekommt ihren Namen erst fertig.
- **Ausprobieren von Pfaden mit Index** (E25a): Bei Pfaden wie `results.fetch.output.items[0].custmer.name` (auch
  `[-1]`, `["key"]` oder ein Pfad als Index) nennt „Try it“ jetzt wie bei Pfaden ohne Index den leeren Teil, die
  vorhandenen Schlüssel, einen Vorschlag und die Stelle des fehlenden Namens statt nur „cannot fetch name from
  <nil>“. Ein Index außerhalb der Liste meldet „items has 2 entries, [5] is outside“.
- **Datenvorschau mit Kopien** (S44): Lief eine Eingabe (ein Transform ohne eingehende Links, z. B. aus einem Plugin)
  mit `copies: n`, las sie in „Preview data“ bis zu n × `limit` Datensätze. Die Grenze gilt jetzt für die Eingabe als
  Ganzes, alle Kopien zusammen.
- **`excel.output`:** Brach ein folgender Schritt oder der Lauf ab, während die ersten (bis zu 100) Datensätze
  geschrieben wurden, meldete `excel.output` den Abbruch als „cannot write "<datei>": …“; jetzt kommt die Meldung wie
  bei späteren Datensätzen unverändert. Ein festes Schema mit mehr als 16.384 Feldern (ohne `fields`) meldet jetzt
  schon die Prüfung „the records have … fields, a sheet has at most 16384 columns“ statt erst beim Schreiben einen
  unklaren Fehler.

### Bruch

- **Einheitliche Dateien und Namen der Bausteine** ([ADR 0032](docs/adr/0032-einheitliche-dateien-und-namen.md)):
  Bausteine werden an der Endung erkannt, ihr Name ist der Dateiname, Verweise nennen Namen statt Pfade. Eigene
  Projekte aus den Test-Releases stellt man von Hand um, ohne Übergang; Dateien im alten Layout
  sind keine Bausteine mehr, Verweise darauf scheitern mit den üblichen Meldungen.

  | Alt | Neu |
  |---|---|
  | `environments/prod.yaml` | `environments/prod.environment.yaml` (Ordner frei) |
  | `connections/erp.yaml` | `connections/erp.connection.yaml` (Ordner frei) |
  | `triggers/nightly.yaml` | `triggers/nightly.trigger.yaml` (Ordner frei) |
  | `plugins/iban/plugin.yaml` | `plugins/iban/iban.plugin.yaml` (Ordner `iban` an beliebiger Stelle) |
  | `name: …` in Workflows, Pipelines, Environments, Connections, Triggern und Plugins | entfällt; der Name ist der Dateiname ohne Endung (`project.yaml` behält `name`) |
  | Namen frei (Workflows, Pipelines, Trigger) | Kleinbuchstaben, Ziffern und `-`, beginnend mit einem Buchstaben; eindeutig je Art im Projekt |
  | Trigger `target: workflows/import.workflow.yaml` | `workflow: import` bzw. `pipeline: count` (genau eines) |
  | `core.run-workflow` `workflow: workflows/import.workflow.yaml` | `workflow: import` |
  | `core.run-pipeline` `pipeline: pipelines/count.pipeline.yaml` | `pipeline: count` |
  | `settings.onError: workflows/on-error.workflow.yaml` | `settings.onError: on-error` (fester Name, ohne `${…}`/`{{ … }}`) |
  | `allowedTargets: [workflows/import-*.workflow.yaml]` | `allowedTargets: [import-*]` |

  Ein Pfad statt eines Namens meldet den Namen (`workflow "workflows/import.workflow.yaml" is a path; use the name:
  import`), ein übrig gebliebenes `name:` den Hinweis `the name comes from the file name`. API: `GET /triggers` und das
  Formular des Triggers nennen `workflow`/`pipeline` statt `target` (`target` ist in `/triggers` der aufgelöste Pfad),
  `/references` liefert Verweise über Namen, `onError` in `/projects/current` ist ein Name
  ([docs/dev/API.md](docs/dev/API.md)). `runnel triggers` zeigt als Ziel `workflow <name>`.
- **Windows-Dienst ohne Editor:** Der Dienst bietet auf `--port` nur noch `GET /api/v1/health`, `/api/v1/version` und
  `/metrics`; der Editor und seine API antworten mit `404` und dem Code `editor_off`. Grund: Die Editor-API hat keine
  Anmeldung, und jeder Prozess auf dem Rechner hätte darüber Workflows mit den Rechten des Dienstkontos ändern und
  starten können ([Bedrohungsmodell](docs/BEDROHUNGSMODELL.md), B1). Wer den Editor im Dienst braucht, installiert
  den Dienst neu mit `runnel service install --editor`; besser ist `runnel serve --no-triggers` unter dem eigenen
  Konto. Bereits installierte Dienste haben nach dem Update ebenfalls keinen Editor mehr.

## v0.1.0-alpha.13 – 2026-11-27

Test-Release vor dem ersten Release Candidate für 1.0; fasst alles seit `v0.1.0-alpha.7` (2026-11-21) zusammen, auch
`v0.1.0-alpha.8` bis `v0.1.0-alpha.12`. Vor 1.0 ändern sich Formate und Namen noch ohne Abkündigung; ab diesem Stand
prüft der Vertragstest jede Änderung gegen diese Version (ADR 0029). `v0.1.0-rc.1` folgt nach dem manuellen Test unter
Windows mit den Korrekturen daraus.

### Neu

- **Eine Dateileiste für alle Dateien:** Jede Datei zeigt über ihrem Inhalt wie Workflows und Pipelines nur ihren
  Namen (Pfad im Tooltip) mit „Copy path“ als Symbol daneben, ohne Badge der Art. Tests und Trigger starten mit
  „▶ Run“ (F5) wie Workflows und Pipelines; aus „Run test“ und „Run target now“ wird „Run“ (#804).
- **Plugins** (ADR 0019): `kind: Plugin` mit Freigabe je Projekt (`runnel plugins trust`), Plugin-Protokoll,
  Actions, Transforms und Connection-Typen aus Plugins; Go-SDK `runnelhq/sdk-go`; Plugin-Verwaltung im Editor.
- **Run-Historie** (ADR 0026): SQLite je Projekt, `runnel runs`, Filter in `GET /api/v1/runs`, Aufbewahrung
  (`settings.history`), Liste der Läufe und Lauf aus der Historie auf dem Canvas im Editor.
- **Fehler-Workflow** (ADR 0027): `settings.onError` in Projekt, Workflow und Pipeline, `runnel run --no-on-error`.
- **JavaScript** (ADR 0028): Action und Transform `core.script` mit Code-Feldern im Editor.
- **Lokaler Secret-Store** (ADR 0022, S39d1): Quelle `local` je Projekt außerhalb des Projektordners, verschlüsselt mit
  AES-256-GCM, Schlüssel aus `RUNNEL_MASTER_KEY` (32 Byte in Base64); `runnel secret set/list/delete` mit
  `--from-file` und `--base64`; `secretStore: local` ist wieder setzbar. Unter Windows ohne `RUNNEL_MASTER_KEY` ein
  mit DPAPI geschützter Schlüssel (S39d2); Store des Windows-Dienstes mit `--service`, den `runnel service run` liest;
  `runnel secret missing` nennt je Environment die nicht gesetzten Secrets (Exit-Code 1 bzw. 2 wie `validate`).
- **Connections und Secrets** (ADR 0022): Secret-Quellen `env` und `inline`, Connection-Typen `sqlite`, `sqlserver`,
  `postgres`, `http`, `smtp` (mit OAuth2), `sftp`, `ftps`, `ftp`; Test von Connections und Formular im Editor.
- **Neue Bausteine:** `db.*` (SQL ausführen, Tabellen lesen und schreiben, Upsert, Lookup, `db.query`), `http.request`
  mit Paginierung und Download, `core.check`, `shell.run` und `shell.powershell` (ADR 0023), `mail.send`,
  `transfer.*`, `archive.create`/`archive.extract`, `file.read`/`file.write`, `file.list` als Transform,
  `json.input`/`json.output`, `excel.input`/`excel.output` (ADR 0024), `xml.input`/`xml.output`, `core.calculate`,
  `core.dedupe`, `core.sequence`, `core.map-values`, `core.split-field`, `core.stream-lookup`, `core.merge-join`;
  Funktionen `concat()`, `basename()`, `dirname()`, `ext()`, `replaceRegex()`; in der Referenz der Ausdrücke neu
  `int()`, `float()`, `string()`, `toJSON()`, `fromJSON()`, `abs()`, `ceil()`, `floor()`, `min()`, `max()`,
  `hasPrefix()`, `hasSuffix()`, `first()`, `last()`, `keys()` und die Listen mit Bedingung (`all`, `any`, `count`,
  `find`, `groupBy`, `sortBy`, `reduce` …).
- **Einheitliche Parameter** der Bausteine (ADR 0025): `ifExists`, `ifMissing`, `format`, `maxRecords` u. a.
- **Schemas der Dateiarten:** `runnel schema <art>` und `GET /api/v1/schemas/{kind}`.
- **Referenz je Version:** `runnel catalog --json` mit Connection-Typen, `runnel catalog --expressions`,
  `runnel-catalog.json` und `runnel-expressions.json` im Release; Ergebnisse, Fehler und Grenzen in den Descriptoren.
- **Betrieb:** `GET /api/v1/health` und `runnel health` für Monitoring; Server-Log als `text` oder `json`.
- **Editor:** Icons aller Bausteine, Listen im Panel, Kopieren und Einfügen, Markdown-Dokumente, Reference und
  Variables, Vervollständigung im YAML-Editor, Formulare für Trigger, Environments und `project.yaml`, viele offene
  Dateien, Link teilen, Hilfe je Baustein mit Suche (Strg+K).
- **Bilder und Binärdateien im Editor:** PNG, JPEG, GIF, WebP und SVG öffnen als Bild mit Abmessungen und
  Dateigröße statt als Text; andere Binärdateien zeigen „Binary file – can't be shown“. Der Server erkennt
  Binärdateien zusätzlich am Inhalt (Nullbytes, weder UTF-8 noch Windows-1252) und antwortet mit `415`.
- **Neues Projekt:** `runnel init [ordner] [--name] [--force]` legt `project.yaml`, die Ordner `workflows/`,
  `pipelines/`, `triggers/`, `environments/` und `connections/`, das Environment `dev`, einen Beispiel-Workflow und
  `.gitignore` an. Ein nicht leerer Ordner wird abgelehnt (Exit-Code 2); mit `--force` kommen nur die fehlenden
  Dateien hinzu, vorhandene bleiben unverändert.
- **Neues Projekt im Editor:** `runnel serve` in einem Ordner ohne Projekt startet trotzdem; der Editor zeigt „No
  project here“ und legt mit „Create project“ ein Projekt wie `runnel init` im Ordner des Servers an (einen nicht
  leeren Ordner nur mit „Add to the existing files“), danach öffnet er den Beispiel-Workflow – ohne Neustart des
  Servers. Bis dahin meldet `GET /api/v1/health` den Status `degraded` mit der Prüfung `project`.
- **Abkündigen** (ADR 0029): umbenannte Felder gelten unter beiden Namen, `validate` warnt mit Ersatz; im Katalog
  tragen sie `deprecated` und `x-runnel-replacement`. Abgekündigt ist noch nichts.
- Relative Pfade beziehen sich auf den Projektordner (ADR 0020); dynamische Ziele mit `allowedTargets`.
- **Zeitlimit für `core.script`:** `timeout` in der Action (Standard 1 min) und im Transform für `init` und `end`
  (Standard 1 min je Teil; ADR 0028, Nachtrag R5b).
- **Zahlenfelder mit Variablen:** Alle Zahlenfelder der Bausteine nehmen eine Zahl oder `${…}` an, in Actions auch
  `{{ … }}` – z. B. `commitSize`, `cache`, `every`, `maxFiles`, `paginate.maxPages`, `retryAfter.maxRetries`
  (ADR 0014, Nachtrag R5b2). Ein Text, der keine Zahl ist, meldet `field "commitSize": expected a whole number, got
  "abc"`: als Zahl in der Datei schon `runnel validate` (auch bei `count`, `start`/`step`, `status`, `maxRows` und
  `maxRecords`, bisher erst im Lauf), aus einer Variablen der Start des Laufs (Pipeline: Exit-Code 2 statt 1).
- **Ausgaben:** `shell.run`/`shell.powershell` liefern `output.durationMs` (Laufzeit als Zahl in Millisekunden),
  `archive.create` `output.count` (beide ersetzen bisherige Felder, siehe „Bruch“).

### Behoben

- Lauf-IDs sind monoton, auch in derselben Millisekunde.
- `runnel run` meldet einen erfolgreichen Lauf mit `--history errors` oder `none` (bzw. `settings.history.cli`)
  nicht mehr gelegentlich als fehlgeschlagen (Exit-Code 1, mit Start des Fehler-Workflows), wenn er sehr schnell endet.
- HTTP-Trigger mit `response: run` und `history: errors` oder `none` antworten bei einem sehr schnell beendeten Lauf
  ohne `http.response` nicht mehr gelegentlich erst nach dem Timeout mit 504, sondern mit der Antwort des Laufs.
- `GET /api/v1/runs?status=…` und die Zahl laufender Läufe im Editor zählen einen gerade beendeten Lauf nicht mehr
  als laufend, solange die Run-Historie noch nicht geschrieben ist.
- Kodierung einer Datei bleibt beim Speichern im Editor erhalten; Standardwerte in Variablen.
- Exakte Zahlen und Datumswerte in Body, Params und Rows; `transform.init` schickt leere Listen als `[]`.
- Mehrere Fehler im Editor: Umbenennen und Einfügen von Transforms ändern alle Ziele, `core.filter` mit `else`,
  Binärdateien werden nicht geöffnet, Tab-Leiste mit vielen Dateien, Lesbarkeit im dunklen Farbschema.
- `runnel run` endet bei einem falschen Aufruf (unbekanntes Flag, fehlende Datei als Argument, `--param` ohne Wert)
  mit Exit-Code 2 („nicht gestartet“) wie in der Hilfe beschrieben, nicht mit 1 („fehlgeschlagen“).
- `core.stream-lookup` nimmt bei `maxRecords` eine Variable `${…}` an wie `core.to-result`.

### Bruch

Bewusste Änderungen aus der Durchsicht der Namen und Standardwerte vor 1.0 (R5a, R5b, R5c, ADR 0029). Alte Namen sind
unbekannte Felder (`unknown field "…"`) bzw. Flags (`unknown flag`), alte Werte ungültige Werte mit den erlaubten; einen
Hinweis auf den neuen Namen gibt es nicht:

- **Exit-Codes:** Ein falscher Aufruf endet bei allen Befehlen mit 2 statt 1, bei `runnel health` mit 3.
  `runnel validate` und `runnel triggers` enden mit 2, wenn nichts geprüft werden konnte (Pfad fehlt, kein Projekt,
  ungültiges `--param`/`--environment`); 1 heißt nur noch „Fehler gefunden“.
- **Ausdrücke:** Nur die Funktionen der Referenz (`runnel catalog --expressions`) sind aufrufbar; andere Built-ins von
  expr-lang wie `date()`, `duration()`, `type()` oder `repeat()` sind ein Fehler mit ähnlichen Funktionen
  (ADR 0006, Nachtrag R5a).
- **HTTP-Trigger:** `with.maxConcurrent` hat den Standard 4 statt „keine Grenze“; `maxConcurrent: 0` hebt die eigene
  Grenze ausdrücklich auf. Die Antwort `202` enthält nur noch `runId`, das Feld `status` mit dem Pfad des Laufs
  entfällt (ADR 0018, Nachtrag R5a).
- **Datei-Trigger:** Der überwachte Ordner heißt `with.folder` (wie bei `file.list`) statt `with.path`.
- **forEach:** `stopOnError` heißt `continueOnEntryError` mit umgekehrter Bedeutung (Standard `false`):
  `stopOnError: false` wird zu `continueOnEntryError: true` (ADR 0008, Nachtrag R5a).
- **`file.write`:** Die Kodierung `utf-16le` heißt `utf-16` wie in `csv.output` und `file.read`.
- **`core.stream-lookup`:** `maxRecords` ist Text (wie bei `core.to-result`); im Katalog Typ `string`.
- **Secret-Quellen:** `secretStore` nimmt nur noch `env` und `inline` an; `shared` entfällt, `local` kommt mit dem
  lokalen Secret-Store (S39d) zurück (ADR 0022, Nachtrag R5a).
- **HTTP-Trigger:** `with.maxConcurrent` heißt `with.maxConcurrentRuns` wie `settings.maxConcurrentRuns`
  (ADR 0018, Nachtrag R5b).
- **`project.yaml`:** `workflow.defaultJoin` heißt `settings.defaultJoin`; den Block `workflow:` gibt es nicht mehr
  (ADR 0003, Nachtrag R5b).
- **`file.exists`, `transfer.exists`:** `include: all|files|folders` (Standard `all`) wie bei `file.list` statt
  `kind: any|file|folder`.
- **Connections `postgres`, `sqlserver`:** `connectTimeout` heißt `timeout` wie bei den übrigen Typen.
  **`smtp`:** `auth: password` heißt `auth: basic` wie bei `http`; unbekannte Werte von `auth` sind ein Fehler
  (ADR 0022, Nachtrag R5b).
- **`shell.run`, `shell.powershell`:** `json: true` heißt `format: json`, der Wert steht in `output.value` statt
  `output.json`; `output.duration` (Text) ist `output.durationMs` (Zahl) (ADR 0023, Nachtrag R5b).
- **`core.generate-rows`:** `rows` heißt `count`, `rowNumberField` heißt `numberField`. **`core.split-field`:**
  `rows: true` heißt `asRecords: true`, `indexField` heißt `numberField`. **`core.run-pipeline`:** `rows` heißt `records`,
  die zurückgegebenen Datensätze stehen in `output.records` statt `output.rows` (ADR 0025, Nachtrag R5b).
- **`core.switch`:** `default` heißt `else` wie bei `core.filter`.
- **Pipelines:** `distribution: distribute` heißt `distribution: roundRobin`.
- **`archive.create`:** `output.files` heißt `output.count`.
- **Standardwerte:** `maxWait` von `file.wait` und `transfer.wait` ist 1 h statt „unbegrenzt“ (`0`: bis zum Timeout der
  Action); `core.script` endet nach 1 min (`timeout`); `transfer.download` lädt Dateien bis 1 GB (`maxSize`) statt ohne
  Grenze.
- **CLI:** `--env` heißt `--environment` (`runnel run`, `runnel validate`) wie `environment` in Triggern und der API;
  `runnel health --service <name>` heißt `--service-name <name>`, damit `--service` überall ein Schalter für das
  Dienstkonto ist (wie bei `runnel plugins trust --service`).
- **API und `runnel runs --json`:** Ein Lauf (`GET /api/v1/runs`, `GET /api/v1/runs/{id}`) nennt Start und Ende
  `startedAt` und `finishedAt` statt `started` und `finished`, ebenso je Action; der Name des Workflows bzw. der
  Pipeline heißt `name` statt `workflow`. `GET /api/v1/health` (und `runnel health --json`): `uptime` heißt
  `uptimeSeconds`, `runs.lastFailed.file` heißt `path`.
- **Typen von Parametern und Outputs:** dieselben wie bei Feldern in Pipelines – `string`, `int`, `decimal`, `float`,
  `bool`, `date`, `datetime`, `json` – statt `integer`, `number`, `boolean` (ADR 0007, Nachtrag R5c); neu sind damit
  `decimal` (exakt), `date` und `datetime`. `bool` nimmt auch `1`/`0` und `yes`/`no` an.

## Frühere Versionen

Die Vorabversionen bis `v0.1.0-alpha.7` sind mit ihren Hinweisen unter
[GitHub Releases](https://github.com/runnelhq/runnel/releases) beschrieben. Dieser Changelog beginnt danach.
