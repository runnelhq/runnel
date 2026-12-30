# ADR 0036: Zustand zwischen Läufen

- **Status:** Angenommen
- **Datum:** 2026-12-25
- **Bezug:** [ADR 0005 – Mehrbenutzerbetrieb](0005-mehrbenutzerbetrieb.md), [ADR 0013 – Typnamen](0013-typnamen-namensraeume.md),
  [ADR 0017 – Sub-Workflows](0017-sub-workflows.md), [ADR 0022 – Connections und Secrets](0022-connections-secrets.md),
  [ADR 0026 – Run-Historie](0026-run-historie.md), [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0031 – Environment des Servers](0031-environment-des-servers.md), [ADR 0033 – Tests](0033-tests-workflows-pipelines.md),
  [ADR 0034 – Zusammengesetzte Bausteine](0034-zusammengesetzte-bausteine.md); Issues #579 (S104), #475 (S29), #490 (S37), #570 (S97)

## Kontext

Viele Abläufe müssen sich etwas bis zum nächsten Lauf merken: bis zu welchem Zeitpunkt Zeilen geladen sind, welche ID
zuletzt verarbeitet wurde, ob ein Laufwerk beim letzten Mal schon voll war. Heute legt man den Wert selbst in einer
Tabelle oder Datei ab. Das braucht zusätzliche Schritte, und ein Fehler darin fällt spät auf: Rückt der Wert vor,
obwohl das Laden scheiterte, fehlen Daten, ohne dass es jemand merkt.

Gesucht ist ein kleiner Speicher für solche Werte. Wichtigste Eigenschaft: **Ein gescheiterter Lauf darf wiederholte,
aber nie fehlende Daten zur Folge haben.**

Drei Formen kommen in Frage:

| Variante | Vorteil | Nachteil |
|---|---|---|
| **A: zwei Actions** (lesen, setzen) | auf dem Canvas sichtbar; Katalog, Hilfe, Mocks in Tests und Schrittdaten gelten sofort; nur additiv | zwei Schritte mehr im Workflow |
| B: Block `state:` im Workflow, Outputs kommen beim nächsten Lauf als Parameter zurück | wenig zu schreiben | neues Feld im Format und eigene Oberfläche; auf dem Canvas unsichtbar; mehrere Werte (z. B. je Tabelle in `forEach`) gehen schlecht |
| C: Wurzel `state.<name>` in Ausdrücken, Setzen mit einer Action | kurz beim Lesen | Lesen an beliebiger Stelle, auch in Pipelines und Bedingungen; in Tests schwer zu ersetzen; Standardwert und Typ je Stelle |

Gewählt ist **A**.

## Entscheidung

### 1. Actions `core.get-state` und `core.set-state`

```yaml
actions:
  - id: start
    type: core.start
  - id: since                     # bis wohin beim letzten Mal geladen wurde
    type: core.get-state
    with:
      key: orders.changed
      type: datetime
      default: "2020-01-01T00:00:00Z"
  - id: until                     # obere Grenze vor dem Laden festlegen
    type: db.query
    with:
      connection: erp
      sql: SELECT COALESCE(MAX(changed), CAST(@since AS datetime2)) FROM orders
      params: { since: "{{ results.since.output.value }}" }
  - id: load                      # WHERE changed > @since AND changed <= @until, Ziel mit db.upsert
    type: core.run-pipeline
    with:
      pipeline: load-orders
      params:
        SINCE: "{{ results.since.output.value }}"
        UNTIL: "{{ results.until.output.value }}"
  - id: remember
    type: core.set-state
    with:
      key: orders.changed
      value: "{{ results.until.output.value }}"
links:
  - { from: start, to: since }
  - { from: since, to: until }
  - { from: until, to: load }
  - { from: load, to: remember }
```

