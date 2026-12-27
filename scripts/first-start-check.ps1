<#
  first-start-check.ps1: a first start downloads nothing until its person has
  accepted the terms and pressed the button, proved in the real window on
  Windows (ci.yml, "A first start downloads nothing before the press").

    powershell -NoProfile -File scripts/first-start-check.ps1 -ProcessId <id> [-Watch 60] [-Press] [-Private <folder>]

  From 1.6.0 to 2.0.5 setup's first screen began the download by itself. So
  this looks at the folders and the network, not only at the screen: what the
  download writes (Ollama's folder, its archive in the temporary folder, the
  models) and the connections of the program and of the processes it starts,
  except the web view's own (msedgewebview2), which are Microsoft's.

  1. The terms stand first: for -Watch seconds nothing is written or asked.
  2. Accepted: the parts and the button stand there; the same again.
  3. "Continue without downloading" opens the assistant with no model; or,
     with -Press, the button is pressed and the download is seen to begin.

  -Private is the folder in which Windows keeps what a copy from the Microsoft
  Store writes under AppData (store-package-check.ps1): looked at as well.

  Exit 0 and the line "first start check OK" when all of it held.
#>
param(
    [Parameter(Mandatory = $true)][int]$ProcessId,
    [string]$Address = '127.0.0.1:8790',
    [int]$Watch = 60,
    [switch]$Press,
    [string]$Private
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes

function Fail([string]$why) {
    Write-Output "first start check FAILED: $why"
    exit 1
}

$A = [System.Windows.Automation.AutomationElement]
$Tree = [System.Windows.Automation.TreeScope]

function Get-Window {
    $c = New-Object System.Windows.Automation.PropertyCondition($A::ProcessIdProperty, $ProcessId)
    return $A::RootElement.FindFirst($Tree::Children, $c)
}

function Wait-For([string]$id, [int]$seconds) {
    $c = New-Object System.Windows.Automation.PropertyCondition($A::AutomationIdProperty, $id)
    for ($i = 0; $i -lt $seconds; $i++) {
        $window = Get-Window
        if ($null -ne $window) {
            $found = $window.FindFirst($Tree::Descendants, $c)
            if ($null -ne $found) { return $found }
        }
        Start-Sleep 1
    }
    return $null
}

function Invoke-Button($element) {
    $element.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
}

# The program and every process it started, without the web view's.
function Get-Ours {
    $all = Get-CimInstance Win32_Process | Select-Object ProcessId, ParentProcessId, Name
    $ids = @($ProcessId)
    do {
        $more = @($all | Where-Object { $ids -contains $_.ParentProcessId -and $ids -notcontains $_.ProcessId -and $_.Name -ne 'msedgewebview2.exe' } | ForEach-Object { $_.ProcessId })
        $ids += $more
    } while ($more.Count -gt 0)
    return $ids
}

# What a download leaves: connections off this computer, and files.
function Get-Signs {
    $ids = Get-Ours
    $out = @()
    $out += @(Get-NetTCPConnection -ErrorAction SilentlyContinue |
        Where-Object { $ids -contains $_.OwningProcess -and $_.RemoteAddress -notin '127.0.0.1', '::1', '0.0.0.0', '::' } |
        ForEach-Object { "connection to $($_.RemoteAddress):$($_.RemotePort)" })
    $places = @("$env:LOCALAPPDATA\pn-scripts-assistant\ollama", "$env:USERPROFILE\.ollama\models")
    if ($Private) { $places += "$Private\LocalCache\Local\pn-scripts-assistant\ollama" }
    foreach ($place in $places) {
        if (Test-Path $place) { $out += "folder $place" }
    }
    $temp = @("$env:TEMP\pn-scripts-assistant-ollama-*")
    if ($Private) { $temp += "$Private\*\Temp\pn-scripts-assistant-ollama-*", "$Private\*\Local\Temp\pn-scripts-assistant-ollama-*" }
    $out += @(Get-ChildItem $temp -ErrorAction SilentlyContinue | ForEach-Object { "file $($_.FullName), $($_.Length) bytes" })
    return $out
}

# With -FilesOnly the connections are left out: the opened assistant looks for
# a newer release of itself, which the terms and Settings say.
function Watch-Nothing([string]$when, [switch]$FilesOnly) {
    $clock = [System.Diagnostics.Stopwatch]::StartNew()
    while ($clock.Elapsed.TotalSeconds -lt $Watch) {
        $signs = @(Get-Signs | Where-Object { -not $FilesOnly -or $_ -notmatch '^connection' })
        if ($signs.Count -gt 0) { Fail "$when, with nothing pressed: $($signs -join '; ')" }
        Start-Sleep -Milliseconds 500
    }
    $what = if ($FilesOnly) { 'no file of a download' } else { 'no connection off this computer seen and no file of a download' }
    Write-Output "$when`: $([int]$clock.Elapsed.TotalSeconds) s, $what"
}

# The question about connections has to work, or its silence would prove nothing.
if (@(Get-NetTCPConnection -ErrorAction Stop).Count -eq 0) { Fail 'the connections of this computer cannot be read' }

# Watched from the first second, while the window is still opening.
$accept = $null
for ($i = 0; $i -lt 90 -and $null -eq $accept; $i++) {
    $signs = @(Get-Signs)
    if ($signs.Count -gt 0) { Fail "while it opened: $($signs -join '; ')" }
    $accept = Wait-For 'agree-accept' 1
}
if ($null -eq $accept) { Fail 'the terms are not the first thing shown' }
Watch-Nothing 'before the terms'

Invoke-Button $accept
$go = Wait-For 'fr-continue' 30
if ($null -eq $go) { Fail 'the first screen did not follow the terms' }
Start-Sleep 5
$go = Wait-For 'fr-continue' 5
Write-Output "the button says: $($go.Current.Name)"
# The runner speaks English; Windows PowerShell reads this file as the system's
# code page, so nothing but plain letters stands in it.
if ($go.Current.Name -ne 'Download and continue') { Fail 'the button does not say that it downloads' }

$needed = Wait-For 'fr-need' 5
if ($null -eq $needed) { Fail 'the parts are not listed' }
$lines = @($needed.FindAll($Tree::Descendants, [System.Windows.Automation.Condition]::TrueCondition) | ForEach-Object { $_.Current.Name } | Where-Object { $_ -match 'GB' } | Select-Object -Unique)
Write-Output "the parts: $($lines -join ' | ')"
if ($lines.Count -lt 3) { Fail 'not every part is named with its size' }

Watch-Nothing 'after the terms'

if ($Press) {
    Invoke-Button $go
    for ($i = 0; $i -lt 120; $i++) {
        $signs = @(Get-Signs)
        if (@($signs | Where-Object { $_ -match '^file' }).Count -gt 0) {
            Write-Output "after the press: $($signs -join '; ')"
            Write-Output 'first start check OK'
            exit 0
        }
        Start-Sleep 1
    }
    Fail 'the press did not start the download'
}

$later = Wait-For 'fr-later' 5
if ($null -eq $later) { Fail 'there is no way on without the download' }
Invoke-Button $later

$up = $false
for ($i = 0; $i -lt 90 -and -not $up; $i++) {
    try { $up = (Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 "http://$Address/health").StatusCode -eq 200 } catch { Start-Sleep 1 }
}
if (-not $up) { Fail 'the assistant did not open without the download' }

$local = Invoke-RestMethod -TimeoutSec 30 "http://$Address/api/models/local"
Write-Output "without the download the assistant says: $($local | ConvertTo-Json -Compress -Depth 5)"
if (-not $local.cannot_answer -or $local.running -or @($local.pieces).Count -lt 3) { Fail 'the assistant does not say what it still needs' }

Watch-Nothing 'with the assistant open and no model' -FilesOnly
Write-Output 'first start check OK'
exit 0
