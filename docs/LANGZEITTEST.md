# Langzeittest als Windows-Dienst

Dieser Test prüft, ob ein Runnel-Dienst über Wochen stabil läuft. Der manuelle Test ([TESTPLAN](TESTPLAN.md), Kap. 2)
und die CI finden Fehler, die sich sofort zeigen. Lecks bei Speicher, Handles oder Threads, eine wachsende Historie,
nicht rotierende Logs oder Trigger, die nach Tagen stehen bleiben, zeigen sich erst nach Tagen. Er gehört zum Punkt
„Langzeittest für Server und Trigger“ der Maßnahmen zur Qualität und wird vor einem Release Candidate empfohlen,
nicht für jedes Release.

**Dauer:** mindestens 7 Tage, besser 14 Tage mit einem Windows-Update samt Neustart.
**Rechner:** eine Windows-VM, z. B. Windows Server 2025 Evaluation (180 Tage kostenlos) unter Hyper-V oder
VirtualBox; Server Core genügt, den Editor öffnet man bei Bedarf vom Host aus. 2 GB RAM und 20 GB Platte reichen.

## 1. Testprojekt

Das Projekt beansprucht Engine, Pipelines, Trigger, Historie und Log gleichmäßig und ohne externe Dienste:

| Trigger | Art | Ziel | Je Stunde |
|---|---|---|---|
| `tick` | Intervall 1 min | Workflow mit zwei parallelen Zweigen, Join und Ausdruck | 60 Läufe |
| `numbers` | Cron alle 5 min | Pipeline, 200.000 Datensätze in eine CSV-Datei | 12 Läufe |
| `inbox` | Datei | Workflow, der eine neue Datei meldet und löscht; eine geplante Aufgabe legt jede Minute eine an | 60 Läufe |
| `fail` | Intervall 15 min | Workflow, der absichtlich scheitert (Fehlerpfad, `history: errors`) | 4 Läufe |

`keepDays: 2` sorgt dafür, dass die Historie nach zwei Tagen bereinigt wird und danach nicht mehr wachsen darf.

Ordner `C:\runnel-soak` mit diesen Dateien (alle UTF-8):

`project.yaml`

```yaml
kind: Project
apiVersion: runnel/v1
name: soak
settings:
  history:
    keepDays: 2       # old runs are pruned during the test
    maxRuns: 5000
```

`workflows\tick.workflow.yaml`

```yaml
kind: Workflow
apiVersion: runnel/v1
name: tick
actions:
  - { id: start, type: core.start }
  - { id: a, type: core.wait, with: { duration: 2s } }
  - { id: b, type: core.wait, with: { duration: 1s } }
  - { id: done, type: core.log, with: { message: "tick {{ run.id }}" } }
links:
  - { from: start, to: a }
  - { from: start, to: b }
  - { from: a, to: done }
  - { from: b, to: done }
```

`pipelines\numbers.pipeline.yaml`

```yaml
kind: Pipeline
apiVersion: runnel/v1
name: numbers
transforms:
  - id: rows
    type: core.generate-rows
    with:
      count: "200000"
      numberField: n
      fields:
        - { name: amount, value: 9.95 }
  - id: write
    type: csv.output
    with:
      path: out/numbers.csv
links:
  - { from: rows, to: write }
```

`workflows\arrived.workflow.yaml`

```yaml
kind: Workflow
apiVersion: runnel/v1
name: arrived
parameters:
  - { name: FILE, required: true }
actions:
  - { id: start, type: core.start }
  - { id: report, type: core.log, with: { message: "file ${FILE}" } }
  - { id: remove, type: file.delete, with: { path: "${FILE}", ifMissing: fail } }
links:
  - { from: start, to: report }
  - { from: report, to: remove }
```

`workflows\fail.workflow.yaml`

```yaml
kind: Workflow
apiVersion: runnel/v1
name: fail
actions:
  - { id: start, type: core.start }
  - { id: broken, type: core.check, with: { condition: "{{ false }}", message: "failing on purpose" } }
links:
  - { from: start, to: broken }
```

`triggers\tick.yaml`, `triggers\numbers.yaml`, `triggers\inbox.yaml`, `triggers\fail.yaml`

```yaml
kind: Trigger
apiVersion: runnel/v1
name: tick
type: interval
target: workflows/tick.workflow.yaml
with:
  every: 1m
```

```yaml
kind: Trigger
apiVersion: runnel/v1
name: numbers
type: cron
target: pipelines/numbers.pipeline.yaml
with:
  schedule: "*/5 * * * *"
```