- **`core.get-state`:** `key` (Pflicht), `type` (wie bei `core.set`, Standard `string`), `default`. Output: `value`,
  `found` (ob es einen gespeicherten Wert gibt), `updated` (Zeitpunkt der letzten Änderung). Ohne gespeicherten Wert ist
  `value` der `default`, ohne `default` leer (`null`). Passt ein gespeicherter Wert nicht zum Typ, scheitert die Action.
- **`core.set-state`:** `key` und `value` (beide Pflicht). Zeitpunkte und Dezimalzahlen werden ohne Verlust gespeichert,
  Listen und Objekte als JSON. Ist `value` leer (`null`), scheitert die Action: Ein still gelöschter Stand hieße, alles neu
  zu laden. Entfernt wird ein Schlüssel nur mit `runnel state delete`.
- **Namensraum `core`,** nicht `state`: `state` ist nicht reserviert. Ein Plugin darf ihn seit 1.0 nutzen; ihn
  nachträglich zu belegen wäre ein Bruch (ADR 0029).
- Nur **Actions**. Pipelines bekommen den Wert als Parameter; so liest und setzt ihn genau eine Stelle.
- **Zusammengesetzte Actions** des Projekts dürfen beide nutzen, die eines Plugins nicht: Ein Plugin kennt die Schlüssel
  des Projekts nicht (ADR 0034).

### 2. Schlüssel gelten für das Projekt und das Environment

- Ein Schlüssel gilt **im ganzen Projekt**, nicht je Workflow. So bleibt der Stand beim Umbenennen eines Workflows
  erhalten, und mehrere Workflows können ihn nutzen. Empfohlen sind Namen mit Bereich, z. B. `orders.changed`.
- Je **Environment** gibt es einen eigenen Stand; ein Lauf in `test` ändert den Stand von `prod` nicht. Läufe ohne
  Environment haben einen eigenen.
- Erlaubt sind Buchstaben, Ziffern, `.`, `_` und `-`, höchstens 200 Zeichen. `key` darf Ausdrücke enthalten, z. B.
  `load.{{ row.table }}` in `forEach`.
- `runnel validate` **warnt**, wenn mehrere Workflows denselben festen Schlüssel setzen.

### 3. Ein neuer Wert gilt erst, wenn der ganze Lauf erfolgreich endet

- `core.set-state` merkt den Wert vor. Gespeichert wird **einmal, am Ende des äußeren Laufs**, alle Werte zusammen in
  einer Transaktion. Endet der Lauf mit `failed` oder `cancelled`, durch ein Zeitlimit oder einen Absturz, bleibt der
  alte Stand.
- **Aufgerufene Workflows** gehören zum äußeren Lauf (ADR 0017): Auch ihre Werte gelten erst an dessen Ende. Scheitert
  ein Aufruf und läuft der äußere Workflow weiter (Fehler-Link, `continueOnError`), entfallen die Werte dieses Aufrufs.
- **Im selben Lauf** liest `core.get-state` einen vorgemerkten Wert.
- **Lässt sich der Stand nicht speichern** (z. B. Platte voll), endet der Lauf mit `failed`. Das unterscheidet ihn von
  der Historie, die keinen Lauf stoppt: Ein still verlorener Stand fiele nicht auf.
- Gespeichert wird, **bevor** `after`-Trigger (ADR 0035) starten.
- **Folge:** Stürzt Runnel zwischen dem Schreiben ins Ziel und dem Speichern ab, lädt der nächste Lauf dieselben Daten
  noch einmal („mindestens einmal“). Die Doku empfiehlt dafür `db.upsert`.
- **Grenze der Quelle:** Zeilen, die erst später sichtbar werden (offene Transaktion, gleicher Zeitstempel, abweichende
  Uhr), kann eine Zeitgrenze überspringen. Das kann Runnel nicht erkennen. Die Doku empfiehlt eine Überlappung, z. B.
  `{{ addHours(results.since.output.value, -1) }}` mit `db.upsert`, oder eine fortlaufende Nummer.
