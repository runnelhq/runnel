# ADR 0014: Action-Descriptor und Schema aus den Konfigurations-Structs

- **Status:** Angenommen
- **Datum:** 2026-11-19
- **Bezug:** [Konzept, Kap. 7.4 – Registry & UI-Integration](../KONZEPT.md#74-registry--ui-integration),
  [ADR 0012 – KI-Fähigkeit](0012-ki-faehigkeit.md), [ADR 0013 – Typnamen](0013-typnamen-namensraeume.md),
  Roadmap-Schritt E1

## Kontext

Der Editor soll Palette und Eigenschaftsdialog **vollständig aus einer Beschreibung** der Bausteine erzeugen
(Konzept Kap. 7.4). Dieselbe Beschreibung braucht die API (`/catalog`), später der MCP-Server und KI-Agenten, die
Actions als Werkzeuge mit Eingabe-Schema nutzen (ADR 0012). Bisher hatte eine Action nur Typname, Beschreibung und
Konstruktor; ihre Felder waren nur im Code bekannt.

Offene Fragen:

1. Was gehört in die Beschreibung (Descriptor)?
2. Wie entsteht das JSON-Schema der `with:`-Felder – von Hand geschrieben oder aus dem Code erzeugt?
3. Falls erzeugt: mit einer Bibliothek oder einem eigenen Generator?

## Entscheidung

### 1. Descriptor

Jede Action liefert einen Descriptor:

```json
{
  "type": "core.wait",
  "kind": "action",
  "category": "general",
  "label": "Wait",
  "description": "Waits for a given time",
  "schema": {
    "$schema": "https://json-schema.org/draft/2020-12/schema",
    "type": "object",
    "properties": {
      "duration": {
        "type": "string",
        "description": "How long to wait, e.g. 30s, 5m or 1h30m",
        "format": "runnel-duration",
        "examples": ["30s"]
      }
    },
    "required": ["duration"],
    "additionalProperties": false
  }
}
```

| Feld | Bedeutung |
|---|---|
| `type` | Typname (ADR 0013) |
| `kind` | `action`; Transforms erhalten später `transform` |
| `category` | feste Kennung für die Gruppe in der Palette: `general`, `execution`, `files`, `network`, `database` (Konzept Kap. 12.1); weitere nur per Änderung dieser Liste |
| `label` | kurzer Anzeigename, englisch |
| `description` | ein englischer Satz ohne Punkt |
| `schema` | JSON Schema (Draft 2020-12) der `with:`-Konfiguration |

- **Sprache:** Kennungen, Bezeichnungen und Beschreibungen sind englisch, wie die gesamte Oberfläche
  ([ADR 0015](0015-sprache-oberflaeche.md)). Der Editor zeigt die Kategorie-Kennungen als englische Anzeigenamen.
- **Noch nicht enthalten:** `icon`, `ports` und `uiHints` aus dem Konzept. Sie kommen mit dem Schritt, der sie braucht
  (Icons mit E5/E6, Ports mit den Pipelines, Darstellungshinweise mit E7).
- **Variablen:** Das Schema beschreibt den Wert **nach** dem Auflösen von `${…}`. Werte mit `${…}` oder `{{ … }}`
  werden im Editor nicht gegen `enum`, `format` oder Zahlentypen geprüft; das tut die Action beim Ausführen. Für
  Zahlenfelder siehe Nachtrag 2026-11-26 (R5b2).

### 2. Schema wird aus dem Konfigurations-Struct erzeugt

Die Struct, in die `action.DecodeConfig` die Konfiguration einliest, ist die **einzige Quelle**. Die Definition nennt
sie in `Config`; die Registry erzeugt daraus beim Registrieren das Schema. Beschreibungen und Regeln stehen als Tags
an den Feldern:

```go
type wait struct {
	Duration string `json:"duration" doc:"How long to wait, e.g. 30s, 5m or 1h30m" schema:"required,format=runnel-duration,example=30s"`
}
```

| Tag | Inhalt |
|---|---|
| `json` | Feldname wie im YAML |
| `doc` | Beschreibung für Editor und Werkzeuge (Pflicht, prüft der Vertragstest) |
| `schema` | `required`, `default=…`, `enum=a\|b\|c`, `example=…`, `format=…` |

Eigene Formate (`format`): `runnel-duration` (Zeitangabe wie `30s`, `5m`, `1h30m`) und – ergänzt mit E7a –
`runnel-text` (mehrzeiliger Text; der Editor zeigt ein wachsendes Textfeld, alle anderen Texte sind einzeilig).

- **Pflichtfelder** prüft `DecodeConfig` anhand von `schema:"required"`. Actions schreiben keine eigenen Prüfungen
  auf fehlende Felder mehr; Schema und Verhalten können so nicht voneinander abweichen.
- **Typen:** Text → `string`, Ganzzahl → `integer`, Kommazahl → `number`, `bool` → `boolean`, Slices → `array`,
  `map[string]T` → `object` mit `additionalProperties`, verschachtelte Structs → `object` mit eigenen Feldern,
  `any` → beliebiger Wert. Andere Typen (Kanäle, Funktionen, rekursive Typen) sind beim Registrieren ein Fehler.
- **Unbekannte Felder** sind verboten (`additionalProperties: false`), wie bisher in `DecodeConfig`.
- **Eigene Formate:** `runnel-duration` für Zeitangaben wie `30s` oder `1h30m`. JSON Schemas eigenes Format `duration`
  meint ISO 8601 (`PT30S`) und wird daher nicht verwendet.
- Die **Reihenfolge der Felder** im Schema entspricht der Struct; der Editor zeigt sie in dieser Reihenfolge.
- Regeln zwischen Feldern („entweder `source` oder `pattern`“) kann der Generator nicht ausdrücken. Braucht eine Action
  sie, wird der Generator um eine Möglichkeit zum Ergänzen des Schemas erweitert – erst dann (kein Vorgriff).

### 3. Eigener, kleiner Generator statt Bibliothek

Der Generator liegt in `internal/schema` (knapp 400 Zeilen inkl. Prüfung der Pflichtfelder) und kann genau das, was
Konfigurations-Structs brauchen.

| | Eigener Generator | `invopop/jsonschema` v0.14.0 |
|---|---|---|
| Abhängigkeiten | keine | `pb33f/ordered-map`, `bahlo/generic-list-go`, `buger/jsonparser`, `go.yaml.in/yaml/v4` (Release Candidate) u. a. |
| Umfang | nur benötigte Typen und Optionen | vollständig, inkl. `$ref`/`$defs`, Kommentare aus dem Quellcode |
| Pflichtfelder in `DecodeConfig` | gleiche Tag-Auswertung | eigene Auswertung nötig |
| Pflege | durch uns | durch die Bibliothek |

Unsere Konfigurationen sind flach und einfach; der volle Umfang der Bibliothek wird nicht gebraucht. Weniger
Abhängigkeiten bedeuten weniger Pflege bei Lizenzhinweisen, SBOM und `govulncheck`. Reicht der eigene Generator später
nicht mehr, lässt er sich ersetzen, ohne den Descriptor zu ändern.

### 4. Vertragstest und Ausgabe

Der Vertragstest (`internal/actions/actions_test.go`) verlangt für jede eingebaute Action: gültige Kategorie,
Bezeichnung mit Großbuchstaben am Anfang, Beschreibung ohne Punkt, Beschreibung (`doc`) für jedes Feld. Er baut aus dem
Schema eine Beispielkonfiguration (Beispiele, Standardwerte, erlaubte Werte) und prüft, dass `New` sie annimmt – so
fällt auf, wenn `Config` und `New` verschiedene Structs verwenden. Der Abbruch-Test nutzt dieselbe
Beispielkonfiguration; Pflichtfelder brauchen daher ein realistisches `example`.

`runnel catalog` zeigt die Actions nach Kategorien, `runnel catalog <typ>` ihre Felder, `--json` die Descriptors in
der Form, in der `/catalog` (E2) sie ausliefert.

## Konsequenzen

- Neue Actions erscheinen ohne Frontend-Code in Palette und Eigenschaftsdialog; eine Änderung am Struct ändert
  automatisch Schema, Editor und Werkzeugbeschreibung.
- Plugins (S49 ff.) liefern ihren Descriptor mit fertigem JSON Schema; Editor und API unterscheiden nicht, woher er
  stammt.
- Transforms (S12 ff.) verwenden denselben Generator und dieselben Tags.
- Golden-Dateien (`internal/cli/testdata/catalog*.golden*`) zeigen jede Änderung an Descriptors im PR-Diff.
- Die Tag-Syntax erlaubt keine Kommas in Werten von `default`, `enum` und `example`.

## Nachträge (zusammengefasst 2026-11-26, E14a bis E15b)

Die Nachträge E14a, E14b und S58 sind mit E15b nach Themen zusammengefasst ([Regel](README.md#nachträge)).

### Optionen und Formate im Schema (E14a, E14b)

- **Option `only=<feld>:<a>|<b>`:** Eine Eigenschaft gilt nur, wenn eine Geschwister-Eigenschaft einen der Werte hat
  (z. B. `separator` von `core.group-by` nur bei `function: concat`). Im Schema steht sie als
  `"x-runnel-only": {"function": ["concat"]}`; der Editor blendet die Eigenschaft sonst aus und schreibt sie nicht.
  Ein Name, der keine Geschwister-Eigenschaft ist, ist ein Fehler beim Erzeugen des Schemas.
- **`runnel-text`** kennzeichnet auch Bedingungen in Listen (`when` von `core.switch`): lange Texte, die der Editor als
  Karte statt als Tabellenzelle zeigt (Mockup E14).
- **Formate für den Editor:** `runnel-field` kennzeichnet den Namen eines Felds der eingehenden Datensätze (der Editor
  bietet die bekannten Felder an), `runnel-target` die Id eines Transforms, zu dem ein Daten-Link führt (`to` und
  `else` von `core.switch`, bis R5b `default`). An einer Liste von Texten (`[]string`, z. B. `groupBy`) gilt das Format für jeden Text
  (`items.format`). Seit S23b2 kennzeichnet `runnel-info-field` den Namen eines Felds der Nachschlagedaten auf dem
  Info-Link (`lookupField` von `core.stream-lookup`); der Editor bietet die Felder des Info-Links an. Im Descriptor
  sagt `infoInput`, dass ein Transform Nachschlagedaten über einen Info-Link annimmt. Seit S23c kennzeichnet
  `runnel-source` die ID eines Transforms, von dem ein Daten-Link zu diesem kommt (`left`/`right` von
  `core.merge-join`); der Editor bietet die Quellen der eingehenden Links an. Seit S83 kennzeichnet
  `runnel-new-field` den Namen eines Felds, das der Transform anlegt oder umbenennt (`name` von `core.calculate`,
  `as` von `core.select-fields`, `into` von `core.split-field` …); in den drei Formaten für Feldnamen wertet die
  Engine `{{ … }}` vor dem Start aus ([ADR 0006, Nachtrag S83](0006-ausdruckssprache.md#nachtrag-2026-12-03-s83)).
- **Option `expressions`** (seit K22, `x-runnel-expressions: true`): kennzeichnet in Transforms einen Text, dessen
  `{{ … }}` der Transform selbst auswertet (`condition` von `core.filter`, `value` von `core.calculate` und
  `core.constant`, `path` der Ausgaben …); erlaubt an Texten, an Werten beliebigen Typs (`any`) und seit S108b an Zuordnungen (`query` von `http.lookup`). Dort setzt die
  Engine Werte, die beim Start übergeben wurden, so ein, dass sie Text bleiben ([ADR 0006, Nachtrag
  K22](0006-ausdruckssprache.md#nachtrag-2026-12-03-k22)). In Workflows wertet die Engine alle Texte aus; Actions
  brauchen die Option nicht.
- **Option `path`** (seit S127c, `x-runnel-path: true`): kennzeichnet eine lokale Datei oder einen lokalen Ordner,
  auch eine Liste davon, relativ zum Projektordner oder absolut ([ADR 0020](0020-relative-pfade.md)). Ein
  Schlüsselwort statt eines Formats, weil Felder mit Code-Dateien schon das Format `runnel-script` haben.
  Zusammengesetzte Actions prüfen daran feste Pfade ([ADR 0034](0034-zusammengesetzte-bausteine.md)).

### Beispiel im Descriptor (E14b)

- **`example`** im Descriptor von Actions und Transforms: die `with:`-Werte eines kleinen Beispiels in YAML
  (`Definition.Example`), angezeigt im Abschnitt „Help“ des Panels. Pflicht für jeden Baustein mit Konfiguration (seit
  dem Fix nach E14b; vorher nur für Transforms mit Listen); die Vertragstests lesen es wie eine Workflow- bzw.
  Pipeline-Datei und prüfen, dass `New` es annimmt. Bausteine ohne Konfiguration zeigen in „Help“ nur `id` und `type`.

### Ergebnis, Fehler und Grenzen (E15b)

Der Descriptor beschreibt zusätzlich, was ein Baustein liefert, wann er scheitert und welche Grenzen gelten – für
`runnel catalog`, die Referenz auf der Website und die Hilfe im Editor. Die Schlüssel kommen hinzu, die übrigen
bleiben unverändert; leere fehlen im JSON:

```json
{
  "type": "file.read",
  "outputs": [
    {"name": "output.content", "type": "string", "description": "The text of the file"},
    {"name": "output.size", "type": "integer", "description": "Size of the file in bytes"}
  ],
  "errors": "Fails when the file is missing (unless ifMissing: empty), is a folder, is larger than maxSize, …",
  "limits": ["maxSize limits the file (default 10MB); its content becomes part of the result of the run."]
}
```

| Schlüssel | Bedeutung |
|---|---|
| `outputs` | Actions: Teile von `result.output` mit Pfad (`output`, `output.status`, `output[].path`) und Typ (`string`, `integer`, `number`, `boolean`, `datetime`, `list`, `object`, `any`). Transforms: Felder, die sie setzen, mit Typ nach ADR 0007 oder `any`; ein Name aus der Konfiguration als `<feld>` (z. B. `<fields[].name>`) |
| `records` | nur Transforms: welche Datensätze sie über welche Links weitergeben (Daten-Links, Ziele, Eingaben ohne eingehende Links) |
| `errors` | wann der Baustein scheitert, bei Transforms was auf den Fehler-Link geht und was die Pipeline anhält; Verhalten von `ifExists`/`ifMissing` |
| `limits` | Grenzen für Größe, Anzahl, Zeit und Speicher mit Standardwerten |

- Texte englisch (ADR 0015); `errors`, `records` und `limits` als Sätze mit Punkt, `description` eines Ausgabefelds wie
  `doc` ohne Punkt.
- In Go ist es `action.Reference`, eingebettet in Definition und Descriptor von Actions und Transforms. Die
  Vertragstests verlangen `errors` für jeden Baustein, `records` für jeden Transform und `outputs` für jede Action mit
  `output` (Ausnahmen stehen als Liste im Test).
- Connection-Typen bekommen die Schlüssel nicht: Ihre Felder beschreibt das Schema, Grenzen und Fehler gehören zu den
  Bausteinen, die sie nutzen. (Überholt: seit E15e haben Connection-Typen eigene Schlüssel, siehe Nachtrag
  2026-11-27.)
- **Plugins** dürfen dieselben Schlüssel in `describe` liefern, alle optional (ADR 0019); Runnel übernimmt sie
  ungeprüft in den Katalog, `records` nur bei Transforms.

### Schemas der Dateiarten (S58)

Derselbe Mechanismus beschreibt auch die Dateiarten `Project`, `Environment` und `Trigger`: Die Strukturen in
`internal/model` tragen `doc`- und `schema`-Tags, `schema.ForFile` liest die Feldnamen aus den `yaml`-Tags (die
`json`-Namen der Strukturen gehören zur API, z. B. die berechnete Liste `environments`). Abrufbar über
`GET /api/v1/schemas/{kind}` und `runnel schema <art>`; Grundlage für die Hilfe im Editor (E18, E19) und für andere
Editoren. Ein Test verlangt eine Beschreibung für jedes Feld.

## Nachtrag 2026-11-26 (R5b2)

**Zahlenfelder** der Konfiguration von Actions und Transforms folgen einer Regel, zentral in `action.DecodeConfig`
bzw. `transform.DecodeConfig` – nicht mehr je Baustein:

- Ein Feld vom Typ Ganz- oder Kommazahl (`int`, `*int`, `int64`, `uint`, `float64` …, auch verschachtelt wie
  `paginate.maxPages` und in Listen wie `okCodes`) nimmt eine **Zahl** oder einen **Text** an. Ein Text, der eine Zahl
  ist (`"42"`, wie ihn `${N}` nach dem Auflösen liefert), gilt als diese Zahl.
- Ein Text mit `${…}` – in Actions auch mit `{{ … }}` – wird erst beim Start des Laufs aufgelöst (Pipelines) bzw. vor
  der Ausführung der Action (Workflows). Bis dahin behält das Feld seinen Standardwert, Pflichtfelder gelten als
  gesetzt. Transforms werten `{{ … }}` in ihrer Konfiguration nicht aus; dort ist es wie jeder andere Text ein Fehler.
- Jeder andere Text ist ein Fehler mit dem Namen des Felds (Pfad bei verschachtelten Feldern) und dem Wert:
  `field "commitSize": expected a whole number, got "abc"` (`a number` bei Kommazahlen, `a whole number of 0 or more`
  bei `uint`), bei einem Wert eines anderen Typs `got number 1.5` bzw. `got bool`. `runnel validate` und der Editor
  melden so einen Wert in der Datei mit der Position des Bausteins; ein Wert aus einer Variablen wird mit derselben
  Meldung beim Start des Laufs (Pipeline: Exit-Code 2, „nicht gestartet“) bzw. beim Ausführen der Action gemeldet.
- **Schema:** unverändert `type: integer` bzw. `number` – das Schema beschreibt den Wert nach dem Auflösen
  (Abschnitt 2, „Variablen“); kein eigenes Format, kein `anyOf`. Der Editor schreibt einen Text mit `${…}` oder
  `{{ … }}` in einem Zahlenfeld als Text, wie bisher.
- **Zahlen als Text** (`type: string`): Felder, die auch einen Ausdruck mit Hilfe im Editor zeigen, bleiben Text
  (`db.query` `maxRows`, `http.response` `status`, `core.sequence` `start`/`step`, `core.generate-rows` `count`,
  `maxRecords`). Sie lesen den Wert mit `action.ParseWholeNumber` bzw. `transform.ParseWholeNumber` nach derselben
  Regel und mit derselben Meldung, und zwar in `New`: Eine Zahl in der Datei prüft schon `runnel validate`, eine
  Variable der Start des Laufs. Bereiche (z. B. `status` 200–599, `maxRecords` ab 1) prüft weiter der Baustein.
- Regeln zwischen Feldern, die einen Wert brauchen, gelten für einen erst später aufgelösten Wert beim Start; Beispiel:
  `paginate.sizeParam` braucht `size`, auch wenn `size` `${SIZE}` ist.

## Nachtrag 2026-11-27 (E15e)

**Connection-Typen** im Katalog (`connectionTypes` von `runnel catalog --json` und `runnel-catalog.json`, Issue #264)
haben zusätzlich zu `type`, `label`, `description` und `schema` drei Schlüssel; leere fehlen im JSON:

| Schlüssel | Bedeutung |
|---|---|
| `example` | eine vollständige Connection-Datei (`kind: Connection` … `with:`) in YAML, mit Geheimnissen als `${secret:NAME}` in den Feldern für Geheimnisse |
| `errors` | wann das Verbinden scheitert (z. B. unbekannter Host-Key, nicht vertrautes Zertifikat, abgelehnte Anmeldung), Sätze mit Punkt wie bei Actions |
| `test` | was „Test connection“ im Editor prüft, Sätze mit Punkt; fehlt der Schlüssel, bietet der Typ keinen Test |

- In Go sind es die Felder `Example`, `Errors` und `Test` von `connection.Definition` und `connection.Descriptor`
  (nicht `action.Reference`: `outputs`, `records` und `limits` gelten für Connections nicht). `errors` beschreibt nur
  das Verbinden und Anmelden; was beim Lesen oder Schreiben scheitert, steht weiter bei den Bausteinen.
- Alle eingebauten Typen haben alle drei Schlüssel. Ein Vertragstest (`internal/connections`) liest jedes Beispiel als
  Datei `connections/<name>.yaml` und prüft es wie `runnel validate` (Felder des Typs, Geheimnisse nur in Feldern für
  Geheimnisse, keine Warnungen außer der für `ftp`).
- **Plugins:** Ein Connection-Typ mit `test: true` in `describe` (ADR 0019) bekommt im Katalog einen festen Text für
  `test` („Asks the plugin to check the connection …“); `example` und `errors` liefern Plugins für Connection-Typen
  (noch) nicht.
- `runnel catalog <connection-typ>` zeigt die Abschnitte „Errors“, „Test connection“ und „Example“.
