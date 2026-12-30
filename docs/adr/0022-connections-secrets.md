# ADR 0022: Connections und Secrets

- **Status:** Angenommen
- **Datum:** 2026-11-22
- **Bezug:** KONZEPT Kap. 2.5, 2.6, 4.2, 8, 12; [ADR 0004 – MIT-Lizenz](0004-lizenz-mit.md),
  [ADR 0005 – Mehrbenutzerbetrieb](0005-mehrbenutzerbetrieb.md), [ADR 0007 – Typsystem](0007-typsystem-pipelines.md),
  [ADR 0012 – KI-Fähigkeit](0012-ki-faehigkeit.md), [ADR 0013 – Typnamen](0013-typnamen-namensraeume.md),
  [ADR 0014 – Descriptor](0014-action-descriptor-schema.md), [ADR 0019 – Plugins](0019-plugin-protokoll.md),
  [ADR 0020 – Relative Pfade](0020-relative-pfade.md), Roadmap S20, S21, S23, S39

## Kontext

Viele geplante Bausteine sprechen mit Systemen, die Adresse und Zugangsdaten brauchen:

- Datenbanken: `db.*`, S20, S21, S23
- Dateitransfer: FTP/SFTP
- Mail: SMTP, IMAP
- HTTP-APIs: `http.request` mit Basis-URL und Anmeldung
- Modell-Anbieter und MCP-Server: ADR 0012

Das Konzept nennt dafür **Connections** als Metadaten-Objekt unter `connections/` und **Secrets** im Secret-Store
(`${secret:…}`), beschreibt aber weder Format noch Regeln. Die Beispiele (`connection: smtp-office365`,
`connection: crm-api`) setzen sie schon voraus. Der Secret-Store (S39) steht im Backlog. S20 plant als Übergang
Passwörter in Umgebungsvariablen; beim Windows-Dienst müssten sie am Dienstkonto gesetzt werden.

Weitere offene Punkte:

