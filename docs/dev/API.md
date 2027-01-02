# Server-API (`runnel serve`)

Stand: S38c. Die API ist die einzige Schnittstelle des Editors zum Server und ebenso für Skripte nutzbar
([Konzept, Kap. 10](../KONZEPT.md#10-api-server-modus)); zugesagt sind für Skripte aber nur die
[öffentlichen Endpunkte](#endpunkte) (ADR 0029).

```bash
runnel serve examples/hello            # Projekt im Ordner oder darüber, Port 7300
runnel serve --port 0 .                 # freier Port; die Ausgabe nennt die Adresse
```

**Ohne Projekt (seit R10):** Findet `runnel serve` im Ordner und darüber keine `project.yaml`, startet der Server
trotzdem für den angegebenen Ordner (ohne Argument das aktuelle Verzeichnis; er muss existieren). Bis ein Projekt
angelegt ist, antworten nur `/version`, `/health`, `/metrics`, `/project` und der Editor (Startseite); alle übrigen Endpunkte unter
`/api/v1` antworten `409` mit `{"error": "…", "code": "no_project"}`. Nach `POST /project` – oder sobald eine
`project.yaml` auf anderem Weg entsteht, z. B. mit `runnel init` im Terminal – bedient der Server das Projekt wie nach
einem Start, mit Run-Historie und Triggern, ohne Neustart. Der Windows-Dienst braucht weiterhin ein Projekt.

**Windows-Dienst ohne Editor:** Der Dienst bietet nur `GET /api/v1/version`, `/api/v1/health`, `/api/v1/metrics` und
`/metrics`; alle übrigen Pfade, auch der Editor unter `/`, antworten `404` mit
`{"error": "the editor is off for this service; …", "code": "editor_off"}` (Bedrohungsmodell, B1). Einzige Ausnahme
(seit E37): Ein Browser (`GET` oder `HEAD` auf `/` mit `text/html` in `Accept`) bekommt eine Seite, die das erklärt und
die Befehle zum Bearbeiten (`runnel serve --no-triggers --port …`) und zum Einschalten des Editors nennt; dazu liefert
der Dienst die statischen Dateien dieser Seite unter `/assets/` und `/favicon.svg` (Teil des Editor-Builds, ohne Daten
des Projekts). Den Editor im Dienst schaltet `runnel service install --editor` ein. Zum Bearbeiten neben dem Dienst
gibt es `runnel serve --no-triggers`: Der Server lädt und zeigt die Trigger (`GET /triggers` mit `"off": true`, ohne
`next`, `http` fehlt), startet aber keine Läufe und öffnet keinen Listener.

Außerhalb von `/api/v1` liefert der Server den eingebetteten Editor aus ([EDITOR.md](EDITOR.md)); einzige Ausnahme ist
`GET /metrics` (seit S43b, gleich `/api/v1/metrics`, siehe [Metriken](#metriken-metrics)).

## Grundsätze

| Thema | Regel |
|---|---|
| Adresse | nur `127.0.0.1` (Netzwerkbetrieb des Editors mit Zugangsschlüssel und TLS folgt mit S40b; HTTP-Trigger haben seit S38a/S40a einen eigenen Listener, siehe unten) |
| Präfix | alle Endpunkte unter `/api/v1` |
| Format | JSON (UTF-8, eingerückt); Dateiinhalte als Rohdaten |
| Fehler | Statuscode und `{"error": "…"}` mit englischer, verständlicher Meldung; manche Fehler tragen zusätzlich einen festen `code` (seit R10: `no_project`, `project_exists`, `not_empty`, `invalid_name`; seit S39g1 für Secrets `secrets_read_only`, `not_local`, `secret_key`, `other_key`). Unerwartete Fehler antworten `500` mit der allgemeinen Meldung `internal error; the details are in the server log`; Pfade und Meldungen des Systems stehen nur im Server-Log, mit Methode und Pfad der Anfrage. Ist die Platte beim Speichern voll, antwortet der Server `507`, bei fehlenden Rechten oder einer belegten Datei `403`, beides mit eigener Meldung. Kleine JSON-Anfragen (`POST /folders`, `POST /rename`, `POST /templates/{id}`) über 64 KiB antworten `413` |
| Schutz | Anfragen müssen an `localhost`, `127.0.0.1` oder `[::1]` gerichtet sein (`Host`-Header, Schutz vor DNS-Rebinding); ein `Origin`-Header muss zum Server passen (Schutz vor Anfragen fremder Webseiten). Sonst `403` |
| Werte | Wertemengen in Antworten sind **offen**: neue Werte dürfen in jeder Minor-Version dazukommen (z. B. `trigger`, `status` einer Action, `reason`, Namen der Prüfungen in `/health`); Leser behandeln einen unbekannten Wert als „anderer“ und brechen nicht ab. **Geschlossen** (ein neuer Wert nur mit einer Major-Version) sind nur der `status` eines Laufs und der Status von `/health` und seinen Prüfungen ([ADR 0029](../adr/0029-stabilitaet-versionen.md), Nachtrag „Unbekannte Werte in Ausgaben“) |
| Pfade | relativ zum Projektordner, Trenner `/`; versteckte Einträge (`.git`, `.env` …), `..`, `\`, `:` und unter Windows unzulässige oder reservierte Namen (`CON`, `NUL`, `COM1` …) werden mit `400` abgelehnt. Symbolische Links aus dem Projekt heraus sind nicht erreichbar |

## Endpunkte

**Öffentlich und intern** ([ADR 0029](../adr/0029-stabilitaet-versionen.md), Abschnitt 5): Die Spalte „API“ nennt für
jeden Endpunkt, ob er zugesagt ist. **Öffentliche** Endpunkte (`version`, `health`, `metrics`, `catalog`, `expressions` und die
Läufe unter `/runs`) ändern sich ab `v1.0.0` nur additiv (neue Schlüssel, neue Filter); Leser müssen unbekannte
Schlüssel ignorieren. **Interne** Endpunkte dienen dem eingebetteten Editor, der immer zur Version des Servers passt,
und dürfen sich in jeder Version ändern; Skripte sollten sie nicht nutzen. Ein interner Endpunkt wird öffentlich nur
durch einen Nachtrag zu ADR 0029. Die Prüfungen von Host und Origin gelten für beide gleich: „öffentlich“ heißt
zugesagt, nicht im Netz erreichbar.

| Methode | Pfad | API | Ergebnis |
|---|---|---|---|
| GET | `/version` | **öffentlich** | `{"version", "commit", "date", "goVersion", "os", "arch"}` wie `runnel version --json`, dort dazu `formats` |
| GET | `/health` | **öffentlich** | Zustand für Monitoring (S43a): `200` bei `ok` und `degraded`, `503` bei `fail`, siehe [Zustand](#zustand-health) |
| GET | `/metrics` | **öffentlich** | Metriken im Textformat von Prometheus (S43b), auch unter `/metrics` ohne Präfix, siehe [Metriken](#metriken-metrics) |
| GET | `/project` | intern | Ob der Ordner des Servers ein Projekt hat (R10): `{"exists": true, "dir": "C:\\…\\hello", "name": "hello", "empty": false}`; ohne Projekt `{"exists": false, "dir", "defaultName": "my-flows", "empty": true}` – `defaultName` ist der Name, den `runnel init` vergäbe, `empty`, ob der Ordner außer `.git` nichts enthält |
| POST | `/project` | intern | Projekt im Ordner des Servers anlegen wie `runnel init` (R10): Body `{"name": "flows", "force": false}`, beides optional (ohne `name` der Vorschlag aus dem Ordner; `force` ergänzt einen nicht leeren Ordner, vorhandene Dateien bleiben). Einen Pfad nimmt der Endpunkt nicht an. `201` + `{"name", "dir", "created": ["project.yaml", …, "pipelines/"], "skipped": […]}`; danach bedient der Server das Projekt. `400` ungültiger Name (`invalid_name`) oder Body, `409` Projekt schon da (`project_exists`) oder Ordner nicht leer ohne `force` (`not_empty`), `413` Body über 4 KiB, `503` beim Beenden |
| GET | `/projects/current` | intern | `{"name": "hello", "dir": "C:\\…\\hello", "environments": ["dev", "prod"], "defaultEnvironment": "dev", "history": {"keepDays": 30, "maxRuns": 10000}}`; `history` ist die Aufbewahrung der Run-Historie mit den Standardwerten (seit S26e1); `defaultEnvironment` ist auf einem Server mit `--environment` dessen Environment (seit S84), das auch Läufe über `POST /runs` und die Vorschau ohne `environment` bekommen; `onError` der Name des Fehler-Workflows aus `settings.onError` (seit ADR 0032 ein Name statt eines Pfads; fehlt, wenn keiner gesetzt ist; seit S72b); `defaultJoin` aus `settings.defaultJoin` (fehlt, wenn keiner gesetzt ist; seit E26) |
| GET | `/projects/current/tree` | intern | Dateibaum: `{name, path, type: "dir"\|"file", kind, size, children, unreadable}` (`unreadable: true` bei einem Ordner, dessen Inhalt nicht lesbar ist); Ordner vor Dateien, alphabetisch; `kind`: `workflow`, `pipeline`, `project`, `environment`, `trigger` (seit E10), `connection`, `plugin` (seit S52b1), `action` (zusammengesetzte Actions, seit S127b2), `test` (Testdateien `<name>.test.yaml`, seit S117c; vorher `other`); seit ADR 0032 erkennt der Server Bausteine in jedem Ordner an der Endung (`<name>.workflow.yaml`, `.pipeline.yaml`, `.environment.yaml`, `.trigger.yaml`, `.connection.yaml`, `.plugin.yaml`, `.action.yaml`), `project` nur `project.yaml` im Projektordner; `binary` (Programme, Bibliotheken, Archive, Datenbanken, Office-Dateien, z. B. `.exe`, `.dll`, `.zip`, `.db`, `.xlsx`, `.pdf`; öffnet der Editor nicht), `document` (`*.md`), `image` (`*.png`, `*.jpg`, `*.jpeg`, `*.gif`, `*.webp`; beide seit E17; `*.svg` seit R8), `other`; versteckte Einträge und symbolische Links fehlen |
| GET | `/files/{path}` | intern | Inhalt der Datei, Header `ETag`; `415` für Binärdateien: `kind: binary` oder – außer bei Bildern – binärer Inhalt in den ersten 8 KiB (seit R8): Nullbytes oder Bytes, die weder gültiges UTF-8 noch Text in Windows-1252 sind (Steuerzeichen außer Tab, Zeilenumbruch und Seitenvorschub, in Windows-1252 nicht belegte Bytes); ein an der Grenze von 8 KiB abgeschnittenes UTF-8-Zeichen zählt nicht, UTF-16 mit BOM und leere Dateien sind Text. Am Status `415` erkennt der Editor Binärdateien und zeigt den Hinweis statt des Texts, `422` für Dateien über 10 MiB (sie werden nicht gelesen); Bilder (siehe `kind: image`) mit ihrem Typ (`image/png` …, `image/svg+xml`), damit Dokumente und die Bildansicht sie zeigen können. Dateien des Projekts sind Daten, keine Seiten des Editors: `X-Content-Type-Options: nosniff` und `Content-Security-Policy: default-src 'none'; …; sandbox` (seit E17), direkt im Browser geöffnet führt etwa eine SVG- oder HTML-Datei keine Skripte aus; der Editor zeigt SVG nur als `<img>` (R8), das ebenfalls keine Skripte ausführt |
| PUT | `/files/{path}` | intern | Datei speichern (Body = Inhalt, max. 10 MiB); Antwort `{path, etag}` und Header `ETag` |
| DELETE | `/files/{path}` | intern | Datei löschen, `204`; `project.yaml` nicht (`409`: ohne sie findet `runnel serve` das Projekt nicht mehr) |
| POST | `/folders` | intern | Ordner anlegen (E11): `{"path": "data/archive"}` → `201`; fehlende Elternordner entstehen mit, `409`, wenn es ihn schon gibt |
| DELETE | `/folders/{path}` | intern | leeren Ordner löschen (E11): `204`; `409`, wenn er Dateien enthält (auch versteckte), `400` für eine Datei |
| POST | `/rename` | intern | Datei oder Ordner umbenennen oder verschieben (E11, E12): `{"from": "pipelines/count.pipeline.yaml", "to": "shared/count.pipeline.yaml", "references": [{"file": "workflows/main.workflow.yaml", "line": 6}]}` → `{path, updated, notUpdated}`; `409`, wenn der neue Name vergeben ist (nur die Schreibweise zu ändern ist erlaubt), `400` für einen Ordner in sich selbst, `409` für `project.yaml`. `references` (aus `/references`, Datei und Zeile) werden auf den neuen **Namen** geändert (seit ADR 0032: der Dateiname ohne Endung) – nur der Name hinter dem Feld in dieser Zeile, die Datei wird gespeichert. Verweise, deren Name gleich bleibt (die Datei kommt nur in einen anderen Ordner), bleiben unverändert: Verschieben ändert keine Verweise. `updated` nennt die geänderten Dateien (am neuen Ort, falls sie mit verschoben wurden), `notUpdated` Verweise mit Grund (z. B. Datei inzwischen geändert, keine UTF-8-Datei). Ohne `references` bleiben Verweise unverändert |
| GET | `/references/{path}` | intern | gespeicherte Stellen, die über den Namen auf einen Workflow, eine Pipeline, eine Connection oder eine zusammengesetzte Action verweisen, bzw. auf solche Dateien in einem Ordner (E11 vor dem Löschen, E12 vor dem Umbenennen; seit ADR 0032 über Namen; auch Mappings und Executors in Pipelines und die Testdateien, `what`: `test`): `{"references": [{"file": "triggers/hourly.trigger.yaml", "what": "trigger", "field": "workflow", "target": "workflows/main.workflow.yaml", "value": "main", "line": 4}, {"file": "workflows/nightly.workflow.yaml", "what": "action sub (core.run-workflow)", "field": "workflow", …}, {"file": "project.yaml", "what": "error workflow", "field": "onError", …}]}` – `field` ist `workflow` oder `pipeline` (Trigger, `core.run-workflow`, `core.run-pipeline`), `onError` (`settings.onError` in `project.yaml`, Workflows und Pipelines), `connection` oder `type` (seit E44b2b2: ein Schritt eines Workflows oder einer anderen zusammengesetzten Action mit `type: project.<name>`, `what` ist dann `action <id>` und `value` der ganze Typ, z. B. `project.archive-day`; `/rename` ändert ihn in `project.<neuer name>`); `what` ist sonst `trigger`, `error workflow` oder `action <id> (<typ>)` bzw. `transform <id> (<typ>)`; `value` ist der Name wie geschrieben, `target` die Datei, auf die er verweist. Namen mit `${…}` oder `{{ … }}` werden nicht erkannt |
| GET | `/search` | intern | Text in den Dateien des Projekts suchen (E28a, Mockup `design/mockups/e28-search.html`): `?q=INBOX&case=1&word=1&regex=1&files=workflows/**,!data/` – `case`, `word` und `regex` schalten Groß/klein, ganzes Wort und regulären Ausdruck (RE2) ein; `files` sind Muster mit Komma (`*`, `?`, `**`; ohne `/` für jeden Namen im Pfad, z. B. `*.yaml` oder `data`; `!` schließt aus; ohne Unterschied von Groß und Klein). Antwort `{"files": [{"path": "workflows/import.workflow.yaml", "matches": 2, "lines": [{"line": 13, "text": "      path: ${INBOX}/orders.csv", "ranges": [[12, 20]]}]}], "matches": 2, "searched": 14, "truncated": false}` – Positionen in UTF-16 wie im Browser; lange Zeilen gekürzt (`offset` = Anfang von `text` in der Zeile). Gesucht wird in Textdateien (UTF-8, UTF-16 mit BOM, Windows-1252) bis 1 MB, ohne versteckte Ordner und Binärdateien; höchstens 1.000 Treffer in 200 Dateien und 5 s, dann `truncated: true`. `400` mit Grund bei leerem oder zu langem Text, ungültigem regulären Ausdruck oder Muster; `429`, wenn schon 4 Suchen laufen |
| GET | `/variables` | intern | Variablen des Projekts für die Liste „Variables“ (E18a): `{"environments": [...], "defaultEnvironment": "dev", "variables": [{"name", "project": {"value","file","line"} \| null, "environments": {"<env>": {"value","file","line"}}, "uses": [{"file","line","column","parameter"}]}], "truncated"}`. Gesucht wird in allen YAML-Dateien des Projekts (ohne versteckte Ordner, höchstens 5000 Dateien zu je 1 MiB); `${env:…}` und Secrets zählen nicht. `parameter` heißt: Die Datei deklariert einen gleichnamigen Parameter |
| GET | `/schemas/{kind}` | intern | JSON Schema einer Dateiart (`project`, `environment`, `trigger`, `connection`, `plugin`, `test`; S58, S49a, S117c) wie `runnel schema <kind>`: Felder mit Typ, Beschreibung, erlaubten Werten und Standardwerten, Namen wie in den YAML-Dateien; unbekannte Art: `404`. Bei `connection` zusätzlich die Connection-Typen als `enum` von `type` und unter `with` je Typ das Schema seiner Felder (`x-runnel-variants`: `{"<typ>": Schema}`) für Vervollständigung und Reference; bei `trigger` ebenso unter `with` die Felder je Trigger-Typ mit ihren Pflichtfeldern und Beschreibungen nur für diesen Typ (seit E20a) |
| POST | `/connections/{name}/test` | intern | Connection testen (S39c1, ADR 0022 Abschnitt 8): Body `{"environment": "prod"}` (leer: Standard-Environment); Antwort `{"ok", "message", "environment", "durationMs"}`, auch bei Fehlschlag `200` mit `ok: false`; Meldungen ohne Secrets. `404` unbekannte oder fehlerhafte Connection, `400` unbekanntes Environment, `409` Test läuft schon; höchstens 15 s |
| POST | `/forms/edit` | intern | Connection-, Trigger- oder Environment-Datei bzw. `project.yaml` für das Formular lesen und ein Feld setzen (S39c2a; Trigger seit E20a, Environments und `project.yaml` seit E20b; vorher `/connections/edit`): `{"path", "content", "set": {"field", "value", "map"}}`. Felder: Connections `description`, `type`, `with.<name>`; Trigger zusätzlich `workflow` bzw. `pipeline` (Name; setzt man eines, entfernt das Formular das andere und ein altes `target`; seit ADR 0032, `target` lässt sich nicht mehr setzen), `environment`, `enabled`, `params.<NAME>` und die Felder der Signatur `with.auth.hmac.<feld>` und `with.auth.hmac.timestamp.<feld>` (seit E24a; nur die Felder aus `hmac`, nichts tiefer) sowie `with.retry.<feld>` eines `mail`-Triggers (seit S102b; `with.after: read` entfernt `with.moveTo`); Environments `description`, `variables.<NAME>`, `secretStore`, `secrets.<NAME>`; `name` setzt das Formular bei Connections, Triggern und Environments nicht (der Name ist der Dateiname, ADR 0032); `project.yaml` zusätzlich `name`, `defaultEnvironment`, `settings.<name>` (seit R5b auch `settings.defaultJoin`, vorher `workflow.defaultJoin`). `value: null` entfernt das Feld (nicht bei `type`, `workflow` und `pipeline`), `map` setzt eine Zuordnung (z. B. `with.headers`, `with.auth`); ein Wert in `map` darf selbst eine Liste von `{"key", "value"}` sein (Zuordnung in der Zuordnung, z. B. `with.auth` → `hmac` → `secret`; seit E24a). Antwort `{"content", "connection": {"name", "type", "description", "with"}}` bzw. `{"content", "trigger": {"name", "type", "description", "workflow"\|"pipeline", "environment", "enabled", "params", "with", "schedule": {"text", "next": [RFC 3339 …]}}, "removed": ["schedule", …]}` bzw. `{"content", "environment"|"project": {"name", "description", "defaultEnvironment", "variables", "secretStore", "secrets": ["name", …], "settings"}}` – `secrets` nur mit Namen, nie mit Werten; `schedule` bei `cron` mit gültigem Zeitplan (in Worten, leer wenn nicht eindeutig sagbar, und die nächsten drei Zeitpunkte in der Zeitzone des Triggers), `removed` die Felder unter `with:`, die ein neuer Typ entfernt hat; ohne `connection`/`trigger`, wenn der Text nicht lesbar ist. Nur die betroffenen Zeilen ändern sich; gespeichert wird nicht. `400` bei anderen Dateien oder Feldern |
| POST | `/forms/insert` | intern | Feld aus der Reference (E18b) in den Text einer Connection-, Trigger-, Environment- oder Testdatei bzw. `project.yaml` einfügen: `{"path", "content", "field": {"parent", "key", "text", "block"}}`. `parent` ist leer oder ein Pfad wie `with.auth.hmac` (fehlende Ebenen entstehen mit), `text` der Wert, wie er in YAML steht (eine Zeile, auch leer), `block` `map` oder `list` statt eines Werts. Antwort `{"content", "line", "from", "to"}` mit dem Teil, den der Editor markiert (Zeile ab 1, Spalten ab 0); ein vorhandenes Feld bleibt, `line` ist dann seine Zeile. Gespeichert wird nicht. `400` bei anderen Dateien, nicht lesbarem Text und Blöcken in einer Klammer `{ … }` über mehrere Zeilen |
| GET | `/secrets` | intern | Secrets des Projekts für Secret-Felder und die Übersicht in `project.yaml` (S39c1, S39g1): `{"environments": [...], "secrets": [{"name", "store", "uses": [{"file","line","column","neededBy"}], "environments": {"<env>": {"store", "state", "updated"}}}], "available": [...], "truncated", "local": {"store", "readOnly", "error", "unused": [{"name", "updated"}]}}`; `state` ist `set`, `missing` oder `unavailable` (Quelle nicht lesbar, z. B. unbekannt oder beschädigt); `updated` (RFC 3339) nur bei gesetzten Werten aus `local`; ohne Environments unter `""`; `neededBy` nennt bei fehlenden Werten aus `local` die Workflows und Pipelines, deren Lauf die Datei erreicht (Connections der Schritte, aufgerufene Workflows, Pipelines und zusammengesetzte Actions; feste Namen und Connections aus Variablen von Projekt und Environments). `available` nennt in derselben Form (ohne `uses`) die Secrets, die unter `secrets:` eines Environments oder von `project.yaml` oder im lokalen Store gesetzt sind, die aber noch keine Datei als `${secret:NAME}` nennt; der Editor bietet sie zur Auswahl an. `local` beschreibt den lokalen Store, den der Server liest und schreibt: `store` ist `user` (Store des Benutzers, unter dem der Server läuft; seit S39d1) oder `service` (beim Windows-Dienst dessen Store, seit S39d2), `readOnly` nennt, warum der Editor keine Werte setzen oder löschen darf (`service`; ab S40b auch im Netzbetrieb), `error` warum der Store nicht lesbar ist (ohne Pfade; Einzelheiten einmal im Server-Log), `unused` die Werte im Store, die keine Datei des Projekts aus `local` liest (leer, wenn der Store nicht lesbar ist oder `truncated`). Nie Werte |
| PUT | `/secrets/{name}` | intern | Wert eines Secrets im lokalen Store des Projekts setzen oder ersetzen (S39g1): `{"value": "…", "environment": "prod", "store": "local"}`; `environment` wählt die Standardquelle des Environments (leer: die des Projekts), `store` ist die Quelle aus der Referenz (`${secret:local/NAME}`) und hat Vorrang. Der Editor schreibt nur in `local` (ADR 0022). `200` + `{"name", "store": "local", "updated"}`. `400` ungültiger Name, leerer Wert, unbekanntes Feld oder Environment; `403` beim Windows-Dienst (`secrets_read_only`: Werte setzt ein Administrator mit `runnel secret set NAME --service`); `409` andere Quelle als `local` (`not_local`, mit Hinweis für `env` und `inline`) oder Werte mit einem anderen Schlüssel gespeichert (`other_key`); `413` Wert über 1 MB bzw. Body über 2 MiB; `422` `project.yaml` fehlerhaft; `503` ohne oder mit ungültigem `RUNNEL_MASTER_KEY` (`secret_key`, Meldung des Stores mit „then restart runnel serve“). Der Wert erscheint nie in Antwort oder Log; das Server-Log nennt nur den Namen |
| DELETE | `/secrets/{name}` | intern | Wert eines Secrets aus dem lokalen Store des Projekts löschen (S39g1). `204`; `400` ungültiger Name, `403` beim Windows-Dienst (`secrets_read_only`), `404` nicht gesetzt |
| GET | `/connections` | intern | Connections des Projekts für die Auswahl von `connection:` im Panel: `{"connections": [{"name", "type", "file"}]}`, nach Namen sortiert; fehlerhafte Dateien fehlen |
| GET | `/catalog` | **öffentlich** | `{"actions": [Descriptor …], "transforms": [Descriptor …]}` ([ADR 0014](../adr/0014-action-descriptor-schema.md)); `kind` ist `action` bzw. `transform`; Typen von Plugins mit `plugin` (Name) und ohne passende Kategorie mit leerer `category`; zusammengesetzte Actions des Projekts als `project.<name>` mit dem Descriptor aus ihrem Kopf (seit S127b2, ADR 0034), interne (`internal: true`) mit `"internal": true` – nicht für die Palette (seit S136); zusammengesetzte Actions freigegebener Plugins als `<namespace>.<name>` mit `file`, der Datei relativ zum Projektordner (seit S129c); seit E15b mit `outputs`, `records`, `errors` und `limits`, wo beschrieben; abgekündigte Felder im Schema mit `deprecated: true` und `x-runnel-replacement` (seit R4, ADR 0029); seit S117a1 `"external": true` bei Typen, die nach außen wirken (Dateien, Netz, Datenbanken, Programme; Typen von Plugins ohne `external: false` und zusammengesetzte Actions), und `"fileSource": true` bei Quellen aus einer Datei mit dem Feld `path` (Tests, ADR 0033). seit E15g mit `connectionTypes` (Connection-Typen mit `type`, `label`, `description`, `schema`, `example`, `errors`, `test`, seit S92 `category` (`database`, `network`) und `icon` (Zeichen im Editor: `database`, `database-file`, `globe`, `mail`, `server`) für die eingebauten Typen, seit E49 dazu `group` (`files`, `databases`, `web`; Gruppe in „New → Connection“) und `note` (wenige Worte neben dem Label, fehlt bei `postgres`), auch die der freigegebenen Plugins mit `plugin` und ohne `example` und `errors`; für die Hilfe des Editors). `runnel catalog --json` gibt dieselben Schlüssel für die eingebauten Typen aus, dazu `version` (E15a; `connectionTypes` seit E15e mit `example`, `errors` und `test`) |
| GET | `/expressions` | **öffentlich** | Referenz für den Ausdruckseditor (S35): `{"roots": [Doc …], "functions": [Doc …], "variables": [{name, value, source} …]}`; `Doc` = `{name, signature?, type, description, example?, group?, fields?}` aus `internal/expr/docs.go`; `variables` aus `project.yaml` und dem Standard-Environment (Wert wie in der Datei, `source` z. B. `environments/dev.environment.yaml`). Ist das Projekt fehlerhaft, fehlen nur die Variablen. `runnel catalog --expressions --json` gibt `roots` und `functions` ohne Server aus, mit `version` statt `variables` (E15a) |
| POST | `/expressions/eval` | intern | Ausdruck ausprobieren (E25a): Wert, Typ, Teile und Fehler mit dem Kontext eines Felds im letzten Lauf des Editors oder mit Daten des Editors, siehe [Ausdrücke ausprobieren](#ausdrücke-ausprobieren-expressionseval) |
| POST | `/validate` | intern | Workflow, Pipeline, zusammengesetzte Action oder andere Datei des Projekts prüfen, siehe unten |
| POST | `/workflows/edit` | intern | Änderung vom Canvas auf den Text anwenden (nicht speichern), siehe unten |
| POST | `/pipelines/edit` | intern | dasselbe für Pipelines (S25a), siehe unten |
| POST | `/actions/edit` | intern | dasselbe für zusammengesetzte Actions (E44b1), siehe unten |
| POST | `/copy` | intern | Actions oder Transforms als YAML-Text für die Zwischenablage kopieren (E16), siehe unten |
| POST | `/extract` | intern | Auswahl eines Workflows als Baustein speichern (E45): Vorschau beider Dateien oder Speichern, siehe unten |
| POST | `/pipelines/fields` | intern | Felder eines Eingabe-Transforms ermitteln (S46), siehe unten |
| GET | `/pipelines/callers` | intern | Mappings und Executors, die eine Pipeline aufrufen, mit ihren Feldern (S56c3, S25c2), siehe [Aufrufer einer Pipeline](#aufrufer-einer-pipeline-pipelinescallers) |
| POST | `/preview` | intern | Datenvorschau einer Pipeline bis zu einem Transform (S44), siehe unten |
| POST | `/tests/run` | intern | Testdatei ausführen wie `runnel test`, auf Wunsch mit der Änderung von `--update` ohne Schreiben (E46b1), siehe unten |
| POST | `/runs` | **öffentlich** | Lauf starten, siehe unten |
| GET | `/runs` | **öffentlich** | `{"runs": [Run …]}`, neueste zuerst: laufende und kürzlich beendete aus dem Speicher, dazu die aus der Run-Historie (seit S26a). Filter (S26b): `status`, `path` (Datei im Projekt), `trigger` (z. B. `cron:nightly`, `cli` für `runnel run`, `error` für Fehler-Workflows, `editor` für Läufe ohne Trigger – aus dem Editor oder mit `POST /runs`, seit S26e1), `parent` (Lauf-ID: die Läufe, die zu diesem gehören, z. B. der Fehler-Lauf eines fehlgeschlagenen Laufs; seit S72b), `before` (Lauf-ID: ältere Läufe, nächste Seite), `limit` (Standard 200, höchstens 1.000; sonst `400`) |
| GET | `/runs/{id}` | **öffentlich** | Lauf mit `actions` (Status je Knoten) und `log`, auch aus der Run-Historie; `500`, wenn sie nicht lesbar ist (Details im Server-Log) |
| POST | `/runs/{id}/cancel` | **öffentlich** | Lauf abbrechen: `202`; bereits beendet `409` |
| GET | `/runs/{id}/steps` | intern | Schritte mit Daten im letzten im Editor gestarteten Lauf (E23a), siehe [Daten je Schritt](#daten-je-schritt-runsidsteps) |
| GET | `/runs/{id}/steps/{action}` | intern | Ein- und Ausgabe einer Action in diesem Lauf (E23a), siehe [Daten je Schritt](#daten-je-schritt-runsidsteps) |
| GET | `/runs/{id}/links` | intern | Ergebnis der Links in diesem Lauf (E23d1), siehe [Ergebnis der Links](#ergebnis-der-links-runsidlinks) |
| GET | `/state` | intern | Zustand zwischen Läufen (ADR 0036; seit S104c2): `{"values": [{"environment", "key", "type", "text", "truncated", "updated", "rev", "runId", "path"}]}` nach Environment und Schlüssel, ohne Environment unter `""`; `text` ist der Wert als Text (Zahlen ohne Verlust), in der Liste höchstens 200 Zeichen (`truncated`); `rev` ändert sich mit jeder Änderung; ohne `runId` und `path` wurde der Wert von Hand geändert. Es ist der Zustand im Ordner der Run-Historie dieses Servers (`--history-dir`). Seit S165 dazu `"keys": [{"key", "type", "uses": [{"path", "step", "set", "computed"}], "hint", "suggestion"}]`: alle gespeicherten und in den gespeicherten Dateien fest genannten Schlüssel mit den Schritten, die sie lesen oder setzen (`set`), auch in zusammengesetzten Actions des Projekts. `computed`: Der Schlüssel des Schritts enthält `${…}` oder `{{ … }}` und passt. `hint` ist `set-twice` (mehrere Dateien setzen ihn mit festem Namen) oder `never-set` (gelesen, nie gesetzt und ohne Wert; `suggestion` nennt einen ähnlichen, der gesetzt wird). `"used"`: Ein Schritt nutzt den Zustand |
| GET | `/state/{key}?environment=` | intern | Ein Wert mit ganzem `text` (S104c2); `400` ungültiger Schlüssel, `404` kein Wert |
| PUT | `/state/{key}?environment=` | intern | Wert ändern, der Typ bleibt (S104c2): `{"text": "…", "rev": 5}`; `200` + Wert. `400` passt nicht zum Typ, über 64 KB oder unbekanntes Feld; `404` kein Wert (neue Werte legt nur `runnel state set` an); `409` (`state_changed`), wenn `rev` nicht mehr stimmt; `413` Body über 512 KiB. Das Server-Log nennt Schlüssel und Environment, nicht den Wert |
| DELETE | `/state/{key}?environment=&rev=` | intern | Wert löschen (S104c2). `204`; `400` ungültiger Schlüssel oder `rev` fehlt, `404` kein Wert, `409` (`state_changed`) wie bei `PUT` |
| GET | `/events` | intern | Live-Ereignisse (Server-Sent Events), siehe unten |
| GET | `/templates` | intern | Vorlagen aus dem Katalog (E32a1, [ADR 0030](../adr/0030-vorlagen-katalog.md)), siehe [Vorlagen](#vorlagen-templates) |
| GET | `/templates/{id}` | intern | Dateien, Rezept und Variablen einer Vorlage, siehe [Vorlagen](#vorlagen-templates) |
| POST | `/templates/{id}` | intern | Vorlage mit einem Namen im Projekt anlegen (E32a2), siehe [Vorlagen](#vorlagen-templates) |
| GET | `/plugins` | intern | Plugins des Projekts (S52a), siehe [Plugins](#plugins) |
| POST | `/plugins/{name}/trust` | intern | Plugin für das Konto des Servers freigeben, siehe unten |
| POST | `/plugins/{name}/untrust` | intern | Freigabe zurücknehmen, siehe unten |
| POST | `/plugins/{name}/reload` | intern | Plugin erneut prüfen und starten (`describe`), siehe unten |
| GET | `/triggers` | intern | Trigger des Projekts (S37, S38): `{"triggers": [{name, file, type, workflow, pipeline, target, schedule, timezone, enabled, next, last} …], "problems": [Problem …]}`. `name` ist der Dateiname ohne `.trigger.yaml`; `workflow` bzw. `pipeline` ist der Name dessen, was der Trigger startet, `target` die Datei dazu relativ zum Projekt (`""`, wenn der Name nicht gefunden wurde; seit ADR 0032). `schedule` ist der Cron-Ausdruck, `every 15m` (`interval`), `new *.csv in inbox` (`file`) oder `POST /hooks/import` (`http`, seit S38a) oder `after workflow import (succeeded)` (`after`, seit S74a; [ADR 0035](../adr/0035-trigger-nach-lauf.md)) oder `new mails in INBOX (invoices)` (`mail`, seit S102a; [ADR 0037](../adr/0037-trigger-neue-mails.md)); `http` ist die Adresse des Listeners der HTTP-Trigger, sobald er offen ist; `timezone` nur bei `cron`. `next` ist der nächste Zeitpunkt, bei `file` und `mail` die nächste Abfrage des Ordners (fehlt bei deaktivierten Triggern), `last` das Ergebnis des letzten fälligen Zeitpunkts seit dem Start des Servers (`{time, runId}`, `{time, skipped: true}` bei `overlap: skip` oder `{time, error}`, bei `file` zusätzlich `files` mit den absoluten Pfaden, beim Nachholen beim Start (S37b) zusätzlich `catchUp` mit dem verpassten Zeitpunkt; ein nicht lesbarer Ordner oder ein Postfach, das nicht erreichbar ist, steht als `error`); `problems` sind Fehler in Trigger-Dateien (Format wie `/validate`), solche Trigger sind nicht aktiv; `"off": true` (seit E37), wenn der Server mit `--no-triggers` läuft: Er lädt die Trigger, startet aber keine Läufe; `environment` (seit S84) ist das Environment des Servers (`--environment`, [ADR 0031](../adr/0031-environment-des-servers.md)), dann trägt jeder Trigger eines anderen Environments `inactive` mit dem Grund, z. B. `"for environment test; this server runs prod"`: geladen, aber ohne `next`, ohne Route und ohne Läufe. Trigger vom Typ `after` haben kein `next`; `last` ist der letzte Start nach einem Lauf (seit S74b) mit `parent`, dem auslösenden Lauf (seit S74d), bei einer zu langen Kette `{time, error}` mit der Kette; `after` (seit S74d) nennt den Lauf, auf den der Trigger wartet: `{"workflow": "import", "status": ["succeeded"]}` bzw. `pipeline` (für die Kette im Editor). Ohne `--environment` stehen HTTP-Trigger verschiedener Environments mit derselben Route unter `problems` (der spätere fehlt) |
| GET | `/services` | intern | Windows-Dienste, die das Projekt ausführen (seit S161), nur zum Anzeigen: `{"supported": true, "services": [{name, state, start, account, environment, port, log, startCommand, stopCommand} …]}`. `supported` ist `false` auf Systemen ohne Windows-Dienste. `state` ist `running`, `stopped`, `starting`, `stopping` oder `paused`, `start` ist `auto`, `delayed`, `manual` oder `disabled`. Dienste anderer Projekte fehlen. Gibt es keinen Dienst, nennt `setup` die Vorschläge zum Einrichten (S164): `{dir, name, port, listenerPort, environment, httpTriggers}`. Name und Ports hat noch kein Runnel-Dienst, `environment` ist das des Servers, `httpTriggers` sagt, ob das Projekt HTTP-Trigger hat; den Befehl baut der Editor. `triggers` warnt: `"none"`, wenn die Dienste gestoppt und die Trigger hier aus sind, `"twice"`, wenn ein Dienst und dieser Server dieselben Trigger starten (nicht bei verschiedenen Environments und nur, wenn das Projekt aktive Trigger hat). Starten und Stoppen kann der Server nicht |

## Zustand (`/health`)

Für Monitoring-Werkzeuge auf demselben Rechner (PRTG, Zabbix, Checkmk) und `runnel health` (S43a). Es gelten dieselben
Regeln wie für die übrige API: nur `127.0.0.1`, `Host` muss lokal sein, ein `Origin` muss passen. Ein Token gibt es
nicht – die API hat keins –, deshalb genügt ein einfaches `curl -s http://127.0.0.1:7300/api/v1/health` (curl sendet
`Host: 127.0.0.1:7300` und kein `Origin`). Über den Listener der HTTP-Trigger ist der Endpunkt nicht erreichbar.

Die Antwort entsteht aus dem Speicher und wenigen Aufrufen des Dateisystems (Größe der Historie, freier Platz), ohne
Abfragen an die Datenbank; `Cache-Control: no-store`. Statuscode `200` bei `ok` und `degraded`, `503` bei `fail`
(geschlossene Wertemenge für `status` und den Status jeder Prüfung; neue Prüfungen dürfen dazukommen):

```json
{
  "status": "degraded",
  "version": "v0.2.0",
  "uptimeSeconds": 7384,
  "startedAt": "2026-11-26T08:00:00+01:00",
  "project": {"name": "hello", "dir": "D:\\flows\\hello"},
  "checks": [
    {"name": "scheduler", "status": "ok", "message": "running, 4 of 5 triggers active"},
    {"name": "triggers", "status": "degraded", "message": "1 trigger file with errors, not loaded: triggers/bad.trigger.yaml"},
    {"name": "runs", "status": "ok", "message": "0 running"},
    {"name": "history", "status": "ok", "message": "writable, 3 MB"},
    {"name": "disk", "status": "ok", "message": "51200 MB free of 102400 MB in C:\\ProgramData\\runnel\\history"},
    {"name": "folder", "status": "ok", "message": "42 files and folders in the project folder"},
    {"name": "listener", "status": "ok", "message": "http triggers listening on 127.0.0.1:7301"},
    {"name": "certificate", "status": "ok", "message": "valid until 2028-11-20"}
  ],
  "scheduler": {"running": true, "triggers": 5, "active": 4, "problems": [Problem …]},
  "runs": {"running": 0, "onErrorQueue": 0,
           "lastFailed": {"id": "01JD…", "time": "…", "path": "workflows/import.workflow.yaml", "trigger": "cron:nightly", "error": "…"}},
  "history": {"enabled": true, "path": "C:\\ProgramData\\runnel\\history\\hello-1a2b3c4d\\runs.db", "writable": true, "sizeBytes": 3145728},
  "disk": {"path": "C:\\ProgramData\\runnel\\history", "freeBytes": 53687091200, "totalBytes": 107374182400},
  "listener": {"configured": "127.0.0.1:7301", "running": true, "address": "127.0.0.1:7301", "tls": true, "notAfter": "2028-11-20T10:00:00Z"}
}
```

`status` ist der schlechteste Stand der `checks`; jede Prüfung nennt in `message` den Grund (englisch, für die Anzeige
im Monitoring). Die Prüfungen:

| Prüfung | `ok` | `degraded` | `fail` |
|---|---|---|---|
| `scheduler` | Scheduler der Trigger läuft, oder ist mit `--no-triggers` aus (`scheduler.off`, Meldung `off (--no-triggers), …`) | – | läuft nicht (z. B. beim Beenden) |
| `triggers` | alle Trigger-Dateien geladen | eine Trigger-Datei hat Fehler und ist nicht aktiv (Datei und Meldung in `scheduler.problems`, Format wie `/validate`) | – |
| `runs` | – | der letzte beendete Lauf eines aktiven Triggers ist fehlgeschlagen, oder sein letzter Start war nicht möglich | – |
| `history` | Run-Historie schreibbar, oder ausgeschaltet (Läufe nur im Speicher) | – | sie ließ sich nicht öffnen, oder der letzte Schreibvorgang schlug fehl |
| `disk` | genug Platz, oder unbekannt (`disk.error`) | im Datenordner ist weniger frei als 1 GiB bzw. 5 % des Laufwerks – der kleinere Wert gilt (kleine Laufwerke) | – |
| `folder` | höchstens 50.000 Dateien und Ordner im Projektordner | mehr; die Meldung nennt die Zahl und den größten Ordner. Ab 100.000 startet kein Lauf mehr (ADR 0032); auch das meldet die Prüfung | – |
| `listener` (nur mit `--triggers`) | offen, oder kein HTTP-Trigger aktiv | ein HTTP-Trigger ist aktiv, der Listener aber nicht offen (Port belegt, siehe Server-Log) | – |
| `certificate` (nur mit HTTPS) | gültig noch mindestens 14 Tage | läuft in weniger als 14 Tagen ab oder ist abgelaufen | – |

Weitere Angaben: `uptimeSeconds` seit `startedAt` (bis R5c `uptime`); `scheduler.triggers` geladene, `active` davon
eingeschaltete und aktive Trigger; `scheduler.environment` das Environment des Servers und `scheduler.inactive` die
Zahl der Trigger anderer Environments (seit S84, nur mit `--environment`; Meldung `running, 2 of 3 triggers active
(environment prod, 1 for other environments)`); `scheduler.off` ist `true` bei `runnel serve --no-triggers` (sonst fehlt es), dann gibt es keine
Prüfung `listener`; `runs.running` laufende Läufe, `lastFailed` der letzte fehlgeschlagene Lauf seit dem Start
mit der Datei in `path` (bis R5c `file`; auch von Hand gestartete; sie ändern den Status nicht), `onErrorQueue` fehlgeschlagene Läufe, die auf ihren Fehler-Workflow warten
(ADR 0027); `history.sizeBytes` mit dem Write-Ahead-Log; `disk.path` der Datenordner (Ordner der Run-Historien, ohne
Historie der Projektordner); `listener.notAfter` das Ende des Zertifikats, bei eigenen Zertifikaten das zuletzt
geladene. Der Stand der Läufe gilt seit dem Start des Servers (aus dem Speicher, nicht aus der Historie); „schreibbar“
heißt: geöffnet, und der letzte Schreibvorgang gelang – ein Fehler zeigt sich also beim nächsten Lauf. Secrets und
Stacktraces enthält die Antwort nicht; Pfade schon, wie die übrige API.

**Ohne Projekt** (seit R10, `runnel serve` in einem Ordner ohne `project.yaml`) ist der Status `degraded` (`200`): Die
einzige Prüfung neben `disk` heißt `project` („no project in …; create one in the editor or with runnel init“),
`project.name` ist leer, `project.dir` der Ordner des Servers, `scheduler.running` ist `false`. Sobald das Projekt
angelegt ist, gelten die Prüfungen oben; `startedAt` bleibt der Start des Servers.

## Metriken (`/metrics`)

Für Prometheus und kompatible Werkzeuge (VictoriaMetrics, Grafana Agent, Telegraf) auf demselben Rechner (S43b).
Erreichbar unter `GET /api/v1/metrics` und – weil Prometheus ohne Einstellung `metrics_path: /metrics` abfragt –
gleich unter `GET /metrics`. Es gelten dieselben Regeln wie für `/health`: nur `127.0.0.1`, `Host` lokal, ein
`Origin` muss passen, kein Token, nicht über den Listener der HTTP-Trigger. Andere Methoden: `404` (unter `/api/v1`)
bzw. `405` (`/metrics`).

```bash
curl -s http://127.0.0.1:7300/api/v1/metrics
```

```yaml
# prometheus.yml auf demselben Rechner
scrape_configs:
  - job_name: runnel
    static_configs:
      - targets: ["127.0.0.1:7300"]
```

Die Antwort ist das Textformat 0.0.4 (`Content-Type: text/plain; version=0.0.4; charset=utf-8`,
`Cache-Control: no-store`) mit `# HELP` und `# TYPE` je Metrik. Sie entsteht wie `/health` aus dem Speicher und
wenigen Aufrufen des Dateisystems, ohne Abfragen an die Datenbank; die Zähler gelten seit dem Start des Prozesses
(Neustart: wieder ab 0, was Prometheus mit `rate()` und `increase()` erkennt).

| Metrik | Typ | Labels | Bedeutung |
|---|---|---|---|
| `runnel_build_info` | gauge | `version` | immer `1`; die Version des Servers |
| `process_start_time_seconds` | gauge | – | Start des Prozesses (Unix-Zeit), wie `startedAt` in `/health` |
| `runnel_runs_total` | counter | `status`, `trigger` | beendete Läufe des Servers |
| `runnel_runs_running` | gauge | – | laufende Läufe |
| `runnel_run_duration_seconds` | histogram | `status` | Dauer der beendeten Läufe; Grenzen (`le`) 0.1, 0.5, 1, 5, 10, 30, 60, 300, 900, 1800, 3600, 7200 Sekunden |
| `runnel_scheduler_up` | gauge | – | `1`, wenn der Scheduler der Trigger läuft |
| `runnel_triggers` | gauge | `state` | `enabled` und `disabled`: geladene Trigger; `error`: Trigger-Dateien mit Fehlern, nicht geladen |
| `runnel_error_workflow_queue` | gauge | – | fehlgeschlagene Läufe, die auf ihren Fehler-Workflow warten (ADR 0027) |
| `runnel_history_writable` | gauge | – | `1`, wenn die Run-Historie schreibbar ist (nur mit Historie) |
| `runnel_history_bytes` | gauge | – | Größe der Historie mit Write-Ahead-Log (nur mit Historie) |
| `runnel_disk_free_bytes`, `runnel_disk_total_bytes` | gauge | – | freier Platz und Größe des Laufwerks mit dem Datenordner (fehlen, wenn unbekannt) |
| `runnel_trigger_listener_up` | gauge | – | `1`, wenn der Listener der HTTP-Trigger offen ist (nur mit `--triggers`) |
| `runnel_trigger_listener_cert_expiry_timestamp_seconds` | gauge | – | Ende seines Zertifikats (Unix-Zeit; nur mit HTTPS) |

Werte der Labels: `status` `succeeded`, `failed`, `cancelled`; `trigger` `editor` (von Hand im Editor oder
mit `POST /runs` ohne `trigger`), `cron`, `interval`, `file`, `http` (Läufe der Trigger dieses Typs, auch „Run target
now“ im Editor), `error` (Fehler-Workflows) und `other` (für künftige Arten). Alle Kombinationen
stehen von Anfang an mit `0` da, damit Abfragen nicht ins Leere laufen. Läufe von `runnel run` laufen in einem eigenen
Prozess und zählen hier nicht.

**Bewusst ohne** Pfade, Namen von Dateien, Workflows oder Triggern, Parameter und Secrets: Pfade gehören nicht nach
außen, und Namen würden die Zahl der Zeitreihen mit jedem Workflow wachsen lassen. Wer wissen will, welcher Lauf
fehlschlug, fragt `/health` (`runs.lastFailed`) oder `/runs?status=failed`. Ein Lauf, der vor dem Start scheitert
(z. B. fehlendes Secret), ist kein beendeter Lauf und zählt nicht.

**Ohne Projekt** (R10) enthält die Antwort nur `runnel_build_info`, `process_start_time_seconds` und den Platz auf
dem Laufwerk.

**Zusage (ADR 0029, Nachtrag S43b):** `/metrics` ist öffentlich. Ab `v1.0.0` bleiben Namen, Typen, Labels und deren
Werte sowie die Grenzen des Histogramms; neue Metriken und neue Werte eines Labels (z. B. ein neuer Trigger-Typ) sind
additiv. Leser sollten unbekannte Metriken ignorieren.

## Konfliktschutz (ETag)

Jede Datei hat ein `ETag` (Hash des Inhalts). Gespeichert wird nur, wenn sich die Datei seit dem Laden nicht geändert
hat – egal ob durch einen anderen Browser, einen Texteditor oder `git pull` ([ADR 0005](../adr/0005-mehrbenutzerbetrieb.md)).

| Anfrage | Datei existiert | Datei fehlt |
|---|---|---|
| `PUT` ohne `If-Match` | `428` – ETag erforderlich | `201` – angelegt (fehlende Ordner werden erzeugt) |
| `PUT` mit passendem `If-Match` | `200` – ersetzt | – |
| `PUT` mit anderem `If-Match` | `412` – „changed in the meantime“ | `412` – „deleted in the meantime“ |
| `DELETE` ohne `If-Match` | `428` | `428` |
| `DELETE` mit passendem / anderem `If-Match` | `204` / `412` | `412` |

`If-Match: *` überschreibt bewusst ohne Prüfung. Gespeichert wird atomar (temporäre Datei, dann Umbenennen).

## Prüfen (`/validate`)

```json
POST /api/v1/validate
{ "path": "workflows/import.workflow.yaml", "content": "kind: Workflow\n…" }
```

`content` ist optional; ohne ihn wird die gespeicherte Datei geprüft, mit ihm der ungespeicherte Stand des Editors.
Geprüft wird genau wie bei `runnel validate`: Felder, Links, Zyklen, Erreichbarkeit, Variablen gegen alle
Environments, Projektdateien und – wie vor einem Lauf – unbekannte Action-Typen und Konfiguration `with:`. Für
Pipeline-Dateien (`*.pipeline.yaml`, seit S25a1a): Felder, Links, Zyklen, `layout` und – wie vor einem Lauf – Typen,
Konfiguration und verwendete Felder der Transforms (ADR 0007); die Pfade lauten `$.transforms[i]…`. Seit E10 auch
`project.yaml` (Felder, Variablennamen, `defaultEnvironment` gegen die Environments des Projekts, `settings.onError`),
Environments, Connections, Plugins und Trigger (Felder und Zeitplan, gegen das Projekt Workflow bzw. Pipeline,
Environment und Parameter); die Antwort hat dann nur `problems`, `errors` und `warnings`. Seit ADR 0032 erkennt der
Server die Art an der Endung (`*.environment.yaml`, `*.trigger.yaml` … in jedem Ordner) und meldet an jeder Datei
eines Bausteins, wenn eine andere gespeicherte Datei derselben Art denselben Namen hat. Seit E44b1 auch zusammengesetzte
Actions (`*.action.yaml`, ADR 0034): geprüft wird wie bei `runnel validate` mit dem Projekt (Kopf, Inhalt, Typen gegen
die Registry, Secrets, Connections, Kreise zwischen Bausteinen) – ein ungespeicherter Stand mit `content` zählt dabei
statt der gespeicherten Datei; `problems` enthält nur die Meldungen dieser Datei. Die Antwort hat zusätzlich `action`
(der Kopf wie in `model.CompositeAction`: `label`, `description`, `category`, `internal`, `with`, `outputs`, `errors`,
`limits`, `example`, die Reihenfolge in `fieldNames` und `outputNames`) und `workflow` (der Inhalt als Graph wie bei
Workflows); bei Syntaxfehlern fehlen beide. Seit S117c auch Testdateien (`*.test.yaml`, ADR 0033) wie bei
`runnel validate`: Felder, Ziel, IDs unter `inputs`, `mocks`, `expect` und `allowExternal`, Dateien der Testdaten;
die Antwort hat nur `problems`, `errors` und `warnings`. Andere Dateien: `400`.

```json
{
  "errors": 1,
  "warnings": 0,
  "problems": [
    {
      "file": "workflows/import.workflow.yaml",
      "line": 7, "column": 42,
      "path": "$.actions[2].with",
      "severity": "error",
      "message": "action \"greet\" (core.log): unknown field \"msg\""
    }
  ]
}
```

`path` (YAML-Pfad, sofern bekannt) ordnet die Meldung einem Knoten zu: `$.actions[2]…` ist die dritte Action,
`$.links[0]…` der erste Link. Auch Meldungen zu Variablen tragen den Pfad des Werts, z. B. `$.actions[3].with.message`.

Lässt sich die Datei als Workflow lesen (keine Syntaxfehler, falschen Typen oder unbekannten Felder), enthält die
Antwort zusätzlich `workflow` – seit E7a auch bei ungültigen Feldwerten wie `timeout: 5 mins`, damit der Editor die
Meldung am Feld zeigen kann: das
geparste Modell mit `name`, `actions` (`id`, `type`, `join`, `with` …), `links` (`from`, `to`, `when`, `loop`,
`disabled`), `layout` (Koordinaten je Action-ID in Pixeln, linke obere Ecke) und `notes` (Notizen: `x`, `y`, `text`,
optional `width`, `height`, `style`; E41a). Der Canvas des Editors baut darauf
auf; der Editor braucht so keinen eigenen YAML-Parser. Für Pipelines heißt das Feld `pipeline`: `name`, `transforms`
(`id`, `type`, `with`, `copies`, `distribution`, `maxErrors` als Text wie in der Datei), `links` (`from`, `to`, `type`), `settings`, `layout` (je Transform-ID) und `notes`.

Seit S25a2 enthält die Antwort für Pipelines außerdem `schemas`: die abgeleiteten Felder (ADR 0007) je Transform-ID –
`input` (Felder der eingehenden Datensätze, zusammengeführt; fehlt bei Transforms ohne eingehende Links), `output`
(Datensätze auf den Datenlinks) und `errors` (Datensätze auf den Fehlerlinks, mit `_error`, `_errorField`,
`_errorTransform`); seit S23b1 bei Transforms mit Info-Link `info` (Datensätze des Info-Links, nicht in `input`
enthalten); seit S56c1 bei einem Mapping (`core.run-pipeline`, ADR 0021) `mapped`: die Felder an `core.to-result`
der aufgerufenen Pipeline unter den Namen dort, vor den Umbenennungen von `output` (fehlt, solange die Pipeline nicht
bekannt ist); seit S25c1 bei einem Transform, dessen Links verschiedene Datensätze bekommen (`core.pipeline-executor`), `targets`: das Schema je Ziel-ID, das von `output` abweicht (beim Executor das Ziel von `rows` mit den Feldern an `core.to-result` nach den Umbenennungen von `output`, seit S25d das von `results`; beim Workflow-Executor, S25e1, das von `outputs` mit den Outputs des Workflows). In `counts` eines Laufs zählt `info` die Datensätze über den Info-Link. Ein Schema ist `{ "fields": [{ "name": "kdnr", "type": "int" }], "open": true }`; ohne `type` ist der
Typ unbekannt, `open` heißt, dass weitere Felder erst beim Lauf bekannt sind. Ein Transform, der wegen eines Fehlers
nicht angelegt werden kann, gilt als unbekannt (offenes Schema). `schemas` fehlt, solange Felder oder Graph der
Pipeline Fehler haben (z. B. ein Link auf einen unbekannten Transform).

Seit S104c1 steht bei Workflows und Pipelines `"usesState": true` in der Antwort, wenn ein Lauf den Zustand
([ADR 0036](../adr/0036-zustand-zwischen-laeufen.md)) liest oder setzt, auch in zusammengesetzten Actions des Projekts
und in aufgerufenen Workflows und Pipelines; sonst fehlt das Feld. Ein Aufruf, dessen Ziel erst beim Lauf feststeht,
zählt wie ein Aufruf aller Workflows bzw. Pipelines des Projekts.

```json
"schemas": {
  "read":  { "output": { "fields": [], "open": true }, "errors": { "fields": [], "open": true } },
  "types": { "input": { "fields": [], "open": true }, "output": { "fields": [], "open": true },
             "errors": { "fields": [{ "name": "_error", "type": "string" }, …], "open": true } }
}
```

## Läufe

```json
POST /api/v1/runs
{ "path": "workflows/hello.workflow.yaml", "environment": "prod", "params": { "GREETING": "Moin" } }
```

`environment` und `params` sind optional (ohne `environment` gilt das Standard-Environment des Projekts). `state`
(optional, seit S104c1) sagt, was der Lauf mit dem Zustand des Projekts macht
([ADR 0036](../adr/0036-zustand-zwischen-laeufen.md)): `read` (Standard) liest ihn nur, `save` speichert die Werte aus
`core.set-state` nach dem erfolgreichen Lauf wie bei einem Trigger, `empty` beginnt mit leerem Stand und speichert
nichts; ein anderer Wert gibt `400`. Statt
`path` startet `{"trigger": "triggers/nightly.trigger.yaml"}` (Pfad der Trigger-Datei) den Workflow bzw. die Pipeline einer **gespeicherten** Trigger-Datei mit ihrem
Environment und ihren `params` („Run“ eines Triggers, E20a; `trigger` des Laufs wie beim Trigger selbst, z. B.
`cron:nightly`); `path`, `environment`, `params` und `state` sind dann nicht erlaubt (`400`; der Zustand wird nur gelesen), ein Trigger mit Fehlern gibt `422`
mit den Meldungen – auch, wenn der Name unter `workflow`/`pipeline` im Projekt nicht zu finden ist (Meldung an
`$.workflow` bzw. `$.pipeline`). Ausdrücke in `params` eines `after`- oder `mail`-Triggers werden mit `trigger` = `nil` ausgewertet
(seit S74c, [ADR 0035](../adr/0035-trigger-nach-lauf.md)); ein Fehler dabei gibt `422` mit der Meldung. Gestartet wird
die **gespeicherte** Datei; vorher wird sie wie bei `runnel run` geprüft. Seit S25a3 lassen sich auch Pipelines
(`*.pipeline.yaml`) starten.

| Antwort | Bedeutung |
|---|---|
| `201` + `Run`, Header `Location` | Lauf gestartet; er läuft im Hintergrund weiter |
| `422` + `{error, errors, warnings, problems}` | Fehler in Workflow oder Projektdateien (Format wie `/validate`) |
| `400` | unbekanntes Environment, unbekannter Wert in `state`, Parameter fehlen oder passen nicht zum Typ |
| `429` | Limit gleichzeitiger Läufe erreicht (`settings.maxConcurrentRuns` des Workflows oder in `project.yaml`, seit S37); später erneut versuchen |
| `404` | Datei nicht gefunden |
| `503` | Server wird beendet |

```json
{
  "id": "01M7T2X0AHHW9G9ZAV04RRCXJC",
  "path": "workflows/parallel.workflow.yaml",
  "kind": "workflow",
  "name": "parallel",
  "trigger": "cron:nightly",
  "client": "127.0.0.1",
  "environment": "dev",
  "status": "running",
  "startedAt": "2026-11-19T14:20:50.898Z",
  "finishedAt": "2026-11-19T14:20:52.899Z",
  "durationMs": 2001,
  "error": "…",
  "outputs": { "MESSAGE": "Hello" }
}
```

`trigger` nennt, was den Lauf gestartet hat (`cron:<name>`, `interval:<name>`, `file:<name>`, `http:<name>`, `cli` für
`runnel run`, `error` für einen Fehler-Workflow; fehlt bei Starts von Hand), `client` bei `http` die Adresse des
Aufrufers. `catchUp` (seit S37b) steht nur bei einem Lauf, der einen verpassten Zeitpunkt eines Cron-Triggers mit
`catchUp: latest` nachholt: der verpasste Zeitpunkt (RFC 3339, in der Zeitzone des Triggers). `parent` (seit S72a) nennt beim Fehler-Workflow ([ADR 0027](../adr/0027-fehler-workflow.md)) den
fehlgeschlagenen Lauf, den er meldet; leer, wenn dieser vor dem Start scheiterte. Läufe mit `POST /runs` (auch mit
`trigger`) starten keinen Fehler-Workflow. Sie lesen den Zustand zwischen Läufen, ändern ihn aber
nicht ([ADR 0036](../adr/0036-zustand-zwischen-laeufen.md), seit S104a).

`status` eines Laufs: `running`, `succeeded`, `failed`, `cancelled` (geschlossen: ein neuer Zwischenzustand bleibt
`running` und kommt als neuer Schlüssel dazu). `GET /runs/{id}` ergänzt `actions` – je Action
`id`, `type`, `status` (`pending`, `waiting`, `running`, `succeeded`, `failed`, `skipped`, `cancelled`), `startedAt`, `finishedAt`, `durationMs`,
`error` und `runs` (Anzahl Ausführungen bei Schleifen) – und `log` (`time`, `level`, `actionId`, `message`; höchstens
5.000 Zeilen, ältere entfallen mit `logTruncated: true`).

`name` ist der Name des Workflows, bei einem Pipeline-Lauf (`kind` `pipeline`) der Name der Pipeline. Bis R5c hießen
die Felder `workflow`, `started` und `finished` (auch je Action). Bei einem Pipeline-Lauf erscheinen die Transforms als
`actions` (Ereignisse `action.started`, `action.finished`), ein beendeter Transform zusätzlich mit `counts`
(`read`, `written`, `errors`). `linkRows` zählt die Datensätze je Link (Index in `links`); ein Link ist gezählt, sobald
der Transform davor beendet ist. Das Ereignis `action.finished` eines Transforms trägt `counts` und `linkRows` seiner
ausgehenden Links (`{ "1": 2, "2": 2 }`).

Seit S56c2 trägt ein beendetes Mapping (`core.run-pipeline`, ADR 0021) in `actions` und im Ereignis `action.finished`
zusätzlich `mapping`: den Lauf seiner Pipeline mit `pipeline` (Name), `runId` (eigene Lauf-ID, wie im Log), `status`,
`durationMs`, `transforms` (die beendeten Transforms in der Reihenfolge der Pipeline, je `id`, `type`, `status`,
`durationMs`, `error` und `counts`) und `linkRows` (Datensätze je Link der Pipeline). Die Zeilen ihres Logs stehen
beim Mapping mit `<pipeline>/<transform>: ` davor.

```json
"mapping": { "pipeline": "clean-city", "runId": "01MABKQ8B6SS…", "status": "succeeded", "durationMs": 1,
  "transforms": [{ "id": "in", "type": "core.from-result", "status": "succeeded", "durationMs": 0,
                   "counts": { "read": 0, "written": 4 } }, …],
  "linkRows": [4, 4] }
```

Läufe liegen **nur im Speicher**: die letzten 100, dazu die letzten 100 von HTTP-Triggern (seit S38b2; Läufe mit
`history: errors` nur, wenn sie gescheitert sind, mit `history: none` gar nicht), laufende werden nie verworfen. Beim Beenden des Servers (Strg+C)
werden laufende Läufe abgebrochen. Die dauerhafte Historie folgt mit S26 (zurückgestellt, siehe Backlog der Roadmap), ohne dass sich diese API ändert.

### Ergebnis von `runnel run --json`

`runnel run --json` (S118) schreibt nach dem Lauf – und nach einem Fehler-Workflow – **ein** JSON-Objekt auf stdout,
im Format von `GET /runs/{id}` (oben: `Run` mit `actions` und `log`); das Log geht auf stderr. Outputs sind wie im Lauf
maskiert. Sind Outputs und Parameter zusammen größer als 1 MiB, entfallen sie wie in der Historie, und `error` nennt
das (`outputs and parameters not shown: more than 1048576 bytes`), auch bei `status` `succeeded`. Der Exit-Code
bleibt (`0`, `1`, `2`, `130`).

Konnte der Lauf nicht starten (Exit-Code `2`: Fehler in Dateien, fehlende Parameter, falscher Aufruf), lautet das
Objekt:

```json
{
  "path": "workflows/import.workflow.yaml",
  "kind": "workflow",
  "status": "notStarted",
  "error": "the file has 1 error(s)",
  "problems": [
    { "file": "workflows/import.workflow.yaml", "line": 17, "column": 27, "path": "$.links[1].to", "severity": "error",
      "message": "link #2 (download → imprt): unknown action \"imprt\" (did you mean \"import\"?)" }
  ]
}
```

`path` ist die Datei wie angegeben, `problems` (Format wie `/validate`) gibt es nur bei Fehlern in Dateien. Beide
Formate sind Zusagen nach [ADR 0029](../adr/0029-stabilitaet-versionen.md); neue Felder können dazukommen.

## Daten je Schritt (`/runs/{id}/steps`)

Seit E23a hält der Server für den **letzten im Editor gestarteten Lauf** eines Workflows (`POST /runs` mit `path`, ohne
`trigger`) je Schritt, was die Action bekommen und geliefert hat – für den Tab „Data“ (Mockup E23, Editor mit E23b).
Nur im Speicher: Ein neuer Lauf aus dem Editor verwirft die Daten des vorigen, ebenso das Beenden des Servers; nichts
davon geht in die Run-Historie, in Log-Dateien oder an Plugins. Läufe von Triggern (auch „Run“ eines Triggers), von
`runnel run`, des Dienstes, Fehler-Workflows, aufgerufene Workflows (`core.run-workflow`) und Pipelines haben keine
Daten. `settings.history.stepData` (Daten in der Historie) folgt später. Seit E25a behält der Server zusätzlich
`params`, `vars` und `run` vom Start des Laufs (maskiert, je höchstens 1 MB, in der Grenze von 20 MB je Lauf) und die
Reihenfolge, in der die Schritte begannen und endeten – für [Ausdrücke ausprobieren](#ausdrücke-ausprobieren-expressionseval);
`/steps` zeigt sie nicht.

```
GET /api/v1/runs/{id}/steps
→ 200 {"runId": "01M8…", "steps": [{"actionId": "total", "type": "core.script", "runs": 1, "status": "succeeded"},
                                   {"actionId": "each", "type": "core.log", "runs": 1, "status": "succeeded", "entries": 3},
                                   {"actionId": "never", "type": "core.log", "runs": 1, "status": "skipped"}]}
```

`steps` nennt die Actions mit Daten in der Reihenfolge der Datei (für das Zeichen `{ }` am Knoten): `runs` Ausführungen
(Schleifen, `join: each`), `status` der letzten, `entries` die Einträge von `forEach`. `calls: true` (seit E44b4a) hat ein Schritt,
der eine zusammengesetzte Action nutzt und Daten ihrer inneren Schritte hat.

**Innere Schritte zusammengesetzter Actions** (seit E44b4a, [ADR 0034](../adr/0034-zusammengesetzte-bausteine.md)): Beide
Endpunkte nehmen `call=<action>[:<run>[:<entry>]]` und liefern dann die Schritte bzw. die Daten des Inhalts dieses
Aufrufs, mit denselben Feldern und Regeln (Maskierung, Referenzen der Secrets, `inputSources` mit den Texten der
Datei des Bausteins). `run` wählt die Ausführung des äußeren Schritts (Standard die letzte), `entry` den Eintrag von
`forEach` – bei `forEach` gehört jeder Aufruf zu einem Eintrag, ohne `entry` gibt es dann keinen. Eine Action in einem
Baustein, der in einem anderen steckt, erreicht man mit `/` (höchstens 10 Ebenen), z. B.
`GET /runs/{id}/steps/copy?call=orders:1:2/folder`. Bei `retry` bleiben die Daten des letzten Versuchs. Die Daten der
inneren Schritte zählen zur Grenze von 20 MB des Laufs. Ein ungültiges `call` gibt `400`, ein Aufruf ohne Daten `404`.

```
GET /api/v1/runs/{id}/steps/{action}[?run=N][&entry=N]
→ 200 {
  "runId": "01M8…", "actionId": "total", "type": "core.script", "run": 1, "runs": 1,
  "status": "succeeded", "durationMs": 3, "attempts": 2, "attemptErrors": ["…"],
  "input": {"params": {"key": "${secret:DEMO_KEY}", "rate": 0.19, "stage": "development"}, "script": "…"},
  "inputSources": {"params.rate": "{{ 0.19 }}", "params.stage": "${STAGE}"},
  "secrets": ["params.key"],
  "connection": {"name": "api", "type": "http", "with": {"baseUrl": "https://api.example.com/v1", "auth": "bearer",
                 "token": "${secret:shop-api-token}"}, "secrets": ["token"]},
  "output": {"echo": "key ***", "items": [1, 2, 3]},
  "truncated": [{"part": "output", "path": "items", "kind": "list", "length": 8200, "kept": 2431}]
}
```

- `run` wählt die Ausführung (ab 1, Standard die letzte), `entry` einen Eintrag von `forEach` (ab 1); ohne `entry` zeigt
  ein Schritt mit `forEach` kein `input`, als `output` die Liste der Einträge (`items`, `succeeded`, `failed`) und in
  `entries` je Eintrag `index` und `status` (`succeeded`, `failed`, `running`, `cancelled` – nach dem Fehler eines anderen
  Eintrags abgebrochen –, `skipped` – nicht gelaufen). Mit `entry` gelten `attempts`, `row`, `input`, `output`, `error`
  und `truncated` für diesen Eintrag, dazu `entry` und `entryStatus`.
- `input` ist `with:` nach Variablen und Ausdrücken, so wie es die Action erreicht hat (beim letzten Versuch);
  `inputSources` nennt je Pfad den Text aus der Datei für Werte aus `${…}` oder `{{ … }}`. Felder mit Format
  `runnel-secret` (auch einzelne Werte von `params` mit `${secret:…}`) enthalten ihre **Referenz** aus der Datei, ohne
  Referenz `***`; `secrets` nennt ihre Pfade. `connection` ist die Connection des Schritts, aufgelöst für das
  Environment des Laufs, mit denselben Regeln für ihre Secret-Felder.
- Werte, die ein Secret des Laufs enthalten, sind überall maskiert wie im Log (`***`, ab 4 Zeichen), auch wenn eine
  Action ein Secret in ihrer Ausgabe oder ihrem Fehler wiederholt.
- `attempts` zählt die Versuche (`retry`), `attemptErrors` die Fehler der früheren (höchstens 10); `error` ist der Fehler
  der Action (gescheitert, auch `core.abort`), `reason` bei `skipped` der Grund der Engine („no incoming link applies“, bei `join: allSucceeded` mit einem toten
  eingehenden Link „join allSucceeded: an incoming link did not fire“).
- `startedBy` (seit E23d1) ist der Index des Links, der diese Ausführung gestartet hat (`links[i]` der Datei): bei
  `join: all` und `allSucceeded` der zuletzt gefolgte, bei `join: first` der erste, bei `join: each` je Ausführung der eigene; seine
  Quelle ist `result` in `with:`. Fehlt für die Start-Action, übersprungene Schritte und einen Join nach `joinTimeout`.
- **Grenzen:** `input`, `row` und `output` je Ausführung bzw. Eintrag höchstens 1 MB (geschätzte Größe als JSON), alle
  Daten eines Laufs höchstens 20 MB; Fehlertexte 16 KB. Darüber wird gekürzt, immer gleich: Schlüssel sortiert, Listen
  und Objekte behalten die ersten Einträge, Texte den Anfang (nie mitten in einem Zeichen). `truncated` nennt jede
  Stelle mit `part` (`input`, `row`, `output`), `path` (wie in Ausdrücken, leer für den Teil selbst), `kind` (`list`,
  `object`, `text`), der echten Länge `length` (Einträge, Schlüssel bzw. Bytes) und `kept`. Ist die Grenze des Laufs
  erreicht, behalten weitere Schritte nur Status, Versuche und Fehler (`dropped: true`).
- `404` „no data kept for this run“, wenn der Lauf nicht der zuletzt im Editor gestartete ist (oder keine Daten hat);
  `404` „no data for this step“ für eine unbekannte Action, Ausführung oder einen Eintrag; `400` für `run` oder `entry`,
  die keine Zahl ab 1 sind. Wie alle Endpunkte nur lokal und ohne fremden `Origin` (`403`).

## Ergebnis der Links (`/runs/{id}/links`)

Seit E23d1 hält der Server für denselben Lauf wie die [Daten je Schritt](#daten-je-schritt-runsidsteps) je Link, ob
er gefolgt ist und warum – für Canvas und Tab „Data“ (Mockup E23d, Editor mit E23d2). Gleiche Regeln: nur im
Speicher, nur der letzte Lauf aus dem Editor, nicht in der Run-Historie, im Log oder an Plugins; kein eigenes
SSE-Ereignis, der Editor holt die Ergebnisse nach dem Ende des Laufs.

```
GET /api/v1/runs/{id}/links
→ 200 {"runId": "01M8…", "links": [
  {"index": 0, "from": "start", "to": "fetch", "kind": "success", "result": "followed", "reason": "status",
   "evaluations": 1, "source": {"run": 1, "status": "succeeded", "durationMs": 0}},
  {"index": 2, "from": "fetch", "to": "no-import", "kind": "expression", "result": "not followed", "reason": "condition",
   "evaluations": 1, "source": {"run": 1, "status": "succeeded", "durationMs": 812},
   "when": "{{ result.output.count == 0 || params.DRY_RUN }}", "value": false,
   "parts": [{"code": "result.output.count == 0", "type": "boolean", "value": false},
             {"code": "result.output.count", "path": true, "type": "integer", "value": 12},
             {"code": "params.DRY_RUN", "type": "boolean", "value": false}]},
  {"index": 3, "from": "save", "to": "notify", "kind": "success", "result": "not followed", "reason": "status",
   "evaluations": 1, "source": {"run": 1, "status": "failed", "durationMs": 412}},
  {"index": 5, "from": "notify", "to": "report", "kind": "success", "result": "not evaluated", "reason": "source skipped",
   "evaluations": 0, "source": {"run": 1, "status": "skipped", "durationMs": 0}},
  {"index": 7, "from": "fetch", "to": "archive", "kind": "success", "disabled": true, "evaluations": 0}
]}
```

- `links` nennt alle Links der Datei in ihrer Reihenfolge (`index` wie `links[i]`; Fehlermeldungen zählen ab 1:
  „link #3“), mit `kind` (`success`, `failure`, `always`, `expression`), `loop` und `disabled`. Deaktivierte Links
  haben kein Ergebnis.
- `result`: `followed`, `not followed` oder `not evaluated`; fehlt, solange die Quelle noch läuft. `reason`:
  `status` (der Status der Quelle entscheidet: `success`, `failure`, `always`), `condition` (der Wert von `when`),
  `error` (die Bedingung ließ sich nicht auswerten; `error` mit dem Text der Engine, der Lauf scheitert wie bisher),
  `source skipped` (Quelle übersprungen), `join timed out` (das Ziel wartete nicht länger, `joinTimeout`; endet die
  Quelle später, bleibt es dabei) und `run ended` (der Lauf endete vorher: `core.success`, `core.abort`, Abbruch,
  Grenze).
- `continueOnError: true`: die Quelle ist gescheitert, zählt aber als erfolgreich.
- `source` ist die Ausführung der Quelle, nach der der Link ausgewertet wurde (`run` wie `?run=` bei `/steps`), mit
  Status und Dauer; fehlt, wenn die Quelle nie lief.
- `evaluations` zählt die Auswertungen (eine Quelle in einer Schleife läuft mehrfach); alle übrigen Felder gelten für
  die letzte. Links werden einmal nach dem ganzen Schritt ausgewertet, nicht je Eintrag von `forEach`.
- Nur bei `kind: expression`: `when` ist die Bedingung nach `${…}`, `value` ihr Wert (`true`/`false`, fehlt bei
  `error`), `parts` die Operanden von `&&`, `||` und `!` auf oberster Ebene (ohne Literale) und, mit `path: true`,
  die Pfade daraus (`result.output.count`, `results["x"].output`), höchstens 10 Zeilen, jeweils neu ausgewertet in
  derselben Umgebung wie die Bedingung. `code` ist der Text des Teils (vom Parser geschrieben, Leerzeichen können
  abweichen), `type` einer von `null`, `boolean`, `integer`, `number`, `text`, `date`, `duration`, `list`, `object`.
  Listen und Objekte haben statt `value` die Zahl der Einträge bzw. Schlüssel (`size`); Texte sind auf 200 Zeichen
  gekürzt (`truncated: true`). Ein Teil, der sich nicht auswerten lässt, hat `error`; die übrigen haben ihren Wert.
- Werte, Texte und Fehler sind maskiert wie im Log; `when`, `parts` und Fehler zählen zur Grenze von 20 MB je Lauf.
  Ist sie erreicht, behält ein Link nur Ergebnis, Grund und Fehler (`dropped: true`).
- `404` „no data kept for this run“ wie bei `/steps`; nur lokal und ohne fremden `Origin` (`403`).

## Ausdrücke ausprobieren (`/expressions/eval`)

Seit E25a wertet der Server einen Wert mit `{{ … }}` für den Ausdruckseditor aus (Mockup E25, Editor mit E25b),
wie ein Lauf es täte – ohne Lauf, ohne Datei zu ändern und ohne etwas zu behalten.

```
POST /api/v1/expressions/eval
{"expression": "Order {{ results.fetch.output.id }} for {{ upper(row.name) }} in ${TARGET}",
 "file": {"path": "workflows/sync-orders.workflow.yaml"},
 "field": {"action": "notify", "key": "with.subject"},
 "context": {"source": "run", "runId": "01M8…", "entry": 3}}
→ 200 {"value": "Order 4711 for ADA in dev", "type": "text", "size": 25, "keepsType": false,
  "afterVariables": "Order {{ results.fetch.output.id }} for {{ upper(row.name) }} in dev",
  "parts": [{"code": "results.fetch.output.id", "type": "integer", "value": 4711},
            {"code": "upper(row.name)", "type": "text", "value": "ADA"},
            {"code": "row.name", "path": true, "type": "text", "value": "Ada"}]}
```

- **Anfrage:** `expression` ist der ganze Wert des Felds (höchstens 16 KiB, sonst `400`; jedes `{{ … }}` höchstens
  4096 Zeichen wie beim Laden). `file` ist `{"path"}` oder `{"kind": "workflow"|"pipeline"}` und bestimmt die Namen
  (`params`, `vars`, `env`, `run`, `result`, `results`, `request` in Workflows, dazu `action` außer in Link-Bedingungen
  und `row` in Actions mit `forEach` außer im Feld `forEach`; `record`, `vars`, `params`, `env`, `run`, `transform` in
  Pipelines). `field` ist `{"action", "key"}`
  oder `{"link": i}` (Index wie `links[i]`); mit eigenen Daten nur für `forEach: true` nötig. `environment` wählt das
  Environment für `${…}` mit eigenen Daten (leer: das Standard-Environment).
- **`context.source: "run"`:** Der Server baut den Kontext selbst aus den [Daten je Schritt](#daten-je-schritt-runsidsteps)
  des letzten Laufs aus dem Editor (`runId`), so wie die Engine ihn sah: `params`, `vars` und `run` des Laufs
  (`run.lastError` zu diesem Zeitpunkt), `results` nur der Schritte, die vor dem Start des Schritts geendet hatten,
  `result` der Quelle des Links, der ihn gestartet hat, bei `forEach` `row` des Eintrags `entry` (ab 1; Standard 1),
  in Link-Bedingungen `results` bis einschließlich der Quelle und `result` der Quelle. `run` wählt die Ausführung
  (Schleifen, `join: each`; Standard die letzte). Ist der Schritt nicht gelaufen, gelten alle Schritte, die gelaufen
  sind (Warnung `notRun`). In einer Action `action` mit `id` und `type` (seit S78). `env` ist leer, `request` `null`. Mit `"includeContext": true` enthält die Antwort den
  Kontext unter `context` (für den Baum der Testdaten; bis zur Grenze der Daten des Laufs, 20 MB). Nur Workflows;
  `404` „no data kept for this run“ bzw. „no data for this step“ für einen anderen Lauf, eine unbekannte Action, einen
  unbekannten Link, eine Ausführung oder einen Eintrag, die es nicht gibt.
- **`context.source: "data"`:** `data` ist ein Objekt mit den Namen (Own data, der `record` der Vorschau); fehlende
  Namen sind leer (`{}`, bzw. `null` für `result`, `row` und `request`), unbekannte `400`; `action` bzw. `transform`
  (seit S78; nicht bei `{"link": i}`) hat ohne Angabe in den Daten die `id` aus `field.action` bzw. `field.transform`
  (in Pipelines auch `field.action`). Ganze Zahlen werden zu
  `integer`, die übrigen zu `number`. `env` gilt nur, wenn die Daten es enthalten.
- **`${…}`** wird vor der Auswertung ersetzt: beim Lauf mit seinen Variablen, mit eigenen Daten mit denen des Projekts
  und des Environments wie `/variables`, überschrieben von `vars` der Daten; `afterVariables` zeigt den Text danach,
  wenn er abweicht. `${secret:…}` wird **nie** aufgelöst, sondern zu `***` (Warnung `secret`, auch für Variablen, die
  ein Secret enthalten); `${env:…}` liest nur `env` des Kontexts (sonst leer, Warnung `env`) – Umgebungsvariablen des
  Servers verlassen ihn nicht.
- **Antwort:** `value` (bei einem Text, der genau ein Ausdruck ist, mit seinem Typ: `keepsType: true`), `type` wie bei
  den Teilen (`null`, `boolean`, `integer`, `number`, `text`, `date`, `duration`, `list`, `object`), `size` (Zeichen
  eines Texts, Einträge einer Liste, Schlüssel eines Objekts). Ein Ergebnis über 64 KB wird gekürzt wie die Daten je
  Schritt (`truncated: true`, Warnung `result`). `parts` wie bei den [Links](#ergebnis-der-links-runsidlinks),
  höchstens 10, für Felder erweitert: in einem Text jedes `{{ … }}`, die Operanden von `&&`, `||`, `!`, bei `?:` die
  Bedingung und der gewählte Zweig, Aufrufe in Aufrufen von innen nach außen (`addDays(…)` in `formatDate(…)`) und die
  Pfade; der Wert selbst ist kein Teil.
- **`error`:** `kind` `syntax` (dann weder `value` noch `parts`) oder `runtime` (die Teile, soweit sie sich auswerten
  lassen), `message`, `line` und `column` (ab 1, in Zeichen, im Text nach `${…}`); bei einem leeren Pfad `empty`
  (z. B. `results.fetch.output.custmer`), `keys` (die Schlüssel daneben, höchstens 20) und `suggestion` (der
  ähnlichste, höchstens zwei Zeichen anders). Fehler sind `200`: der Ausdruck scheitert, nicht die Anfrage.
- **`warnings`:** `{"kind", "message", "path"}` mit `kind` `truncated` (Daten des Laufs an `path` gekürzt, das
  Ergebnis kann vom Lauf abweichen), `dropped` (der Lauf behielt von diesem Schritt keine Daten), `notRun`, `secret`,
  `env` und `result`.
- **Grenzen:** Body höchstens 1 MiB (`413`), höchstens 2 Auswertungen zugleich (`429`), Zeitgrenze 1 s (danach ein
  Laufzeitfehler „took longer than 1s“; die Auswertung hält an ihrer nächsten Prüfung an – einer Funktion, einer
  Runde einer Listenfunktion –, dann ist ihr Platz wieder frei), Speicherbudget von expr-lang, höchstens 16 MiB je
  erzeugtem Text und 64 MiB je Auswertung wie im Lauf (ADR 0006); ein Ergebnis mit mehr als 10.000.000 Einträgen
  (dieselben Listen vielfach) oder tiefer als 10.000 Ebenen ist ein Laufzeitfehler. Nur lokal und ohne fremden `Origin`
  (`403`). Ausdruck, Daten und Ergebnis kommen nicht ins Log; die Werte des Laufs sind maskiert wie im Log.

## HTTP-Trigger (eigener Listener)

HTTP-Trigger (seit S38a) antworten **nicht** unter `/api/v1`, sondern auf ihrem eigenen Listener (`--triggers`, Standard
`127.0.0.1:7301`; im Netz per HTTPS, seit S40a) unter den Pfaden ihrer Trigger-Dateien; Format und Regeln in KONZEPT 5.3.

| Antwort | Bedeutung |
|---|---|
| `202` + `{"runId"}`, Header `Location` | `response: accepted`: Lauf gestartet; `Location` ist der Pfad des Laufs in dieser API (bis R5a stand er auch in `status`) |
| Status, Header und Body von `http.response` | `response: run` (seit S38b1): die erste Antwort des Laufs |
| `200` + `outputs` / `500` + `{"error", "runId"}` | `response: run` ohne `http.response`: Lauf erfolgreich bzw. gescheitert |
| `504` + `{"error", "runId"}` | `response: run`: keine Antwort innerhalb von `timeout`; der Lauf läuft weiter |
| `400` | Pflichtparameter fehlt, Wert passt nicht zum Typ, Body ist kein JSON-Objekt (bei Pipelines auch: keine Liste von Objekten) |
| `401` | Token fehlt oder falsch (`Authorization: Bearer <token>`); bei `auth: { hmac: … }` (seit S38d) Signatur-Header fehlt, Signatur falsch oder Zeitstempel fehlt bzw. außerhalb von `maxAge` – geprüft nach dem Lesen des Bodys, ohne `WWW-Authenticate` |
| `403` | Anfrage aus einer Webseite (`Origin`) oder – bei einem lokalen Listener – an einen fremden Host-Namen |
| `404` / `405` | kein Trigger für den Pfad bzw. deaktiviert / andere Methode (Header `Allow`) |
| `413` / `415` | Body über 1 MiB / weder JSON noch Formular |
| `429` | `maxConcurrentRuns` des Triggers (Standard 4, seit R5a; bis R5b `maxConcurrent`) oder `settings.maxConcurrentRuns` des Projekts erreicht |
| `500` / `503` | Ziel kann nicht gestartet werden (Meldung im Server-Log) / Server wird beendet |

Bei `response: run` trägt jede Antwort den Header `Runnel-Run-Id`.

## Live-Ereignisse (`/events`)

Server-Sent Events ([ADR 0016](../adr/0016-live-events-sse.md)); im Browser mit `EventSource`, auf der Konsole mit
`curl -N http://127.0.0.1:7300/api/v1/events`.

```
id: 7
event: log
data: {"seq":7,"kind":"log","time":"…","runId":"01M7…","actionId":"fetch-a","actionType":"core.wait","level":"debug","message":"waiting 2s"}
```

| Ereignis | Zusätzliche Felder |
|---|---|
| `run.started` | `message` (Workflow-Name) |
| `action.started` | `actionId`, `actionType` |
| `log` | `actionId`, `level` (`debug`, `info`, `warn`, `error`), `message` |
| `action.finished` | `status`, `durationMs`, `error` |
| `action.skipped` | `status: skipped`, `message` (Grund der Engine, seit K3: „no incoming link applies“ bzw. „join allSucceeded: an incoming link did not fire“) |
| `action.waiting` | `status: waiting`, `message` (z. B. „waiting for 1 more incoming link (join: all)“) – eine Action mit `join: all` oder `allSucceeded` wartet nach einem eingehenden Link auf weitere (seit E8b) |
| `run.finished` | `status`, `durationMs`, `error`, `outputs` |
| `reset` | – verpasste Ereignisse sind nicht mehr vorrätig oder die Nummer stammt nicht von diesem Server (z. B. nach einem Neustart); Zustand über `GET /runs` neu laden |

- Ohne Angabe liefert der Strom nur **neue** Ereignisse. Mit `Last-Event-ID` (setzt `EventSource` beim Neuverbinden
  selbst) oder `?since=<seq>` folgen zuerst die verpassten; vorrätig sind die letzten 2.000. Stehen beide in der
  Anfrage, gilt `Last-Event-ID`: `?since=` gilt nur für die erste Verbindung, sonst kämen die Ereignisse beim
  Neuverbinden doppelt. Eine Nummer über der letzten des Servers (der Zähler beginnt nach einem Neustart neu)
  ergibt `reset` und danach die neuen Ereignisse.
- `?run=<id>` liefert nur die Ereignisse eines Laufs.
- Alle 15 s kommt ein Kommentar (`: ping`), damit Verbindungen offen bleiben. Beim Beenden des Servers endet der Strom.

## Bearbeiten (`/workflows/edit`)

Der Editor schickt den angezeigten Text und eine Änderung; der Server gibt den neuen Text zurück. Gespeichert wird erst
mit `PUT /files/{path}` (ETag, siehe oben).

```json
POST /api/v1/workflows/edit
{ "path": "workflows/parallel.workflow.yaml", "content": "kind: Workflow\n…",
  "move": { "fetch-b": { "x": 360, "y": 320 } }, "delete": ["combine"] }

{ "path": "…", "content": "…",
  "add": [{ "id": "log-1", "type": "core.log" }], "move": { "log-1": { "x": 760, "y": 400 } },
  "addLinks": [{ "from": "report-error", "to": "log-1", "when": "failure" }] }

→ 200 { "content": "kind: Workflow\n…" }
```

| Feld | Wirkung |
|---|---|
| `move` | setzt die Position (Pixel, linke obere Ecke) im `layout`-Block; fehlende Einträge werden angehängt, ein fehlender Block angelegt |
| `delete` | entfernt die Actions, alle Links von und zu ihnen und ihre `layout`-Einträge |
| `add` | hängt Actions (`id`, `type`, ohne `with:`) an die Liste `actions` an; die Position kommt über `move` |
| `rename` | ändert IDs (`{"alt": "neu"}`) in der Action, in `from`/`to` aller Links und im `layout`; nur allein, nicht zusammen mit anderen Änderungen |
| `addLinks` | hängt Links an (`from`, `to`, optional `when`: `success`, `failure`, `always`, `loop`, `disabled`), im Flow-Stil `- { from: a, to: b }` |
| `deleteLinks` | entfernt Links über ihre Nummer in der Liste (ab 0, wie `$.links[i]`) |
| `updateLinks` | ändert Links über ihre Nummer: `when` (`success` entfernt `when:`; auch ein Ausdruck `{{ … }}` in einer Zeile, er wird in Anführungszeichen geschrieben), `loop`, `disabled` – nur die angegebenen Felder, z. B. `[{"index": 2, "when": "failure"}]` oder `[{"index": 0, "disabled": true}]` |
| `setWorkflow` | ändert ein Feld des Workflows selbst (`[{"field": "description", "value": "…"}]`): `description`, `settings.timeout`, `settings.maxConcurrentRuns`, `settings.onError`; `null` entfernt es. `name` gibt es seit ADR 0032 nicht mehr (der Name ist der Dateiname). Eine fehlende Description kommt hinter `apiVersion:`, fehlende Settings vor `actions:` |
| `set` | ändert ein Feld einer Action (`[{"id": "combine", "field": "with.message", "value": "Done"}]`); erlaubt sind `description`, `timeout`, `continueOnError`, `join`, `joinTimeout`, `retry.attempts`, `retry.backoff`, `retry.strategy`, `forEach`, `parallel`, `continueOnEntryError` (seit E7c als `stopOnError`, seit R5a mit umgekehrter Bedeutung) und `with.<name>`. Werte: Text, Zahl oder `true`/`false`; `null` entfernt das Feld (mit dem letzten Eintrag auch `with:` bzw. `retry:`). Mehrzeilige Texte werden als `\|`-Block geschrieben, Texte, die YAML anders lesen würde (`true`, `1`, `a: b`), in Anführungszeichen; ein Kommentar am Zeilenende bleibt erhalten. Höchstens ein Feld je Action und Anfrage. Statt `value` setzt `map` ein Feld der Konfiguration auf eine Zuordnung von Texten (`{"id": "call", "field": "with.params", "value": null, "map": [{"key": "FILE", "value": "{{ row }}"}]}`); Schlüssel, die schon in der Datei stehen, behalten ihre Reihenfolge |
| `entries` | ändert einen Parameter oder Output (E7c), höchstens einen je Anfrage, adressiert über den Index: `{"list": "parameters", "op": "set", "index": 0, "field": "default", "value": "5s"}`. `op`: `add` (mit `name`, am Ende; ein Output bekommt `value: ""`), `set`, `delete` (der letzte Eintrag entfernt die ganze Liste), `move` (mit `by`: −1 oder 1). Felder: `name`, `description`, `type`, `default`, `required` (`true`/`false`), `enum` (Liste von Texten) bei Parametern, `name`, `description`, `type`, `value` bei Outputs; `null` oder ein leerer Text entfernen das Feld. Ein Eintrag im Block-Stil wird zeilengenau geändert, ein einzeiliger (`- { name: … }`) neu geschrieben, mit seinem Kommentar. Fehlende Listen entstehen an ihrer Stelle im Format (vor `outputs`, `settings`, `actions` …) |
| `notes` | ändert Notizen auf dem Canvas (E41a), auch zusammen mit `move` und `delete`: `[{"op": "set", "index": 0, "fields": {"x": 48, "width": null}}]`. `op`: `add` (am Ende), `set`, `delete`; `index` zählt in der Liste vor der Anfrage, jede Notiz höchstens einmal. Felder: `x`, `y`, `width`, `height` (Zahlen), `style` (`info`, `warning`), `text`; `null` entfernt `width`, `height` oder `style`. Eine Notiz in geschweiften Klammern wird neu geschrieben; mit der letzten Notiz entfällt `notes:` |

Fehlende Listen (`actions:`, `links:`, `layout:`, `notes:`) werden angelegt. Listen im Flow-Stil (`actions: [ … ]`) mit Einträgen
lassen sich nicht ergänzen; die Fehlermeldung sagt, was im Text zu ändern ist. Geänderte Links schreibt der
Server neu (einzeilige Links bleiben einzeilig, mit ihrem Kommentar).

Geändert werden **nur die betroffenen Zeilen** (Positionen aus dem Syntaxbaum); Kommentare, Reihenfolge, Anführungszeichen,
Flow- oder Block-Stil und Zeilenenden (LF/CRLF) aller anderen Zeilen bleiben erhalten – ein gespeicherter Stand ergibt
einen kleinen Git-Diff. Antworten: `400` für unbekannte oder ungültige Action-IDs, unbekannte Links und nicht
unterstützte Bedingungen, `422` (Format wie `/validate`), wenn die Datei nicht als Workflow lesbar ist. Ungültige
Feldwerte verhindern das Bearbeiten nicht – sie lassen sich so im Panel korrigieren.

### Pipelines (`/pipelines/edit`)

Wie `/workflows/edit`, für `*.pipeline.yaml` (S25a1a); dieselbe Zeilen-genaue Bearbeitung.

```json
POST /api/v1/pipelines/edit
{ "path": "pipelines/customers.pipeline.yaml", "content": "kind: Pipeline\n…",
  "add": [{ "id": "rejected", "type": "csv.output" }], "move": { "rejected": { "x": 256, "y": 380 } },
  "addLinks": [{ "from": "types", "to": "rejected", "type": "error" }] }
```

| Feld | Unterschied zu `/workflows/edit` |
|---|---|
| `move`, `delete`, `add`, `rename`, `deleteLinks`, `notes` | wie dort, für Transforms (`transforms:`); `rename` ändert zusätzlich die Felder anderer Transforms, die den Transform nennen (Format `runnel-target` im Schema des Typs, z. B. `to` und `default` von `core.switch`, `else` von `core.filter`, auch bei Plugins) |
| `addLinks` | `from`, `to`, optional `type: error` (`data` ist der Standard und wird nicht geschrieben) |
| `updateLinks` | ändert den Typ: `[{"index": 1, "type": "error"}]`; `data` entfernt `type:` |
| `set` | `copies`, `distribution`, `maxErrors` (S17e) und `with.<name>` eines Transforms; zusätzlich setzt `list` ein Feld der Konfiguration auf eine Liste von Zuordnungen, je eine Zeile im Flow-Stil (S46): `{"id": "read", "field": "with.fields", "value": null, "list": [[{"key": "name", "value": "kdnr"}, {"key": "type", "value": "int"}]]}` → `- { name: kdnr, type: int }`; Texte mit `,` `[` `]` `{` `}` in Anführungszeichen; Werte in `list` dürfen auch Zahlen und `true`/`false` sein (E14a, z. B. `- { name: total, descending: true }`). `texts` setzt eine Liste von Texten, geschrieben als `[a, b]` (E14a, z. B. `groupBy`). Eine vorhandene Liste wird ersetzt, ohne `list`, `texts` und `value` entfernt |
| `setPipeline` | `description`, `settings.batchSize`, `settings.bufferSize`, `settings.strict`, `settings.onError`, `settings.maxErrors` (S17e) |
| `entries` | nur `parameters` (Pipelines haben keine Outputs) |

### Zusammengesetzte Actions (`/actions/edit`)

Wie `/workflows/edit`, für `*.action.yaml` (E44b1, ADR 0034): der Inhalt auf dem Canvas (`move`, `delete`, `add`,
`rename`, `addLinks`, `deleteLinks`, `updateLinks`, `set` wie dort), dazu der Kopf und die Felder des Aufrufs.
Eingefügt wird mit `paste` wie dort.

| Feld | Unterschied zu `/workflows/edit` |
|---|---|
| `setWorkflow` | Felder des Kopfs: `label` (Pflicht, `null` oder leer: `400`), `description`, `category`, `internal` (`true`/`false`; `false` entfernt das Feld), `errors`, `example` (mehrzeilig als `\|`-Block). Ein fehlendes Feld kommt an seine Stelle in der Reihenfolge des Formats (`kind`, `apiVersion`, `label`, `description`, `category`, `internal`, `with`, `outputs`, `errors`, `limits`, `example`) |
| `entries` | `list`: `with` oder `outputs` – Zuordnungen, deren Schlüssel der Name ist; `index` zählt in der Reihenfolge der Datei. `op` `add` hängt einen Eintrag im Block-Stil an (`type: string` bzw. `value: ""`), ein fehlendes `with:`/`outputs:` entsteht an seiner Stelle, `with: {}` wird ersetzt; `delete` entfernt mit dem letzten Eintrag den ganzen Schlüssel; `move` wie bei Parametern; `set` mit `field: name` benennt den Schlüssel um (Name aus Buchstaben, Ziffern, `-` und `_`, eindeutig, sonst `400`). Felder unter `with`: `name`, `type`, `description`, `required`, `default`, `enum`, `format`, `connectionTypes` (Liste von Texten), `example`; `default` und `example` dürfen auch Zahlen und `true`/`false` sein. Felder unter `outputs`: `name`, `type`, `description`, `value`. Ein einzeiliger Eintrag (`name: { … }`) wird neu geschrieben, mit seinem Kommentar; ein ganzer Block im Flow-Stil (`outputs: { … }`) lässt sich nicht ändern |

Antworten wie bei `/workflows/edit`; `422`, wenn die Datei nicht als zusammengesetzte Action lesbar ist, `400` für
andere Dateien.

### Kopieren und Einfügen (`/copy`, `paste`)

Kopieren und Einfügen auf dem Canvas (E16, Mockup `design/mockups/e16-copy-paste.html`), auch in zusammengesetzten
Actions und zwischen ihnen und Workflows. `/copy` gibt die gewählten Actions bzw. Transforms aus dem angezeigten
Text zurück – so, wie sie in der Datei stehen, mit den Links zwischen ihnen und ihren Positionen. Der Editor legt den Text in die Zwischenablage; er funktioniert damit über Dateien, Tabs
und Fenster hinweg und lässt sich auch in die YAML-Ansicht oder eine Mail einfügen.

```json
POST /api/v1/copy
{ "path": "pipelines/customers.pipeline.yaml", "content": "kind: Pipeline\n…", "ids": ["types", "active"] }

→ 200 { "text": "# Runnel: 2 transforms and 1 link from pipelines/customers.pipeline.yaml\ntransforms:\n  - id: types\n…",
        "steps": 2, "links": 1, "omitted": 2 }
```

`omitted` zählt die Links zu Schritten, die nicht kopiert wurden; sie fehlen im Text. Kommentare vor einem Eintrag und
Leerzeilen danach gehören nicht dazu. `notes` (Nummern in der Liste, ab 0) nimmt Notizen mit, auch ohne Schritte; die
Antwort zählt sie in `notes`, und `pasted.notes` sagt, wie viele am Ende der Liste angefügt wurden (E41a). Eingefügt wird mit `paste` an `/workflows/edit`, `/actions/edit` bzw.
`/pipelines/edit`, allein (nicht zusammen mit anderen Änderungen):

```json
POST /api/v1/pipelines/edit
{ "path": "pipelines/orders.pipeline.yaml", "content": "…",
  "paste": { "text": "# Runnel: 2 transforms …\ntransforms:\n…", "at": { "x": 256, "y": 328 } } }

→ 200 { "content": "…", "pasted": { "ids": ["types-2", "active"], "links": 1,
        "renamed": { "types": "types-2" }, "references": 0 } }
```

- Die Schritte werden **wie geschrieben** angehängt (Kommentare, Stil, mehrzeilige Texte bleiben), die Links im
  Flow-Stil. Links zu Schritten, die nicht im Text stehen, entfallen.
- **IDs:** Freie IDs bleiben; belegte bekommen `-2`, `-3` … (`types-2` wird zu `types-3`). Verweise unter den
  eingefügten Schritten folgen: in Workflows `results.<id>` und `results["<id>"]` in Ausdrücken `{{ … }}` (auch in
  `when` der Links; eine ID mit `-` wird mit Klammern geschrieben, in den Anführungszeichen, die den YAML-Wert der Zeile
  nicht beenden), in Pipelines die Ziel-Felder der Typen (Format `runnel-target`: `to` und `else` von `core.switch`,
  `else` von `core.filter`, Ziele von Plugins). `references` zählt die Änderungen.
- **Position:** `at` ist die linke obere Ecke der eingefügten Schritte (der Editor schickt die Mausposition); ohne
  `at` bleiben die Positionen, bei umbenannten IDs um 40 px versetzt.
- **Ablehnungen (`400`):** Actions in einer Pipeline bzw. Transforms in einem Workflow oder einer
  zusammengesetzten Action („Actions can't be pasted into a pipeline“), Text ohne Schritte („the clipboard holds no actions or transforms“), ein Eintrag ohne `id`, ein nicht
  unterstützter Link, mehr als 1 MiB Text. `/copy` lehnt unbekannte IDs, eine leere Auswahl und andere Dateien ab.

### Auswahl als Baustein speichern (`/extract`)

Die gewählten Actions eines Workflows werden zu einer neuen zusammengesetzten Action (ADR 0034); an ihre Stelle tritt
ein Schritt vom Typ `project.<name>` (E45, Mockup `design/mockups/e45-extract.html`). Was die Auswahl von außen
liest, wird ein Feld unter `with:`, das der neue Schritt übergibt; was später daraus gelesen wird, ein Output. Die
Links hängen am neuen Schritt. Ohne `save` schreibt der Server nichts und zeigt beide Dateien (Vorschau); mit `save`
schreibt er beide zusammen.

```json
POST /api/v1/extract
{ "path": "workflows/daily-import.workflow.yaml", "content": "kind: Workflow\n…",
  "file": "actions/unpack.action.yaml", "ids": ["extract", "list"], "label": "Unpack orders",
  "fields": { "params.DAY": { "name": "day" } }, "outputs": { "results.list.output": { "name": "files" } } }

→ 200 { "action": "# Moved from …\napiVersion: runnel/v1\nkind: Action\n…", "workflow": "kind: Workflow\n…",
        "fields": [{ "key": "params.DAY", "name": "day", "type": "string", "value": "{{ params.DAY }}",
                     "usedBy": [{ "step": "extract", "field": "target" }] } …],
        "outputs": [{ "key": "results.list.output", "name": "files", "type": "list", … }],
        "links": [{ "from": "download", "to": "unpack", "was": ["download → extract"] } …], "references": 3,
        "file": "actions/unpack.action.yaml", "errors": 0, "warnings": 0, "problems": [], "saved": false }
```

- **Anfrage:** `content` ist der Text im Editor (auch ungespeichert), `file` die neue Datei; ihr Name ist der des
  Bausteins (`name` darf fehlen, sonst muss er passen). `step` ist die ID des neuen Schritts (Standard: der Name),
  `description` kommt in den Kopf. `notes` (Nummern in der Liste, ab 0) verschiebt Notizen mit (E41a). `fields` und `outputs` benennen bzw. typisieren die gefundenen Werte über ihren
  `key`.
- **Typen:** aus den Parametern des Workflows, den Outputs der Actions im Katalog (ein Teil, den der Katalog nur über
  seine Einträge kennt, z. B. `output[].path`, ist eine Liste), sonst aus dem Schema des Felds, das den Wert empfängt;
  ein Secret ist ein Feld vom Typ `string` mit `format: secret`.
- **Prüfung:** die neue Datei wie mit `runnel validate` zusammen mit den anderen Bausteinen des Projekts, der geänderte
  Workflow gegen das Projekt mit dem neuen Baustein; `problems` nennt beide Dateien.
- **Speichern** (`save: true`, `etag` des gespeicherten Workflows, auf dem `content` beruht): unter der Sperre des
  Projekts zuerst die neue Datei, dann der Workflow; scheitert der zweite Schritt, wird die neue Datei wieder entfernt.
  Antwort wie die Vorschau mit `saved: true` und dem neuen `etag` des Workflows. Hat eine der Dateien Fehler, wird nicht
  gespeichert (`422`).
- **Ablehnungen:** `400` für eine ungültige Anfrage (unbekannte ID, leere Auswahl, Name oder Bezeichnung fehlt, `file`
  keine `*.action.yaml`, `path` kein Workflow, Pfad außerhalb des Projekts); `428` beim Speichern ohne `etag`; `409`,
  wenn der Workflow inzwischen geändert wurde oder ein Baustein des Namens schon existiert (auch in einem anderen
  Ordner); `413` über 10 MiB; `422` mit `reasons`, wenn sich die Auswahl nicht sauber verschieben lässt, z. B. die
  Start-Action, eine Lücke in der Auswahl (`select` nennt die Actions, die dazu gehören), ein Typ, den ein Baustein nicht
  nutzen darf (`http.response`), oder eine Liste bzw. ein Objekt von außen, das kein Feld unter `with:` aufnimmt:

```json
→ 422 { "error": "the selection cannot be saved as a building block",
        "reasons": [{ "text": "list lies between the selected actions but is not selected",
                      "hint": "A selection must be one connected piece: select it too.", "select": ["list"] }] }
```

## Aufrufer einer Pipeline (`/pipelines/callers`)

Für das Panel von `core.from-result` (S56c3, [ADR 0021](../adr/0021-unter-pipelines.md)): die Mappings
(`core.run-pipeline`) und seit S25c2 die Executors (`core.pipeline-executor`) des Projekts, die die Pipeline `path`
aufrufen; `type` nennt den Typ. Gelesen werden die gespeicherten Pipelines des
Projekts (derselbe begrenzte Durchlauf wie bei `/validate`); eine Datei, die sich nicht lesen lässt, fehlt, ebenso
Mappings mit `${…}` oder `{{ … }}` im Namen der Pipeline. `fields` sind die eingehenden Felder des Mappings **vor** den
Umbenennungen von `input` (Format wie `schemas` bei `/validate`); sie fehlen, wenn die aufrufende Pipeline Fehler hat.
`input` sind die Umbenennungen; der Editor setzt sie ein. Der Server schreibt nichts.

```json
GET /api/v1/pipelines/callers?path=pipelines/clean-city.pipeline.yaml

→ 200 { "callers": [
        { "path": "pipelines/customers-city.pipeline.yaml", "name": "customers-city", "transform": "city", "type": "core.run-pipeline",
          "fields": { "fields": [{ "name": "kdnr", "type": "int" }, { "name": "name", "type": "string" },
                                 { "name": "ort", "type": "string" }] },
          "input": [{ "name": "ort", "as": "city" }] } ] }
```

Ein ungültiger Pfad oder eine Datei, die keine Pipeline ist, gibt `400` mit `error`.

## Felder ermitteln (`/pipelines/fields`)

„Detect fields“ im Editor (S46, [ADR 0007](../adr/0007-typsystem-pipelines.md)): Ein Eingabe-Transform liest die ersten
Zeilen seiner Eingabe (höchstens 1.000) und schlägt Felder mit Typ und Format vor. Gelesen wird mit der Konfiguration
aus `content` (dem Text im Editor, gespeichert oder nicht); `${…}` werden mit den Standardwerten der Parameter, den
Variablen des Projekts und des Standard-Environments aufgelöst (wie ein Lauf ohne Werte). Welche Typen das können,
meldet `/catalog` mit `"detectFields": true` (zuerst `csv.input`). Der Server schreibt nichts; geschrieben wird mit
`/pipelines/edit` (`set` mit `list`).

```json
POST /api/v1/pipelines/fields
{ "path": "pipelines/customers.pipeline.yaml", "content": "kind: Pipeline\n…", "transform": "read" }

→ 200 { "source": [{ "name": "File", "value": "data/customers.csv" },
                   { "name": "Delimiter", "value": ";" }, { "name": "Header", "value": "first row" },
                   { "name": "Encoding", "value": "UTF-8" }],
        "rows": 4, "complete": true, "environment": "dev", "variables": false,
        "fields": [
          { "name": "kdnr", "type": "int", "values": ["4711", "4712", "4713", "4714"], "selected": true },
          { "name": "umsatz", "type": "string", "values": ["12.500,00", "0,00", "980,50", "k. A."], "selected": true,
            "warning": true, "note": "3 of 4 values are decimal (#.##0,00); “k. A.” in line 5 is not. Kept as text." } ] }
```

| Feld | Bedeutung |
|---|---|
| `source` | was gelesen wurde (Datei, Trennzeichen, Kopfzeile, Kodierung), zur Anzeige in dieser Reihenfolge |
| `rows`, `complete` | gelesene Zeilen; `complete`, wenn das alle Zeilen der Eingabe sind |
| `environment`, `variables` | Environment, dessen Variablen galten; `variables`, wenn die Konfiguration `${…}` enthält |
| `fields[]` | `name`, `type`, `format` (falls nötig), `values` (die ersten 5 Werte als Text, `""` für leer), `note` und `warning` (Begründung, z. B. warum eine Spalte Text bleibt) |
| `fields[].state` | nur wenn die Konfiguration schon `fields:` hat: `listed` (Typ und Format aus der Datei), `new` (nur in der Eingabe), `missing` (nur in der Datei); die Reihenfolge ist die der aufgeführten Felder, neue folgen |
| `fields[].selected` | Vorschlag zum Schreiben: ohne `fields:` alle, sonst die aufgeführten (die Liste wählt bei `csv.input` auch die gelesenen Spalten) |

Ein Typ wird nur vorgeschlagen, wenn **jeder** gelesene Wert passt (`int`, `decimal` auch mit `#.##0,00` oder
`#,##0.00`, `date` und `datetime` ISO oder `dd.MM.yyyy`, `bool`); sonst `string` mit Begründung. Zahlen mit führender
Null bleiben Text. Antworten: `404` für einen unbekannten Transform, `400` für Typen ohne Erkennung, `422`, wenn die
Pipeline oder das Projekt nicht lesbar ist, oder – mit `{"error", "baseDir"}` – wenn die Eingabe nicht lesbar ist
(relative Pfade beziehen sich auf `baseDir`, den Projektordner, ADR 0020).

## Plugins

Für die Plugin-Verwaltung im Editor (S52a, Mockup [`s52-plugins.html`](../../design/mockups/s52-plugins.html)).
Dieselben Freigaben wie `runnel plugins trust` ([PLUGINS.md](PLUGINS.md#freigabe)).

```json
GET /api/v1/plugins
→ 200 { "plugins": [ {
          "name": "iban", "version": "1.2.0", "namespace": "iban", "description": "Checks IBAN and BIC",
          "folder": "plugins/iban", "program": "bin/iban.exe", "executable": { "windows": "bin/iban.exe", "linux": "bin/iban" },
          "files": 4, "bytes": 6502400, "hash": "8b0d5e…41d2",
          "state": "trusted",
          "user": { "version": "1.2.0", "hash": "8b0d5e…41d2", "trusted": "2026-11-20T09:12:00Z", "current": true },
          "types": { "actions": [ { "type": "iban.check", "label": "Check IBAN", "description": "…" } ],
                     "transforms": [ … ], "connectionTypes": [ … ] },
          "uses": [ { "file": "workflows/sync.workflow.yaml", "kind": "action", "id": "verify", "type": "iban.check" },
                    { "file": "connections/bank.connection.yaml", "kind": "connection", "id": "bank", "type": "iban-registry" } ],
          "composite": { "types": [ "core.start", "http.request" ], "highlighted": [],
                         "hosts": [ "openiban.com" ], "callerHosts": false } } ],
        "serviceApprovals": true, "canTrust": true }
```

| Feld | Bedeutung |
|---|---|
| `state` | `trusted`, `not-trusted`, `changed` (seit der Freigabe geändert) oder `error` (nicht prüfbar oder startet nicht; Grund in `message`) |
| `hash` | SHA-256 des Plugin-Ordners jetzt – das, was eine Freigabe bestätigt |
| `user`, `service` | gespeicherte Freigabe des Kontos bzw. des Windows-Dienstes; `current: false`, wenn sich das Plugin seitdem geändert hat; fehlt ohne Freigabe |
| `program`, `executable` | Programm für diesen Rechner bzw. wie in `<name>.plugin.yaml`; beide fehlen bei einem Plugin nur mit zusammengesetzten Actions (ADR 0034) |
| `types` | Typen aus `describe`, nur bei `trusted`, dazu unter `actions` die zusammengesetzten Actions aus dem Plugin-Ordner, mit `file` (Datei relativ zum Projektordner, seit S129d). Runnel startet dafür freigegebene Plugins mit Programm, deren Typen noch nicht zwischengespeichert sind; andere startet es nie |
| `composite` | nur bei einem Plugin mit zusammengesetzten Actions, in jedem Zustand (auch ohne Freigabe), aus ihren Dateien gelesen (S129b): `types` der Schritte im Inhalt, davon `highlighted` die, die Programme oder Code ausführen oder mit Dateien arbeiten (`shell.*`, `core.script`, `file.*`, `archive.*`), `hosts` (feste Hosts der Adressen) `callerHosts` (ein Host kommt vom Aufrufer, aus `with:` oder einer Connection) und `files` (Zahl der gelesenen Bausteine, seit S129d); siehe [PLUGINS.md](PLUGINS.md#zusammengesetzte-actions) |
| `uses` | Schritte und Connections mit Typen des Plugins, aus den Dateien des Projekts gelesen, ohne das Plugin zu starten |
| `truncated` | `true`, wenn nicht alle Dateien des Projekts nach Verwendungen durchsucht wurden (zu viele oder zu große Dateien, nicht lesbarer Ordner); fehlt sonst |
| `serviceApprovals` | es gibt Freigaben für den Windows-Dienst (Windows) |
| `canTrust` | der Editor darf freigeben; `false`, wenn Runnel als Windows-Dienst läuft |

`POST /plugins/{name}/trust` mit `{"hash": "<hash aus der Liste>"}` gibt das Plugin für das Konto frei, unter dem
`runnel serve` läuft (nie für den Dienst), und antwortet mit dem Plugin wie in der Liste. Der Hash muss dem Stand jetzt
entsprechen: So gilt die Freigabe genau dem, was im Editor zu sehen war. Antworten: `400` ohne `hash`, `409`, wenn
sich das Plugin seitdem geändert hat, `404` unbekanntes oder fehlerhaftes Plugin, `403`, wenn Runnel als Windows-Dienst
läuft. `…/untrust` nimmt die Freigabe des Kontos zurück, `…/reload` verwirft den Zwischenspeicher und prüft und
startet das Plugin erneut (z. B. nach einem Fehler beim Start). Freigeben und Zurücknehmen stehen im Server-Log.

## Vorlagen (`/templates`)

Der Server holt den Katalog der Vorlagen ([ADR 0030](../adr/0030-vorlagen-katalog.md), seit E32a1) nur auf Anfrage
des Editors: `index.json` und die Dateien einer Vorlage über HTTPS von `--templates-url` bzw. `RUNNEL_TEMPLATES_URL`,
sonst vom Tag `v1` (`https://raw.githubusercontent.com/runnelhq/templates/v1/`); `off` schaltet den Katalog ab. Er
nutzt den Proxy der Umgebung (`HTTPS_PROXY`) und die Zertifikate des Systems, der `User-Agent` ist nur
`runnel/<version>`. Grenzen: 10 s je Anfrage, `index.json` höchstens 256 KiB und 200 Vorlagen, je Datei 1 MiB, je
Vorlage 50 Dateien und 4 MiB; Weiterleitungen nur zum selben Host. Eine Vorlage, deren Datei nicht zu Größe und
SHA-256 aus `index.json` passt, wird nicht angelegt. Nicht angeboten werden Vorlagen mit Fehlern in `index.json`
(Pfade mit `..`, falsche Endungen, Grenzen; im Server-Log), mit `minVersion` über der laufenden Version (ein
Entwicklungsbuild bietet alle an) und mit `.environment.yaml`. Kennt der Server das `format` von `index.json`
nicht, bietet er keinen Katalog an.

Zwischenspeicher im Ordner der Run-Historie unter `templates/` (`--history-dir`, Standard
`%LOCALAPPDATA%\runnel\history\templates`): `index.json` mit `ETag` und die Dateien nach ihrer SHA-256. Der Server
fragt den Katalog höchstens einmal am Tag (`If-None-Match`); scheitert die Anfrage, nutzt er den zwischengespeicherten
Stand und fragt erst nach 5 Minuten wieder.

`GET /templates` antwortet immer `200`:

```json
{
  "checked": "2026-12-17T08:00:00Z",
  "templates": [
    {"id": "csv-to-database", "name": "CSV to database", "description": "Reads a CSV file, …", "kind": "solution", "minVersion": "v0.1.0-alpha.23"}
  ]
}
```

- `kind`: `workflow`, `pipeline` oder `solution` (mehrere Dateien).
- `offline: true`: Der Katalog war nicht erreichbar; die Vorlagen sind der zwischengespeicherte Stand von `checked`.
- `problem`: Satz ohne interne Angaben, warum es keine Vorlagen gibt (nicht erreichbar und nichts zwischengespeichert,
  neueres Format); Einzelheiten im Server-Log. `templates` ist dann leer.
- `off: true`: Der Katalog ist abgeschaltet.

`GET /templates/{id}` liefert die Vorlage mit Inhalt:

```json
{
  "id": "open-meteo", "name": "Open-Meteo weather", "description": "…", "kind": "solution", "minVersion": "v0.1.0-alpha.23",
  "recipe": "# Open-Meteo weather\n…",
  "files": [{"path": "{name}/{name}.connection.yaml", "content": "kind: Connection\n…"}, {"path": "{name}/{name}.workflow.yaml", "content": "…"}],
  "variables": [{"name": "OPEN_METEO_URL", "description": "Base address of the Open-Meteo API", "default": "https://api.open-meteo.com/v1/", "exists": false}],
  "secrets": [],
  "main": "{name}/{name}.workflow.yaml"
}
```

`files` in der Reihenfolge von `template.yaml`, Pfade relativ zum Projekt mit `{name}`; `main` ist der erste
Workflow, sonst die erste Pipeline. `404` (`template_not_found`), wenn der Katalog die Vorlage nicht anbietet oder
abgeschaltet ist; `502` (`template_unavailable`), wenn eine Datei nicht geladen werden kann, nicht zu `index.json` passt
oder `template.yaml` nicht zu den Dateien passt – Einzelheiten im Server-Log. Seit E32a2 sagt `exists` je Variable, ob
`project.yaml` sie schon hat (dann bleibt ihr Wert), und `secrets` nennt die Secrets aus `${secret:…}` in den Dateien
mit ihrem Zustand je Environment wie bei `GET /secrets` (ohne `uses`). Eine Vorlage mit einem
Trigger ohne `enabled: false` gilt als fehlerhaft (`502`).

`POST /templates/{id}` legt die Vorlage im Projekt an (E32a2): `{"name": "weather", "dryRun": false}`. Der Name ersetzt
`{name}` in Pfaden und Inhalt – nicht in `{{name}}`, das bleibt ein Ausdruck –; erlaubt sind Kleinbuchstaben, Ziffern
und einzelne Bindestriche, am Anfang ein Buchstabe, höchstens 40 Zeichen (sonst `400` `invalid_name`). Angelegt wird
ganz oder gar nicht und nichts wird überschrieben: Gibt es eine der Dateien schon oder hat das Projekt einen Baustein
derselben Art mit diesem Namen ([ADR 0032](../adr/0032-einheitliche-dateien-und-namen.md)), antwortet der Server `409`
(`template_conflict`) mit `conflicts` und schreibt nichts. Variablen, die `project.yaml` fehlt, werden mit ihrem
Standardwert zeilengenau ergänzt (Kommentare bleiben); vorhandene bleiben unverändert. Scheitert ein Schreiben, entfernt
der Server die schon geschriebenen Dateien und neuen Ordner wieder. Nichts wird ausgeführt; Trigger sind aus.

```json
{
  "created": true,
  "files": ["weather/weather.connection.yaml", "weather/weather.workflow.yaml"],
  "variables": ["OPEN_METEO_URL"],
  "projectYaml": "kind: Project\n…",
  "main": "weather/weather.workflow.yaml"
}
```

`201` nach dem Anlegen; mit `dryRun: true` `200` mit `created: false` und denselben Angaben, Konflikte in `conflicts`
(`[{"path": "…", "message": "…"}]`), ohne zu schreiben – so zeigt der Dialog vorher, was entsteht. `projectYaml` ist
der neue Text von `project.yaml`, wenn sich die Datei ändert. `422` (`project_invalid`), wenn `project.yaml` nicht
lesbar ist; `404` und `502` wie bei `GET`.

## Datenvorschau (`/preview`)

„Preview data“ im Editor (S44): Die Pipeline läuft bis zu einem Transform – nur er und die Transforms davor –, jede
Eingabe liest höchstens `limit` Datensätze (Standard 100, höchstens 1.000; mit `copies` alle Kopien zusammen). Ausgaben (Kategorie `output`, z. B.
`csv.output`) laufen nicht, **es wird nichts geschrieben**; die Transforms nach dem gewählten nehmen nur die
Datensätze seiner Links auf. Gelesen wird `content` (der Text im Editor, gespeichert oder nicht); Parameter und
Environment wie bei `POST /runs`. Die Vorschau ist kein Lauf: Sie erscheint nicht unter `/runs` und nicht in
`/events`.

```json
POST /api/v1/preview
{ "path": "pipelines/customers.pipeline.yaml", "content": "kind: Pipeline\n…", "transform": "types",
  "limit": 100, "environment": "dev", "params": { "BATCH": "42" } }

→ 200 { "status": "succeeded", "durationMs": 6, "limit": 100,
        "counts": { "read": { "read": 0, "written": 4 }, "types": { "read": 4, "written": 3, "errors": 1 } },
        "links": { "0": { "rows": 4, "fields": [ … ], "records": [ … ] },
                   "1": { "rows": 1, "fields": [ { "name": "kdnr", "type": "string" }, …, { "name": "_error", "type": "string" } ],
                          "records": [ [ "4714", "Klein KG", "k. A.", "Essen", "", "field \"umsatz\": …", "umsatz", "types" ] ] } },
        "output": { "rows": 3, "fields": [ { "name": "kdnr", "type": "int" }, { "name": "umsatz", "type": "decimal" }, … ],
                    "records": [ [ 4711, 12500, … ] ] } }
```

| Feld | Bedeutung |
|---|---|
| `status`, `error`, `failedAt` | `succeeded`, `failed` (mit Meldung und dem Transform, an dem die Vorschau stehen blieb) oder `cancelled` (nach einer Minute abgebrochen) |
| `counts` | gelesene, weitergegebene und an Fehler-Links gegebene Datensätze des gewählten Transforms und der Transforms davor |
| `links` | je Link (Index in `links:`), der gelaufen ist: `rows` (Datensätze über den Link) und die ersten `limit` Datensätze als `fields` (Name, Typ des ersten Werts, der nicht null ist) und `records` (Werte in der Reihenfolge der Felder; Zahlen als JSON-Zahlen, Dezimalzahlen exakt, Datum ISO 8601, `null` für fehlende Werte) |
| `output` | dasselbe für die Ausgabe des gewählten Transforms (alle Datensätze, die er weitergibt) |

Antworten: `422` mit `problems` (Format wie `/validate`), wenn die Pipeline Fehler hat, `422` für einen unbekannten
Transform, `429`, wenn schon zwei Vorschauen laufen, `400` für andere Dateien.

## Tests ausführen (`/tests/run`)

„Run test“ im Editor (E46b, [ADR 0033](../adr/0033-tests-workflows-pipelines.md)): Der Server führt eine Testdatei
aus wie `runnel test` – gespeichert, nicht der Text im Editor –, ohne Run-Historie, Trigger und Fehler-Workflow; der
Test erscheint nicht unter `/runs` und nicht in `/events`. Mit `"accept": true` liefert ein gescheiterter Test
zusätzlich die Dateien, die `runnel test --update` ändern würde, mit ihrem neuen Inhalt; **geschrieben wird nichts**,
der Editor speichert sie über `PUT /files/{path}`. Das Environment ist das der Anfrage, sonst das der Testdatei, sonst
das des Servers.

```json
POST /api/v1/tests/run
{ "path": "tests/wrong-gross.test.yaml", "environment": "dev", "accept": true }

→ 200 { "file": "tests/wrong-gross.test.yaml", "name": "wrong-gross", "description": "Shows the differences …",
        "target": { "kind": "pipeline", "name": "orders", "path": "pipelines/orders.pipeline.yaml" },
        "setup": { "inputs": [ { "id": "read", "records": 3 } ], "notRun": [ { "id": "write", "type": "csv.output" } ] },
        "status": "failed", "durationMs": 1, "diffCount": 2,
        "diffs": [ { "transform": "write", "row": 1, "kind": "value", "field": "gross", "expected": 180, "got": 178.5 }, … ],
        "records": [ { "transform": "write", "order": "exact", "fields": [ "nr", "customer", "amount", "gross" ],
                       "expected": 1, "got": 2,
                       "rows": [ { "mark": "diff", "fields": [ "gross" ],
                                   "expected": { "nr": 2, "customer": "Bob", "amount": 150, "gross": 180 },
                                   "got": { "nr": 2, "customer": "Bob", "amount": 150, "gross": 178.5 } },
                                 { "mark": "extra", "got": { "nr": 4, "customer": "Dee", "amount": 100, "gross": 119 } } ] } ],
        "log": [ { "time": "2026-12-15T14:28:38.321Z", "level": "info", "msg": "pipeline \"orders\" started" }, … ],
        "changes": [ { "path": "tests/wrong-gross.test.yaml", "content": "# Fails on purpose …", "transforms": [ "write" ] } ] }
```

| Feld | Bedeutung |
|---|---|
| `status` | `passed`, `failed` oder `error` (der Test konnte nicht laufen) wie bei `runnel test --json` |
| `target` | Workflow oder Pipeline des Tests mit ihrer Datei (`path` fehlt, wenn sie nicht gefunden wird); fehlt, wenn die Testdatei nicht lesbar ist |
| `setup` | was die Testdatei gibt, für die Zusammenfassung im Editor: `inputs` (je Transform mit Testdaten die Zahl der Datensätze in `records` – aus der Testdatei oder `file` –, bzw. `path`, den die Quelle selbst liest), `notRun` (Ziele der Pipeline mit Typ, die im Test nichts schreiben), `mocks` (IDs), `allowExternal` und bei Workflows `expect` (`status`, `outputs`, `ran`, `skipped` wie in der Datei); fehlt, wenn die Testdatei nicht lesbar ist |
| `error`, `problems` | warum der Test nicht lief oder sein Lauf scheiterte; `problems` (Format wie `/validate`) für Fehler mit Stelle in einer Datei, z. B. ein Schritt ohne Mock, der nach außen wirkt |
| `diffs`, `diffCount` | die Unterschiede wie bei `runnel test --json` (höchstens 1.000, `diffCount` zählt alle) |
| `records` | nur Pipelines: je Transform unter `expect` die erwarteten und erhaltenen Datensätze Zeile für Zeile; `mark` ist `same`, `diff` (`fields` unterscheiden sich), `missing` (nur `expected`) oder `extra` (nur `got`); bei `order: any` in der Reihenfolge der erwarteten, gleiche auch innerhalb der Toleranz; `fields` in der Reihenfolge der erhaltenen Datensätze; höchstens 500 Zeilen je Transform, `more` zählt den Rest; Werte von Secrets maskiert |
| `runStatus`, `outputs`, `steps` | nur Workflows, wenn der Vergleich lief: `success` oder `failed`, die Outputs des Laufs und je Schritt, der begann oder übersprungen wurde, wie er endete (`succeeded`, `failed`, `skipped` …); Mocks enden wie echte Schritte |
| `log` | Zeilen des Laufs ohne Details (wie `runnel test` ohne `-v`), höchstens 500 (`logTruncated`), je Zeile höchstens 2.000 Zeichen |
| `changes`, `notAccepted` | nur mit `accept` und bei `failed`: je Datei `path` (relativ zum Projekt), neuer `content` und was er enthält (`transforms` bzw. `outputs`); `notAccepted` sagt, warum nichts oder nicht alles übernommen wird (z. B. ein anderer Status) |

Grenzen: höchstens zwei Tests gleichzeitig (`429`), höchstens fünf Minuten je Test unabhängig von seinem `timeout`
(dann `status: error`), Anfrage höchstens 64 KiB (`413`). Antworten: `400` für andere Dateien als `*.test.yaml` und
ungültige Pfade, `404`, wenn die Datei fehlt; eine Testdatei mit Fehlern gibt `200` mit `status: error` und
`problems`.
