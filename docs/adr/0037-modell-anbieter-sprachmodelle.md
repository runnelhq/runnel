# ADR 0037: Modell-Anbieter und Sprachmodelle

- **Status:** Vorgeschlagen
- **Datum:** 2026-12-22
- **Bezug:** [ADR 0012 – KI-Fähigkeit](0012-ki-faehigkeit.md) (präzisiert die Abschnitte 1, 3 und 6),
  [ADR 0004 – MIT-Lizenz](0004-lizenz-mit.md), [ADR 0013 – Typnamen und Namensräume](0013-typnamen-namensraeume.md),
  [ADR 0014 – Descriptor und Schema](0014-action-descriptor-schema.md),
  [ADR 0022 – Connections und Secrets](0022-connections-secrets.md), [ADR 0026 – Run-Historie](0026-run-historie.md),
  [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0033 – Tests](0033-tests-workflows-pipelines.md), [ADR 0036 – MCP](0036-mcp.md); Konzept
  [KI-FUNKTIONEN.md](../KI-FUNKTIONEN.md) (Ü1–Ü9, S140–S143); Issues #826, #827, #828, #829

## Kontext

ADR 0012 legt fest, dass Runnel Sprachmodelle als Actions aufruft (`ai.chat`), über Connections anbindet und mit
Leitplanken begrenzt. Offen blieben: wie Anbieter angebunden werden (Typen, Protokolle, Abhängigkeiten), welche Felder
und Ergebnisse `ai.chat` hat, wie Daten und Secrets geschützt werden, wie Verbrauch und Grenzen aussehen.

Die Fragen wurden im Konzept ausgearbeitet; die Entscheidungen des Maintainers vom 2026-12-22 stehen unter
„Abstimmung“.

## Entscheidung

### 1. Ein Connection-Typ `ai` mit dem Feld `api`

```yaml
# connections/claude.connection.yaml
kind: Connection
apiVersion: runnel/v1
type: ai
with:
  api: anthropic                    # anthropic | openai
  apiKey: ${secret:anthropic-key}
  model: claude-sonnet-5-5           # Standardmodell
```

| Feld | Bedeutung |
|---|---|
| `api` | Protokoll: `anthropic` (Anthropic Messages) oder `openai` (OpenAI-kompatibel); Pflicht |
| `baseUrl` | Standard je `api`: `https://api.anthropic.com` bzw. `https://api.openai.com/v1` |
| `apiKey` | nur als `${secret:…}`/`${env:…}`; bei `anthropic` Pflicht, bei `openai` optional |
| `headers` | zusätzliche Header, Werte auch Secrets (z. B. `api-key` für Azure OpenAI) |
| `model` | Standardmodell; optional |
| `timeout` | je Anfrage, Standard 2m |
| `maxRequestsPerMinute`, `maxTokensPerMinute`, `maxTokensPerRun` | Abschnitt 5 |

- **Kein Typ je Anbieter.** Für den Anwender unterscheiden sich Anbieter nicht in den Feldern, nur im Protokoll. Mit
  `api: openai` und `baseUrl` sind OpenAI, Azure OpenAI, Ollama, LM Studio, vLLM, Mistral, Groq, OpenRouter, Gemini
  (kompatible Adresse) und Gateways wie LiteLLM erreichbar; neue Anbieter brauchen keine neue Version von Runnel.
- **Environments:** Unterschiede je Environment kommen nach ADR 0022 nur über Variablen. Mit einem Typ kann dieselbe
  Connection in `dev` ein lokales Modell und in `prod` einen Anbieter nutzen (`api: ${AI_API}`); mit Typen je Anbieter
  ginge das nicht, weil `type` nicht variabel ist.
- **Anthropic** hat ein eigenes Protokoll, weil die OpenAI-kompatible Adresse von Anthropic nicht alle Funktionen
  bietet (u. a. Prompt-Caching, strukturierte Ausgabe; bei der Umsetzung gegen die Doku prüfen).
- **Weitere Protokolle** (z. B. Gemini nativ, Bedrock, Vertex mit eigener Signatur) sind weitere Werte von `api` –
  additiv. Anmeldung über Entra ID statt Schlüssel ebenso.