- Der MySQL-Treiber `go-sql-driver/mysql` steht in KONZEPT 4.2, ist aber MPL-2.0. Das passt nicht zu ADR 0004.
  (Überholt: [Nachtrag 2026-12-22](#nachtrag-2026-12-22-815-mysql-und-mariadb-mit-mysql).)
- `ftp` und `sftp` sind zwei reservierte Namensräume für dasselbe Thema.
- Ausdrücke im SQL-Text würden SQL-Injection ermöglichen, z. B. mit Parametern eines HTTP-Triggers.

## Entscheidung

### 1. Connection-Dateien

Eine Connection ist eine Datei **`connections/<name>.yaml`** im Projekt, versioniert mit Git wie Workflows. *Seit
[ADR 0032](0032-einheitliche-dateien-und-namen.md): `<name>.connection.yaml` in einem beliebigen Ordner, ohne Feld
`name`; ebenso `<name>.environment.yaml` (Nachtrag 2026-12-08).*

```yaml
# connections/erp-sql.yaml
kind: Connection
apiVersion: runnel/v1
name: erp-sql                     # muss dem Dateinamen entsprechen (wie bei Environments)
type: sqlserver
description: ERP-Datenbank, nur lesend
with:
  host: ${ERP_HOST}
  database: ERP
  user: runnel_read
  password: ${secret:erp-sql-password}
  encrypt: true
```

- **`type`** wählt die Art der Verbindung. Die Felder unter `with` beschreibt ein Descriptor mit JSON-Schema, wie bei
  Actions und Transforms (ADR 0014). Daraus entstehen die Prüfung bei `validate` und das Formular im Editor. Unbekannte
  Felder sind ein Fehler.
- **Eingebaute Typen** (je mit dem Schritt, der sie braucht):

  | Typ | Für |
  |---|---|
  | `sqlserver`, `postgres`, `oracle`, `sqlite`, `odbc` | `db.*` |
  | `sftp`, `ftps`, `ftp` | `transfer.*` |
  | `smtp`, `imap` | `mail.*` |
  | `http` | `http.request` |
  | `anthropic`, `openai`, `ollama` | `ai.*` |
  | `mcp` | `mcp.*` |

- **Plugins** bringen vorerst keine eigenen Connection-Typen mit; sie bekommen Werte über ihre `config`. Eigene Typen aus
  Plugins wären eine Erweiterung von ADR 0019.

### 2. Werte je Environment über Variablen

Unterschiede zwischen Umgebungen stehen **nicht** in der Connection-Datei, sondern in Variablen des Projekts bzw. des
Environments: `host: ${ERP_HOST}` mit `ERP_HOST` in `environments/prod.yaml`. Es gibt keine Abschnitte je Environment in
der Datei. So gibt es genau eine Stelle für Unterschiede, und `validate` prüft Variablen schon je Environment
(KONZEPT 2.5).

### 3. Verwendung in Bausteinen

- Bausteine nennen die Connection mit **`connection: <name>`**. Das Feld hat im Schema das Format
  `runnel-connection` und die erlaubten Typen, z. B. `x-runnel-connection: [sqlserver, postgres, oracle, sqlite, odbc]`.
  Der Editor bietet dann eine Auswahl an.
- `validate` prüft feste Namen: Die Connection existiert, ihr Typ passt, ihre Felder sind gültig, ihre Variablen sind
  definiert.
- Namen mit `${…}` oder `{{ … }}` werden beim Lauf geprüft und bekommen bei `validate` eine Warnung, wie dynamische Ziele
  (ADR 0008, Nachtrag S25b).
  Seit E57 prüft `validate` Namen aus Variablen je Environment, siehe Nachtrag 2026-12-24.
- Der Baustein erhält die aufgelöste Connection: Variablen und Secrets sind ersetzt. Die Werte erscheinen nie im Log
  oder im Ergebnis.

### 4. Secrets und Secret-Quellen

**Schreibweise.** Workflows und Connections schreiben `${secret:NAME}` oder, mit ausdrücklicher Quelle,
`${secret:QUELLE/NAME}`. Woher der Wert kommt, entscheidet die Konfiguration, nicht der Workflow.

**Secret-Quellen** sind Metadaten-Dateien im Projekt, wie Connections:

```yaml
# secret-stores/company-vault.yaml
kind: SecretStore
apiVersion: runnel/v1
name: company-vault               # muss dem Dateinamen entsprechen
type: azure-keyvault
with:
  url: https://contoso-runnel.vault.azure.net
  auth: managed-identity
  cache: 5m
```

```yaml
# environments/prod.yaml
kind: Environment
apiVersion: runnel/v1
name: prod
secretStore: company-vault        # Standardquelle für ${secret:NAME} in diesem Environment
variables: { … }
```

- **Standardquelle:** `secretStore` im Environment, sonst in `project.yaml`, sonst `local`. So nutzt z. B. dev den lokalen
  Store und prod einen Tresor, ohne dass sich Workflows oder Connections ändern.
- **Eingebaut immer vorhanden** (ohne Datei; seit R5a nur `env` und `inline` setzbar, seit S39d wieder `local`, siehe Nachträge 2026-11-26 und 2026-11-27): `local` (lokaler Store des Projekts), `shared` (lokaler Store, für alle
  Projekte des Kontos gemeinsam) und `env` (Umgebungsvariablen; `${env:NAME}` bleibt als Schreibweise für nicht
  geheime Werte). Diese Namen sind für eigene Quellen reserviert.
- **Typen:**

  | Typ | Was | Wann |
  |---|---|---|
  | `local` | eigener Store (unten) | S39a |
  | `env` | Umgebungsvariablen des Prozesses | S39a |
  | `windows-credentials` | Windows-Anmeldeinformationsverwaltung | bei Bedarf |
  | `azure-keyvault` | Azure Key Vault über die REST-API, ohne SDK; Anmeldung per Managed Identity, Client-Secret oder Zertifikat | bei Bedarf |
  | `vault` | HashiCorp Vault / OpenBao über die HTTP-API, ohne Client-Bibliothek (MPL); Token oder AppRole | bei Bedarf |
  | `aws-secrets`, `gcp-secrets` | Cloud-Tresore | später |
  | Plugin | ein Plugin bietet eine Quelle an (neue Methode `secrets.get`, Nachtrag zu ADR 0019) | später |

- **Kein `exec`:** Eine Quelle, die ein Programm startet (z. B. `op read`), gibt es nicht. Sie würde ein fremdes Projekt
  Code ausführen lassen; Fälle wie 1Password oder KeePass laufen über ein freigegebenes Plugin (ADR 0019, Nachtrag).
- **Anmeldung am Tresor:** über die Identität des Rechners (Managed Identity, gMSA/Kerberos) oder ein Secret aus einer
  anderen Quelle, z. B. `clientSecret: ${secret:local/vault-client}`. Ketten enden immer bei `local`, `env` oder der
  Identität des Rechners; Zyklen sind ein Fehler.
- **Lesen und Schreiben:** Runnel liest aus allen Quellen, schreibt aber nur in `local` (später ggf.
  `windows-credentials`). Tresore pflegt man mit deren Werkzeugen.
- **Verfügbarkeit:** Ist eine Quelle nicht erreichbar oder fehlt ein Secret, startet ein Lauf nicht; die Meldung nennt
  Quelle und Namen, nie einen Wert. Werte werden je Quelle im Speicher zwischengespeichert (`cache`, Standard 5 min),
  nie auf der Platte. `validate` prüft die Konfiguration der Quellen, ruft aber keine Werte ab.

**Der lokale Store (`local`, Schritt S39a vor S20):**

- **Ablage außerhalb des Projekts:** für Benutzer `%LOCALAPPDATA%\runnel\secrets.db` bzw.
  `<Konfigurationsordner>/runnel/secrets.db`, für den Dienst `%ProgramData%\runnel\secrets\` (geschützt wie der Ordner
  des Zertifikats). Verschlüsselt mit AES-256-GCM; der Schlüssel ist unter Windows per **DPAPI** an Benutzer bzw.
  Dienstkonto gebunden, sonst kommt er aus `RUNNEL_MASTER_KEY` oder einem Master-Passwort beim Start.
- **Je Projekt:** Werte gehören zum Projekt (über seinen Ordner); zwei Projekte mit `erp-password` teilen sich den Wert
  nicht. Gemeinsame Werte nur ausdrücklich über die Quelle `shared` (`${secret:shared/NAME}`).
- **Inhalt:** Text, mehrzeiliger Text (z. B. private SSH-Schlüssel, PEM) und Dateien (z. B. PFX, als Base64) über
  `--from-file`. Je Secret Änderungszeit und optional ein **Ablaufdatum** (`--expires`), vor dem `runnel secret list`
  und der Editor warnen.
- **Bedienung:**
  - `runnel secret set <name>` liest den Wert verdeckt von der Konsole, von stdin oder mit `--from-file`, nie als Argument.
  - `runnel secret list` zeigt Namen, Änderungszeit und Ablauf, keine Werte.
  - `runnel secret delete <name>`.
  - **`runnel secret missing`** zeigt, welche Secrets das Projekt braucht (aus Connections und Feldern mit
    `secret`-Format) und welche in der jeweiligen Quelle fehlen; bei Tresoren nur, wenn das Recht zum Auflisten besteht,
    sonst „nicht prüfbar“.
  - `runnel secret export` / `import`: verschlüsselte Datei mit eigenem Passwort, für Umzug und Sicherung.
  - Alles mit `--service` für den Store des Dienstes (Administratorrechte).
- **Editor:** Secrets setzen und löschen, **nie anzeigen**; Hinweis auf fehlende und bald ablaufende Secrets (Mockup).
  Im Netzbetrieb (S40b) ist das Setzen im Editor standardmäßig aus und nur per Schalter am Server erlaubt.

**Wo Secrets hinfließen dürfen:**

- `${secret:…}` ist **nur in Connection- und SecretStore-Dateien und in Feldern mit `secret`-Format** erlaubt, nicht
  in beliebigen Texten wie `core.log`. So landet ein Secret nicht versehentlich in Log, Datei oder Ergebnis.
- **Plugins** erhalten ein Secret nur über ein Feld mit `secret`-Format in ihrer Konfiguration; ihr Log wird ebenso
  maskiert.
- **Maskierung:** Alle aufgelösten Secret-Werte ersetzt Runnel in Log, Fehlermeldungen, Vorschau, Ereignissen und
  Ergebnissen durch `***`, ebenso Werte aus `${env:…}`, die in Connections stehen. Werte unter 4 Zeichen werden nicht
  maskiert, damit nicht jedes einzelne Zeichen ersetzt wird. Die Maskierung erkennt nur den exakten Wert; kodiert
  (Base64, URL-kodiert) oder in Teilen bleibt er erkennbar. Die Doku sagt das deutlich.

### 5. Datenbanken: Werte nur als Parameter

- **Abfragen** in `db.table-input`, `db.execute` und `db.lookup` bekommen Werte **nur als Parameter**:

  ```yaml
  sql: SELECT * FROM orders WHERE region = @region AND day >= @from
  params:
    region: "{{ params.REGION }}"
    from: ${IMPORT_DATE}
  ```

  `${…}` und `{{ … }}` im SQL-Text selbst sind ein Fehler bei `validate`. Bezeichner (Tabellen- und Spaltennamen) aus
  Variablen gibt es nur über eigene Felder wie `table:`, die gegen ein Muster für Bezeichner geprüft und vom Treiber
  quotiert werden. Platzhalter schreibt man einheitlich `@name`; Runnel übersetzt sie in die Syntax des Treibers.
- **Typen:** Die Zuordnung zu ADR 0007 legt der Schritt S20 je Treiber in einer Tabelle fest. `decimal` bleibt exakt
  (nie `float64`), `date` und `datetime` werden getrennt, `NULL` wird `null`.
- **Verbindungen:**
  - Ein Pool je Connection und Environment im Server, mit Obergrenze offener Verbindungen (Standard 4).
  - Timeout je Abfrage (Standard 5 min); ein Abbruch des Laufs bricht die Abfrage ab.
  - Transaktionen je Baustein mit `commitSize`; „Unique Connection“ (eine Transaktion je Pipeline) folgt mit S21.
- **Treiber:**

  | Treiber | Lizenz |
  |---|---|
  | `microsoft/go-mssqldb` (mit Windows-Authentifizierung) | BSD-3 |
  | `jackc/pgx/v5` | MIT |
  | `sijms/go-ora` | MIT |
  | `modernc.org/sqlite` | BSD-3 |
  | `alexbrainman/odbc` | BSD-3 |

  Die Lizenzen wurden bisher nicht geprüft. Jeder Treiber kommt mit seinem Schritt, die Lizenz wird im PR geprüft und in
  den `THIRD_PARTY_NOTICES` geführt.
- **MySQL/MariaDB entfällt vorerst.** `go-sql-driver/mysql` ist MPL-2.0 und passt nicht zu ADR 0004. Bis eine Lösung
  mit passender Lizenz gefunden ist, geht MySQL über `odbc` oder ein Plugin. Der Typ `mysql` bleibt reserviert.
  (Überholt: [Nachtrag 2026-12-22](#nachtrag-2026-12-22-815-mysql-und-mariadb-mit-mysql) lässt den Treiber zu.)
- **Sicherheit der Verbindung:**
  - TLS ist an, wo der Treiber es kann. `encrypt: true` ist Standard bei SQL Server.
  - Zertifikate werden geprüft. `trustServerCertificate: true` gibt es nur als ausdrückliche Option, und `validate`
    warnt dann.

### 6. Dateitransfer: ein Namensraum `transfer`

Statt zweier Namensräume `ftp` und `sftp` gibt es **einen Namensraum `transfer`**. Das Protokoll steht in der Connection
(`type: sftp | ftps | ftp`), wie bei `archive` das Format.

- Actions: `transfer.upload`, `transfer.download`, `transfer.list`, `transfer.delete`, `transfer.move`,
  `transfer.mkdir`, `transfer.exists`, `transfer.wait`.
- Die Optionen und Ergebnisse entsprechen den gleichnamigen `file.*`-Actions: Platzhalter, Konfliktprüfung vor dem
  ersten Schreiben, Ergebnis als Pfadliste, Schreiben über eine temporäre Datei mit anschließendem Umbenennen.
- **SFTP:** Der Fingerprint des Hostschlüssels steht in der Connection (`hostKey: SHA256:…`). Ohne ihn baut Runnel keine
  Verbindung auf und nennt in der Meldung den Fingerprint des Servers zum Prüfen. „Beim ersten Mal vertrauen“ gibt es
  nicht.
- **FTP ohne TLS** nur mit `insecure: true` in der Connection; `validate` warnt dann (wie `--triggers-insecure`).
- Grenzen: Timeout je Verbindung und je Übertragung; eine Größengrenze je Datei ist optional.

### 7. Mail und HTTP-APIs

- **`smtp`:** Host, Port, TLS (`starttls` oder `tls`), Anmeldung `password` oder **`oauth2`** (Client Credentials:
  Tenant, Client-ID, Secret). Office 365 schränkt die Anmeldung mit Passwort für SMTP ein; deshalb ist OAuth2 von
  Anfang an vorgesehen.
- **`imap`:** wie SMTP, dazu Grenzen für Anzahl und Größe der Nachrichten je Abruf. Einzelheiten im
  [Nachtrag S101](#nachtrag-2026-12-29-s101-934-mails-lesen-mit-imap).
- **`http`:** `baseUrl`, Standard-Header und Anmeldung: `bearer`, `basic`, `apiKey` (Header oder Query) oder `oauth2`
  (Client Credentials, Token im Speicher bis kurz vor Ablauf). Dazu Proxy und Zertifikatsprüfung (nur ausdrücklich
  abschaltbar).
  - Mit `connection:` gilt `url:` in `http.request` relativ zur Basis-URL; ein absoluter `url:` zu einem anderen Host
    ist ein Fehler, damit Zugangsdaten nicht an fremde Hosts gehen.

### 8. Verbindung testen

Der Editor bietet „Test connection“ über `POST /api/v1/connections/{name}/test`:

- **Lokal:** nur über den lokalen Server, mit dem Schutz von ADR 0005 (Origin, DNS-Rebinding).
- **Inhalt:** nur mit der gespeicherten Connection (aufgelöst für das gewählte Environment), keine frei übergebenen
  Hosts.
- **Grenzen:** Zeitgrenze 15 s, höchstens ein Test je Connection gleichzeitig.
- **Ergebnis:** Erfolg oder Meldung ohne Werte von Secrets. Bei SFTP mit unbekanntem Hostschlüssel enthält die Meldung
  den Fingerprint.

### 9. Einheitliche Regeln für Metadaten-Dateien

Für `Project`, `Environment`, `Trigger`, `Connection`, `SecretStore`, `Plugin` und später `RunConfig` gilt:

- `kind` und `apiVersion` sind Pflicht.
- Wo es einen Ordner je Art gibt, gilt **Name gleich Dateiname**. *Seit ADR 0032 für alle Bausteine: der Name ist der
  Dateiname ohne Endung `.<art>.yaml`, ohne Feld `name` (Nachtrag 2026-12-08).*
- Unbekannte Felder sind ein Fehler.
- `validate` prüft die Datei.
- Der Explorer zeigt die Datei mit eigenem Symbol.
- Verweise auf eine Datei (Connection, Workflow, Pipeline) passt das Umbenennen im Editor an (wie E12).

Abweichungen bestehender Dateiarten gleicht der Schritt an, der sie zuerst betrifft.

### Sicherheit

- **Secrets** liegen nie im Projekt und nie im Klartext auf der Platte; der Schlüssel ist an Benutzer bzw. Dienstkonto
  gebunden (DPAPI). Werte erscheinen weder in Logs, Fehlermeldungen, Vorschau, Ereignissen noch Ergebnissen
  (Maskierung).
- **`${secret:…}`** ist nur in Connections, Secret-Quellen und Feldern mit `secret`-Format erlaubt.
- **Secret-Quellen** im Projekt enthalten nur Adresse und Art der Anmeldung, keine Werte; eine Quelle, die Programme
  startet, gibt es nicht. Tresore werden nur gelesen; Werte liegen nur im Speicher und nur für die Dauer von `cache`.
- **Export** des lokalen Stores nur verschlüsselt mit eigenem Passwort; der Editor zeigt Werte nie an.
- **SQL:** Werte nur als Parameter, Bezeichner nur über geprüfte Felder. Das schützt vor SQL-Injection auch bei Werten
  aus HTTP-Triggern.
- **Transport:**
  - TLS und Zertifikatsprüfung sind Standard; Abschalten nur ausdrücklich und mit Warnung.
  - SFTP nur mit bekanntem Hostschlüssel.
  - Zugangsdaten einer HTTP-Connection gehen nur an deren Host.
- **„Test connection“** nur für gespeicherte Connections, mit Zeitgrenze, ohne Secret-Werte in der Antwort.
- **Grenzen:** Timeouts je Abfrage bzw. Übertragung und Obergrenzen für offene Verbindungen.
- **Tests für Ablehnungen** gehören zu den jeweiligen Schritten:
  - `${secret:…}` an verbotener Stelle
  - fehlendes Secret und nicht erreichbare Quelle (Lauf startet nicht, Meldung ohne Wert)
  - Zyklus in der Anmeldung von Quellen
  - Ausdruck im SQL-Text
  - fremder Host bei HTTP-Connection
  - unbekannter Hostschlüssel
  - FTP ohne `insecure`
  - Zeitüberschreitung des Tests

## Betrachtete Alternativen

- **Abschnitte je Environment in der Connection-Datei:** verworfen (vom Maintainer entschieden). Unterschiede stünden
  dann an zwei Stellen, Variablen leisten dasselbe.
- **`file.*` mit `connection:` statt eigenem Namensraum:** verworfen (vom Maintainer entschieden). Die lokalen Actions
  bekämen Optionen, die nur für entfernte Server gelten; Fehlerbilder und Grenzen unterscheiden sich.
- **MySQL mit `go-sql-driver/mysql`:** vorerst verworfen wegen MPL-2.0 (vom Maintainer entschieden).
  Überholt durch den [Nachtrag 2026-12-22](#nachtrag-2026-12-22-815-mysql-und-mariadb-mit-mysql).
- **Passwörter bis S39 nur über Umgebungsvariablen:** verworfen. Für den Windows-Dienst ist das umständlich und
  fehleranfällig; ein kleiner Kern des Secret-Stores ist überschaubar.
- **Ein fest eingebauter Speicher ohne Quellen:** verworfen. Teams mit Tresor müssten Werte doppelt pflegen; mit
  Quellen bleibt `${secret:NAME}` gleich und nur die Konfiguration je Environment ändert sich.
- **Quelle `exec`** (ein Programm liefert den Wert): verworfen (vom Maintainer entschieden). Sie würde Code aus dem
  Projekt ausführen; dafür gibt es Plugins mit Freigabe.
- **Secret-Quellen nur in der Rechner-Konfiguration:** verworfen (vom Maintainer entschieden). Im Projekt sieht jeder,
  woher die Secrets kommen, und `runnel secret missing` kann gezielt helfen; Werte und Zugangsdaten liegen dort nicht.
- **Secrets in einer Datei im Projekt (verschlüsselt):** verworfen. Ein Schlüssel müsste mitgegeben werden, und Git
  würde alte Stände behalten.

## Abstimmung

Mit dem Maintainer am 2026-11-22 abgestimmt: Werte je Environment über Variablen, ein Namensraum `transfer`, MySQL
vorerst nicht; Ort der Secrets, `${secret:…}` nur an bestimmten Stellen, Platzhalter `@name`, Standardwerte wie
vorgeschlagen; Secret-Quellen im Projekt ohne `exec`, lokaler Store je Projekt mit Export, Ablaufdatum und Editor nur
zum Setzen.

## Konsequenzen

- **Positiv:**
  - Zugangsdaten stehen an einer Stelle je Verbindung, sind getrennt vom Projekt und gegen Klartext und Log geschützt.
  - Der Editor erzeugt Formulare und Auswahl aus den Schemas.
  - Ein Muster für alle Arten von Verbindungen.
- **Negativ:**
  - Mehr Arbeit vor S20: Secret-Quellen mit lokalem Store, Connection-Format und Prüfung.
  - MySQL fehlte zunächst (seit S153 vorhanden, [Nachtrag 2026-12-22](#nachtrag-2026-12-22-815-mysql-und-mariadb-mit-mysql)).
  - Die strengen Regeln (nur Parameter im SQL, Hostschlüssel Pflicht) verlangen mehr Angaben.
- **Folgen für Dokumente:**
  - ADR 0013 erhält einen Nachtrag: `transfer` statt `ftp`/`sftp`.
  - KONZEPT 2.6, 4.2 (Treiber) und 8 werden angepasst.
  - Die Roadmap bekommt S39a (Secret-Quellen mit `local` und `env`, lokaler Store) vor S20, weitere Quellen als
    eigene Schritte bei Bedarf, ein Mockup für Connections und Secrets im Editor und die
    `transfer`-Actions als eigenen Schritt.

## Nachtrag 2026-11-22 (S39a): Reihenfolge der Quellen, Format der Felder

Abgestimmt mit dem Maintainer vor der Umsetzung.

- **Reihenfolge:** S39a bringt nur die Quelle `env` und den Rahmen: Schreibweise `${secret:[QUELLE/]NAME}`,
  Standardquelle über `secretStore:` (Environment, sonst `project.yaml`), die Regeln, wo Secrets stehen dürfen, und die
  Maskierung. Der lokale Store (`local`) folgt mit S39d, `shared`, Export/Import, Ablaufdatum und Secret-Quellen als
  Datei mit S39e. Workflows und Connections ändern sich dadurch später nicht.
- **Standardquelle bleibt `local`:** Bis S39d meldet `${secret:NAME}` ohne `secretStore:` „the local secret store is not
  available yet; set `secretStore: env` …“. Ein Standard `env`, der später auf `local` wechselt, würde bestehende Projekte
  ihre Werte an anderer Stelle suchen lassen.
- **Felder für Secrets:** Das Format heißt `runnel-secret` (Tag `schema:"format=runnel-secret"`, wie die übrigen
  Formate von Runnel). Solche Felder werden nur mit `${…}` aufgelöst, ohne Ausdrücke `{{ … }}`; so wird ein Wert nie Teil
  eines Ausdrucks oder seiner Fehlermeldung. Workflows lesen sie vor dem Start, ein fehlendes Secret verhindert den Lauf.
- **Keine Secrets über Variablen:** `${secret:…}` muss direkt im Feld stehen. Eine Variable, deren Wert ein Secret
  enthält, ist ein Fehler (in `project.yaml` und Environments schon beim Laden), sonst könnte das Secret über `${NAME}` in
  beliebige Texte gelangen.
- **Token der HTTP-Trigger:** `auth: { token: "${secret:[QUELLE/]NAME}" }` ist neben `${env:NAME}` erlaubt; gelesen wird
  über die Standardquelle des Environments des Triggers (sonst des Standard-Environments).
- **Maskierung:** Jeder Lauf hat eine eigene Maske mit den Werten, die er gelesen hat. Die Engines ersetzen sie in
  Ereignissen (Log, Fehler, Ausgaben), im Ergebnis eines Workflows und in der Datenvorschau. Die Datensätze einer Pipeline
  bleiben unverändert: Sie sind Daten für den nächsten Schritt.

## Nachtrag 2026-11-22 (S39a2): Quelle `inline` für Klartext

Abgestimmt mit dem Maintainer. Abweichung von „Secrets liegen nie im Projekt“, bewusst und sichtbar:

- **Zweck:** Entwicklungssysteme und einfache APIs mit geringer Auswirkung, für die ein Store auf jedem Rechner zu viel
  Aufwand wäre.
- **Form:** Eingebaute Quelle `inline`. Die Werte stehen unter `secrets:` im Environment bzw. in `project.yaml`
  (Environment vor Projekt), Namen wie bei `${secret:NAME}`. Workflows schreiben weiter `${secret:NAME}`; für die
  Produktion stellt man nur `secretStore:` des Environments um, z. B. auf `local`.
- **Behandlung wie jedes Secret:** nur in Secret-Feldern und als Token, Maskierung im Lauf. Die Werte gehen nicht über die
  JSON-API des Projekts hinaus (die Datei selbst liest der Editor wie jede Datei des Projekts).
- **Warnung statt Verbot:** `runnel validate` und der Editor warnen bei jedem `secrets:` mit Werten („secrets in plain
  text …“). Ein Schalter, der `inline` im Betrieb verbietet, ist vorerst nicht vorgesehen (vom Maintainer entschieden).
- **Portabler Betrieb** bleibt davon getrennt: Dort liegt der lokale Store neben der exe, mit Schlüsseldatei statt DPAPI
  (mit S39d bzw. dem portablen Modus).

## Nachtrag 2026-11-22 (S20a): Connections zuerst mit SQLite

Abgestimmt mit dem Maintainer vor der Umsetzung.

- **Reihenfolge:** S20 wird geteilt. S20a bringt den Rahmen (Dateien, Registry der Typen, Prüfung, Auflösung) mit dem
  Typ `sqlite` und der Action `db.execute`; S20b den Transform `db.table-input` und das Anpassen der Verweise beim
  Umbenennen; S20c SQL Server und PostgreSQL. Der lokale Store (S39d) folgt danach; bis dahin kommen Secrets aus `env`
  oder `inline`.
- **SQLite zuerst:** `modernc.org/sqlite` ist reines Go (kein CGO), BSD-3, und lässt sich ohne Datenbank-Server in der CI
  testen. Die Binärdatei wird um etwa 5 MB größer; derselbe Treiber dient später der Run-Historie (S26).
- **Formate:** `connection:` hat das Format `runnel-connection`, die erlaubten Typen stehen unter
  `x-runnel-connection` (Tag `schema:"connection=sqlite|…"`). SQL-Felder haben das Format `runnel-sql`: Die Engine
  reicht sie unverändert weiter; `${…}` oder `{{ … }}` darin sind ein Fehler bei `validate` und vor dem Lauf.
- **Auflösung:** Connections mit festem Namen werden vor dem Start aufgelöst. Eine fehlende Connection, Variable oder ein
  fehlendes Secret verhindert den Lauf; Secrets und die Werte von `${env:…}` in einer Connection kommen in die Maske des
  Laufs. Namen mit `${…}` oder `{{ … }}` werden beim Ausführen aufgelöst (Warnung bei `validate`).
- **Pool:** je Datenbank (Treiber und Datenquelle) für die Lebensdauer des Prozesses, höchstens 4 offene Verbindungen.
- **Pfade:** `path` einer SQLite-Connection ist relativ zum Projektordner (ADR 0020); der Ordner wird bei Bedarf angelegt.
- **Editor:** Dateien unter `connections/` sind wie Trigger im YAML-Editor bearbeitbar und werden geprüft (Reference aus
  `/schemas/connection`); ein eigenes Symbol und Formular folgen mit dem Mockup S39b.
- **S20b, `db.table-input`:** Die Typen der Felder folgen dem deklarierten Spaltentyp (`DECIMAL`/`NUMERIC` exakt als
  `decimal`, `DATE` als `date`, `DATETIME`/`TIMESTAMP` als `datetime`, `BOOLEAN` als `bool`, `NULL` als leer); sonst der
  Typ, den der Treiber liefert. Das Schema am Ausgang ist offen: Die Spalten stehen erst beim Lauf fest, und das Prüfen
  einer Pipeline öffnet keine Datenbank. Beim Umbenennen einer Connection passt der Editor `connection:` in Workflows und
  Pipelines und `name:` in der Datei an (wie E12; seit ADR 0032 nur noch `connection:`, die Datei hat kein `name:`).
- **S20c, SQL Server und PostgreSQL:** Treiber `microsoft/go-mssqldb` (BSD-3, mit `golang-sql/civil`, Apache 2.0) und
  `jackc/pgx/v5` (MIT), beide reines Go; die Binärdatei wird um etwa 5 MB größer. SQL Server ohne `user` meldet sich mit
  dem Windows-Konto an, unter dem Runnel läuft (nur unter Windows); `encrypt` ist standardmäßig an. PostgreSQL prüft
  das Zertifikat standardmäßig (`sslMode: verify-full`); pgx kennt keine benannten Parameter, daher übersetzt Runnel
  `@name` in `$1, $2 …` (gleicher Name, gleiche Nummer). `validate` warnt bei abgeschalteter Prüfung oder
  Verschlüsselung (`trustServerCertificate`, `encrypt: false`, `sslMode: require|disable`). Felder wie `port` sind Text
  wie bei Actions, damit sowohl `port: 1433` als auch `port: ${DB_PORT}` gehen.
- **S21, `db.table-output` und `db.upsert`:** Tabellen- und Spaltennamen werden nie als Parameter übergeben, daher nur
  `tabelle` oder `schema.tabelle` aus Buchstaben, Ziffern und `_`; Runnel setzt sie in Anführungszeichen (`"x"`, bei
  SQL Server `[x]`). Ohne `fields` schreibt der Transform alle Felder des Records außer denen mit `_` am Anfang
  (z. B. `_error`). Je `commitSize` Records eine Transaktion (Standard 1000); `timeout` gilt je
  Transaktion. Scheitert eine Transaktion, wird sie zurückgerollt; ohne Fehler-Link hält die Pipeline an, frühere
  Transaktionen bleiben. Mit Fehler-Link wiederholt der Transform die Records einzeln, jeder in eigener Transaktion, und
  gibt nur die fehlerhaften an den Link. Records gehen erst nach dem Commit weiter. Upsert: SQLite und PostgreSQL mit
  `INSERT … ON CONFLICT (keys)`, das einen eindeutigen Index auf den Schlüsseln braucht (sonst Fehler der Datenbank);
  SQL Server kennt das nicht, dort `UPDATE … WITH (UPDLOCK, SERIALIZABLE)` und, wenn keine Zeile betroffen war,
  `INSERT` – `MERGE` ist bei parallelen Läufen fehleranfällig. Ohne `update` werden vorhandene Zeilen nicht geändert.
  Datumswerte gehen als Zeitpunkt, Listen und Objekte als JSON-Text an den Treiber.
- **S59, `db.query`:** Liest die Zeilen einer Abfrage als Output der Action: `rows` (je Zeile ein Objekt), `count`,
  `first` und `value` (erste Spalte der ersten Zeile). Alles liegt im Speicher und im Ergebnis des Laufs, daher
  `maxRows` (Standard 1000); mehr Zeilen sind ein Fehler statt still abgeschnitten. Größere Mengen gehören in eine
  Pipeline mit `db.table-input`.
- **S23a, `db.lookup`:** Eine vorbereitete Abfrage `SELECT … FROM tabelle WHERE spalte = @p …` je Schlüssel, mit
  denselben Regeln für Namen wie S21. Die Ergebnisse (auch „keine Zeile“) hält ein LRU-Cache je Kopie des Transforms
  (`cache`, Standard 1000 Schlüssel, `0` = ohne); Änderungen an der Tabelle während des Laufs sieht der Transform daher
  erst, wenn der Schlüssel aus dem Cache fällt. Ein leerer Schlüssel passt wie in SQL zu keiner Zeile und fragt nicht.
  Bei mehreren Treffern nimmt `multiple: first` die erste Zeile, die die Datenbank liefert (ohne feste Reihenfolge).
  Datenbankfehler halten die Pipeline an; nur „keine Zeile“ und „mehrere Zeilen“ gehen an den Fehler-Link.

## Nachtrag 2026-11-23 (S62a): Mail senden mit `smtp`

- **Teilung:** S62a bringt den Typ `smtp` mit Anmeldung per Passwort oder ohne Anmeldung und die Action `mail.send`;
  S62b ergänzt `auth: oauth2` für Office 365.
- **Keine neue Abhängigkeit:** Statt `wneessen/go-mail` (KONZEPT 4.2) genügt die Go-Standardbibliothek: `net/smtp` für
  den Dialog, `mime`, `mime/multipart` und `mime/quotedprintable` für die Nachricht. Die Anmeldung `LOGIN` (Exchange,
  Office 365 bieten oft kein `PLAIN`) ist in Runnel umgesetzt.
- **Felder der Connection:** `host`, `port` (leer: 587 bei `starttls`, 465 bei `tls`, 25 bei `none`), `tls`
  (`starttls` Standard, `tls` von Anfang an, `none`), `auth` (`password`, `none`; leer: `password`, wenn `user`
  gesetzt ist; seit R5b `basic` statt `password`, Nachtrag), `user`, `password` (Secret), `from` (Absender, wenn die Action keinen nennt), `timeout` (Standard 1m für
  Verbinden und Senden einer Mail).
- **Sicherheit:** Das Zertifikat des Servers wird immer geprüft (Zertifikate des Systems); einen Schalter zum Abschalten
  gibt es nicht. Bietet der Server bei `starttls` kein `STARTTLS`, bricht Runnel ab, statt unverschlüsselt zu senden.
  Ein Passwort geht nie unverschlüsselt über das Netz: `tls: none` mit Anmeldung ist nur zum eigenen Rechner erlaubt.
  `validate` warnt bei `tls: none` zu einem anderen Rechner (Relay im vertrauenswürdigen Netz).
- **Nachricht:** Betreff, Text und HTML in UTF-8; Zeilenumbrüche im Betreff werden zu Leerzeichen, damit ein Ausdruck
  (z. B. eine Fehlermeldung) keine Kopfzeilen einschleusen kann. Adressen werden mit `net/mail` gelesen und
  geschrieben. `Bcc` steht nur im Umschlag, nicht in der Mail. Jede Mail hat `Auto-Submitted: auto-generated`
  (RFC 3834), damit Abwesenheitsnotizen nicht antworten.
- **Grenzen:** Anhänge zusammen höchstens 25 MB (die Nachricht entsteht im Speicher); nennt der Server mit `SIZE` eine
  kleinere Grenze, bricht Runnel vor dem Senden mit einer Meldung ab.
- **Output:** `messageId`, `recipients` (Anzahl) und `size` (Bytes). Das Log nennt nur die Anzahl der Empfänger, die
  Adressen erst auf Stufe Debug.

## Nachtrag 2026-11-23 (S62b): OAuth2 für `smtp`

- **Felder:** `auth: oauth2` mit `user` (das Postfach, das sendet), `tenant` (Microsoft Entra, ID oder Domain),
  `clientId`, `clientSecret` (Secret) und `scope` (Standard `https://outlook.office365.com/.default`). `tokenUrl`
  ersetzt die aus `tenant` gebildete Adresse für andere Anbieter; sie muss `https://` sein (`http://` nur zum eigenen
  Rechner, für Tests). Im Schema gehören die Felder mit `only=auth:oauth2` zu dieser Anmeldung.
- **Ablauf:** Runnel holt das Token mit Client Credentials (RFC 6749, 4.4) und meldet sich mit SASL `XOAUTH2` an. Das
  Token bleibt im Speicher des Prozesses, bis es in weniger als 5 Minuten abläuft, und wird nach einer Ablehnung durch
  den Mail-Server verworfen (z. B. nach Entzug der Berechtigung). Schlüssel des Zwischenspeichers ist ein Hash aus
  Adresse, Client-ID, Secret und Scope; ein geändertes Secret holt also ein neues Token. Tokens stehen nie in Datei, Log
  oder Ergebnis. `timeout` der Connection gilt für Token-Abruf und Versand zusammen.
- **Sicherheit:** Das Token ist ein Zugangsdatum wie ein Passwort: `tls: none` ist mit `oauth2` nur zum eigenen Rechner
  erlaubt. Fehlermeldungen des Token-Servers enthalten Code und erste Zeile der Beschreibung, ohne Trace- und
  Correlation-IDs; das Secret erscheint nie darin.
- **Paket:** Abruf und Zwischenspeicher liegen in `internal/oauth`, damit die spätere `http`-Connection (Abschnitt 7) sie
  wiederverwenden kann. Keine neue Abhängigkeit (`net/http`).

## Nachtrag 2026-11-23 (S63a): Connection `http`

- **Felder:** `baseUrl`, `headers` (für jede Anfrage), `auth` mit `none` (Standard), `bearer` (`token`), `basic`
  (`user`, `password`), `apiKey` (`apiKey`, `apiKeyName` Standard `X-API-Key`, `apiKeyIn` `header` oder `query`) und
  `oauth2` (`tokenUrl`, `clientId`, `clientSecret`, `scope`; Client Credentials über `internal/oauth` wie bei `smtp`).
  Proxy kommt aus der Umgebung (`HTTPS_PROXY`); eine abschaltbare Zertifikatsprüfung folgt erst bei Bedarf.
- **Secrets in Zuordnungen:** `headers` hat das Format `runnel-secret`; ihre Werte dürfen `${secret:…}` enthalten und
  werden einzeln aufgelöst und maskiert. Allgemein gilt jetzt: Ein Secret-Feld einer Connection darf auch eine
  Zuordnung von Texten sein.
- **Adressen:** Mit `connection:` ist `url` in `http.request` relativ zu `baseUrl`, auch mit `/` am Anfang
  (`orders` und `/orders` ergeben bei `https://api.example.com/v1` beide `/v1/orders`); leer ist `baseUrl` selbst.
  Eine absolute Adresse ist nur mit Schema und Host der Connection erlaubt, sonst ein Fehler vor der Anfrage: Die
  Anmeldung geht nie an einen anderen Host.
- **Vorrang:** Header der Connection, dann Header der Action, zuletzt die Anmeldung der Connection.
- **OAuth2:** Antwortet die API mit `401`, verwirft Runnel das Token und sendet die Anfrage einmal mit einem neuen.
- **Sicherheit:** Mit Anmeldung ist `http://` nur zum eigenen Rechner erlaubt; `validate` warnt bei einer `baseUrl`
  mit `http://` zu einem anderen Rechner. Meldungen nennen nur Schema, Host und Pfad, nie die Query (`apiKeyIn:
  query`) oder Header.

## Nachtrag 2026-11-23 (S63b, S63c): `Retry-After` und Paginierung

- **Folgeseiten auf demselben Host:** Eine Adresse für die nächste Seite aus der Antwort (`Link`-Header oder Body) wird
  nur angefragt, wenn Schema und Host der ersten Anfrage gleich sind; sonst bricht die Action ab. Das gilt auch ohne
  Connection und verhindert, dass eine manipulierte Antwort die Anmeldung an einen fremden Host lenkt. Eine Adresse oder
  ein Cursor, der schon einmal vorkam, ist ein Fehler statt einer Endlosschleife.
- **Grenzen:** `maxPages` (100) und `maxItems` (10000); mehr ist ein Fehler, denn alle Einträge liegen im Speicher und
  im Ergebnis des Laufs. `maxSize` und `timeout` gelten je Seite. Große Mengen gehören in den späteren Transform
  `http.input`, der dasselbe Paket `internal/pagination` nutzt.
- **`Retry-After`:** bei `429` und `503` mit dem Header; höchstens `retryAfter.maxRetries` Wiederholungen (3) und je
  höchstens `retryAfter.maxWait` (1 Minute). Ohne Header wird nicht wiederholt; dafür bleibt `retry:` der Action. Die
  Wiederholung gilt je Anfrage, bei Paginierung also je Seite.

## Nachtrag 2026-11-23 (S39c1): Test und Stand der Secrets

- **Test einer Connection** (Abschnitt 8): `POST /api/v1/connections/{name}/test` mit `{"environment": "…"}` (leer:
  Standard-Environment). Getestet wird nur die gespeicherte Datei, aufgelöst wie für einen Lauf. Höchstens 15 s und ein
  Test je Connection gleichzeitig (sonst `409`). Ein fehlgeschlagener Test ist eine Antwort (`ok: false`) mit Meldung,
  maskiert wie das Log eines Laufs.
- **Was getestet wird:** Datenbanken Ping und Version des Servers; SQLite legt dabei keine Datei an (eine fehlende Datei
  ist „wird beim ersten Lauf angelegt“). `http` sendet `GET` an `baseUrl` mit Headern und Anmeldung; `401`/`403` sind ein
  Fehlschlag, jede andere Antwort zeigt, dass die API erreichbar ist. `smtp` meldet sich an und beendet den Dialog ohne
  Mail. Geschrieben oder gesendet wird nichts.
- **Stand der Secrets:** `GET /api/v1/secrets` nennt jedes `${secret:…}` des Projekts mit Fundstellen und je Environment
  die Quelle und den Stand (`set`, `missing`, `unavailable` für Quellen, die es noch nicht gibt). Werte verlassen den
  Server nie; `env` meldet nur, ob die Variable gesetzt ist.

## Nachtrag 2026-11-24 (K1): Standardwerte für Variablen

- `${NAME:-text}` und `${env:NAME:-text}` setzen `text` ein, wenn die Variable nicht gesetzt oder leer ist (wie `:-` in
  der Shell). Der Standardwert ist wörtlicher Text ohne `}` und ohne weitere Verweise; die Prüfung meldet einen Verweis
  mit Standardwert nicht als fehlende Variable.
- `${secret:NAME:-text}` ist ein Fehler: Ein Standardwert für ein Secret stünde im Klartext in einer Datei des Projekts,
  was diese ADR gerade vermeidet. Ein fehlendes Secret bleibt ein Fehler beim Start des Laufs.

## Nachtrag 2026-11-26 (S57a): Dateitransfer mit `sftp`

- **Teilung:** S57a bringt den Typ `sftp` und `transfer.upload`, `transfer.download`, `transfer.list`; S57b die übrigen
  Actions (`delete`, `move`, `mkdir`, `exists`, `wait`), S57c die Typen `ftps` und `ftp` mit der Auswahl der
  FTP-Bibliothek.
- **Felder der Connection:** `host`, `port` (leer: 22), `hostKey`, `user`, `password` (Secret), `privateKey` (Secret,
  PEM-Text im Format OpenSSH, PKCS#1 oder PKCS#8), `passphrase` (Secret) und `timeout` (Standard 15 s für Verbinden und
  Anmelden). Mit Schlüssel und Passwort versucht Runnel zuerst den Schlüssel; das Passwort geht auch als
  `keyboard-interactive` (eine verdeckte Frage), weil manche Server es nur so annehmen.
- **`hostKey`:** ein oder mehrere SHA256-Fingerprints (durch Leerzeichen oder Kommas getrennt, mit oder ohne
  `SHA256:`), so wie `ssh-keygen -l` sie zeigt; MD5-Fingerprints sind ein Fehler. Das Feld ist im Schema nicht Pflicht,
  damit „Test connection“ mit einer neuen Connection den Fingerprint des Servers nennen kann; ohne `hostKey` verbindet
  sich aber kein Lauf, und `validate` warnt. Die Meldung nennt Fingerprint und Schlüsseltyp des Servers mit dem Hinweis,
  ihn mit dem Administrator des Servers zu prüfen; bei Abweichung zusätzlich, dass der Server ersetzt worden sein oder
  jemand dazwischen sitzen kann.
- **Eine Verbindung je Ausführung:** Jede Ausführung einer Action öffnet eine SSH-Verbindung und schließt sie am Ende.
  Einen Pool über Actions hinweg gibt es vorerst nicht; er lohnt erst bei vielen kleinen Actions hintereinander
  (S57b, `transfer.wait`).
- **Optionen wie `file.*` (ADR 0025):** `transfer.upload` und `transfer.download` haben `source`, `target` und
  `ifExists` wie `file.copy` (Standard `fail`, geprüft vor dem ersten Schreiben; Ordner rekursiv; mehrere Quellen oder
  `/` am Ende des Ziels gehen in den Zielordner), `transfer.list` hat `folder`, `pattern`, `recursive` und `include` wie
  `file.list`. Output wie dort: die Pfade der geschriebenen Dateien bzw. Einträge mit `path`, `name`, `size`,
  `modified`, `folder`.
- **Pfade auf dem Server** sind POSIX-Pfade mit `/`; relative beziehen sich auf den Ordner nach der Anmeldung.
  Platzhalter unterscheiden dort Groß- und Kleinschreibung (wie auf den meisten Servern; lokal unter Windows nicht).
  Lokale Pfade gelten relativ zum Projektordner (ADR 0020).
- **Temporäre Dateien:** Hochladen schreibt `.<name>.<zufall>.tmp` im Zielordner und benennt die Datei erst vollständig
  um, mit `posix-rename@openssh.com`, wo der Server es kann (ersetzt in einem Schritt), sonst durch Löschen der alten
  Datei und `rename`. Herunterladen schreibt lokal ebenso über eine temporäre Datei. Schlägt das Hochladen fehl, löscht Runnel
  die temporäre Datei; ist die Verbindung abgebrochen oder wegen `timeout` bzw. eines abgebrochenen Laufs geschlossen,
  über eine neue Anmeldung mit derselben Connection – einmal, höchstens 15 s, unabhängig vom Kontext des Laufs, und nur
  genau diese Datei. Gelingt das nicht, nennt die Fehlermeldung die Datei (TESTPLAN K15, behoben 2026-11-29); die
  Zieldatei ist nie halb geschrieben. Die Änderungszeit
  bleibt in beide Richtungen erhalten.
- **Grenzen:** `timeout` je Datei (bzw. für die ganze Liste und für das Prüfen der Ziele), Standard 10 Minuten; danach
  schließt Runnel die Verbindung, die Action schlägt fehl. Das `timeout` der Action begrenzt alles zusammen. `maxSize`
  beim Download ist optional (leer: ohne Grenze; seit R5b Standard 1 GB, Nachtrag) und wird vor und während der Übertragung geprüft. `transfer.list`
  liefert höchstens 10000 Einträge, mehr ist ein Fehler (die Liste liegt im Ergebnis des Laufs).
- **Sicherheit:** Namen vom Server, die lokal kein einfacher Dateiname sind (`..`, `/`, `\`, unter Windows Laufwerke
  und reservierte Namen wie `NUL`), sind beim Herunterladen ein Fehler; so kann ein Server nichts außerhalb des
  Zielordners schreiben. Verknüpfungen auf dem Server werden nicht verfolgt. Passwort, Schlüssel und Passphrase stehen
  in keiner Meldung.
- **Verbindung testen:** meldet sich an und liest den Ordner nach der Anmeldung („signed in to … as …; folder … has
  … entries“); geschrieben wird nichts.
- **Abhängigkeiten:** `github.com/pkg/sftp` v1.13.12 (BSD-2-Clause) mit `github.com/kr/fs` v0.1.0 (BSD-3-Clause) und
  `golang.org/x/crypto/ssh` (BSD-3-Clause, `x/crypto` war schon indirekt im Modul).

## Nachtrag 2026-11-26 (S57b): weitere Actions für `sftp`

- **Optionen wie `file.*` (ADR 0025):** `transfer.delete` (`path`, `recursive`, `ifMissing` mit Standard `skip`),
  `transfer.move` (`source`, `target`, `ifExists` mit Standard `fail`), `transfer.mkdir` (`path`), `transfer.exists`
  (`path`, `kind`; seit R5b `include`, Nachtrag) und `transfer.wait` (`path`, `interval`, `maxWait`, `stableFor`) haben Namen, Standardwerte, Output
  und Meldungen der gleichnamigen `file.*`-Actions; dazu `timeout`. Pfade auf dem Server wie in S57a.
- **`transfer.move` nur auf dem Server:** Quelle und Ziel liegen auf demselben Server; Runnel lässt den Server
  umbenennen (`posix-rename@openssh.com`, wo vorhanden, sonst bei `ifExists: replace` Löschen und `rename` wie in S57a)
  und kopiert nichts. Liegt das Ziel auf einem anderen Dateisystem des Servers, meldet der Server einen Fehler. Lokal ↔
  Server bleibt bei `transfer.upload` und `transfer.download`.
- **Verknüpfungen:** `transfer.delete` und `transfer.move` behandeln Verknüpfungen als Einträge für sich: gelöscht bzw.
  verschoben wird die Verknüpfung, nie ihr Ziel, auch nicht beim rekursiven Löschen. `transfer.exists` und
  `transfer.wait` zählen eine Verknüpfung als das, worauf sie zeigt (wie `file.exists`), eine kaputte als fehlend.
- **`transfer.wait` mit einer Verbindung:** Das Warten nutzt eine SSH-Verbindung für alle Blicke auf den Server (keine
  Anmeldung je `interval`). Bricht sie ab oder dauert ein Blick länger als `timeout` (Standard 1 Minute), schließt
  Runnel sie, meldet eine Warnung und verbindet sich beim nächsten Blick neu; ein Fehler beim Neuverbinden wird beim
  übernächsten Blick wiederholt, bis `maxWait`, das `timeout` der Action oder das Ende des Laufs erreicht ist. Ein
  abgelehnter Hostschlüssel oder eine abgelehnte Anmeldung beenden das Warten sofort, damit kein Konto durch
  Wiederholen gesperrt wird. Einen Pool über Actions hinweg gibt es weiterhin nicht.
- **Grenzen:** `timeout` gilt je Treffer (beim Löschen mit dem Inhalt des Ordners, beim Verschieben je Eintrag) bzw.
  für das Suchen der Treffer, Standard 10 Minuten. Mehr als 10000 Treffer eines Platzhalters sind bei `delete`,
  `move`, `exists` und `wait` ein Fehler (wie die Grenze von `transfer.list`).
- **Sicherheit:** Namen aus einer Ordnerliste des Servers, die `""`, `.`, `..` sind oder `/` enthalten, sind für alle
  `transfer.*`-Actions ein Fehler (sonst könnte etwa ein rekursives Löschen den übergeordneten Ordner treffen); beim
  Löschen und Verschieben zusätzlich Namen mit `\`, weil Windows-Server ihn als Trennzeichen lesen.

## Nachtrag 2026-11-26 (S57c): `ftps` und `ftp`

- **Bibliothek:** `github.com/jlaffaye/ftp` v0.2.4 (ISC, veröffentlicht am 22.08.2026; Releases 2022 und 2023,
  seit Juni 2026 wieder gepflegt mit v0.2.1 bis v0.2.4). Sie kann explizites (`AUTH TLS`) und implizites TLS, `EPSV` mit Rückfall auf `PASV` (die Adresse
  aus der Antwort auf `PASV` wird nicht verwendet, sondern die des Servers – Schutz vor Umleitung), `MLST`/`MLSD` mit
  Rückfall auf `LIST` (Formate von Unix- und Windows-Servern), `MFMT`, `PBSZ`/`PROT P` und lehnt Befehle mit
  Zeilenumbruch ab. Keine weiteren Abhängigkeiten. Für die Tests ein FTP-Server im Testprozess:
  `github.com/fclairamb/ftpserverlib` v0.32.7 (MIT, 01.11.2026; v0.33.x war jünger als zwei Wochen) mit
  `github.com/spf13/afero` v1.15.0 (Apache-2.0); beide nur in Tests, nicht in der exe und nicht in den
  Third-Party-Hinweisen.
- **Felder `ftps`:** `host`, `port` (leer: 21 bei `tls: explicit`, 990 bei `tls: implicit`), `tls` (Standard
  `explicit`), `serverName` (Name im Zertifikat, wenn `host` eine Adresse ist), `fingerprint`, `user`, `password`
  (Secret), `timeout` (Standard 15 s für Verbinden und Anmelden).
- **Zertifikat:** TLS ab 1.2. Ohne `fingerprint` muss das Zertifikat für `serverName` bzw. `host` gültig und vom
  System vertraut sein (unter Windows der Zertifikatsspeicher). Mit `fingerprint` – ein oder mehrere
  SHA256-Fingerprints des Zertifikats als 64 Hex-Ziffern, mit oder ohne Doppelpunkte, wie FileZilla Server oder
  `openssl x509 -fingerprint -sha256` sie zeigen – gilt nur ein Zertifikat mit diesem Fingerprint, auch ein
  selbst signiertes; Name und Ablauf werden dann nicht geprüft. Die Meldung nennt den Fingerprint des Servers zum
  Prüfen, wie bei `hostKey`. Übersprungen wird die Prüfung nie. Technisch prüft Runnel selbst in
  `VerifyConnection` (deshalb `InsecureSkipVerify` in der TLS-Konfiguration), damit die Meldung den Fingerprint
  nennen kann; Datenverbindungen werden genauso geprüft und nehmen die TLS-Sitzung der Steuerverbindung wieder auf.
  Server, die das Wiederaufnehmen mit Session-ID ohne Tickets verlangen, kann Go nicht bedienen (Testplan W69);
  vsftpd mit `require_ssl_reuse=YES` nimmt Tickets an und läuft auch mit TLS 1.2 (`TestRealFTPS` in der CI).
- **`ftp`:** dieselben Felder ohne TLS und mit `insecure`. Ohne `insecure: true` baut Runnel keine Verbindung auf
  („ftp sends the password and all data unencrypted …“); `validate` warnt in beiden Fällen (ohne `insecure`, dass
  kein Lauf sich verbindet; mit, dass Passwort und Daten unverschlüsselt sind).
- **Gleiche Bedeutung wie `sftp`:** Die Actions sprechen über eine kleine Schnittstelle (`remoteFS`) mit dem Server;
  SFTP und FTP sind je eine Datei. Temporäre Datei und Umbenennen mit `RNFR`/`RNTO`; weil Server sich beim
  vorhandenen Ziel unterschiedlich verhalten, löscht Runnel es vorher (wie der Rückfall in S57a). Grenzen,
  `timeout`, `maxSize`, `ifExists`, unsichere Namen und `transfer.wait` wie bei `sftp`: Ein Fehler beim Anmelden
  (Antwort 530/430) oder ein abgelehntes Zertifikat beendet das Warten sofort; eine abgebrochene Verbindung (auch
  Antwort 421) wird beim nächsten Blick neu aufgebaut. Ein `timeout` schließt die Steuerverbindung und alle
  Datenverbindungen.
- **Abweichungen durch FTP:** Nur passiver Modus. `MLST` für einzelne Einträge, wo vorhanden, sonst die Liste des
  übergeordneten Ordners. Die Einträge `.` und `..` einer Liste sind bei FTP üblich und werden übersprungen statt
  abgelehnt; andere unsichere Namen bleiben ein Fehler. Die Änderungszeit bleibt beim Hochladen nur mit `MFMT`
  erhalten, sonst wird sie still nicht gesetzt; mit `LIST` sind Zeiten oft nur auf die Minute oder den Tag genau.
  Verknüpfungen zeigt FTP meist nicht (der Server löst sie auf); wo `LIST` sie zeigt, ist ihr Ziel unbekannt –
  `transfer.download` lehnt sie ab, `delete` und `move` behandeln sie als Eintrag für sich (TESTPLAN K16).
- **Verbindung testen:** wie bei `sftp`, „signed in to … as …; folder … has … entries“; geschrieben wird nichts.
- **Größe:** S57c blieb nach Absprache mit dem Maintainer ein Schritt (Schnittstelle, beide Typen, Editor).

## Nachtrag 2026-11-26 (R5a): Nur Quellen, die es gibt

`secretStore` in `project.yaml` und Environments nimmt nur Quellen an, die heute funktionieren: `env` und `inline`.
`shared` (S39e, nicht für 1.0) ist kein Wert mehr; `${secret:shared/NAME}` meldet eine unbekannte Quelle. `local` bleibt
die Standardquelle ohne `secretStore:` (Nachtrag S39a), lässt sich aber erst mit S39d setzen: `secretStore: local`
meldet bis dahin „the local secret store is not available yet“. Das Schema nennt nur `env` und `inline` und keinen
Standardwert; S39d fügt `local` wieder hinzu (additiv). So sagt 1.0 keine Bedeutung eines nie gebauten Werts zu.

## Nachtrag 2026-11-26 (R5b): einheitliche Namen und Standards

- **`timeout` in `postgres` und `sqlserver`:** Die Zeit für den Verbindungsaufbau heißt `timeout` wie bei `sftp`,
  `ftps`, `ftp` und `smtp` (Standard bleibt 30 s); die Beschreibung sagt, dass er nur den Aufbau begrenzt (Abfragen haben
  ihr eigenes `timeout` in Action bzw. Transform). Der alte Name `connectTimeout` ist ein unbekanntes
  Feld.
- **`auth: basic` bei `smtp`:** Anmeldung mit `user` und `password` heißt wie bei der Connection `http` `basic`;
  `oauth2` und `none` stimmen schon überein. Leer bleibt `basic`, wenn `user` gesetzt ist. `auth: password` ist wie
  jeder andere unbekannte Wert ein ungültiger Wert (vorher als Passwort-Anmeldung behandelt).
- **`transfer.exists`:** `include: all|files|folders` (Standard `all`) wie `transfer.list` statt `kind: any|file|folder`.
- **`transfer.wait`:** `maxWait` hat den Standard 1 h (wie `file.wait`); `0` wartet bis zum `timeout` der Action oder
  zum Ende des Laufs.
- **`transfer.download`:** `maxSize` hat den Standard 1 GB wie `http.request` mit `saveTo`; eine Datei ohne Grenze gibt
  es nicht mehr, größere Werte (z. B. `20GB`) sind möglich.
- Alte Namen sind unbekannte Felder, alte Werte ungültige Werte, ohne Übergangszeit (bewusster Bruch vor 1.0, ADR 0029).

## Nachtrag 2026-11-27 (S39d): lokaler Store

S39d ist geteilt (Store und CLI vor DPAPI und Dienst): S39d1 setzt den Store mit `RUNNEL_MASTER_KEY` und
`runnel secret set/list/delete` um, S39d2 den Schlüssel per DPAPI, den Store des Windows-Dienstes (`--service`) und
`runnel secret missing`.

**Entscheidungen des Maintainers (2026-11-27):**

- Für 1.0 gibt es nur `runnel secret set`, `list`, `delete` und `missing`. Ablaufdatum (`--expires`),
  `export`/`import`, ein Master-Passwort beim Start und das Setzen von Secrets im Editor (vorher Mockup) stehen im
  Backlog („S39d (Teil)“).
- Der Store des Windows-Dienstes (S39d2) schützt seinen Schlüssel mit DPAPI **für den Rechner**
  (`CRYPTPROTECT_LOCAL_MACHINE`), nicht für ein Benutzerkonto: ihn schreiben Administratoren, lesen das Konto des
  Dienstes. Den Zugriff begrenzen die Rechte des Ordners (Administratoren und SYSTEM, Lesen für das Konto des Dienstes).
- Werte sind an den Projektordner gebunden: Wird das Projekt verschoben, müssen die Secrets neu gesetzt werden.
- `RUNNEL_MASTER_KEY` ist Base64 von genau 32 Byte; eine Passphrase gibt es nicht.

**Umsetzung in S39d1:**

- **Ablage:** eine JSON-Datei je Projekt im Ordner des Benutzers, nie im Projekt: `%LOCALAPPDATA%\runnel\secrets\`
  (nicht `%AppData%`, damit nichts mit dem Profil wandert; sonst `<Konfigurationsordner>/runnel/secrets/`, also
  `$XDG_CONFIG_HOME` bzw. `~/.config`). Der Dateiname ist der Name des Projektordners mit 16 Hex-Ziffern eines SHA-256
  über den absoluten Pfad (unter Windows klein geschrieben), wie bei der Run-Historie (ADR 0026); die Datei nennt den
  Pfad selbst, eine Datei unter fremdem Namen ist ein Fehler. Statt `secrets.db` (SQLite) genügt JSON: wenige
  Einträge, keine Abfragen.
- **Format (Version 1):** `version`, `project`, `keyId` und je Secret `nonce`, `value` (AES-256-GCM, Base64) und
  `updated`. Jeder Wert ist einzeln mit eigener Zufalls-Nonce verschlüsselt; die zusätzlichen Daten von GCM
  (`runnel secret v1`, Projekt, Name) binden ihn an Projekt und Namen, vertauschte oder kopierte Werte lassen sich
  nicht entschlüsseln. Namen und Zeiten stehen im Klartext: `list`, `delete` und der Zustand im Editor brauchen
  keinen Schlüssel. Wer die Datei schreiben darf, kann Einträge löschen oder einen alten Stand zurückspielen, aber
  keinen Wert lesen oder unterschieben. Geschrieben wird über eine temporäre Datei mit Umbenennen (Rechte `0600`,
  Ordner `0700`; unter Windows schützt das Benutzerprofil). Seit K18 unter einer Sperre (unten, „Gleichzeitige
  Änderungen“). Ein Wert hat höchstens 1 MB, eine Datei
  wird bis 32 MB gelesen; der Leser der Datei hat ein Fuzz-Ziel (`FuzzDecodeFile`).
- **Schlüssel:** `RUNNEL_MASTER_KEY` ist der Schlüssel, auf jedem System: genau 32 Byte in Base64 (Standard- oder
  URL-Alphabet, mit oder ohne `=`), etwa aus `openssl rand -base64 32`. Andere Längen, ungültiges Base64 und ein
  Schlüssel aus einem einzigen wiederholten Byte sind Fehler; die Meldung nennt den Wert nie. Ein Passwort mit
  Ableitung (scrypt) gibt es nicht: ein zu schwaches Passwort ließe sich nicht erkennen, ein Zufallsschlüssel schon.
  Ohne die Variable meldet jedes Lesen oder Setzen eines Werts „set RUNNEL_MASTER_KEY to 32 random bytes in base64 …“;
  unter Windows tritt seit S39d2 ein mit DPAPI geschützter Zufallsschlüssel an diese Stelle (unten), die Variable hat
  dann Vorrang (z. B. im Container oder für den portablen Betrieb). Aus dem Schlüssel werden mit HMAC-SHA256 der Schlüssel
  für AES und die `keyId` abgeleitet; mit einem anderen Schlüssel meldet Runnel „stored with another key“ statt eines
  Fehlers je Wert, und `set` mischt keine Schlüssel in einer Datei.
- **Bedienung:** `runnel secret set NAME [projektordner]` liest den Wert verdeckt von der Konsole (Windows; sonst ein
  Hinweis auf stdin oder `--from-file`), von stdin (ein Zeilenumbruch am Ende entfällt) oder mit `--from-file` (Inhalt
  unverändert, muss UTF-8 sein), nie als Argument; `--base64` speichert Binärdateien wie PFX als Base64. `list` zeigt
  Namen und Änderungszeit, `delete` meldet ein nicht gesetztes Secret als Fehler. `--json` gibt es vorerst nicht (wie
  `triggers` und `plugins`). `runnel serve`, `run` und `validate` lesen den Store des Benutzers.
- **Prüfung:** `validate` meldet für `local` wie für `env` keine fehlenden Werte (es ruft keine Werte ab). Ein Lauf,
  dem ein Secret fehlt, startet nicht: „secret "X" is not set in the local secret store of this project (set it with:
  runnel secret set X)“. `GET /api/v1/secrets` meldet für `local` jetzt `set` oder `missing`; `unavailable` bleibt für
  unbekannte oder nicht lesbare Quellen. `secretStore: local` ist in Schema und Editor wieder ein Wert (additiv zu R5a).
- **Keine neue Abhängigkeit:** `crypto/aes`, `crypto/cipher`, `crypto/hmac` der Standardbibliothek. Paket
  `internal/secretstore`.

**Umsetzung in S39d2:**

- **Schlüssel per DPAPI:** Ohne `RUNNEL_MASTER_KEY` erzeugt Runnel unter Windows beim ersten `set` einen
  Zufallsschlüssel (32 Byte) und speichert ihn mit **DPAPI** geschützt als `key.dpapi` im Ordner des Stores, neben den
  Dateien der Projekte. DPAPI bekommt eine eigene Entropie (`runnel secret store v1`), damit andere Programme desselben
  Kontos den Schlüssel nicht einfach mit der Datei entschlüsseln; Rückfragen von DPAPI sind abgeschaltet
  (`CRYPTPROTECT_UI_FORBIDDEN`). Angelegt wird die Datei unter der Sperre `key.dpapi.lock` (seit K18; vorher über eine
  harte Verknüpfung): Wer die Sperre bekommt und keine Datei vorfindet, schreibt sie über eine temporäre Datei mit
  Umbenennen; wer gewartet hat, findet sie und nimmt den Schlüssel des anderen Prozesses. Zwei Prozesse ersetzen sich
  den Schlüssel also nie gegenseitig, und es braucht kein Dateisystem mit harten Verknüpfungen. Lesen (`Get`) legt keinen Schlüssel an. Ein Schlüssel, den DPAPI
  nicht entschlüsseln kann (anderes Konto, anderer Rechner, beschädigte Datei), wird mit „cannot decrypt the key of the
  local secret store … (DPAPI; was it made by another account or on another computer?)“ gemeldet. Für den Store des
  Benutzers gilt DPAPI des **Benutzers** (an Konto und Anmeldung gebunden). Ist `RUNNEL_MASTER_KEY` gesetzt, hat er
  auch unter Windows Vorrang; die Meldung „set RUNNEL_MASTER_KEY …“ gibt es nur noch auf Systemen ohne DPAPI.
- **`RUNNEL_MASTER_KEY` unter Windows:** Ist die Variable gesetzt, gilt sie für den Store des Benutzers **und** den des
  Dienstes; DPAPI und `key.dpapi` werden dann nicht benutzt (Test `TestMasterKeyBeforeDPAPI`). Sinnvoll für Umzug auf
  einen anderen Rechner oder ein anderes Konto (ein DPAPI-Schlüssel lässt sich dort nicht entschlüsseln), portablen
  Betrieb und CI. Zu beachten:
  - **Kein Mischen:** Ein Store, den DPAPI schützt, lässt sich mit `RUNNEL_MASTER_KEY` nicht lesen und umgekehrt
    („stored with another key“); beim Wechsel setzt man die Secrets mit `runnel secret set` neu.
  - **Schwächerer Schutz:** Der Schlüssel liegt dann ungeschützt dort, wo die Variable gesetzt ist (Umgebung des
    Benutzers, Skript, Registry des Dienstes); wer ihn und die Datei des Stores hat, kann alle Werte entschlüsseln. Im
    normalen Betrieb unter Windows ist DPAPI die Empfehlung.
  - **Dienst:** Die Variable muss in der Umgebung des Dienstes gesetzt sein **und** beim Setzen mit
    `runnel secret set --service` in der Konsole, mit demselben Wert; sonst schreibt die Konsole mit DPAPI und der Dienst
    liest mit dem Master-Key oder umgekehrt.
- **Store des Dienstes (`--service`):** `runnel secret set/list/delete/missing --service` arbeiten auf
  `%ProgramData%\runnel\secrets\`. Der Schalter heißt wie bei `runnel plugins` `--service` (nicht `--service-name`
  wie bei `runnel health`, das einen Dienst über seinen Namen findet; hier geht es um den Store der Dienste). DPAPI
  schützt den Schlüssel dort **für den Rechner** (`CRYPTPROTECT_LOCAL_MACHINE`, Entscheidung oben); den Zugriff
  begrenzen die Rechte des Ordners: `secret set --service` legt ihn bei Bedarf nur für Administratoren und SYSTEM an
  (geerbte Rechte, etwa Lesen für alle Benutzer von `%ProgramData%`, entfallen), `runnel service install` gibt dem
  Konto des Dienstes (LocalService, NetworkService oder ein eigenes) Lesen dazu und nennt den Ordner in seiner
  Ausgabe. Ein vorhandener Ordner behält seine Rechte, damit dieses Lesen bleibt. Ohne Administratorrechte endet
  `set`/`delete --service` mit „… (run the console as administrator)“. Andere Systeme melden „exists only on Windows“.
  `runnel service run` gibt diesen Store dem Server mit (`server.Options.Secrets`, ohne globalen Zustand): Läufe,
  Trigger und `GET /api/v1/secrets` des Dienstes lesen daraus; `runnel serve`, `run` und `validate` weiter aus dem des Benutzers.
  Administratoren des Rechners können die Werte lesen; das ist bei Diensten ohnehin so (sie könnten das Konto des
  Dienstes nutzen).
- **`runnel secret missing [projektordner]`:** nennt je Environment jedes `${secret:…}` des Projekts, das in seiner
  Quelle fehlt (`local` im Store des Benutzers bzw. mit `--service` in dem des Dienstes, `env` in der Umgebung der
  Konsole, `inline` in den Dateien), mit Quelle, Zustand und erster Fundstelle (weitere als „(+n)“). Gelesen werden die
  YAML-Dateien des Projekts innerhalb von `os.Root` (ohne versteckte Ordner und Verknüpfungen, höchstens 10 000
  Dateien, Dateien über 4 MB gelten als Daten); kaputte Dateien meldet `validate`. Exit-Code 0, wenn nichts fehlt, 1,
  wenn eines fehlt, 2, wenn das Projekt nicht gelesen werden kann (wie `validate`, R5a). `missing` braucht keinen
  Schlüssel (Namen stehen im Klartext). `env` prüft die Umgebung der Konsole, nicht die des Dienstes.
- **`runnel secret copy --to-service [NAME…] [projektordner]` (Nachtrag S122):** übernimmt Secrets eines Projekts
  vom Store des Benutzers in den des Dienstes auf demselben Rechner, ohne sie neu einzugeben (entwickelt unter dem
  eigenen Konto, betrieben als Dienst). Ohne Namen alle, die der Benutzer gesetzt hat; das letzte Argument ist der
  Projektordner, wenn es ein Ordner ist. Jeder Wert wird mit dem Schlüssel des Benutzers entschlüsselt und mit dem des
  Dienstes neu verschlüsselt (an Projekt und Namen gebunden), nie angezeigt. Vorhandene Secrets des Dienstes bleiben
  (`skipped`), `--overwrite` ersetzt sie; Prüfen und Schreiben geschehen in einem Schritt unter der Sperre des Stores
  (`Store.SetNew`). Ausgabe je Name `copied`, `skipped`, `missing` (Tabelle oder `--json` mit `{"secrets": [{"name",
  "state"}]}`); Exit-Code 1, wenn ein genanntes Secret beim Benutzer fehlt, 2, wenn nichts kopiert werden kann
  (Aufruf, Rechte, Projekt). Ist `RUNNEL_MASTER_KEY` gesetzt, ist er der Schlüssel beider Stores (wie bei `secret set
  --service`, s. o.). Bewusst nur in diese Richtung: Werte des Dienstes wandern nicht in Stores von Benutzern; ein
  Export in eine Datei entfällt (eine Datei mit allen Secrets wäre eine neue Angriffsfläche). `--to-service` ist
  Pflicht, damit die Richtung im Aufruf steht.
- **Keine neue Abhängigkeit:** DPAPI über `golang.org/x/sys/windows` (schon im Modul); Rechte des Ordners wie bei
  Log, Zertifikaten und Run-Historie des Dienstes (`internal/winsvc`).

**Gleichzeitige Änderungen (K18, 2026-11-29):**

- `set` und `delete` lesen, ändern und schreiben die Datei eines Projekts unter einer exklusiven Sperre der Datei
  `<datei>.lock` daneben: unter Windows `LockFileEx`, sonst `flock`. Die Sperre gehört zur offenen Datei; sie endet
  auch, wenn der Prozess abstürzt, und gilt zwischen Prozessen (Konsole, Editor, Dienst) wie zwischen Goroutinen.
  Die Sperrdatei bleibt liegen (Löschen wäre selbst ein Wettlauf). Ein `delete` eines nicht gesetzten Secrets
  sperrt nicht und legt weder Sperrdatei noch Ordner an.
- Gewartet wird höchstens 10 s, dann „the local secret store is in use by another process; try again“
  (`ErrBusy`). Änderungen dauern Millisekunden; der Wert verhindert nur ein Hängen ohne Ende.
- Leser (`Get`, `List`, `Has`: Läufe, `list`, `missing`, Editor) sperren nicht: Die Datei wird nur als Ganzes durch
  Umbenennen ersetzt. Unter Windows scheitert das Ersetzen, solange ein Leser die Datei offen hat (Go öffnet ohne
  `FILE_SHARE_DELETE`), und das Öffnen kann im Moment des Ersetzens kurz scheitern; beides wird bis zu 1 s
  wiederholt (Verletzung der Freigabe, Zugriff verweigert).
- Den Schlüssel bestimmt `set` vor der Sperre; geprüft, ob die Datei schon einen anderen hat (`ErrOtherKey`),
  wird unter der Sperre.

## Nachtrag 2026-11-27 (S39g1): Secrets aus dem Editor setzen

S39g ist geteilt (Server vor Editor): S39g1 bringt die API, S39g2 die Oberfläche nach Mockup S39f.

- **Nur `local`:** `PUT /api/v1/secrets/{name}` setzt oder ersetzt einen Wert im lokalen Store des Projekts,
  `DELETE /api/v1/secrets/{name}` löscht ihn. Der Body nennt das Environment (dessen Standardquelle gilt) oder die
  Quelle aus der Referenz (`${secret:local/NAME}`, hat Vorrang); ist das nicht `local`, antwortet der Server `409`
  (`not_local`) mit einem Hinweis für `env` (Umgebungsvariable des Kontos, danach Neustart) und `inline` (Klartext in der
  Datei). Runnel schreibt nur in `local` (Abschnitt 4); `DELETE` braucht kein Environment, der Store gehört zum Projekt.
- **Werte:** höchstens 1 MB wie im Store (`413`; der Body darf 2 MiB haben, damit maskierte Zeilenumbrüche passen),
  leere Werte sind ein Fehler (`400`), Zeilenumbrüche bleiben. Der Wert steht nie in einer Antwort oder im Log; das
  Server-Log nennt Namen und Vorgang („secret X set in the local secret store (editor)“).
- **Schlüssel:** Ohne `RUNNEL_MASTER_KEY` (Systeme ohne DPAPI) oder mit ungültigem antwortet der Server `503`
  (`secret_key`) mit der Meldung des Stores und „then restart runnel serve“ – der Server liest die Variable beim
  Start; Werte mit einem anderen Schlüssel ergeben `409` (`other_key`). Andere Fehler des Stores stehen nur im
  Server-Log, die Antwort nennt keine Pfade. Dafür hat `secretstore` die Fehler `ErrInvalidKey` und `ErrOtherKey`.
- **Store des Windows-Dienstes:** Läuft der Server als Dienst (`runnel service run`, Store des Rechners), sind Setzen und
  Löschen aus (`403`, `secrets_read_only`): Den Store schreiben Administratoren in einer Konsole mit
  `runnel secret set NAME --service` (Nachtrag S39d), nicht das Konto des Dienstes. `GET /secrets` meldet das in
  `local.readOnly`.
- **Netzbetrieb:** Heute ist der Editor nur über `127.0.0.1` erreichbar (Host- und Origin-Prüfung gelten auch für die
  neuen Endpunkte). Mit S40b kommt `local.readOnly: network`: Setzen und Löschen sind dann aus, außer mit
  `--allow-secret-changes` beim Start (Entscheidung des Maintainers zu Mockup S39f).
- **Übersicht:** `GET /secrets` liefert zusätzlich je Environment die Änderungszeit gesetzter Werte aus `local`, unter
  `local` den Store (`user`, `service`), `readOnly`, eine Meldung, wenn der Store nicht lesbar ist (ohne Pfade;
  Einzelheiten einmal je Fehler im Server-Log), und `unused`: Werte im Store, die keine Datei des Projekts aus `local`
  liest (z. B. nach dem Umbenennen eines Secrets; leer, wenn die Suche in den Dateien abgeschnitten wurde, damit
  nichts Benutztes als „not used“ erscheint). Ob ein Wert mehrzeilig ist („multi-line“ im Mockup), liefert der Server
  nicht: dafür müsste er Werte entschlüsseln.

## Nachtrag 2026-11-27 (S39g2): Secrets im Editor

- **Ein Wert für alle Environments mit `local`:** Der lokale Store gehört zum Projekt, nicht zum Environment. Lesen
  mehrere Environments aus `local`, nennen Dialog und Rückfrage beim Löschen alle; der Editor setzt über `environment`
  (bzw. die Quelle aus der Referenz) und löscht ohne Environment.
- **Kein Anzeigen:** Der Editor kennt einen Wert nur zwischen Tippen bzw. Einfügen und dem `PUT`; das Wertfeld zeigt
  nur Punkte und die Zahl der Zeichen, auch kein Kopieren. Zeilenumbrüche bleiben (eigenes Feld statt
  `<input type="password">`).
- **Ordner des Stores:** Kann der Store nicht gelesen werden, nennt der Editor den Ordner als festen Text nach dem
  Betriebssystem des Servers (`os` aus `/version`), weil die Antwort keine Pfade enthält.

## Nachtrag 2026-12-07 (S92): Microsoft 365 mit `m365`

- **Typ `m365`:** SharePoint Online und OneDrive über Microsoft Graph für alle `transfer.*`-Actions. Das Protokoll
  steckt in der Connection wie bei `sftp`, `ftps` und `ftp`; ein Workflow wechselt nur die Connection. Die
  Connection ist für alle Dienste von Microsoft 365 mit einer App-Registrierung gedacht; S93 (Mail senden über Graph)
  nutzt sie ebenfalls.
- **Felder:** `tenant`, `clientId`, `clientSecret` (Secret, Pflicht), für Dateien `site` (Host und Pfad wie
  `contoso.sharepoint.com/sites/finance`, auch die Adresse aus dem Browser; nur der Host für die Stamm-Site) mit
  optionaler `library` (Anzeigename oder letzter Teil der Adresse, z. B. „Documents“ oder „Shared Documents“; leer:
  die Standardbibliothek) **oder** `user` (OneDrive eines Benutzers), `timeout` (Standard 15 s für Token und Suche der
  Bibliothek), `graphUrl` und `loginUrl` (Standard die globale Cloud; für nationale Clouds, nur https).
  `transfer.*` verlangt genau eines von `site` und `user`; `validate` warnt sonst (nicht als Fehler, weil S93 ohne
  beides auskommen kann). Ein Zertifikat statt des Secrets kommt später mit der starken Anmeldung von `http`.
- **Anmeldung:** Client Credentials über `internal/oauth` (Token im Speicher bis kurz vor Ablauf), Scope
  `<graphUrl-Host>/.default`. Ein abgelehntes Token (401) wird einmal erneuert. Eine abgelehnte Anmeldung zählt wie ein
  falsches Passwort: `transfer.wait` endet sofort. Empfohlene Berechtigung ist `Sites.Selected` (Zugriff je Site
  freigegeben); sonst `Sites.ReadWrite.All` bzw. `Files.ReadWrite.All`. Fehlt die Berechtigung, nennt die Meldung sie.
- **Netzwerkgrenze:** Ausgehend nur zu `loginUrl` (Token) und `graphUrl`. Das Token geht nur an den Host von
  `graphUrl`; Folgeseiten (`@odata.nextLink`) müssen auf diesem Host liegen. Adressen, die Graph für Downloads und
  Upload-Sessions ausgibt (Hosts von SharePoint), tragen ihre eigene Berechtigung und werden **ohne** Token
  aufgerufen, nur mit https (bzw. http an den eigenen Rechner in Tests). Weiterleitungen folgt der Client nie selbst.
  Antworten als JSON höchstens 4 MiB, Fehlermeldungen von Graph auf eine Zeile gekürzt.
- **Drosselung:** 429, 503 und 504 wiederholen eine Anfrage höchstens dreimal nach der Wartezeit aus `Retry-After`
  (höchstens 1 Minute, ohne Angabe 1, 2, 4 s); die Wartezeit endet mit dem Lauf.
- **Abbildung auf die Actions:** Pfade relativ zum obersten Ordner der Bibliothek (`/` und leer sind gleich).
  Listen über `children` mit `@odata.nextLink` (200 je Seite, höchstens 100.000 Einträge je Ordner), Download über
  `/content` (Weiterleitung), `mkdir` Ebene für Ebene (ein gleichzeitig angelegter Ordner ist kein Fehler), `move`
  mit `PATCH` von Name und `parentReference` (nur innerhalb der Bibliothek; ersetzt mit
  `conflictBehavior=replace`, wo Graph das nicht kann, wird das Ziel vorher gelöscht), `delete` löscht in den
  Papierkorb der Site bzw. des OneDrive. Änderungszeiten stehen in `fileSystemInfo` und bleiben beim Hoch- und
  Herunterladen erhalten. Verknüpfungen gibt es nicht; Elemente, die weder Datei noch Ordner sind (z. B. OneNote),
  lehnt `transfer.download` ab.
- **Hochladen ohne temporäre Datei:** Anders als bei SFTP und FTP schreibt Runnel die Datei in einem Schritt
  (`directFS` in `internal/actions/transfer`): bis 4 MiB mit einem `PUT`, darüber über eine Upload-Session in Teilen
  von 10 MiB (Vielfaches von 320 KiB). Die Datei erscheint erst, wenn der letzte Teil angekommen ist; ein Fehler bricht
  die Session ab (`DELETE` der Upload-Adresse, auch nach Abbruch des Laufs, höchstens 15 s). Grund: Temporäre Datei,
  Löschen und Umbenennen würden in SharePoint die Versionen der ersetzten Datei verlieren und Ereignisse für jede
  temporäre Datei auslösen. `ifExists` wird vorab geprüft; entsteht die Datei in der Zwischenzeit, scheitert der
  Upload mit `conflictBehavior=fail` statt sie zu ersetzen. Eine Datei, die sich während des Uploads ändert, ist ein
  Fehler.
- **Namen:** Namen mit `" * : < > ? / \ |`, mit Leerzeichen am Anfang oder Punkt bzw. Leerzeichen am Ende lehnt
  Runnel vor der ersten Anfrage mit einer verständlichen Meldung ab. Weil SharePoint und OneDrive Namen ohne
  Unterschied von Groß/klein speichern, vergleichen Wildcards bei `m365` ohne Groß/klein (`*.zip` findet `A.ZIP`);
  bei `sftp`, `ftps` und `ftp` bleibt der Vergleich mit Groß/klein.
- **Aufbau für weitere Protokolle** (vor S87 S3, S90 SMB, S91 WebDAV): Jedes Protokoll ist ein Eintrag in
  `backends` (`internal/actions/transfer/backend.go`) mit seiner Verbindungsfunktion und seinen Fähigkeiten
  (`caps`, bisher `foldCase`; weitere wie „kein Umbenennen auf dem Server“ oder „keine echten Ordner“ kommen mit dem
  Protokoll, das sie braucht) und eine Datei mit seiner Umsetzung von `remoteFS`; optionale Fähigkeiten wie
  `directFS` sind eigene Schnittstellen. Test connection fragt `transfer.Supports`, Meldungen nennen die Typen aus
  der Registry, und ein Test prüft, dass `connection=` jeder Action genau diese Typen nennt. Eine abgelehnte
  Anmeldung erkennt `refused` an der Schnittstelle `refusal` statt an festen Fehlertypen. Graph merkt sich je Session
  die IDs gesehener Ordner (Löschen und Verschieben vergessen sie), damit `MkdirAll` und `move` nicht für jede Datei
  jede Ebene neu abfragen. Der Katalog nennt je Connection-Typ eine `category` (`database`, `network`), aus der
  der Editor die Farbe nimmt.
- **Nicht abgebildet:** Ein- und Auschecken, Versionen, Spalten (Metadaten) der Bibliothek, Freigabelinks.
- **Verbindung testen:** holt ein Token, sucht die Bibliothek bzw. das OneDrive und listet den obersten Ordner
  („signed in to contoso.sharepoint.com/sites/finance (Documents) as <clientId>; folder / has N entries“).
- **Ohne neue Abhängigkeit** (HTTP der Standardbibliothek). Tests gegen einen nachgebauten Graph-Server in Go;
  gegen einen echten Tenant `TestRealM365` (nur lokal, nicht in der CI) und TESTPLAN W79.

## Nachtrag 2026-12-07: Datenbanken als Registry

Wie die Protokolle von `transfer` ist jede Datenbank ein Eintrag in `engines` (`internal/sqldb/engine.go`). Der
Eintrag enthält:
- den Treiber und die Funktion für die Verbindungsangaben;
- den Dialekt: Anführungszeichen für Namen, Platzhalter, Upsert in einem oder zwei Schritten, Sperre beim Update;
- ob der Treiber benannte Parameter kennt;
- ob ungenutzte Verbindungen offen bleiben (bei SQLite nicht, damit die Datei frei wird);
- die Abfrage der Version und, falls nötig, eine Prüfung, die einen Test ohne Anlegen beantwortet (SQLite).

Für eine neue Datenbank wie MySQL oder Oracle kommen eine Funktion und ein Eintrag dazu. `sqldb.Check` testet die
Verbindung. Ein Test prüft, dass `connection=` jeder `db.*`-Action und jedes `db.*`-Transforms genau `sqldb.Types()`
nennt. Test connection (`internal/conntest`) baut seine Tabelle aus `sqldb.Types()` und `transfer.Types()`. Ein
weiterer Test verlangt für jeden eingebauten Connection-Typ einen Test.

Die Pools leben so lange wie der Prozess, also `runnel run`, `runnel serve` oder der Dienst. Am Ende schließt
`cmd/runnel` sie mit `sqldb.Close`, damit die Datenbankserver ihre Sitzungen ordentlich beenden. Pools zu geänderten
Verbindungsangaben werden bewusst nicht vorher geschlossen. Ein laufender Lauf könnte den alten Pool noch nutzen,
etwa bei zwei Environments mit derselben Connection. Ungenutzte Verbindungen schließen ohnehin nach 5 Minuten.

## Nachtrag 2026-12-08 (ADR 0032): Dateien und Namen

- **Dateien:** Connections sind Dateien `<name>.connection.yaml`, Environments `<name>.environment.yaml`, beide an
  beliebiger Stelle im Projekt ([ADR 0032](0032-einheitliche-dateien-und-namen.md)); `connections/` und `environments/`
  legt `runnel init` nur als Vorschlag an. Dateien im alten Layout (`connections/erp.yaml`) sind keine Bausteine mehr;
  ein Verweis darauf scheitert mit `connection "erp" not found (no file erp.connection.yaml in the project; …)`.
- **Name:** der Dateiname ohne Endung, Kleinbuchstaben, Ziffern und `-`, beginnend mit einem Buchstaben; ein Feld
  `name` gibt es nicht mehr (`unknown field "name" (the name comes from the file name: erp)`). Ungültige oder doppelte
  Namen von Connections und Environments sind Fehler des Projekts.
- **Standard-Environment:** Fehlt die Datei, meldet die Prüfung `default environment "x" not found (no file
  x.environment.yaml in the project)`.
- Verweise bleiben unverändert über den Namen (`connection: erp`, `--environment prod`, `environment:` im Trigger);
  Umbenennen der Datei passt `connection:` auf Wunsch an, Verschieben ändert nichts. `SecretStore` (geplant) folgt
  derselben Regel.

## Nachtrag 2026-12-17 (S94): `http.request` mit `m365`

- **Zweite Verwendung von `m365`:** `http.request` nimmt neben `http` eine Connection vom Typ `m365` an
  (`connection=http|m365`). Eine App-Registrierung reicht so für `transfer.*` und für eigene Abfragen an Microsoft
  Graph, z. B. die Dokumentbibliotheken einer Site (`sites/<host>:/<pfad>:/drives`, Beispiel
  `examples/transfer/workflows/sharepoint-libraries.workflow.yaml`). Grundlage für Bausteine wie `msgraph.libraries`.
- **Adressen:** `url` ist mit `m365` nur relativ zu `graphUrl` (Standard `https://graph.microsoft.com/v1.0/`; ein
  führender `/` ist ebenfalls relativ). Eine volle Adresse ist ein Fehler – bei `validate` am Feld `url`, wenn sie
  fest ist, sonst beim Lauf vor der ersten Anfrage –, auch auf dem Host von Graph (z. B. `beta/` statt `v1.0/`
  verlangt eine eigene Connection mit dieser `graphUrl`). Folgeseiten (`paginate` mit `style: url`,
  `next: "@odata.nextLink"`) bleiben wie bei `http` auf dem Host der ersten Seite; 429 und 503 wiederholt
  `retryAfter` wie bisher, 401 holt einmal ein neues Token.
- **Anmeldung:** Token der App (Client Credentials, Scope `<graphUrl-Host>/.default`) aus `internal/msgraph`, derselbe
  Zwischenspeicher wie für `transfer.*`. Die Anmeldearten von `http.request` sind seitdem eine kleine Schnittstelle
  (`signer`: Anfrage anmelden, auf 401 reagieren) mit einer Tabelle für `bearer`, `basic`, `apiKey` und `oauth2` statt
  eines `switch`; weitere Arten (HMAC, Zertifikat, OAuth mit Benutzer) kommen als Einträge dazu.
- **Connection ohne Bibliothek:** Für Abfragen an Graph genügen `tenant`, `clientId` und `clientSecret`. Fehlen `site`
  und `user`, warnt nicht mehr die Connection, sondern `validate` an jedem `transfer.*`-Schritt, der sie benutzt
  („the connection names no library …“). Dafür hat ein Connection-Typ die Prüfung `Use` (`connection.Definition`):
  Befunde zu einem Schritt, der die Connection benutzt, je Feld des Schritts als Fehler oder Warnung. Sind beide
  gesetzt, warnt weiter die Connection.
- **Verbindung testen:** holt immer das Token; mit `site` bzw. `user` sucht sie zusätzlich die Bibliothek bzw. das
  OneDrive und listet den obersten Ordner wie bisher, ohne beide nur das Token („signed in to Microsoft Graph as
  <clientId>; no site or user is set, so no library was checked“). Spätere Felder (z. B. ein Postfach für Mail)
  ergänzen den Test auf dieselbe Weise.
- **Sicherheit:** `site`, `library` und `user` begrenzen `http.request` nicht: Eine Anfrage erreicht alles, was die App
  in Microsoft Entra darf. Die Grenze ziehen nur die Rechte der App (`Sites.Selected` je Site); empfohlen ist eine
  eigene App und Connection für Abfragen an Graph. Das Token geht nur an den Host von `graphUrl` (https, außer an den
  eigenen Rechner in Tests); Tests für die Ablehnung voller Adressen, fremder Hosts von Folgeseiten und `graphUrl` ohne
  https in `internal/actions/http/graph_test.go`.

## Nachtrag 2026-12-17 (S95): Site und Bibliothek der Connection `m365` in `http.request`

`http.request` kann sich in `url` und den anderen Feldern über die Wurzel `connection` auf Site, Bibliothek bzw.
Benutzer seiner `m365`-Connection beziehen, z. B. `url: "{{ connection.site }}/drives"` oder
`url: "{{ connection.drive }}/root/children"`; ein Baustein wie `msgraph.libraries` braucht die Site so nicht noch
einmal als Parameter. Einzelheiten im Nachtrag S95 zu [ADR 0006](0006-ausdruckssprache.md). Keine neue Grenze.

## Nachtrag 2026-12-17 (S93): `mail.send` über die Connection `m365`

- **Versand:** `mail.send` nimmt `connection=smtp|m365`. Mit `m365` geht die Mail als MIME an
  `POST users/<absender>/sendMail` (Base64, `Content-Type: text/plain`). Die Nachricht baut derselbe Code wie bei `smtp`
  (Text und HTML, `cc`, `bcc`, `replyTo`, Anhänge, eigene `Message-ID`); die Outputs `messageId`, `recipients` und
  `size` bleiben gleich. Graph liest die Empfänger aus den Kopfzeilen, deshalb steht `Bcc` bei `m365` im Kopf; Exchange
  entfernt ihn vor der Zustellung. Ob die Mail unter „Gesendete Elemente“ liegt, entscheidet Graph (kein
  `saveToSentItems` bei MIME); zu prüfen im Testplan W79 (9).
- **Absender:** neues Feld `from` an `m365` (Gruppe „Mail“), wie bei `smtp`. Das Postfach in der Adresse ist `from` der
  Action, sonst `from` der Connection; ein Anzeigename geht in den MIME-Kopf. Fehlt beides, meldet `validate` einen
  Fehler am Schritt.
- **Grenze:** höchstens 3 MB je Mail (Graph nimmt 4 MB je Anfrage, Base64 macht die Mail ein Drittel größer); größere
  Mails lehnt die Action vor dem Senden ab und verweist auf `smtp`. Entwurf mit Upload-Session bräuchte `Mail.ReadWrite`
  und ist nicht Teil von S93.
- **Wiederholen** nur bei 429 und 503 (dann hat Graph die Mail nicht angenommen), nicht bei 504, Zeitüberschreitung
  oder abgebrochener Verbindung; die Meldung sagt dann, dass die Mail eventuell gesendet wurde
  (`msgraph.Request.Once`). Zeitgrenze ist `timeout` der Connection (Standard 15 s).
- **Test der Connection:** unverändert (nur Token bzw. Bibliothek); er prüft das Recht zum Senden nicht, die Hilfe sagt
  das. Keine Testmail.
- **Rechte:** Application Permission `Mail.Send`, in Exchange Online über **RBAC for Applications** auf bestimmte
  Postfächer beschränkt (die ältere Application Access Policy geht auch). Ohne Beschränkung darf die App aus jedem
  Postfach des Tenants senden – Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md).
- **`smtp` oder `m365`?** `m365`, wenn SMTP AUTH im Tenant abgeschaltet ist oder je Postfach freigeschaltet werden
  müsste; `smtp` (mit `auth: oauth2`) für Mails über 3 MB und für Server außerhalb von Microsoft. Die Grenzen von
  Exchange Online für den Versand gelten bei beiden.

## Nachtrag 2026-12-17 (Q-FileFS a, #738): Registry der Transfer-Backends als Instanz

Die Protokolle der `transfer.*`-Actions stehen nicht mehr in einer Map auf Paketebene (`backends`), sondern in einer
`transfer.Registry` als Wert: `Builtin()` liefert eine neue Registry mit `sftp`, `ftps`, `ftp` und `m365`,
`With(...)` eine Kopie mit weiteren Backends, `Lookup` und `Types` lesen sie. Ein Backend ist eine Schnittstelle
(`Backend` mit `Type`, `Caps` und dem Verbindungsaufbau); die Fähigkeiten heißen jetzt `Caps` (`FoldCase`). Test
connection liest die Typen aus `Builtin().Types()` statt `transfer.Supports`/`transfer.Types`; eine Session merkt sich
ihr Backend, damit das Aufräumen nach einem abgebrochenen Upload dasselbe Protokoll nutzt. Der Verbindungsaufbau ist
noch nicht exportiert; Backends von außen (Plugins, #523) folgen, wenn die Schnittstelle des Dateisystems im
gemeinsamen Kern exportiert ist (#739, #511). Keine Änderung für Anwender.

## Nachtrag 2026-12-17 (Q-FileFS b, #739): Gemeinsamer Kern der Datei-Actions

Was die `transfer.*`-Actions auf dem Server tun, ohne Dateien zu übertragen, steht im Paket `internal/fileops`:
Pfade mit Mustern auflösen (`Find`, `Match`, `MatchKind`; Links folgen oder nicht), Ordner durchlaufen und auflisten
(`Walk`, `List`), mit Inhalt löschen (`RemoveAll`), Ordner anlegen (`Mkdir`) und Verschieben mit Prüfung aller Ziele
vor dem ersten Schritt (`Targets`, `Move`). Ein Dateisystem erfüllt die Schnittstelle `fileops.FS` (Stat, Lstat,
ReadDir, MkdirAll, Rename, Remove, RemoveDir); `fileops.Tree` verbindet es mit seinen Fähigkeiten (`Caps`, bisher
`FoldCase`), dem Zusatz der Meldungen (`Where`, bei `transfer.*` „ on the server“) und der Aufbereitung seiner Fehler
(`Plain`). Die Session von `transfer.*` bettet einen `Tree` ein; das Übertragen (Create, Retrieve, temporäre Dateien,
Wiederverbinden) bleibt in `transfer`. Meldungen und Verhalten sind unverändert. Die `file.*`-Actions folgen über ein
lokales Dateisystem (#740, #741).

## Nachtrag 2026-12-17 (Q-FileFS c, #740): Lokales Dateisystem im gemeinsamen Kern

Das lokale Dateisystem ist ein Dateisystem des Kerns (`localFS` in `internal/actions/file/local.go`). Seine Fähigkeiten:

- `FoldCase` nur unter Windows.
- `OSPaths`: Pfade des Betriebssystems über `path/filepath` mit Laufwerken und UNC-Pfaden, so wie `paths.Resolve` sie
  liefert (ADR 0020); kein `os.Root`.
- Keine Grenze der Einträge und kein Zusatz in den Meldungen.
- Die Gründe der Fehler kommen wie bisher aus `os`.

`file.exists`, `file.wait`, `file.mkdir` und `file.Walk` (die Action und der Transform `file.list`) laufen über den
Kern. `file.Match`, `file.NameMatches` und `file.ErrNoFolder` bleiben für `archive.*`, `transfer.upload` und den
Transform. Ausgaben und Meldungen sind gleich. Nur der Fehler eines unlesbaren Ordners beim Auflisten heißt jetzt
„cannot read folder …“ wie bei `transfer.list`. `file.copy`, `file.move` und `file.delete` folgen mit #741.

## Nachtrag 2026-12-17 (Q-FileFS d, #741): Kopieren, Verschieben und Löschen über den Kern

`file.copy`, `file.move` und `file.delete` laufen über den Kern. Ziele und Konflikte prüft `fileops.Targets` für
Kopieren und Verschieben (Parameter `verb`: Ein Ordner wird beim Kopieren in einen vorhandenen Ordner übernommen, beim
Verschieben ist das ein Konflikt). Was sich wie bisher verhält:

- **Links:** Ein Pfad ohne Muster zählt, wenn er als Ziel des Links besteht. Einträge eines Ordners zählen auch als
  defekte Links. Gelöscht wird ein Link selbst, nie sein Ziel.
- **Gleiche Datei:** Dieselbe Datei erkennt ein Dateisystem mit `fileops.SameFiler` (lokal `os.SameFile`).
- **In sich selbst verschieben:** erkannt mit `filepath.Rel`.
- **Ziel-Ordner:** Er darf mit `/` oder `\` enden.
- **Andere Laufwerke und Freigaben:** Scheitert das Umbenennen, kopiert `file.move` und löscht danach die Quelle.
- **Lokale Namen:** Sie prüft der Kern nicht als „unsichere Namen vom Server“.

Lokale Dateien schreiben `file.copy` und `transfer.download` gemeinsam über `file.Dest`: über eine temporäre Datei im
Ziel-Ordner, mit `ifExists` und der Zeit der Änderung. `transfer.upload` und `transfer.download` nutzen `file.Match`,
`file.IsFolder`, `file.HasWildcard` und `file.EndsWithSeparator`. Damit ist Q-FileFS (#511) erledigt.


## Nachtrag 2026-12-17 (S90, #508): Windows-Freigaben mit `smb`

Vorab zu S90, damit die neue Laufzeitabhängigkeit vor der Umsetzung entschieden ist (Entscheidung des Maintainers
2026-12-12: Nachtrag statt eigener ADR).

- **Typ `smb`:** Windows-Freigaben und NAS über SMB 2 und 3 für alle `transfer.*`-Actions, mit eigener Anmeldung
  unabhängig vom Konto, unter dem Runnel läuft. Das Protokoll steckt in der Connection wie bei `sftp` und `m365`
  (ADR 0013); ein Workflow wechselt nur die Connection. `file.*` und der Trigger `file` bleiben beim Konto von Runnel;
  der Trigger für Freigaben mit eigener Anmeldung ist S131.
- **Bibliothek:** `github.com/cloudsoda/go-smb2` (BSD-2-Clause), ein Fork von `github.com/hirochachacha/go-smb2`, in
  reinem Go (läuft unter Linux und in der CI). Geprüft am 2026-12-17:
  - Das Original hat seit v1.1.0 (März 2022) keine Änderung mehr.
  - Der Fork wird gepflegt (26 Commits 2026, zuletzt November 2026, mehrere Beitragende). Für Runnel wichtig:
    Abstürze durch bösartige Antworten eines Servers behoben, eine Panic im Empfang beendet nicht mehr den Prozess,
    `Dialer.Dial` beachtet die Frist des Kontexts, Fehler in der Zählung der Credits und beim Prüfen von Signaturen
    behoben.
  - Der Fork hat keine Tags; die Version ist als Pseudo-Version fest gepinnt (`v0.0.0-20261105190815-95be04a983b8`).
    Aktualisiert wird bewusst, mit Blick auf die Commits.
  - Neue Module, weil der Fork Kerberos mitbringt: `github.com/jcmturner/gokrb5/v8` und die übrigen Module von
    `github.com/jcmturner` (Apache-2.0, `gofork` BSD-3-Clause), `github.com/hashicorp/go-uuid` (MPL-2.0: Copyleft nur je Datei, unverändert
    genutzt, mit MIT vereinbar; Lizenztext in `THIRD_PARTY_NOTICES.txt`), `github.com/cloudsoda/sddl` (MIT),
    `github.com/geoffgarside/ber` (BSD-3-Clause). Keine GPL/LGPL.
  - Die `runnel.exe` für Windows wird um etwa 0,8 MB größer (gemessen mit den genutzten Funktionen; das Original
    wären etwa 0,5 MB). Der Unterschied ist die Pflege wert.
- **Felder:** `host`, `port` (leer: 445), `share` (Name der Freigabe, ohne `\\host\`), `domain` (leer: die
  Arbeitsgruppe bzw. lokale Konten des Servers), `user`, `password` (Secret, Pflicht) und `timeout` (Standard 15 s für
  Verbinden und Anmelden, wie bei `sftp`). Anmeldung mit NTLMv2. Gast und anonyme Anmeldung gibt es nicht; Kerberos
  kommt erst, wenn es gebraucht wird (kein Vorgriff), obwohl die Bibliothek es kann.
- **Abweichung vom Issue – kein Feld `encrypt`:** Die Bibliothek verschlüsselt, sobald der Server es für die Sitzung
  oder die Freigabe verlangt (SMB 3, AES-CCM bzw. AES-GCM), kann es aber nicht selbst anfordern. Ein Feld, das nur
  scheinbar wirkt, wäre irreführend. Stattdessen:
  - Runnel verlangt immer **signierte** Nachrichten; ein Server, der nicht signiert, wird abgelehnt. So fällt jede
    Änderung unterwegs auf.
  - Für Vertraulichkeit schaltet man die Verschlüsselung auf der Freigabe ein (Windows: `Set-SmbShare -EncryptData
    $true`, Samba: `smb encrypt = required`); die Doku der Connection sagt das.
  - Ein Feld kann später additiv kommen, wenn die Bibliothek Verschlüsselung anfordern kann.
- **Nur SMB 2 und 3** (Dialekte 2.0.2 bis 3.1.1); SMB 1 kann die Bibliothek nicht.
- **Abbildung auf die Actions** wie bei `sftp`:
  - Pfade relativ zur Wurzel der Freigabe mit `/` (`/` und leer sind gleich).
  - Platzhalter über das Auflisten; ohne Unterschied von Groß/klein wie bei `m365` (Fähigkeit `FoldCase`), weil
    Windows und Samba Namen so vergleichen.
  - Hochladen über eine temporäre Datei mit Umbenennen; das Umbenennen ersetzt in einem Schritt.
  - `transfer.move` benennt nur innerhalb derselben Freigabe um.
  - Grenzen, `ifExists`, Änderungszeiten und die Prüfung der Namen vom Server wie dort.
  - Verknüpfungen auf der Freigabe (Reparse Points) werden nicht verfolgt.
- **Eine Verbindung je Ausführung** einer Action, wie bei `sftp`.
- **Verbindung testen:** meldet sich an, öffnet die Freigabe und liest ihre Wurzel („signed in to … as …; folder /
  has N entries“); geschrieben wird nichts. Eine abgelehnte Anmeldung zählt wie ein falsches Passwort
  (`transfer.wait` endet sofort).
- **Sicherheit:** ausgehend nur zu `host:port`. Das Passwort steht in keiner Meldung. Ohne Signatur keine Verbindung
  (siehe oben). Eintrag im Bedrohungsmodell mit der Umsetzung.
- **Tests:** Samba in der CI (Linux), wie SFTP und FTPS (`TestRealSMB`);
  gegen eine echte Windows-Freigabe manuell (TESTPLAN).
  - Präzisiert bei der Umsetzung: Samba läuft direkt auf dem Runner (`apt-get install samba`, eigene `smb.conf`
    mit einer Freigabe und einer mit `smb encrypt = required`) statt als Container. Die gepflegten Images liegen auf
    ghcr.io und ließen sich in der Umgebung der Umsetzung nicht laden; so wie in der CI ist es auch lokal geprüft.
    Unter Windows läuft der Test nicht; eine Windows-Freigabe prüft TESTPLAN W80.

## Nachtrag 2026-12-17 (S87, #507): Objektspeicher mit `s3`

Vorab zu S87, damit die neue Laufzeitabhängigkeit und die Abbildung auf die Actions vor der Umsetzung entschieden
sind (wie bei S90).

- **Typ `s3`:** Buckets bei AWS und bei S3-kompatiblen Speichern (MinIO, Cloudflare R2, Backblaze B2, Wasabi,
  Hetzner, IONOS, Ceph …) für alle `transfer.*`-Actions. Das Protokoll steckt in der Connection (ADR 0013); ein
  Workflow wechselt von `sftp` auf `s3` nur über eine andere Connection. Azure Blob ist nicht S3-kompatibel und kommt
  als Plugin.
- **Bibliothek – Abweichung vom Vorschlag im Issue:** `github.com/aws/aws-sdk-go-v2/service/s3` (Apache-2.0) statt
  `github.com/minio/minio-go/v7`. Verglichen am 2026-12-17 mit den Funktionen, die Runnel braucht (Auflisten,
  Hochladen auch in Teilen, Herunterladen, Kopieren, Löschen, Bucket prüfen):

  | | `aws-sdk-go-v2` (nur `service/s3`) | `minio-go/v7` v7.4.1 |
  |---|---|---|
  | `runnel.exe` größer um | etwa 0,4 MB | etwa 0,9 MB |
  | neue Module | 13, alle von AWS (`aws-sdk-go-v2`, `smithy-go`), Apache-2.0 | 12 von sieben Herkünften (MIT, BSD, Apache-2.0) |
  | Pflege | offizielles SDK von AWS, laufend veröffentlicht (zuletzt 2026-12-15) | gepflegt (117 Commits 2026, zuletzt 2026-12-14) |

  Den Ausschlag geben Größe, Herkunft und Lizenz der Module. Dazu kommt: Der freie Server von MinIO wird nicht mehr
  weiterentwickelt (letzter Stand auf dem Go-Proxy vom Februar 2026; das Image `minio/minio` war am 2026-12-17 auf
  Docker Hub nicht mehr frei abrufbar); der Client hängt am selben Unternehmen. Eine eigene Signatur SigV4 käme ohne
  neue Module aus, aber Signatur, XML, Teile beim Hochladen und die Eigenheiten der Anbieter selbst zu pflegen ist mehr
  Risiko als die Abhängigkeit.
  - Genutzt wird nur `service/s3` mit seinen internen Modulen; kein `config` (keine Profile, keine Rollen, keine
    Variablen `AWS_*`) und kein `feature/s3/manager` (abgekündigt; der Nachfolger `transfermanager` ist v0 und bringt
    STS und SSO mit). Das Hochladen in Teilen setzt Runnel selbst auf die Aufrufe von `service/s3`.
  - Prüfsummen nur, wo der Speicher sie verlangt (`RequestChecksumCalculation` und `ResponseChecksumValidation` auf
    „when required“): Die Standardwerte des SDK seit 2025 lehnen manche S3-kompatible Speicher ab.
  - Versionen fest gepinnt; aktualisiert wird mit den übrigen Abhängigkeiten.
- **Felder:** `endpoint` (leer: AWS; sonst die Adresse des Speichers mit `https://`), `region` (bei AWS Pflicht; sonst
  leer: `us-east-1`, z. B. `auto` bei R2), `bucket`, `accessKey`, `secretKey` (Secret, Pflicht), `pathStyle`
  (Adressen `https://host/bucket` statt `https://bucket.host`; für MinIO und manche Anbieter nötig) und `timeout`
  (Standard 15 s für das Verbinden und jede Anfrage ohne Daten). `http://` nur für `127.0.0.1`/`localhost` (Tests)
  oder mit `insecure: true` und Warnung bei der Prüfung, wie bei `ftp`. Rollen von EC2, Profile und temporäre
  Schlüssel (STS) später, wenn sie gebraucht werden (kein Vorgriff).
- **Abbildung auf die Actions:**
  - Pfade sind Schlüssel im Bucket mit `/`; `/` und leer sind die Wurzel des Buckets. Groß/klein wird unterschieden.
  - **Ordner sind Präfixe:** Einen Ordner gibt es, wenn ein Objekt mit dem Präfix `<ordner>/` existiert.
    `transfer.mkdir` legt ein leeres Objekt `<ordner>/` an (so wie die Konsolen von AWS und MinIO), damit ein leerer
    Ordner sichtbar bleibt; Hochladen legt keine Ordner an. Ein Ordner verschwindet mit seinem letzten Objekt.
  - Platzhalter über das Auflisten des Präfixes mit Trennzeichen `/`, mit den Grenzen wie bei `sftp`.
  - **Hochladen in einem Schritt, ohne temporäre Datei:** Ein Objekt ist erst sichtbar, wenn es vollständig ist.
    Bis 16 MiB mit einer Anfrage, darüber in Teilen zu 16 MiB (höchstens 10 000 Teile, also etwa 156 GiB); ein
    abgebrochener Upload in Teilen wird verworfen (`AbortMultipartUpload`). Im Speicher liegt höchstens ein Teil.
  - **`transfer.move` ist Kopieren und Löschen**, nicht atomar: Bricht es zwischen beiden ab, liegt die Datei an
    beiden Orten, nie an keinem. Bis 5 GiB mit einer Kopie auf dem Server, darüber in Teilen (`UploadPartCopy`); die
    Daten laufen nicht durch Runnel. Ein Ordner wird Objekt für Objekt verschoben, höchstens 10 000 Objekte; mehr wird
    vor dem ersten Kopieren abgelehnt.
  - `ifExists` prüft vorher, ob das Ziel existiert; ohne Sperre kann ein anderer Schreiber dazwischenkommen.
  - Die Änderungszeit ist die Zeit des Hochladens; S3 kann sie nicht setzen (`Chtimes` ohne Wirkung). Beim
    Herunterladen bekommt die Datei diese Zeit.
  - Versionierung und Objekt-Sperre des Buckets wirken wie beim Speicher eingestellt; Runnel liest nur die aktuelle
    Version.
- **Fähigkeiten im gemeinsamen Kern (`fileops.Caps`):** keine neuen. Ordner als Präfixe, Verschieben als Kopieren und
  Löschen und das Hochladen in einem Schritt stecken in der Implementierung von `FS` und `directFS` für `s3`; der Kern
  ruft weiter `MkdirAll`, `Rename` und `Put` auf. Eine neue Fähigkeit kommt erst, wenn der Kern sich je Speicher
  anders verhalten muss.
- **Eine Verbindung je Ausführung** einer Action, wie bei den anderen Typen (ein HTTP-Client mit eigenem Pool).
- **Verbindung testen:** prüft mit `HeadBucket` und einem Auflisten von höchstens einem Objekt, dass Bucket und
  Schlüssel stimmen („signed in to … as <accessKey>; bucket … is readable“); geschrieben wird nichts. Abgelehnte
  Schlüssel (`InvalidAccessKeyId`, `SignatureDoesNotMatch`, 403) zählen wie ein falsches Passwort (`transfer.wait`
  endet sofort).
- **Sicherheit:** ausgehend nur zum Endpunkt der Connection; Weiterleitungen nur innerhalb desselben Hosts.
  `secretKey` steht in keiner Meldung und keinem Log; Fehler des Speichers werden ohne Header und Anfrage gemeldet.
  Eintrag im Bedrohungsmodell mit der Umsetzung.
- **Tests:** gegen einen S3-kompatiblen Server in der CI (Linux), wie SFTP, FTPS und SMB (`TestRealS3`).
  Statt MinIO (siehe oben) `versitygw` (Apache-2.0, gepflegt, Image `versity/versitygw` auf Docker Hub fest gepinnt)
  mit einem Bucket im Dateisystem des Runners. Gegen AWS und einen weiteren Anbieter manuell (TESTPLAN).
- **Präzisiert bei der Umsetzung:**
  - Verbindung testen nutzt kein `HeadBucket`: Eine Antwort auf HEAD hat keinen Text, falsche Schlüssel und fehlende
    Rechte sähen gleich aus (403). Stattdessen listet schon das Verbinden höchstens ein Objekt (`ListObjectsV2`); so
    scheitern falsche Schlüssel jeder Action sofort. Die Meldung lautet „signed in to <host> (bucket …) as
    <accessKey>; the bucket can be listed“.
  - `transfer.mkdir` erreicht das leere Objekt über die optionale Schnittstelle `fileops.DirMaker` (`MakeDir`);
    `MkdirAll` tut bei `s3` nichts, damit Hochladen und Verschieben keine Ordner-Objekte anlegen. `fileops.Caps`
    bleibt unverändert.
  - `timeout` gilt für das Verbinden und dieses erste Auflisten; die einzelnen Aufrufe begrenzt wie bei den anderen
    Typen das `timeout` der Action. Weiterleitungen folgt Runnel höchstens fünfmal und nur zum selben Host.
  - In der CI läuft versitygw als Container wie OpenSSH und vsftpd; lokal ist der Test auch gegen MinIO geprüft.

## Nachtrag 2026-12-17 (S91, #509): WebDAV mit `webdav`

- **Typ `webdav`:** Ordner auf WebDAV-Servern (Nextcloud, ownCloud, Hetzner Storage Box, IONOS HiDrive, MagentaCLOUD,
  IIS, Apache mit mod_dav) für alle `transfer.*`-Actions; das Protokoll steckt in der Connection (ADR 0013).
  SharePoint und OneDrive bleiben bei `m365`. Ohne neue Abhängigkeit: HTTP und XML aus der Standardbibliothek.
- **Felder:** `url` (Adresse des Ordners; die Pfade der Actions sind relativ zu ihm), `user`, `password` (Secret,
  Pflicht, z. B. ein App-Passwort von Nextcloud) und `timeout` (Standard 15 s für Verbinden und Anmelden).
  - Abweichung vom Issue: `user` und `password` sind Pflicht, Server ohne Anmeldung kommen erst bei Bedarf (kein
    Vorgriff). Daraus folgt: `http://` ist nur für diesen Rechner erlaubt; zu einem anderen Host ist es ein Fehler,
    weil das Passwort unverschlüsselt reisen würde (wie bei `http` mit Anmeldung), und `validate` warnt.
  - Das Zertifikat prüft das Betriebssystem wie bei `http`; ein eigenes Feld dafür kommt erst bei Bedarf. Ein nicht
    vertrautes Zertifikat zählt wie bei `ftps` als Ablehnung (`transfer.wait` endet sofort).
  - Anmeldung nur mit Basic, bei jeder Anfrage. Digest und Tokens kommen erst, wenn ein Server sie verlangt.
- **Abbildung auf die Actions:**
  - Auflisten mit `PROPFIND` (Tiefe 1, nur `resourcetype`, `getcontentlength` und `getlastmodified`); Platzhalter
    über das Auflisten. Die Antwort liest Runnel als Strom mit `encoding/xml`, höchstens 64 MiB und 100 000 Einträge je
    Ordner (wie `s3` und `m365`). Einträge ordnet Runnel über den Pfad ihres `href` zu, Teil für Teil dekodiert; Namen,
    die keine einzelnen Teile eines Pfads sind, fallen weg. Groß- und Kleinschreibung zählt (keine Fähigkeit
    `FoldCase`), wie bei Nextcloud.
  - Hochladen wie bei `sftp` über eine temporäre Datei mit `PUT` (mit `If-None-Match: *`, Größe aus der lokalen
    Datei) und `MOVE` mit `Overwrite: T` bzw. `F`. Ob das Ersetzen in einem Schritt geschieht, entscheidet der Server.
    Ordner legt `MKCOL` Ebene für Ebene an.
  - `transfer.move` ist `MOVE` auf dem Server, auch für Ordner.
  - `transfer.delete` löscht Dateien mit `DELETE`; einen Ordner nur, wenn er leer ist: Runnel listet ihn vorher, weil
    `DELETE` auf einem Ordner den Inhalt mitlöschen würde. Mit `recursive: true` löscht der Kern wie bei den anderen
    Typen von innen nach außen.
  - Die Änderungszeit setzt der Server; WebDAV kann sie nicht setzen (`Chtimes` ohne Wirkung). Den Header
    `X-OC-Mtime` von Nextcloud nutzt Runnel nicht (kein Vorgriff).
- **Weiterleitungen** folgt Runnel nicht: Sie könnten die Anmeldung an einen anderen Host schicken oder die Methode
  ändern. Die Meldung nennt die neue Adresse ohne Query („… redirects to …; set url to that address“).
- **Eine Verbindung je Ausführung** einer Action (ein HTTP-Client mit eigenem Pool); `Close` bricht laufende
  Anfragen ab.
- **Verbindung testen:** meldet sich an und listet den Ordner von `url` („signed in to <host><pfad> as <user>; folder /
  has N entries“); geschrieben wird nichts. Schon das Verbinden jeder Action liest den Ordner von `url` (`PROPFIND`
  mit Tiefe 0), damit ein falsches Passwort oder eine falsche Adresse sofort auffällt; 401 zählt wie ein falsches
  Passwort.
- **Sicherheit:** ausgehend nur zum Host von `url`. Das Passwort steht in keiner Meldung; Meldungen nennen den Status
  des Servers, nicht seinen Text. Eintrag im Bedrohungsmodell.
- **Tests:** gegen Apache mit mod_dav in der CI (Linux), direkt auf dem Runner wie Samba (`TestRealWebDAV`); in den
  Unit-Tests gegen den WebDAV-Server von `golang.org/x/net/webdav` (nur in Tests, das Modul ist schon eine
  Abhängigkeit), so auch unter Windows. Der Parser der Antworten hat ein Fuzz-Ziel (`FuzzParseMultistatus`). Gegen
  Nextcloud und einen weiteren Anbieter manuell (TESTPLAN W82).

## Nachtrag 2026-12-22 (#815): MySQL und MariaDB mit `mysql`

Vorab zu S153 ([#901](https://github.com/runnelhq/runnel/issues/901)), damit die neue Laufzeitabhängigkeit vor der
Umsetzung entschieden ist. Der Maintainer hat den Treiber am 2026-12-22 zugelassen; „MySQL/MariaDB entfällt vorerst“
(Abschnitt 5) gilt nicht mehr. Wie bei S90 als Nachtrag statt eigener ADR.

- **Lizenz:** `github.com/go-sql-driver/mysql` steht unter MPL-2.0. Das ist nach der Regel im
  [Nachtrag zu ADR 0004](0004-lizenz-mit.md#nachtrag-2026-12-22-815-bibliotheken-unter-mpl-20) erlaubt.
- **Treiber**, geprüft am 2026-12-22 mit v1.11.0 (November 2026):
  - Reines Go ohne cgo, läuft also ohne Installation unter Windows und Linux. Er wird gepflegt.
  - Neu in der exe ist außerdem nur `filippo.io/edwards25519` (BSD-3-Clause). `klauspost/compress` steht zwar in der
    `go.mod` des Treibers, wird aber nicht mitgebaut: Es gehört zur zstd-Kompression, die man eigens einbinden müsste.
  - Die `runnel.exe` für Windows wird um etwa 0,3 MB größer.
- **Ein Typ `mysql`** für MySQL und MariaDB. Der Treiber unterstützt MySQL ab 8.0 und MariaDB ab 10.11; die Doku nennt
  das. Ältere Server werden nicht getestet.
- **Felder** wie bei `postgres`: `host`, `port` (leer: 3306), `database`, `user`, `password` (Secret), `sslMode` und
  `timeout`.
- **TLS** mit denselben Werten wie bei `postgres`: `verify-full` (Standard), `verify-ca`, `require` und `disable`;
  `validate` warnt bei den letzten beiden. Der Treiber könnte auf eine unverschlüsselte Verbindung ausweichen, wenn
  der Server kein TLS anbietet. Das nutzt Runnel nicht: Ohne TLS schlägt die Verbindung fehl.
- **Dialekt:** Namen in `` `x` ``, Platzhalter `?`. `@name` gilt wie bei den anderen Datenbanken.
- **Upsert in zwei Schritten** wie bei SQL Server: `UPDATE` mit den `keys`, und wenn es keine Zeile gibt, `INSERT`, in
  einer Transaktion.
  - Verworfen ist `INSERT … ON DUPLICATE KEY UPDATE`. MySQL nimmt dabei jeden eindeutigen Schlüssel der Tabelle, nicht
    die angegebenen `keys`. Bei einem weiteren eindeutigen Index, z. B. auf der E-Mail-Adresse, würde still eine andere
    Zeile geändert. So meldet das `INSERT` stattdessen einen doppelten Schlüssel.
  - `UPDATE` muss gefundene statt geänderter Zeilen zählen (`clientFoundRows`). Sonst gälte eine Zeile mit gleichen
    Werten als nicht vorhanden.
  - Die `keys` brauchen einen eindeutigen Index, wie bei SQLite und PostgreSQL. Ohne ihn legen parallele Läufe eine
    Zeile doppelt an. Weil das `UPDATE` das nicht selbst bemerkt, prüft Runnel den Index vor dem ersten Datensatz.
  - Die Transaktion läuft mit `READ COMMITTED`. Scheitert das `INSERT` an einem doppelten Schlüssel, folgt noch einmal
    das `UPDATE`: Dann war ein paralleler Lauf schneller. Trifft es wieder keine Zeile, ist ein anderer eindeutiger
    Index verletzt, und der Datensatz ist fehlerhaft.
  - Bei einem Deadlock (Fehler 1213) rollt die Datenbank die ganze Transaktion zurück. Runnel wiederholt sie begrenzt
    oft und meldet erst danach einen Fehler.
  - Ausprobiert am 2026-12-22 gegen MariaDB 10.11 mit acht parallelen Schreibern auf dieselben neuen Schlüssel: Mit
    diesen Regeln (noch ohne Wiederholung) war der Stand immer richtig, es blieben nur gemeldete Deadlocks. Mit MySQL
    prüft es S153.
- **Sicherheit:** ausgehend nur zu `host:port`. Das Passwort steht in keiner Meldung. Fest ausgeschaltet und nicht
  einstellbar sind:
  - Dateien des Rechners auf Anforderung des Servers senden (`LOAD DATA LOCAL INFILE`): Ein bösartiger Server könnte
    sonst Dateien lesen.
  - Passwörter im Klartext und das alte Verfahren vor MySQL 4.1.
  - Mehrere Anweisungen in einem Aufruf und das Einsetzen der Parameter in den SQL-Text durch den Treiber.
  - Eintrag im Bedrohungsmodell mit der Umsetzung.
- **Typen:** Die Zuordnung zu ADR 0007 legt S153 fest, nach den Regeln aus Abschnitt 5 (`decimal` bleibt exakt). Offen
  sind dort vor allem `TINYINT(1)`, `BIGINT UNSIGNED`, das Datum `0000-00-00` und die Zeitzone von `DATETIME` und
  `TIMESTAMP`.
- **Tests:** gegen MySQL und MariaDB in der CI (Linux), wie bei PostgreSQL. Die Änderung am CI-Workflow gehört zu S153.
- **ODBC** (S132) bleibt für Access und ältere Systeme vorgesehen, nicht mehr als Weg zu MySQL.

## Nachtrag 2026-12-24 (E57, #919): Connection je Environment

Abschnitt 2 regelt andere **Werte** je Environment in einer Connection. Braucht ein Environment einen anderen **Typ**,
z. B. FTP im Test und SMB in der Produktion, gibt es zwei Connections, und eine Variable wählt den Namen:

```yaml
# environments/test.environment.yaml
variables:
  PARTNER: partner-ftp
  PARTNER_IN: /in

# environments/prod.environment.yaml
variables:
  PARTNER: partner-smb
  PARTNER_IN: /import/in

# im Workflow
type: transfer.list
with:
  connection: ${PARTNER}
  folder: ${PARTNER_IN}
```

Der Lauf konnte das schon. Neu ist die Prüfung in `validate` und im Editor:

- Besteht der Name nur aus Variablen von Projekt und Environment, wird er **je Environment** aufgelöst und wie ein fester
  Name geprüft: Die Connection existiert, ihr Typ passt. Die Meldung nennt das Environment. Mit `--environment` zählt nur
  dieses.
- Diese Meldungen sind **Warnungen**, auch wo ein fester Name ein Fehler wäre. Sonst wäre ein Workflow, der in den anderen
  Environments läuft, ungültig, und Dateien, die `validate` in 1.0 annimmt, würden abgelehnt (ADR 0029). Der Lauf im
  betroffenen Environment scheitert weiterhin mit klarer Meldung.
- Namen mit `{{ … }}`, `${env:…}` oder Parametern sind weiterhin erst beim Lauf bekannt und bekommen die bisherige Warnung.
- Der Reiter „Problems“ zählt fehlende Secrets aller so gewählten Connections mit.

## Nachtrag 2026-12-28 (S153, #901): `mysql` umgesetzt

Umgesetzt wie im [Nachtrag 2026-12-22](#nachtrag-2026-12-22-815-mysql-und-mariadb-mit-mysql), geprüft gegen MySQL 8.0 und
MariaDB 10.11, in der CI gegen MySQL 8.4 und MariaDB 11.8. Hier steht, was dort offen war oder bei der Umsetzung dazukam.

**Werte beim Lesen.** Der Treiber liefert Datumswerte als Text, und Runnel wandelt sie um. Seine eigene Umwandlung macht
aus `2024-00-00` still ein anderes Datum.

| Spalte | Wert in Runnel |
|---|---|
| `TINYINT(1)`, `BOOLEAN`, `BIT(1)` | Zahl (`1`, `0`). MySQL kennt keinen eigenen Typ für Wahrheitswerte, und der Treiber unterscheidet `TINYINT(1)` nicht von `TINYINT`. Beim Schreiben wird `true` zu `1` |
| `BIT(n)`, `BIGINT UNSIGNED` | ganze Zahl; über 9223372036854775807 `decimal`, ohne Verlust |
| `DECIMAL` | `decimal` |
| `FLOAT` | Zahl wie angezeigt (`3.14`, nicht `3.140000104904175`) |
| `DATE` | `date` |
| `DATETIME` | `datetime` in UTC; die Spalte kennt keine Zeitzone |
| `TIMESTAMP` | `datetime`, der richtige Zeitpunkt |
| `0000-00-00` | leer |
| Datum mit fehlenden Teilen, z. B. `2024-00-00` | Text, unverändert |
| `TIME`, `JSON`, `ENUM`, `SET` | Text |

- **Zeitzone:** Jede Verbindung läuft mit `time_zone = '+00:00'`. Sonst läse und schriebe Runnel `TIMESTAMP` in der Zeitzone
  des Servers und hielte sie für UTC. Folge: `NOW()` und `CURDATE()` im SQL liefern ebenfalls UTC.
- **Parameter `@name`** kommen wie überall als Text an. MySQL wandelt ihn nicht in jeden Typ um: `true` ist beim Schreiben ein
  Fehler und zählt in einem Vergleich als `0`, ein Zeitpunkt mit `Z` ist beim Schreiben ein Fehler. Im SQL also `1` und `0`
  und Zeiten als `2026-01-31 08:30:00`. `db.table-output`, `db.upsert` und `db.lookup` übergeben Werte in ihrem Typ und
  haben das Problem nicht.
- **Schlüssel im Typ ihrer Spalte** (`internal/sqldb/keys.go`): MySQL vergleicht Text und Zahl als Zahl. Die Zahl `5` träfe
  auch die Zeile `'05'`, der Text `12-A` die Zeile `12`. `db.upsert` und `db.lookup` lesen deshalb vor dem ersten
  Datensatz die Typen der Schlüsselspalten: Für eine Textspalte wird die Zahl zu Text, für eine Zahlenspalte ist ein Text, der
  keine Zahl ist, ein Fehler (wie bei PostgreSQL und SQL Server).
- **Eindeutiger Index:** geprüft mit `SHOW INDEX`. Es genügt ein eindeutiger Index, dessen Spalten alle zu den `keys`
  gehören. Ohne ihn scheitert die Pipeline vor dem ersten Datensatz, auch mit Error-Link. Eine Sicht hat keinen Index und
  geht deshalb nicht.
- **Deadlock:** Die Transaktion läuft höchstens zehnmal, mit kurzer zufälliger Pause; `timeout` gilt für alle Versuche
  zusammen. Gemessen mit acht parallelen Schreibern auf dieselben neuen Schlüssel: ohne Wiederholung in jedem Durchgang
  Deadlocks, mit Wiederholung in 40 Durchgängen je Server keiner und jede Zeile genau einmal.
- **`verify-ca`** kennt der Treiber nicht; Runnel prüft die Kette des Zertifikats gegen die Stellen des Systems.
- **Meldungen des Treibers** auf stderr sind aus; die Fehler kommen über den Aufruf zurück.
- **Tests:** `TestMySQL*` in `internal/transforms/db` gegen beide Server, `internal/sqldb/mysql_test.go` ohne Server.

## Nachtrag 2026-12-29 (S108a, #944): `http` und `m365` in Pipelines mit `http.input`

Der Transform `http.input` liest eine REST-API als Datensätze. Er nutzt die Connections `http` und `m365` wie
`http.request` und sendet seine Anfragen über denselben Code (`internal/httpapi`). Keine neue Grenze: Anmeldung, Prüfung
der Zertifikate, Folgeseiten nur auf demselben Host und Meldungen ohne Query gelten unverändert.

- **Nur `GET` und `POST`.** Eine Quelle liest; `POST` gibt es für APIs, die eine Suche im Body erwarten.
- **`m365`:** `url` nur relativ zu Microsoft Graph, wie bei `http.request` schon bei `validate` geprüft.
  `connection.site` und `connection.drive` gibt es hier nicht, denn eine Quelle wertet keine Ausdrücke aus; `{{ … }}` in
  `url`, `query`, `headers` und `body` ist ein Fehler. Werte kommen über `${…}`.
- **Grenzen je Seite:** `timeout` und `maxSize` gelten für jede Seite. Im Speicher ist nur eine, deshalb gibt es kein
  `maxItems`, und `maxPages` steht auf 10.000 statt 100. Mehr Seiten sind ein Fehler, kein stilles Ende.
- **Dieselbe Seite zweimal hintereinander** ist ein Fehler, bevor ein Datensatz davon weitergeht. Verglichen wird der Text der
  Liste. Sonst läse eine API, die den Parameter nicht kennt, bis `maxPages` immer dieselben Datensätze.
- **`paginate` mit `url` oder `cursor` braucht `records`:** Die Adresse der nächsten Seite steht neben der Liste. Ohne
  `records` wäre die ganze Antwort die Liste, und es käme still nur die erste Seite.
- **Kodierung:** nur UTF-8, wie JSON es zwischen Systemen vorschreibt; ein BOM wird überlesen, andere Bytes sind ein
  Fehler statt still ersetzter Zeichen.
- **Datenvorschau:** Eine Quelle endet jetzt mit dem letzten Datensatz der Vorschau, nicht erst beim nächsten. So fragt
  `http.input` keine weitere Seite ab, auch wenn eine Seite genau an der Grenze endet.

## Nachtrag 2026-12-29 (S108b, #945): `http` und `m365` je Datensatz mit `http.lookup`

Der Transform `http.lookup` fragt eine REST-API je Datensatz. Er nutzt die Connections `http` und `m365` wie
`http.input`. Neu ist, dass Werte aus Datensätzen die Anfrage bestimmen:

- **Adresse:** Das Ergebnis jedes `{{ … }}` in `url` wird kodiert und bleibt ein Teil der Adresse. `.` und `..` sind ein
  Fehler des Datensatzes. Ein leerer Wert gilt als nicht gefunden, denn `customers/` lieferte die Liste aller Kunden und
  damit einen falschen Treffer. Ohne Connection muss der Host vor dem ersten `{{ … }}` stehen.
- **`m365`:** `url` nur relativ zu Microsoft Graph, bei `validate` geprüft; `connection.site` und `connection.drive` gibt
  es wie bei `http.input` nicht.
- **401 und 403 stoppen die Pipeline**, auch mit Fehler-Link: Sie träfen jeden Datensatz, und viele Anfragen mit
  falscher Anmeldung können ein Konto sperren. Dasselbe gilt für ein Token, das sich nicht abrufen lässt.
- **20 Anfragen hintereinander ohne brauchbare Antwort** (keine Antwort, 429 oder 5xx, nach allen Wiederholungen) stoppen
  die Pipeline. Eine Anfrage, die sich mehrere Datensätze teilen, zählt einmal.
- **`Retry-After` gilt für alle Anfragen** des Transforms, denn die API meint den Client, nicht die einzelne Anfrage.
- **Kein `copies`:** Kopien hätten je einen eigenen Zwischenspeicher und eine eigene Grenze je Sekunde und verlören die
  Reihenfolge. `maxConcurrentRequests` ersetzt sie.
- **Kodierter Schrägstrich:** `%2F` in `url` bleibt jetzt auch mit einer Connection erhalten, auch bei `http.request`.

## Nachtrag 2026-12-29 (S101, #934): Mails lesen mit `imap`

Vorab zu S101a ([#934](https://github.com/runnelhq/runnel/issues/934)), damit die neue Laufzeitabhängigkeit vor der
Umsetzung entschieden ist. Die Actions und ihre Felder stehen im angenommenen Entwurf in
[#576](https://github.com/runnelhq/runnel/issues/576#issuecomment-8086849887). Wie bei S90 und MySQL als Nachtrag statt
eigener ADR.

- **Bibliothek** `github.com/emersion/go-imap/v2`, geprüft am 2026-12-29 mit `v2.0.0-beta.10` (Dezember 2026):
  - MIT, reines Go ohne cgo. Neu in der exe sind außerdem `emersion/go-message` und `emersion/go-sasl` (beide MIT); die
    `runnel.exe` für Windows wird um etwa 0,5 MB größer.
  - **Beta:** Version 2 ist laut README noch in Entwicklung, Version 1 seit 2022 ohne neues Release. Runnel nimmt
    Version 2, fest gepinnt. Sie bleibt vollständig hinter einer eigenen Schnittstelle in `internal/actions/mail`, die
    später auch `m365` erfüllt. Kein Typ und keine Meldung der Bibliothek erscheint in Dateien, Outputs oder der
    API. Ein Wechsel ändert so keine Zusage aus ADR 0029.
  - Verworfen ist ein eigener Client: Die Antworten von IMAP sind verschachtelt und je Server verschieden, ein eigener
    Parser wäre die größere Angriffsfläche.
- **Felder** der Connection `imap`:
  - `host`, `port` (leer: 993 bei `tls`, 143 bei `starttls` und `none`) und `timeout` (Verbinden und Anmelden).
  - `tls`: `tls` (Standard), `starttls`, `none`. Bei `smtp` ist `starttls` der Standard; für IMAP empfiehlt RFC 8314
    TLS von Anfang an.
  - `serverName` und `fingerprint` wie bei `ftps`, für Server mit eigenem Zertifikat.
  - `auth`: `basic` (`user`, `password`) oder `oauth2` (`user` ist das Postfach, dazu `tenant`, `clientId`,
    `clientSecret`, `scope`, `tokenUrl`) wie bei `smtp`, mit SASL `XOAUTH2` über `internal/oauth`. `none` gibt es nicht.
- **Lesen verändert das Postfach nie:** Ordner werden nur lesend geöffnet (`EXAMINE`) und Inhalte ohne Markieren geladen
  (`BODY.PEEK`). Erst `mail.mark` und `mail.move` (S101b2) öffnen einen Ordner zum Schreiben.
- **Test der Connection:** anmelden und den Posteingang nur lesend öffnen.
- **Verschlüsselung:** Bietet der Server bei `starttls` kein STARTTLS oder meldet er sich schon vorher als angemeldet
  (`PREAUTH`), bricht Runnel ab. Passwort und Token gehen nie unverschlüsselt an einen anderen Rechner; `tls: none` ist
  nur zum eigenen Rechner erlaubt.
- **Eigene Grenze für Antworten:** Die Bibliothek begrenzt nur die Tiefe verschachtelter Listen. Texte liest sie in der
  Länge, die der Server nennt, vollständig in den Speicher. Runnel zählt deshalb die Bytes an der Verbindung und trennt
  sie, wenn ein Befehl mehr liefert als erlaubt (seit S101a1 und S101a2: Anmeldung 1 MB, Ordner
  8 MB, Suche 16 MB, je 100 Mails 32 MB). `mail.list` prüft höchstens 100 000 Mails; je Mail zählen höchstens 1 000
  Adressen und Teile und 50 Ebenen. Auch ein Abbruch des Laufs und `timeout`
  trennen die Verbindung.
- **Nur IMAP4rev1** (S101b2): Bietet der Server auch IMAP4rev2 an, bleibt Runnel bei IMAP4rev1. Die Bibliothek schreibt
  Ordnernamen sonst als UTF-8, was Dovecot 2.4 erst nach `ENABLE` nimmt; danach liest sie `&` falsch und kennt die
  Antwort auf ein Verschieben (`VANISHED`) nicht. So gehen auch Namen wie `Müller & Söhne`.
- **Anhänge speichern** (S101b1):
  - Der Inhalt wird als Strom in eine temporäre Datei geschrieben, nie ganz in den Speicher. Ist ein Anhang größer als
    `maxSize` oder beschädigt, trennt Runnel die Verbindung, da der Server sonst erst den Rest schickte.
  - `ifExists` bekommt hier den zusätzlichen Wert `rename` (ADR 0025 erlaubt eigene Werte). Die Prüfung auf vorhandene
    Dateien läuft vor dem ersten Speichern; bei `rename` gehört das Suchen eines freien Namens und das Ablegen zusammen,
    damit gleichzeitige Aufrufe im selben Prozess einander nicht überschreiben.
  - Angehängte Mails werden unverändert als `.eml` gespeichert.
- **Markieren und Verschieben** (S101b2):
  - Alle Mails müssen noch da sein, bevor die erste geändert wird. Ein fehlender Zielordner ist ein Fehler.
  - Ohne `MOVE` schickt die Bibliothek Kopieren, Markieren und Löschen in einem Zug: Scheitert das Kopieren, sind die Mails
    trotzdem gelöscht. Runnel macht die Schritte deshalb selbst, jeden erst nach dem Erfolg des vorigen, und löscht mit
    `UID EXPUNGE` nur diese Mails.
  - Kann der Server weder `MOVE` noch `UIDPLUS`, bliebe nur ein einfaches `EXPUNGE`. Das entfernt **alle** zum Löschen
    markierten Mails des Ordners, auch fremde. Runnel prüft beides vorher und bricht mit einer Meldung ab.
- **`m365`** (S101c), dieselben Actions über Microsoft Graph:
  - Das Postfach steht im neuen Feld `mailbox`, auch ein freigegebenes; `user` meint schon das OneDrive und `from` den
    Absender. Fehlt es, meldet `validate` einen Fehler am Schritt. „Test connection“ liest die Zahl der Mails im
    Posteingang, bei `site` oder `user` danach wie bisher die Bibliothek.
  - **IDs:** Jede Anfrage verlangt unveränderliche IDs (`Prefer: IdType="ImmutableId"`). Die `id` bleibt nach dem
    Verschieben gleich und findet die Mail in jedem Ordner des Postfachs, auch im Papierkorb. Eine ID von `imap` lehnt
    `m365` ab und umgekehrt.
  - **Ordner:** `INBOX` ist der Posteingang in jeder Sprache. Alle anderen heißen so, wie Outlook sie zeigt.
  - **Liste:** Graph sortiert und filtert nur nach Eingang und gelesen. Den Rest prüft Runnel wie bei `imap`, auch die
    Anhänge: `hasAttachments` von Graph übergeht ein PDF, das der Absender in den Text gesetzt hat.
  - **Bilder im Text** erkennt Runnel an `isInline` von Graph. Ein Foto, das jemand in den Text einer Mail einfügt, zählt
    deshalb nur mit `inline: true`.
  - **Angehängte Outlook-Elemente** werden immer als `.eml` gespeichert, auch Termine und Kontakte: Die Art nennt Graph
    nur zusammen mit dem ganzen Inhalt.
  - **Links auf Dateien in der Cloud** stehen nicht in `attachments` und werden nicht geladen, das Log nennt sie.
  - **Verschieben:** je Mail eine Anfrage, bei 504 nicht wiederholt; Runnel sieht dann nach, in welchem Ordner die Mail
    liegt.
  - **Rechte:** `Mail.Read` zum Lesen, `Mail.ReadWrite` zum Markieren und Verschieben, wie `Mail.Send` (S93) auf einzelne
    Postfächer beschränkt.
  - Getestet gegen einen nachgebauten Server. Offen bis #565: ein echter Tenant, vor allem Größe der Mail
    (`singleValueExtendedProperties`) und Anhänge in der Liste (`$expand`).
- **Inhalt lesen** (S101d), `mail.read` für `imap` und `m365`:
  - Output ist der Eintrag von `mail.list`, dazu `text` und `html`. `text` ist immer gefüllt, wenn die Mail Text hat: Gibt es
    nur HTML, wandelt Runnel es um (`golang.org/x/net/html`, schon vorhanden). Sonst hinge vom Mailprogramm des Absenders
    ab, ob ein Workflow etwas findet, und bei `m365` immer: Exchange speichert nur eine Fassung, meist HTML.
  - Hat eine Mail mehrere Textteile, etwa vor und nach einem Anhang, stehen sie nacheinander in `text`.
  - **Kodierung:** Es gilt der Zeichensatz aus der Mail. Fehlt er oder ist er unbekannt, gilt UTF-8, bei ungültigem UTF-8
    Windows-1252, ebenso bei `iso-8859-1`.
  - `maxSize` begrenzt den Inhalt ohne Anhänge (Standard 10 MB, höchstens 50 MB, da er im Speicher liegt); mehr ist ein
    Fehler, der Text wird nicht gekürzt.
- **Protokoll:** Der Mitschnitt der Bibliothek (`DebugWriter`) enthält Passwörter und bleibt aus. Betreff und Absender
  stehen höchstens auf Stufe Debug im Log.
- **Tests:** gegen den Testserver aus der Bibliothek (Linux und Windows) und gegen Dovecot im Container (CI, Linux). Ein
  Testserver aus derselben Bibliothek fände gemeinsame Fehler nicht, deshalb beide. Die Änderung am CI-Workflow gehört
  zu S101a.
- **Bedrohungsmodell:** Eintrag mit der Umsetzung.

## Nachtrag 2026-12-29 (S155, #920): Ordner als Server mit `local`

Entwurf angenommen am 2026-12-26 ([#920](https://github.com/runnelhq/runnel/issues/920)). Der Typ `local` macht einen
Ordner zur Gegenstelle für `transfer.*`: Der Workflow bleibt gleich, nur die Connection wechselt, z. B. je Environment
(E57). `file.*` bleibt der normale Weg für lokale Dateien und bekommt weiterhin kein `connection:`.

- **Feld:** nur `path`, relativ zum Projektordner, absolut oder UNC. `/` und relative Pfade der Actions beginnen dort.
- **Kein Weg hinaus:** Runnel greift nur über `os.Root` zu. `..` und Links, die aus dem Ordner führen, sind ein Fehler,
  auch als Zwischenordner. Ein Server würde `/../a` als `/a` lesen; hier ist es ein Fehler, damit ein falscher Pfad
  auffällt. `path` selbst darf ein Link sein.
- **Links nach innen** brauchen ein relatives Ziel. Ein absolutes lehnt `os.Root` immer ab, auch wenn es im Ordner
  liegt.
- **Namen unter Windows:** Gerätenamen (`NUL`, `con.txt`), Datenströme (`datei:strom`) und `\` sind ein Fehler.
- **Fehlender Ordner:** Im Projektordner legt ihn der erste Lauf an, denn Git speichert keine leeren Ordner. Außerhalb ist
  er ein Fehler, auch wenn nur ein Link dorthin führt. „Test connection“ legt nie etwas an.
- **In sich selbst:** Hier liegen beide Seiten auf demselben Rechner. `transfer.upload` und `transfer.download` lehnen
  deshalb einen Ordner ab, dessen Ziel in ihm liegt, wie `file.copy`.
- **Groß- und Kleinschreibung** wie auf dem Rechner: unter Windows gleich, sonst verschieden.
- **`transfer.wait`** verbindet sich neu, wenn der Ordner zeitweise verschwindet, z. B. eine Freigabe.
- **Zeitlimit:** `timeout` beendet eine laufende Übertragung zwischen zwei Blöcken. Einen Zugriff, in dem das
  Betriebssystem auf eine Freigabe wartet, kann Runnel wie bei `file.*` nicht abbrechen.
- **Erlaubt in jedem Environment**, ohne Warnung. Tests von Workflows (ADR 0033) behandeln `transfer.*` mit `local` wie
  jede andere Connection als Wirkung nach außen.
- **Nicht nachgebildet:** Anmeldung, Rechte, Abbrüche und die Eigenheiten der Server. Das steht in der Hilfe des Typs.

## Nachtrag 2026-12-30: `null` in `params`

Ein leerer Wert (`null`) in `params` von `db.query`, `db.execute` und `db.table-input` ist das `NULL` der Datenbank.
Bisher kam er als leerer Text an, obwohl dieselben Bausteine `NULL` beim Lesen als `null` liefern; ein gelesener Wert
änderte sich also beim Zurückschreiben. `null` entsteht z. B. aus `{{ results.kunde.output.first.ort }}`, aus einem nicht
übergebenen Feld einer zusammengesetzten Action oder aus `ort: null` in der Datei.

- Ein leerer Text (`""`) bleibt ein leerer Text, ebenso eine leere Variable `${…}`. Wer für `null` weiter einen leeren
  Text will, schreibt `{{ results.kunde.output.first.ort ?? '' }}`.
- Wie in SQL üblich trifft `ort = @ort` mit `NULL` keine Zeile; dafür ist `ort IS NULL` da.