```yaml
kind: Trigger
apiVersion: runnel/v1
name: inbox
type: file
target: workflows/arrived.workflow.yaml
with:
  folder: inbox
  pattern: "*.txt"
  param: FILE
```

```yaml
kind: Trigger
apiVersion: runnel/v1
name: fail
type: interval
target: workflows/fail.workflow.yaml
with:
  every: 15m
  history: errors
```

Dazu die leeren Ordner `inbox` und `out`. Prüfen:

```powershell
.\runnel.exe validate --strict C:\runnel-soak
.\runnel.exe triggers C:\runnel-soak
```

Erwartet: `3 workflow files, 1 pipeline file and 4 trigger files checked: 0 errors, 0 warnings` und vier Trigger.

## 2. Einrichten (Konsole als Administrator)

Der Dienst läuft als LocalService und muss im Projekt schreiben (`out`) und löschen (`inbox`) dürfen. Das Log wird
klein rotiert, damit die Rotation im Test mehrmals greift. `--editor` schaltet den Editor im Dienst ein, damit man die
Läufe am Tag 1 ansehen kann; in der VM ist niemand sonst angemeldet:

```powershell
icacls C:\runnel-soak /grant "NT AUTHORITY\LocalService:(OI)(CI)M"
.\runnel.exe service install C:\runnel-soak --editor --log-max-size 1MB --log-files 3
.\runnel.exe service start
.\runnel.exe health --service-name runnel
```

Zwei Skripte unter `C:\runnel-soak-tools`:

`feed.ps1` legt eine Datei in den Eingang:

```powershell
$name = 'C:\runnel-soak\inbox\{0:yyyyMMdd-HHmmss}.txt' -f (Get-Date)
Set-Content -Path $name -Value 'soak' -Encoding ascii
```

`monitor.ps1` schreibt eine Zeile je Aufruf in `C:\runnel-soak-tools\monitor.csv`:

