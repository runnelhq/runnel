# ADR 0035: Trigger nach einem anderen Lauf

- **Status:** Angenommen
- **Datum:** 2026-12-15
- **Bezug:** [ADR 0006 – Ausdruckssprache](0006-ausdruckssprache.md), [ADR 0017 – Sub-Workflows](0017-sub-workflows.md),
  [ADR 0018 – HTTP-Trigger](0018-http-trigger.md), [ADR 0026 – Run-Historie](0026-run-historie.md),
  [ADR 0027 – Fehler-Workflow](0027-fehler-workflow.md), [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0031 – Environment des Servers](0031-environment-des-servers.md),
  [ADR 0032 – Einheitliche Dateien und Namen](0032-einheitliche-dateien-und-namen.md),
  [ADR 0034 – Zusammengesetzte Bausteine](0034-zusammengesetzte-bausteine.md); Issues #628, #491 (S74)

## Kontext

Viele Abläufe bestehen aus mehreren Workflows und Pipelines, die nacheinander laufen sollen: erst importieren, dann
abgleichen, dann einen Bericht schicken. Heute gibt es dafür zwei Wege, und beide passen nicht immer:

- **Aufruf im Workflow** (`core.run-workflow`, `core.run-pipeline`, ADR 0017): Der erste Workflow muss den zweiten
  kennen. Wer einen Bericht an einen bestehenden Import hängen will, muss den Import ändern, und der Aufrufer wartet,
  bis der Aufgerufene fertig ist. Der Aufgerufene gehört zum selben Lauf und hat keine eigenen Trigger-Einstellungen
  (`overlap`, Environment).
- **Zeitplan mit Abstand** (zwei `cron`-Trigger, 02:00 und 03:00): rät, wie lange der erste Lauf dauert, und startet
  den zweiten auch dann, wenn der erste scheiterte.

Der Fehler-Workflow (ADR 0027) ist ein Sonderfall „nach einem fehlgeschlagenen Lauf“: Er steht in `settings.onError`
des Auslösers, bekommt die Daten als Parameter `FAILED_…` und läuft nur bei Fehlern.

Gesucht ist ein Trigger, der einen Workflow oder eine Pipeline startet, **nachdem ein anderer Lauf geendet hat** – ohne
den anderen zu ändern, mit dessen Ergebnis als Daten. Die Entscheidungen dazu stehen in #491 (Kommentare vom
2026-12-12 und 2026-12-13); diese ADR hält sie fest.

| Variante | Vorteil | Nachteil |
|---|---|---|
| A: Aufruf am Ende des Auslösers (`core.run-workflow` mit Bedingung) | gibt es schon | Auslöser muss das Ziel kennen; gleicher Lauf, kein eigenes `overlap` |
| B: Liste der Folge-Workflows im Auslöser (`settings.then: […]`) | an einer Stelle sichtbar | Auslöser ändern; vermischt Ablauf und Betrieb wie `onError` |
| **C: eigener Trigger-Typ `after` im Ziel-Projekt** | Auslöser bleibt unverändert; Trigger-Datei wie bei Zeitplänen; `overlap`, `environment`, `enabled` wie gewohnt | neue Ausführungssemantik: Läufe starten Läufe (Ketten, Kreise, Last) |

Gewählt ist **C**. Ketten, Kreise und Last regelt die Entscheidung unten.

## Entscheidung

### 1. Trigger-Typ `after`

```yaml
# triggers/report-after-import.trigger.yaml – Name report-after-import
kind: Trigger
apiVersion: runnel/v1
type: after
workflow: send-report         # Ziel wie bei jedem Trigger (oder pipeline: <name>)
environment: prod             # wie bei anderen Triggern (ADR 0031)
params:
  IMPORTED: "{{ trigger.run.outputs.count }}"
enabled: true
with:
  workflow: nightly-import    # Auslöser über den Namen (ADR 0032); oder pipeline: <name> (genau eines)
  status: [succeeded, failed] # Standard: [succeeded]
  overlap: skip               # skip (Standard) | allow
```

- Der **Auslöser** steht unter `with.workflow` oder `with.pipeline` (genau eines), als Name nach ADR 0032. Das **Ziel**
  ist wie bei allen Triggern das `workflow:` bzw. `pipeline:` der Trigger-Datei.
- `with.status` ist eine Liste aus `succeeded`, `failed` und `cancelled`; Standard ist `[succeeded]`. `cancelled` ist
  ein eigener Zustand (ein abgebrochener Lauf ist nicht „fehlgeschlagen“); ein `any` gibt es nicht, alle drei werden
  ausdrücklich genannt. Eine leere Liste ist ein Fehler.
