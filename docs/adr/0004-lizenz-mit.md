# ADR 0004: MIT-Lizenz

- **Status:** Angenommen
- **Datum:** 2026-11-18
- **Bezug:** [Konzept, Kap. 16 – Entscheidungen](../KONZEPT.md#16-entscheidungen)

## Kontext

Für Runnel war eine Lizenz festzulegen. Betrachtet wurden:

| Lizenz | Charakter | Beispiel |
|---|---|---|
| **MIT** | Permissiv, sehr kurz, kaum Pflichten außer Lizenz-/Copyright-Hinweis | React, React Flow, pgx |
| Apache 2.0 | Permissiv, ausdrückliche Patentlizenz, NOTICE-Pflichten | Apache Hop |
| GPL/AGPL | Copyleft, abgeleitete Werke müssen offengelegt werden | – |
| Fair-Code (z. B. Sustainable Use License) | Quelltext offen, kommerzielle Nutzung eingeschränkt | n8n |

## Entscheidung

Runnel wird unter der **MIT-Lizenz** veröffentlicht. Der Lizenztext liegt in [`LICENSE`](../../LICENSE).

Die Lizenz gilt für das gesamte Monorepo (Runner, Server, Editor, SDKs, Beispiele, Doku) – siehe [ADR 0001](0001-monorepo.md).

## Begründung

- **Maximale Verbreitung und Einsatzfreiheit** – auch in Unternehmen, intern wie kommerziell, ohne Rechtsprüfung von Sonderklauseln.
- **Einfach verständlich** – kurzer Text, im Unternehmensumfeld bekannt und meist vorab freigegeben.
- **Plugin-freundlich** – Plugins und Konnektoren dürfen unter beliebiger Lizenz (auch proprietär) entwickelt werden;
  durch das prozessbasierte Plugin-Protokoll entsteht ohnehin keine Bindung an die Core-Lizenz.
- **Kompatibel mit den geplanten Abhängigkeiten** (überwiegend MIT, BSD-3-Clause, Apache 2.0).

## Konsequenzen

**Positiv**
- Keine Einstiegshürde für Nutzer und Beitragende.
- Keine Lizenzkonflikte bei der Wahl von Bibliotheken (Konzept, Kap. 4.2).

**Negativ / zu beachten**
- **Keine ausdrückliche Patentlizenz** (anders als Apache 2.0).
- **Kein Schutz vor kommerzieller Weiterverwendung** – Dritte dürfen Runnel z. B. als eigenes Produkt oder
  gehostetes Angebot vertreiben. Ein späterer Wechsel zu einer restriktiveren Lizenz wirkt nur für neue Versionen.
- **Third-Party-Hinweise**: Lizenztexte aller eingebetteten Abhängigkeiten (Go-Module und Frontend-Pakete) müssen
  mit der exe ausgeliefert werden. Umsetzung: `THIRD_PARTY_NOTICES.txt` wird im Build automatisch erzeugt
  (Go: `scripts/third-party-notices.sh`, später für npm z. B. `license-checker`) und in Installer/ZIP aufgenommen; zusätzlich in der UI unter „Über“ abrufbar.
- **Abhängigkeitsprüfung in CI**: Neue Abhängigkeiten mit Copyleft-Lizenz (GPL/AGPL/LGPL statisch gelinkt) werden
  automatisch gemeldet und nur nach bewusster Entscheidung zugelassen. Für MPL-2.0 gilt der
  [Nachtrag 2026-12-22](#nachtrag-2026-12-22-815-bibliotheken-unter-mpl-20).
- **Beiträge**: Externe Beiträge werden unter derselben Lizenz angenommen (Inbound = Outbound); ein CLA ist nicht vorgesehen,
  optional Developer Certificate of Origin (DCO, `Signed-off-by`).

## Nachtrag 2026-12-22 (#815): Bibliotheken unter MPL-2.0

Bisher war MPL-2.0 uneinheitlich geregelt: [ADR 0022](0022-connections-secrets.md) schloss den MySQL-Treiber wegen
dieser Lizenz aus, ließ mit dem Nachtrag S90 aber `hashicorp/go-uuid` unter derselben Lizenz zu. Jetzt gilt eine Regel
für alle (Entscheidung des Maintainers 2026-12-22).

- **Erlaubt** sind Bibliotheken unter MPL-2.0, wenn alle Bedingungen erfüllt sind:
  1. Runnel nutzt sie **unverändert** als eigenes Modul mit fest gepinnter Version. Es werden keine Dateien daraus in
     das Repository kopiert.
  2. `THIRD_PARTY_NOTICES.txt` enthält den Lizenztext, den Namen mit Version und die Adresse, unter der es den
     Quelltext gibt.
  3. Der PR nennt die Lizenz und begründet die Abhängigkeit, wie bei jeder anderen.
- **Warum das zu MIT passt:** Das Copyleft der MPL-2.0 gilt je Datei. Es erfasst nur die Dateien der Bibliothek, nicht
  das Programm, das sie einbindet (Abschnitt 3.3 „Larger Work“). Runnel bleibt unter MIT. Wer `runnel.exe`
  weitergibt, muss für diese Bibliotheken nur den Hinweis auf Lizenz und Quelltext mitgeben.
- **Änderungen an einer solchen Bibliothek** gehen an das Original. Eine eigene geänderte Fassung müsste unter MPL-2.0
  veröffentlicht werden und braucht eine eigene Entscheidung.
- **Unverändert:** GPL, LGPL und AGPL bleiben ausgeschlossen, solange es keine bewusste Entscheidung für den Einzelfall
  gibt. Permissive Lizenzen (MIT, BSD, ISC, Apache 2.0) haben bei gleicher Eignung Vorrang.
- **Adresse des Quelltexts:** `scripts/third-party-notices.sh` schreibt bisher Modul, Version und Lizenztext, aber keine
  ausdrückliche Adresse. S153 ([#901](https://github.com/runnelhq/runnel/issues/901)) ergänzt sie, auch für das schon
  enthaltene `go-uuid`.
