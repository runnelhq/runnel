# ADR 0037: Trigger für neue Mails

- **Status:** Angenommen
- **Datum:** 2026-12-26
- **Bezug:** [ADR 0018 – HTTP-Trigger](0018-http-trigger.md), [ADR 0022 – Connections und Secrets](0022-connections-secrets.md),
  [ADR 0026 – Run-Historie](0026-run-historie.md), [ADR 0027 – Fehler-Workflow](0027-fehler-workflow.md),
  [ADR 0029 – Stabilität und Versionen](0029-stabilitaet-versionen.md),
  [ADR 0031 – Environment des Servers](0031-environment-des-servers.md),
  [ADR 0035 – Trigger nach einem anderen Lauf](0035-trigger-nach-lauf.md),
  [ADR 0036 – Zustand zwischen Läufen](0036-zustand-zwischen-laeufen.md); Issues #577 (S102), #576 (S101), #938

## Kontext

Rechnungen, Bestellungen und Lieferscheine kommen oft per Mail. Ein Workflow soll starten, sobald eine neue Mail eintrifft.
Mit `mail.list` (#576) und einem Zeitplan geht das, aber jeder Workflow muss dann selbst regeln, welche Mails erledigt sind
und was nach einem Fehler geschieht.

Bisher gilt für alle Trigger: Sie starten einen Lauf, und damit ist ihre Arbeit getan. Der Datei-Trigger merkt sich eine Datei
als verarbeitet, sobald ihr Lauf **gestartet** ist; Verschieben ist Sache des Workflows. Für Mails reicht das nicht: Scheitert
der Lauf an einer kurz gestörten Datenbank, bliebe eine Rechnung liegen, ohne dass es jemand merkt.

Leitsatz: **Jede Mail wird verarbeitet, bis ein Lauf gelingt; im Zweifel zweimal, nie gar nicht.**

| Variante | Vorteil | Nachteil |
|---|---|---|
| A: wie der Datei-Trigger, verarbeitet beim Start | gleiche Regel wie dort | nach einem Fehler geht die Mail unter; der Trigger muss sich dauerhaft merken, was er gesehen hat |
| B: Zeitplan mit `mail.list` und `mail.move` | keine neue Semantik | Wiederholen und Aussortieren baut jeder Workflow selbst |
| **C: verarbeitet nach erfolgreichem Lauf, der Trigger verschiebt** | nichts geht unter; das Postfach selbst zeigt den Stand, kein eigener Speicher | neue Semantik: Der Trigger wartet auf das Ende, wiederholt und wirkt nach außen |

Gewählt ist **C**. Variante B bleibt möglich.

## Entscheidung

### 1. Trigger-Typ `mail`

```yaml
# triggers/invoice-mail.trigger.yaml
kind: Trigger
apiVersion: runnel/v1
type: mail
workflow: process-invoice
params:
  MAIL: "{{ trigger.mail.id }}"
  SENDER: "{{ trigger.mail.from }}"
with:
  connection: invoices
  folder: INBOX
  from: "@example.com"
  attachments: "*.pdf"
  interval: 1m
  after: move
  moveTo: Done
  retry: { attempts: 3, backoff: 5m }
  failedTo: Failed
  overlap: skip
```

| Feld | Bedeutung | Standard |
|---|---|---|
| `connection` | Connection vom Typ `imap` oder `m365`; darf eine Variable je Environment nennen | Pflicht |
| `folder` | überwachter Ordner | `INBOX` |
| `from`, `subject`, `attachments` | Filter wie bei `mail.list` | keine |
| `interval` | Abstand der Abfragen, mindestens 10 s | `1m` |
| `after` | nach Erfolg: `move` oder `read` (als gelesen markieren) | `move` |
| `moveTo` | Ordner für verarbeitete Mails; Pflicht bei `move` | – |
| `retry` | `attempts` (insgesamt), `backoff`, `strategy` wie bei Actions | 3 Versuche, 5 min, `fixed` |
| `failedTo` | Ordner für Mails nach dem letzten Versuch | keiner |
| `overlap`, `history` | wie bei den anderen Triggern | `skip`, `all` |

- Der Server fragt den Ordner regelmäßig ab. Sofortige Benachrichtigungen (IMAP IDLE, Graph) gehören nicht dazu.
- Trigger laufen wie bisher nur im Server und im Dienst und im Environment nach ADR 0031. Die ID in der Historie ist
  `mail:<name>`.

### 2. Je Mail ein Lauf, verarbeitet erst nach Erfolg

- Die älteste Mail kommt zuerst. Endet ihr Lauf mit `succeeded`, verschiebt der Trigger sie nach `moveTo` oder markiert
  sie als gelesen. Der Workflow muss das nicht tun; hat er die Mail selbst verschoben, gilt sie als erledigt.
- **`after: move`** betrachtet alle Mails des Ordners, gelesen oder nicht. **`after: read`** betrachtet nur ungelesene:
  Öffnet ein Mensch die Mail zuerst, wird sie nie verarbeitet. `validate` warnt deshalb bei `read`.
- **Gelingt der Lauf, aber nicht das Verschieben,** wiederholt der Trigger nur das Verschieben, nicht den Lauf.
- **Vor dem ersten Lauf** prüft der Trigger, ob es `moveTo` und `failedTo` gibt. Fehlt ein Ordner, startet er nichts und meldet
  es im Server-Log. Sonst könnte er Mails verarbeiten, ohne sie je wegzulegen.
- Mit `overlap: skip` folgt die nächste Mail, sobald der vorige Lauf endet, nicht erst nach `interval`. Mit `allow` laufen
  mehrere gleichzeitig, begrenzt durch `settings.maxConcurrentRuns`. Eine Mail in Arbeit startet nie ein zweites Mal.

### 3. Fehler und Wiederholen

- Endet der Lauf mit `failed` oder `cancelled`, bleibt die Mail liegen und kommt nach `backoff` wieder dran. Jeder Versuch ist
  ein eigener Lauf in der Historie.
- **Andere Mails warten nicht:** Während eine Mail auf ihren nächsten Versuch wartet, laufen die übrigen weiter. Eine feste
  Reihenfolge gibt es nach einem Fehler deshalb nicht.
- **Nach dem letzten Versuch** geht die Mail nach `failedTo`. Ohne `failedTo` bleibt sie im Ordner; der Trigger übergeht sie bis
  zum Neustart des Servers und meldet das einmal. Übergangene Mails zählen nicht zur Grenze je Abfrage.
- Wer eine Mail erneut verarbeiten will, verschiebt sie zurück in den Ordner. Sie beginnt dann mit dem ersten Versuch.
- **Startet der Lauf gar nicht** (Datei mit Fehlern, fehlendes Secret, zu viele gleichzeitige Läufe), zählt das **nicht** als
  Versuch. Der Trigger probiert es bei der nächsten Abfrage erneut und meldet den Grund einmal. Sonst würde ein Tippfehler in
  einem Workflow alle eingehenden Mails aussortieren.
- Der Fehler-Workflow (ADR 0027) startet nach jedem gescheiterten Versuch, `after`-Trigger (ADR 0035) nach jedem Lauf wie sonst.

### 4. Neustart, Ausfall, mehrere Server

- **Kein eigener Speicher:** Was noch zu tun ist, zeigt der Ordner. Versuche zählt der Server im Speicher; nach einem Neustart
  beginnen sie von vorn.
- **Mindestens einmal:** Stürzt der Server zwischen dem Ende des Laufs und dem Verschieben ab, läuft die Mail ein zweites Mal.
  Die Doku empfiehlt Schreiben mit `db.upsert`, z. B. mit der `messageId` als Schlüssel.
- **Postfach nicht erreichbar:** eine Meldung im Server-Log, danach weiter im Abstand `interval`, bis es wieder geht.
- **Zwei Server am selben Ordner** (z. B. Test und Produktion) verarbeiten Mails doppelt. Runnel erkennt das nicht; die Doku
  empfiehlt eigene Postfächer oder Ordner je Environment.

### 5. Daten der Mail: `trigger.mail`

Die Wurzel `trigger` (ADR 0035) bekommt neben `run` das Feld `mail`, in `params:` des Triggers und im Ziel:

| Feld | Typ | Inhalt |
|---|---|---|
| `id` | string | für `mail.save-attachments`, `mail.read` und die übrigen `mail.*`-Actions |
| `messageId` | string | `Message-ID` aus dem Kopf der Mail; leer, wenn sie fehlt |
| `from`, `fromName` | string | Adresse und Anzeigename des Absenders |
| `to`, `cc` | list | Adressen |
| `subject` | string | Betreff |
| `received` | date | Eingang auf dem Server |
| `attachments` | list | `name`, `size`, `type` |

- `trigger.mail` ist `nil`, wenn der Lauf anders gestartet wurde, ebenso `trigger.run` bei einem Mail-Trigger; Ausdrücke prüfen
  das mit `trigger?.mail?.…`. Für Läufe aus dem Editor ist ein Parameter wie `MAIL` im Beispiel besser, weil man ihn dort
  ausfüllen kann.
- Text und Inhalt der Anhänge stehen nicht darin; sie holt der Workflow mit den Actions.

### 6. Prüfung und Umbenennen

- **`validate`:** Die Connection gibt es, und sie ist vom Typ `imap` oder `m365` (mit `mailbox`). `moveTo` und `failedTo` sind
  verschieden von `folder`, sonst entstünde eine Endlosschleife. `moveTo` steht nur bei `move`.
- Umbenennen einer Connection oder des Ziels im Editor passt den Trigger an.
- `runnel triggers` zeigt Connection und Ordner.

### 7. Umsetzung in Schritten

| Schritt | Inhalt |
|---|---|
| S102a (#939) | Trigger im Server, `trigger.mail`, `validate`, `runnel triggers`, Beispiel |
| S102b (#940) | Formular im Editor |

Vorher nötig sind #934 und #935, für `m365` #936.

## Sicherheit

- **Jeder kann eine Mail schicken** und damit einen Lauf starten. Es begrenzen: `interval` ab 10 s, höchstens 100 neue Mails je
  Abfrage, `overlap: skip` als Standard und `settings.maxConcurrentRuns`.
- **`from` ist fälschbar** und ersetzt keine Prüfung. Die Doku empfiehlt, SPF, DKIM und DMARC auf dem Mailserver durchzusetzen.
- **Inhalte sind Daten:** `trigger.mail` wird nie als Ausdruck oder `${…}` ausgewertet. Zahl und Länge der Werte sind
  begrenzt.
- **Zugangsdaten** bleiben im Trigger. Der Lauf bekommt sie nur, wenn sein Workflow dieselbe Connection nennt.
- **Server-Log:** Name des Triggers und Lauf-ID, weder Absender noch Betreff. In der Historie stehen sie nur, wenn der Trigger
  sie als Parameter übergibt.
- Eintrag im [Bedrohungsmodell](../BEDROHUNGSMODELL.md) mit S102a.

## Konsequenzen

**Positiv**
- Eine gestörte Datenbank oder ein Neustart lässt keine Mail untergehen.
- Der Stand ist im Postfach für jeden sichtbar: offen, `Done` oder `Failed`.

**Negativ / zu beachten**
- Mails können doppelt verarbeitet werden; Workflows müssen das vertragen.
- Ist ein Ziel länger gestört als alle Versuche dauern, landen die Mails in `failedTo` und müssen zurückverschoben werden. Ein
  längerer `backoff` oder `strategy: exponential` hilft.
- Datei- und Mail-Trigger unterscheiden sich darin, wann etwas als verarbeitet gilt. Die Doku stellt beide gegenüber. Der
  Datei-Trigger bleibt unverändert (ADR 0029).
- Neue Zusagen nach ADR 0029: Trigger-Typ `mail` mit seinen Feldern, `trigger.mail`.

## Verworfen

- **`after: none`** (IDs merken statt verschieben): braucht einen dauerhaften Speicher. Die Historie eignet sich nicht, weil sie
  bereinigt wird und ausfallen darf (ADR 0026). Mit dem Speicher aus ADR 0036 ließe es sich später ergänzen.
- **`existing: ignore`** wie beim Datei-Trigger: Mails, die eintreffen, während der Server steht, gingen verloren. Wer alte Mails
  nicht verarbeiten will, nimmt einen eigenen Ordner.
- **`param`** für die ID wie beim Datei-Trigger: `trigger.mail` deckt alle Kopfdaten mit einem Weg ab.
- **Ein Lauf für alle neuen Mails** (`mode: batch`): Scheitert der Lauf, ist unklar, welche Mail schuld war. Dafür gibt es den
  Zeitplan mit `mail.list`.

## Abstimmung

Mit dem Entwurf in #577 bestätigt (2026-12-26): `move` als Standard, Wiederholen durch den Trigger mit `retry` und `failedTo`,
kein `after: none` und kein `existing`, `trigger.mail` statt `param`, eigene ADR.

Beim Ausarbeiten dazugekommen und in der Abstimmung (#941, 2026-12-26) bestätigt:

1. Ein Lauf, der gar nicht startet, zählt nicht als Versuch (Abschnitt 3).
2. Andere Mails warten nicht auf eine gescheiterte (Abschnitt 3).
3. Fehlt `moveTo` oder `failedTo` im Postfach, startet der Trigger nichts (Abschnitt 2).
4. Bei `overlap: skip` folgt die nächste Mail sofort nach dem Ende des vorigen Laufs (Abschnitt 2).
