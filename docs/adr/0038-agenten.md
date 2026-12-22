# ADR 0038: Agenten

- **Status:** Vorgeschlagen
- **Datum:** 2026-12-22
- **Bezug:** [ADR 0012 – KI-Fähigkeit](0012-ki-faehigkeit.md) (präzisiert die Abschnitte 2, 5 und 6),
  [ADR 0017 – Sub-Workflows](0017-sub-workflows.md), [ADR 0026 – Run-Historie](0026-run-historie.md),
  [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0033 – Tests](0033-tests-workflows-pipelines.md),
  [ADR 0034 – Zusammengesetzte Bausteine](0034-zusammengesetzte-bausteine.md), [ADR 0036 – MCP](0036-mcp.md),
  [ADR 0037 – Modell-Anbieter und Sprachmodelle](0037-modell-anbieter-sprachmodelle.md); Konzept
  [KI-FUNKTIONEN.md](../KI-FUNKTIONEN.md) (S146, E50); Issues #832 (#863, #864), #833, #834 (#865, #866, #867)

## Kontext

Ein Agent ist ein Sprachmodell, das selbst entscheidet, welche Werkzeuge es in welcher Reihenfolge aufruft, bis es
antworten kann. ADR 0012 sieht dafür die Action `ai.agent` vor, Workflows als Werkzeuge, eine Positivliste und
Leitplanken; die Werkzeuge sollten später über einen Link-Typ `tool` im Editor sichtbar werden. Offen blieben: welche
Werkzeuge erlaubt sind, wie die Schleife abläuft und endet, was das Ergebnis ist und wie der Editor Agenten zeigt.

Andere Werkzeuge machen das unterschiedlich: n8n hängt Modell, Gedächtnis und Werkzeuge als Unterknoten an einen
Agent-Knoten; Kestra hat einen Task mit einer Liste `tools` in YAML; Make und Zapier führen Agenten als eigene Objekte
außerhalb des Ablaufs.

## Entscheidung

### 1. `ai.agent` ist ein Schritt

```yaml
- id: support
  type: ai.agent
  with:
    connection: claude
    system: You answer questions of the sales team about orders. Use the tools.
    prompt: "{{ params.QUESTION }}"
    tools:
      - workflow: lookup-customer
      - workflow: order-status
        description: Status and delivery date of an order by its number
      - action: project.create-ticket
        with: { queue: sales }
        maxCalls: 1
      - mcp: tickets
        tools: [search_tickets]
    maxSteps: 10
```

- Die Schleife Modell → Werkzeug → Modell liegt **in der Action**; der Workflow-Graph sieht einen Schritt. Links,
  `retry`, `timeout`, `forEach`, Fehler-Workflow und `runnel test` gelten unverändert.
- Felder wie `ai.chat` (ADR 0037: `connection`, `model`, `system`, `prompt`, `messages`, `schema`, `maxTokens`,
  `temperature`, `timeout`), dazu `tools` (Pflicht) und `maxSteps` (Antworten des Modells, Standard 10, höchstens 50).
- Nur als Action, nicht als Transform: Ein Agent je Datensatz wäre zu teuer und schwer zu begrenzen.

### 2. Werkzeuge: Positivliste

| Art | Name für das Modell | Schema | Ausführung | Feste Werte |
|---|---|---|---|---|
| `workflow: <name>` | Name des Workflows | aus `parameters` (wie der MCP-Server, ADR 0036) | Kind-Lauf wie `core.run-workflow`; Ergebnis = `outputs` | `params` |
| `action: project.<name>` | Name ohne `project.` | aus dem Kopf der zusammengesetzten Action | wie ein Schritt mit der Action | `with` |
| `mcp: <connection>` + `tools` | Name des Tools | `inputSchema` des Servers | wie `mcp.call-tool` | – |

- **Nichts implizit.** MCP-Tools nur mit Liste. Ein nicht gelistetes Werkzeug ergibt ein Fehlerergebnis an das Modell.
- **Keine eingebauten Actions und keine Plugin-Actions** als Werkzeuge: `file.delete` oder `shell.run` mit vom Modell
  gewählten Argumenten wären zu weit. Wer sie braucht, baut einen Workflow oder eine zusammengesetzte Action mit engem
  Vertrag – das ist die eigentliche Leitplanke. Additiv später möglich.
- **Je Werkzeug** `name` (`[A-Za-z0-9_-]`, höchstens 64 Zeichen, eindeutig), `description` (Standard aus dem Ziel;
  ohne Warnung), feste Werte und `maxCalls`.
- **Feste Werte** stehen nicht im Schema für das Modell und überschreiben, was es trotzdem schickt.
- **Argumente** werden vor dem Aufruf gegen das Schema geprüft; ein Fehler geht an das Modell zurück, ohne Lauf.

### 3. Ablauf und Ende

- Werkzeugaufrufe einer Antwort laufen **nacheinander**; parallel später als Option.
- Ergebnisse gehen maskiert und auf 64 KiB gekürzt an das Modell; enthält eines einen Secret-Wert, wird nichts
  gesendet (ADR 0037, Abschnitt 4).
- **Fehler eines Werkzeugs** (Lauf gescheitert, `isError`, Zeitlimit, `maxCalls`) gehen als Fehlerergebnis an das
  Modell; der Agent läuft weiter.
- **Der Agent scheitert** bei Fehler des Anbieters, `maxSteps` erreicht, Budget der Connection, Verlauf über 1 MiB
  (kein Kürzen oder Zusammenfassen), Schema der Antwort verletzt, Secret im Verlauf, Abbruch oder Zeitlimit; ein
  laufender Kind-Lauf wird abgebrochen.