- **Grenze:** Ein Lauf mit behandeltem Fehler gilt als erfolgreich. `core.set-state` gehört deshalb hinter den letzten
  Schritt, der gelungen sein muss; das steht in der Hilfe der Action.

### 4. Gleichzeitige Läufe: Vergleich statt Sperre

- Hat ein Lauf einen Schlüssel **gelesen und gesetzt**, vergleicht Runnel beim Speichern: Hat ihn inzwischen ein anderer
  Lauf geändert, endet der Lauf mit `failed` und nennt Schlüssel und Lauf-ID des anderen. Nichts wird gespeichert.
- Hat der Lauf den Schlüssel **nur gesetzt**, gilt der zuletzt gespeicherte Wert.
- Keine Sperre: Sie hielte Läufe an, müsste nach Abstürzen aufgeräumt werden und könnte sich mit anderen verklemmen. Den
  üblichen Fall verhindert schon `overlap: skip`, der Standard der Trigger.

### 5. Welche Läufe speichern

| Start | liest | speichert |
|---|---|---|
| Trigger, Dienst, Fehler-Workflow | ja | ja |
| `runnel run` | ja | ja; `--no-state` schaltet es ab |
| Editor („Run“, `POST /runs`) | ja | **nein**, außer es ist für den Lauf eingeschaltet |
| Tests (`runnel test`, Editor) | leerer Stand | nein; Werte nur innerhalb des Tests |

- `runnel run` speichert, weil es auch in der Aufgabenplanung und in Skripten läuft. Würde es das nicht tun, lüde ein
  geplanter Lauf jedes Mal alles neu.
