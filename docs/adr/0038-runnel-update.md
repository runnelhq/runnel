# ADR 0038: Runnel selbst aktualisieren (`runnel update`)

- **Status:** Angenommen
- **Datum:** 2027-01-02
- **Bezug:** [ADR 0026 – Run-Historie](0026-run-historie.md), [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0030 – Vorlagen aus einem Katalog](0030-vorlagen-katalog.md),
  [ADR 0036 – Zustand zwischen Läufen](0036-zustand-zwischen-laeufen.md); Konzept Kap. 13; Issues #1057 (S169), #603 (S123)

## Kontext

Ein Update tauscht nur die `runnel.exe`. Heute geht das von Hand nach der README („Aktualisieren“): laden, Prüfsumme
vergleichen, Projekt mit der neuen Version prüfen, Dienst stoppen, Datei umbenennen und ersetzen, Dienst starten. Das
Konzept sieht dafür `runnel update` vor, ohne Einzelheiten. Wer Runnel auf mehreren Rechnern betreut, braucht einen Befehl,
der diese Schritte zuverlässig ausführt und bei einem Fehler den alten Stand wiederherstellt.

Runnel lädt damit erstmals ein Programm aus dem Netz und startet es, auf Servern mit Administratorrechten. Das ist eine neue
Netzwerk- und Sicherheitsgrenze und braucht diese ADR.

`SHA256SUMS` liegt im selben Release wie die Archive. Die Datei erkennt einen defekten Download, aber kein ausgetauschtes
Release. Jedes Archiv hat schon eine signierte Herkunftsbestätigung (Sigstore), die man heute mit der GitHub CLI prüft.

Leitsatz: **Unbeaufsichtigt wird nur installiert, dessen Herkunft geprüft ist.**

| Variante | Vorteil | Nachteil |
|---|---|---|
| A: erst mit Herkunftsprüfung veröffentlichen | ein Schritt, von Anfang an streng | die Abhängigkeit (rund 60 Module, 3 MB mehr Download) kommt, bevor die Automatik gebraucht wird |
| B: nur Prüfsumme, auch unbeaufsichtigt | sofort automatisch | ein ausgetauschtes Release landet ohne Zutun auf allen Rechnern |
| **C: erst Prüfsumme mit Rückfrage, dann Herkunft, dann unbeaufsichtigt** | früh nutzbar; jede Stufe ergänzt die vorige | bis zur Härtung bestätigt ein Mensch jedes Update |

Gewählt ist **C**.

## Entscheidung

### 1. Befehl

| Aufruf | Wirkung |
|---|---|
| `runnel update --check` | nennt installierte und neueste Version, ändert nichts |
| `runnel update` | lädt die neueste Version, prüft sie, fragt nach und tauscht die exe |
| `runnel update --prerelease` | bezieht Vorabversionen ein (`-alpha`, `-beta`, `-rc`), auch mit `--check` |
| `runnel update --version 1.3.0` | nimmt genau diese Version, auch eine Vorabversion |
| `runnel update --from <zip>` | nimmt ein Archiv vom Datenträger; `SHA256SUMS` des Releases liegt daneben |
| `runnel update --rollback` | kehrt zur vorigen exe zurück |

- **Nur auf Aufruf:** Server und Dienst suchen nie selbst nach Updates und laden nichts.
- **Rückfrage:** Vor dem ersten Start der neuen exe zeigt der Befehl Version, Quelle und betroffene Dienste und fragt nach.
  Ohne Konsole bricht er ab. `--yes` gibt es erst mit Stufe 3 (Abschnitt 7).
- **Version:** die neueste stabile Version derselben Major-Version. Eine neue Major-Version und eine ältere Version nur
  ausdrücklich mit `--version`. Ein Build ohne Version (`dev`) aktualisiert sich nicht.
- **Vorabversionen** mit `--prerelease`: die neueste Version nach SemVer, ob stabil oder nicht. Nach `1.3.0-rc.2` kommt so
  auch `1.3.0`, und `alpha.10` ist neuer als `alpha.9`. Eine Vorabversion der nächsten Major-Version gehört nicht dazu.
  - Der Schalter gilt nur für diesen Aufruf, Runnel merkt ihn sich nicht. Ohne ihn bietet der Befehl auch auf einer
    Vorabversion nur neuere stabile Versionen an; er geht nie von selbst auf eine ältere zurück.
  - Die Rückfrage kennzeichnet eine Vorabversion und sagt, dass für sie keine Zusagen gelten (ADR 0029). Alle Prüfungen,
    Sicherung und Rückweg sind dieselben.
  - Zusammen mit `--version`, `--from` oder `--rollback` ist der Schalter ein Fehler, dort steht die Version schon fest.