- **Kind-Läufe** wie bei `core.run-workflow`: dasselbe Environment, eigener Eintrag in der Historie mit `parent_id`,
  Auslöser `agent:<schritt-id>`; die Aufruftiefe ist gemeinsam mit Sub-Workflows und Bausteinen auf 10 begrenzt.
- **Ergebnis** `result.output`: `text`, `json`, `stopReason`, `usage` (Summe), `steps` (je Werkzeugaufruf Name,
  Argumente maskiert, Status, Dauer, Lauf-ID) und `messages` (Verlauf für eine Fortsetzung).
- **Log:** eine Zeile je Schritt mit Werkzeug, Dauer und Token; Prompts und Ergebnisse nur maskiert in den
  Schrittdaten.

### 4. Leitplanken

ADR 0012, Abschnitt 6, wird so umgesetzt: Positivliste, feste Werte, `maxCalls`, `maxSteps`, Budget und Rate-Limit der
Connection, Aufruftiefe. Dazu:

- **Hinweis** in `runnel validate`, wenn ein Werkzeug Außenwirkung hat (`reach` seiner Schritte, ADR 0033) und weder
  `maxCalls` noch später `approve` gesetzt ist.
- **Freigabe je Werkzeug** (`approve`) kommt mit den Freigaben (S149, nicht in 1.2), weil sie einen wartenden Lauf
  braucht; das Feld ist additiv.
- Die Doku empfiehlt, als Werkzeuge vor allem lesende Workflows anzubieten.

### 5. Darstellung im Editor: Werkzeuge am Knoten statt Link-Typ `tool`

ADR 0012, Abschnitt 5, sah einen Link-Typ `tool` vor. Entschieden ist **Variante A**:

- Die Werkzeuge erscheinen als **Chips am Agent-Knoten** (Symbol je Art, Klick öffnet das Ziel, Hinweise als Marke,
  nach einem Lauf die Aufrufe je Werkzeug). Das Format bleibt unverändert (`with.tools`).
- Eigene Knoten mit Link-Typ `tool` (Variante B) hätten Knoten in den Ablauf gestellt, die nie selbst laufen, und eine
  Erweiterung von Format, Prüfung und Engine gebraucht. B bleibt eine Idee.
- Das Formular zeigt Werkzeuge als Karten, bei Workflows und Bausteinen die Parameter mit „set by the model“ oder
  festem Wert, und „What the model sees“: die Werkzeugliste, wie sie an das Modell geht, aus `POST /validate`, damit
  Editor und Lauf dieselbe Abbildung nutzen.
- Der Tab „Data“ zeigt den Verlauf (Antworten, Werkzeugaufrufe, Ergebnisse, Kind-Läufe) statt eines Baums.
- Umsetzung nach Mockup E50a (#833).

### 6. Tests

`ai.agent` hat `reach: outside`; `runnel test` ersetzt den ganzen Agenten durch einen Mock. Agenten mit festgelegten
Antworten des Modells zu testen ist eine Idee nach 1.2. Go-Tests nutzen ein Testdouble des Anbieters mit vorher
festgelegter Folge von Werkzeugaufrufen.

### 7. Nicht Teil dieser Entscheidung

Gedächtnis über Läufe hinweg, Zusammenfassen langer Verläufe, parallele Werkzeugaufrufe, Pipelines als Werkzeuge,
Freigaben (S149), Chat-Trigger (S150), KI-Assistent im Editor (E52).

## Sicherheit

- **Prompt-Injection:** Inhalte aus Mails, Webseiten, Tickets oder Ergebnissen von Werkzeugen können Anweisungen an
  das Modell enthalten. Runnel kann das nicht erkennen; es begrenzt den Schaden: nur gelistete Werkzeuge mit engem
  Vertrag, feste Werte, `maxCalls`, `maxSteps`, Budget, Hinweis auf Werkzeuge mit Außenwirkung, später Freigaben.
- **Keine eingebauten Actions als Werkzeuge** verhindert, dass ein Modell Pfade, Programme oder SQL frei wählt.
- **Secrets** gehen weder in Prompts noch in Ergebnisse an das Modell; Kind-Läufe bekommen nur ihre eigenen Secrets.
- **Kettenreaktionen:** Aufruftiefe 10 gemeinsam mit Sub-Workflows und Bausteinen; Kreise (Agent ruft Workflow, der
  denselben Agenten enthält) enden spätestens dort.
- Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md) mit S146a.

## Konsequenzen

- Agenten fügen sich in Workflows ein wie jede Action; ihre Werkzeuge sind gewöhnliche Workflows und Bausteine, die
  sich einzeln testen lassen.
- Neue Zusagen nach ADR 0029 mit 1.2: `ai.agent` mit Feldern, Arten von Werkzeugen und Ergebnis; Werkzeugliste in
  `POST /validate`.
- ADR 0012, Abschnitt 5: kein Link-Typ `tool` (Abschnitt 5 dieser ADR).
- Umsetzung (Milestone 1.2): #832 (#863 S146a → #864 S146b) → #833 (E50a) → #834 (#865 → #866 → #867).

## Abstimmung

Entscheidungen des Maintainers vom 2026-12-22 (Konzept, S146 und E50): keine eingebauten und Plugin-Actions als
Werkzeuge, Aufrufe nacheinander, `approve` erst mit S149, Hinweis in `runnel validate`, Teilung S146a/S146b;
Variante A, Werkzeugliste aus `POST /validate`, Mockup mit sieben Zuständen, Teilung E50b1–E50b3.