```powershell
$base = 'http://127.0.0.1:7300'
$svc = Get-CimInstance Win32_Service -Filter "Name='runnel'"
$p = if ($svc.ProcessId) { Get-Process -Id $svc.ProcessId -ErrorAction SilentlyContinue }
$health = try { Invoke-RestMethod "$base/api/v1/health" -TimeoutSec 10 } catch { $null }
$metrics = try { (Invoke-WebRequest "$base/metrics" -UseBasicParsing -TimeoutSec 10).Content } catch { '' }
function Runs($status) {
  ($metrics -split "`n" | Where-Object { $_ -match "^runnel_runs_total\{status=`"$status`"" } |
    ForEach-Object { [double]($_ -split ' ')[-1] } | Measure-Object -Sum).Sum
}
function SizeMB($path) {
  [math]::Round((Get-ChildItem $path -Recurse -File -ErrorAction SilentlyContinue |
    Measure-Object Length -Sum).Sum / 1MB, 1)
}
[pscustomobject]@{
  Time       = (Get-Date).ToString('s')
  Service    = $svc.State
  Pid        = $svc.ProcessId
  PrivateMB  = if ($p) { [math]::Round($p.PrivateMemorySize64 / 1MB, 1) }
  WorkingMB  = if ($p) { [math]::Round($p.WorkingSet64 / 1MB, 1) }
  Handles    = $p.HandleCount
  Threads    = $p.Threads.Count
  Health     = $health.status
  NotOk      = ($health.checks | Where-Object status -ne 'ok' | ForEach-Object { "$($_.name): $($_.message)" }) -join '; '
  Succeeded  = Runs 'succeeded'
  Failed     = Runs 'failed'
  Cancelled  = Runs 'cancelled'
  HistoryMB  = SizeMB "$env:ProgramData\runnel\history"
  LogsMB     = SizeMB "$env:ProgramData\runnel\logs"
  InboxFiles = (Get-ChildItem C:\runnel-soak\inbox -File).Count
  OutFiles   = (Get-ChildItem C:\runnel-soak\out -File).Count
} | Export-Csv C:\runnel-soak-tools\monitor.csv -Append -NoTypeInformation -Encoding UTF8
```

Beide als geplante Aufgaben unter SYSTEM (nur SYSTEM, Administratoren und das Dienstkonto lesen die Historie des
Dienstes):

```powershell
function Every($name, $script, $minutes) {
  $a = New-ScheduledTaskAction -Execute powershell.exe -Argument "-NoProfile -ExecutionPolicy Bypass -File C:\runnel-soak-tools\$script"
  $t = New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(1) -RepetitionInterval (New-TimeSpan -Minutes $minutes)
  Register-ScheduledTask -TaskName $name -Action $a -Trigger $t -User SYSTEM -RunLevel Highest -Force
}
Every 'runnel-soak-feed' feed.ps1 1
Every 'runnel-soak-monitor' monitor.ps1 60
```

In der Aufgabenplanung prüfen, dass beide Aufgaben unbegrenzt wiederholt werden („Dauer: Unbegrenzt“).

## 3. Während des Tests

Der Test läuft unbeaufsichtigt. Zusätzlich, jeweils notiert mit Uhrzeit:

| Wann | Eingriff | Erwartung |
|---|---|---|
| Tag 1 | Editor vom Host öffnen (Port 7300 per SSH-Tunnel oder in der VM), Liste der Läufe ansehen | Läufe aller vier Trigger, `fail` nur mit Fehlern |
| Tag 3 | `Restart-Service runnel` | Dienst wieder `running`, Trigger laufen weiter; Zähler in `/metrics` beginnen bei 0 |
| Tag 5 | `Stop-Process` auf den Prozess des Dienstes | Windows startet den Dienst nach 10 s neu; der unterbrochene Lauf steht als `failed` mit „runnel stopped while the run was running“ in der Historie |
| ein Tag | Windows-Update mit Neustart (oder `Restart-Computer`) | Dienst startet verzögert von selbst; keine verpassten Läufe nachgeholt (kein `catchUp`) |
| letzter Tag | `.\runnel.exe service stop` kurz nach Beginn einer Minute, während `tick` wartet | `stop` wartet, bis der Lauf endet (Log: `waiting up to 30s for 1 running run to end`); der Lauf ist `succeeded` |

## 4. Auswertung

`monitor.csv` in Excel öffnen und `PrivateMB`, `Handles` und `Threads` über die Zeit als Linie zeigen. Die ersten
24 Stunden gelten als Anlauf.

| Prüfung | Bestanden, wenn |
|---|---|
| Dienst | `Service` immer `Running`; `Pid` ändert sich nur bei den Eingriffen aus Kapitel 3 |
| Speicher | `PrivateMB` hat nach dem Anlauf keinen steigenden Trend: das Maximum des letzten Tages liegt höchstens 20 % über dem des zweiten Tages |
| Handles und Threads | nach dem Anlauf stabil (± 10 %), kein stetiger Anstieg |
| Läufe | `Succeeded` wächst um etwa 132 je Stunde, `Failed` um 4 (nur `fail`), `Cancelled` bleibt 0; nach einem Neustart beginnen die Zähler neu |
| Zustand | `Health` ist `degraded` nur mit `runs: last run of active triggers failed: fail (failed)`, nie `fail` und nie mit anderen Meldungen in `NotOk` |
| Historie | `HistoryMB` wächst die ersten zwei Tage und bleibt danach etwa gleich (Bereinigung nach `keepDays`) |
| Log | `LogsMB` bleibt unter 4 MB (eine Datei mit 1 MB und drei alte); im Ordner höchstens `runnel.log` und `runnel.log.1` bis `.3` |
| Eingang und Ausgabe | `InboxFiles` meist 0, höchstens 2; `OutFiles` genau 1 (keine übrig gebliebenen temporären Dateien) |
| Ereignisanzeige | Anwendung, Quelle `runnel`: Start, Stopp und Adresse, keine unerwarteten Fehler |
| Zeitpläne | `.\runnel.exe runs --history-dir $env:ProgramData\runnel\history C:\runnel-soak --trigger cron:numbers --limit 20` zeigt Läufe alle 5 Minuten ohne Lücken außer bei den Eingriffen |

## 5. Ergebnis festhalten

Version, Dauer, Rechner (Windows-Version, RAM), Eingriffe und das Ergebnis je Prüfung kommen in den PR bzw. das
Issue zum Release Candidate, dazu die CSV-Datei und auffällige Diagramme. Ein Befund wird ein Issue bzw. ein
K-Eintrag im [Testplan](TESTPLAN.md#3-bekannte-einschränkungen), Kap. 3.

Aufräumen:

```powershell
.\runnel.exe service stop
.\runnel.exe service uninstall
Unregister-ScheduledTask runnel-soak-feed -Confirm:$false
Unregister-ScheduledTask runnel-soak-monitor -Confirm:$false
```