- `--json` bei allen Aufrufen.

| Exit-Code | Bedeutung |
|---|---|
| 0 | aktualisiert oder schon aktuell |
| 1 | Update gescheitert; die Meldung sagt, ob die alte Version wieder läuft |
| 2 | nicht begonnen: falscher Aufruf, fehlende Rechte, keine Konsole, Rückfrage verneint, Quelle nicht erreichbar |
| 3 | **Archiv abgelehnt**, nichts geändert: Prüfsumme, später auch Herkunft |
| 4 | nur `--check`: Es gibt eine neuere Version |

### 2. Zusage

`runnel update` ist ein gewöhnlicher Befehl und nach ADR 0029 zugesagt. Zugesagt ist: **Installiert wird nur, was die
Prüfungen besteht, und diese können strenger werden.** Ein Archiv, das eine spätere Version ablehnt, ist also kein Bruch; es
endet mit demselben Exit-Code 3. Erreicht die Prüfung eine nötige Adresse nicht, gilt das nicht als bestanden.

### 3. Laden und Prüfen

- Die Liste der Versionen kommt von der GitHub-API, Archiv und `SHA256SUMS` aus dem Release von `runnelhq/runnel`. Nur
  HTTPS. Weiterleitungen nur zu einer festen Liste von Hosts, weil GitHub Dateien eines Releases von einem anderen Host
  liefert; die Regel „nur derselbe Host“ aus ADR 0030 passt hier nicht.
- Feste Grenzen für Größe und Zeit. Aus dem ZIP wird nur `runnel.exe` gelesen, ebenfalls mit Grenze.
- Die neue exe liegt bis zum Tausch im Ordner der alten, nicht im Temp-Ordner. So kann sie zwischen Prüfung und Start nur
  ändern, wer auch die installierte exe ändern könnte.
- Die geladene exe muss die erwartete Version nennen (`version --short`).
- Ein eigener Spiegel im Firmennetz ist nicht Teil der ersten Version; dort hilft `--from`.

### 4. Prüfung des Projekts

Vor dem Tausch prüft die neue exe die Projekte der Dienste, die diese exe starten (`validate`). Das Update bricht nur ab, wenn
sie Fehler in Dateien meldet, die mit der alten Version fehlerfrei sind. Ein ohnehin defekter Trigger hält es nicht auf.

### 5. Tausch

1. Alle **laufenden** Dienste stoppen, die diese exe starten. Laufende Runs bekommen wie bei `service stop` die Zeit aus
   `--stop-timeout` und werden danach abgebrochen; die Rückfrage nennt ihre Zahl, soweit bekannt.
2. Daten sichern (Abschnitt 6).
3. `runnel.exe` in `runnel-old.exe` umbenennen, neue Datei an ihre Stelle. Eine frühere `runnel-old.exe` wird ersetzt; ist sie
   noch in Benutzung, bricht das Update schon vor Schritt 1 ab.
4. Die zuvor laufenden Dienste starten. Gestoppte bleiben gestoppt.
5. Kontrolle: Jeder Dienst läuft, nennt in `/health` die neue Version und hat keine neuen Probleme bei Scheduler, Triggern
   und Historie. Gescheiterte Läufe zählen nicht, sie können andere Ursachen haben.

Scheitert Schritt 3, 4 oder 5, kommt der alte Stand von selbst zurück. `runnel serve` und `runnel run`, die gerade laufen,
behalten die alte Version bis zu ihrem Ende; der Befehl weist darauf hin.

Unter Linux tauscht der Befehl nur die Datei und hält `runnel-old` bereit. Den Neustart übernimmt der Benutzer.

### 6. Daten beim Rückweg

Historie (`runs.db`) und Zustand (`state.db`) tragen eine Version ihres Formats. Hebt eine neue Runnel-Version es an, öffnet
die alte die Datei nicht mehr.

- Die neue exe nennt die Formate, die sie schreibt (neue Schlüssel in `runnel version --json`). Nur wenn eines höher ist als in
  der vorhandenen Datei, sichert das Update diese bei gestopptem Dienst. Reicht der Platz nicht, bricht es ab.
- **Automatischer Rückweg:** Die exe kommt zurück, und jede Datei, deren Format angehoben wurde, aus der Sicherung. Läufe, die
  seit dem Start der neuen Version liefen, fehlen dann in der Historie, und ihr Zustand ist zurückgesetzt: Ein Lauf kann
  Daten noch einmal verarbeiten. Der Befehl sagt das.
