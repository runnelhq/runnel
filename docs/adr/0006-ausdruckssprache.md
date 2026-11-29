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
| `record` | Aktueller Datensatz | Pipeline |
| `vars` | Alle aufgelösten Variablen (`vars.INBOX`) | überall |
| `params` | Parameter des Workflows/der Pipeline | überall |
| `env` | Umgebungsvariablen des Systems | überall |
| `run` | Run-Infos: `id`, `startedAt`, `trigger`, `environment`, `lastError` | überall |
| `result` | Ergebnis der vorherigen Action (`success`, `rows`, `files`, `exitCode`, `output`) | Workflow |
| `results` | Ergebnisse aller bisherigen Actions nach ID (`results["load"].rows`) | Workflow |

**Secrets sind in Ausdrücken nicht zugreifbar** – nur über `${secret:name}` in Eigenschaftsfeldern, damit sie nicht
versehentlich in Logs, Feldwerten oder Vorschauen landen.

### Funktionsbibliothek

Zusätzlich zu den eingebauten Operatoren und Funktionen von `expr` (`upper`, `lower`, `trim`, `split`, `replace`,
`len`, `int`, `float`, `string`, `toJSON`, `fromJSON`, `??`, `in`, `matches`, `map`/`filter`/`any`/`all` für Listen …;
seit R5a nur die dokumentierten, siehe [Nachtrag, Funktionsumfang](#funktionsumfang)):

| Bereich | Funktionen |
|---|---|
| Datum/Zeit | `now()`, `today()`, `addDays(d, n)`, `addHours(d, n)`, `addMonths(d, n)`, `formatDate(d, "yyyy-MM-dd")`, `parseDate(s, "dd.MM.yyyy")`, `dayOfWeek(d)`, `diffDays(a, b)` |
| Text | `padLeft(s, n, "0")`, `padRight`, `substr(s, start, len)`, `left`, `right`, `normalize` (Umlaute/Leerzeichen), `concat(trenner, a, b, …)` (seit S16e), `replaceRegex(s, muster, neu)` (seit S69) |
| Zahlen | `round(x, stellen)`, `decimal(s)`, `formatNumber(x, "#.##0,00")`, `parseNumber(s, "de-DE")` |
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
(S64, S65), 2026-11-24 (S69), 2026-11-26 (R5a) und 2026-11-29 (E25a und zwei Fixes zu Grenzen); der Schritt steht je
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
  später additiv. `concat` ist die Funktion der Bibliothek (Trenner vorne), nicht die von expr-lang.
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
- **Teile für Felder** (E25a; `TryParts` in `internal/expr/try.go`): zusätzlich zu den Teilen einer Bedingung (E23d1)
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
    Auswertungen zugleich (`429`), Zeitgrenze 1 s, Ergebnis höchstens 64 KB (gekürzt), höchstens 10 Teile. expr-lang
    lässt sich nicht abbrechen: Nach der Zeitgrenze antwortet der Server mit einem Fehler, die Auswertung belegt ihren
    Platz aber, bis sie endet – so laufen nie mehr als zwei.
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
  - **Verworfen:** ein eigener Operator (expr-lang erlaubt Überladen nur für bestimmte Typen, nicht für `string`);
    ein Budget je Auswertung über alle Texte (expr-lang gibt eigenen Funktionen keinen Zugriff auf die laufende
    Auswertung, und `env` ist das gemeinsame Objekt des Aufrufers).
  - **Kosten:** `+` auf Texten bekannten Typs ist ein Funktionsaufruf (rund +60 ns und eine Allokation je
    Auswertung); `+` auf Feldern war es schon.
  - **Noch offen:** Die Grenze gilt für jeden Text einzeln; viele Texte bis 16 MiB in einer Liste
    (`map(1..1000, s + s)`) begrenzt nur das Speicherbudget der Listen.
