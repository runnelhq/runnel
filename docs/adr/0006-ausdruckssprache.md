# ADR 0006: Ausdruckssprache – `expr-lang` für Ausdrücke, JavaScript für Skripte

- **Status:** Angenommen
- **Datum:** 2026-11-18
- **Bezug:** [Konzept, Kap. 2.5 – Variablen](../KONZEPT.md#25-environment--variablen), [Kap. 7.1 – Skript-Bausteine](../KONZEPT.md#71-stufe-1-skript-actions-transforms-javascript-eingebettet)

## Kontext

Ausdrücke kommen in Runnel an vielen Stellen vor: Link-Bedingungen, Filter, berechnete Felder, dynamische
Eigenschaften (Pfade, URLs, Mail-Betreff). In Pipelines werden sie **pro Datensatz** ausgewertet – bei Millionen Zeilen
ist die Ausführungsgeschwindigkeit entscheidend. Gleichzeitig gibt es Fälle, die echte Programmlogik brauchen.

Betrachtet wurden:

| Option | Geschwindigkeit | Sicherheit | Mächtigkeit |
|---|---|---|---|
| Nur JavaScript (goja) | mittel (Interpreter, Kontextaufbau pro Aufruf) | Sandbox nötig, Endlosschleifen möglich | hoch |
| Nur `expr-lang/expr` | hoch (einmal kompiliert, Bytecode-VM) | hoch (keine Schleifen, keine Seiteneffekte) | mittel |
| **Beides, nach Zweck getrennt** | hoch, wo es zählt | hoch, wo es zählt | hoch, wo nötig |

## Entscheidung

1. **`{{ … }}`-Ausdrücke werden mit [`expr-lang/expr`](https://github.com/expr-lang/expr) ausgewertet** – überall:
   Link-Bedingungen, Filter, Berechnen, dynamische Eigenschaften, Breakpoints.
2. **JavaScript (goja) nur in den Skript-Bausteinen** – Action `core.script` (Workflow) und Transform `core.script` (Pipeline), siehe ADR 0013.
3. **`${VAR}`** bleibt reine Textersetzung (kompatibel zu Apache Hop) und wird vor der Ausdrucksauswertung aufgelöst.

### Auswertungsregeln

- Besteht ein Wert **vollständig** aus einem Ausdruck (`"{{ record.umsatz * 1.19 }}"`), bleibt der Ergebnistyp erhalten
  (Zahl, Datum, Objekt, Liste).
- Ist der Ausdruck **Teil eines Textes** (`"Import {{ run.id }} fehlgeschlagen"`), wird das Ergebnis als Text eingefügt.
- Ausdrücke werden **einmal beim Laden kompiliert** und dann pro Datensatz bzw. Aufruf ausgeführt.
  Syntaxfehler fallen damit schon bei `runnel validate` bzw. im Editor auf, nicht erst im Lauf.

### Verfügbarer Kontext

| Name | Inhalt | Verfügbar in |
|---|---|---|
| `record` | Aktueller Datensatz | Pipeline (nicht in Werten, die einmal je Lauf ausgewertet werden, z. B. `path` der Ausgaben, siehe [Nachtrag S79](#nachtrag-2026-11-30-s79)) |
| `vars` | Alle aufgelösten Variablen (`vars.INBOX`) | überall |
| `params` | Parameter des Workflows/der Pipeline | überall |
| `env` | Umgebungsvariablen des Systems | überall |
| `run` | Run-Infos: `id`, `startedAt`, `trigger`, `environment`, `lastError` | überall |
| `result` | Ergebnis der vorherigen Action (`success`, `rows`, `files`, `exitCode`, `output`): in Link-Bedingungen die Quelle des Links, in der Konfiguration einer Action die Action, deren Link sie gestartet hat (siehe [Nachtrag 2026-12-02](#nachtrag-2026-12-02-result-in-actions-und-meldungen-bei-operatoren)) | Workflow |
| `results` | Ergebnisse aller bisherigen Actions nach ID (`results["load"].rows`) | Workflow |
| `action`, `transform` | ID und Typ des eigenen Bausteins (seit S78, siehe [Nachtrag 2026-11-30](#nachtrag-2026-11-30-s78)) | Workflow bzw. Pipeline |

**Secrets sind in Ausdrücken nicht zugreifbar** – nur über `${secret:name}` in Eigenschaftsfeldern, damit sie nicht
versehentlich in Logs, Feldwerten oder Vorschauen landen.

### Funktionsbibliothek

Zusätzlich zu den eingebauten Operatoren und Funktionen von `expr` (`upper`, `lower`, `trim`, `split`, `replace`,
`len`, `int`, `float`, `string`, `toJSON`, `fromJSON`, `??`, `in`, `matches`, `map`/`filter`/`any`/`all` für Listen …;
seit R5a nur die dokumentierten, siehe [Nachtrag, Funktionsumfang](#funktionsumfang)):

| Bereich | Funktionen |
|---|---|
| Datum/Zeit | `now()`, `today()`, `addDays(d, n)`, `addHours(d, n)`, `addMonths(d, n)`, `formatDate(d, "yyyy-MM-dd")`, `parseDate(s, "dd.MM.yyyy")`, `dayOfWeek(d)`, `diffDays(a, b)` |
| Text | `padLeft(s, n, "0")`, `padRight`, `substr(s, start, len)`, `left`, `right`, `normalize` (Umlaute/Leerzeichen), `concat(trenner, a, b, …)` (seit S16e), `replaceRegex(s, muster, neu)` (seit S69), `matchRegex(s, muster)`, `matchAllRegex(s, muster)` (seit S157) |
| Zahlen | `round(x, stellen)`, `decimal(s)`, `formatNumber(x, "#.##0,00")`, `parseNumber(s, "de-DE")` |
| Listen | `append(liste, liste2, …)` (seit S81): neue Liste mit den Einträgen aller Listen in ihrer Reihenfolge; `nil` zählt als leere Liste, ein anderer Wert ist ein Fehler („append: argument 2 is a map, not a list“); die Einträge zählen wie bei `split` im Budget der Auswertung |
| Null/Leer | `coalesce(a, b, …)`, `isEmpty(x)` |
| Sonstiges | `uuid()`, `sha256(s)`, `md5(s)`, `basename(p)`, `dirname(p)`, `ext(p)` (die drei Pfadfunktionen seit S64) |

Datumsformate verwenden die bekannten Muster `yyyy`, `MM`, `dd`, `HH`, `mm`, `ss` (wie Hop/Java/.NET), nicht das
Go-Referenzlayout. Dezimalzahlen (`decimal`) rechnen exakt (`shopspring/decimal`) – die arithmetischen Operatoren
werden dafür per `expr.Operator` überladen, sodass `record.umsatz * 1.19` bei Geldbeträgen keine Rundungsfehler erzeugt.

Beispiele:

```yaml
default:   "{{ formatDate(addDays(today(), -1), 'yyyy-MM-dd') }}"
condition: "{{ record.umsatz > 0 && record.land in ['DE', 'AT', 'CH'] }}"
value:     "{{ coalesce(record.email, 'unbekannt@example.com') | lower() }}"
when:      "{{ result.rows > 0 }}"
```

### Grenzen und Sicherheit

- `expr` hat keine Schleifen (außer über Listenfunktionen), keine Variablenzuweisung und keinen Zugriff auf Dateien oder Netzwerk.
- Pro Auswertung gelten ein **Speicherbudget** und eine maximale Ausdrucksgröße; Überschreitung ist ein Fehler. Weitere
  Grenzen nennt der [Nachtrag, Grenzen bei der Auswertung](#grenzen-bei-der-auswertung).

### Umsetzung (S08a)

- Paket `internal/expr`: `Compile` zerlegt einen Wert in Text und `{{ … }}`-Teile und übersetzt jeden Ausdruck einmal;
  `Eval` wertet aus. Ein Wert, der (bis auf Leerzeichen außen) aus genau einem Ausdruck besteht, behält den Ergebnistyp.
  Als Text eingefügt werden Datumswerte in ISO 8601 (`2026-11-19T14:30:00Z`), ganze Zahlen ohne Nachkommastellen,
  Listen und Objekte als JSON, `nil` als leerer Text. Ein Ausdruck endet am ersten `}}`.
- Erlaubte Namen sind die Kontextobjekte der Tabelle oben; ein Tippfehler (`reslt.rows`) ist ein Fehler beim Lesen der
  Datei, mit Datei, Zeile und Spalte. Felder darunter (`params.ORDRS`) werden erst im Lauf aufgelöst; ein unbekanntes
  Feld ergibt `nil`. Geprüft werden Link-Bedingungen, alle Texte unter `with:`, `outputs` und
  Standardwerte von Parametern.
- Grenzen: höchstens 4.096 Zeichen je Ausdruck und 2.000 Knoten im übersetzten Ausdruck; zur Laufzeit gilt das
  Speicherbudget von expr-lang.
- Funktionsbibliothek Teil 1: `today`, `addDays`, `addHours`, `addMonths`, `formatDate`, `parseDate`, `dayOfWeek`
  (1 = Montag … 7 = Sonntag), `diffDays(a, b)` (Kalendertage von `a` bis `b`), `padLeft`, `padRight` (Länge
  höchstens 1.048.576 Zeichen, seit dem Fix zu E25a), `substr` (ab 0, in Zeichen), `left`, `right`, `normalize`
  (ä → ae … ß → ss, Leerraum zusammengefasst), `coalesce` (erster Wert, der nicht leer ist),
  `isEmpty` (`nil`, nur Leerzeichen, leere Liste/Map). `now()` ist die eingebaute Funktion von expr-lang.
  Datumsangaben dürfen auch Texte in ISO 8601 sein (`'2026-11-19'`).
- Datumsmuster: `yyyy`, `yy`, `MMMM`, `MMM`, `MM`, `M`, `dd`, `d`, `EEEE`, `EEE`, `HH`, `hh`, `h`, `mm`, `m`, `ss`, `s`,
  `SSS`, `a`, `XXX`, `Z`; Text in `'…'` wird unverändert übernommen (`''` für ein Hochkomma), Ziffern und andere
  Buchstaben außerhalb von Anführungszeichen sind ein Fehler. Ohne Zeitzone im Muster gilt die lokale Zeit.
- Zahlen (`round` mit Stellen, `decimal`, `formatNumber`, `parseNumber`) und Sonstiges (`uuid`, `sha256` …) folgen mit
  den Pipelines bzw. bei Bedarf.

### Umsetzung (S08b)

- **Reihenfolge:** In jedem Text werden zuerst `${…}`-Variablen ersetzt, dann `{{ … }}` ausgewertet. Übersetzte
  Ausdrücke werden je Lauf zwischengespeichert. Beim Prüfen einer Datei steht `${…}` für einen Wert, der als Zahl,
  Wahrheitswert oder – in Anführungszeichen – als Text passt.
- **Kontext:** `vars` (alle Variablen, aufgelöst), `params` (deklarierte Parameter mit ihrem Typ, z. B. `integer` als
  Zahl), `env`, `run` (`id`, `workflow`, `environment`, `startedAt`, `lastError` – die Meldung der zuletzt
  fehlgeschlagenen Action; `run.trigger` ist noch offen – Backlog), `results` (alle bisher beendeten Actions nach ID),
  `request` (Anfrage eines HTTP-Triggers, seit S38b1, [ADR 0018](0018-http-trigger.md)) und
  `result`. Ein Ergebnis hat `id`, `type`, `status` (`succeeded`, `failed`, `cancelled`, `skipped`), `success`,
  `output` (Ausgabedaten der Action), `error` und `durationMs`; `rows`, `files` und `exitCode` liefern die Actions, die
  sie haben, in `output`.
- **Wo `result` was ist:** In einer Link-Bedingung das Ergebnis der Action, von der der Link ausgeht. In `with:` das
  Ergebnis der Action, deren Link die Action zuletzt gestartet hat (bei `start` keins).
- **Link-Bedingungen** gelten unabhängig davon, ob die Action erfolgreich war; das Ergebnis muss `true` oder `false`
  sein. Lässt sich eine Bedingung nicht auswerten, wird der Link nicht genommen und der Lauf schlägt fehl.
- **`with:`:** Ausdrücke werden vor jedem Versuch ausgewertet (bei `retry` also neu). Ein ganzer Ausdruck behält seinen
  Typ; ist das Feld laut Schema ein Text, erhält die Action das Ergebnis als Text. Ein Fehler lässt die Action
  fehlschlagen (Fehler-Links greifen).
- **Standardwerte von Parametern** mit Ausdruck werden einmal beim Start ausgewertet, in der Reihenfolge der Deklaration,
  und nur, wenn der Parameter nicht übergeben wurde; Kontext ohne `result`/`results`. Ein Fehler beendet den Lauf.
- **`outputs`** werden nach einem erfolgreichen Lauf mit allen `results` ausgewertet und dann in den Typ des Outputs
  umgewandelt.

### JavaScript in Skript-Bausteinen

- Läuft in **goja** mit Sandbox (CPU-Zeitlimit, kein Datei-/Netzwerkzugriff außer über freigeschaltete APIs).
- Dieselbe Funktionsbibliothek (`formatDate`, `addDays` …) ist dort unter denselben Namen verfügbar.
- Pipeline-API: `record` lesen/ändern, `emit(record)`, `emitTo('link', record)`, `error(record, 'msg')`, `log.info(...)`.

### Editor

- Monaco (umgesetzt mit CodeMirror 6, siehe [Nachtrag, Editor](#editor-1)) mit eigener Sprachdefinition für
  `{{ … }}`: Syntaxhervorhebung, Autovervollständigung für Kontextobjekte, Feldnamen (aus
  [ADR 0007](0007-typsystem-pipelines.md)) und Bibliotheksfunktionen inkl. Signatur und Beschreibung.
- Fehler werden beim Tippen angezeigt (Kompilierung über `/api/v1/validate`).
- „Ausdruck testen“: Auswertung gegen einen Datensatz aus der Vorschau (umgesetzt mit E25, siehe Nachtrag).

### Umsetzung (S16a): Ausdrücke je Datensatz

- **Kontext `record`** für Ausdrücke, die je Datensatz ausgewertet werden (zuerst die Bedingung von `core.filter`),
  zusammen mit `vars`, `params`, `env` und `run` (`id`, `pipeline`, `environment`, `startedAt`). Diese Werte stellt die
  Pipeline-Engine einmal je Lauf bereit (`transform.Output.Values`). Felder vom Typ `date` sind in Ausdrücken Zeitpunkte
  um Mitternacht (lokale Zeit), damit `today()`, `formatDate()` und Vergleiche funktionieren.
- **Exakte Dezimalzahlen:** Statt `expr.Operator`, das nur bei zur Übersetzungszeit bekannten Typen greift, werden
  Operatoren (`+ - * / %`, Vergleiche, `-x`) mit einem Patch des Syntaxbaums ersetzt, wenn ein Operand erst zur
  Laufzeit einen Typ hat (Felder, Parameter). Ist ein Operand `decimal`, wird exakt gerechnet bzw. verglichen; Ganz- und
  Gleitkommazahlen werden dazu umgewandelt, Text nicht (`decimal > string` ist ein Fehler). Sonst gilt das Verhalten
  von expr-lang. Operatoren mit bekannten Typen (`1 + 2`) bleiben unverändert.
- **Leere Werte (`null`)** wie in SQL: Rechnen mit `null` ergibt `null`, ein Größenvergleich (`< > <= >=`) mit `null` ist
  `false`. Ein Filter `record.betrag > 0` lässt Datensätze ohne Betrag also weg, statt die Pipeline abzubrechen.
  `== nil` und `!= nil` prüfen auf leere Werte. Das gilt auch in Workflows (vorher ein Fehler).
- **Prüfung:** Die Bedingung wird beim Laden übersetzt; die verwendeten Felder (`record.betrag`) prüft die Engine gegen
  das Schema (ADR 0007): fehlt ein Feld im geschlossenen Schema, ist das ein Fehler mit Vorschlag.
- `decimal()`, `round()`, `formatNumber()` und `parseNumber()` folgen mit `core.calculate` bzw. bei Bedarf.

## Konsequenzen

**Positiv**
- Hohe Geschwindigkeit in Pipelines; Ausdrücke sind sicher und frei von Seiteneffekten.
- Fehler in Ausdrücken werden vor der Ausführung erkannt.
- JavaScript steht weiterhin für komplexe Logik zur Verfügung.

**Negativ / zu beachten**
- Zwei Syntaxen: wer Skripte schreibt, muss die Unterschiede kennen (in der Doku gegenübergestellt).
- Die Funktionsbibliothek muss für `expr` und goja doppelt registriert und gemeinsam getestet werden.
- Ein späterer Import von Hop-Workflows muss Hop-Ausdrücke (z. B. aus „Formula“/JavaScript-Transforms) übersetzen
  oder in den Transform `core.script` übernehmen.

## Nachtrag (zusammengefasst 2026-11-29)

Beim Umsetzen festgelegt. Zusammengefasst aus den Nachträgen vom 2026-11-20 (S35), 2026-11-22 (S16e), 2026-11-23
(S64, S65), 2026-11-24 (S69), 2026-11-26 (R5a) und 2026-11-29 (E25a und drei Fixes zu Grenzen); der Schritt steht je
Punkt in Klammern.

### Editor

- **CodeMirror 6 statt Monaco** (S35; Entscheidung zum Mockup S35, PR #43): für viele kleine Felder im
  Eigenschaften-Panel gebaut und ein Bruchteil der Größe. Funktionen mit Signatur und Beschreibung liefert der Server
  (`GET /api/v1/expressions`). Für Skript-Editoren (JavaScript, PowerShell) wird die Bibliothek mit dem jeweiligen
  Schritt erneut geprüft.
- **„Ausdruck testen“** ist das Ausprobieren im Ausdruckseditor (Mockup E25); den Server dafür beschreibt der
  Abschnitt [Ausdrücke außerhalb eines Laufs](#ausdrücke-außerhalb-eines-laufs).

### Funktionsumfang

- **Nur dokumentierte Funktionen** (R5a): Ausdrücke rufen nur die Funktionen auf, die die Referenz nennt (`Functions`
  in `internal/expr/docs.go`, ausgegeben von `runnel catalog --expressions` und in der Reference des Editors). Jeder
  andere Aufruf ist beim Prüfen (`validate`, Editor) und vor dem Lauf ein Fehler mit ähnlichen Funktionen, z. B.
  `unknown function "date" (similar: parseDate, formatDate, …)`. Die übrigen Built-ins von expr-lang sind abgeschaltet
  (`DisableAllBuiltins`, dann `EnableBuiltin` für die dokumentierten); ein Test stellt sicher, dass jedes Built-in der
  gepinnten Version entweder dokumentiert oder abgelehnt ist. So ändert ein Update von expr-lang den Funktionsumfang
  nicht unbemerkt (ADR 0029).
- **Dokumentierte Built-ins** neben der Funktionsbibliothek (R5a): `now`, `upper`, `lower`, `trim`, `replace`,
  `split`, `join`, `len`, `round`, `sum`, `int`, `float`, `string`, `toJSON`, `fromJSON`, `abs`, `ceil`, `floor`,
  `min`, `max`, `hasPrefix`, `hasSuffix`, `first`, `last`, `keys`.
- **Nicht aufgenommen** (R5a) sind u. a. `date`, `duration` und `timezone`: `date('2026-01-01')` rechnet in UTC,
  `today()` und `parseDate` in lokaler Zeit; die Datumsfunktionen der Bibliothek decken den Bedarf. Ebenso `type`,
  `repeat`, `indexOf`, `trimPrefix`/`trimSuffix`, `toBase64`/`fromBase64`, `get`, `take`, `values`,
  `toPairs`/`fromPairs`, `reverse`, `uniq`, `flatten`, `sort`, `mean`, `median` und die Bit-Funktionen; hinzufügen ist
  später additiv. `concat` ist die Funktion der Bibliothek (Trenner vorne), nicht die von expr-lang. Zwei Listen
  verbindet seit S81 `append` der Bibliothek (Entscheidung des Maintainers 2026-12-02: eine Funktion statt `+` für
  Listen und statt `flatten`, das auch Listen in Listen auflöst).
- **Listen mit Bedingung** (R5a: `all`, `any`, `none`, `one`, `filter`, `map`, `count`, `sum`, `find`, `findIndex`,
  `findLast`, `findLastIndex`, `groupBy`, `sortBy`, `reduce`) sind Sprachmittel von expr-lang: Der Parser behandelt sie
  gesondert (`#`, `.feld`, `#acc`), sie lassen sich nicht abschalten. Sie stehen in der Referenz (Gruppe „Lists with a
  condition“) und gelten als zugesagt wie die übrigen Funktionen.
- **Operatoren** bleiben vollständig (R5a): Arithmetik, Vergleiche, `&&`/`||`/`!` (auch `and`, `or`, `not`), `??`,
  `?:`, `in`, `matches`, `contains`, `startsWith`, `endsWith`, `..`, `|` (Pipe), `?.`, Indizes und Ausschnitte, `let`.
  Sie sind Teil der Sprache, nicht der Funktionsliste.

### Funktionen der Bibliothek

- **`concat(trenner, a, b, …)`** (S16e) verbindet Werte als Text und lässt leere weg (nichts, leerer Text, nur
  Leerzeichen – wie `isEmpty`), damit kein Trenner allein steht: `concat(', ', '', 'Köln')` ist `Köln`. Listen zählen
  mit ihren Einträgen; Zahlen und Daten werden wie bei `Format` geschrieben. Statt eines eigenen Transforms „Concat“,
  weil `core.calculate` mit dieser Funktion dasselbe kann.
- **`basename(p)`, `dirname(p)`, `ext(p)`** (S64), z. B. für Dateinamen aus SharePoint-Pfaden oder aus der Ausgabe von
  `file.list` und `archive.extract`: `/` und `\` trennen beide (Windows, Adressen); Trenner am Ende zählen nicht,
  Wurzeln bleiben (`/`, `C:\`, `\\server\share`). `dirname` ist ohne Ordner leer, `ext` liefert die Endung des letzten
  Teils mit Punkt (`.zip`, bei `a.tar.gz` `.gz`) und ist bei Namen wie `.env` leer. Sie arbeiten nur mit dem Text und
  greifen nicht auf das Dateisystem zu.
- **`replaceRegex(text, muster, neu)`** (S69) ersetzt jeden Treffer eines regulären Ausdrucks; `replace` bleibt für
  festen Text. Syntax ist RE2 aus der Go-Standardbibliothek: lineare Laufzeit ohne katastrophales Backtracking, deshalb
  auch für Muster aus Daten oder Parametern sicher; Lookahead/Lookbehind und Rückverweise gibt es nicht (die
  Fehlermeldung nennt das). Im Ersatztext stehen Gruppen als `$1` oder `${name}`, `$$` für ein `$`; `$1x` ist die
  Gruppe „1x“, daher `${1}x`. Groß- und Kleinschreibung mit `(?i)` im Muster. Übersetzte Muster werden
  zwischengespeichert (höchstens 256), ein Muster hat höchstens 4.096 Zeichen. Muster mit `\` stehen in Backticks
  (`` `\d{2}` ``), denn in `'…'` und `"…"` ist `\d` eine ungültige Escape-Sequenz des Textes; in YAML steht der ganze
  Wert dann in einfachen Anführungszeichen, weil doppelte Anführungszeichen in YAML `\` selbst auswerten.

### Feste Werte in `core.calculate`

- **Ein Wert ohne `{{ … }}` ist ein fester Wert** (S65) und kein Ausdruck mehr: `route: unpaid` setzt den Text
  „unpaid“ (vorher: Fehler „unknown name unpaid“). Ganze Zahlen, Dezimalzahlen mit Punkt, `true` und `false` behalten
  ihren Typ; Zahlen mit führender Null (z. B. die Postleitzahl `01067`) und alles andere bleiben Text. So verhält sich
  das Feld wie andere Felder unter `with:`, in denen Text ohne `{{ }}` ebenfalls wörtlich gilt.
- **Bedingungen** (`core.filter`, `when` von `core.switch`, Link-Bedingungen) bleiben Ausdrücke, auch ohne `{{ }}`.
- **Warnung** (S65): Weil ein Wert wie `record.price * 2` bisher berechnet wurde, warnt die Prüfung, wenn ein fester
  Text ein gültiger Ausdruck wäre, der Werte liest oder eine Funktion aufruft („… is a fixed text; write
  {{ record.price * 2 }} to calculate it“).

### Ausdrücke außerhalb eines Laufs

- **Zweck** (E25a): Der Ausdruckseditor (Mockup E25, Editor mit E25b) zeigt beim Tippen Wert, Typ, Teile und Fehler
  eines Felds. Dafür wertet der Server einen Wert mit `{{ … }}` außerhalb eines Laufs aus: interner Endpunkt
  `POST /api/v1/expressions/eval` (`docs/dev/API.md`), keine Zusage nach ADR 0029. Es gelten dieselbe Übersetzung
  (`Compile` mit den Namen der Dateiart und des Felds, dieselbe Whitelist der Funktionen) und dieselben Grenzen wie im
  Lauf, damit ein Ausdruck beim Ausprobieren dort scheitert, wo der Lauf scheitern würde.
- **Kontext** (E25a): entweder aus den Daten je Schritt des letzten Laufs aus dem Editor (E23a; der Recorder behält
  dafür zusätzlich `params`, `vars` und `run` vom Start des Laufs und die Reihenfolge der Schritte) – so, wie die
  Engine ihn beim Feld sah: `results` nur der Schritte davor, `result` der Quelle, `row` eines Eintrags von
  `forEach` – oder aus Daten des Editors (eigene Daten, ein `record` der Datenvorschau). Fehlende Namen sind leer wie
  im Lauf.
- **Teile für Felder** (E25a; `Try` in `internal/expr/try.go`): zusätzlich zu den Teilen einer Bedingung (E23d1)
  jedes `{{ … }}` einer Vorlage, Bedingung und gewählter Zweig von `?:` und Aufrufe in Aufrufen von innen nach außen,
  höchstens 10. Die Teile auf der Karte eines Links bleiben die aus E23d1.
- **Fehler mit Ort** (E25a): `Error.At` nennt die Stelle eines Syntaxfehlers im Wert; Laufzeitfehler bekommen sie aus
  dem `file.Error` von expr-lang. Liest ein Ausdruck aus einem leeren Pfad (`cannot fetch name from <nil>`), sucht
  `Try` über den AST den Pfad, dessen Schlüssel fehlt, und schlägt den ähnlichsten vor (Abstand wie bei Funktionen) –
  auch in Pfaden mit Index (`items[0].custmer`, `[-1]`, `["key"]`); ein Index außerhalb einer Liste nennt deren Länge
  (`items has 2 entries, [5] is outside`; Fix).
- **`today()` und `now()`** (E25a) liefern die Zeit des Ausprobierens, nicht die des Laufs (`run.startedAt` ist die
  des Laufs).
- **Sicherheit** (E25a):
  - **Nur lokal** wie die übrige API (Host- und `Origin`-Prüfung); im Netzbetrieb (S40b) wie `/runs`.
  - **Secrets:** `${secret:…}` wird beim Ausprobieren nie aufgelöst, sondern durch `***` ersetzt, mit Hinweis; ebenso
    Variablen, die ein Secret enthalten. Die Daten eines Laufs sind die maskierten Daten aus E23a, die Ergebnisse
    daraus also auch.
  - **Umgebungsvariablen:** Der Root `env` ist leer, außer eigene Daten enthalten ihn; `${env:…}` liest nur diesen.
    Umgebungsvariablen des Servers verlassen ihn so nicht.
  - **Nichts wird behalten oder geloggt:** Ausdruck, Daten und Ergebnis stehen weder im Log noch in einer Datei; der
    Server behält nach der Antwort nichts.
  - **Grenzen des Endpunkts:** Body höchstens 1 MiB (`413`), Ausdruck höchstens 16 KiB (`400`), höchstens 2
    Auswertungen zugleich (`429`), Zeitgrenze 1 s, Ergebnis höchstens 64 KB (gekürzt), höchstens 10 Teile. Nach der
    Zeitgrenze endet die Auswertung (siehe Abbruch unter [Grenzen bei der Auswertung](#grenzen-bei-der-auswertung)),
    und ihr Platz ist wieder frei.
  - **Keine Nebenwirkungen:** Die Funktionen lesen weder Dateien noch Netz; Ausprobieren startet keine Action und
    ändert keine Datei.

### Grenzen bei der Auswertung

Gelten im Lauf (je Datensatz einer Pipeline) wie beim Ausprobieren im Editor. Ausdrücke kommen aus den Dateien des
Projekts oder vom lokalen Editor, nicht von außen; die Grenzen schützen vor Versehen und vor Projekten aus fremder Hand.

- **Speicherbudget von expr-lang** (`MemoryBudget`, 1.000.000): zählt Einträge von Listen und Bereichen (`a..b`),
  nicht die Länge von Texten und nicht den Speicher, den Funktionen der Bibliothek selbst anlegen. Schleifen gibt es
  nur über Listenfunktionen; `repeat` ist nicht freigegeben.
- **`padLeft` und `padRight`** (Fix zu E25a) füllen höchstens auf 1.048.576 Zeichen (2²⁰, `MaxPadLength` in
  `internal/expr`) auf; eine größere Länge ist ein Fehler (`padLeft: length 2000000000 is too large (at most
  1048576)`). Feste Satzlängen von Schnittstellen liegen bei wenigen tausend Zeichen; die Grenze liegt weit darüber und
  hält einen Aufruf bei wenigen MiB. Sie waren die einzigen Funktionen der Bibliothek, deren Ergebnis mit einer Zahl
  ohne Grenze wuchs.
- **Länge erzeugter Texte** (Fix): Mit Listenfunktionen oder `let` wuchs ein Text exponentiell –
  `reduce(1..30, #acc + #acc, 'x')` belegte rund 1 GiB Text und 2 GiB Speicher in knapp 6 s, mit `1..34` mehr als ein
  Rechner hat. Ebenso vervielfachten `join`, `replace`, `replaceRegex`, `concat`, `toJSON`, `string` und das Einfügen
  von Listen in einen Text die Länge ihrer Argumente (z. B. `join(map(1..1000, s), '')`).
  - **Grenze:** Ein Text, den ein Ausdruck **erzeugt**, ist höchstens **16 MiB** (16.777.216 Bytes) lang (`MaxText`
    in `internal/expr/limit.go`); sonst endet die Auswertung mit `text would be longer than 16777216 bytes`, beim
    Operator bzw. der Funktion. Geprüft wird **vor** dem Anlegen, aus den Längen der Argumente: Der Angriff oben
    scheitert nach rund 0,1 s mit 32 MiB statt 2 GiB.
  - **Warum 16 MiB:** gleich der Grenze für Ergebnisse von `core.script`, Nachrichten an Plugins und Datensätze von
    `xml.input`; über den Standardgrenzen für gelesene Inhalte (`file.read`, `http.request`: 10 MB) und den Daten, die
    der Editor je Schritt (1 MB) und je Lauf (20 MB) behält, sodass kein sinnvoller Ausdruck daran scheitert. Ein Text,
    den ein Ausdruck nur **weitergibt** (`{{ result.body }}`), ist nicht begrenzt – auch nicht über 16 MiB mit einem
    größeren `maxSize`; erst das Verbinden mit weiterem Text.
  - **Wie:** `+` auf zwei Texten bekannten Typs wird beim Übersetzen (`expr.Patch`, wie die Operatoren mit
    Dezimalzahlen) zu einer Funktion, die die Länge prüft und den Typ `string` behält; so bleiben Typfehler beim
    Übersetzen erhalten (`('a' + 'b') > 1`). `+` mit Werten unbekannten Typs (Felder, `#acc`) prüft dieselbe Länge in
    der Funktion, die schon Dezimalzahlen rechnet; Zahlen, Dezimalzahlen, Datum + Dauer und Fehlermeldungen bleiben
    unverändert. `join`, `replace`, `toJSON` und `string` sind die Built-ins von expr-lang mit einer Prüfung davor;
    `replaceRegex` schätzt nach oben ab (eine Gruppe `$1` ist höchstens so lang wie der Treffer) und zählt die Treffer
    nur bei großen Texten. Listen und Objekte, die als Text eingefügt werden (`concat`, `toJSON`, `string`, ein Wert
    mit mehreren Teilen), werden vorher gemessen, mit mindestens einem Byte je Eintrag; eine Liste, die dieselbe Liste
    vielfach enthält, endet so schnell mit dem Fehler.
  - **Verworfen:** ein eigener Operator (expr-lang erlaubt Überladen nur für bestimmte Typen, nicht für `string`).
  - **Kosten:** `+` auf Texten bekannten Typs ist ein Funktionsaufruf (rund +60 ns und eine Allokation je
    Auswertung); `+` auf Feldern war es schon.
- **Budget je Auswertung** (zweiter Fix): Die Grenze je Text ließ Lücken: viele große Texte in einer Liste
  (`map(1..1000, s + 'x')` mit 1 MiB belegte 1 GiB), `split(s, '')` in einer Listenfunktion (14 GiB), Vergleiche mit
  exponentieller Laufzeit und Ausdrücke, die sich nicht abbrechen ließen. Jede Auswertung hat deshalb ein **Budget**
  (`internal/expr/budget.go`):
  - **Insgesamt höchstens 64 MiB** (`MaxTotal`) erzeugte Texte und Listen: Texte mit ihrer Länge, die Teile von
    `split`, die Schlüssel von `keys` und die Werte von `fromJSON` mit 32 Bytes je Eintrag (ein Wert mit Typ und der
    Kopf eines Textes; `fromJSON` zählt die Werte vorher aus Kommas und Klammern), jeder Eintrag von `groupBy` mit
    128 Bytes (gemessen rund 170). 64 MiB sind vier Texte der größten Länge: Ein Ausdruck, der einen großen Text ein
    paar Mal umformt, passt; einer, der ihn hundertfach wiederholt, endet mit `the expression creates more than
    67108864 bytes of texts and lists`. Das Budget gilt je Auswertung, also je Datensatz; mit einer Auswertung je
    Transform zur Zeit braucht eine Pipeline so höchstens 64 MiB je Transform.
  - **Vergleiche:** `==`, `!=` und `in` verglichen Listen in Listen Eintrag für Eintrag – eine Liste, die die Liste
    davor zweimal enthält (`reduce(1..40, [#acc, #acc], 1)`), hat 2^40 Einträge: `a == a` dauerte mit 2^25 schon
    0,3 s, mit 2^40 Tage; `max` und `min` sahen genauso hinein (2^24: 0,6 s, 256 MiB). Jetzt ist dieselbe Liste sofort
    gleich, sonst werden höchstens 10.000.000 Einträge angesehen (`maxEntries`; `the values have more than 10000000
    entries (lists in lists) and cannot be compared`). Maps vergleicht weiter `reflect.DeepEqual`, das jedes Paar nur
    einmal ansieht. Dafür werden `==` und `!=` auch auf Listen und Maps bekannten Typs und `in` mit einem Wert
    unbekannten Typs zu Funktionen; `in` mit einer ausgeschriebenen Liste (`x in ['a', 'b']`) bleibt der schnelle
    Operator von expr-lang.
  - **Ergebnisse:** Ein Ergebnis mit mehr als 10.000.000 Einträgen in Listen und Maps (nur möglich mit denselben
    Listen vielfach) oder tiefer als 10.000 Ebenen (wie die JSON-Leser) ist ein Fehler, damit nicht jeder, der den
    Wert benutzt (JSON fürs Log, die Antwort an den Editor, `record.Normalize`), ihn ohne Ende durchläuft. Ein Wert
    ohne Listen kostet dabei nichts.
  - **Vervielfacher:** `upper` und `lower` (ein Byte, das kein UTF-8 ist, wird zu drei) zählen große Ergebnisse vorher;
    `formatDate` und `parseDate` nehmen Muster bis 256 Zeichen (jedes Zeichen wurde ein Teil von 56 Bytes, `MMMM` ein
    Monatsname); `substr`, `left` und `right` geben einen Teil des Textes zurück statt eine Liste der Zeichen (4 Bytes
    je Zeichen) anzulegen – Bytes, die kein UTF-8 sind, bleiben dabei, wie sie sind; `normalize` bildet keine Liste
    der Wörter mehr (2 MiB: 107 statt 16 MiB), `padLeft` und `padRight` keine Liste der Füllzeichen; `matches` mit
    einem Muster, das nicht ausgeschrieben ist, übersetzt es nur einmal und höchstens 4.096 Zeichen lang (wie
    `replaceRegex`; 2 MiB Muster dauerten 1,8 s mit 1,1 GiB). Meldungen mit Werten (`expected a whole number, got …`,
    `parseDate`) kürzen sie auf rund 100 Zeichen. `trim`, `basename`, `dirname`, `ext`, `hasPrefix`, `int`, `float`,
    `len`, `first`, `last` und die Operatoren `contains`, `startsWith`, `endsWith` erzeugen höchstens so viel wie ihre
    Argumente; `sortBy`, `map` und `filter` zählt schon das Speicherbudget von expr-lang, ebenso Bereiche (`1..1e9`
    endet sofort).
  - **Abbruch:** expr-lang kann eine Auswertung nicht abbrechen (kein Kontext, keine Hooks in v1.17.8). Die Auswertung
    prüft deshalb selbst, ob ihr Kontext geendet hat: in jeder Funktion mit Budget und in jeder Runde einer
    Listenfunktion (`map`, `filter`, `all`, `sum`, `reduce` …, über einen Aufruf von `$t` vor der Bedingung). Sie endet
    dann mit `the evaluation was stopped: the run was cancelled or its time is up` (mit `context.Canceled` bzw.
    `context.DeadlineExceeded` darunter). Den Kontext bekommen `Eval`, `EvalBool` und `Try` als erstes Argument: der
    Lauf eines Workflows (Abbruch, `timeout` des Workflows und der Action), die Pipeline (Kontext von `Process` in
    `core.filter`, `core.switch`, `core.calculate`, `core.constant`) und `POST /api/v1/expressions/eval` (1 s). Eine
    Milliarde Runden (`sum(l, sum(l, sum(l, #)))` mit `l = 1..1000`, ohne Abbruch rund 40 s) endet so kurz nach der
    Zeitgrenze, und der Platz der Auswertung im Server ist wieder frei. `$t` ist eine Variable vom Typ
    `func(...any) any`, die expr-lang ohne Argumente und ohne Allokation aufruft (rund 2–10 ns je Runde; als Funktion
    mit dem Budget als Argument waren es 40 ns).
  - **Wie:** expr-lang gibt eigenen Funktionen keinen Zugang zur laufenden Auswertung, und `env` ist das gemeinsame
    Objekt des Aufrufers (Pipelines werten gleichzeitig aus). Das Budget ist deshalb eine **Variable des Programms**:
    `compileProgram` übersetzt wie `exprlang.Compile`, prüft den Ausdruck mit den Typen, die Anwender sehen, setzt ihn
    dann in `let $b = $budget(); let $t = $ticker(); …` und ruft statt jeder Funktion mit Budget ihren Zwilling
    `$name($b, …)`. Der Anfang des Programms (`$budget()` aufrufen, in die erste Variable legen) wird zu „erste Variable
    laden“; `run` legt den Zeiger auf das Budget (und `$t`) vor dem Lauf dorthin. Programme bleiben unverändert für alle
    Goroutinen; Budget und virtuelle Maschine gehören der Auswertung (ein `Evaluator` hat beide und belegt dafür nichts
    je Datensatz). Ändert eine neue Version von expr-lang den Anfang des Programms, scheitert jede Übersetzung mit einem
    internen Fehler – die Tests finden das sofort. Alle Stellen, die sich auf das Innere von expr-lang verlassen (das
    Feld `variables`, der Anfang des Bytecodes, Meldungen von expr-lang), stehen in
    `internal/expr/exprlang_internals.go` mit der Liste der Annahmen; `TestExprLangAssumptions` prüft jede einzeln.
  - **Kosten** (`BenchmarkEvalRecord`, je Auswertung): je Aufruf einer Funktion mit Budget ein Argument mehr
    (16 Bytes) und eine Prüfung des Kontexts, je Runde einer Listenfunktion ein Aufruf von `$t`; `upper` und `lower`
    waren vorher schnelle Built-ins ohne Argumentliste. Zusammen +16 bis +88 ns (3–28 %), höchstens +96 Bytes, eine
    Allokation mehr nur bei `in` mit einer Liste, die nicht ausgeschrieben ist; Operatoren ohne Texte (`-`, `*`, `/`,
    `<`, `==` …) bekommen kein Budget.
  - **Verworfen:** das Budget in `env` (gemeinsames Objekt des Aufrufers; eine Kopie je Auswertung kostet eine Map je
    Datensatz); ein Fork von expr-lang (eine Prüfung in der Schleife der virtuellen Maschine wäre vollständig, aber ein
    Fork muss gepflegt werden); eine feste Grenze für Runden statt des Kontexts (große Daten wären nicht mehr
    durchsuchbar).
  - **Grenzen, die bleiben:** Ausdrücke kommen aus den Dateien des Projekts oder vom lokalen Editor, nicht von außen.
    Zwischen zwei Prüfungen läuft eine Operation zu Ende: ein Operator auf einem großen Text oder einer großen Liste aus
    den Daten (`contains`, `in`, `matches` auf 100 MB), höchstens 2.000 Knoten ohne Listenfunktion – bis zu einigen
    Sekunden, nicht Minuten. Ohne Kontext (Ende nur durch Abbruch des Laufs) gilt keine Zeitgrenze. Temporärer Speicher
    innerhalb einer Funktion (z. B. `json.Unmarshal` für `fromJSON`, Puffer von `upper`) kann das Gezählte um das Zwei-
    bis Dreifache übersteigen. Werte, die nur weitergegeben werden, zählen nicht.

## Nachtrag 2026-11-30 (S78)

Wunsch des Maintainers: Ein Ausdruck kennt die ID des Bausteins, zu dem er gehört. Zwei neue Namen, additiv zur
Zusage nach ADR 0029 (bestehende Ausdrücke ändern sich nicht):

- **`action`** (Workflow) mit `id` und `type` der Action, z. B. `{{ action.id }}`. Verfügbar in allem, was die Engine
  im Kontext der Action auswertet: `with` (auch `params` von Skripten) und `forEach`, bei `forEach` für jeden Eintrag
  dieselbe Action. **Nicht** verfügbar in Link-Bedingungen, Standardwerten von Parametern und `outputs` des Workflows:
  Sie gehören zu keiner Action. Eine Link-Bedingung kennt ihre Quelle schon als `result` (`result.id`, `result.type`);
  `action` dort wäre mehrdeutig (Quelle oder Ziel?) und ist ein Fehler `unknown name action` beim Prüfen.
- **`transform`** (Pipeline) mit `id` und `type` des Transforms, z. B. `{{ transform.id }}`. Verfügbar in jedem Ausdruck
  eines Transforms: je Datensatz (`core.filter`, `core.switch`, `core.calculate`, `message` von `core.log`) und einmal
  je Lauf (`core.constant`); nicht in Standardwerten von Parametern der Pipeline. Bei `copies: n` haben alle Kopien
  dieselben Werte – eine Nummer der Kopie gibt es nicht, denn welche Kopie einen Datensatz bekommt, ist nicht
  festgelegt.
- **Werte:** fest je Baustein und Lauf, als Text. Die Pipeline-Engine legt die Werte des Laufs einmal je Transform
  mit `transform` an (eine Map je Transform und Lauf, nichts je Datensatz); die Workflow-Engine ergänzt `action` in dem
  Kontext, den sie beim Start der Action ohnehin kopiert.
- **Feldnamen werden nicht geprüft:** wie bei `run` ist `transform.idx` kein Fehler beim Prüfen, sondern `nil` im Lauf.
- **Ausprobieren** (E25a): Im Kontext eines Laufs steht `action` mit ID und Typ bereit; mit eigenen Daten ist die ID
  die des Felds (`field.action` bzw. `field.transform`), der Typ fehlt, außer die Daten nennen ihn.
- **Pfade von Ausgabedateien** wie `path` von `csv.output` werten weiterhin keine `{{ … }}` aus (dort gilt nur
  `${…}`); `transform` ändert daran nichts. *Überholt durch den [Nachtrag S79](#nachtrag-2026-11-30-s79).*

## Nachtrag 2026-11-30 (S79)

Wunsch des Maintainers: Der Pfad einer Ausgabedatei soll sich aus dem Lauf ergeben, vor allem
`path: "out/{{ transform.id }}.csv"`. Bisher wertete die Konfiguration eines Transforms `{{ … }}` nur dort aus, wo der
Transform es ausdrücklich vorsieht (je Datensatz: `core.filter`, `core.switch`, `core.calculate`, `message` von
`core.log`; einmal je Lauf: `core.constant`). Neu ist eine dritte Stelle der zweiten Art:

- **`path` der Ausgabe-Transforms** `csv.output`, `excel.output`, `json.output` und `xml.output` wertet `{{ … }}`
  **einmal je Lauf** aus, wenn der Transform startet und bevor er die Datei öffnet. Erlaubt sind die Namen von
  `core.constant`: `vars`, `params`, `env`, `run` und `transform`. `${…}` wird wie bisher vorher aufgelöst (ADR 0025),
  beide lassen sich mischen: `${OUT_DIR}/{{ transform.id }}-{{ formatDate(today(), 'yyyy-MM-dd') }}.csv`.
- **Kein `record`:** Eine Ausgabe schreibt eine Datei je Lauf. Das Aufteilen in Dateien je Datensatz ist eine eigene
  Semantik (mehrere offene Dateien, `ifExists` je Datei, Grenzen) und nicht Teil dieses Nachtrags. `record` im Pfad ist
  beim Prüfen ein Fehler an der Position von `path`: `record is not available in path; the path is evaluated once per
  run` – statt des allgemeinen `unknown name record`.
- **Prüfen und Lauf:** `runnel validate` und der Editor prüfen Syntax und Namen (mit `${…}` nach dem Ersetzen wie bei
  `core.constant`). Der ausgewertete Pfad ist erst im Lauf bekannt: Scheitert der Ausdruck, ist das Ergebnis leer oder
  enthält es einen Zeilenumbruch bzw. ein anderes Steuerzeichen, bricht der Lauf beim Start des Transforms ab
  (`path: …` in der Meldung), bevor etwas geschrieben ist. Danach gelten die Regeln eines festen Pfads unverändert:
  relativ zum Projektordner (ADR 0020), Endung `.xlsx`/`.xlsm` bei `excel.output`, `format: auto` von `json.output`
  nach der Endung. Meldungen im Log nennen den ausgewerteten Pfad (ADR 0020: „wie er in der Datei steht“ gilt für
  Pfade ohne Ausdruck).
- **Position von Fehlern:** Fehler der Konfiguration, die ein Feld betreffen, zeigt die Prüfung jetzt an diesem Feld
  (`$.transforms[i].with.path`) statt an `with` (`transform.FieldError`); bisher nur für `path` genutzt.
- **Umsetzung:** `transform.RunText` (Kompilieren in `New`, Auswerten mit `Output.Values` in `Process`), gemeinsam für
  die vier Ausgaben; nichts geschieht je Datensatz, daher kein Benchmark.
- **Zusage (ADR 0029):** additiv. Ein Pfad mit `{{` wurde bisher wörtlich als Dateiname genommen; jetzt ist er ein
  Ausdruck, auch wenn das `{{` erst aus einer Variablen `${…}` kommt (wie bei `core.constant`). Solche Dateinamen sind
  ungewöhnlich; die Beispiele und Tests enthielten keine. Datei-Actions (`file.write` u. a.) werten `{{ … }}` im
  Pfad schon immer aus; Pipelines verhalten sich damit wie Workflows. Plugin-Transforms sind nicht betroffen (der Host
  wertet ihre `config` nicht aus, ADR 0019).

## Nachtrag 2026-12-02 (`result` in Actions und Meldungen bei Operatoren)

Präzisierung des bestehenden Verhaltens, keine neue Semantik:

- **`result` in der Konfiguration einer Action:** Die Workflow-Engine setzt `result` nicht nur in Link-Bedingungen
  (Quelle des Links), sondern auch in allem, was sie im Kontext einer Action auswertet (`with`, `forEach`): Es ist das
  Ergebnis der Action, deren Link die Action zuletzt ausgelöst hat (beim Start festgehalten). Mit einem eingehenden
  Link ist das die Action davor, bei Join `each` die Quelle des jeweiligen Links, bei `first` die zuerst fertige. Bei
  Join `all` und `allSucceeded` mit Links von mehreren Actions ist es die **zuletzt fertige** – je nach Laufzeit mal die
  eine, mal die andere. `runnel validate` und der Editor warnen dann an dem Feld, das `result` nutzt:
  `action "pack" uses result, but it has links from 2 actions: result is the result of whichever finished last; use
  results.listCsv or results.listTxt instead`. Links mit `loop: true` (neue Runde) und abgeschaltete Links zählen
  nicht, mehrere Links derselben Quelle zählen einmal, Code von Skripten (ADR 0028) wird nicht betrachtet.
- **Meldungen bei Operatoren** nennen die Typen wie die Datensätze (ADR 0007) statt mit Namen von Go: `list` und `map`
  statt `json` bzw. `[]interface {}`, `datetime` statt `time.Time`, beim Prüfen wie im Lauf, z. B. `invalid operation:
  list - int`. `+` auf zwei Listen meldet `+ cannot join lists; use append(a, b)` (Funktion `append` seit S81).
  Die Form der Meldungen des Checkers von expr-lang („mismatched types …“) ist eine Annahme über sein Inneres
  (`exprlang_internals.go`, Annahme 10).
- **`matches` mit einem Wert, der kein Text ist** (K20, nachgetragen 2026-12-03): links eine Liste, Zahl oder Map und
  rechts ein festes Muster (`{{ vars.list matches 'a' }}`) meldet `invalid operation: list matches string; to test
  the entries of a list, use any(list, # matches pattern)` (ohne den Hinweis bei anderen Typen, z. B. `int matches
  string`) statt des internen Fehlers von expr-lang; ebenso mit einem Muster aus einem Wert. Das feste Muster bleibt
  beim Kompilieren übersetzt (schneller Weg für Filter auf Datensätze); nur die Meldung des Laufs wird übersetzt
  (Annahme 11). `nil` links ergibt wie bisher `false`.

## Nachtrag 2026-12-03 (S83)

Wunsch des Maintainers (aus dem Konzept der [zusammengesetzten Bausteine](../ZUSAMMENGESETZTE-BAUSTEINE.md)): Namen
von Feldern sollen sich aus Parametern ergeben, z. B. `name: "{{ params.vatField }}"` bei `core.calculate`. Bisher
wurde so ein Name wörtlich genommen (K21). Neu ist eine weitere Stelle, an der die Pipeline-Engine `{{ … }}` auswertet:

- **Felder für Feldnamen:** alle Felder der Konfiguration eines Transforms mit dem Format `runnel-field` (vorhandenes
  Feld), `runnel-info-field` (Feld der Nachschlagedaten) oder dem neuen `runnel-new-field` (Feld, das der Transform
  anlegt oder umbenennt, [ADR 0014](0014-action-descriptor-schema.md)), auch in Listen.
- **Einmal vor dem Start:** Die Engine wertet sie aus, bevor sie die Transforms erzeugt und die Schemas der Links
  ableitet (ADR 0007) – die Felder jedes Links stehen damit fest, bevor ein Datensatz fließt. Der Transform bekommt
  den fertigen Namen.
- **Namen:** nur `params`, `vars` und `env` (`expr.NameRoots`), später `with` für zusammengesetzte Bausteine. `run` und
  `transform` sind zu diesem Zeitpunkt nicht da, `record` passt nicht zu einem Namen für alle Datensätze. Beim Prüfen:
  `a field name is fixed before the run and cannot use record, run or transform; use params, vars or env`, an der
  Position des Felds (z. B. `$.transforms[1].with.fields[0].name`).
- **Ergebnis:** ein Text (Zahlen wie bei `expr.Format`); leer oder mit Zeilenumbruch bzw. Steuerzeichen ist ein Fehler
  beim Start des Laufs, bevor ein Transform läuft.
- **Kein Mischen mit `${…}`:** Ein Feldname mit `{{ … }}` darf kein `${…}` enthalten (`{{ vars.NAME }}` statt
  `${NAME}`), und ausgewertet wird nur, was in der Datei steht. Anders als in den übrigen Feldern wird ein `{{` aus dem
  Wert einer Variablen nicht ausgewertet, auch nicht aus `project.yaml` oder einem Environment; Werte von außen (z. B.
  aus einer Anfrage an einen HTTP-Trigger) sind seit K22 überall Daten (Nachtrag K22).
- **Prüfen:** `runnel validate` und der Editor prüfen Syntax und Namen; ohne Werte bleibt der Name, wie er geschrieben
  ist (wie bei `${…}`), auch in den Schemas, die der Editor zeigt.
- **Plugins:** Ihre Konfiguration gibt der Host unverändert weiter (ADR 0019); die Formate in ihrem `describe` lösen
  keine Auswertung aus.
- **Zusage (ADR 0029):** additiv. Ein Feldname mit `{{` wurde bisher wörtlich genommen; jetzt ist er ein Ausdruck.
  Solche Namen sind ungewöhnlich, die Beispiele und Tests enthielten keine. Vor 1.0 eingeführt, damit es nach 1.0 kein
  Bruch wäre.
- **Umsetzung:** `internal/engine/pipeline/names.go`; nichts geschieht je Datensatz, daher kein Benchmark.

## Nachtrag 2026-12-03 (K22)

Beim Konzept der zusammengesetzten Bausteine fiel auf (K22): Ein Wert, der beim Start übergeben wird, wurde wie Text
aus der Datei behandelt. `${P}` setzte ihn in den Text ein, **bevor** `{{ … }}` ausgewertet wurde, und `${…}` in ihm
wurde weiter aufgelöst. Mit `runnel run --param 'P={{ env.HOME }}'` oder einer Anfrage `?P={{ env.HOME }}` an einen
HTTP-Trigger, dessen Ziel `${P}` in einer Meldung, einem Pfad oder einer Antwort verwendet, kam so der Wert von
`env.HOME` (oder `${env:…}`, `${PROJECT_DIR}` …) in den Lauf und unter Umständen zurück an den Aufrufer. Entscheidung
des Maintainers (2026-12-03): **Werte beim Start sind Daten.**

- **Werte beim Start:** `--param`, die Werte einer Anfrage an einen HTTP-Trigger (Query, Body, Pfad), der Pfad einer
  neuen Datei beim Datei-Trigger, `params` von `POST /api/v1/runs`, die Parameter eines Aufrufs mit
  `core.run-workflow`/`core.run-pipeline` (in der aufrufenden Datei schon ausgewertet) und die `FAILED_…`-Werte eines
  Fehler-Workflows. Ihre Ebene der Variablen ist **wörtlich** (`vars.Layer.Literal`): `${…}` in ihnen wird nicht
  aufgelöst, `{{ … }}` nie ausgewertet.
- **`params` einer Trigger-Datei** schreibt der Autor des Projekts: `${…}` in ihnen wird weiter aufgelöst (eigene Ebene
  „trigger parameters“ direkt unter den Werten beim Start). Eine Anfrage an einen HTTP-Trigger kann sie wie bisher
  nicht ersetzen.
- **In Texten mit Ausdrücken** (alle Texte von Workflows, in Pipelines die Felder mit der Schema-Option `expressions`,
  [ADR 0014](0014-action-descriptor-schema.md)) setzt `vars.Scope.ExpandTemplate` einen solchen Wert so ein, dass er
  Text bleibt: außerhalb von `{{ … }}` wird jedes `{`, das mit dem Text davor oder danach `{{` bilden könnte, zu
  `{{ "{" }}` und jedes `$` vor `{` bzw. am Ende zu `{{ "$" }}` – das Ergebnis ist wieder genau der Wert. **Innerhalb**
  von `{{ … }}` darf er nur eine Zahl oder `true`/`false` sein (z. B. `{{ ${THRESHOLD} * 2 }}`); alles andere bricht
  den Lauf ab: `variable "P": a value given at start can only be a number or true/false inside {{ … }}; use params.P
  or vars.P instead of ${P}`. `params.P` und `vars.P` liefern den Wert als Text, ohne ihn auszuwerten.
- **`params` der Executors** (`core.pipeline-executor`, `core.workflow-executor`) hatten die Schema-Option in v1.1.0
  nicht, ein Startwert mit `{{ … }}` wurde dort ausgewertet. Behoben am 2026-12-29; Test `TestExecutorParamsAreData`.
  Wertet ein neues Feld Ausdrücke aus, braucht es die Option `expressions` und einen solchen Test.
- **Andere Felder** (Zahlen, Dauern, Programme von `shell.*`, Felder einer Pipeline ohne `expressions`) bekommen den
  Wert unverändert; `${…}` in ihm bleibt stehen.
- **Werte aus dem Projekt** (`project.yaml`, Environments, Standardwerte der Parameter) bleiben wie bisher: `${…}` in
  ihnen wird aufgelöst, `{{ … }}` in Feldern mit Ausdrücken ausgewertet.

### Sicherheit

Ohne diese Regel konnte jeder, der einen HTTP-Trigger aufrufen darf (bei `auth: none` jeder, der den Listener
erreicht), Ausdrücke im Lauf ausführen: Umgebungsvariablen und Variablen des Projekts lesen und über Meldungen,
Ausgabedateien oder `http.response` zurückbekommen und Rechenzeit bis zum Budget der Ausdrücke verbrauchen. Secrets waren nicht betroffen (`${secret:…}` ist über Variablen nie erlaubt). Jetzt bestimmen
nur die Dateien des Projekts, was ausgewertet wird; Werte von außen kommen nur als Daten (`params.X`) hinein. Tests:
`TestLiteralLayer` (`internal/vars`), `TestRunParamsAreData` (`internal/cli`), `TestHTTPTriggerParamsAreData`
(`internal/server`).

### Zusage (ADR 0029)

Vor 1.0 eine Änderung des Verhaltens: Wer `--param 'DIR=${BASE}\in'` übergab und die Auflösung erwartete, bekommt den
Text `${BASE}\in`; ein Wert mit `{{ … }}` wird nicht mehr ausgewertet, ein Text in `{{ ${P} }}` ist ein Fehler. Die
Beispiele und Tests nutzten das nicht (bis auf einen Test, der das alte Verhalten prüfte). Steht in CHANGELOG unter
„Behoben“.

## Nachtrag 2026-12-17 (S95): `connection` in `http.request`

- **Neue Wurzel `connection`** in Ausdrücken der Konfiguration von `http.request`, wenn dessen Connection vom Typ
  `m365` ist: `connection.site` ist die Site der Connection als Adresse relativ zu Graph
  (`sites/<host>:/<pfad>:`, wie für `transfer.*`), `connection.drive` ihre Bibliothek (`drives/<id>`; ohne
  `library` die Standardbibliothek `sites/…/drive`) bzw. das OneDrive von `user` (`users/<user>/drive`). Beispiel:
  `url: "{{ connection.site }}/drives"`. Entscheidung des Maintainers 2026-12-12: die vorhandene Ausdruckssprache statt
  eigener Platzhalter, keine dritte Syntax neben `${…}` und `{{ … }}`.
- **Wo:** nur in den Feldern von `http.request` außer `connection` selbst (`model.ConnectionRootTypes`); sonst meldet
  die Prüfung „unknown name connection; connection is only available in http.request with a connection of type
  m365, …“. Katalog (`runnel catalog --expressions`) und Vervollständigung im Editor kennen die Wurzel; in Pipelines
  bietet der Editor sie nicht an.
- **Auswertung:** Die Engine wertet `with.connection` zuerst aus (auch `{{ with.conn }}` in zusammengesetzten
  Bausteinen), löst die Connection auf und fragt die Action (`action.Definition.ConnectionValues`) nach den Werten.
  Nur verwendete Namen werden ermittelt: `connection.site` braucht keine Anfrage, `connection.drive` mit `library`
  sucht die Bibliothek einmal über Graph (Grenze `timeout` der Connection, Standard 15 s). Ohne Verwendung von
  `connection` wird nichts aufgelöst.
- **Fehler an der Zeile:** Fehlt der Teil in der Connection (`connection.site` ohne `site`, `connection.drive` ohne
  `site` und `user`) oder ist die Connection nicht vom Typ `m365`, meldet `validate` das bei fester Connection am Feld,
  sonst der Lauf vor der Anfrage.
- **Sicherheit:** keine neue Grenze; die Werte sind relative Pfade unter `graphUrl`, die Rechte der App bleiben die
  Grenze (ADR 0022, Nachtrag S94). Zusage nach ADR 0029.

## Nachtrag 2026-12-21 (S133a): `values` in `core.set`

- **Neue Wurzel `values`** nur im Wert (`value`) eines Eintrags von `with.values` der Action `core.set`: die Werte der
  Einträge **darüber**, nach Namen und mit ihrem Typ, z. B. `{{ addDays(values.from, 30) }}`. Sonst meldet die
  Prüfung „unknown name values; values is only available in the value of an entry of with.values of core.set“. Ein
  Verweis auf sich selbst oder einen Wert darunter ist ein Fehler an der Zeile (`values.until is not set yet; only
  values above it can be used`), ein unbekannter Name ebenso, mit Vorschlag bei Tippfehlern.
- **Auswertung durch die Action:** Felder mit der Option `expressions` im Schema einer Action (wie bei Transforms)
  wertet die Engine nicht vorab aus; sie gehen unverändert an die Action, die sie mit `ExecContext.Eval` auswertet –
  `${…}` und `{{ … }}` wie in jedem anderen Feld, mit den Werten der Action und zusätzlichen Wurzeln. So rechnet
  `core.set` die Werte der Reihe nach. Ein Wert, der genau ein Ausdruck ist, behält seinen Typ; dann wandelt
  `core.set` ihn nach den Regeln der Parameter um (ein Datum wird der Beginn des Tages in lokaler Zeit wie bei
  Parametern). Werte nach einem Fehler werden nicht ausgewertet.
- **Namen der Ergebnisse:** `results.<id>.output.<name>` einer `core.set` ohne `forEach` mit einem Namen, den sie nicht
  setzt, ist ein Fehler an der Zeile, mit Vorschlag. Mit `forEach` hat `output` die Form jeder Schleife (`items`).
- **Sicherheit:** keine neue Grenze; die Werte sind Ergebnisse wie die anderer Actions und werden im Log und in
  Fehlern maskiert. Zusage nach ADR 0029 (neue Action, neue Wurzel, additiv).

## Nachtrag 2026-12-30 (S157)

Zwei Funktionen lesen Teile eines Textes, additiv zur Zusage nach ADR 0029. Bisher ging das nur auf dem Umweg über
`replaceRegex` mit `$1` oder mit `core.script`:

- **`matchRegex(text, muster)`** liefert den ersten Treffer als Map: `match` (der ganze Treffer), `groups` (Liste der
  Gruppen, die erste ist `groups[0]`) und jede benannte Gruppe `(?P<name>…)` unter ihrem Namen. Ohne Treffer ist das
  Ergebnis `nil`, deshalb liest man es mit `?.`: `` {{ matchRegex(name, `^RE-(?P<nr>\d+)`)?.nr }} ``. Bei einer Gruppe
  ohne Namen gehört `?.` an beide Stellen: `?.groups?.[0]`.
- **`matchAllRegex(text, muster)`** liefert alle Treffer als Liste solcher Maps, ohne Treffer eine leere Liste. Bei mehr
  als 10.000 Treffern ist es ein Fehler, keine gekürzte Liste.
- **Nicht beteiligte Gruppen** sind `nil`, eine leere Gruppe ist ein leerer Text. Alle Werte sind Text; Zahlen liest
  man mit `int()` oder `parseNumber()`.
- **`match` und `groups` als Namen einer Gruppe** sind ein Fehler, sonst verdeckte die Gruppe das feste Feld.
- **Ohne Text oder Muster (`nil`)** gibt es keinen Treffer, wie beim Operator `matches`.
- **Muster** wie bei `replaceRegex`: RE2, höchstens 4.096 Zeichen, derselbe Zwischenspeicher, dieselben Meldungen.
- **Budget:** Je Treffer zählen 320 Bytes und 64 je Gruppe. Es werden nie mehr Treffer gesucht, als das Budget erlaubt;
  ein Muster mit tausend Gruppen endet so mit der Meldung des Budgets.