- **`--rollback` von Hand:** nur die exe. Ist das Format einer Datei zu neu für die alte Version, lehnt der Befehl ab und
  nennt den Grund, statt neuere Daten zu verwerfen.
- Gesichert werden die Daten der Dienste. Daten anderer Benutzer (`runnel serve`, `runnel run`) kennt der Befehl nicht.

### 7. Stufen

| Stufe | Inhalt |
|---|---|
| 1 | `--check`, `--prerelease`, Update mit Prüfsumme und Rückfrage, Tausch mit Diensten, Sicherung, Rückweg |
| 2 | **Herkunftsprüfung**, immer aktiv und nicht abschaltbar |
| 3 | `--yes` für geplante Aufgaben |

Stufe 3 setzt Stufe 2 voraus. Bis dahin sagt die Rückfrage, dass die Herkunft nicht geprüft ist, und nennt den Befehl
`gh attestation verify`.

**Stufe 2** ist mit Sigstore geplant, den Bestätigungen, die der Release-Workflow schon erzeugt:

- Geprüft werden: SHA-256 des Archivs, Zertifikat und Eintrag im öffentlichen Protokoll, die Art der Bestätigung (Herkunft,
  nicht SBOM), der Workflow `release.yml` von `runnelhq/runnel` auf `main` oder einem Tag `v…`, und dass der Name des Archivs zur
  angeforderten Version und Plattform passt. Ohne den letzten Punkt ließe sich eine echte, aber alte Version als neue ausgeben.
- Die öffentlichen Schlüssel von Sigstore stecken in der exe und werden über dessen Verfahren (TUF) erneuert. Ohne diese
  Verbindung gelten die eingebauten; passen sie nicht mehr, wird das Archiv abgelehnt.