- **Name:** wie `http` ↔ `http.request` und `mcp` ↔ `mcp.call-tool` heißt der Typ wie der Namensraum: `ai` ↔
  `ai.chat`.
- **Test connection** listet die Modelle (`GET /v1/models`): erreicht, angemeldet, keine Kosten.
- **Modell:** Ohne `model` in Connection und Action meldet `runnel validate` einen Fehler. Runnel prüft Modellnamen
  nicht gegen eine Liste; ein unbekanntes Modell meldet der Anbieter.

### 2. Eigene, schlanke Clients

Runnel spricht die beiden Protokolle mit eigenem Code im Paket `internal/llm` (Schicht wie `internal/msgraph`), nicht
mit den SDKs der Anbieter:

- Gebraucht wird ein kleiner Teil: Nachrichten senden, Antwort mit Werkzeugaufrufen, strukturierte Ausgabe, Modelle
  auflisten, später Embeddings.
- Grenzen (Größe, Zeit), Weiterleitungen, Maskierung und Fehlertexte bleiben in Runnels Hand; zwei Protokolle statt
  zweier Abhängigkeitsbäume.
- Wiederholen bei 429, 529 und 5xx höchstens dreimal mit `Retry-After`; Antworten höchstens 4 MiB.
- Für MCP gilt die Abwägung in ADR 0036 (dort das offizielle SDK, weil Protokoll und Transporte viel umfangreicher
  sind).

### 3. `ai.chat` als Action und als Transform

```yaml
- id: classify
  type: ai.chat
  with:
    connection: claude
    system: You sort incoming support mails. Answer only with the category.
    prompt: "{{ results.read.output.body }}"
    schema:
      type: object
      properties:
        category: { type: string, enum: [invoice, complaint, question, other] }
      required: [category]
    maxTokens: 512
    temperature: 0
```

- **Felder:** `connection`, `model`, `system`, `prompt`, `messages` (Verlauf; mit `prompt` zusammen wird `prompt` die
  letzte Nachricht), `schema` (Teilmenge von JSON Schema: `type`, `properties`, `required`, `enum`, `items`,
  `description`), `maxTokens` (Standard 1024), `temperature`, `timeout`.
- **Ergebnis:** `text`, `json` (mit `schema`), `model`, `stopReason` (`end`, `maxTokens`, `refusal`), `usage`
  (`inputTokens`, `outputTokens`, `cacheReadTokens`, `cacheWriteTokens`).
- **Fehler:** Anbieter nicht erreichbar oder Anmeldung abgelehnt; `maxTokens` erreicht **mit** `schema`; Antwort
  verletzt das Schema; Ablehnung durch das Modell; Secret im Prompt (Abschnitt 4).
- **Strukturierte Ausgabe** über die Funktion des Anbieters, danach **immer** Prüfung durch Runnel gegen das Schema.
  Antworten schwanken; Runnel verbirgt das nicht: `temperature` einstellbar, erneuter Versuch über das übliche `retry`.
- **Prompt-Caching** ohne Feld: Bei `api: anthropic` wird der System-Prompt automatisch als cachebar markiert.
- **Transform `ai.chat`** (gleicher Name, gleiche Aufgabe, ADR 0013): je Datensatz ein Aufruf; ohne `schema` die
  Antwort im Feld `as` (Standard `answer`), mit `schema` die Eigenschaften als Felder (`into: fields`, Typen aus dem
  Schema) oder ein Feld vom Typ `json` (`into: field`); Fehler je Datensatz über den Fehler-Link; `copies` für
  parallele Aufrufe.
- **Nicht in 1.2:** Bilder und Dateien als Eingabe, Streaming, Batch-APIs der Anbieter.

### 4. Daten und Secrets

- **Daten verlassen den Rechner.** Der Descriptor sagt es, die Connection zeigt den Host, die Doku nennt lokale
  Modelle (`api: openai` mit einem Server im eigenen Netz) als Weg für Daten, die das Haus nicht verlassen dürfen.
