# Bedrohungsmodell

Stand: 2027-01-01, gilt für 1.2. Dieses Dokument fasst zusammen, was Runnel schützt, wem es vertraut, wo Angriffe ansetzen
können und welche Maßnahmen dagegen wirken. Die Entscheidungen selbst stehen in den ADRs (Abschnitte „Sicherheit“) und
im [Konzept, Kap. 8](KONZEPT.md#8-sicherheit); hier sind sie nach Angriffsfläche geordnet, mit Verweisen auf Code und
Tests. Offene Punkte stehen in [Abschnitt 5](#5-befunde).

Schwachstellen meldet man nach [SECURITY.md](../SECURITY.md). Wer eine neue Angriffsfläche schafft (Endpunkt, Listener,
Eingabeformat, ausgehende Verbindung, Ausführung von Code), ergänzt dieses Dokument im selben PR
([AGENTS.md, Abschnitt „Sicherheit“](../AGENTS.md#sicherheit)).

## 1. Was geschützt wird

| Wert | Wo | Warum schützenswert |
|---|---|---|
| **Rechner und Konto** des Runnel-Prozesses | Benutzer (`runnel serve`, `runnel run`) oder Dienstkonto (`runnel service`) | Läufe starten Programme, lesen und schreiben Dateien und erreichen das Netz mit diesen Rechten |
| **Secrets** | lokaler Store (`%LOCALAPPDATA%` bzw. `%ProgramData%\runnel\secrets`), Umgebungsvariablen, Tresore | Zugänge zu Datenbanken, APIs, Mail, SFTP |
| **Geschäftsdaten** | Ein- und Ausgabedateien, Datenbanken, Run-Historie, Logs, Schrittdaten im Editor | Inhalte der Integrationen, oft personenbezogen |
| **Projektdateien** | Projektordner (Git) | Sie *sind* der Code: wer sie ändert, bestimmt, was läuft |
| **Verfügbarkeit** | Server, Trigger, Dienst | Zeitgesteuerte und ausgelöste Läufe müssen laufen |

## 2. Vertrauensgrenzen und Annahmen

1. **Projektdateien sind Code.** Workflows, Pipelines, Skripte und Plugins laufen mit den Rechten des Prozesses. Wer
   Projektdateien schreiben darf, darf Programme starten; es gibt keine Sandbox und keinen Freigabe-Schalter für
   `shell.*` ([ADR 0023](adr/0023-programme-powershell.md)). Die Sandbox von `core.script` schützt vor Versehen, nicht
   vor Absicht ([ADR 0028](adr/0028-javascript-core-script.md)).
2. **Werte von außen sind Daten, nie Code.** Parameter aus HTTP-Triggern, Datensätze aus Dateien und Antworten von
   APIs werden nie als Ausdruck, `${…}`, SQL, Skript oder Ziel außerhalb des Projekts ausgewertet
   ([ADR 0006](adr/0006-ausdruckssprache.md), [ADR 0008](adr/0008-ausfuehrungsvarianten.md)).
3. **Wer den Editor erreicht, darf alles** – ansehen, ändern, starten, Secrets setzen (nicht lesen). Es gibt keine
   Benutzer und Rollen ([ADR 0005](adr/0005-mehrbenutzerbetrieb.md)). Der Editor ist deshalb nur über
   `127.0.0.1` erreichbar; der Netzbetrieb mit Zugangsschlüssel folgt mit S40b.
4. **Das Konto bestimmt die Reichweite.** Für den Dienst wird ein eigenes Konto mit den nötigen Rechten empfohlen
   (Standard `LocalService`), nicht `LocalSystem`.
5. **Plugins sind fremder Code mit den Rechten von Runnel** und laufen erst nach Freigabe je Projekt und Rechner
   ([ADR 0019](adr/0019-plugin-protokoll.md)).

Grenzen in der Übersicht:

```
 Internet / Netz ──► HTTP-Trigger-Listener (Token/HMAC, TLS) ──► Lauf (Werte nur als Daten)
 Browser (Webseiten) ──✕ Origin/Host-Prüfung ──► Editor-API auf 127.0.0.1 ──► Dateien, Läufe, Secrets setzen
 Lokale Prozesse/Benutzer ──────────────────────► Editor-API auf 127.0.0.1   (siehe Befund B1)
 Lauf ──► Programme, Skripte, Plugins (Kindprozesse, Konto des Prozesses)
 Lauf ──► Datenbanken, HTTP, Mail, SFTP/FTPS, SMB, S3, WebDAV, Microsoft 365 (TLS, Hostschlüssel, Signatur, Zugang nur an eigenen Host)
 Server ──► Vorlagen-Katalog (nur HTTPS, Prüfsummen, nur auf Anfrage des Editors)
 runnel update ──► GitHub (nur HTTPS, feste Hosts, nur auf Aufruf, Prüfsumme und Rückfrage vor dem Tausch der exe)
```

## 3. Angreifer

| Angreifer | Kann | Will |
|---|---|---|
| **A1 Aufrufer im Netz** | den Trigger-Listener erreichen; mit oder ohne gültiges Token | Läufe missbrauchen, Daten oder Secrets abgreifen, Last erzeugen |
| **A2 Fremde Webseite** im Browser des Anwenders | Anfragen an `127.0.0.1` schicken lassen, DNS-Rebinding versuchen | über den Editor Dateien ändern oder Läufe starten |
| **A3 Lieferant von Daten** | Inhalt von CSV-, JSON-, XML-, Excel-Dateien, API-Antworten, Mails | Parser oder Speicher erschöpfen, Werte als Code einschleusen, Formeln in Excel |
| **A4 Anderer Benutzer oder Prozess auf demselben Rechner** | `127.0.0.1` erreichen, eigene Dateien schreiben | Rechte des Runnel-Kontos oder des Dienstes erlangen |
| **A5 Lieferkette** | eine Abhängigkeit, ein Plugin oder den Vorlagen-Katalog verändern | Code beim Anwender ausführen |
| **A6 Mitleser im Netz** | Verkehr mitschneiden oder umleiten | Tokens, Passwörter, Daten |

Nicht im Modell: wer Projektdateien oder das Konto von Runnel bereits kontrolliert (Annahme 1), Administratoren des
Rechners, physischer Zugriff.

## 4. Angriffsflächen

### 4.1 Editor-Server und API (`runnel serve`, auch im Dienst)

| Bedrohung | Maßnahme | Code / Test |
|---|---|---|
| Webseite ruft die API auf (A2, CSRF) | Anfragen mit fremdem `Origin` → `403` | `guard` in `internal/server/server.go` |
| DNS-Rebinding (A2) | `Host` muss `localhost`/`127.0.0.1` sein → `403` | `httpx.IsLoopback` |
| Zugriff aus dem Netz | Listener nur auf `127.0.0.1`; Netzbetrieb erst mit S40b (TLS + Schlüssel) | `internal/cli/serve.go` |
| Pfade aus dem Projekt hinaus (`..`, absolut, Laufwerk, reservierte Namen, Symlinks) | Prüfung je Segment, Zugriff über `os.Root` | `Path`, `checkSegment` in `internal/server/project/project.go` |
| Ausgelieferte Projektdateien als aktive Inhalte | `Content-Security-Policy: default-src 'none'; sandbox`, `nosniff` | `files.go`; Editor mit eigener CSP in `ui.go` |
| Große Anfragen | `MaxBytesReader` je Endpunkt (4 KiB bis Dateigröße), `ReadHeaderTimeout` | `internal/server/*.go` |
| Suche im Projekt erschöpft den Server (E28) | `GET /search`: Text höchstens 1.000 Zeichen, Filter höchstens 50 Muster, Dateien bis 1 MB, höchstens 1.000 Treffer in 200 Dateien, Zeitlimit 5 s, höchstens 4 Suchen gleichzeitig (`429`); reguläre Ausdrücke mit Go-RE2 (lineare Laufzeit, kein Backtracking), `**` im Filter ohne exponentielle Laufzeit; versteckte Ordner wie `.git` bleiben außen vor | `internal/search` (`FuzzFilter`, `FuzzSearch`), `TestSearchRejects` in `internal/server/files` |
| Secrets über die API lesen | `GET /secrets` nennt nur Namen und Stand; Setzen beim Dienst aus (`403`) | `internal/server/secrets/secrets.go` |
| Interne Details in Fehlern | Antworten ohne Pfade und Stacktraces, Details im Server-Log | `writeError` |
| Editor-API mit den Rechten des Windows-Dienstes (A4, B1 zum Teil) | Der Dienst bietet nur `health`, `version` und `metrics`, alles andere `404` (`editor_off`); Editor nur mit `runnel service install --editor`. Bearbeiten neben dem Dienst mit `runnel serve --no-triggers` unter dem eigenen Konto | `NoEditor`, `NoTriggers` in `internal/server`; `TestServerWithoutEditor`, `TestServeNoTriggers`, `TestSchedulerOff`. Die Seite des Dienstes für Browser (E37) gibt nur statische Dateien und Name, Ordner und Version des Dienstes aus, nur an `localhost`/`127.0.0.1` ohne fremden `Origin`; Daten als JSON im Element `<script type="application/json">` (`<`, `>`, `&` maskiert), Aufbau nur mit `textContent` (`TestServicePage`, `TestServicePageEscapes`) |
| Editor-API steuert den Windows-Dienst oder bekommt Administratorrechte (S161) | `GET /services` liest nur, mit den kleinsten Rechten (`SERVICE_QUERY_CONFIG`, `SERVICE_QUERY_STATUS`), die jeder angemeldete Benutzer ohnehin hat; Starten, Stoppen und Einrichten gibt es nur als Befehl zum Kopieren. Dienste anderer Projekte nennt die Antwort nicht | `List` in `internal/winsvc/winsvc_windows.go`, `internal/server/services.go` |
| **Anderer lokaler Benutzer (A4) bei laufendem `runnel serve`** | **keine** – siehe [B1](#5-befunde) | – |

### 4.2 HTTP-Trigger ([ADR 0018](adr/0018-http-trigger.md))

| Bedrohung | Maßnahme | Code / Test |
|---|---|---|
| Unbefugter Start (A1) | je Trigger `Authorization: Bearer` (zeitkonstant verglichen) oder HMAC-Signatur (`hmac.Equal`, höchstens 8 Signaturen); `auth: none` nur ausdrücklich, im Netz mit Warnung | `internal/triggers/http.go`, `hmac.go` |
| Mitschneiden (A6) | im Netz nur TLS (eigenes oder selbst erzeugtes Zertifikat); reines HTTP nur mit `--triggers-insecure` | `internal/tlscert/` |
| Wiederholte Anfrage | mit `timestamp` nur innerhalb `maxAge`; ohne Zeitstempel schützt nur TLS | Restrisiko R3 |
| Aufruf aus Webseiten | Anfragen mit `Origin` → `403`; lokal zusätzlich `Host`-Prüfung | `http.go` |
| Last (A1) | Body ≤ 1 MiB (`413`), `ReadHeaderTimeout` 10 s, `ReadTimeout` 1 min, `maxConcurrentRuns` je Trigger (`429`), `overlap` | `http.go` |
| Werte als Code | Pfad, Query, Header und Body nur als `params`/`request`, nie als Ausdruck oder `${…}`; dynamische Ziele nur im Projekt und in `allowedTargets` | `TestHTTPTriggerParamsAreData`, `TestExecutorParamsAreData` |
| Secret im Fehlertext | Token und Signatur nie in Log oder Antwort | Tests der Ablehnungen in `internal/triggers` |
| Schwaches Token | Tokens unter 32 Zeichen: Warnung von `validate` und im Editor, im Netz zusätzlich im Server-Log (Fix zu B2); Fehlversuche werden nicht gebremst – siehe [B2](#5-befunde) | `TestCheckHTTPTrigger`, `TestHTTPOnNetwork` |

### 4.3 Werte von außen in Läufen

| Bedrohung | Maßnahme |
|---|---|
| Ausdrucks-Injection | Werte von außen sind eine Ebene ohne Auswertung (`TestLiteralLayer`); Ausdrücke haben Grenzen je Text und ein Budget je Auswertung mit Abbruch (`internal/expr/limit.go`, `budget.go`; Fuzzing `FuzzEvaluate`, `FuzzTry`) |
| SQL-Injection | Werte nur als Parameter `@name`, Ausdrücke im SQL-Text sind ein Fehler, Bezeichner nur über geprüfte Felder (`internal/sqldb`) |
| Formel-Injection in Excel | Text wird nie als Formel geschrieben ([ADR 0024](adr/0024-excel-lesen-schreiben.md)) |
| Fremde Dateien starten | Unter-Workflows, -Pipelines, Ziele von Triggern und Fehler-Workflows nur über ihren Namen (Muster `^[a-z][a-z0-9-]*$`, keine Pfade mit `..` oder absolute Pfade; [ADR 0032](adr/0032-einheitliche-dateien-und-namen.md)) und nur aus dem Projekt; dynamisch nur mit `allowedTargets` (Muster für Namen) ([ADR 0008](adr/0008-ausfuehrungsvarianten.md), [ADR 0021](adr/0021-unter-pipelines.md)) |
| Argumente für Programme | `shell.run` ohne Shell; das Programm nimmt nur Variablen, keine Ausdrücke; Batch-Argumente werden geprüft (`internal/proc`) |
| Weitergabe an den Fehler-Workflow | nur feste, maskierte Werte, keine Parameter des fehlgeschlagenen Laufs ([ADR 0027](adr/0027-fehler-workflow.md)) |
| Kettenreaktion über `after`-Trigger | Kreise sind beim Prüfen und Laden der Trigger ein Fehler, Tiefe einer Kette zur Laufzeit höchstens 10; Starts nur über die Grenzen des Servers und `overlap`; `trigger.run` nur als Daten, `error` maskiert ([ADR 0035](adr/0035-trigger-nach-lauf.md); Kreise seit S74a, Tiefe und Grenzen seit S74b, `trigger.run` seit S74c; `internal/triggers/after.go`, `check.go`) |
| Mails an einen `mail`-Trigger: jeder kann eine schicken und damit einen Lauf starten | Abfrage höchstens alle 10 s und höchstens 100 neue Mails, `overlap: skip` als Standard, `settings.maxConcurrentRuns`; `from` ist nur ein Filter, die Doku empfiehlt SPF, DKIM und DMARC; `trigger.mail` nur als Daten, Zahl und Länge der Werte begrenzt; Zugangsdaten bleiben im Trigger, im Server-Log weder Absender noch Betreff ([ADR 0037](adr/0037-trigger-neue-mails.md); `internal/triggers/mail.go`, `TestTriggerMail`) |

### 4.4 Programme und Skripte

- `shell.run`/`shell.powershell`: Prozessbaum mit Zeitgrenze (Job Object), Grenzen der Ausgabe, kein `cmd /c` – aber
  volle Rechte des Kontos (Annahme 1).
- `core.script` (goja): kein Zugriff auf Dateien, Netz oder Prozesse; `require` nur aus `scripts/` ohne Symlinks
  hinaus; Zeitlimit und Abbruch; Grenzen für Log und Rückgabe. Ein harter Speichergrenzwert ist mit goja nicht
  möglich (Restrisiko R4).

### 4.5 Plugins ([ADR 0019](adr/0019-plugin-protokoll.md))

- Ohne Freigabe kein Start, auch nicht beim Prüfen; Freigabe als SHA-256 über den Plugin-Ordner, gespeichert außerhalb
  des Projekts (Dienst: nur für Administratoren schreibbar); jede Änderung macht sie ungültig.
- Kommunikation nur über Pipes des Kindprozesses, kein Port; 16 MiB je Nachricht, Zeitgrenzen, Kredite.
- Ausgaben des Plugins (Typen, Ports, Ziele von `emit`, Namensraum) prüft der Host; Secrets nur in der `config` von
  Bausteinen, die sie nennen, und maskiert in allem, was zurückkommt.
- Die Umgebung des Plugins enthält keine Variablen, die Runnel für Geheimnisse nutzt.
- Zusammengesetzte Bausteine aus Plugins ([ADR 0034](adr/0034-zusammengesetzte-bausteine.md), ab 1.1; auch Plugins
  ohne Programm): YAML im Plugin-Ordner, vom Hash der Freigabe erfasst. Vor der Freigabe zeigt Runnel die genutzten
  Typen (hervorgehoben `shell.*`, `core.script`, Datei-Actions) und die festen Hosts. Erlaubt sind nur eingebaute Typen
  und der eigene Namensraum, nicht `project.*`, `core.run-workflow`, `core.run-pipeline` und `http.response`. Secrets,
  Variablen und Umgebungsvariablen nur über `with:` vom Aufrufer (Secrets nur in Feldern mit `format: secret`, maskiert);
  feste Pfade bleiben im Projekt-, Code im Plugin-Ordner (geprüft beim Laden an `x-runnel-path`, ohne Auswertung – berechnete Pfade fängt nur die Freigabe ab); Kreise abgelehnt, Tiefe 10. Hosts werden beim Lauf nicht
  erzwungen, wie bei Plugins mit Programm. Umsetzung (S129a): Ohne Freigabe liest Runnel die Dateien nicht; ein Plugin
  ohne Programm startet nie einen Prozess. Code-Dateien (`file` von `core.script` und `shell.powershell`) müssen fest
  sein (ohne `{{ … }}`) und werden relativ zum Plugin-Ordner aufgelöst, `require` nur aus dessen `scripts/` – ein
  Skript des Projekts mit demselben Namen wird nie geladen.

### 4.6 Secrets ([ADR 0022](adr/0022-connections-secrets.md))

| Bedrohung | Maßnahme |
|---|---|
| Secret im Projekt oder Git | `${secret:…}` nur in Connections, Secret-Quellen und Feldern mit Format `secret`; Werte im Store, in Umgebungsvariablen oder Tresoren; die Quelle `inline` (Klartext in `project.yaml` oder einem Environment) ist nur für die Entwicklung gedacht, der Editor warnt davor (R7) |
| Lesen der Datei des Stores | jeder Wert einzeln AES-256-GCM, an Projekt und Namen gebunden; Schlüssel per DPAPI (Benutzer bzw. Rechner + Ordnerrechte beim Dienst) oder aus `RUNNEL_MASTER_KEY` |
| Secret in Log, Historie, Vorschau, Ereignissen, Fehlern | Maskierung aller aufgelösten Werte ab 4 Zeichen (`internal/vars/mask.go`), Test für die Historie |
| Secret an falschen Empfänger | Zugang einer HTTP-Connection nur an deren Host; Folgeseiten nur gleicher Host; Mail-Passwort nie unverschlüsselt; SFTP nur mit bekanntem Hostschlüssel; SMB nur mit signierten Nachrichten und ohne Gast; Schlüssel von `s3` nur als Signatur an den Endpunkt, Weiterleitungen nur zum selben Host; Passwort von `webdav` nur über `https://` oder an diesen Rechner, keine Weiterleitungen; Token von `m365` nur an Microsoft Graph, Download- und Upload-Adressen ohne Token |
| Gleichzeitiges Schreiben | Sperre `<datei>.lock` (`LockFileEx`/`flock`) |
| Weg vom Benutzer zum Dienst (`runnel secret copy --to-service`, S122) | nur auf demselben Rechner und als Administrator (Ordner des Dienstes); Werte nur im Speicher, je Wert mit dem Schlüssel des Dienstes neu verschlüsselt und an Projekt und Namen gebunden, nie angezeigt; vorhandene Werte des Dienstes nur mit `--overwrite` ersetzt (Prüfen und Schreiben in einem Schritt unter der Sperre); keine Richtung vom Dienst zum Benutzer und kein Export in eine Datei |

Ein Programm oder Plugin, dem ein Secret übergeben wird, kann es beliebig weitergeben; die Maskierung schützt nur die
Ausgaben von Runnel (Annahme 1).

### 4.7 Ausgehende Verbindungen

- Datenbanken, HTTP, Mail, SFTP, FTPS: TLS mit Zertifikatsprüfung als Standard, Abschalten nur ausdrücklich und mit
  Meldung von `validate`; FTP ohne TLS nur mit `insecure`; Timeouts und Grenzen je Abfrage bzw. Übertragung.
- MySQL und MariaDB (`mysql`, S153): nur zu `host:port`; ohne TLS schlägt die Verbindung fehl, außer mit
  `sslMode: disable`. Fest aus und nicht einstellbar sind Dateien dieses Rechners auf Anforderung des Servers
  (`LOAD DATA LOCAL INFILE`; ein bösartiger Server könnte sonst Dateien lesen), Passwörter im Klartext, das alte
  Verfahren vor MySQL 4.1, mehrere Anweisungen in einem Aufruf und Werte im SQL-Text. Das Passwort steht in keiner
  Meldung. Tests in `internal/sqldb/mysql_test.go`.
- Microsoft 365 (`m365`, S92): nur https zu `loginUrl` und `graphUrl`; Folgeseiten nur auf dem Host von Graph;
  Weiterleitungen und Upload-Sessions ohne Token und nur mit https; Antworten als JSON höchstens 4 MiB, Wiederholungen
  bei Drosselung höchstens dreimal mit höchstens 1 Minute Wartezeit (`internal/msgraph`, Tests in `msgraph_test.go`
  und `internal/actions/transfer/graph_test.go`). `http.request` mit `m365` (S94): `url` nur relativ zu `graphUrl`,
  volle Adressen schon bei `validate` ein Fehler, Folgeseiten auf demselben Host; `site`, `library` und `user`
  begrenzen diese Anfragen nicht, nur die Rechte der App (Empfehlung: eigene App mit `Sites.Selected`; Tests in
  `internal/actions/http/graph_test.go`).
- `http.input` (S108a) sendet dieselben Anfragen aus Pipelines, über denselben Code (`internal/httpapi`,
  `internal/pagination`): Folgeseiten nur auf demselben Host, `maxSize` und `timeout` je Seite, höchstens `maxPages`
  Seiten, dieselbe Seite zweimal hintereinander ist ein Fehler. Log und Fehler nennen Methode, Host und Pfad, nie die Query
  (Tests in `internal/transforms/http/input_test.go`, Fuzzing `FuzzInput`).
- `http.lookup` (S108b) baut Adresse, Query, Header und Body aus Werten der Datensätze, also aus fremden Daten. Ein Wert
  in `url` wird immer kodiert (`../admin?x=1` wird `..%2Fadmin%3Fx%3D1`), `.` und `..` sind ein Fehler; den Host legt nur
  die Konfiguration fest (ohne Connection muss er vor dem ersten `{{ … }}` stehen). Steuerzeichen in Headern sind ein
  Fehler, Werte im Body als JSON kodiert. Beim Start übergebene Werte bleiben in allen vier Feldern Text.
  Grenzen: Anfragen gleichzeitig und je Sekunde, Datensätze unterwegs, `maxSize`, `timeout`; 401 und 403 stoppen sofort
  (Tests in `internal/transforms/http/lookup_test.go` und `internal/runs/prepare/lookup_http_test.go`).
- Windows-Freigaben (`smb`, S90): nur zu `host:port`, SMB 2 und 3, Anmeldung mit NTLMv2. Runnel verlangt signierte
  Nachrichten (eine Änderung unterwegs fällt auf) und lehnt eine Anmeldung als Gast ab, auf die ein Server bei
  falschem Benutzer ausweichen kann. Verschlüsselt wird nur, wenn der Server oder die Freigabe es verlangt; ohne
  `EncryptData` auf der Freigabe kann ein Mithörer im Netz die Dateien lesen (Empfehlung in der Doku der Connection).
  Das Passwort steht in keiner Meldung. Die Bibliothek (`cloudsoda/go-smb2`) wertet Antworten des Servers aus; ein
  bösartiger Server soll den Prozess nicht beenden können (im Fork behoben, Nachtrag S90 zu ADR 0022). Tests in
  `internal/actions/transfer/smb_test.go` und gegen Samba in `realserver_test.go`.
- Objektspeicher (`s3`, S87): nur zum Endpunkt der Connection bzw. zu AWS; `secretKey` verlässt Runnel nie, er signiert
  nur die Anfragen (SigV4). Weiterleitungen nur zum selben Host. `http://` nur für diesen Rechner oder mit
  `insecure: true` und Warnung von `validate`. Das SDK liest keine Profile und keine Variablen `AWS_*`; Schlüssel
  kommen nur aus der Connection. Meldungen nennen Code und Text des Speichers, nie Header oder Schlüssel. Ein
  abgebrochener Upload in Teilen wird verworfen, damit keine Teile beim Speicher liegen bleiben. Ordner verschieben
  ist auf 10 000 Objekte begrenzt, Auflisten auf 100 000 Einträge je Ordner. Tests in
  `internal/actions/transfer/s3_test.go` und gegen versitygw in `realserver_test.go`.
- WebDAV (`webdav`, S91): nur zum Host von `url`, Anmeldung mit Basic bei jeder Anfrage. `http://` nur für diesen
  Rechner; zu einem anderen Host lehnt Runnel die Connection ab, `validate` warnt. Weiterleitungen folgt Runnel nicht
  (sie könnten das Passwort an einen anderen Host oder eine andere Methode schicken); die Meldung nennt die Adresse
  ohne Query. Das Zertifikat prüft Windows wie bei `http`. Antworten auf `PROPFIND` liest Runnel mit `encoding/xml`
  (keine externen Entitäten), höchstens 64 MiB und 100 000 Einträge je Ordner; Namen, die keine einzelnen Teile eines
  Pfads sind, fallen weg. `transfer.delete` ohne `recursive` löscht einen Ordner nur leer (Runnel listet ihn vorher,
  weil `DELETE` den Inhalt mit löschen würde). Meldungen nennen den Status des Servers, nie seinen Text, Header oder
  das Passwort. Tests in `internal/actions/transfer/webdav_test.go` (mit `FuzzParseMultistatus`) und gegen Apache mit
  mod_dav in `realserver_test.go`.
- Ordner als Server (`local`, S155): Pfade der `transfer.*`-Actions können aus fremden Daten kommen. Zugriff nur über
  `os.Root`: `..` und Links, die aus dem Ordner führen, sind ein Fehler, unter Windows auch Gerätenamen und Datenströme.
  Den Ordner selbst legt die Connection fest; er darf überall liegen, wie die Pfade von `file.*`. Tests in
  `internal/actions/transfer/local_test.go`.
- `mail.send` mit `m365` (S93): die Mail geht nur an `sendMail` des Absenders unter `graphUrl`, höchstens 3 MB, kein
  Wiederholen, wenn Graph sie angenommen haben könnte (504, Zeitüberschreitung). `Mail.Send` als Application Permission
  erlaubt ohne Beschränkung das Senden aus **jedem** Postfach des Tenants, auch mit fremdem Absender in `from`; die App in
  Exchange Online über RBAC for Applications auf die nötigen Postfächer beschränken (Tests in
  `internal/actions/mail/graph_test.go`).
- Mails lesen (`imap`, `mail.list`, `mail.save-attachments`, `mail.mark`, `mail.move`, S101a1 bis S101b2): **Jeder kann eine Mail schicken**, alle Texte darin sind fremder Inhalt.
  - Absender sind fälschbar: `from` ist ein Filter, kein Schutz, und vergleicht nur die Adresse, nicht den Namen.
  - Betreff, Namen und Adressen: gültiges UTF-8 in einer Zeile, ohne Steuerzeichen und ohne Zeichen, die die
    Schreibrichtung drehen (`rechnungfdp.exe`), höchstens 1 000 Zeichen; je Mail höchstens 1 000 Adressen und Teile,
    50 Ebenen. `mail.list` schreibt keine Dateien.
  - Dateinamen der Anhänge (`mail.save-attachments`): nur der Name ohne Pfad; für Windows verbotene Zeichen werden zu `_`
    (auch `:`, das sonst in einen verborgenen Datenstrom schriebe), Punkte und Leerzeichen am Ende entfallen, reservierte
    Namen (`NUL.txt`) bekommen ein `_` davor, höchstens 200 Byte. So bleibt jede Datei im Zielordner. Ob ein Anhang
    harmlos ist, prüft Runnel nicht: Endung und Medientyp bestimmt der Absender.
  - Anhänge gehen direkt in eine temporäre Datei, höchstens `maxSize` je Anhang (Standard 25 MB); bricht die Verbindung ab
    oder ist der Inhalt beschädigt, bleibt keine halbe Datei.
  - Inhalt (`mail.read`, S101d): `html` ist das HTML des Absenders, unverändert. Runnel zeigt es nirgends an, führt nichts
    aus und lädt nichts nach, auch nicht bei der Umwandlung in `text`. Wer es in eine Webseite schreibt, muss es vorher
    bereinigen. Höchstens `maxSize` ohne Anhänge (Standard 10 MB, höchstens 50 MB); der Aufwand der Umwandlung wächst
    linear mit der Größe.
  - Der Server kann beliebig lange Antworten nennen: Runnel zählt die Bytes und trennt die Verbindung (Anmeldung 1 MB,
    Ordner 8 MB, Suche 16 MB, je 100 Mails 32 MB); höchstens 100 000 Mails je Prüfung.
  - Passwort und Token nur mit TLS (`tls: none` nur zu diesem Rechner), kein Weitermachen ohne STARTTLS oder bei
    `PREAUTH`; ein eigenes Zertifikat nur mit `fingerprint`. Beides steht in keiner Meldung.
  - Lesen öffnet das Postfach nur lesend (`EXAMINE`); nur `mail.mark` und `mail.move` ändern es, und nur die genannten
    Mails, höchstens 1 000. `mail.move` entfernt eine Mail erst, wenn sie im Zielordner angekommen ist, und bricht ab, wenn
    der Server dabei auch fremde, zum Löschen markierte Mails entfernen würde. Eine Action zum Löschen gibt es nicht.
  - Tests in `internal/actions/mail/imap_test.go` und `list_test.go` (mit `FuzzIMAPAnswer`, `FuzzMailID`),
    `saveattachments_test.go` (mit `FuzzAttachmentName`, `FuzzDecodePart`), `change_test.go`, `read_test.go` (mit `FuzzMailText`) und gegen Dovecot in
    `realimap_test.go` und `reallist_test.go`.
- Mails lesen über `m365` (S101c): Es gilt dasselbe für den Inhalt der Mails. Dazu:
  - `Mail.Read` und `Mail.ReadWrite` als Application Permission erlauben ohne Beschränkung den Zugriff auf **jedes**
    Postfach des Tenants. Die App in Exchange Online über RBAC for Applications auf die nötigen Postfächer beschränken
    und `Mail.ReadWrite` nur geben, wenn Mails markiert oder verschoben werden.
  - Runnel ruft nur `users/<mailbox>` unter `graphUrl` auf. Die `id` einer Mail darf nur Zeichen enthalten, die keinen
    anderen Pfad ergeben; auch Adressen weiterer Seiten müssen auf demselben Host liegen.
  - Links auf Dateien in der Cloud folgt Runnel nicht. Je Antwort höchstens 32 MB, je Prüfung höchstens 100 000 Mails.
  - Tests in `internal/actions/mail/graphmailbox_test.go` (mit `FuzzGraphID`).
- „Test connection“ nur für gespeicherte Connections, 15 s, ohne Werte in der Antwort.
- Vorlagen-Katalog ([ADR 0030](adr/0030-vorlagen-katalog.md), E32a1): der Server fragt nur auf Anfrage des Editors
  (`GET /templates`), nie aus Läufen oder Triggern, höchstens einmal am Tag nach `index.json` und nur bei der
  eingestellten Adresse; `off` schaltet ihn ab. Nur `https://`, `http://` nur zu diesem Rechner, ohne Benutzer und
  Query in der Adresse; Weiterleitungen nur zum selben Host und Schema. `User-Agent` nur `runnel/<version>`, keine
  Angaben über das Projekt. 10 s je Anfrage, `index.json` 256 KiB und 200 Vorlagen, 1 MiB je Datei, 50 Dateien und
  4 MiB je Vorlage. Jede Datei muss Größe und SHA-256 aus `index.json` haben, sonst wird die Vorlage nicht angelegt
  (auch Dateien aus dem Zwischenspeicher werden beim Lesen geprüft). Pfade nur relativ mit `/`, ohne `..`, `.`,
  versteckte Teile, Laufwerk und `:`, Endungen `.yaml`, `.yml`, `.md` und `.js` nur unter `scripts/`. Fehlerantworten
  ohne Adresse und Grund, Einzelheiten im Server-Log. Wer die Adresse ändert, vertraut dem Spiegel; eine Signatur von
  `index.json` ist für später vorgesehen. Anlegen (E32a2, `POST /templates/{id}`, wie alle
  ändernden Endpunkte nur mit passendem `Origin`): ganz oder gar nicht unter der Sperre des Projekts, nichts wird
  überschrieben (vorhandene Datei oder vergebener Name → `409`, nichts geschrieben), nach einem Schreibfehler werden
  geschriebene Dateien und neue Ordner entfernt; der Name nur aus Kleinbuchstaben, Ziffern und Bindestrichen, damit er
  keinen Pfad bilden kann; jeder Pfad wird vor dem Schreiben wie andere Pfade des Projekts geprüft. Nichts wird
  ausgeführt; eine Vorlage mit einem Trigger ohne `enabled: false` wird abgelehnt. Tests in `internal/templates/templates_test.go` (falsche
  Prüfsumme, zu große Datei, Zeitüberschreitung, Weiterleitung auf anderen Host, Pfad mit `..`, `http://` auf fremden
  Host) und `internal/server/templates_test.go`,
  `internal/server/templates_create_test.go` (Konflikte, ungültiger Name, fremder `Origin`, Trigger an, Rückbau); Fuzzing `FuzzParseIndex`.
- Neue Versionen suchen ([ADR 0038](adr/0038-runnel-update.md), S169a): nur der Befehl `runnel update --check` fragt, nie
  Server, Dienst, Trigger oder Lauf. Fester Host `api.github.com` über HTTPS ohne Einstellung für einen Spiegel,
  Weiterleitungen nur zum selben Host und Schema, 30 s und 8 MiB je Seite, höchstens 10 Seiten. `User-Agent` nur
  `runnel/<version>`, keine Angaben über Projekt oder Rechner. Aus der Antwort
  kommen nur Tags, die eine Version sind, in die Ausgabe; die Adresse des Releases bildet Runnel selbst. Tests der
  Ablehnungen in `internal/update/update_test.go` (fremder Host, zu große Antwort, Zeitlimit); Fuzzing `FuzzParseReleases`.
- Runnel aktualisieren ([ADR 0038](adr/0038-runnel-update.md), S169b): `runnel update` lädt ein Programm aus dem Release
  und startet es, nur auf Aufruf und nach einer Rückfrage in der Konsole; ohne Konsole bricht es ab.
  - Downloads nur über HTTPS von `github.com`, Weiterleitungen nur zu `objects.githubusercontent.com` und
    `release-assets.githubusercontent.com`; 64 KiB für `SHA256SUMS`, 150 MiB und 10 min für das Archiv, 400 MiB für die exe.
  - Das Archiv bleibt zwischen Prüfung und Auspacken im Speicher; gelesen wird nur `runnel.exe` unter seinem festen Pfad.
    Die neue exe liegt bis zum Tausch neben der alten, nicht im Temp-Ordner, und muss die erwartete Version nennen.
  - Die Prüfsumme erkennt kein ausgetauschtes Release; die Rückfrage sagt das und nennt `gh attestation verify`. Bis zur
    Herkunftsprüfung (Stufe 2) trägt das die Person, die bestätigt.
  - Mit Windows-Diensten (S169c) braucht der Befehl Administratorrechte, und die neue exe läuft schon vor dem Tausch damit
    (`version`, `validate`), nach Prüfsumme und Rückfrage. Betroffen sind nur Dienste, deren Programm genau diese exe ist.
  - Sicherungen von Historie und Zustand (S169d) enthalten Daten von Läufen. Sie liegen nur während des Updates neben dem
    Original, im selben geschützten Ordner und mit dessen Rechten, und werden danach gelöscht.
  - Runnel fordert keine Rechte an; weder API noch Editor noch Trigger starten ein Update.
  - Tests der Ablehnungen in `internal/update/archive_test.go` und `internal/cli/update_test.go` (falsche Prüfsumme, fehlende
    Zeile, andere Version, zu groß, Zeitlimit, fremder Host, ohne Konsole); Fuzzing `FuzzNewArchive`.

### 4.8 Dateien und Antworten von außen (A3)

- Eigene Parser mit Grenzen und Fuzz-Zielen (`make fuzz`, wöchentlich in der CI): CSV, JSON (auch Antworten von APIs in `http.input`), XML, Excel (entpackte
  Teile begrenzt, keine eigenen Entities), Kodierungen, Paginierung, YAML der Projektdateien, JSON-RPC der Plugins,
  Signaturen der HTTP-Trigger.
- Pipelines halten Datensätze in gepufferten Kanälen mit Backpressure; Transforms, die im Speicher sammeln
  (z. B. `core.group-by`, `core.sort`, `core.dedupe`), nennen ihre Grenzen in der Referenz.

### 4.9 Tests von Pipelines und Workflows ([ADR 0033](adr/0033-tests-workflows-pipelines.md))

- Ein Test (`kind: Test`) läuft lokal wie `runnel run`, aber ohne Historie, Trigger und Fehler-Workflow
  (`internal/testrun`). Er darf nichts unbemerkt nach außen bewirken: Ziele (Kategorie `output`) verwerfen ihre Daten
  oder übergeben sie dem Vergleich, auch mit `allowExternal`; Typen mit `external` ohne Testdaten und ohne
  `allowExternal` lassen den Test vor dem Start scheitern, alle in einer Meldung (`TestPipelineRejected`,
  `TestPipelinePassed` prüft, dass nichts geschrieben wird). Typen von Plugins gelten ohne `external: false` als
  „nach außen“.
- Testdaten liest Runnel nur aus dem Projektordner, auch über Links nicht hinaus (`os.Root`,
  `TestReadProjectFile`); höchstens 64 MiB je Datei und 100.000 Datensätze je Eintrag; abgefangene Datensätze
  ebenso höchstens 100.000 je Transform; `timeout` je Test (Standard 5 Minuten). CSV und JSON der Testdaten haben ein
  Fuzz-Ziel (`FuzzReadData`).
- Secrets und Connections werden nur für Transforms aufgelöst, die wirklich laufen (`TestPipelineNoSecrets`); Werte
  in den Unterschieden sind maskiert.
- `runnel test --update` schreibt nur in den Projektordner, auch über Links nicht hinaus (`os.Root`, temporäre Datei
  und Umbenennen; eine Testdatei außerhalb ist ein Fehler), und nur nach einem Vergleich: Tests, die vorher scheitern,
  schreiben nichts (`TestUpdateRejected`, `TestTestUpdate`, `TestTestUpdateOutside`). Werte von Secrets bleiben in den
  geschriebenen Daten maskiert (`TestUpdateMasked`).
- In Tests von Workflows laufen Schritte, die nach außen wirken, nur mit `allowExternal`; sonst brauchen sie einen
  Ersatz unter `mocks`, alle fehlenden nennt eine Meldung vor dem Start (`TestWorkflowRejected`). Zusammengesetzte
  Actions und Aufrufe anderer Workflows und Pipelines zählen nach ihrem Inhalt; ein Name aus Variablen oder Ausdrücken
  gilt als „nach außen“. Ersetzte Schritte lösen weder Secrets noch Connections auf (`TestWorkflowNoSecrets`).
  `--update` schreibt bei Workflows nur in die Testdatei im Projektordner (`os.Root`), nur Outputs, die die Engine
  bereits maskiert hat (`TestTestUpdateWorkflow`).
- Aus dem Editor (`POST /api/v1/tests/run`, E46b1) gelten dieselben Regeln wie für die API in 4.1 (nur lokal,
  `Origin` und Host geprüft): nur gespeicherte Testdateien `*.test.yaml` im Projektordner, höchstens zwei Tests
  gleichzeitig (`429`), höchstens fünf Minuten je Test unabhängig von seinem `timeout`, Anfrage höchstens 64 KiB,
  Log höchstens 500 Zeilen (`TestRunTestRefused`, `TestRunTestError`). Mit `accept` liefert der Server die Änderung
  von `--update` nur als Text und schreibt nichts (`TestRunPipelineTest`); gespeichert wird über `PUT /files` mit
  ETag. Werte von Secrets sind auch in den Zeilen erwartet/erhalten maskiert (`TestRowsMasked`).

### 4.10 Daten auf der Platte

- Zwischenspeicher des Vorlagen-Katalogs im Ordner der Run-Historie (`templates/`), Dateien nach SHA-256 benannt und
  beim Lesen erneut geprüft; Ordner nur für das Konto (`0700`).
- Run-Historie und Logs liegen außerhalb des Projekts und werden nicht über die Datei-API ausgeliefert; Ordner des
  Dienstes nur für Dienstkonto, Administratoren und SYSTEM ([ADR 0026](adr/0026-run-historie.md)).
- Der Zustand zwischen Läufen (`state.db`, [ADR 0036](adr/0036-zustand-zwischen-laeufen.md)) liegt im selben Ordner mit
  denselben Rechten. Werte sind nicht verschlüsselt und können Geschäftsdaten enthalten; ein Schlüssel oder Wert mit
  einem Secret des Laufs wird abgelehnt. Gelesene Werte sind Daten, nie Ausdruck oder `${…}`. Zeichen, Länge und Anzahl
  der Schlüssel (10.000 je Environment) und die Größe der Werte (64 KB) sind begrenzt.
  `runnel state import` prüft eine Datei (höchstens 64 MB) mit denselben Grenzen, bevor es etwas speichert.
  Im Editor (`/state`) gelten sie ebenso, dazu die Prüfungen von `Host` und `Origin`; das Server-Log nennt keine Werte.
- Zertifikat der Trigger, Freigaben der Plugins und Secret-Store des Dienstes unter `%ProgramData%\runnel` mit
  denselben Rechten.

### 4.11 Lieferkette (A5)

- Abhängigkeiten fest gepinnt, Lizenz MIT-kompatibel ([ADR 0004](adr/0004-lizenz-mit.md)); `govulncheck` in jeder CI
  und wöchentlich; Dependabot mit Wartezeit von 7 Tagen.
- Releases mit Herkunftsnachweis und SBOM (Sigstore-Attestierungen); der Herkunftsnachweis liegt seit S171 auch als Datei
  im Release und lässt sich ohne GitHub-API prüfen. Die `runnel.exe` ist noch nicht per Authenticode
  signiert (TESTPLAN K9, nach 1.0).
- Annahmen über das Innere von expr-lang sind gebündelt und durch `TestExprLangAssumptions` gesichert.

## 5. Befunde

| Nr. | Schwere | Befund | Vorschlag |
|---|---|---|---|
| B1 | mittel (Mehrbenutzer-Rechner, solange `runnel serve` läuft); vorher hoch | Die Editor-API hat auf `127.0.0.1` **keine Anmeldung**. Annahme „lokal = vertrauenswürdig“ gilt nicht, wenn sich mehrere Personen einen Rechner teilen (Remote Desktop, Terminalserver): Jeder angemeldete Benutzer und jeder Prozess des Rechners kann über die API eines laufenden `runnel serve` Dateien des Projekts ändern und Läufe starten – mit dem Konto dessen, der den Server gestartet hat, also auch `shell.run` und seine Secrets. `Origin`- und `Host`-Prüfung schützen nur vor Webseiten. **Entschärft:** Der Windows-Dienst bietet den Editor nur noch mit `--editor`; bearbeitet wird mit `runnel serve --no-triggers` unter dem eigenen Konto und nur, solange man bearbeitet. Damit entfällt der dauerhafte Zugang mit den Rechten des Dienstkontos. | Lokalen Zugangsschlüssel einführen (z. B. zufälliges Token in einer Datei, die nur das Konto lesen kann; der Editor bekommt es beim Öffnen über die Kommandozeile bzw. ein Cookie), gemeinsam mit S40b; vor 1.0. Neue Sicherheitsgrenze → ADR mit dem Maintainer abstimmen. |
| B2 | niedrig | Fehlgeschlagene Anmeldungen an HTTP-Triggern werden weder gebremst noch gezählt. Seit der Warnung bei Tokens unter 32 Zeichen ist Raten praktisch ausgeschlossen; Fehlversuche bleiben aber unsichtbar. | Der Server zählt `401` je Trigger in `/metrics`. |
| B3 | niedrig | Der Editor-Server setzt nur `ReadHeaderTimeout`, keine Zeitgrenze für den Body. Ein lokaler Prozess kann Verbindungen offen halten. | Mit B1 lösen (nur angemeldete Clients) oder `ReadTimeout` für Endpunkte außer den Ereignisströmen. |
| B4 | Doku | Kap. 8 des Konzepts nannte eine Speichergrenze für Skripte und abschaltbare Shell-Actions, `SECURITY.md` einen noch ausstehenden Secret-Store. | In diesem PR korrigiert. |

## 6. Bewusst getragene Restrisiken

| Nr. | Restrisiko | Begründung |
|---|---|---|
| R1 | Projektdateien können alles, was das Konto darf | Annahme 1; Schutz über Dateirechte, Git-Review und eigenes Dienstkonto ([ADR 0023](adr/0023-programme-powershell.md)) |
| R2 | Secrets kürzer als 4 Zeichen werden nicht maskiert | sonst würden einzelne Zeichen in allen Ausgaben ersetzt |
| R3 | Wiederholung einer HMAC-Anfrage innerhalb `maxAge` bzw. ohne Zeitstempel | Runnel speichert keine Signaturen; Anbieter wie GitHub senden keinen Zeitstempel; TLS schützt vor dem Mitschneiden |
| R4 | `core.script` kann viel Speicher belegen | goja kennt keine harte Grenze; Zeitlimit und Abbruch begrenzen indirekt |
| R5 | Unsignierte `runnel.exe` | Authenticode nach 1.0 (TESTPLAN K9); Herkunft über Attestierungen prüfbar |
| R6 | Wer den Editor erreicht, kann alles | keine Benutzerverwaltung ([ADR 0005](adr/0005-mehrbenutzerbetrieb.md)); Rollen nur über eine neue ADR |
| R7 | Secrets im Klartext mit der Quelle `inline` | ausdrücklich gewählt, für Entwicklung und einfache APIs; der Editor zeigt eine Warnung |

## 7. Pflege

Bei jeder neuen Angriffsfläche: Zeile in Abschnitt 4 ergänzen, Ablehnungen testen (AGENTS.md), Befunde und
Restrisiken aktualisieren. Erledigte Befunde wandern mit Verweis auf den PR aus Abschnitt 5 in die Tabelle ihrer
Angriffsfläche.