- Die Bestätigung liegt als Datei im Release, damit `--from` ohne Netz auskommt. Die Datei kommt schon vor Stufe 2 dazu
  (eigener Schritt, S171, #1066), damit möglichst viele Versionen sie haben.
- Über die Abhängigkeit `sigstore-go` wird mit Stufe 2 endgültig entschieden, als Nachtrag mit aktuellen Messwerten.

## Sicherheit

- **Neue ausgehende Verbindung:** nur beim Aufruf des Befehls, nur zu GitHub (Stufe 2: auch zu Sigstore). Die Anfragen
  enthalten keine Angaben über Projekt oder Rechner; der `User-Agent` nennt nur `runnel/<version>`.
- **Ausgetauschtes Release:** In Stufe 1 nicht erkennbar, wie heute beim Vergleich mit `SHA256SUMS`. Deshalb Rückfrage und
  kein unbeaufsichtigter Betrieb. Unveränderliche Releases bei GitHub verkleinern die Lücke, eine Einstellung des
  Repositorys; vorher ist zu prüfen, ob der Release-Workflow damit zurechtkommt.
- **Nicht abgedeckt, auch nicht durch Stufe 2:** Wer in `main` schreiben und ein Release starten kann, erzeugt eine gültige
  Bestätigung. Dagegen helfen geschützter Branch, Review und Zwei-Faktor-Anmeldung.
- **Rechte:** Der Tausch braucht Schreibrecht auf den Ordner der exe, bei Diensten Administratorrechte. Runnel fordert sie
  nicht selbst an. Das Dienstkonto bekommt kein Schreibrecht auf die exe; weder API noch Editor noch ein Trigger können ein
  Update starten.
- **Sicherungen** enthalten Daten von Läufen und bekommen die Rechte des Originals.
- **Tests der Ablehnungen:** falsche Prüfsumme, fehlende Zeile in `SHA256SUMS`, andere Version in der exe, zu große Datei,
  Zeitlimit, Weiterleitung auf einen fremden Host, Aufruf ohne Konsole.
- Eintrag im Bedrohungsmodell (A5 Lieferkette) mit der Umsetzung.

## Konsequenzen

- Ein Befehl statt sechs Schritten, mit Rückweg. Die Anleitung in der README bleibt für Rechner, auf denen er nicht passt.
- Bis Stufe 3 kann eine geplante Aufgabe neue Versionen nur melden (`--check`). Wer früher automatisch verteilen will, prüft
  die exe selbst und nutzt Ansible oder ein RMM-Werkzeug (#506).
- Keine neue Abhängigkeit in Stufe 1.
- Jede künftige Anhebung des Formats von `runs.db` oder `state.db` erschwert den Rückweg und sollte selten bleiben.
- Eine Pause der Trigger (#603) kann später das Warten auf laufende Runs und eine Kontrolle ohne neue Läufe ermöglichen.
- Der portable Modus (#1058) bleibt unberührt: Getauscht wird nur die exe, nicht die Daten daneben.

## Verworfen

- **Eigener Signaturschlüssel (Ed25519):** ohne neue Abhängigkeit, aber ein Geheimnis, das man verwahren und wechseln muss. In
  GitHub abgelegt schützt er kaum gegen ein gekapertes Repository; offline wird jedes Release Handarbeit.
- **GitHub CLI aufrufen:** hält die exe klein, müsste aber auf jedem Rechner installiert sein.
- **Authenticode als einzige Prüfung:** braucht ein Zertifikat und gilt nur für Windows. Als Signatur der exe bleibt es ein
  eigenes Thema (Bedrohungsmodell R5).
- **Kennzeichnung als experimentell:** unnötig. Herkunftsprüfung und `--yes` kommen dazu, ohne Zugesagtes zu ändern.
- **Gespeicherter Kanal (`stable`/`unstable`):** Ein Rechner bliebe unbemerkt auf Vorabversionen. Eine geplante Aufgabe nennt den
  Schalter in ihrem Aufruf, dort ist er sichtbar.
- **Update durch den Dienst selbst:** Der Dienst bräuchte Schreibrecht auf sein eigenes Programm.

## Abstimmung

Besprochen am 2026-12-31 bis 2027-01-02: erste Version ohne Herkunftsprüfung, keine Kennzeichnung als experimentell,
Sigstore als spätere Härtung, `--yes` erst danach, ein Schalter für Vorabversionen.

Beim Ausarbeiten dazugekommen und bestätigt (2027-01-02):

1. Die Exit-Codes (Abschnitt 1).
2. Abbruch nur bei Fehlern, die die alte Version nicht meldet (Abschnitt 4).
3. Laufende Runs werden vorerst wie bei `service stop` behandelt (Abschnitt 5).
4. Daten nur beim automatischen Rückweg zurücksetzen, mit der Folge möglicher doppelter Verarbeitung (Abschnitt 6).
5. Kein eigener Spiegel in der ersten Version (Abschnitt 3).
6. Der Name `--prerelease` (Abschnitt 1).

## Nachtrag 2027-01-02 (S169b)

- `--rollback` tauscht beide Programme: Das bisher installierte liegt danach als `runnel-old.exe` da, ein zweites
  `--rollback` kehrt zu ihm zurück.
- `runnel-old.exe` nimmt selbst `--rollback` an, aber kein Update. So gibt es einen Rückweg, wenn das installierte Programm
  nicht startet oder den Befehl noch nicht kennt.
- Ein zu großes Archiv ist abgelehnt (Exit-Code 3). Eine Weiterleitung auf einen fremden Host oder ein Zeitlimit heißt, dass
  nichts zum Prüfen ankam (Exit-Code 2).
- Mit `--json` stehen Rückfrage und Hinweise auf stderr, auf stdout nur das Ergebnis.

## Nachtrag 2027-01-02 (S169c)

- Eine Version, die in `runnel version --json` keine `formats` nennt (bis 1.2), schreibt Format 1.
- Antwortet ein laufender Dienst schon vor dem Update nicht, fehlt der Vergleich. Dann genügt, dass er danach mit der neuen
  Version antwortet. Ein defekter Dienst hält so weder Update noch Rückweg auf.
- Prüfung der Projekte, Formate und Kontrolle gelten auch für `--rollback`. Startet das installierte Programm nicht, entfällt
  der Vergleich der Projekte.
- Lehnt eine dieser Prüfungen ab, ist das ein gescheitertes Update (Exit-Code 1); die Meldung sagt, dass nichts geändert ist.
- Ab dem Stoppen der Dienste unterbricht Strg+C den Befehl nicht mehr, damit kein Dienst gestoppt bleibt.
- Eine Version, die nach dem Update nicht läuft, bleibt nach dem Rückweg nicht als `runnel-old.exe` liegen.

## Nachtrag 2027-01-02 (S169d)

- Gesichert werden die Dateien der **laufenden** Dienste. Ein gestoppter Dienst öffnet seine Dateien erst, wenn ihn später
  jemand mit der neuen Version startet; einen automatischen Rückweg gibt es dann nicht.
- Die Sicherung liegt als `<datei>.before-update` neben dem Original. Nach einem gelungenen Update wird sie gelöscht, damit
  keine Daten von Läufen länger bleiben, als die Aufbewahrung der Historie erlaubt. Scheitert der Rückweg, bleibt sie liegen,
  und die Meldung nennt sie.
- Frei bleiben müssen die Größe aller Sicherungen und 100 MB.
- Zurück kommt nur eine Datei, deren Format sich wirklich geändert hat. Die anderen behalten ihre neuen Läufe.