- `with.overlap` wie bei den anderen Triggern: `skip` startet nicht, solange ein Lauf dieses Triggers noch läuft.
- Unbekannte Felder unter `with` sind wie bei allen Triggern ein Fehler.
- Die Trigger-ID in der Historie ist `after:<name>` (wie `cron:<name>`).

### 2. Welche Läufe auslösen

- Nur im **Server und im Dienst** (`runnel serve`, Windows-Dienst), wie alle Trigger. `runnel run` löst keine
  `after`-Trigger aus; `runnel triggers` listet sie (ohne nächsten Zeitpunkt, mit dem Auslöser).
- Es lösen alle **beendeten Läufe des Servers** aus, deren Workflow bzw. Pipeline der Auslöser ist und deren Status in
  `with.status` steht: Läufe aus anderen Triggern (Zeitplan, Intervall, Ordner, HTTP) und Läufe aus `after`-Triggern selbst
  (damit sind Ketten möglich, siehe 4).
- **Nicht** auslösen: Läufe aus dem Editor (Probeläufe, Vorschau, Tests nach ADR 0033; in der Historie ohne Trigger) und Fehler-Workflows
  (ADR 0027). Aufgerufene Workflows und Pipelines (`core.run-workflow`, `core.run-pipeline`) und zusammengesetzte
  Actions (ADR 0034) sind Teil des äußeren Laufs und lösen nicht einzeln aus; es zählt nur der äußere Lauf.
- Ein Lauf, der nicht startete (z. B. fehlendes Secret), endet mit `failed` und löst mit `failed` aus.
- Der Auslöser muss im selben Projekt liegen. Das Environment des Auslösers spielt keine Rolle; das Ziel läuft im
  Environment des Triggers (ADR 0031).

### 3. Mehrere Trigger, Fehler-Workflow

- Hören mehrere `after`-Trigger auf denselben Lauf, starten ihre Ziele **gleichzeitig**, jedes nach seinem eigenen
  `overlap`. Eine Reihenfolge gibt es nicht; wer eine braucht, baut eine Kette.
- `after`-Trigger sind **unabhängig von `settings.onError`**: Scheitert ein Lauf, startet der Fehler-Workflow (ADR 0027)
  und zusätzlich jeder `after`-Trigger mit `failed`.
- Warten auf **mehrere** Läufe („nach A und B“) gehört nicht dazu; bei Bedarf ein eigenes Issue.

### 4. Kreise und Tiefe

- **Kreise** (A startet nach B, B nach A; auch über mehrere Trigger; auch ein Trigger auf seinen eigenen Auslöser)
  sind ein **Fehler** in `runnel validate`, im Editor und beim Laden der Trigger im Server. Ein Trigger in einem Kreis
  wird nicht aktiv; die Meldung nennt den Kreis (`a → b → a`). Berücksichtigt werden nur aktive Trigger
  (`enabled: true`, passendes Environment), und nur über `after`: Ein Aufruf mit `core.run-workflow` bildet keinen Kreis
  im Sinne dieser ADR.
- Zur Laufzeit ist die **Tiefe einer Kette auf 10** begrenzt (wie verschachtelte Aufrufe und zusammengesetzte Actions):
  Der Lauf, der der elfte in einer Kette wäre, startet nicht; das Server-Log meldet das mit der Kette der Namen. Die
  Grenze fängt Kreise ab, die die statische Prüfung nicht sieht (z. B. Dateien, die während eines Laufs geändert
  werden).

### 5. Daten des auslösenden Laufs: `trigger.run`

Das Ziel bekommt den auslösenden Lauf als neue Wurzel `trigger` in Ausdrücken (ADR 0006), in `params:` der
Trigger-Datei und im Ziel selbst:

| Feld | Typ | Inhalt |
|---|---|---|
| `trigger.run.id` | string | ID des auslösenden Laufs (leer, wenn er nicht startete) |
| `trigger.run.name` | string | Name des Workflows bzw. der Pipeline |
| `trigger.run.path` | string | Pfad der Datei, relativ zum Projekt |
| `trigger.run.status` | string | `succeeded`, `failed` oder `cancelled` |
| `trigger.run.trigger` | string | Trigger des auslösenden Laufs, z. B. `cron:nightly`, `http:orders` |
| `trigger.run.started` | date | Start |
| `trigger.run.finished` | date | Ende |
| `trigger.run.action` | string | erste fehlgeschlagene Action bzw. erster fehlgeschlagener Transform; nur bei `failed` |
| `trigger.run.error` | string | Fehlertext, **maskiert** (Secrets wie im Log); nur bei `failed` |
| `trigger.run.outputs` | map | Outputs des Workflows; bei Pipelines leer |
| `trigger.run.counts` | map | bei Pipelines die Zähler je Transform (`read`, `written`, `errors`); bei Workflows leer |