- Im **Editor** probiert man aus. Ein Probelauf soll den Stand der Produktion nicht vorrücken. Das Log sagt es:
  `state "orders.changed" not saved: run from the editor`. Der Schalter kommt mit dem Mockup
  (siehe [Nachtrag](#nachtrag-2026-12-29-s104c1)).
- In **Tests** wirken beide Actions nicht nach außen (kein `external`, ADR 0033) und brauchen keinen Ersatz; mit `mocks`
  gibt man einen Ausgangswert vor.
- Läufe **ohne Projekt** haben keinen Zustand; beide Actions scheitern dort mit einer klaren Meldung.

### 6. Eigene Datei `state.db`

- Gespeichert wird in **`state.db`** (SQLite, wie die Historie ohne neue Abhängigkeit) im Ordner des Projekts neben
  `runs.db`: `%ProgramData%\runnel\history\<projekt>-<hash>\` beim Dienst, sonst im Ordner des Benutzers; `--history-dir`
  gilt für beide. Sie entsteht erst beim ersten gespeicherten Wert.
- **Nicht in `runs.db`:** Die Historie darf man löschen, sie wird bereinigt, und ihr Ausfall stoppt keinen Lauf. Der
  Zustand muss das Gegenteil leisten. Eine neue Tabelle würde dort außerdem die Version erhöhen und Runnel 1.0 aus der
  Historie aussperren.
- **Nicht im Projektordner:** Er gehört in Git und liegt oft auf einem Netzlaufwerk.
- Je Schlüssel: Environment, Wert, Typ, Zeitpunkt, Lauf-ID und Datei des Workflows. Einen Verlauf gibt es nicht.
- **Grenzen:** 64 KB je Wert, 10.000 Schlüssel je Projekt und Environment. Darüber scheitert `core.set-state`. Der Speicher
  ist für Merker da, nicht für Datensätze.
- **Bekannte Folgen des Ordners:** Dienst und Benutzer haben getrennte Stände. Ein verschobenes oder auf einen anderen
  Rechner kopiertes Projekt beginnt ohne Stand; er wird mit den Befehlen aus Abschnitt 7 übertragen.

### 7. Ansehen, ändern, zurücksetzen

- **CLI:** `runnel state list`, `get <key>`, `set <key> <wert> [--type …]` und `delete <key>`, mit `--environment`, `--json`
  und `--history-dir` wie bei `runnel runs`. `runnel state export` und `import` (JSON) übertragen den Stand.
- Eine Änderung von Hand zählt für den Vergleich in Abschnitt 4 als Änderung durch einen anderen.
- **Editor und API** folgen als eigener Schritt nach einem Mockup.

### 8. Verhältnis zu geplanten Schritten

- **Resume (#475):** Ein fortgesetzter Lauf braucht die vorgemerkten Werte des gescheiterten. Resume muss sie mit dem Lauf
  speichern; der Vergleich aus Abschnitt 4 gilt dann ab dem ursprünglichen Lesen.
- **Run-Queue (#490):** Gelesen wird beim Ausführen der Action, nicht beim Einreihen. Ein wartender Lauf sieht den Stand
  seines Vorgängers.
- **Meldung beim Wechsel (#570)** geht mit beiden Actions: alten Wert lesen, vergleichen, neuen Wert setzen.

### 9. Umsetzung in Schritten

| Schritt | Inhalt |
|---|---|
| S104a | Speicher `state.db`, beide Actions, Speichern am Ende des Laufs, Vergleich, Tests, `--no-state`, Beispiel |
| S104b | `runnel state` |
| S104c | Mockup, danach API und Editor: Liste, Ändern, Schalter für Läufe aus dem Editor |

Bis S104c speichern Läufe aus dem Editor nie.

## Sicherheit

- **Keine Secrets:** Enthält ein Wert ein aufgelöstes Secret, scheitert `core.set-state`. Maskiert zu speichern wäre
  falsch, weil der nächste Lauf mit `***` weiterarbeiten würde.
- **Geschäftsdaten:** Werte können IDs oder Namen enthalten. Der Ordner hat die Rechte der Historie (ADR 0026) und wird
  nicht über die Datei-API ausgeliefert.
- **Werte sind Daten,** nie Ausdruck oder `${…}`, auch wenn sie von außen kamen, z. B. über einen HTTP-Trigger.
- **Schlüssel aus Eingaben** könnten den Speicher füllen; Zeichen, Länge und Anzahl sind begrenzt (Abschnitte 2 und 6).
- SQL nur mit Parametern. Keine neue Netzwerkgrenze. Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md) (4.10) mit S104a.

## Konsequenzen

**Positiv**
- Inkrementelles Laden braucht keine eigene Tabelle mehr, und ein Fehler rückt den Stand nicht vor.
- Der Ablauf bleibt auf dem Canvas sichtbar; Formate ändern sich nicht.

**Negativ / zu beachten**
- Der Zustand liegt außerhalb des Projekts: Er muss mit gesichert und beim Umzug übertragen werden.
- Scheitert spät ein Lauf, der viele Tabellen lädt, beginnen alle beim nächsten Mal am alten Stand. Wer das nicht will,
  lädt sie in eigenen Läufen.
- Neue Zusagen nach ADR 0029: beide Actions, `runnel state`, `--no-state`.

## Verworfen

- **Sofort speichern beim Setzen:** Ein späterer Fehler ließe Daten aus. Eine Option dafür lässt sich später ergänzen.
- **Speichern am Ende jedes aufgerufenen Workflows:** Der äußere Lauf kann mit dessen Ergebnis noch scheitern, etwa beim
  Versand der geladenen Daten.
- **Sperre je Schlüssel:** siehe Abschnitt 4.
- **Schlüssel je Workflow:** Umbenennen verlöre den Stand oder müsste ihn mitziehen.

## Abstimmung

In der Abstimmung des Entwurfs (#929, 2026-12-25) bestätigt:

1. Zwei Actions `core.get-state` und `core.set-state` (Abschnitt 1)
2. Schlüssel gelten für das ganze Projekt (Abschnitt 2)
3. Gespeichert wird erst am Ende des äußeren Laufs (Abschnitt 3)
4. Bei gleichzeitiger Änderung scheitert der spätere Lauf (Abschnitt 4)
5. `runnel run` speichert, der Editor nicht (Abschnitt 5). Abweichend von #579, wonach beide nur auf Wunsch speichern.
6. Eigene Datei neben der Historie (Abschnitt 6). Abweichend von #579, das zuerst eine Tabelle in der Historie nannte.

## Nachtrag 2026-12-29 (S104c1)

Der Schalter für Läufe aus dem Editor ist eine Auswahl „State“ im Run-Dialog (Mockup #986) und das Feld `state` in
`POST /runs`:

| Auswahl | `state` | liest | speichert |
|---|---|---|---|
| Read only (Standard) | `read` | ja | nein |
| Read and save | `save` | ja | ja, nach denselben Regeln wie ein Lauf durch einen Trigger (Abschnitte 3 und 4) |
| Start empty | `empty` | leerer Stand | nein; Werte nur innerhalb des Laufs, wie bei Tests |

- „Start empty“ ist neu gegenüber Abschnitt 5: So lässt sich die erste Ladung ausprobieren, ohne den Stand zu löschen.
- Der Editor merkt sich die Auswahl je Datei und zeigt sie neben „Run“ an, solange sie vom Standard abweicht.
- „Run“ eines Triggers liest weiterhin nur; wer speichern will, startet den Workflow selbst.
- Das Log nennt gespeicherte Werte bei jedem Lauf als Info: `state "orders.changed" saved`.

## Nachtrag 2026-12-29 (S104b)

- `get`, `set` und `delete` gelten für das Standard-Environment des Projekts, `list`, `export` und `import` für alle;
  `--environment` wählt eines. `set` und `import` lehnen ein Environment ab, das es im Projekt nicht gibt.
- `set` ohne `--type` behält den Typ des vorhandenen Werts; ein neuer ist Text, den `core.get-state` in seinen Typ
  umwandelt.
- `import` speichert alle Werte oder keinen, ersetzt gleiche Schlüssel und lässt andere stehen. Der Zeitpunkt der
  letzten Änderung bleibt, der Lauf dazu nicht: Die Werte gelten als von Hand geändert (Abschnitt 7).
- Das Format der Datei ist `{"version": 1, "values": [{environment, key, type, value, updated}]}`. Zahlen behalten alle
  Stellen. Unbekannte Schlüssel und neuere Versionen werden abgelehnt.

## Nachtrag 2026-12-30 (S166)

Beide Actions nehmen statt eines Schlüssels wahlweise eine Liste `values` (#1042), damit mehrere Werte keine Kette von
Schritten brauchen:

```yaml
- id: state
  type: core.get-state
  with:
    values:
      - { name: since, key: orders.changed, type: datetime, default: "2020-01-01T00:00:00Z" }
      - { name: lastId, key: orders.last-id, type: int, default: 0 }
- id: remember
  type: core.set-state
  with:
    values:
      - { key: orders.changed, value: "{{ results.until.output.value }}" }
      - { key: orders.last-id, value: "{{ results.last.output.value }}" }
```

- **Lesen:** Output sind `values`, `found` und `updated`, jeweils nach dem Namen des Eintrags, z. B.
  `results.state.output.values.since`. `runnel validate` meldet unbekannte Namen mit Vorschlag. Alle Werte werden zusammen
  gelesen und passen deshalb zueinander, auch wenn gerade ein anderer Lauf speichert.
- **Setzen:** Lässt sich ein Wert nicht vormerken (z. B. zu groß oder ein Secret), gilt keiner aus der Liste. Output ist
  `keys`.
- **Entweder oder:** `values` zusammen mit den Feldern für einen Wert ist ein Fehler, ebenso ein doppelter Name und beim
  Setzen ein doppelter Schlüssel.
- Vergleich, Grenzen und die Warnung zu gemeinsamen Schlüsseln (Abschnitte 2, 4 und 6) gelten je Eintrag.
