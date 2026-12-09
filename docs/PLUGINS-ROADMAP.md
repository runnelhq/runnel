# Runnel – Roadmap der Plugins und SDKs

Ideen und Plan für offizielle Plugins und SDKs. Sie liegen in eigenen Repositorys mit eigenem Release-Takt
(`runnelhq/plugin-<name>`, `runnelhq/sdk-<sprache>`; ADR 0013 und [ADR 0019](adr/0019-plugin-protokoll.md)).

**Abgrenzung:** Alles, was Runnel selbst ändert – Plugin-Protokoll, Schlüssel in `describe`, Freigabe und Verteilung
von Plugins, `secrets.get` –, steht als Schritt in der [Roadmap](ROADMAP.md). Diese Datei verweist darauf
(Abschnitt [Abhängigkeiten vom Kern](#abhängigkeiten-vom-kern)). Für die Arbeit in den Plugin-Repositorys gelten
[AGENTS.md](../AGENTS.md) und [docs/dev/PLUGINS.md](dev/PLUGINS.md) sinngemäß; jedes Repository hat eigenes README und
CHANGELOG.

**Zeitpunkt:** Mit 1.0 sagt Runnel das Plugin-Protokoll stabil zu ([ADR 0029](adr/0029-stabilitaet-versionen.md)).
Empfehlung: Neue Plugins beginnen nach 1.0; bis dahin werden nur bestehende Plugins und SDKs gepflegt.

## Kern oder Plugin

Entscheidung des Maintainers 2026-11-26:

- **In den Kern** gehört Allgemeines, das viele brauchen: `http` mit starker Anmeldung (OAuth mit Zertifikat bzw.
  signierter Client-Assertion), Dateitransfer, SMTP und später IMAP, verbreitete Datenbanken.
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
| [`runnelhq/sdk-rust`](https://github.com/runnelhq/sdk-rust) | SDK | Rust | v0.1.0 | wie das Go-SDK, idiomatisch in Rust |
| [`runnelhq/plugin-iban`](https://github.com/runnelhq/plugin-iban) | Plugin | Go | veröffentlicht (S51) | IBAN prüfen |
| [`runnelhq/plugin-ldap`](https://github.com/runnelhq/plugin-ldap) | Plugin | Go | veröffentlicht (S51) | Verzeichnisse abfragen (LDAP, Active Directory) |
| [`runnelhq/plugin-faker`](https://github.com/runnelhq/plugin-faker) | Plugin | Rust | v0.1.0 | Testdaten erzeugen und pseudonymisieren |

Die aktuellen Versionen stehen in den Releases der Repositorys.

## Offene Arbeiten an bestehenden Plugins und SDKs

| Nr. | Thema | Inhalt | Hängt ab von |
|---|---|---|---|
| P1 | Referenz in `describe` | `outputs`, `records`, `errors`, `limits` in beiden SDKs anbieten und in den offiziellen Plugins füllen, damit Editor und Website die volle Hilfe zeigen (Format: Nachtrag E15b zu ADR 0014) | E15b ✅ |
| P2 | IDs im Go-SDK | Prüfung der JSON-RPC-IDs wie im Rust-SDK (ganze Zahl im Bereich von int64 oder Text, sonst `-32600`; Nachtrag zu ADR 0019) | – |
| P3 | Ideen für `plugin-ldap` | `ldap.lookup` je Datensatz (Transform), Passwörter in Active Directory setzen | – |
| P4 | Datei nach ADR 0032 | `plugin.yaml` der drei offiziellen Plugins in `<name>.plugin.yaml` umbenennen und `name:` entfernen ([ADR 0032](adr/0032-einheitliche-dateien-und-namen.md), Abschnitt 8); zeitgleich mit dem Release von Runnel, das ADR 0032 enthält | U1 ✅ |

## Ideen für neue Plugins (nach 1.0)

| Nr. | Plugin | Inhalt | Hängt ab von |
|---|---|---|---|
| P10 | `plugin-msgraph` | Microsoft 365 über Microsoft Graph, soweit nicht im Kern: Dateien (SharePoint, OneDrive) sind seit S92 als Connection `m365` im Kern, Mail senden ist als S93 geplant, Mail abrufen ebenfalls im Kern; Teams-Nachrichten in einen Kanal gehen über einen Webhook von „Workflows“ mit `http.request` (Beispiel). Übrig bleiben z. B. Listen in SharePoint (Einträge lesen und schreiben), Kalender, Teams mit delegierter Anmeldung | Connection `m365` (S92); `http.request` mit `m365` (S94, [#549](https://github.com/runnelhq/runnel/issues/549)) für Bausteine aus YAML wie `msgraph.libraries` |
| P11 | `plugin-google` | Google Drive, Gmail | – |
| P12 | `plugin-elo` | ELO ECM/DMS | – |
| P13 | `plugin-pdf` | PDF lesen und erzeugen | – |
| P14 | SAP, DATEV | Anbindung je nach Bedarf | – |
| P15 | Tresore | z. B. Azure Key Vault als Secret-Quelle | `secrets.get` im Protokoll |
| P16 | `plugin-notify` | Benachrichtigungen nur aus YAML-Bausteinen, ohne Programm: `notify.teams`, `notify.slack`, `notify.webhook` (aus `http.request`, Webhook-Adresse als Secret über `with:`), `notify.mail` (aus `mail.send` mit `smtp`-Connection über `with:`), `notify.run-failed` für Fehler-Workflows (ADR 0027), nutzt die übrigen Bausteine des Plugins. Pilot für Plugins ohne `executable` (Freigabe mit Typen und festen Hosts, Maskierung, Fehlermeldungen mit Präfix); CI gegen einen lokalen Testserver | zusammengesetzte Bausteine aus Plugins ([ZUSAMMENGESETZTE-BAUSTEINE.md](ZUSAMMENGESETZTE-BAUSTEINE.md), Reihenfolge Schritt 5) |
| P17 | `plugin-azure` | Azure Blob Storage (nicht S3-kompatibel, daher nicht im Kern wie S3 mit S87): Dateien auflisten, hoch- und herunterladen, löschen, verschieben in eigenen Actions; Anmeldung mit Schlüssel, SAS oder Entra ID; ggf. zusammen mit Azure Key Vault (P15) | – |

## Ideen für weitere Bausteine

Notizen zu Actions und Transforms, die als Plugin kommen könnten. Eine Zeile je Thema; Actions liefern einen Wert für
den Workflow, Transforms Datensätze für Pipelines (z. B. eine Zeile je Laufwerk oder Dienst).

### System (`plugin-system`)

Zustand des eigenen Rechners abfragen, zunächst **nur die aktuellen Werte**, und Windows-Dienste steuern. Vergleiche mit Grenzwerten, Meldung beim
Wechsel des Zustands und Verlauf über die Zeit gehören nicht dazu; geprüft wird im Workflow mit `core.check`.

| Nr. | Baustein | Art | Inhalt |
|---|---|---|---|
| P30 | `system.disk` | Action, Transform | Laufwerke bzw. Ordner (auch UNC-Pfade): `free`, `total`, `percentFree`; ohne Angabe alle lokalen Laufwerke |
| P31 | `system.cpu` | Action | mittlere Auslastung über eine kurze Messdauer (`duration`, Standard 5 s, mit Obergrenze): `percent`, `cores` |
| P32 | `system.memory` | Action | Arbeitsspeicher: `used`, `total`, `percent` |
| P33 | `system.services` | Action, Transform | Windows-Dienste nach Namen oder Muster (`MSSQL*`): `name`, `displayName`, `state`, `startType` |
| P34 | `system.service-start`, `system.service-stop`, `system.service-restart` | Action | Windows-Dienst starten, stoppen bzw. neu starten und warten, bis er läuft bzw. steht (`timeout`); Output der Zustand danach; abhängige Dienste nur mit ausdrücklicher Option |
| P35 | `system.file-info` | Action, Transform | Angaben zu Dateien und Ordnern über `file.list` hinaus (dort: `path`, `name`, `size`, `modified`, `folder`): `created`, `accessed`, Attribute (`readOnly`, `hidden`, `system`, `archive`), Besitzer (`owner`, z. B. `DOMAIN\user`), Berechtigungen als Liste der ACL-Einträge (`account`, `rights`, `allow`/`deny`, `inherited`), Version von `.exe`/`.dll`; nur lesen |
| P36 | `system.file-hash` | Action, Transform | Prüfsumme einer Datei (`sha256`, wahlweise weitere), gestreamt gelesen |

- **Plattformen:** Windows über die Windows-API (`golang.org/x/sys/windows`), ohne PowerShell; `disk`, `cpu` und
  `memory` auch unter Linux, `system.services` nur unter Windows mit klarer Meldung auf anderen Systemen.
- **Alternative zu P34:** eine Action `system.service` mit `do: start|stop|restart` statt drei Actions. Drei getrennte
  Namen sind leichter zu finden und zu dokumentieren (Katalog, Hilfe, Icons); eine Action hält die gemeinsamen Optionen
  (`timeout`, abhängige Dienste) an einer Stelle. Entschieden wird bei der Umsetzung.
- **Dateien (P35, P36):** Besitzer und Berechtigungen über die Sicherheits-API von Windows; Kontonamen aus dem Active
  Directory können langsam sein (Zwischenspeicher je Lauf). Unter Linux nur, was es dort gibt (`readOnly` aus den
  Rechten, Besitzer als Benutzername). Rechte setzen gehört nicht dazu.
- **Rechte:** Abfragen gehen ohne Administratorrechte, auch im Dienst als LocalService. Starten, Stoppen und Neustart
  brauchen das Recht am jeweiligen Dienst (meist Administrator); fehlt es, eine verständliche Meldung (Testplan unter
  Windows).
- **Nur der eigene Rechner;** andere Rechner (Remote-SCM, WMI) wären ein eigenes Thema.
- **Sprache:** Go mit `sdk-go`. Den freien Platz liest Runnel für `/health` schon selbst (`internal/server/health/diskfree_*.go`).
- **Später, nicht Teil des Plugins:** Grenzwerte und Meldung beim Wechsel brauchen einen Zustand zwischen Läufen im
  Kern (wäre ein Schritt der [Roadmap](ROADMAP.md) mit ADR).
- **Ändern des Rechners** (Software, Registry, Konfigurationsdateien) gehört nicht in `plugin-system`, sondern in ein
  eigenes Plugin mit eigener Freigabe: siehe [`plugin-machine`](#konfiguration-des-rechners-plugin-machine).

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
| P42 | `machine.packages` | Transform | Installierte Software aus den Uninstall-Einträgen (64 und 32 Bit): `name`, `version`, `publisher`, `installDate`, `productCode`; nur lesen |
| P43 | `machine.ini`, `machine.json-set`, `machine.xml-set` | Action | Einen Wert in einer Konfigurationsdatei setzen oder entfernen (Abschnitt und Schlüssel, JSON-Pfad, XPath); Kodierung, BOM und Zeilenenden bleiben, Kommentare in INI und XML auch; Sicherung der alten Datei auf Wunsch |
| P44 | `machine.line` | Action | Eine Zeile in einer Textdatei sicherstellen oder entfernen (wie `lineinfile`: Muster, Position) |
| P45 | `machine.env` | Action | Umgebungsvariable des Systems bzw. Benutzers setzen oder entfernen, `PATH` als Liste (Eintrag hinzufügen/entfernen) |
| P46 | `machine.service-config` | Action | Starttyp, Konto und Beschreibung eines Windows-Dienstes (Starten und Stoppen: P34 in `plugin-system`) |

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
- **Teilung:** zuerst P40 und P43 (häufig, ohne Installer-Eigenheiten), dann P41/P42, dann der Rest.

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
- **Kern-Bausteine in Plugins nutzen** (Idee, noch kein Beschluss): Viele Plugins wären vorkonfigurierte Kern-Bausteine
  mit etwas Zusatzlogik (z. B. `plugin-msgraph` um `http.request`). Heute geht das nicht; ein Plugin muss HTTP,
  Anmeldung und Paginierung selbst mitbringen. Wege:
  - **A. Zusammengesetzte Bausteine** ohne Code (Empfehlung): Ein Plugin bringt YAML-Bausteine in `actions/` und
    `transforms/` mit, lesbar im Editor; `executable` wird optional. Plugins übernehmen damit die Aufgabe der früher
    geplanten Bibliotheken. Konzept: [ZUSAMMENGESETZTE-BAUSTEINE.md](ZUSAMMENGESETZTE-BAUSTEINE.md). Pilot: P16
    `plugin-notify`, danach P10 `plugin-msgraph` als Fall mit YAML und Programm.
  - **B. Rückruf an den Host:** Methode wie `host.execute` im Protokoll, mit der ein Plugin eine Kern-Action ausführen
    lässt und `output` zurückbekommt; erlaubte Typen in `<name>.plugin.yaml` und bei der Freigabe angezeigt, Connections nur
    über den Namen (ohne Werte), Grenzen für Tiefe und Zeit, zunächst nur Actions. Neue Sicherheitsgrenze, braucht eine
    ADR; nach 1.0 additiv möglich, daher erst, wenn ein Plugin es braucht.
  - **C. Kern als Go-Bibliothek** (`pkg/`): nicht verfolgt – hilft nur Go-Plugins und koppelt die Versionen.