- `trigger` ist `nil`, wenn der Lauf nicht von einem `after`-Trigger oder als Fehler-Workflow gestartet wurde (wie
  `request` beim HTTP-Trigger; der Mail-Trigger setzt `trigger.mail`, siehe [ADR 0037](0037-trigger-neue-mails.md)); Ausdrücke prüfen das mit `trigger?.run?.…`.
- Die Werte sind Daten, nie Ausdruck oder `${…}`.
- Mit 1.1 wird `trigger.run` Teil der Zusagen nach ADR 0029 (neue Wurzel in `runnel catalog --expressions` und
  `GET /api/v1/expressions`), ebenso der Trigger-Typ `after` mit seinen Feldern.

### 6. Fehler-Workflow und `FAILED_…`

Fehler-Workflows (`settings.onError`, ADR 0027) bekommen dieselben Daten als `trigger.run.…` (mit `status: failed`).
Die Parameter `FAILED_…` bleiben in 1.1 **unverändert** und werden **später abgekündigt** – in einem eigenen Schritt
nach ADR 0029: Warnung von `validate`, Hinweis in Doku und CHANGELOG unter „Abgekündigt“, Entfernen frühestens in 2.0.

| Parameter (ADR 0027) | Ersatz |
|---|---|
| `FAILED_RUN` | `trigger.run.id` |
| `FAILED_PATH` | `trigger.run.path` |
| `FAILED_NAME` | `trigger.run.name` |
| `FAILED_ACTION` | `trigger.run.action` |
| `FAILED_ERROR` | `trigger.run.error` |
| `FAILED_TRIGGER` | `trigger.run.trigger` |
| `FAILED_STARTED` | `trigger.run.started` (Datum statt Text in RFC 3339) |
| `FAILED_FINISHED` | `trigger.run.finished` (Datum statt Text in RFC 3339) |

### 7. Historie und Umbenennen

- Der gestartete Lauf trägt in der Historie den Trigger `after:<name>` und als Eltern-Lauf (`parent_id`, ADR 0026)
  die ID des Auslösers. Die Liste der Läufe im Editor zeigt den Eltern-Lauf wie beim Fehler-Workflow.
- Umbenennen oder Verschieben im Editor passt `with.workflow` bzw. `with.pipeline` an wie die anderen Verweise über
  Namen (`internal/server/files/rename.go`).

## Sicherheit

- **Kettenreaktionen:** Ein Lauf kann über Trigger weitere Läufe starten. Kreise sind statisch ein Fehler, die Tiefe
  ist zur Laufzeit auf 10 begrenzt (4).
- **Last:** Jeder Start geht durch die bestehenden Grenzen des Servers für gleichzeitige Läufe und durch `overlap` des
  Triggers; ein Trigger startet je auslösendem Lauf höchstens einen Lauf. Viele Trigger auf denselben Auslöser sind
  sichtbar in der Trigger-Liste und vervielfachen die Läufe nur um ihre Anzahl.
- **Daten von außen:** `trigger.run.outputs` kann Werte enthalten, die der Auslöser von außen bekam (z. B. über einen
  HTTP-Trigger). Sie bleiben Daten wie `request` (ADR 0018) und werden nie als Ausdruck ausgewertet.
- **Secrets:** `trigger.run.error` ist maskiert wie der Fehlertext im Log; Secrets des Auslösers gehen nicht an das
  Ziel über. Das Ziel bekommt nur die Secrets, die es selbst nutzt.
- **Neue Angriffsfläche** ist keine Netzwerk-Schnittstelle; ausgelöst wird nur durch Läufe im Server. Eintrag im
  [Bedrohungsmodell](../BEDROHUNGSMODELL.md) (4.3).

## Konsequenzen

- Ketten aus Workflows und Pipelines entstehen ohne Änderung am Auslöser; der Ablauf steht in Trigger-Dateien.
- Der Fehler-Workflow und `after` mit `failed` überschneiden sich. Der Fehler-Workflow bleibt für „bei jedem Fehler
  dieses Workflows“ im Workflow selbst, `after` für „danach, von außen angehängt“. Beide bekommen dieselben Daten.
- Neue Zusagen nach ADR 0029: Trigger-Typ `after`, Wurzel `trigger` in Ausdrücken.
- Umsetzung in #491 (S74), bei Bedarf geteilt (Server vor Editor).

## Abstimmung

Entscheidungen aus #491 (2026-12-12 und 2026-12-13). In der Abstimmung des Entwurfs (#724, 2026-12-15) bestätigt:

- Pipelines liefern `trigger.run.counts` mit den Zählern je Transform (`read`, `written`, `errors`).
- `trigger` steht auch in Pipelines als Ziel zur Verfügung, wie `run`.
