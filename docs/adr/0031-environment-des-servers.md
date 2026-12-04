# ADR 0031: Environment des Servers

- **Status:** Angenommen
- **Datum:** 2026-12-04
- **Bezug:** [ADR 0018 – HTTP-Trigger](0018-http-trigger.md), [ADR 0022 – Connections und Secrets](0022-connections-secrets.md),
  [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md); Konzept Kap. 2.5 (Environment & Variablen);
  Roadmap S84

## Kontext

Ein Projekt liegt in Git und wird auf mehreren Rechnern betrieben, z. B. auf einem Test- und einem Produktivserver, je
mit einem Windows-Dienst. Welches Environment ein Lauf bekommt, steht heute nur im Projekt:

- `environment:` im Trigger – fest für diesen Trigger, auf jedem Rechner;
- sonst `defaultEnvironment` aus `project.yaml` – ebenfalls fest, reiner Text ohne Variablen.

Der Dienst selbst kann nicht sagen, welches Environment er ist. Damit läuft ein Trigger mit `environment: prod` auch auf
dem Testrechner gegen `prod`, und Trigger ohne Environment laufen überall mit demselben Standard. Der einzige Ausweg wäre
eine eigene `project.yaml` je Rechner, gegen die Idee des Projekts als Einheit in Git. Die Secrets sind dagegen schon je
Rechner getrennt (lokaler Store des Dienstes, ADR 0022). Der Maintainer wertet das als Fehler (2026-12-04).

Eine Abkündigung von `environment:` im Trigger ist nicht nötig: Projekte haben bewusst Trigger mit und ohne
Environment. Das Feld bekommt eine klare Bedeutung – „dieser Trigger gehört zu diesem Environment“ –, und der Server
entscheidet, welches Environment er ist.

## Entscheidung

### 1. Schalter `--environment` am Server

`runnel serve`, `runnel service install` (weitergereicht an `service run`) und `runnel triggers` bekommen
`--environment <name>`. Ohne den Schalter ändert sich nichts.

Mit dem Schalter gilt für diesen Server:

| Trigger | Server ohne `--environment` | Server mit `--environment prod` |
|---|---|---|
| ohne `environment:` | läuft mit `defaultEnvironment` des Projekts | läuft mit `prod` |
| `environment: prod` | läuft mit `prod` | läuft mit `prod` |
| `environment: test` | läuft mit `test` | **nicht aktiv**: geladen und angezeigt, startet keine Läufe |

### 2. Standard für alle Läufe dieses Servers

Das Environment des Servers ersetzt auf diesem Server `defaultEnvironment` des Projekts für jeden Lauf, der keines
nennt: Trigger ohne `environment:`, Läufe aus dem Editor und über `POST /runs` ohne `environment`. Ein ausdrücklich
gewähltes Environment bleibt möglich (Lauf von Hand im Editor, „Run target now“ mit dem Environment des Triggers).
Aufrufe anderer Workflows und Pipelines und der Fehler-Workflow laufen wie bisher im Environment des aufrufenden
Laufs. `runnel run` ist nicht betroffen (dort gibt es `--environment` schon).

### 3. Nicht aktive Trigger

Ein Trigger eines anderen Environments wird wie bisher geladen und geprüft, aber nicht geplant: kein Zeitpunkt, kein
Nachholen (`catchUp`), keine Abfrage des Ordners, keine Route im Listener der HTTP-Trigger (eine Anfrage bekommt `404`
wie eine unbekannte Adresse). Er zählt nicht als aktiver Trigger.

HTTP-Trigger verschiedener Environments dürfen dieselbe Route haben: Die Prüfung auf Überschneidungen vergleicht nur
Trigger, die zusammen aktiv sein können (gleiches Environment oder eines ohne Environment).

### 4. Prüfung beim Start

Nennt `--environment` ein Environment, das es im Projekt nicht gibt, startet der Server nicht (Fehler mit den
vorhandenen Namen, wie bei `runnel run --environment`), der Dienst meldet es in der Ereignisanzeige. Wird die Datei des
Environments später entfernt, scheitern die Läufe wie heute mit „environment not found“. Secrets der Trigger ohne
eigenes Environment prüft der Server gegen sein Environment.

### 5. Anzeige

- `GET /api/v1/triggers` nennt `environment` (das des Servers) und je nicht aktivem Trigger `inactive` mit dem Grund,
  z. B. `"inactive": "for environment test; this server runs prod"`.
- `GET /api/v1/health` nennt unter `scheduler` das Environment und die Zahl der nicht aktiven Trigger.
- `runnel triggers --environment prod` zeigt, welche Trigger auf so einem Server aktiv wären; `runnel service install`
  gibt das Environment aus, die Seite des Dienstes ohne Editor (E37) wiederholt den Schalter im Befehl zum
  Neuinstallieren.
- Im Editor ersetzt das Environment des Servers den Standard bei Läufen von Hand (über das vorhandene Feld
  `defaultEnvironment` der Projektinfo). Eine eigene Anzeige nicht aktiver Trigger im Editor folgt nach einem Mockup
  (Backlog E38).

## Konsequenzen

- Ein Projekt, mehrere Rechner: `service install --environment test` auf dem Testrechner, `--environment prod` auf dem
  Produktivrechner; jeder führt seine Trigger und die ohne Environment aus.
- Rein additiv (ADR 0029): neuer Schalter, neue Felder in den Antworten; ohne Schalter bleibt das Verhalten gleich.
- Mehrere Environments auf einem Rechner gehen mit mehreren Diensten (`--name`, eigener Port).
- `runnel validate` bleibt unverändert: Es prüft weiterhin jedes Environment des Projekts.

## Sicherheit

Keine neue Netzwerk- oder Sicherheitsgrenze. Der Schalter wählt nur, welche vorhandenen Environments und damit welche
Variablen und Secrets der Server für seine Läufe nutzt; das legt wie bisher derjenige fest, der den Server startet bzw.
den Dienst installiert (Administrator). Nicht aktive HTTP-Trigger öffnen keine Route.
