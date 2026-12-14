<#
  desk-window-check.ps1: the assistant's own window takes its key, proved in
  the real window on Windows (ci.yml, "The Windows window takes its key").

    powershell -NoProfile -File scripts/desk-window-check.ps1 -ProcessId <id> -Address 127.0.0.1:8895

  The program opens its window at a one-time address (server/desk.go); the
  page there swaps the code for the window's key, keeps it for the tab and
  goes on to the first page; whatever the page posts afterwards carries the
  key (desk.js). Everything else on this computer is refused. Node tests
  prove the scripts and Go tests the guard; only a real WebView2 proves that
  its window does this.

  Done the way assistive technology does it, through UI Automation, which
  the web view answers for its page: no debugging port, nothing changed in
  the program. First, as a program on this computer: the switch "which
  programs are installed", posted without the key, is refused for the key.
  Then, as a person: the first run's steps are each answered "later"
  when they are asked, "More sections" is opened and "Programs" pressed until
  the Programs view shows the switch, the switch is ticked, and the
  assistant must keep it.

  Exit 0 and the line "desk window check OK" when all of it held.
#>
param(
    [Parameter(Mandatory = $true)][int]$ProcessId,
    [Parameter(Mandatory = $true)][string]$Address
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes

$base = "http://$Address"

function Fail([string]$why) {
    Write-Output "desk window check FAILED: $why"
    exit 1
}

function Switch-State {
    $state = Invoke-RestMethod -TimeoutSec 10 "$base/api/outside"
    if ($state.data) { $state = $state.data }
    $row = @($state.subjects | Where-Object { $_.id -eq 'programs' })[0]
    if ($null -eq $row) { return $null }
    return [bool]$row.allowed
}

$A = [System.Windows.Automation.AutomationElement]
$Tree = [System.Windows.Automation.TreeScope]

function Find-ById($root, [string]$id) {
    $c = New-Object System.Windows.Automation.PropertyCondition($A::AutomationIdProperty, $id)
    return $root.FindFirst($Tree::Descendants, $c)
}

# 1. A program on this computer: refused for the key, and the switch stays off.
if ((Switch-State) -ne $false) { Fail 'the switch "which programs are installed" should start off' }

$status = 0
$said = ''
try {
    Invoke-WebRequest -UseBasicParsing -TimeoutSec 10 -Method Post -ContentType 'application/json' `
        -Body '{"subject":"programs","allowed":true}' "$base/api/outside/allow" | Out-Null
    $status = 200
} catch {
    if ($_.Exception.Response) { $status = [int]$_.Exception.Response.StatusCode }
    $said = "$($_.ErrorDetails.Message)"
}

# Refused for the key, not for something else on the way (an Origin the
# guard did not like would be a 403 too, and would prove nothing here).
if ($status -ne 403 -or $said -notmatch '"desk"\s*:\s*"not the window"' -or (Switch-State) -ne $false) {
    Fail "a program without the key was not refused for the key (answer $status, $said)"
}
Write-Output 'a program on this computer without the key was refused for not being the window (403) and the switch stayed off'

# 2. The window, found by its process.
$window = $null
for ($i = 0; $i -lt 60 -and $null -eq $window; $i++) {
    $c = New-Object System.Windows.Automation.PropertyCondition($A::ProcessIdProperty, $ProcessId)
    $window = $A::RootElement.FindFirst($Tree::Children, $c)
    if ($null -eq $window) { Start-Sleep 1 }
}
if ($null -eq $window) { Fail 'the program has no window' }
Write-Output "window: $($window.Current.Name)"

# 3. A person goes to Programs: under "More sections" in the column of
#    sections since interface 2.0 gave "Code" to the coding agent (step 6,
#    07.12.2026). The list is closed at first and what is not shown is not
#    in the tree, so the person opens it, then presses "Programs".
#    A fresh brain first asks which profiles to use (1.6.0) and the page
#    behind that question is inert, so nothing of it is in the tree: the
#    person answers "I will choose later" first, as on any first start,
#    and puts off the two steps that follow it (a first task, a phone).
function Press($element) {
    try {
        $element.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
        return $true
    } catch {
        return $false
    }
}

# Whether a button that opens a list says it is open (aria-expanded):
# $true, $false, or $null when it does not say.
function Is-Open($element) {
    try {
        $p = $element.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern)
        return $p.Current.ExpandCollapseState -ne [System.Windows.Automation.ExpandCollapseState]::Collapsed
    } catch {
        return $null
    }
}

# Opens such a list. A button that keeps a state (aria-expanded) is not
# "invokable" for the web view: it answers Expand, and Invoke is not there
# (the first run of this step pressed 117 times and nothing opened). Says
# how it was opened, or '' when neither way was there.
function Open-List($element) {
    try {
        $element.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern).Expand()
        return 'expand'
    } catch { }
    if (Press $element) { return 'invoke' }
    return ''
}

$box = $null
$answered = 0
$opened = 0
$sinceOpened = 0
$seen = @{}
for ($i = 0; $i -lt 120 -and $null -eq $box; $i++) {
    $box = Find-ById $window 'outside-programs'
    if ($null -ne $box) { break }

    $later = Find-ById $window 'fp-later'
    if ($null -ne $later) {
        $seen['fp-later'] = $true
        # The first run is three steps since 1.6 (profiles, a first task, a
        # phone) and each is put off with this same button, so three
        # presses are the least. Pressed a few times a step at most: a
        # question that will not go away is its own failure, said with the
        # step it stayed on and what the dialog says.
        if ($answered -ge 12) {
            $said = Find-ById $window 'fp-said'
            $text = if ($said) { $said.Current.Name } else { '' }
            $title = Find-ById $window 'fp-title'
            $step = if ($title) { $title.Current.Name } else { '' }
            $met = (@($seen.Keys) | Sort-Object) -join ', '
            Fail "the first run stayed after ""later"" was pressed $answered times; it is on ""$step"" (""$($later.Current.Name)""); it says: $text (met: $met)"
        }
        if (-not (Press $later)) { $seen['fp-later would not be pressed'] = $true }
        $answered++
        Start-Sleep -Milliseconds 1500
        continue
    }

    $programs = Find-ById $window 'nav-programs'
    if ($null -ne $programs) {
        $seen['nav-programs'] = $true
        if (-not (Press $programs)) { $seen['nav-programs would not be pressed'] = $true }
        Start-Sleep -Milliseconds 1000
        continue
    }

    # "Programs" is not shown: open "More sections". Never pressed while
    # it says it is open, and not again within a few seconds when it does
    # not say, so a slow page is not opened and closed in turns.
    $more = Find-ById $window 'nav-more-toggle'
    if ($null -ne $more) {
        $seen['nav-more-toggle'] = $true
        $open = Is-Open $more
        if ($open -eq $false -or ($null -eq $open -and ($opened -eq 0 -or $sinceOpened -ge 6))) {
            $how = Open-List $more
            $seen["More sections opened by: $(if ($how) { $how } else { 'nothing' })"] = $true
            $opened++
            $sinceOpened = 0
        } else {
            $sinceOpened++
        }
    }
    Start-Sleep -Milliseconds 700
}
if ($null -eq $box) {
    # What was in the tree at all, so a red run says where the person got stuck.
    foreach ($id in 'first-profiles', 'fp-later', 'nav-more-toggle', 'nav-programs', 'nav-code', 'view-title') {
        if ($null -ne (Find-ById $window $id)) { $seen["$id (at the end)"] = $true }
    }
    $met = (@($seen.Keys) | Sort-Object) -join ', '
    Fail "the switch did not appear: the Programs view was not reached (met: $met; answered later $answered times, opened More sections $opened times)"
}

# Found again just before it is used: the page draws the switches anew when
# it reads their state, and an element found before that is gone.
Start-Sleep -Milliseconds 1500
$box = $null
for ($i = 0; $i -lt 20 -and $null -eq $box; $i++) {
    $box = Find-ById $window 'outside-programs'
    if ($null -eq $box) { Start-Sleep -Milliseconds 500 }
}
if ($null -eq $box) { Fail 'the switch was shown and then went away' }

$toggle = $null
try { $toggle = $box.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern) } catch { }
if ($null -eq $toggle) { Fail 'the switch cannot be ticked through UI Automation' }
if ($toggle.Current.ToggleState -ne [System.Windows.Automation.ToggleState]::Off) { Fail 'the switch was already ticked' }

# 4. The person ticks it; the assistant keeps it.
$toggle.Toggle()

$kept = $false
for ($i = 0; $i -lt 60 -and -not $kept; $i++) {
    Start-Sleep -Milliseconds 500
    $kept = (Switch-State) -eq $true
}
if (-not $kept) {
    $note = Find-ById $window 'outside-note'
    $text = if ($note) { $note.Current.Name } else { '' }
    Fail "the switch ticked in the window was not kept; the page says: $text"
}

Write-Output 'ticked in the window: the assistant keeps it'
Write-Output 'desk window check OK: the window took its key, a program without it was refused'
exit 0
