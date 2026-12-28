# Einen neuen Transform entwickeln

Transforms sind die Bausteine von Pipelines: Sie lesen Datensätze (Records), verändern, filtern oder schreiben sie.
Diese Anleitung ergänzt [ACTIONS.md](ACTIONS.md) – Namensräume, Konfiguration (`with:`), Schema-Tags, Texte, Windows-
Besonderheiten und Dokumentation gelten genauso. Hier steht nur, was bei Transforms anders ist.

Beispiele: [`internal/transforms/core/`](../../internal/transforms/core/) – `generate.go` (Eingabe ohne eingehende Links),
`dummy.go` (reicht weiter), `log.go` (Konfiguration, Log); [`internal/transforms/csv/`](../../internal/transforms/csv/) –
Datei lesen und schreiben (Positionen in Fehlern, temporäre Datei, Kodierungen).

## 1. Aufbau

```
internal/transforms/<namensraum>/
  register.go          # eine Zeile je Transform
  <name>.go            # der Transform
  <name>_test.go       # seine Tests
```

- Eigene Registry, getrennt von den Actions ([ADR 0013](../adr/0013-typnamen-namensraeume.md)): derselbe Typname darf als
  Action und als Transform existieren (z. B. `core.log`). Ein neuer Namensraum wird in `internal/transforms/transforms.go`
  eingetragen.
- **Kategorie** (`transform.Category…`): `input`, `transform`, `flow`, `execution`, `combine`, `output`
  (KONZEPT Kap. 12.2).
- **Reichweite** (`Reach`, seit S117a1, ADR 0033) wie bei Actions: `core.*` sind `action.Inside`, alle anderen
  `action.Outside` (`internal/transforms/reach_test.go`). Liest eine Quelle eine Datei aus dem Feld `path`, setzt sie
  `FileSource: true`; ein Test kann dann nur den Pfad tauschen.
- **Namen der Parameter** nach [ADR 0025](../adr/0025-einheitliche-parameter.md), wie bei Actions; in Pipelines
  `maxRecords`, bei Dateien `fields[].from` (Lesen) und `fields[].as` (Schreiben), `fields[].format` als Runnel-Muster.
- **Konfiguration** wie bei Actions mit `transform.DecodeConfig` und Tags (`doc`, `schema`). Zahlenfelder als `int`
  anlegen: `DecodeConfig` nimmt eine Zahl, eine Zahl als Text und `${…}` an (nicht `{{ … }}`), andere Texte sind ein
  Fehler mit dem Namen des Felds ([ADR 0014, Nachtrag R5b2](../adr/0014-action-descriptor-schema.md)). Übrige Felder,
  die `${…}` enthalten dürfen, als `string` anlegen; die Engine schreibt eine Zahl in so einem Feld als Text, eine Zahl
  darin liest `transform.ParseWholeNumber` nach derselben Regel. `runnel validate` ruft `New` mit den Variablen, wie sie
  in der Datei stehen, der Lauf mit den aufgelösten: Werte mit `${…}` erst dann prüfen.
- **Für den Editor (E14):** Namen vorhandener Felder der eingehenden Datensätze mit `schema:"format=runnel-field"` (auch an
  Listen von Texten wie `groupBy`), Ziele von Daten-Links mit `format=runnel-target`, Felder der Nachschlagedaten auf dem Info-Link mit
  `format=runnel-info-field` (S23b2), Quellen eingehender Links mit `format=runnel-source` (S23c), Eigenschaften, die nur für einige
  Werte einer anderen gelten, mit `only=<feld>:<a>|<b>`. Namen neuer Felder, die der Transform anlegt oder umbenennt,
  mit `format=runnel-new-field` (S83). In Feldern mit `runnel-field`, `runnel-info-field` und `runnel-new-field`
  wertet die Engine `{{ … }}` vor `New` aus (mit `params`, `vars`, `env`; `runnel validate` prüft nur): Der Transform
  bekommt den fertigen Namen und wertet dort selbst nichts aus. Ein Feld, das einen Feldnamen bestimmt, braucht daher
  eines der drei Formate. Ein Text, dessen `{{ … }}` der Transform selbst auswertet (Bedingung, Wert, Pfad), braucht
  die Option `expressions` (`schema:"…,expressions"`, K22): Nur dort setzt die Engine Werte, die beim Start übergeben
  wurden, so ein, dass sie Text bleiben; ohne die Option könnte ein solcher Wert zum Ausdruck werden. Jeder Transform mit
  Konfiguration bekommt ein **`Example`** (die `with:`-Werte in YAML) für die Hilfe im Panel; der Vertragstest prüft,
  dass `New` es annimmt.

