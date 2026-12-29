# Release vorbereiten

Ergänzt [README – Releases](../../README.md#releases) (Workflow, Tag, Archive) um die Schritte, die vor dem Tag im
Repository geschehen. Grundlage: [ADR 0029](../adr/0029-stabilitaet-versionen.md).

## 1. Changelog

In [CHANGELOG.md](../../CHANGELOG.md) wird „Unveröffentlicht“ zur neuen Version (`## v1.2.0 – 2027-03-01`), darüber
kommt ein leerer Abschnitt „Unveröffentlicht“. „Bruch“ gibt es nur in einer Major-Version.

**Für Anwender schreiben:** Ein Eintrag beginnt mit dem, was Anwender davon haben oder tun müssen, in ihren Worten;
Schrittnummern, ADRs und Issues stehen höchstens am Ende in Klammern.

**Major-Version:** Eine Major-Version (`v1.0.0`, `v2.0.0` …) beginnt mit dem Abschnitt „Überblick“ vor „Neu“: was
Runnel kann (nach Themen, ohne Schrittnummern), was die Version zusagt ([ADR 0029](../adr/0029-stabilitaet-versionen.md)),
erste Schritte und der Umstieg (bei 1.0 von den Vorabversionen, danach von der vorigen Major-Version). Die Abschnitte der Vorabversionen
bleiben darunter unverändert. Der Überblick entsteht vor dem Release unter „Unveröffentlicht“; beim Release ersetzt er
auf GitHub den erzeugten Text des Releases (von Hand, *Edit release*), weil `--generate-notes` nur die Titel der PRs
auflistet.

## 2. Basis des Vertragstests

Die JSON-Ausgaben, die ADR 0029 zusagt, dürfen in 1.x nur wachsen. `TestContractGoldens` in
`internal/cli/contract_test.go` vergleicht dafür die aktuellen Golden-Dateien mit ihrem Stand beim letzten Release-Tag
in `internal/cli/testdata/contract/`:

| Basis | Ausgabe |
|---|---|
| `catalog.golden.json` | `runnel catalog --json` (wie `runnel-catalog.json` im Release und `GET /api/v1/catalog`) |
| `catalog-expressions.golden.json` | `runnel catalog --expressions --json` (wie `runnel-expressions.json`) |
| `schema-project.golden.json`, `schema-environment.golden.json`, `schema-trigger.golden.json`, `schema-connection.golden.json`, `schema-plugin.golden.json`, `schema-test.golden.json` | `runnel schema <art>` |
| `cli-run.golden.json`, `cli-run-not-started.golden.json` | `runnel run --json` (Lauf beendet bzw. nicht gestartet) |
| `cli-runs.golden.json`, `cli-runs-detail.golden.json` | `runnel runs --json` und `runnel runs --json <id>` |
| `cli-state.golden.json`, `cli-state-get.golden.json` | `runnel state list --json`, `runnel state get --json` (seit 1.2) |
| `cli-health.golden.json` | `runnel health --json` (wie `GET /api/v1/health`) |
| `cli-version.golden.json` | `runnel version --json` |
| `cli-service-install.golden.json`, `cli-service-status.golden.json` | `runnel service install --json`, `runnel service status --json` |
| `cli-secret-copy.golden.json` | `runnel secret copy --json` |
| `cli-plugins.golden.json`, `cli-test.golden.json` | `runnel plugins --json`, `runnel test --json` (seit 1.1) |

Die Dateien `cli-*` erzeugt `TestCLIOutputGoldens` (`internal/cli/contract_cli_test.go`) aus den Typen, die die
Befehle ausgeben, mit einem Beispielwert in jedem Feld; `TestCLIOutputGoldensComplete` meldet ein neues Feld ohne Wert.

Der Test meldet mit JSON-Pfad, wenn gegenüber der Basis
- ein Schlüssel fehlt (z. B. ein Feld, eine Action, eine Funktion, ein Standardwert),
- ein Wert einen anderen JSON-Typ hat,
- ein `type` oder `default` einen anderen Wert hat,
- ein Wert aus `enum` oder `x-runnel-connection` fehlt,
- ein Feld neu in `required` steht.

Bei den Ausgaben der CLI (`cli-*`) zählen nur Schlüssel und JSON-Typen: Die Werte sind Beispiele, und neue Werte
regelt der Nachtrag „Unbekannte Werte in Ausgaben“ von ADR 0029.

Neue Schlüssel, Typen, Felder und Werte sind erlaubt, ebenso geänderte Texte. Frei sind auch `example`, `examples`,
`limits`, `x-runnel-only` und `x-runnel-group` (Hilfe und Anzeige im Editor). Listen von Objekten werden nach `name`
bzw. `type` verglichen, nicht nach ihrer Reihenfolge.

**Wann die Basis sich ändert:** nur beim Release, im Commit, der den Changelog abschließt, und erst nachdem
`make test` mit der alten Basis grün war:

```bash
cp internal/cli/testdata/catalog.golden.json internal/cli/testdata/catalog-expressions.golden.json \
   internal/cli/testdata/schema-*.golden.json internal/cli/testdata/cli-*.golden.json internal/cli/testdata/contract/
```

`go test ./internal/cli -update` ändert die Basis nicht. Ein PR, der den Test rot macht, bricht eine Zusage: Das Feld
bleibt und wird abgekündigt ([ACTIONS.md](ACTIONS.md#felder-umbenennen-oder-abkündigen-deprecated-adr-0029)), oder der
Bruch wartet auf die nächste Major-Version.

**Vor `v1.0.0`** galt die Basis vom Stand der Einführung (R4); mit `v0.1.0-alpha.13`, dem Test-Release vor dem
Release Candidate, wurde sie erneuert (Entscheidung des Maintainers vom 2026-11-27), damit der Test gegen den Stand
prüft, der unter Windows getestet wird. Jeder weitere Release Candidate erneuert sie wie ein Release. Ein bewusster Bruch vor 1.0 (z. B. aus der Durchsicht der
Namen, R5) ändert die Basis im selben PR; der PR-Text nennt das unter „Golden-Dateien“ und „Stabilität (ADR 0029)“.

### Transkripte des Plugin-Protokolls

`internal/plugin/testdata/protocol/` hält das Protokoll von 1.0 fest (`TestTranscripts`, [PLUGINS.md](PLUGINS.md#transkripte-des-protokolls)).
Ein Release ändert die Transkripte nicht; neue kommen nur mit einer neuen Version des Protokolls. Ändert sich bis
`v1.0.0` noch etwas am Protokoll, erneuert der Release von 1.0 sie und gibt die Kopien an die SDKs weiter.

### Beispiele von 1.0

Die Beispiele aus `v1.0.0` müssen mit jeder 1.x durch `validate` gehen und gleich laufen (ADR 0029, Abschnitt 7).
Dafür liegt in `internal/cli/testdata/contract/v1/` eine feste Kopie von `examples/` mit zwei Ergebnissen:

| Datei | Prüft |
|---|---|
| `validate.golden` | `TestContractExamplesValidate`: `runnel validate examples` meldet kein neues Problem; dieselben Fehler bleiben an derselben Stelle (`examples/broken` hat sie mit Absicht), neu erlaubt ist nur eine Warnung zu Abgekündigtem. Die Texte dürfen sich ändern. |
| `runs.golden.json` | `TestContractExamplesRun`: Die Workflows und Pipelines aus `hello`, `expressions`, `files`, `sub-workflows`, `database` und `pipelines` laufen in fester Reihenfolge mit demselben Status und denselben Outputs und legen dieselben Dateien an. Ordner der Kopie, Datum und Dauer in Millisekunden sind ersetzt (`<examples>`, `<date>`, `<n> ms`); `powershell` und `program` hängen vom Betriebssystem ab und laufen nicht mit. |

Die Kopie ist der Stand von `v1.0.0-rc.2`; ändert sich `examples/` bis `v1.0.0` noch, erneuert der Release von 1.0
sie (Ordner löschen, `git archive HEAD examples | tar -x -C internal/cli/testdata/contract/v1/`, dann beide
Ergebnisse neu erzeugen). Danach ändert sie sich erst mit der nächsten Major-Version, die eine neue Kopie
(`v2/`) anlegt. Die Ergebnisse erzeugt `go test ./internal/cli -run TestContractExamples`, wenn die Datei fehlt
(der Test schlägt dann einmal fehl und bittet um Durchsicht); `-update` ändert sie nicht. Ein roter Test heißt: Ein
Beispiel von 1.0 läuft anders – das ist ein Bruch, auch wenn sich das Beispiel unter `examples/` inzwischen geändert hat.

## 3. Patch-Release

Ein Patch (`v1.<n>.1`, `v1.<n>.2` …) enthält nach [ADR 0029](../adr/0029-stabilitaet-versionen.md) nur
Fehlerbehebungen. Sobald der erste Schritt der nächsten Minor-Version auf `main` liegt, kommt er deshalb nicht mehr von
`main`.

**Regel:** Fehler werden normalerweise mit der nächsten Minor-Version ausgeliefert. Ein Branch `release/1.<n>` ab dem
Tag `v1.<n>.0` entsteht **nur bei Bedarf**: wenn ein Fix nicht bis zur nächsten Minor-Version warten kann (Sicherheit,
Datenverlust, Absturz ohne Umgehung). Die Entscheidung trifft der Maintainer im Issue des Fehlers.

**Ablauf:**

1. Branch anlegen, falls es ihn noch nicht gibt:

   ```bash
   git switch -c release/1.0 v1.0.0
   ```

   ```bash
   git push -u origin release/1.0
   ```

2. Der Fix kommt wie jeder andere als PR auf `main` (Art `Fix`, mit Test). Sein Eintrag im Changelog steht unter
   „Unveröffentlicht“ → „Behoben“ mit dem Hinweis auf den Patch, z. B. „… (auch in v1.0.1)“.
3. Danach ein zweiter PR auf `release/1.<n>` mit dem Cherry-Pick (`git cherry-pick -x <commit>`), Titel
   `Fix (1.0): …`. Lässt sich der Fix nicht ohne neues Feld oder neues Verhalten übertragen, ist er kein Patch und
   wartet auf die Minor-Version.
4. Im Branch wird der Changelog wie in Abschnitt 1 abgeschlossen, mit der Patch-Version (`## v1.0.1 – 2027-02-03`)
   und nur dem Abschnitt „Behoben“.
5. Tag auf den Stand des Branches, wie unter [README – Release erstellen](../../README.md#release-erstellen) „Per
   Tag“. Der Release-Workflow startet bei jedem Tag `v*`, egal auf welchem Branch; der Start über *Run workflow*
   erlaubt dagegen nur `main`.

**Basis des Vertragstests:** Ein Patch fügt nichts hinzu; die Basis in `internal/cli/testdata/contract/` bleibt im
Branch die des Minor-Tags, und der Patch erneuert sie nicht. Die Transkripte und die Beispiele von 1.0 bleiben ohnehin
gleich.

**Workflows:** Die CI läuft für PRs auf jeden Branch, also auch auf `release/*`, aber nicht für Pushes dorthin. Eine
CI für Pushes auf `release/*` und eine Prüfung im Release-Workflow, dass die Version eine Patch-Version des Branches
ist, kommen erst mit dem ersten Patch oder vorher auf Wunsch des Maintainers (#619).
