# KI-Funktionen – Konzept

- **Stand:** Entwurf zur Vorbereitung von **Version 1.2** (Schwerpunkt KI, Entscheidung des Maintainers 2026-12-21).
  Grundlage ist [ADR 0012](adr/0012-ki-faehigkeit.md); diese Datei vervollständigt die dort genannten Bausteine
  Thema für Thema bis zur Entwicklungsreife. Mit **Vorschlag** markierte Punkte sind noch nicht entschieden; sie
  werden in den genannten ADRs beschlossen. Bei einem Widerspruch gilt die ADR.
- **Schritte:** Sammlung [#522](https://github.com/runnelhq/runnel/issues/522) mit Sub-Issues, Milestone 1.2 mit
  Reihenfolge. Diese Datei beschreibt das *Was* und *Warum*; Stand und Diskussion stehen in den Issues.

## Ziel

Runnel soll KI dort nutzbar machen, wo es zu Datenintegration und Automatisierung unter Windows passt – mit
denselben Eigenschaften wie der Rest: Dateien in Git, `runnel validate` vor dem Lauf, Secrets nur über Secret-Quellen,
Grenzen für jede Eingabe, nachvollziehbare Läufe.

Typische Fälle:

| Fall | Bausteine |
|---|---|
| Eingangsmail klassifizieren und an den richtigen Workflow geben | `ai.chat` mit `schema`, Links mit Bedingung |
| Freitext in Datensätzen anreichern (Kategorie, Stimmung, Felder aus Text) | `ai.chat` als Transform |
| Workflows aus Claude Desktop, Claude Code oder anderen Assistenten starten | MCP-Server (`runnel mcp`) |
| Werkzeuge anderer Anbieter (GitHub, Jira, Datenbanken) in Workflows nutzen | MCP-Client (`mcp.call-tool`) |
| Anfrage bearbeiten, die mehrere Schritte und Nachschlagen braucht | `ai.agent` mit Workflows als Werkzeugen |
| Fragen zu eigenen Dokumenten beantworten | RAG: `file.read`, `ai.chunk`, `ai.embed`, pgvector, `ai.chat` (nicht in 1.2, S147/S148) |
| Interner Chat für Mitarbeitende („Wo steht Auftrag 4711?“) | Chat-Trigger mit `ai.agent` |

## Einordnung: was es schon gibt

| Grundlage | Stand |
|---|---|
| Werkzeug-Vertrag: `parameters` mit `type`, `enum`, `description`, dazu `outputs` | S05a ✅ |
| Ausgabedaten von Actions (`result.output`, `results[...]`) | S08b ✅ |
| Descriptor mit JSON Schema für jeden Baustein (Katalog, Editor, später MCP und Agenten) | ADR 0014 ✅ |
| JSON-RPC 2.0 über stdio (`internal/jsonrpc`), Prozessbaum (`internal/proc`) | ADR 0019, ADR 0023 ✅ |
| Connections mit Schema je Typ, „Test connection“, Secrets nur über `${secret:…}` | ADR 0022 ✅ |
| Namensräume `ai`, `mcp`, `mcp-<connection>` reserviert | ADR 0013 ✅ |
| Maskierung bekannter Secret-Werte in Log, Fehlern, Vorschau, Ergebnissen | ✅ |
| `reach` je Typ: `runnel test` ersetzt Bausteine mit Außenwirkung durch Mocks | ADR 0033 ✅ |
| Zusammengesetzte Actions `project.<name>` mit Schema aus dem Kopf | ADR 0034 ✅ (1.1) |
| HTTP-Trigger mit eigenem Listener, TLS, Token, HMAC, Antwort an den Aufrufer | ADR 0018 ✅ |
| Run-Historie als SQLite je Projekt | ADR 0026 ✅ |

Es fehlen noch: die Connection-Typen für Modelle und MCP, alle Bausteine `ai.*` und `mcp.*`, Warten auf Freigabe
(Resume #475, `core.wait-for` #591) und Gesprächsgedächtnis.

## Übergreifende Festlegungen

Diese Punkte gelten für alle Themen; sie gehören in die erste ADR („Modell-Anbieter und Sprachmodelle“) und werden
von den späteren ADRs übernommen.

### Ü1. Abhängigkeiten

**Entschieden (2026-12-22):** Eigene, schlanke Clients für die Anbieter-APIs statt der offiziellen SDKs.

- Gebraucht wird nur ein kleiner Teil: Nachricht senden, Antwort (optional gestreamt), Werkzeugaufrufe, Modelle
  auflisten, Embeddings. Zwei Protokolle decken die Anbieter ab: Anthropic Messages und OpenAI Chat Completions
  (Ollama, Azure OpenAI und die meisten Gateways sprechen das zweite; S140).
- Eigene Clients halten Grenzen (Größe, Zeit), Weiterleitungen, Maskierung und Fehlertexte in unserer Hand und
  vermeiden drei neue Abhängigkeitsbäume. Vorbild: `internal/msgraph`.
- Für MCP gilt das Gegenteil: **Vorschlag** offizielles Go-SDK, gekapselt in `internal/mcp` (Abwägung unter
  [MCP: eigene Umsetzung oder SDK](#mcp-eigene-umsetzung-oder-sdk)). Entscheidung in der ADR „MCP“.

### Ü2. Daten verlassen den Rechner

Ein Aufruf eines Modells über eine Connection vom Typ `ai` schickt Inhalte aus Dateien, Datenbanken oder Mails an einen fremden
Dienst. Das ist gewollt, muss aber sichtbar sein:

- Der Descriptor der Bausteine sagt es in `errors`/`limits` bzw. der Hilfe; die Connection zeigt den Host.
- Ein lokaler Server (Ollama, LM Studio, vLLM) mit `api: openai` im eigenen Netz ist der Weg für Daten, die das Haus nicht verlassen
  dürfen. Die Doku nennt das ausdrücklich.
- Eintrag im [Bedrohungsmodell](BEDROHUNGSMODELL.md): Abfluss von Daten an Modell-Anbieter; Restrisiko liegt beim
  Betreiber (Auswahl des Anbieters, Vertrag zur Auftragsverarbeitung).

### Ü3. Secrets und Prompts

- Schlüssel stehen nur in Connections (`${secret:…}`), nie in Prompts.
- **Entschieden (2026-12-22):** Enthält ein Prompt, eine Nachricht oder ein Werkzeugergebnis einen bekannten Secret-Wert des Laufs
  (dieselbe Liste wie für die Maskierung), wird **nichts gesendet** und der Schritt scheitert mit
  „prompt contains the value of secret NAME“. Maskieren und trotzdem senden würde die Bedeutung still ändern.
- Antworten, Log, Schrittdaten und Historie werden wie überall maskiert.

### Ü4. Verbrauch sichtbar machen

Jeder Aufruf eines Modells liefert `usage` (Token für Eingabe, Ausgabe, Cache) im Ergebnis, eine Log-Zeile
(`claude-sonnet-… 1.8s, 2,104 in / 312 out tokens`) und Daten für die Summe je Lauf. Details:
[S143](#s143-verbrauch-und-rate-limit).

### Ü5. Grenzen

| Grenze | Vorschlag Standard | Höchstwert | Wo |
|---|---|---|---|
| Zeitlimit je Anfrage an ein Modell | 2m | über `timeout` der Action bzw. Connection | Client |
| Größe einer Antwort | 4 MiB | fest | Client |
| Größe von Prompt bzw. allen Nachrichten | 1 MiB | fest | Action |
| Nachrichten in `messages` | 200 | fest | Action |
| Wiederholungen bei 429/529/5xx | 3, mit `Retry-After` | fest | Client |
| Schritte eines Agenten (`maxSteps`) | 10 | 50 | `ai.agent` |
| Ergebnis eines Werkzeugs an das Modell | 64 KiB, gekürzt mit Hinweis | fest | `ai.agent` |
| Token je Lauf (`maxTokensPerRun`) | keine | – | Connection |
| Abschnitte je Datensatz (`ai.chunk`, nicht in 1.2) | 10.000 | fest | Transform |
| Antwort eines MCP-Servers | 16 MiB | fest (`internal/jsonrpc`) | Client |

### Ü6. Tests

- Alle Bausteine, die einen Anbieter oder MCP-Server ansprechen, haben `reach: outside`; `runnel test` ersetzt sie
  durch Mocks (ADR 0033). Damit sind Workflows mit KI deterministisch testbar.
- Die Go-Tests nutzen Testdoubles der APIs (`httptest`), nie echte Anbieter. Ein optionaler Test gegen Ollama kann in
  einer eigenen CI-Stufe laufen, ist aber keine Bedingung für grünes `main`.
- MCP: ein kleiner Test-Server in Go (stdio und HTTP) im Repository, dazu Transkripte des Protokolls als Golden-Dateien
  (wie `internal/plugin/testdata/protocol`).

### Ü7. Nicht-Determinismus

Antworten von Modellen schwanken. Runnel versucht das nicht zu verbergen:

- `temperature` ist einstellbar (Standard: der des Anbieters).
- Strukturierte Ausgabe (`schema`) wird von Runnel **immer** gegen das Schema geprüft, auch wenn der Anbieter sie
  garantiert. Bei Verstoß scheitert der Schritt; erneut versuchen lässt sich mit dem üblichen `retry` der Action.

### Ü8. Stabilität

Mit dem Release von 1.2 werden Typnamen, Felder und Ausgaben zu Zusagen nach [ADR 0029](adr/0029-stabilitaet-versionen.md).
Felder deshalb sparsam einführen; was unsicher ist (z. B. Batch-APIs, Bilder), bleibt außen vor, bis es gebraucht wird.

### Ü9. Kategorie `ai` in der Palette

Namensräume folgen der Technik (`ai` für Sprachmodelle, `mcp` für das Protokoll, ADR 0013), die Palette dem Zweck. Alle
KI-Bausteine stehen deshalb in einer **eigenen Kategorie `ai`** (im Editor „AI“), auch wenn ihr Namensraum ein anderer
ist:

| Palette | Kategorie `ai` | Stelle |
|---|---|---|
| Actions | `ai.chat` (S141), `mcp.call-tool` (S144), `ai.agent` (S146); später `ai.embed` (S147, nicht in 1.2) | nach `database` |
| Transforms | `ai.chat` (S142); später `ai.chunk`, `ai.embed` (S147, nicht in 1.2) | vor `output` |

- `mcp.call-tool` gehört in die Kategorie `ai`, obwohl es kein Modell aufruft: Wer KI-Funktionen sucht, sucht dort auch
  MCP. Die Regeln Ü2–Ü7 gelten für die Kategorie **nicht**, sondern nur für Typen, die ein Modell aufrufen.
- `core.approval` und `core.wait-for` (S149) bleiben in `general`, Vektoren über `db.*` (S148) in `database` bzw. bei
  ihren Transforms: Sie sind auch ohne KI nützlich.
- Der erste Schritt mit einem dieser Typen ergänzt die Konstante in `internal/action` bzw. `internal/transform`, die
  Reihenfolge der Palette und die Übersetzung im Editor; ein Mockup ist für eine weitere Gruppe nicht nötig.
- Plugins können die Kategorie ab dann im Descriptor nennen (`category: ai`, docs/dev/PLUGINS.md); ältere Versionen von
  Runnel ordnen sie wie jede unbekannte Kategorie in die Gruppe des Plugins ein.
- Kategorien sind keine Zusage nach ADR 0029; die Zuordnung lässt sich ändern.

---

## Themen

### S140: Connection für Modell-Anbieter

Issue [#826](https://github.com/runnelhq/runnel/issues/826). ADR: „Modell-Anbieter und Sprachmodelle“.

#### Braucht es Connections – und eigene je Anbieter?

**Eine Connection ja.** Schlüssel stehen nach ADR 0022 nur in Connections; Grenzen und Budget (S143) gelten je
Connection über alle Schritte und Läufe; „Test connection“ braucht ein Ziel; und viele Schritte teilen sich einen
Anbieter. Ein Feld `apiKey` in jeder Action würde all das zerstreuen.

**Eigene Typen je Anbieter nein.** Der erste Entwurf hatte `anthropic`, `openai` und `ollama`. Bei näherem Hinsehen
unterscheiden sie sich für den Anwender **nicht in den Feldern**, sondern nur im Protokoll und in Standardwerten:

| Anbieter | Protokoll | Adresse | Anmeldung |
|---|---|---|---|
| Anthropic | Anthropic Messages | `https://api.anthropic.com` | Schlüssel |
| OpenAI | OpenAI-kompatibel | `https://api.openai.com/v1` | Schlüssel |
| Azure OpenAI (v1-Schnittstelle) | OpenAI-kompatibel | `https://<resource>.openai.azure.com/openai/v1` | Schlüssel im Header `api-key` |
| Ollama, LM Studio, vLLM (lokal) | OpenAI-kompatibel | z. B. `http://localhost:11434/v1` | keine |
| Mistral, Groq, OpenRouter, DeepSeek, Gemini (kompatible Adresse), Gateways wie LiteLLM | OpenAI-kompatibel | je Anbieter | Schlüssel |

Andere Werkzeuge haben einen Typ je Anbieter (n8n: Zugangsdaten und „Chat Model“ je Anbieter; Make und Zapier: eine
App je Anbieter; Kestra: eine Provider-Klasse je Anbieter). Das passt zu einer Oberfläche mit Logos und Katalog, für
Runnel aber weniger:

- **Environments:** Unterschiede je Environment kommen in Runnel nur über Variablen (ADR 0022, Abschnitt 2). Mit einem
  Typ kann dieselbe Connection in `dev` ein lokales Ollama und in `prod` Claude nutzen
  (`api: ${AI_API}`, `baseUrl: ${AI_URL}`, `model: ${AI_MODEL}`). Mit Typen je Anbieter ginge das nicht, weil `type`
  nicht variabel ist.
- **Neue Anbieter** brauchen keinen neuen Typ und keine neue Version von Runnel, solange sie eines der beiden Protokolle
  sprechen – heute fast alle.
- **Regel bei den bestehenden Typen:** eigener Typ, wenn die Felder sich unterscheiden (`sftp`, `s3`, `smb`, `postgres`,
  `sqlserver`); hier sind sie gleich.
- **Benennung:** wie `http` ↔ `http.request` und `mcp` ↔ `mcp.call-tool` heißt der Typ wie der Namensraum der
  Actions: **`ai`** ↔ `ai.chat`, `ai.agent`, `ai.embed`.

**Entschieden (2026-12-22): ein Connection-Typ `ai` mit dem Feld `api`** (`anthropic` | `openai`). Anthropic bekommt ein eigenes
Protokoll, weil die OpenAI-kompatible Adresse von Anthropic laut Anbieter zum Ausprobieren gedacht ist und nicht alle
Funktionen bietet (Prompt-Caching, strukturierte Ausgabe); Einzelheiten bei der Umsetzung gegen die Doku prüfen. Ein
weiteres Protokoll (z. B. Gemini nativ, Bedrock) wäre ein weiterer Wert von `api` – additiv.

```yaml
# connections/claude.connection.yaml – Name claude
kind: Connection
apiVersion: runnel/v1
type: ai
description: Claude for classification and agents
with:
  api: anthropic
  apiKey: ${secret:anthropic-key}
  model: claude-sonnet-5-5           # Standardmodell; Actions können ein anderes nennen
```

```yaml
# connections/local.connection.yaml – lokal, ohne Schlüssel
type: ai
with:
  api: openai
  baseUrl: http://localhost:11434/v1
  model: llama4
  timeout: 5m
```

```yaml
# connections/azure-gpt.connection.yaml
type: ai
with:
  api: openai
  baseUrl: https://my-resource.openai.azure.com/openai/v1
  headers: { api-key: "${secret:azure-openai-key}" }
  model: gpt-5
```

```yaml
# connections/assistant.connection.yaml – je Environment ein anderer Anbieter
type: ai
with:
  api: ${AI_API}                     # dev: openai (Ollama), prod: anthropic
  baseUrl: ${AI_URL}
  apiKey: ${secret:ai-key}           # dev: beliebiger Wert im lokalen Store (Ollama ignoriert ihn)
  model: ${AI_MODEL}
```

| Feld | Bedeutung |
|---|---|
| `api` | `anthropic` oder `openai` (Pflicht) |
| `baseUrl` | Standard je `api`: `https://api.anthropic.com` bzw. `https://api.openai.com/v1`; ohne `baseUrl` und mit `api: openai` ist das OpenAI |
| `apiKey` (`runnel-secret`) | bei `anthropic` Pflicht, bei `openai` optional (lokale Server ohne Schlüssel) |
| `headers` | zusätzliche Header, Werte auch `${secret:…}` (z. B. `api-key` für Azure, Header eines Gateways) |
| `model` | Standardmodell; optional |
| `timeout` | je Anfrage, Standard 2m |
| `maxRequestsPerMinute`, `maxTokensPerMinute`, `maxTokensPerRun` | S143 |

Festlegungen und Vorschläge:

- **Modell:** Ist weder in der Connection noch in der Action ein `model` gesetzt, meldet `runnel validate` einen Fehler.
  Runnel prüft Modellnamen nicht gegen eine Liste (die ändert sich laufend); ein unbekanntes Modell meldet der Anbieter.
- **Fähigkeiten je `api`:** Embeddings gibt es nur mit `openai` (Anthropic bietet keine); `ai.embed` mit einer
  Connection `api: anthropic` ist ein Fehler in `runnel validate`, sofern `api` nicht aus einer Variablen kommt –
  sonst beim Lauf.
- **Test connection:** listet die Modelle (`GET /v1/models` bei beiden Protokollen; Ollama bietet das über seine
  kompatible Adresse) – erreicht, angemeldet, keine Kosten. Ergebnis „reached, 12 models“; 401/403 = Anmeldung
  abgelehnt. Bietet ein Server die Liste nicht an (404), gilt „reached“ mit Hinweis.
- **Sicherheit:** Schlüssel und `headers` nur an den Host von `baseUrl`; keinen Weiterleitungen folgen; mit Schlüssel
  oder Header mit Secret und `http://` an einen anderen Rechner als Loopback ein Fehler, ohne eine Warnung (wie bei
  `http`). Zertifikatsprüfung immer. Die Connection zeigt im Editor den Host (Ü2).
- **Fehlertexte:** Statuscode und Fehlermeldung des Anbieters, maskiert, ohne Body-Dump; z. B. `the provider refused
  the API key (401)`, `rate limit of the provider reached (429), retried 3 times`.
- **Paket `internal/llm`** (Schicht wie `internal/msgraph`): Typen für Nachricht, Werkzeug, Antwort, Usage; je
  Protokoll ein Client (`anthropic.go`, `openai.go`); Connection-Typ in `internal/connections/ai.go`.
- **Nicht in S140:** Anmeldung über Entra ID statt Schlüssel (Azure), Bedrock und Vertex mit eigener Signatur; über ein
  Gateway mit OpenAI-kompatibler Adresse erreichbar.

Prüfen: Testdoubles für beide Protokolle mit 200, 401, 429 + `Retry-After`, 529, Zeitlimit, zu großer Antwort;
`runnel validate` mit den Beispiel-Connections oben (auch Variablen je Environment); Golden-Datei des Schemas.

### S141: Sprachmodell aufrufen (`ai.chat`)

Issue [#827](https://github.com/runnelhq/runnel/issues/827).

```yaml
- id: classify
  type: ai.chat
  with:
    connection: claude
    model: claude-haiku-5-5          # optional
    system: |
      You sort incoming support mails. Answer only with the category.
    prompt: |
      Subject: {{ results["read"].output.subject }}
      {{ results["read"].output.body }}
    schema:                          # optional: strukturierte Ausgabe
      type: object
      properties:
        category: { type: string, enum: [invoice, complaint, question, other] }
        urgent:   { type: boolean }
      required: [category, urgent]
    maxTokens: 512
    temperature: 0

links:
  - { from: classify, to: book-invoice, when: '{{ result.output.json.category == "invoice" }}' }
```

| Feld | Bedeutung |
|---|---|
| `connection` | Connection vom Typ `ai` |
| `model` | überschreibt das Modell der Connection |
| `system` | System-Prompt |
| `prompt` | Text der Nutzernachricht |
| `messages` | Liste `{ role: user \| assistant, content }` für Verläufe (z. B. aus einem Chat-Trigger, S150); mit `prompt` zusammen wird `prompt` als letzte Nutzernachricht angehängt. Eines von beiden ist Pflicht |
| `schema` | JSON Schema der Antwort (Teilmenge: `type`, `properties`, `required`, `enum`, `items`, `description`) |
| `maxTokens` | Höchstzahl der Ausgabe-Token (Standard 1024) |
| `temperature` | 0 bis 1 (Standard: der des Anbieters) |
| `timeout` | Zeitlimit der Anfrage (Standard der Connection) |

Ergebnis `result.output`:

| Teil | Inhalt |
|---|---|
| `text` | Antwort als Text |
| `json` | mit `schema`: die geprüfte Antwort als Objekt |
| `model` | tatsächlich genutztes Modell |
| `stopReason` | `end`, `maxTokens`, `refusal` |
| `usage` | `inputTokens`, `outputTokens`, `cacheReadTokens`, `cacheWriteTokens` (S143) |

- **Fehler:** Anbieter nicht erreichbar oder Anmeldung abgelehnt; `stopReason: maxTokens` **mit** `schema` (die
  Antwort ist dann unvollständig); Antwort verletzt das Schema (`answer does not match schema: urgent is missing`);
  Ablehnung durch das Modell (`refusal`); Secret im Prompt (Ü3). Ohne `schema` ist `maxTokens` kein Fehler, nur eine
  Warnung im Log.
- **Strukturierte Ausgabe:** Runnel nutzt die native Funktion des Anbieters (strukturierte Ausgabe bzw.
  `response_format: json_schema` bzw. `format` bei Ollama) und prüft danach selbst (Ü7). `runnel validate` prüft, dass
  `schema` ein gültiges Schema der unterstützten Teilmenge ist.
- **Schrittdaten im Editor:** gesendete Nachrichten und Antwort, maskiert und mit den Grenzen der Schrittdaten –
  wichtig zum Verbessern von Prompts.
- `forEach` funktioniert wie bei jeder Action; für viele Datensätze ist der Transform (S142) gedacht.
- **Nicht in S141:** Bilder und Dateien als Eingabe, Prompt-Caching als Feld, Streaming (kommt mit S150 als
  `respond: stream`).
- **Prompt-Caching** (entschieden 2026-12-22): bei `api: anthropic` den System-Prompt automatisch als cachebar
  markieren, ohne eigenes Feld; bei `api: openai` cachen die Anbieter selbst.

Prüfen: Beispiel `examples/ai/` (Mail klassifizieren), geprüft von `runnel validate`; Tests gegen Testdoubles für Text,
Schema erfüllt und verletzt, `maxTokens`, Ablehnung, Secret im Prompt; Vertragstest der Action.

### S142: Sprachmodell je Datensatz (`ai.chat` als Transform)

Issue [#828](https://github.com/runnelhq/runnel/issues/828).

```yaml
- id: rate
  type: ai.chat
  copies: 4                          # parallele Aufrufe
  with:
    connection: claude
    model: claude-haiku-5-5
    system: Rate the sentiment of a product review.
    prompt: "{{ record.review_text }}"
    schema:
      type: object
      properties:
        sentiment: { type: string, enum: [positive, neutral, negative] }
        topic:     { type: string }
      required: [sentiment, topic]
    into: fields                     # Eigenschaften als Felder sentiment, topic
```

- Ohne `schema` schreibt der Transform die Antwort in das Feld `as` (Standard `answer`). Mit `schema` und
  `into: fields` werden die Eigenschaften der obersten Ebene einzelne Felder, mit `into: field` ein Feld vom Typ `json`.
  Die Typen der Felder kommen aus dem Schema (`string` → `string`, `integer` → `int`, `number` → `float`, `boolean`
  → `bool`, sonst `json`), damit „Felder ermitteln“ und Ziel-Schemas stimmen.
- `usage` je Datensatz optional als Feld (`usageAs: usage`), sonst nur in der Summe des Laufs.
- **Fehler je Datensatz** gehen über den Fehler-Link (`recordErrors`), sonst scheitert die Pipeline.
- **Parallelität:** `copies` wie bei anderen Transforms; die Grenzen der Connection (S143) gelten über alle Kopien und
  Läufe hinweg.
- **Budget:** Ist `maxTokensPerRun` erreicht, endet die Pipeline mit `token budget of connection claude reached
  (500,000 tokens)`; bereits geschriebene Datensätze bleiben geschrieben (wie bei jedem Fehler mitten im Lauf).
- **Offen, später:** Batch-APIs der Anbieter (günstiger, aber Ergebnis erst nach Minuten bis 24 h) – passt zu
  Resume/Warten (#475, #591) und ist nicht Teil von 1.2.

Prüfen: Beispiel-Pipeline (Bewertungen aus CSV klassifizieren → CSV); Tests mit Testdouble für Felder aus dem Schema,
Fehler-Link, Budget; Benchmark je Datensatz gegen ein lokales Testdouble (Mehraufwand von Runnel ohne Netzzeit).

### S143: Verbrauch und Rate-Limit

Issue [#829](https://github.com/runnelhq/runnel/issues/829).

```yaml
type: ai
with:
  api: anthropic
  apiKey: ${secret:anthropic-key}
  model: claude-sonnet-5-5
  maxRequestsPerMinute: 50
  maxTokensPerMinute: 200000
  maxTokensPerRun: 2000000
```

- **Erfassen:** Jeder Aufruf meldet `usage` an den Lauf. Die Summe je Lauf, gegliedert nach Connection und Modell
  (`calls`, Token), steht in der Historie (Feld in `runs.data`, keine neue Tabelle) und
  damit in `runnel runs --json` und `GET /runs/{id}`. Kind-Läufe (Werkzeuge eines Agenten, `core.run-workflow`)
  zählen beim Kind und zusätzlich in der Summe des obersten Laufs (`usageTotal`).
- **Metriken** (`/metrics`, S43b): `runnel_ai_requests_total{connection,model,status}`,
  `runnel_ai_tokens_total{connection,model,kind="input|output|cache_read|cache_write"}`.
- **Kosten in Geld nicht in 1.2** (entschieden 2026-12-22): Runnel erfasst Token, keine Beträge. Die Token je Lauf,
  Modell und Connection reichen, um vor dem Ausrollen abzuschätzen, Modelle zu vergleichen, Ausreißer zu finden und
  Verbrauch zuzuordnen – genau das kann die Abrechnung des Anbieters nicht, die nur je Schlüssel und Tag zählt. Beträge
  bräuchten gepflegte Preise und zeigten bei veralteten falsche Werte. `prices`, `currency` und `cost` lassen sich
  additiv ergänzen (Idee).
- **Rate-Limit** (`maxRequestsPerMinute`, `maxTokensPerMinute`): gilt je Connection **im Prozess** (Server mit
  Triggern und Editor teilen es; ein separates `runnel run` hat ein eigenes). Ist die Grenze erreicht, **wartet** der
  Aufruf (Log: `waiting 12s for rate limit of connection claude`), höchstens bis zu seinem Zeitlimit. Token je Minute
  werden mit der Schätzung „Zeichen / 4“ vorab reserviert und nach der Antwort korrigiert.
- **Budget** (`maxTokensPerRun`): Summe über den obersten Lauf samt Kind-Läufen; ein Aufruf, der es überschreiten
  würde, scheitert vorab. Budget je Tag oder Monat **nicht** in 1.2 (bräuchte Abfragen über die Historie; Idee).
- **Editor:** Zeile „AI usage“ in den Lauf-Details, aufklappbar zur Tabelle je Connection und Modell (E50, Mockup E50a).

Prüfen: Summen über mehrere Aufrufe und Kind-Läufe; Rate-Limit mit steuerbarer Uhr im Test; Budget; Metriken in
Golden-Ausgabe von `/metrics`.

### S53: MCP-Server über stdio

Issue [#494](https://github.com/runnelhq/runnel/issues/494). ADR: „MCP“ (gemeinsam mit S144, S145, S151).

Ein KI-Assistent (Claude Desktop, Claude Code, andere MCP-Clients) startet `runnel mcp` als Prozess und ruft
Workflows des Projekts als Werkzeuge auf.

**Auswahl der Werkzeuge: Trigger-Typ `mcp`** (Entscheidung des Maintainers 2026-12-21). Kein Workflow ist ohne
ausdrückliche Freigabe sichtbar: Ein Assistent soll nicht jeden Workflow starten können, nur weil er im Projekt liegt.
Ein MCP-Aufruf ist fachlich ein Start von außen – wie ein HTTP-Trigger. Ein Trigger bringt mit, was gebraucht wird:
`environment`, `enabled`, Neuladen, Prüfung in `runnel validate`, Anzeige in `runnel triggers`, und für S151
Listener, TLS und Token.

```yaml
# triggers/sales-assistant.trigger.yaml – Name sales-assistant
kind: Trigger
apiVersion: runnel/v1
description: Tools for the sales assistant (Claude Desktop, Claude Code)
type: mcp
environment: prod
with:
  tools:
    - workflow: order-status
    - workflow: create-offer
  maxConcurrentRuns: 2               # Standard 4; 0: keine eigene Grenze
  timeout: 2m                        # Standard 30s
  history: all                       # Standard all
```

```text
runnel mcp C:\projekte\erp --trigger sales-assistant
claude mcp add erp -- runnel mcp C:\projekte\erp --trigger sales-assistant
```

**Felder** – bewusst das Nötigste (Entscheidung des Maintainers 2026-12-21: minimal, Erweiterungen additiv):

| Feld | Bedeutung |
|---|---|
| `with.tools[].workflow` | Name eines Workflows des Projekts; er wird ein Tool mit seinem Namen und seiner `description` |
| `with.maxConcurrentRuns` | wie beim HTTP-Trigger (ADR 0018): höchstens so viele Läufe dieses Triggers gleichzeitig, Standard 4, `0` = keine eigene Grenze. Darüber antwortet das Tool mit `isError: true` („too many runs of trigger sales-assistant, try again later“) – das Gegenstück zu `429` |
| `with.timeout` | wie beim HTTP-Trigger mit `response: run`: so lange wartet der Aufruf auf das Ende des Laufs, Standard 30s. Danach antwortet das Tool mit `isError: true` und der Lauf-ID; der Lauf läuft weiter (wie nach `504`). Abbrechen kann der Client mit `notifications/cancelled` |
| `with.history` | wie bei den anderen Triggern (`all`, `errors`, `none`); Standard **`all`** – anders als beim HTTP-Trigger mit `response: run` (`errors`), weil jeder Start durch ein Modell nachvollziehbar sein soll (ADR 0012, Leitplanken) |

- **Ausnahme von „genau ein Ziel“** (Entscheidung des Maintainers 2026-12-21): Ein Trigger vom Typ `mcp` hat kein
  `workflow:`/`pipeline:` auf oberster Ebene, sondern `with.tools`. Auch `params` auf oberster Ebene ist bei `mcp` ein
  Fehler (es müsste zu allen Workflows passen); die Parameter kommen vom Modell, sonst gelten die Standardwerte.
- **Später additiv** je Eintrag in `tools`: `name`, `description`, feste `params`, `readOnly` (MCP-Annotation
  `readOnlyHint`); weitere Arten `pipeline:` und `action:`.
- **Tool-Name** = Name des Workflows. Die Namen nach ADR 0032 passen zu den Regeln von MCP (Buchstaben, Ziffern,
  `-`, `_`, `.`), deshalb ohne Umsetzung.
- **Ohne `--trigger`** nimmt `runnel mcp` den einzigen Trigger vom Typ `mcp`; bei keinem oder mehreren ein Fehler.
- **Nur `runnel mcp`, nicht `runnel serve`** (Entscheidung des Maintainers 2026-12-21): Den Trigger bedient der Prozess,
  den der Client startet; `runnel serve` startet ihn nicht (bis S151 über HTTP). `runnel triggers` und der Editor
  zeigen ihn trotzdem an, mit „stdio (runnel mcp)“ statt eines nächsten Zeitpunkts. `enabled: false` lässt
  `runnel mcp` mit Fehler enden; `environment` gilt wie sonst, ein anderes `--environment` ist ein Fehler.
- **`runnel validate`:** Fehler, wenn ein Workflow aus `tools` fehlt, doppelt genannt ist oder `workflow:`/`params`
  oben stehen; Warnung, wenn ein Workflow keine `description` hat oder einer seiner Parameter keine (ein Modell braucht
  sie).
- **Schema eines Tools** aus den `parameters` des Workflows: `description` des Workflows,
  Parameter mit `description`, `enum`, `default`; `required`, wenn ein Parameter keinen Standardwert hat. Typen:
  `string` → `string`, `int` → `integer`, `float` → `number`, `decimal` → `number` (auch als Text angenommen, damit
  nichts gerundet wird), `bool` → `boolean`, `date` → `string` mit `format: date`, `datetime` → `string` mit
  `format: date-time`, `json` → ohne Typ.
- **Ergebnis:** `outputs` als `structuredContent` mit `outputSchema` aus den Outputs, dazu als Text (JSON) für ältere
  Clients. Ein fehlgeschlagener Lauf ist **kein** Protokollfehler, sondern `isError: true` mit dem maskierten
  Fehlertext (`run.lastError`) – so kann das Modell reagieren.
- **Fortschritt:** Log-Zeilen des Laufs als `notifications/progress`, wenn der Client ein `progressToken` sendet;
  begrenzt auf 10 je Sekunde. Nicht über `notifications/message`: Logging ist seit der Spec 2026-07-28 abgekündigt
  (SEP-2577).
- **Abbruch:** `notifications/cancelled` bricht den Lauf ab.
- **Läufe** wie sonst: Historie mit Auslöser `mcp:<trigger>`, zusätzlich `settings.maxConcurrentRuns` und Zeitlimits des Workflows,
  Fehler-Workflow, Plugins nur mit Freigabe, Secrets aus der Quelle des Benutzers, der `runnel mcp` startet.
- **stdout** gehört dem Protokoll; Log auf stderr (die Clients zeigen es an).
- **Nur Tools:** Resources, Prompts und Sampling bietet `runnel mcp` nicht an. Pipelines und zusammengesetzte Actions
  als Tools **später** (ADR 0034 lässt das offen); der Eintrag `tools` ist dafür erweiterbar (`pipeline:`, `action:`).
- **Umsetzung:** Paket `internal/mcp` (Server und später Client) auf dem offiziellen Go-SDK (Vorschlag, siehe
  unten); Befehl in `internal/cli/mcp.go`.

#### MCP: eigene Umsetzung oder SDK

Geprüft am 2026-12-21 mit `github.com/modelcontextprotocol/go-sdk` **v1.9.1** (2026-12-07).

| Kriterium | Eigene Umsetzung auf `internal/jsonrpc` | Offizielles Go-SDK |
|---|---|---|
| Spec-Versionen | selbst nachziehen; seit 2024 gab es fünf (2024-11-05, 2025-03-26, 2025-06-18, 2025-11-25, 2026-07-28), mit Aushandlung der Version, Abkündigungen (Logging, Sampling, Roots in 2026-07-28) und neuen Methoden | alle fünf, Aushandlung eingebaut; Versionstabelle im README |
| Umfang für 1.2 | Server stdio (S53) klein (geschätzt 600–900 Zeilen); dazu Client stdio und HTTP (S144), Server über Streamable HTTP mit SSE (S151), später OAuth – zusammen mehrere tausend Zeilen und ein eigener Test gegen fremde Clients | Server, Client, stdio, Streamable HTTP, Prüfung des Bearer-Tokens (`auth`), OAuth-Metadaten (`oauthex`); Conformance-Tests im SDK |
| `internal/jsonrpc` | müsste um eingehende Anfragen erweitert werden (heute nur `Call`/`Notify` mit Antworten und Notifications), dazu Batches und HTTP | bleibt für Plugins wie es ist |
| Lizenz (ADR 0004) | MIT | im Übergang von MIT zu **Apache-2.0** (Teile MIT, neue Teile Apache-2.0). Mit MIT verträglich; Runnel enthält schon Apache-2.0 (`cobra`, `aws-sdk-go-v2`), `make notices` nimmt die Lizenztexte auf |
| Neue Abhängigkeiten | keine | `google/jsonschema-go` (MIT), `segmentio/encoding` (MIT), `yosida95/uritemplate` (BSD-3), `golang.org/x/oauth2`, `x/time` (BSD); `golang-jwt/jwt` nur im Modul, nicht im Server-Pfad |
| Größe | – | Probe-Programm (Server, Client, HTTP): +2,6 MB gegenüber einem Programm nur mit `net/http`; `runnel` hat heute ~44 MB (`-s -w`) |
| Go-Version | – | verlangt Go 1.25, Runnel nutzt 1.26 |
| Stabilität | eigene | SemVer, v1 seit 2025; abgekündigte Teile bleiben mindestens zwölf Monate |
| Kontrolle über Grenzen | voll | Tools mit rohem JSON Schema (`Tool.InputSchema` ist `any`) und `ToolHandler` ohne Reflection; eigener `Transport` möglich; Body-Grenze für HTTP (`MaxRequestBodyBytes`). **Aber:** der stdio-Transport liest mit `json.Decoder` ohne Größengrenze |

**Vorschlag:** das SDK, mit diesen Regeln:

- **Gekapselt** in `internal/mcp`: Kein anderes Paket importiert das SDK (Regel in `depguard`). Ein Wechsel zu einer
  eigenen Umsetzung bleibt so auf ein Paket beschränkt.
- **Eigener stdio-Transport** über die `Transport`-Schnittstelle des SDK: eine Nachricht je Zeile, höchstens 16 MiB wie
  `internal/jsonrpc`. Wichtig vor allem für den Client (S144), wo ein fremder Server Daten schickt.
- **Schemas aus Runnel:** `inputSchema` und `outputSchema` erzeugt Runnel aus `parameters` und `outputs` und gibt sie
  als `json.RawMessage`; Tools über `Server.AddTool` mit `ToolHandler`, nicht über die generische Variante mit
  Reflection.
- **Nur Tools anbieten:** keine Resources, Prompts, kein Logging, Sampling oder Roots, auch wenn das SDK sie kann.
- **Version fest pinnen**, Updates nur mit Blick in die Versionstabelle und das Changelog des SDK; die Transkripte
  (Golden-Dateien) zeigen Änderungen auf dem Draht.
- **Im ersten Schritt prüfen:** `make notices` und `make sbom` (`-assert-licenses`) erkennen die gemischte
  `LICENSE`-Datei des SDK; sonst Ausnahme mit Begründung.

Gegen das SDK spräche nur, wenn 1.2 bei S53 stehen bliebe: Dann wäre die eigene Umsetzung kleiner als die neue
Abhängigkeit. Mit Client, HTTP und OAuth im Plan überwiegt das SDK deutlich.

Prüfen: MCP Inspector gegen `examples/hello` mit einem neuen Trigger `assistant.trigger.yaml` (Tool `hello` mit dem
Parameter `GREETING` als `enum`, Output `MESSAGE`); Claude Code ruft `hello` auf; Transkripte (initialize, tools/list, tools/call ok/Fehler, cancel) als Golden-Dateien.

### S144: MCP-Client

Issue [#830](https://github.com/runnelhq/runnel/issues/830), geteilt in S144a (stdio) und S144b (HTTP). ADR: „MCP“.
Umsetzung mit dem offiziellen Go-SDK in `internal/mcp` (siehe [S53](#mcp-eigene-umsetzung-oder-sdk)).

Workflows rufen Tools fremder MCP-Server auf: einen Prozess, den Runnel startet (stdio), oder einen Dienst im Netz
(Streamable HTTP). Der MCP-Server ist eine **Connection** – wie eine Datenbank oder ein SFTP-Server –, das Tool wird mit
der Action `mcp.call-tool` aufgerufen.

#### Connection `mcp`

```yaml
# connections/files.connection.yaml – Server aus npm, auf einen Ordner beschränkt
kind: Connection
apiVersion: runnel/v1
type: mcp
description: Read-only access to the archive folder
with:
  transport: stdio
  command: npx
  args: ["-y", "@modelcontextprotocol/server-filesystem@2.5.0", "D:\\archive"]
```

```yaml
# connections/erp-tools.connection.yaml – eigenes Programm im Projekt, Secret über env
type: mcp
with:
  transport: stdio
  command: tools/erp-mcp.exe          # relativ zum Projektordner
  env:
    ERP_TOKEN: ${secret:erp-token}
  timeout: 2m
```

```yaml
# connections/tickets.connection.yaml – Dienst im Netz
type: mcp
with:
  transport: http
  url: https://mcp.tickets.example.com/mcp
  auth: bearer
  token: ${secret:tickets-token}
```

```yaml
# connections/graph-tools.connection.yaml – Dienst mit Anmeldung über Entra ID
type: mcp
with:
  transport: http
  url: https://mcp.contoso.com/mcp
  auth: oauth2
  tokenUrl: https://login.microsoftonline.com/<tenant>/oauth2/v2.0/token
  clientId: 6f1c…
  clientSecret: ${secret:graph-tools-secret}
  scope: api://contoso-mcp/.default
```

| Feld | Gilt für | Bedeutung |
|---|---|---|
| `transport` | beide | `stdio` oder `http`, Pflicht |
| `command` | stdio | Programm, Pflicht; wie `program` bei `shell.run` (ADR 0023): Name über `PATH` oder Pfad relativ zum Projektordner, Variablen des Projekts erlaubt, keine Ausdrücke |
| `args` | stdio | Argumente, je Eintrag eines, ohne Shell; Regel für Batch-Dateien wie bei `shell.run` (betrifft `npx.cmd` unter Windows) |
| `env` | stdio | weitere Umgebungsvariablen; **einzige Stelle für Secrets** bei stdio (Argumente sind für andere Benutzer sichtbar) |
| `workdir` | stdio | Arbeitsordner relativ zum Projektordner; Standard der Projektordner |
| `url` | http | Adresse des MCP-Endpunkts, Pflicht; `https://`, `http://` nur an Loopback |
| `auth` und ihre Felder | http | dieselben wie bei der Connection `http`: `none` (Standard), `bearer` (`token`), `basic` (`user`, `password`), `apiKey` (`apiKey`, `apiKeyName`; nur im Header), `oauth2` (Client Credentials: `tokenUrl`, `clientId`, `clientSecret`, `scope`) |
| `headers` | http | weitere Header jeder Anfrage; Werte auch `${secret:…}` |
| `timeout` | beide | längste Dauer eines Tool-Aufrufs, Standard 5m; überschreibbar in der Action |

Bewusst **nicht** in S144: eine Positivliste `tools` (nicht nötig, siehe S145), OAuth mit Anmeldung eines Benutzers im Browser
(Authorization Code; für Runnel als Dienst ungeeignet), eigene Zeit für den Start (fest, siehe unten).

#### Action `mcp.call-tool`

```yaml
- id: list
  type: mcp.call-tool
  with:
    connection: files
    tool: list_directory
    arguments:
      path: "D:\\archive\\{{ formatDate(today(), 'yyyy') }}"

- id: ticket
  type: mcp.call-tool
  with:
    connection: tickets
    tool: create_ticket
    arguments:
      title: "Import failed: {{ run.lastError }}"
      priority: 2                       # Zahl bleibt Zahl
      labels: "{{ ['import', params.SOURCE] }}"   # ein Wert, der nur aus einem Ausdruck besteht, behält seinen Typ
    timeout: 30s
```

| Feld | Bedeutung |
|---|---|
| `connection` | Connection vom Typ `mcp`, Pflicht |
| `tool` | Name des Tools, Pflicht; Variablen und Ausdrücke erlaubt |
| `arguments` | Objekt mit den Argumenten; Werte mit `${…}` und `{{ … }}`; ein Wert, der nur aus einem Ausdruck besteht, behält seinen Typ (Zahl, Liste, Objekt) |
| `timeout` | überschreibt `timeout` der Connection |

Ergebnis `result.output`:

| Teil | Inhalt |
|---|---|
| `text` | alle Textteile der Antwort, mit Zeilenumbruch verbunden |
| `json` | `structuredContent`, falls der Server ihn liefert; sonst, wenn `text` genau ein JSON-Wert ist, dieser; sonst `null` |
| `content` | alle Teile in Reihenfolge: Text mit `text`; Bild und Audio nur mit `type`, `mimeType`, `size` (ohne Daten); `resource_link` mit `uri`, `name`; eingebettete Ressource mit `uri` und `text` bzw. ohne Binärdaten |
| `durationMs` | Dauer des Aufrufs |

**Fehler** (die Action scheitert, Fehler-Links greifen):

- Der Server meldet `isError: true` → Grund ist sein Text (maskiert, gekürzt auf 1.000 Zeichen):
  `tool create_ticket of connection tickets failed: priority must be between 1 and 5`.
- Unbekanntes Tool → mit Vorschlag aus `tools/list`: `connection files has no tool list_dir (did you mean
  list_directory?)`.
- Fehler des Protokolls (z. B. ungültige Argumente als JSON-RPC-Fehler `-32602`) → Meldung des Servers, maskiert.
- Zeitlimit; Abbruch des Laufs (Runnel sendet `notifications/cancelled`).
- Start scheitert (Programm nicht gefunden, endet vor dem Handshake, Handshake nicht in 60 s) → mit den letzten 20
  Zeilen von stderr.
- Antwort größer als 4 MiB → Fehler statt Kürzen (gekürztes JSON wäre falsch).
- HTTP: 401/403 (`the MCP server refused the sign-in`), andere Statuscodes, Zertifikat, Weiterleitung.

Ohne eigene Prüfung der Argumente gegen `inputSchema` in S144: das tut der Server, und seine Meldung wird
durchgereicht. Mit S145 prüft der Editor gegen die geladenen Schemas.

#### Ablauf

- **Eine Sitzung je Lauf und Connection**, beim ersten Gebrauch geöffnet und am Ende des Laufs geschlossen – wie die
  Prozesse von Plugins (ADR 0019). Aufgerufene Workflows und zusammengesetzte Actions teilen sie wie bei Plugins.
- **stdio:** Start mit `internal/proc` im Prozessbaum (Job Object unter Windows), Handshake (`initialize`, Aushandlung der
  Version durch das SDK) in höchstens 60 s – genug für den ersten Download über `npx`. Ende: stdin schließen, 5 s
  warten, dann den Prozessbaum beenden. Endet der Prozess mitten im Lauf, scheitern laufende und folgende Aufrufe dieses
  Laufs mit Exit-Code und den letzten Zeilen von stderr; kein Neustart im selben Lauf.
- **http:** Sitzung mit `Mcp-Session-Id`, am Ende `DELETE`. Tool-Aufrufe werden **nicht** wiederholt (sie sind nicht
  idempotent); nur der Ereignis-Strom darf sich neu verbinden (SDK).
- **Gleichzeitige Aufrufe** (`forEach` mit `parallel`, später Agenten) teilen die Sitzung; höchstens 4 gleichzeitig je
  Sitzung, weitere warten.
- **stderr** des Prozesses als Log-Zeilen der Action mit Präfix (`files: …`), maskiert, je Zeile höchstens 1.000 Zeichen,
  höchstens 100 Zeilen je Lauf, dann ein Hinweis.
- **Fortschritt:** Runnel sendet ein `progressToken`; `notifications/progress` des Servers erscheinen als Log-Zeilen,
  höchstens eine je Sekunde.
- **`tools/list`** einmal je Sitzung (für die Prüfung des Namens), neu nach `notifications/tools/list_changed`.
- **Fähigkeiten des Clients:** keine. Runnel bietet weder Roots noch Sampling noch Elicitation an; fordert ein Server sie
  trotzdem an, bekommt er „method not found“. Sampling hieße: der fremde Server nutzt unser Modell auf unsere Kosten.

#### Prüfungen ohne Lauf (`runnel validate`, Editor)

`runnel validate` **startet keinen Server** und baut keine Verbindung auf.

- Fehler: Felder passen nicht zu `transport` (z. B. `url` bei stdio); `command` fehlt oder ist mit Pfad nicht im
  Projekt zu finden; `${secret:…}` außerhalb von `env`, `headers` und den Feldern der Anmeldung; Anmeldung mit `http://`
  an einen anderen Rechner; `mcp.call-tool` mit einer Connection anderen Typs.
- Warnungen: `http://` ohne Anmeldung an einen anderen Rechner; **Paketstarter ohne feste Version** – `npx`, `pnpm dlx`,
  `bunx`, `uvx`, `pipx run` mit einem Paket ohne `@<version>` bzw. `==<version>`: `args installs the newest version of
  @modelcontextprotocol/server-filesystem at every start; pin a version, e.g. @modelcontextprotocol/server-filesystem@2.5.0`.

#### Test connection

Startet den Server bzw. verbindet sich, führt den Handshake aus, liest `tools/list` und beendet die Sitzung:
`reached secure-filesystem-server 2.5.0 (protocol 2026-07-28), 14 tools: read_text_file, list_directory, …`.
Höchstens 60 s bei stdio, 15 s bei http; wie bei allen Connections nur für gespeicherte Dateien. Der Test startet ein
Programm – das ist ausdrücklich gewollt und entspricht „Ausführen“, nicht „Öffnen“.

#### Sicherheit

- **Code aus dem Netz:** `npx` und ähnliche laden fremden Code und führen ihn mit den Rechten von Runnel aus (beim
  Dienst: dessen Konto). Es gilt die Regel von `shell.run` (ADR 0023): Wer Projektdateien schreiben darf, darf
  Programme starten – keine eigene Freigabe. Gegenmittel: Warnung bei Paketen ohne Version, Empfehlung in der Doku
  (feste Version, besser ein geprüftes Programm im Projekt oder installiert).
- **Umgebung:** Der Prozess erbt die Umgebung von Runnel **ohne `RUNNEL_MASTER_KEY`** und ohne die Variablen, aus
  denen Secrets des Laufs kommen (`${env:…}` in Secret-Feldern), plus `env` der Connection.
- **Antworten sind Daten:** Größe begrenzt (16 MiB je Nachricht im eigenen stdio-Transport, 4 MiB je Ergebnis),
  maskiert, nie ausgeführt. Was ein Agent daraus macht, regelt S146 (Prompt-Injection).
- **HTTP:** Anmeldung nur an den Host von `url`, Weiterleitungen werden nicht verfolgt, Zertifikat immer geprüft,
  Body der Antworten begrenzt, Zeitlimit.
- **Windows-Dienst:** `npx` braucht Node.js im `PATH` des Dienstkontos; die Doku empfiehlt dort ein Programm mit
  absolutem Pfad oder im Projekt.
- Einträge im Bedrohungsmodell: Lieferkette (Pakete aus npm/PyPI), bösartiger Server (Antworten, Anfragen an den
  Client), Weitergabe von Secrets an den Server.

#### Teilung und Prüfen

| Teil | Inhalt | Prüfen |
|---|---|---|
| **S144a** | `internal/mcp` (Client, eigener stdio-Transport), Connection `mcp` mit `transport: stdio`, `mcp.call-tool`, Prüfungen, Test connection, Umgebung ohne `RUNNEL_MASTER_KEY` | Test-Server in Go (`internal/mcp/mcptest`, wie `plugintest`): Text, `structuredContent`, `isError`, unbekanntes Tool, Zeitlimit, Abbruch mitten im Aufruf, Absturz, zu große Nachricht und Antwort, Anfrage nach Sampling, stderr maskiert; Windows und Linux in der CI; Beispiel unter `examples/ai/` (nur `runnel validate`) |
| **S144b** | `transport: http` mit Anmeldung, eigener `http.Client` (keine Weiterleitungen, Grenzen) | Test-Server über `httptest`: 401, 403, Weiterleitung abgelehnt, Token nur an den Host, OAuth2 mit Test-Token-Endpunkt, Sitzung beendet |

Doku: Abschnitt in `docs/dev/` bzw. Referenz der Action, Konzept, CHANGELOG; neue Abhängigkeit (SDK) mit Begründung im
PR von S144a, falls S53 sie nicht schon eingeführt hat.

### S145: Tools eines MCP-Servers im Editor

**Nicht in 1.2** (Maintainer 2026-12-22): ohne Milestone; `mcp.call-tool` funktioniert ohne, Tool und Argumente stehen im YAML.

Issue [#831](https://github.com/runnelhq/runnel/issues/831). Bis 2026-12-21 „MCP-Server als Plugin-Quelle“; nach
Prüfung der Notwendigkeit (unten) **Vorschlag:** keine eigenen Typen je Tool, sondern Auswahl und Formular für
`mcp.call-tool` im Editor. Weicht von ADR 0012 Abschnitt 4 („Plugin-Quelle“) ab – festzuhalten in der ADR „MCP“.

#### Prüfung der Notwendigkeit

ADR 0012 sah vor, dass die Tools einer MCP-Connection als eigene Actions `mcp-<connection>.<tool>` in der Palette
erscheinen. Seit S144 kann jeder Workflow jedes Tool mit `mcp.call-tool` aufrufen. Was eigene Typen **zusätzlich**
bringen würden, und was sie kosten:

| Nutzen eigener Typen | Gibt es auch ohne sie? |
|---|---|
| Tools in der Palette finden | Auswahlliste der Tools im Formular von `mcp.call-tool`, nach „Load tools“ |
| Formular aus `inputSchema` | dasselbe Formular unter `arguments` |
| Kürzeres YAML (`with:` statt `tool:` + `arguments:`) | nein – zwei Zeilen mehr je Aufruf |
| Prüfung der Argumente vor dem Lauf | im Editor gegen die geladenen Schemas; `runnel validate` bleibt ohne Server |

| Kosten eigener Typen |
|---|
| **Typnamen hängen am Namen der Connection:** Umbenennen der Connection ändert alle Typen und bricht Workflows; ein Namensraum je Connection widerspricht dem Gedanken, dass ein Namensraum einem Anbieter gehört (ADR 0013) |
| **Typen, die erst nach dem Start eines Programms existieren:** Katalog, Prüfung und Editor bräuchten einen Zwischenspeicher, sonst sind Workflows ohne laufenden Server „ungültig“; Warnungen und veraltete Stände müssten erklärt werden |
| **Umsetzung der Namen** (`list_directory` → `list-directory`), Kollisionen, Abweichung zwischen Datei und Server |
| **Stabilität (ADR 0029):** Typnamen sind Zusagen; hier bestimmt sie ein fremder Server, der Tools jederzeit umbenennen kann |
| Sonderfälle in Katalog, `runnel catalog`, Vertragstest, Formularen und Tests (`reach`, Mocks je Typ) |

**Vergleich mit anderen Werkzeugen** (Recherche 2026-12-21):

| Werkzeug | Tools in Workflows | Tools für Agenten |
|---|---|---|
| n8n | **ein** Knoten „MCP Client“: Tool aus einer Liste, die vom Server geholt wird; Argumente als Formular je Parameter („Manual“) oder als JSON | eigener Knoten „MCP Client Tool“ am Agenten: alle Tools, ausgewählte oder alle außer ausgewählten |
| Make | **ein** Modul „MCP Client“ in Szenarien | „Call a tool“ als Werkzeug des Agenten |
| Zapier | **eine** Action „Run tool“ (und „Run Read-Only Tool“) von „MCP Client by Zapier“, nur Remote-Server | – |
| Kestra | – | MCP-Clients (stdio, HTTP, Docker) nur als Werkzeuge der Task `AIAgent` |
| Copilot Studio | – | Tools eines MCP-Servers erscheinen automatisch als Werkzeuge des Agenten |

Kein Werkzeug macht aus jedem MCP-Tool einen eigenen Baustein der Palette. Üblich ist **ein** allgemeiner Baustein mit
Auswahl des Tools und Formular aus dem Schema – also `mcp.call-tool` mit guter Unterstützung im Editor – und für Agenten
eine Auswahl der Tools (bei Runnel: `tools` unter `mcp:` in `ai.agent`, S146).

**Ergebnis:** Eigene Typen sind nicht nötig. Der Nutzen lässt sich im Editor fast vollständig ohne ihre Kosten
erreichen. Der Namensraum `mcp-<connection>` bleibt reserviert (ADR 0013), wird aber nicht genutzt; additiv nachrüstbar,
falls sich Bedarf zeigt. Eine Positivliste `tools` in der Connection entfällt ebenfalls: `mcp.call-tool` nennt das Tool
ausdrücklich, ein Agent hat seine eigene Liste.

#### Inhalt

**Tools laden (Server und CLI).**

```text
GET /api/v1/connections/{name}/mcp-tools        # startet bzw. verbindet, listet, beendet
runnel mcp tools <connection> [projekt] [--json]
```

```json
{
  "server": { "name": "secure-filesystem-server", "version": "2.5.0", "protocol": "2026-07-28" },
  "tools": [
    {
      "name": "list_directory",
      "title": "List Directory",
      "description": "Get a detailed listing of all files and directories in a specified path …",
      "inputSchema": { "type": "object", "properties": { "path": { "type": "string" } }, "required": ["path"] },
      "readOnly": true
    }
  ],
  "loadedAt": "2026-12-21T10:15:00Z"
}
```

- Nur auf ausdrücklichen Wunsch („Load tools“ bzw. der Befehl) – wie „Test connection“: nur gespeicherte Connections,
  aufgelöst wie für einen Lauf, höchstens 60 s (stdio) bzw. 15 s (http), höchstens ein Abruf je Connection gleichzeitig.
- Ergebnis im Speicher des Servers je Connection, bis die Datei der Connection sich ändert oder neu geladen wird; **nicht**
  im Projekt und nicht im Datenordner (keine veralteten Stände zwischen Sitzungen).
- Grenzen: höchstens 1.000 Tools, je Beschreibung 4.000 Zeichen und je Schema 256 KiB (darüber gekürzt bzw. ohne Schema
  mit Hinweis).
- `runnel mcp tools` zeigt dasselbe in der Konsole – hilfreich ohne Editor und für KI-Assistenten, die YAML schreiben.

**Editor (nach Mockup E51a).** Im Formular von `mcp.call-tool`:

- `tool` als Auswahlliste nach „Load tools“ (Name, Titel, Beschreibung, Hinweis „read-only“); freie Eingabe bleibt
  möglich, z. B. für Ausdrücke oder ohne geladene Tools.
- `arguments` als **Formular aus `inputSchema`** (Pflichtfelder, `enum` als Auswahl, Zahlen, Wahrheitswerte, Texte; jedes
  Feld auch als Ausdruck), umschaltbar auf YAML/JSON. Verschachtelte Objekte und Listen ab der zweiten Ebene sowie
  Schemas mit `oneOf`/`anyOf` zeigen das Formular nicht, sondern YAML/JSON – wie n8n mit „Manual“ und „JSON“.
- Hinweise im Panel „Problems“ gegen das geladene Schema: Pflichtargument fehlt, unbekanntes Argument, falscher Typ
  bei festen Werten, unbekanntes Tool. Ohne geladene Tools keine Hinweise.
- Dieselbe Liste dient später der Auswahl unter `mcp:` in `ai.agent` (S146, E50).

**Nicht im Inhalt:** eigene Typen je Tool, Positivliste in der Connection, Zwischenspeicher auf der Platte, Prüfung
gegen Schemas in `runnel validate`.

#### Sicherheit

- „Load tools“ startet ein Programm bzw. verbindet sich – gleiche Regeln wie „Test connection“ (ausdrücklich, nur
  gespeicherte Connections, Zeitgrenze).
- Namen, Titel, Beschreibungen und Schemas kommen vom fremden Server: im Editor **nur als Text** dargestellt (kein HTML,
  kein Markdown mit Links), gekürzt; das Formular folgt nur der unterstützten Teilmenge des Schemas, Tiefe begrenzt.
- Die API gibt nichts aus der Connection zurück (keine Secrets), nur die Antwort des Servers, maskiert.

#### Teilung und Prüfen

| Teil | Inhalt | Prüfen |
|---|---|---|
| **S145** | Endpunkt `GET /connections/{name}/mcp-tools`, Befehl `runnel mcp tools`, Speicher je Connection, Grenzen | Test-Server aus S144a: Liste, Grenzen (zu viele Tools, großes Schema), Zeitgrenze, nicht gespeicherte Connection (404), gleichzeitiger Abruf (409); Golden-Ausgabe von `runnel mcp tools`; `docs/dev/API.md` |
| **E51a** ([#860](https://github.com/runnelhq/runnel/issues/860)) | Mockup: Auswahl des Tools, Formular der Argumente mit Umschalten, Hinweise | Mockup-PR (hell/dunkel) |
| **E51b** ([#861](https://github.com/runnelhq/runnel/issues/861)) | Umsetzung im Editor | Vitest für Schema → Formular → YAML; Playwright: laden, auswählen, ausfüllen, umschalten |

Hängt ab von S144a.

### S146: Agenten (`ai.agent`)

Issue [#832](https://github.com/runnelhq/runnel/issues/832). ADR: „Agenten“ (präzisiert ADR 0012, Abschnitte 5 und 6).

Ein Agent ist ein Sprachmodell, das selbst entscheidet, welche Werkzeuge es in welcher Reihenfolge aufruft, bis es
antworten kann. Anders als bei `mcp.call-tool` (Werkzeug fest im Workflow) wählt das Modell zur Laufzeit – deshalb
gehören Positivliste und Grenzen zum Kern.

```yaml
- id: support
  type: ai.agent
  with:
    connection: claude
    system: |
      You answer questions of the sales team about orders and customers.
      Use the tools. If you cannot find something, say so.
    prompt: "{{ params.QUESTION }}"
    tools:
      - workflow: lookup-customer          # Werkzeug = Workflow (Parameter → Schema, Outputs → Ergebnis)
      - workflow: order-status
        description: Status and delivery date of an order by its number
      - action: project.create-ticket      # zusammengesetzte Action des Projekts
        with: { queue: sales }             # feste Werte, für das Modell unsichtbar
        maxCalls: 1
      - mcp: tickets                       # MCP-Connection
        tools: [search_tickets]            # Positivliste innerhalb des Servers (Pflicht)
    maxSteps: 10
    schema:                                # optional, wie ai.chat
      type: object
      properties: { answer: { type: string }, sources: { type: array, items: { type: string } } }
      required: [answer]
```

#### Einordnung

| Werkzeug | Agent als | Werkzeuge |
|---|---|---|
| n8n | Knoten „AI Agent“ mit angehängten Unterknoten (Modell, Gedächtnis, Tools) | Knoten, Workflows, MCP |
| Kestra | Task `AIAgent` in YAML mit Liste `tools` | Flows, Tasks, MCP |
| Make, Zapier | Agent als eigenes Objekt außerhalb des Ablaufs | Szenarien bzw. Zaps, Apps |
| **Runnel** | **eine Action im Workflow**, Liste `tools` | **Workflows, zusammengesetzte Actions, MCP-Tools** |

Runnel bleibt bei ADR 0012: Die Schleife liegt **in der Action**, der Workflow-Graph sieht einen Schritt. So gelten
Links, `retry`, `timeout`, `forEach`, Fehler-Workflow und `runnel test` unverändert.

#### Felder

| Feld | Bedeutung |
|---|---|
| `connection`, `model`, `system`, `prompt`, `messages`, `schema`, `maxTokens`, `temperature`, `timeout` | wie `ai.chat` (S141); `maxTokens` je Antwort des Modells |
| `tools` | Liste der Werkzeuge (Pflicht, mindestens eines; sonst ist es `ai.chat`) |
| `maxSteps` | Höchstzahl der Antworten des Modells, Standard 10, höchstens 50 |

#### Werkzeuge

| Art | Name für das Modell (Standard) | Schema für das Modell | Ausführung | Feste Werte |
|---|---|---|---|---|
| `workflow: <name>` | Name des Workflows | aus `parameters` wie beim MCP-Server (S53) | Kind-Lauf wie `core.run-workflow`; Ergebnis = `outputs` | `params` |
| `action: project.<name>` | Name ohne `project.` | aus dem Kopf der zusammengesetzten Action | wie ein Schritt mit dieser Action; Ergebnis = ihre Outputs | `with` |
| `mcp: <connection>` + `tools: [...]` | Name des Tools | `inputSchema` des Servers | wie `mcp.call-tool` | – |

- **Positivliste, nichts implizit.** MCP-Tools nur mit Liste, kein „alle Tools des Servers“. Fordert das Modell ein
  nicht gelistetes Werkzeug an, bekommt es ein Fehlerergebnis (`unknown tool`), der Agent läuft weiter.
- **Keine eingebauten Actions und keine Plugin-Actions direkt** (entschieden 2026-12-22): `file.delete` oder `shell.run` mit vom
  Modell gewählten Argumenten wären zu weit. Wer sie braucht, baut einen Workflow oder eine zusammengesetzte Action mit
  engem Vertrag – das ist die eigentliche Leitplanke. Additiv später möglich.
- **Je Werkzeug:** `name` (Regeln der Anbieter: `[A-Za-z0-9_-]`, höchstens 64 Zeichen; doppelte Namen sind ein Fehler
  in `runnel validate`), `description` (Standard aus dem Ziel; ohne Beschreibung Warnung, weil das Modell sonst rät),
  feste Werte und `maxCalls` (Standard keine Grenze außer `maxSteps`).
- **Feste Werte** stehen nicht im Schema für das Modell und überschreiben, was es trotzdem schickt. Ein fester Wert für
  einen Parameter, den es nicht gibt, ist ein Fehler.
- **Prüfung der Argumente** vor dem Aufruf gegen das Schema: Ein falscher Typ oder ein fehlendes Pflichtfeld geht als
  Fehlerergebnis an das Modell zurück (es kann sich korrigieren), ohne einen Lauf zu starten.

#### Ablauf

1. Runnel sendet System-Prompt, Nachrichten und die Werkzeugliste (Namen, Beschreibungen, Schemas) an das Modell.
2. Antwortet das Modell mit Werkzeugaufrufen, führt Runnel sie **nacheinander** aus (entschieden 2026-12-22; parallel
   später als Option) und schickt die Ergebnisse zurück. Jede Antwort des Modells ist ein Schritt.
3. Das wiederholt sich, bis das Modell ohne Werkzeugaufruf antwortet. Mit `schema` wird diese Antwort wie bei
   `ai.chat` als strukturierte Ausgabe angefordert und geprüft.

- **Ergebnisse an das Modell:** Outputs als JSON, maskiert (Ü3: ein Secret-Wert im Ergebnis bricht ab, es wird nichts
  gesendet) und auf 64 KiB gekürzt mit Hinweis `[truncated]` (Ü5).
- **Fehler eines Werkzeugs** (Lauf gescheitert, `isError`, Zeitlimit, unbekanntes Werkzeug, `maxCalls` erreicht) gehen
  als Fehlerergebnis mit dem maskierten Fehlertext an das Modell; der Agent scheitert nicht daran.
- **Der Agent scheitert** bei: Fehler des Anbieters (nach den Wiederholungen des Clients), `maxSteps` erreicht (`agent
  stopped after 10 steps without an answer`), Budget der Connection (S143), Verlauf über 1 MiB (Ü5; kein Kürzen oder
  Zusammenfassen in 1.2), Schema der Antwort verletzt, Secret im Verlauf, Abbruch, `timeout` der Action. Ein laufender
  Kind-Lauf wird dabei abgebrochen.
- **Kind-Läufe** wie bei `core.run-workflow`: dasselbe Environment, eigener Eintrag in der Historie mit `parent_id`,
  Auslöser `agent:<schritt-id>`, eigene Secrets und Zeitlimits; die Aufruftiefe (Agent → Workflow → Agent …) ist
  gemeinsam mit Sub-Workflows und Bausteinen auf 10 begrenzt.
- **Log:** eine Zeile je Schritt (`step 2: order-status (0.4s), 1,830 in / 95 out tokens`), keine Prompts und Ergebnisse
  im Log (die stehen maskiert in den Schrittdaten).

#### Ergebnis

`result.output`: `text`, `json` (mit `schema`), `stopReason`, `usage` (Summe aller Schritte), `steps` (je Werkzeugaufruf
Name, Argumente maskiert, Status, Dauer, Lauf-ID eines Kind-Laufs) und `messages` (Verlauf für eine Fortsetzung, z. B.
im Chat, S150; mit denselben Grenzen).

#### Leitplanken

ADR 0012, Abschnitt 6, konkretisiert:

- Positivliste, feste Werte, `maxCalls`, `maxSteps`, Budget und Rate-Limit der Connection, Aufruftiefe.
- **Prompt-Injection:** Inhalte aus Mails, Webseiten oder Tickets können Anweisungen enthalten. Runnel kann das nicht
  erkennen; es begrenzt den Schaden über die Liste oben und Freigaben (S149). Eintrag im Bedrohungsmodell; die Doku
  empfiehlt, als Werkzeuge vor allem lesende Workflows anzubieten und für alles, was schreibt oder sendet, `maxCalls`
  und eine Freigabe.
- **Freigabe je Werkzeug** (`approve: true`) kommt mit S149, nicht mit S146 – sie braucht den Status `waiting`
  (entschieden 2026-12-22).
- **Hinweis** in `runnel validate` (entschieden 2026-12-22), wenn ein Werkzeug Außenwirkung hat (`reach` seiner Schritte, ADR 0033)
  und weder `maxCalls` noch (ab S149) `approve` gesetzt ist: `tool create-ticket can write or send; consider maxCalls
  or approve`.

#### Tests

- `ai.agent` hat `reach: outside`; `runnel test` ersetzt den ganzen Agenten durch einen Mock (ADR 0033). Agenten mit
  festgelegten Antworten des Modells zu testen („Skript“ für das Modell) ist eine Idee nach 1.2.
- Go-Tests mit einem Testdouble des Anbieters, das eine vorher festgelegte Folge von Werkzeugaufrufen liefert:
  Positivliste, unbekanntes Werkzeug, falsche Argumente, feste Werte, `maxCalls`, `maxSteps`, Fehler eines Werkzeugs,
  Secret im Ergebnis, Budget, Abbruch während eines Kind-Laufs, Tiefe; beide Protokolle (`api: anthropic`, `openai`).
- Beispiel unter `examples/ai/` (Auskunft zu Bestellungen mit zwei Workflows als Werkzeugen).

#### Nicht in S146

Gedächtnis über Läufe hinweg (kommt mit dem Chat-Trigger, S150), Zusammenfassen langer Verläufe, parallele
Werkzeugaufrufe, mehrere Agenten, die sich gegenseitig beauftragen (geht über Workflows mit `ai.agent` als Werkzeug,
aber ohne eigene Funktion), Pipelines als Werkzeuge.

Umfang geschätzt 800–1.000 Zeilen Produktivcode: **Teilung** (entschieden 2026-12-22) [#863](https://github.com/runnelhq/runnel/issues/863) S146a (Ablauf mit Werkzeugen vom Typ `workflow`, Ergebnis,
Grenzen) und [#864](https://github.com/runnelhq/runnel/issues/864) S146b (Werkzeuge `action` und `mcp`, Hinweis in `runnel validate`).

### E50: Agenten und Sprachmodelle im Editor

Issues [#833](https://github.com/runnelhq/runnel/issues/833) (Mockup), [#834](https://github.com/runnelhq/runnel/issues/834).

Der Editor soll vier Dinge leisten: zeigen, **welche Werkzeuge** ein Agent hat; Werkzeuge, Prompts und die Form der
Antwort **ohne YAML** einstellen; nach einem Lauf zeigen, **was das Modell getan hat**; den **Verbrauch** sichtbar
machen. Heute zeigt das Formular Listen von Objekten wie `tools` nur als Hinweis auf die YAML-Ansicht.

#### 1. Canvas: Werkzeuge am Knoten (A) oder eigene Knoten (B)

| | A: Werkzeuge als Chips am Agent-Knoten | B: Werkzeuge als Knoten mit Link-Typ `tool` |
|---|---|---|
| Darstellung | Zeile unter dem Knoten wie die Chips für `forEach` oder `copies`: „3 tools“ und die Namen mit Symbol je Art | Werkzeuge als eigene Knoten, gestrichelter Link zum Agenten (wie die Unterknoten bei n8n) |
| Format | unverändert (`with.tools`) | Erweiterung von `runnel/v1`: Knoten, die nur über `tool`-Links laufen; Prüfung, Layout, Kopieren, `yamledit`, Engine |
| Verhältnis zur Ausführung | passt: Die Schleife liegt in der Action, der Graph sieht einen Schritt (S146) | Knoten, die nie im Ablauf laufen, mitten im Ablauf – erklärungsbedürftig |
| Aufwand | Editor | Format, Prüfung, Engine, Editor |

**Entschieden (2026-12-22): A.** B widerspricht dem Modell „ein Schritt“ und kostet ein neues Format für ein Problem, das A löst.
ADR 0012, Abschnitt 5 („später Link-Typ `tool`“) wird in der ADR „Agenten“ entsprechend präzisiert; B bleibt als Idee.

Am Knoten (A):

- Chips mit Symbol je Art (Workflow, zusammengesetzte Action, MCP-Server); höchstens drei, dann „+2“. Ein Klick
  öffnet das Ziel (Datei des Workflows bzw. der Action, Connection), wie „Open definition“ (E44b2a).
- Hinweise aus `runnel validate` (Werkzeug fehlt, Außenwirkung ohne `maxCalls`) als Marke am Chip, nicht nur über
  die Farbe.
- Nach einem Lauf: Anzahl der Aufrufe je Werkzeug am Chip („order-status ×2“), gescheiterte Aufrufe mit Marke.
- `ai.chat` und `ai.agent` bekommen eigene Symbole in der Kategorie `ai` (Ü9).

#### 2. Formular von `ai.chat` und `ai.agent`

Abschnitte im Panel (gleich für Action und Transform, wo die Felder es gibt):

| Abschnitt | Inhalt |
|---|---|
| Model | `connection` (Auswahl der Connections vom Typ `ai`), `model` (Platzhalter: Modell der Connection), `temperature`, `maxTokens` |
| Instructions | `system` (mehrzeilig), `prompt` (Ausdruckseditor), `messages` (Ausdruck) |
| Tools (nur `ai.agent`) | Liste der Werkzeuge, siehe unten |
| Answer | Form der Antwort (`schema`), siehe unten; beim Transform dazu `into` und `as` |
| Limits | `maxSteps` (nur `ai.agent`), `timeout`; Grenzen der Connection als Hinweis |

**Werkzeuge** als Karten, „Add tool“ mit Auswahl der Art:

- **Workflow:** Auswahl aus den Workflows des Projekts. Die Parameter des Workflows erscheinen als Zeilen (Name, Typ,
  Beschreibung). Je Zeile: „set by the model“ (Standard) oder ein fester Wert (Feld `params`). So sieht man, was das
  Modell ausfüllt – wie beim Hinweis „Declared by …“ von `core.run-workflow`, nur als Tabelle.
- **Composite action:** Auswahl aus den Typen `project.*`; die Felder aus dem Kopf wie beim Workflow (`with`).
- **MCP server:** Auswahl der Connections vom Typ `mcp`; „Load tools“ (S145) zeigt die Tools als Kästchen mit
  Beschreibung und Hinweis „read-only“, ohne Laden ein Textfeld je Name.
- Je Karte: `name` (Platzhalter: Name des Ziels), `description` (Platzhalter: Beschreibung des Ziels, Warnung ohne),
  `maxCalls`; Verschieben, Entfernen; Probleme an der Karte (wie Einträge von Listen, E14b).
- **„What the model sees“** (aufklappbar): die Werkzeugliste, wie sie an das Modell geht (Name, Beschreibung,
  Schema). Sie kommt vom Server aus der Prüfung (`POST /validate` liefert sie für Schritte vom Typ `ai.agent`; entschieden
  2026-12-22), damit Editor und Lauf dieselbe Abbildung nutzen. Wichtig zum Verbessern von Beschreibungen.

**Form der Antwort** (`schema`), gemeinsam für `ai.chat` (Action und Transform) und `ai.agent`:

- Auswahl „Text“ (ohne `schema`) oder „Fields“: Tabelle mit Name, Typ (`string`, `integer`, `number`, `boolean`,
  Liste, Objekt), Pflicht, erlaubte Werte, Beschreibung. Das deckt die unterstützte Teilmenge (S141) für flache
  Antworten ab.
- Verschachtelte Objekte und Listen von Objekten nur in der Ansicht „YAML/JSON“ des Felds; das Formular zeigt sie
  dann als Hinweis, wie heute bei Listen.
- Beim Transform zeigt der Abschnitt die Felder, die entstehen (`into: fields`), mit ihren Typen (S142) – dieselbe
  Anzeige wie die ausgehenden Felder anderer Transforms.

#### 3. Daten eines Laufs: Verlauf des Agenten

Im Tab „Data“ (E23a) zeigt ein Schritt `ai.agent` statt Eingabe/Ausgabe als Baum einen **Verlauf**:

1. je Antwort des Modells eine Zeile: Schritt, Dauer, Token, Text (gekürzt, aufklappbar);
2. darunter je Werkzeugaufruf: Name, Argumente (maskiert), Status, Dauer, Ergebnis (gekürzt wie an das Modell
   gesendet); bei einem Kind-Lauf „Open run“ (öffnet den Lauf wie in der Historie);
3. am Ende die Antwort (`text` bzw. `json` als Baum) und `stopReason`;
4. bei einem Fehler die Stelle im Verlauf (z. B. „stopped after 10 steps“).

Die Daten kommen aus `result.output` (`steps`, `messages`), maskiert und mit den Grenzen der Schrittdaten; kein neuer
Endpunkt. „Raw“ schaltet auf den bisherigen Baum. `ai.chat` zeigt Eingabe (gesendete Nachrichten) und Antwort wie
bisher, dazu Modell und Token im Kopf.

#### 4. Verbrauch im Lauf

- Lauf-Details (`RunInfoBar`, Historie): Zeile „AI usage“ mit Summe aus Aufrufen und Token
  (`4 calls · 12,480 in / 1,210 out tokens`), aufklappbar zur Tabelle je Connection und Modell; mit Kind-Läufen als
  „incl. child runs“.
- Am Schritt im Tab „Data“: Token dieses Schritts im Kopf.
- Kein Geld (S143).

#### 5. Mockup E50a

Entschieden 2026-12-22. Zustände unter `design/mockups/e50-ai.html` (hell und dunkel, PNG): `node` (Agent mit Chips, mit Hinweis, nach einem
Lauf), `chat-form` (`ai.chat` mit „Fields“), `agent-form` (Werkzeuge: Workflow mit festem Wert, Composite action, MCP
mit geladenen Tools, „What the model sees“ aufgeklappt), `transform` (`ai.chat` in einer Pipeline mit entstehenden
Feldern), `trace` (Verlauf mit zwei Werkzeugaufrufen, einer gescheitert), `trace-error` (`maxSteps` erreicht), `usage`
(Lauf mit Tabelle je Modell). B wird nur in einem Satz als verworfen genannt.

#### 6. Umsetzung E50b, geteilt (entschieden 2026-12-22)

| Teil | Inhalt | Hängt ab von |
|---|---|---|
| E50b1 ([#865](https://github.com/runnelhq/runnel/issues/865)) | Symbole und Kategorie, Formular von `ai.chat` (Action und Transform) mit „Form der Antwort“, „AI usage“ im Lauf | E50a, S141, S142, S143 |
| E50b2 ([#866](https://github.com/runnelhq/runnel/issues/866)) | Formular von `ai.agent` mit Werkzeugen und „What the model sees“ (Server: Werkzeugliste in `POST /validate`), Chips am Knoten | E50b1, S146a (MCP-Karten mit S146b und S145) |
| E50b3 ([#867](https://github.com/runnelhq/runnel/issues/867)) | Verlauf im Tab „Data“, Aufrufe je Werkzeug am Chip | E50b2 |

Prüfen: Vitest für Formular ↔ YAML (Werkzeuge mit festen Werten, Schema-Tabelle ↔ JSON Schema, verschachtelte Schemas
bleiben unverändert); Playwright je Teil (Werkzeug hinzufügen, fester Wert, Entfernen; Verlauf mit Kind-Lauf;
Verbrauch).

### S147: Text lesen, zerlegen und Embeddings

Issue [#835](https://github.com/runnelhq/runnel/issues/835). **Nicht in 1.2** (Maintainer 2026-12-22): ohne Milestone, nach
Bedarf; die Punkte dieses Abschnitts und von S148 sind Vorschläge, vor der Umsetzung zu bestätigen.

RAG („Retrieval-Augmented Generation“) heißt: Texte vorab in Abschnitte zerlegen, je Abschnitt einen Vektor
berechnen und speichern (**Indizieren**, eine Pipeline); bei einer Frage die ähnlichsten Abschnitte suchen und dem
Modell mitgeben (**Fragen**, ein Workflow oder ein Werkzeug eines Agenten). S147 liefert die Bausteine fürs
Indizieren, S148 Speichern und Suchen.

```yaml
# pipelines/index-handbook.pipeline.yaml
transforms:
  - id: docs
    type: file.list
    with: { folder: handbook, pattern: "*.md", recursive: true }
  - id: read
    type: file.read                    # neu als Transform
    with: { field: path, as: content }
  - id: chunks
    type: ai.chunk
    with: { field: content, size: 1500, overlap: 200 }
  - id: vectors
    type: ai.embed
    with: { connection: local, model: nomic-embed-text, field: chunk, as: embedding }
  - id: save
    type: db.table-output
    with: { connection: knowledge, table: chunks, fields: [path, chunkIndex, chunk, embedding] }
```

#### Text lesen: Transform `file.read`

Ganze Textdateien als Datensatz liest heute kein Transform. Der erste Entwurf sah dafür eine Option `content: text` an
`file.list` vor. **Vorschlag stattdessen: Transform `file.read`**, das Gegenstück zur Action `file.read` (gleicher Name,
gleiche Aufgabe, ADR 0013):

- liest je Datensatz die Datei aus dem Feld `field` (Standard `path`) in das Feld `as` (Standard `content`); Felder
  `encoding` (wie die Action: `auto` mit `internal/textenc`), `maxSize` (Standard 10MB), `ifMissing` (`fail`,
  `empty`);
- dazu die Felder `size` und `modified`, falls sie noch fehlen;
- Fehler je Datensatz (zu groß, nicht lesbar, nicht dekodierbar, Binärdatei) über den Fehler-Link (`recordErrors`),
  sonst endet die Pipeline;
- `reach: outside` wie die Action; Pfade relativ zum Projektordner (ADR 0020).

Vorteile gegenüber der Option an `file.list`: Pfade können aus jeder Quelle kommen (Datenbank, CSV, `transfer.list`
nach `transfer.download`), und vor dem Lesen kann gefiltert werden – Grundlage für das Indizieren nur geänderter
Dateien (unten). Gemessen wird der Speicher wie bei anderen Transforms: höchstens `maxSize` je Datensatz im Kanal.

**PDF und Word** liest `file.read` nicht. Für viele Handbücher ist das die wichtigste Quelle; es bleibt trotzdem ein
eigener Schritt außerhalb von KI (Idee, siehe unten), weil er eine neue Abhängigkeit und eigene Grenzen braucht.

#### Zerlegen: Transform `ai.chunk`

- `reach: inside`, ohne Netz, ohne Modell.
- `field` (Pflicht), `size` (Zeichen, Standard 1500, höchstens 100.000), `overlap` (Zeichen, Standard 200, kleiner
  als `size`), `as` (Standard `chunk`).
- Zerlegt nach Zeichen (Unicode-Codepoints, kein Tokenizer als Abhängigkeit) mit Vorrang für Grenzen an Absätzen
  (Leerzeile), dann Zeilen, dann Sätzen, dann Wörtern; nur wenn keine Grenze passt, mitten im Wort.
- Je Abschnitt ein Datensatz mit allen Feldern der Eingabe (ohne das Feld `field`, damit der ganze Text nicht in
  jedem Abschnitt steht) plus `chunk`, `chunkIndex` (ab 0) und `chunkCount`; leerer Text ergibt keinen Datensatz.
- Zeilenenden werden auf `\n` vereinheitlicht. **Deterministisch:** derselbe Text ergibt dieselben Abschnitte – nötig,
  damit erneutes Indizieren dieselben Schlüssel trifft.
- Höchstens 10.000 Abschnitte je Datensatz (Ü5), darüber Fehler je Datensatz.
- Nicht in 1.2: Zerlegen nach Überschriften von Markdown mit der Überschrift als Feld (Idee).

#### Embeddings: `ai.embed`

| | Transform | Action |
|---|---|---|
| Zweck | viele Abschnitte beim Indizieren | ein Text, z. B. die Frage beim Suchen |
| Eingabe | `field` | `text` |
| Ausgabe | Feld `as` (Standard `embedding`) | `result.output.embedding` |
| Gemeinsam | `connection` (Typ `ai`, nur `api: openai`), `model`, `dimensions` (optional, wenn das Modell es kann), `timeout` | |

- **Gruppen:** Der Transform sendet `batchSize` Texte je Anfrage (Standard 64, höchstens 2.048); `copies` für
  parallele Anfragen, Rate-Limit der Connection (S143) über alle Kopien.
- **Typ** des Felds: `json` (Liste von Zahlen). Wird so von `db.*` als Text `[0.12,-0.4,…]` geschrieben (S148).
- **Fehler:** Lehnt der Anbieter eine Gruppe ab (z. B. Text zu lang für das Modell), wiederholt der Transform die
  Datensätze der Gruppe einzeln, damit nur die fehlerhaften über den Fehler-Link gehen (wie `db.*` bei Transaktionen).
- `api: anthropic` ist ein Fehler in `runnel validate` (Anthropic bietet keine Embeddings; andere Anbieter von
  Embeddings über OpenAI-kompatible Adressen).
- Verbrauch (Token) nach S143.
- **Gleiches Modell** für Indizieren und Fragen ist Pflicht, sonst passen die Vektoren nicht zusammen. Runnel kann das
  nicht prüfen; die Doku empfiehlt eine Connection oder Variable für beide und das Modell als Spalte der Tabelle.

Prüfen: Golden-Tests für `ai.chunk` (Grenzen, Überlappung, Unicode, CRLF, Determinismus, Grenze der Abschnitte);
Benchmark je Datensatz für `ai.chunk` und `file.read`; Testdouble für Embeddings mit Gruppen, abgelehnter Gruppe und
Rate-Limit; `file.read` mit Kodierungen, Binärdatei, Fehler-Link; Vertragstests.

Umfang geschätzt 700–900 Zeilen Produktivcode; bei Bedarf Teilung S147a (`file.read` als Transform, `ai.chunk`) und
S147b (`ai.embed`).

### S148: Vektoren speichern und suchen

Issue [#836](https://github.com/runnelhq/runnel/issues/836). **Nicht in 1.2** (siehe S147).

**Vorschlag (bestätigt durch Blick in den Code): keine eigenen Vektor-Bausteine.** Die Datenbank-Bausteine können es
im Wesentlichen schon:

- `db.table-output` und `db.upsert` schreiben Listen als JSON-Text (`internal/sqldb/write.go`). `[0.12,-0.4,…]` ist
  zugleich das Textformat von **pgvector** und wird von **SQL Server 2025** (`VECTOR`) als JSON-Array angenommen.
- Ausdrücke machen aus einer Liste denselben Text, wenn sie als Parameter `@q` in `db.query` oder `db.lookup` gehen;
  `CAST(@q AS vector)` bzw. `CAST(@q AS VECTOR(768))` wandelt ihn um.

S148 ist deshalb vor allem **Nachweis, Doku und Beispiel**; Code nur, wo der Nachweis Lücken zeigt (z. B. Treiber, die
einen Text nicht in eine Vektor-Spalte schreiben, oder Typen in „Felder ermitteln“).

| Datenbank | Speichern | Suchen | In 1.2 |
|---|---|---|---|
| PostgreSQL mit pgvector | Spalte `vector(768)`, Index HNSW | `ORDER BY embedding <=> CAST(@q AS vector)` | ja, mit Test in der CI |
| SQL Server 2025 | Spalte `VECTOR(768)` | `VECTOR_DISTANCE('cosine', embedding, CAST(@q AS VECTOR(768)))` | ja, soweit in der CI verfügbar, sonst Testplan |
| SQLite | – | – | nein: `sqlite-vec` ist mit dem reinen Go-Treiber nicht nutzbar |
| Qdrant, Weaviate, Pinecone … | – | – | als offizielles Plugin nach Bedarf ([PLUGINS-ROADMAP.md](PLUGINS-ROADMAP.md)) |

Für kleine Mengen ohne Vektor-Datenbank (einige tausend Abschnitte) wäre eine Suche im Speicher denkbar
(`cosineSimilarity` als Funktion in Ausdrücken, Vektoren aus einer JSON-Datei). **Nicht in 1.2** (Idee): Sie
verführt zu Lösungen, die mit der Menge nicht wachsen.

#### Fragen

```yaml
# workflows/search-docs.workflow.yaml – auch Werkzeug eines Agenten
parameters:
  - { name: QUESTION, type: string, required: true, description: Question in natural language }
outputs:
  - { name: EXCERPTS, type: json, value: "{{ results.search.output.rows }}" }
steps:
  - id: question-vector
    type: ai.embed
    with: { connection: local, model: nomic-embed-text, text: "{{ params.QUESTION }}" }
  - id: search
    type: db.query
    with:
      connection: knowledge
      sql: |
        SELECT path, chunk FROM chunks
        ORDER BY embedding <=> CAST(@q AS vector) LIMIT 5
      params: { q: "{{ results['question-vector'].output.embedding }}" }
```

Ein Workflow `answer` ruft `search-docs` auf und gibt die Abschnitte an `ai.chat` („Answer only from the given
excerpts and name the files“); ein Agent nutzt `search-docs` direkt als Werkzeug (S146).

#### Erneut indizieren

Ändert sich ein Dokument, müssen seine alten Abschnitte weg – sonst findet die Suche veraltete Texte. Das Beispiel
zeigt zwei Muster, beide **ohne neue Funktionen**:

1. **Neu aufbauen** (einfach, für kleine Mengen): Ein Workflow leert die Tabelle (`db.execute`) und startet die
   Pipeline. Kostet bei jedem Lauf die Embeddings aller Dateien.
2. **Nur Geänderte** (für größere Mengen): Die Pipeline schreibt alle Dateien mit `modified` in eine Tabelle
   `documents`, vergleicht mit `db.lookup` und liest, zerlegt und berechnet nur geänderte (dafür `file.read` als eigener
   Transform hinter einem Filter). Danach entfernt ein `db.execute` die Abschnitte geänderter und gelöschter Dateien,
   bevor die neuen geschrieben werden (Zwischentabelle). Kostet nur die Embeddings der Änderungen.

Einen eigenen Baustein „synchronisieren“ gibt es nicht in 1.2; zeigt sich der Bedarf, ist er additiv möglich.

#### Beispiel und Prüfen

- `examples/ai/rag/`: Pipeline `index-handbook` (Muster 2), Workflows `search-docs` und `answer`, SQL zum Anlegen der
  Tabellen (PostgreSQL und SQL Server), README; in der CI `runnel validate` und `runnel test` mit Mocks für
  `ai.embed` und Testdaten statt Datenbank.
- PostgreSQL mit pgvector als Container in der CI: Schreiben, Upsert, Suche, falsche Dimension (Meldung der Datenbank
  mit Feldnamen), Index.
- SQL Server 2025, soweit als Container in der CI nutzbar; sonst Eintrag im Testplan mit Begründung.
- Doku: Abschnitt „Vektoren“ in den Hinweisen zu Datenbanken (Spaltentyp, Index, Distanz, gleiches Modell).

### S149: Freigaben

**Nicht in 1.2** (Maintainer 2026-12-22): ohne Milestone; Agenten sind bis dahin über Positivliste, feste Werte und
`maxCalls` begrenzt.

Issue [#837](https://github.com/runnelhq/runnel/issues/837). ADR: gemeinsam mit [#591](https://github.com/runnelhq/runnel/issues/591)
(`core.wait-for`), abgestimmt mit [#475](https://github.com/runnelhq/runnel/issues/475) (Resume).

`core.approval` (ADR 0012) und `core.wait-for` (#591) sind derselbe Mechanismus mit verschiedenen Antwortwegen: Ein Lauf
wartet, bis jemand antwortet oder die Zeit abläuft. **Vorschlag:** eine ADR „Warten auf Antwort“ für beide; ein Status
`waiting` für Läufe und Actions; eine Tabelle wartender Antworten in der Historie.

```yaml
- id: confirm
  type: core.approval
  with:
    message: "Credit note of {{ results.calc.output.amount }} EUR for {{ params.CUSTOMER }}?"
    timeout: 8h
    onTimeout: reject                # reject (Standard) | approve
links:
  - { from: confirm, to: book,   when: success }   # freigegeben
  - { from: confirm, to: notify, when: failure }   # abgelehnt oder abgelaufen
```

- **Antworten:** Editor (Liste wartender Läufe mit „Approve“/„Reject“ und Kommentar; Mockup nötig), CLI
  `runnel runs approve <lauf> <action> [--comment]` bzw. `reject`, API `POST /runs/{id}/approvals/{action}`.
  `core.wait-for` aus #591 ergänzt später den Weg über einen Link mit Token (Mail).
- **Ergebnis:** `approved`, `comment`, `answeredAt`, `client` (IP, Rechnername, User-Agent nach ADR 0005 – es gibt
  keine Benutzer).
- **Im Agenten:** `approve: true` an einem Werkzeug erzeugt vor dem Aufruf dieselbe Freigabe mit Werkzeug und
  Argumenten (maskiert). Eine Ablehnung geht mit Kommentar an das Modell zurück („rejected by approver: …“).
- **Neustart:** Stufe 1 (ohne Resume) – ein wartender Lauf endet beim Beenden des Servers als abgebrochen mit klarer
  Meldung; Zeitlimit höchstens 24 h. Stufe 2 mit Resume (#475): Lauf übersteht den Neustart, längere Zeitlimits. Die ADR
  entscheidet, ob 1.2 mit Stufe 1 startet.
- **Grenzen:** Zeitlimit Pflicht; höchstens 100 wartende Läufe je Projekt; ein wartender Lauf zählt gegen
  `maxConcurrentRuns` (sonst laufen beliebig viele auf); im Netzbetrieb (S40b) nur mit Zugangsschlüssel.
- Läufe aus `runnel run` (ohne Server) können nicht warten: `core.approval` scheitert dort mit Hinweis, außer mit
  `--approve-all` für Tests von Hand. `runnel test` nutzt Mocks.

### S150: Chat-Trigger

**Nicht in 1.2** (Maintainer 2026-12-22): ohne Milestone; den Chat für Mitarbeitende decken bis dahin MCP-Clients
über den MCP-Server ab (S53, S151).

Issue [#838](https://github.com/runnelhq/runnel/issues/838). ADR: „Chat-Trigger und Gesprächsgedächtnis“.

```yaml
# triggers/sales-chat.trigger.yaml
kind: Trigger
apiVersion: runnel/v1
type: chat
workflow: sales-assistant
with:
  path: sales                        # POST /chat/sales auf dem Listener der HTTP-Trigger
  auth: token
  token: ${secret:sales-chat-token}
  memory: 20                         # letzte 20 Nachrichten je Gespräch
  memoryFor: 7d                      # Aufbewahrung nach der letzten Nachricht
```

```yaml
# workflows/sales-assistant.workflow.yaml (Ausschnitt)
parameters:
  - { name: MESSAGE,  type: string }
  - { name: HISTORY,  type: json }   # bisherige Nachrichten [{role, content}]
  - { name: CONVERSATION, type: string }
actions:
  - id: agent
    type: ai.agent
    with:
      connection: claude
      messages: "{{ params.HISTORY }}"
      prompt: "{{ params.MESSAGE }}"
      tools: [ { workflow: order-status } ]
      respond: stream                # Teile der Antwort sofort an den Aufrufer
outputs:
  - { name: ANSWER, value: "{{ results.agent.output.text }}" }
```

- **Protokoll:** `POST /chat/<path>` mit `{"conversation": "…", "message": "…"}` (ohne `conversation` beginnt ein
  neues Gespräch). Antwort mit `Accept: text/event-stream` als Server-Sent Events (`start` mit Gesprächs-ID, `delta`,
  `tool` (nur Name), `done`, `error`), sonst als JSON nach dem Ende. Ein eigenes, kleines Format statt einer Nachbildung
  fremder Chat-APIs; die Doku zeigt einen Aufruf mit `curl -N` und eine minimale HTML-Seite.
- **Gedächtnis:** Tabelle `conversations` in der SQLite-Datei des Projekts (ADR 0026): Nachricht des Benutzers und
  Output `ANSWER` werden nach **erfolgreichem** Lauf angehängt. Der Workflow bekommt die letzten `memory` Nachrichten
  in `HISTORY`. Aufräumen nach `memoryFor` mit der Retention der Historie. Bezug zu #579 (Zustand zwischen Läufen):
  getrennt halten, aber dieselbe Datei.
- **Streaming:** `respond: stream` an `ai.chat`/`ai.agent` schickt Teile an den wartenden Aufrufer – eine Erweiterung
  von `ExecContext.Respond` (heute eine Antwort, S38b1) um einen Strom. Ohne wartenden Aufrufer ohne Wirkung.
- **Editor:** Test-Chat am Trigger (Mockup nötig); ein gehostetes Chat-Fenster für Endanwender ist **nicht** Teil von
  1.2 (Idee).
- **Sicherheit** wie HTTP-Trigger (ADR 0018): eigener Listener, TLS im Netz, Token oder HMAC, Body-Grenze (64 KiB je
  Nachricht), gleichzeitige Läufe; Gesprächs-IDs zufällig mit 128 Bit, gebunden an den Trigger; Grenzen für Gespräche
  je Trigger (10.000) und Nachrichten je Gespräch (`memory`); Inhalte der Gespräche sind personenbezogene Daten
  (Aufbewahrung, Löschen per CLI `runnel conversations delete`). Tests für 401, 413, 429, falsche Gesprächs-ID.

### S151: MCP-Server über HTTP

Issue [#839](https://github.com/runnelhq/runnel/issues/839). ADR: „MCP“.

Derselbe Trigger vom Typ `mcp` (S53), den `runnel mcp` über stdio bedient, wird von `runnel serve` zusätzlich über
**Streamable HTTP** angeboten – für Assistenten auf anderen Rechnern oder einen Assistenten, der Runnel nicht selbst
starten soll (z. B. weil Runnel als Windows-Dienst läuft).

```yaml
# triggers/sales-assistant.trigger.yaml
kind: Trigger
apiVersion: runnel/v1
type: mcp
environment: prod
with:
  tools:
    - workflow: order-status
    - workflow: create-offer
  auth: { token: "${secret:sales-assistant-token}" }   # schaltet HTTP ein
  maxConcurrentRuns: 2
  timeout: 2m
```

```text
runnel serve C:\projekte\erp --environment prod --triggers 0.0.0.0:7301 --triggers-tls auto
→ https://erp-server:7301/mcp/sales-assistant

claude mcp add --transport http erp https://erp-server:7301/mcp/sales-assistant \
  --header "Authorization: Bearer <token>"
```

#### Festlegungen (Vorschlag)

- **HTTP nur mit `auth`.** Ein Trigger vom Typ `mcp` **ohne** `with.auth` bleibt nur über stdio erreichbar (S53).
  Mit `auth` bietet ihn `runnel serve` auch über HTTP an. So wird kein Trigger aus S53 durch ein Update plötzlich im
  Netz sichtbar, und die Wahl der Anmeldung ist zugleich der Schalter. `runnel mcp` (stdio) ignoriert `auth`.
- **`auth` wie beim HTTP-Trigger** (ADR 0018): `auth: { token: "${secret:…}" }` oder `${env:…}` (Bearer, zeitkonstant
  verglichen) oder ausdrücklich `auth: none` (Warnung in `runnel validate`, gedacht für Loopback und internes Netz).
  `hmac` ist bei `mcp` ein Fehler – MCP-Clients signieren keine Bodies.
- **Ort:** Listener der HTTP-Trigger (`--triggers`, TLS-Regeln aus S40a, `--triggers-insecure`), fester Pfad
  **`/mcp/<trigger>`**; ein Endpunkt für alle Methoden, wie die Spezifikation es verlangt. Belegt ein HTTP-Trigger
  denselben Pfad, meldet `runnel validate` den Konflikt wie bei zwei HTTP-Triggern (nur wenn es den MCP-Trigger gibt –
  bestehende Projekte bleiben gültig).
- **Zustandslos.** Runnel nutzt den Streamable-HTTP-Handler des SDK mit `Stateless: true`:
  - Die Spec 2026-07-28 ist zustandslos (SEP-2575, ohne Handshake und ohne `Mcp-Session-Id`); das SDK beantwortet sie
    **nur** im zustandslosen Modus.
  - Ältere Clients (bis 2025-11-25) funktionieren auch so: Das SDK legt je Anfrage eine kurzlebige Sitzung an. Runnel
    braucht keine Sitzung, weil es nur Tools anbietet und nie Anfragen an den Client stellt.
  - Damit entfallen Sitzungen im Speicher, ihre Grenzen und ihr Ablauf (bis 2026-12-21 so geplant). `GET` (eigener
    Ereignis-Strom) und `DELETE` (Sitzung beenden) beantwortet Runnel mit `405`.
- **Antwort:** als SSE-Strom (Fortschritt aus dem Log, dann das Ergebnis) oder als JSON, je nach `Accept` des Clients.
- **Abbruch:** Bei 2026-07-28 bricht das Schließen der HTTP-Anfrage den Lauf ab (`PropagateRequestCancellation`). Bei
  älteren Clients erreicht `notifications/cancelled` im zustandslosen Modus den Lauf nicht; er endet spätestens mit
  `timeout` des Triggers bzw. den Zeitlimits des Workflows. In der Doku als Grenze genannt.
- **Gleichzeitige Läufe und Zeit** wie in S53: über `maxConcurrentRuns` antwortet das Tool mit `isError: true`, nicht
  mit `429` (ein Fehler der Transportschicht würde die Clients verwirren); nach `timeout` ebenfalls `isError` mit
  Lauf-ID, der Lauf läuft weiter. Die Zählung gilt je Prozess: `runnel serve` und ein `runnel mcp` zählen getrennt.
- **stdio und HTTP gleichzeitig:** Ein Trigger mit `auth` ist über beide Wege erreichbar – `runnel serve` bedient HTTP,
  jeder Client startet daneben sein eigenes `runnel mcp`. Es sind getrennte Prozesse: Grenzen (`maxConcurrentRuns` des
  Triggers und `settings.maxConcurrentRuns`) zählen je Prozess, die Historie ist gemeinsam (SQLite, ADR 0026). Läuft
  `runnel serve` als Windows-Dienst, nutzt es den Secret-Store und die Plugin-Freigaben des Dienstes, `runnel mcp`
  die des Benutzers; fehlen dort Secrets, scheitern die Läufe über stdio (Doku: `runnel secret missing`). Nur HTTP
  ohne stdio ist nicht vorgesehen: Wer `runnel mcp` im Projektordner starten kann, kann die Workflows ohnehin mit
  `runnel run` starten.
- **`environment`, `enabled`, Neuladen** wie bei allen Triggern: Ein Trigger eines anderen Environments als das des
  Servers (ADR 0031) ist nicht aktiv; ein deaktivierter antwortet `404`; geänderte Dateien gelten ohne Neustart. Da es
  keine Sitzungen gibt, sieht ein Client geänderte Tools bei seinem nächsten `tools/list`.
- **Historie und Audit:** Auslöser `mcp:<trigger>`, dazu Client-Angaben wie bei HTTP-Triggern (IP, User-Agent;
  ADR 0005) und `clientInfo` aus MCP; eine Zeile je Aufruf im Server-Log.
- **`runnel triggers`** zeigt `stdio, https://<listener>/mcp/<trigger>` bzw. nur `stdio (runnel mcp)` ohne `auth`.

#### Antworten auf Ablehnungen

| Fall | Antwort |
|---|---|
| Ohne Token, falsches Token | `401` mit `WWW-Authenticate: Bearer` (Prüfung über die Middleware des SDK mit eigenem, zeitkonstantem Vergleich) |
| `Origin`-Header (Anfrage aus einer Webseite) | `403`, wie bei allen HTTP-Triggern |
| Fremder Host-Name an einem lokalen Listener (DNS-Rebinding) | `403` (Listener und SDK prüfen das beide) |
| Body über 1 MiB | `413` |
| Trigger unbekannt oder deaktiviert | `404` |
| `GET`, `DELETE`, andere Methoden | `405` |
| Mehr als `maxConcurrentRuns` | Ergebnis `isError: true` („too many runs …“) |
| Ungültiges JSON-RPC, unbekannte Methode | Fehler nach JSON-RPC (`-32600`, `-32601`) ohne interne Details |

Browser-basierte Clients, die einen `Origin`-Header senden, werden damit abgelehnt – wie bei HTTP-Triggern. Der MCP
Inspector funktioniert über seinen lokalen Proxy.

#### Sicherheit

- Neue Angriffsfläche im Netz, aber auf bekanntem Boden: Listener, TLS, Token, Body-Grenze und `Origin`-Prüfung der
  HTTP-Trigger (ADR 0018, S40a). Der Unterschied: Ein Aufrufer ist meist ein Modell, das Tools nach eigenem Ermessen
  wählt – daher nur ausdrücklich freigegebene Workflows (S53), `history: all` als Standard und die Empfehlung, über
  MCP nur lesende oder eng begrenzte Workflows anzubieten.
- Ein Token je Trigger; mehrere Assistenten mit unterschiedlichen Rechten bekommen verschiedene Trigger.
- Mit `--triggers-tls auto` müssen Clients dem selbst erzeugten Zertifikat vertrauen (bei Node.js-basierten Clients z. B.
  über `NODE_EXTRA_CA_CERTS`); die Doku zeigt das.
- Eintrag im Bedrohungsmodell (Abschnitt HTTP-Trigger erweitern): Token-Diebstahl, Missbrauch durch ein Modell
  (Prompt-Injection beim Aufrufer), Last.

#### Nicht in S151

- **OAuth** nach der MCP-Spezifikation (Runnel als Resource Server mit Protected Resource Metadata, Tokens z. B. von
  Entra ID). Clients, die feste Header setzen können (Claude Code, VS Code u. a.), kommen mit dem Token aus; OAuth
  braucht einen Autorisierungsserver, mit dem die Clients umgehen können (dynamische Registrierung oder
  Client-ID-Metadaten). **Vorschlag:** kein Schritt in 1.2, sondern Idee, bis ein konkreter Client es verlangt; das SDK
  bringt die Bausteine mit (`auth.RequireBearerToken`, `ProtectedResourceMetadataHandler`).
- Eigener Pfad je Trigger (`with.path`), eigener Port, mehrere Tokens je Trigger.

#### Prüfen

- Tests über `httptest` mit dem Listener der Trigger: Aufruf eines Tools mit Ergebnis und Fehler, Client 2026-07-28 und
  2025-11-25 (Handshake), Fortschritt im SSE-Strom, JSON-Antwort; Ablehnungen `401`, `403` (`Origin`, Host), `404`,
  `405`, `413`; `maxConcurrentRuns`, `timeout`, Abbruch durch Schließen der Anfrage (2026-07-28); Trigger ohne `auth`
  nicht erreichbar; Neuladen einer geänderten Datei.
- Benchmark je Anfrage (`tools/list`, `tools/call` mit einem leeren Workflow) als Nachweis (AGENTS.md, Leistung).
- Von Hand: Claude Code mit `--transport http` und Token gegen `examples/hello`.
- Doku (KONZEPT 5.3, `docs/dev/API.md` falls nötig, Bedrohungsmodell), CHANGELOG.

Umfang geschätzt unter 800 Zeilen Produktivcode: keine Teilung.

### S152: Workflows mit Assistenten erstellen (`runnel mcp --authoring`, `AGENTS.md`)

Issue [#868](https://github.com/runnelhq/runnel/issues/868). ADR: „MCP“ ([ADR 0036](adr/0036-mcp.md), Abschnitt 7). Stufe 1 von „KI im Editor“
(Maintainer 2026-12-22).

Ein Modell kann Workflows und Pipelines gut schreiben, wenn es die Typen, ihre Felder und die Fehler von
`runnel validate` sieht – das Format ist dafür gemacht (ADR 0012). Statt selbst ein Modell einzubinden, öffnet S152
Runnel für die Assistenten, die Anwender schon nutzen (Claude Code, Claude Desktop, VS Code mit Copilot, Cursor):

```text
claude mcp add runnel -- runnel mcp --authoring C:\projekte\erp
```

**Werkzeuge** des Servers (Tool-Namen, Beschreibungen und Schemas englisch):

| Tool | Inhalt | Entspricht |
|---|---|---|
| `list_types` | Actions, Transforms und Connection-Typen mit Label, Kategorie, Beschreibung; Filter nach Art und Text | `runnel catalog --json` |
| `describe_type` | Felder (Schema), Beispiel, Outputs, Fehler, Grenzen eines Typs | `runnel catalog <typ>` |
| `file_schema` | JSON Schema einer Datei-Art (Workflow, Pipeline, Trigger, Connection …) | `runnel schema <art>` |
| `expression_functions` | Funktionen und Wurzeln der Ausdrücke | `runnel catalog --expressions` |
| `list_files` | Bausteine des Projekts mit Art und Namen, Connections mit Typ, Namen der Environments und Variablen – ohne Werte | Baum im Editor |
| `read_file` | Text einer Datei des Projekts | – |
| `validate` | Prüft eine Datei des Projekts **oder einen übergebenen Inhalt mit Dateinamen**, ohne zu schreiben; Fehler mit Zeile und Spalte | `runnel validate` |
| `write_file` | nur mit `--allow-write`, siehe unten | – |

- **Nur Tools, nur stdio,** Fortschritt nicht nötig. Der Server startet keine Läufe, Tests, Vorschauen und Programme –
  `run` oder `test` als Tool sind eine Idee für später.
- **Lesen:** nur Dateien im Projektordner (Prüfung wie im Server, `os.Root`), höchstens 1 MiB je Datei, höchstens
  5.000 Einträge in `list_files`; Secret-Werte gibt es in Projektdateien nicht (`${secret:…}`), die Werkzeuge greifen
  nicht auf den Secret-Store zu.
- **Schreiben** nur mit `--allow-write`: `write_file` legt Workflows, Pipelines, zusammengesetzte Actions, Tests und
  `.md`-Dateien an oder ersetzt sie (atomar, nach der Endung der Datei, ADR 0032), prüft danach und liefert die
  Probleme zurück. **Nicht** schreibbar sind Trigger, Connections, Environments, `project.yaml` und alles unter
  `plugins/`: Eine vom Modell geschriebene Trigger-Datei würde ein laufender Server ohne Zutun starten. Ohne
  `--allow-write` schreiben Assistenten mit eigenen Datei-Werkzeugen (Claude Code, Copilot) wie gewohnt selbst; der
  Server liefert dann Wissen und Prüfung.
- **`AGENTS.md` im neuen Projekt:** `runnel init` legt eine kurze `AGENTS.md` an (Dateien und Endungen, Werkzeuge
  `runnel catalog`, `runnel schema`, `runnel validate` bzw. der MCP-Server, „vor dem Abschluss prüfen“, Secrets nur als
  `${secret:…}`, Beispiele unter `workflows/`). Bestehende Projekte bekommen sie mit `runnel init --force`, das nur
  fehlende Dateien ergänzt. Golden-Datei von `scaffold` ändert sich.
- **`--authoring` und `--trigger`** schließen sich aus; ohne beide gilt S53.

Sicherheit: lokaler Prozess mit den Rechten des Benutzers (wie Assistenten mit Datei-Werkzeugen ohnehin); Pfade nur im
Projekt; keine Secret-Werte; Schreiben nur mit Schalter und ohne Dateien, die etwas auslösen; Prompt-Injection über
Inhalte von Projektdateien kann ein Modell zu falschen Änderungen bringen – deshalb Schreiben nur ausdrücklich und
nichts, was ohne Prüfung durch einen Menschen läuft. Eintrag im Bedrohungsmodell.

Prüfen: Transkripte des Protokolls (Golden) für jedes Tool; Ablehnung von Pfaden außerhalb, zu großen Dateien,
gesperrten Arten beim Schreiben, `write_file` ohne Schalter; `validate` mit übergebenem Inhalt; von Hand mit Claude Code
(„create a workflow that copies new CSV files from C:\in to C:\archive every hour“), Ergebnis besteht `runnel
validate`. Doku: Abschnitt „Mit Assistenten arbeiten“ im README des Projekts und in KONZEPT 5.3.

Umfang geschätzt 500–700 Zeilen Produktivcode; hängt ab von S53 (Paket `internal/mcp`, Befehl `runnel mcp`).

### E52: KI-Assistent im Editor (Stufe 2, nicht in 1.2)

Issue [#869](https://github.com/runnelhq/runnel/issues/869), ohne Milestone. Ein Panel im Editor: Beschreibung eingeben, das Modell arbeitet mit denselben
Werkzeugen wie S152 in einer Schleife mit `validate`, der Vorschlag erscheint als Diff (neue Dateien, Änderungen) und
wird übernommen oder verworfen. Braucht: Connection `ai` in den Einstellungen des Editors (S140), Agenten-Schleife
(S146), Mockup, Regeln für den Datenabfluss (Projektdateien gehen an den Anbieter; Hinweis vor dem ersten Senden),
Grenzen (Runden, Token), Tests mit Testdouble. Eigene ADR oder Nachtrag zur ADR „Agenten“.

---

## ADRs

Nummern vergibt der Maintainer bei der Abstimmung (AGENTS.md). Vorgeschlagene Bündelung:

| ADR | Inhalt | Schritte |
|---|---|---|
| Modell-Anbieter und Sprachmodelle ([ADR 0037](adr/0037-modell-anbieter-sprachmodelle.md), Entwurf) | Ü1–Ü9, Connection-Typ `ai` mit `api`, eigene Clients, `ai.chat`, Verbrauch | S140–S143 |
| MCP ([ADR 0036](adr/0036-mcp.md), Entwurf) | Auswahl der Tools (Trigger-Typ `mcp`), Server zum Erstellen (`--authoring`), Typen, Client, keine Typen je Tool (Abkehr von ADR 0012 Abschnitt 4), HTTP zustandslos mit Token (OAuth später), Go-SDK (Vorschlag) | S53, S144, S145, S151, S152 |
| Agenten ([ADR 0038](adr/0038-agenten.md), Entwurf) | Werkzeuge, Ablauf, Leitplanken, Werkzeuge am Knoten statt Link-Typ `tool` (präzisiert ADR 0012 Abschnitt 5) | S146, E50 |
| Warten auf Antwort (nicht 1.2) | Status `waiting`, `core.approval`, `core.wait-for`, Verhältnis zu Resume | S149, #591, #475 |
| Chat-Trigger und Gesprächsgedächtnis (nicht 1.2) | Trigger-Typ `chat`, Protokoll, Speicher, Streaming | S150 |

S148 (Vektoren über `db.*`) braucht keine ADR (neue Option an bestehenden Bausteinen).

## Reihenfolge

1. **Sprachmodelle:** ADR → S140 → S141 → S143 → S142. Liefert den größten Nutzen allein (Klassifizieren,
   Extrahieren) und die Grundlage für alles Weitere.
2. **MCP:** ADR → S53 → S152 (Erstellen mit Assistenten) → S144 → S151. S53 und S152 brauchen nur Vorhandenes und
   können parallel zu 1 laufen.
3. **Agenten:** ADR → S146 → E50a → E50b1 → E50b2 → E50b3. Braucht 1, für MCP-Werkzeuge auch S144.

Nicht in 1.2 (2026-12-22): Freigaben (S149), Chat-Trigger (S150), Tools im Editor (S145, E51), RAG (S147, S148),
KI-Assistent im Editor (E52).

## Nicht Teil von 1.2 (Ideen)

- **RAG** (S147, S148; Maintainer 2026-12-22): Issues [#835](https://github.com/runnelhq/runnel/issues/835) und
  [#836](https://github.com/runnelhq/runnel/issues/836) ohne Milestone, nach Bedarf, mit dem Konzept oben als Vorschlag.
- **KI-Assistent im Editor** (E52, Stufe 2): Workflow aus einer Beschreibung im Editor erzeugen; Stufe 1 (S152) ist
  Teil von 1.2.
- **Freigaben** (S149, [#837](https://github.com/runnelhq/runnel/issues/837)) und **Chat-Trigger** (S150,
  [#838](https://github.com/runnelhq/runnel/issues/838)): ohne Milestone (Maintainer 2026-12-22), 1.2 bleibt klein.
- **Tools eines MCP-Servers im Editor** (S145, E51a, E51b; [#831](https://github.com/runnelhq/runnel/issues/831),
  [#860](https://github.com/runnelhq/runnel/issues/860), [#861](https://github.com/runnelhq/runnel/issues/861)): ohne
  Milestone.
- Bilder, PDF und andere Dateien als Eingabe von `ai.chat`.
- Text aus PDF und Word lesen (Quelle für RAG) – eigener Schritt außerhalb von KI.
- Zerlegen nach Überschriften (S147); Suche im Speicher ohne Vektor-Datenbank (S148); Baustein zum Synchronisieren
  eines Index (S148).
- Batch-APIs der Anbieter für große Datenmengen (S142).
- Budget je Tag oder Monat über die Historie (S143).
- Werkzeuge als eigene Knoten mit Link-Typ `tool` (E50, Variante B).
- Agenten mit festgelegten Antworten des Modells testen (S146); parallele Werkzeugaufrufe; Zusammenfassen langer Verläufe.
- Kosten in Geld: Preise je Modell in der Connection (`prices`, `currency`), `cost` in Ergebnis und Historie (S143).
- Gehostetes Chat-Fenster für Endanwender (S150).
- Pipelines und zusammengesetzte Actions als MCP-Tools (S53).
- OAuth für den MCP-Server über HTTP (S151).
- Resources und Prompts von MCP-Servern (S144).
- Bewertung von Prompts mit Testdaten (`runnel test` mit Toleranz für Text, „LLM als Richter“).

## Verlauf

- 2026-12-21: Entwurf. #522 in Sub-Issues geteilt (#826–#839, dazu #494), Milestone 1.2 mit Reihenfolge; die
  bisherigen Themen von 1.2 sind nach 1.1 verschoben.
- 2026-12-21: S53 festgelegt (Maintainer): Trigger-Typ `mcp` mit Ausnahme von „genau ein Ziel“, Felder minimal
  (`tools[].workflow`; `maxConcurrentRuns`, `timeout`, `history` wie beim HTTP-Trigger), nur `runnel mcp` bedient ihn,
  `runnel triggers` zeigt ihn an.
- 2026-12-21: MCP mit offiziellem Go-SDK (v1.9.1) vorgeschlagen, gekapselt in `internal/mcp`; Fortschritt nur über
  `notifications/progress` (Logging seit Spec 2026-07-28 abgekündigt).
- 2026-12-21: S144 konkretisiert (Connection `mcp` mit stdio und HTTP, `mcp.call-tool`, Ablauf, Prüfungen,
  Sicherheit); geteilt in S144a (stdio) und S144b (HTTP).
- 2026-12-21: S145 geprüft und neu gefasst: keine Typen `mcp-<connection>.<tool>` (Vergleich mit n8n, Make, Zapier,
  Kestra, Copilot Studio), stattdessen Tools laden und Formular für `mcp.call-tool` im Editor (S145, E51a, E51b).
- 2026-12-21: S151 konkretisiert: HTTP nur mit `auth` am Trigger, Pfad `/mcp/<trigger>` auf dem Listener der
  HTTP-Trigger, zustandslos (Spec 2026-07-28 und ältere Clients), keine Sitzungen; OAuth als Idee nach 1.2.
- 2026-12-21: Kategorie `ai` in der Palette für alle KI-Bausteine einschließlich `mcp.call-tool` (Ü9); Namensräume
  bleiben nach Technik getrennt.
- 2026-12-22: S140 geprüft: ein Connection-Typ `ai` mit `api: anthropic | openai` statt Typen je Anbieter
  (`anthropic`, `openai`, `ollama`); Anbieter über `baseUrl`, Wechsel je Environment über Variablen.
- 2026-12-22: Entschieden (Maintainer): Typ `ai`, eigene Clients (Ü1), kein Senden bei Secret im Prompt (Ü3),
  Prompt-Caching des System-Prompts bei Anthropic ohne Feld (S141), Preise nur aus der Connection (S143).
- 2026-12-22: Kosten in Geld aus 1.2 genommen (Idee); S143 erfasst nur Token.
- 2026-12-22: S146 konkretisiert (Werkzeuge, Namen, feste Werte, Ablauf, Fehler, Grenzen, Tests); `approve` kommt mit S149;
  Teilung in S146a und S146b.
- 2026-12-22: Entschieden (Maintainer): keine eingebauten und Plugin-Actions als Werkzeuge, Aufrufe nacheinander,
  `approve` mit S149, Hinweis in `runnel validate`, Teilung S146a/S146b.
- 2026-12-22: E50 konkretisiert: Werkzeuge als Chips am Knoten (A) vorgeschlagen, Formulare für `ai.chat` und
  `ai.agent`, Verlauf im Tab „Data“, Verbrauch im Lauf; Zustände des Mockups; Teilung E50b1–E50b3 vorgeschlagen.
- 2026-12-22: Entschieden (Maintainer): Variante A, Werkzeugliste aus `POST /validate`, Mockup mit sieben Zuständen,
  Teilung E50b1–E50b3.
- 2026-12-22: RAG konkretisiert: Transform `file.read` statt `content: text` an `file.list`, `ai.chunk` und `ai.embed`
  im Detail; S148 ohne eigene Bausteine (Listen als JSON-Text passen zu pgvector und SQL Server 2025), Muster zum
  erneuten Indizieren.
- 2026-12-22: RAG aus 1.2 genommen (Maintainer): #835 und #836 ohne Milestone, mit den Vorschlägen als Inhalt.
- 2026-12-22: 1.2 verkleinert (Maintainer): Freigaben, Chat-Trigger und Tools im Editor (S145, E51) ohne Milestone;
  S151 bleibt. KI im Editor in zwei Stufen: S152 (MCP-Server zum Erstellen, `AGENTS.md`) in 1.2, E52 (Assistent im
  Editor) als Idee.
- 2026-12-22: Entwürfe ADR 0037 (Modell-Anbieter und Sprachmodelle) und ADR 0038 (Agenten).