- **Ergebnis, Fehler und Grenzen** (`Reference`, seit E15b) wie bei Actions ([ACTIONS.md](ACTIONS.md#ergebnis-fehler-und-grenzen-reference-seit-e15b)),
  mit diesen Unterschieden:

  | Feld | Inhalt bei Transforms |
  |---|---|
  | `Outputs` | Felder, die der Transform hinzufügt oder ändert, mit einem Typ nach ADR 0007 (`string`, `int`, `decimal`, `float`, `bool`, `date`, `datetime`, `binary`, `json`) oder `any`, wenn er den Werten folgt. Steht der Name in der Konfiguration, wird deren Feld in spitzen Klammern genannt (`<name>`, `<fields[].name>`); der Vertragstest prüft, dass es das Feld gibt. Leer, wenn der Transform keine Felder setzt |
  | `Records` | **Pflicht:** welche Datensätze der Transform weitergibt und über welche Links (alle Daten-Links, Ziele wie `else` und `default`, eigene Eingaben ohne eingehende Links) |
  | `Errors` | **Pflicht:** was auf den Fehler-Link geht (die Felder `_error`, `_errorField` und `_errorTransform` nicht wiederholen) und was die Pipeline anhält, z. B. „A record whose condition cannot be evaluated goes to the error link; without one, the pipeline stops.“ |
  | `Limits` | Grenzen, auch was im Speicher gehalten wird (`core.sort`: alle Datensätze), mit Standardwerten |

  `Reference` ist ein eingebettetes Feld der Definition (`Reference: action.Reference{…}`), am Ende der Definition.

### Felder umbenennen oder abkündigen

Wie bei Actions ([ACTIONS.md](ACTIONS.md#felder-umbenennen-oder-abkündigen-deprecated-adr-0029)): `Deprecated` in
`transform.Definition` mit Einträgen vom Typ `action.Deprecated`. `Register` bildet das alte Feld vor `New` und vor
`DetectFields` auf das neue ab; `validate`, der Editor und `runnel run` warnen mit Position, beide Felder zusammen sind ein
Fehler, das Schema trägt `deprecated`.

## 2. Verarbeiten (`Process`)

```go
func (t *upper) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	for b := range in {                 // bis alle eingehenden Links beendet sind
		for _, r := range b {
			v, _ := r.Get(t.Field)
			r.Set(t.Field, strings.ToUpper(fmt.Sprint(v)))
			if err := out.Emit(r); err != nil {
				return err              // Pipeline abgebrochen
			}
		}
	}
	return nil
}
```

| Thema | Regel |
|---|---|
| Eingabe | `in` liefert Batches, bis alle eingehenden Links beendet sind; bei mehreren Links gemischt. Ein Transform ohne eingehende Links (Eingabe) bekommt einen geschlossenen Kanal und erzeugt Records selbst |
| Ausgabe | `out.Emit(r)` je Record; die Engine bündelt zu Batches und gibt jeden Record an alle ausgehenden Links (an jeden außer dem letzten als Kopie). **Mit `Emit` gibt der Transform den Record ab:** Der nächste Transform darf ihn sofort ändern. Danach also weder ändern noch lesen oder kopieren – eine Kopie, die man behalten will, vor `Emit` anlegen. `out.EmitTo(id, r)` gibt einen Record nur an den Daten-Link zu einem bestimmten Transform (Beispiel `switch.go`), `out.EmitToAll(ids, r)` an mehrere, jeder mit eigenem Record (Beispiel `filter.go`); die möglichen Ziele stehen in `Init` in `ic.Targets`. Test: `transformtest.RunRouted` |
| Reihenfolge | Records in der Reihenfolge weitergeben, in der sie ankommen – das ist Anwendern zugesagt ([Konzept](../KONZEPT.md)). Ordnet der Transform sie bewusst anders (z. B. `core.sort`), steht das in `Records` seiner Beschreibung |
| Backpressure | `Emit` blockiert, solange die folgenden Transforms beschäftigt sind – nichts selbst puffern, sonst steigt der Speicher |
| Abbruch | `Emit` gibt bei Abbruch einen Fehler zurück: sofort zurückgeben. Bei langen Schritten ohne `Emit` (z. B. Datei öffnen) `ctx` weitergeben |
| Fehler | Ein Fehler, den `Process` zurückgibt, hält die ganze Pipeline an. Kann ein **einzelner Record** nicht verarbeitet werden (Wert passt nicht), `out.Fail(r, feld, err)` aufrufen: mit Fehler-Link geht der Record dorthin (mit `_error`, `_errorField`, `_errorTransform`), sonst gibt `Fail` den Fehler zurück – ihn zurückgeben. Den eingehenden Record unverändert übergeben, dazu `RecordErrors: true` in der Definition. Eingänge einzeln lesen (S23c): `NamedInputs: true`, dann liefert `out.Input(from)` die Batches des Links von `from`, das `in` von `Process` bleibt leer; im `Init` stehen die Schemas in `ic.Inputs`; testen mit `transformtest.RunWithInputs`. Nachschlagedaten über einen Info-Link (S23b1): `InfoInput: true` in der Definition, dann liefert `out.Info()` die Batches und die ID der Quelle; vor den Daten-Links bis zum Ende lesen, im `Init` mit `ic.Info`/`ic.UseInfo` prüfen, testen mit `transformtest.RunWithInfo`. Ob ein Fehler-Link da ist, sagt `out.HasErrorLinks()` (z. B. für `db.table-output`: ohne Link die ganze Transaktion abbrechen, mit Link einzeln wiederholen). Test: `transformtest.RunWithErrorLink`. Meldungen wie bei Actions |
| Frühes Ende | Ein Transform darf aufhören, bevor `in` leer ist; die Engine verwirft den Rest |
| Records | geordnete Felder (`internal/record`): `Get`, `Set`, `Delete`, `Clone`; Namen mit `_` sind für Metadaten reserviert ([ADR 0007](../adr/0007-typsystem-pipelines.md)). Werte in der Go-Darstellung ihres Typs: `string`, `int64`, `decimal.Decimal`, `float64`, `bool`, `record.Date`, `time.Time`, `[]byte`, `map[string]any`/`[]any`; fremde Werte mit `record.Normalize` umwandeln |
| Log | `out.Logf`: `Info` für Ergebnisse, `Debug` für Details; bei großen Datenmengen nie je Record auf `Info`. Ein Eingabe-Transform zählt mit `transform.ReadCount` (`Next` je Record, `Fail` statt `out.Fail`) und meldet am Ende mit `Log` wie alle anderen „read N rows from …, M with errors“; Einzahl und Mehrzahl mit `transform.Plural` |
| Zustand | Ein Transform-Objekt läuft in genau einer Goroutine; Zustand im Objekt ist erlaubt, globaler nicht |
| HTTP-Aufrufer | `out.HasCaller()` meldet, ob ein Aufrufer eines HTTP-Triggers wartet; `out.Respond(resp)` antwortet ihm (erste Antwort gilt, `resp.Fallback` nur ohne andere Antwort). Beispiel `internal/transforms/http/response.go` (S38c) |
| Connections | Ein Feld mit `schema:"connection=sqlite"` nennt eine Connection; `out.Connection(ctx, name)` liefert sie mit aufgelösten Variablen und Secrets (nie ausgeben). SQL-Felder mit `format=runnel-sql` kommen unverändert an, Werte als `@name` mit `params` (`sqldb.Args`). Beispiel `internal/transforms/db/tableinput.go` (S20b). Datenbanken liest ein Baustein über `sqldb.Query` und schreibt über `sqldb.Target`, nicht selbst mit `database/sql`. |
| Aufrufer | `out.Rows()` liefert die Datensätze, die ein Workflow mitgegeben hat (`records` an `core.run-pipeline`); `out.AddResult(r)` gibt einen Datensatz an ihn zurück (`output.records`). Läuft die Pipeline als Mapping (ADR 0021), liefert `out.Stream()` statt der Liste einen Strom und `AddResult` gibt den Datensatz an den Transform weiter; im `Init` steht das Schema des Aufrufers in `ic.Caller`. Beispiele `fromresult.go`, `toresult.go`; ein Transform, der selbst eine Pipeline ausführt, bereitet sie im `Init` mit `ic.Mappings` vor (`runpipeline.go`) |
| Leistung | Was je Record läuft, zählt bei Millionen Records. Neue Records mit bekannter Feldzahl mit `record.Make(n)` anlegen; stehen die Namen fest und sind eindeutig (z. B. Spalten einer Datei), die Felder sammeln und mit `record.FromFields` übernehmen – `Set` sucht bei jedem Feld nach dem Namen. Haben die Records meist dieselben Felder in derselben Reihenfolge, liest `r.GetAt(i, name)` zuerst an Position `i` (Beispiel `csv/output.go`). Nachschlagen (Codecs, Indizes) einmal vor der Schleife, nicht je Record |
| Kopien | Mit `Parallel: true` in der Definition darf der Transform mit `copies: n` laufen: die Engine erzeugt n Objekte (je `New` und `Init`), die sich die Eingabe teilen. Nur setzen, wenn jeder Record für sich verarbeitet wird und nichts doppelt gelesen oder geschrieben wird (nicht bei Ein- und Ausgaben) |
| Felder ermitteln | Ein Eingabe-Transform, dessen Felder aus der Eingabe kommen, setzt `DetectFields` in der Definition (S46): Die Funktion bekommt die Konfiguration mit aufgelösten Variablen und ein Limit an Zeilen und gibt eine `transform.Detection` zurück – je Feld Name, Typvorschlag über `format.Propose` (nur wenn jeder Wert passt), die ersten Werte und eine Begründung. Vorhandene `fields:` gleicht `transform.MergeFields` ab. Der Editor zeigt dann „Detect fields…“. Tests mit Beispieldateien und ein `Fuzz…`-Ziel wie bei `csv.input` (`detect.go`) |

## 3. Schema (`Init`)

```go
// Init meldet das Schema der ausgegebenen Records und die gelesenen Felder (ADR 0007).
func (t *upper) Init(ic *transform.InitContext) (record.Schema, error) {
	ic.Use(t.Field, "field")            // Pfad innerhalb von with: – für Datei, Zeile, Spalte
	return ic.In.With(t.Field, record.String), nil
}
```

- `ic.In` ist das Schema der eingehenden Records (bei mehreren Links gemischt; leer und geschlossen ohne Eingang).
- Jedes Feld, das der Transform liest, mit `ic.Use` melden: fehlt es im geschlossenen Schema, ist es ein Fehler, im
  offenen eine Warnung – jeweils mit „did you mean …?“. Ist im offenen Schema nichts bekannt, wird nichts gemeldet.
- Das Ergebnis beschreibt die Ausgabe: **geschlossen**, wenn alle Felder bekannt sind (z. B. Eingaben mit Felddefinition,
  `core.generate-rows`), **offen**, wenn weitere vorkommen können. Transforms, die nur weiterreichen, geben `ic.In` zurück.
- Ohne `Init` gilt die Ausgabe als offen und unbekannt – für neue Transforms nur, wenn sich wirklich nichts ableiten lässt.
- Ausdrücke je Datensatz (z. B. eine Bedingung) mit `transform.CompileExpression` in `New` übersetzen, die Felder aus
  `expr.Fields()` mit `ic.Use` melden und in `Process` mit `expr.Bool(out, r)` auswerten (Beispiel `filter.go`); die
  Werte des Laufs (`params` …) liefert `out.Values()`. In Tests: `transformtest.RunWithValues`. Ein `Expression` hält
  seinen Kontext zwischen den Records und übergibt nur die Felder, die der Ausdruck nennt; es gehört deshalb genau einem
  Transform-Objekt (in `New` anlegen, nicht teilen).
- Konstante Werte aus der Konfiguration mit `record.Normalize` umwandeln (`transform.DecodeConfig` liefert Zahlen als
  `json.Number`).

## 4. Tests

```go
func TestUpper(t *testing.T) {
	tr := transformtest.New(t, upperDefinition, map[string]any{"field": "name"})
	out, logs, err := transformtest.Run(context.Background(), tr, record.New(record.Field{Name: "name", Value: "ada"}))
	…
}
```

- **`transformtest.Run`** gibt Records in einen Transform und liefert die ausgegebenen Records, Log und Fehler.
- **Vertragstest** (`internal/transforms/transforms_test.go`) läuft für jeden Transform: Kategorie, Texte, Beschreibungen
  aller Felder, unbekannte Felder werden abgelehnt, Beispielkonfiguration aus dem Schema wird angenommen, Abbruch.
  Felder, die sich gegenseitig ausschließen (z. B. `script` und `file` von `core.script`), stehen in `leaveOut`.
- Zusammenspiel mehrerer Transforms über die Engine: Tests in `internal/engine/pipeline`, Beispiele unter `examples/`.
- Golden-Dateien des Katalogs mit `go test ./internal/cli -update` neu erzeugen und den Diff prüfen.

## 5. Checkliste für den PR

- [ ] Eine Datei je Transform, Eintrag in `register.go`, Kategorie, Label, Beschreibung, `doc` für jedes Feld
- [ ] Namen der Parameter nach ADR 0025 (gleiche Sache, gleicher Name); umbenannte Felder über `Deprecated` (ADR 0029)
- [ ] Feldnamen mit `format=runnel-field`, Link-Ziele mit `format=runnel-target`; ein `Example`
- [ ] `Reference`: `Outputs` (gesetzte Felder), `Records`, `Errors`, `Limits` – am Code geprüft
- [ ] Werte mit Variablen werden in `Process` geprüft; `Emit`-Fehler werden zurückgegeben
- [ ] `Init` meldet das Ausgabeschema und alle gelesenen Felder (`ic.Use`), mit Tests
- [ ] Tests mit `transformtest`, Vertragstest grün, Katalog-Goldens geprüft
- [ ] KONZEPT Kap. 12.2 aktualisiert, Issue mit `Closes #…` verknüpft, ggf. Beispiel unter `examples/`