- **Secret im Prompt:** Enthält ein Prompt, eine Nachricht oder ein Werkzeugergebnis einen bekannten Secret-Wert des
  Laufs (dieselbe Liste wie für die Maskierung), wird **nichts gesendet** und der Schritt scheitert mit
  `prompt contains the value of secret NAME`. Maskieren und trotzdem senden würde die Bedeutung still ändern.
- **Schlüssel** nur an den Host von `baseUrl`, keinen Weiterleitungen folgen, Zertifikate immer prüfen; mit Schlüssel
  oder Header mit Secret und `http://` an einen anderen Rechner als Loopback ein Fehler.
- Antworten, Log, Schrittdaten und Historie sind maskiert wie überall; das Log enthält keine Prompts und Antworten.

### 5. Verbrauch und Grenzen

- **Token, kein Geld.** Jeder Aufruf liefert `usage` im Ergebnis und eine Log-Zeile; die Summe je Lauf nach Connection
  und Modell (`calls`, Token) steht in der Historie (`runs.data`), mit Kind-Läufen zusätzlich als Summe des obersten
  Laufs. Metriken `runnel_ai_requests_total` und `runnel_ai_tokens_total`. Preise und Beträge gibt es nicht; sie
  bräuchten gepflegte Preise und lassen sich additiv ergänzen.
- **Rate-Limit** je Connection im Prozess (`maxRequestsPerMinute`, `maxTokensPerMinute`): Der Aufruf **wartet**,
  höchstens bis zu seinem Zeitlimit; Token werden vorab geschätzt (Zeichen / 4) und nach der Antwort korrigiert.
- **Budget** je oberstem Lauf (`maxTokensPerRun`): Ein Aufruf, der es überschreiten würde, scheitert vorab.
- **Feste Grenzen:** Prompt bzw. alle Nachrichten höchstens 1 MiB, höchstens 200 Nachrichten, Antwort höchstens 4 MiB.

### 6. Tests, Kategorie, Stabilität

- `ai.chat` hat `reach: outside`; `runnel test` ersetzt es durch Mocks (ADR 0033). Go-Tests nutzen Testdoubles der
  beiden Protokolle, nie echte Anbieter.
- Die KI-Bausteine stehen in der Palette in einer Kategorie `ai` (auch `mcp.call-tool`, ADR 0036); Kategorien sind
  keine Zusage.
- Neue Zusagen nach ADR 0029 mit Version 1.2: Connection-Typ `ai` mit seinen Feldern, `ai.chat` als Action und
  Transform mit Feldern und Ergebnis, Metriken.

## Sicherheit

- **Abfluss von Daten** an den Anbieter ist gewollt, aber sichtbar (Abschnitt 4); Restrisiko beim Betreiber (Auswahl
  des Anbieters, Vertrag zur Auftragsverarbeitung).
- **Secrets** gehen nie in Prompts (Abschnitt 4); Schlüssel nur an den Host der Connection.
- **Kosten durch Missbrauch oder Schleifen** begrenzen Rate-Limit und Budget je Lauf; Läufe sind wie andere begrenzt.
- **Antworten sind Daten,** keine Anweisungen: Runnel wertet sie nie als Ausdruck aus; Inhalte aus Antworten in
  späteren Schritten zu verwenden ist Sache des Workflows (Prompt-Injection, siehe ADR „Agenten“).
- Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md) mit S140: Abfluss von Daten, Schlüssel, Kosten.

## Konsequenzen

- Ein Typ und zwei Protokolle decken die verbreiteten Anbieter ab; der Wechsel des Anbieters ist eine Änderung in der
  Connection bzw. am Environment.
- Kein eingebauter Preis- oder Modellkatalog: Runnel bleibt unabhängig von Änderungen der Anbieter.
- Grundlage für Agenten ([ADR 0038](0038-agenten.md)) und Embeddings (S147, nicht in 1.2: dort nur `api: openai`).
- Umsetzung (Milestone 1.2): #826 (S140) → #827 (S141) → #829 (S143) → #828 (S142).

## Abstimmung

Entscheidungen des Maintainers vom 2026-12-22 (Konzept, S140–S143): Typ `ai` mit `api` statt Typen je Anbieter,
eigene Clients, nichts senden bei Secret im Prompt, Prompt-Caching ohne Feld, keine Kosten in Geld in 1.2.
