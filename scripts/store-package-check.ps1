<#
  store-package-check.ps1: the Microsoft Store package, installed and removed
  the way a person does it, on a Windows computer that may be thrown away
  (ci.yml, "The Microsoft Store package"). Never on somebody's own: it trusts
  a throwaway certificate and removes the package.

    pwsh -NoProfile -File scripts/store-package-check.ps1 -Package <file.msix> [-Ordinary <windows zip>] [-Kit <report.xml>]

  1. Signed with a certificate made here, installed and opened from its tile.
  2. A first start downloads nothing before the press (first-start-check.ps1).
  3. It says that the Store updates it and offers nothing from GitHub.
  4. The brain, its key and the settings are outside the package's own folder.
  5. Removed: the program goes; brain, key and settings stay.
  6. Installed again and started by its name: the same brain, the same key.
  7. With -Ordinary: the ordinary copy opens that brain too, and gets the key.
  8. With -Kit: the Windows App Certification Kit, its report in that file.

  Exit 0 and the line "store package check OK" when all of it held.
#>
param(
    [Parameter(Mandatory = $true)][string]$Package,
    [string]$Ordinary,
    [string]$Kit,
    [string]$Shot
)

$ErrorActionPreference = 'Stop'
if ($PSVersionTable.PSVersion.Major -gt 5) { Import-Module Appx -UseWindowsPowerShell -WarningAction SilentlyContinue }
$Address = '127.0.0.1:8790'
$Brain = "$env:USERPROFILE\.local\share\pn-scripts-assistant\data\brain.sqlite"
$Settings = "$env:USERPROFILE\.config\pn-scripts-assistant"
$Roaming = "$env:APPDATA\pn-scripts-assistant"

function Fail([string]$why) {
    Write-Output "store package check FAILED: $why"
    Close-It
    exit 1
}

function Get-It { Get-Process pn-scripts-assistant -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1 }

function Close-It {
    $p = Get-It
    if ($p) {
        $p.CloseMainWindow() | Out-Null
        $p.WaitForExit(30000) | Out-Null
    }
    Get-Process pn-scripts-assistant -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep 2
}

function Wait-Up {
    for ($i = 0; $i -lt 90; $i++) {
        try { if ((Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 "http://$Address/health").StatusCode -eq 200) { return $true } } catch { }
        Start-Sleep 1
    }
    return $false
}

function Open-It {
    Start-Process explorer.exe "shell:AppsFolder\$Family!PNScriptsAssistant"
    for ($i = 0; $i -lt 60; $i++) {
        $p = Get-It
        if ($p) { return $p }
        Start-Sleep 1
    }
    return $null
}

function Get-Keys([string]$at) {
    @(Get-ChildItem "$at\keys" -File -ErrorAction SilentlyContinue | Sort-Object Name | ForEach-Object { "$($_.Name) $((Get-FileHash $_.FullName).Hash)" })
}

if ((Test-Path $Brain) -or (Test-Path $Settings) -or (Test-Path $Roaming)) {
    # Not Fail: that closes the assistant, and this one is somebody's.
    Write-Output 'store package check FAILED: there is a brain on this computer already: this check is for a clean one'
    exit 1
}

# 1. A certificate of this computer alone, for the publisher of the package.
$sdk = Get-ChildItem 'C:\Program Files (x86)\Windows Kits\10\bin\10.*\x64\signtool.exe' | Sort-Object FullName | Select-Object -Last 1
$cert = New-SelfSignedCertificate -Type Custom -Subject 'CN=PN Scripts' -KeyUsage DigitalSignature -CertStoreLocation Cert:\CurrentUser\My `
    -TextExtension '2.5.29.37={text}1.3.6.1.5.5.7.3.3', '2.5.29.19={text}'
$public = Join-Path ([IO.Path]::GetTempPath()) 'store-check.cer'
[IO.File]::WriteAllBytes($public, $cert.Export('Cert'))
foreach ($store in 'TrustedPeople', 'Root') { Import-Certificate -FilePath $public -CertStoreLocation "Cert:\LocalMachine\$store" | Out-Null }
& $sdk.FullName sign /fd SHA256 /sha1 $cert.Thumbprint $Package | Out-Null
if ($LASTEXITCODE -ne 0) { Fail 'the package could not be signed' }

Add-AppxPackage $Package
$app = Get-AppxPackage | Where-Object { $_.Name -like '*PNScriptsAssistant*' } | Select-Object -First 1
if (-not $app) { Fail 'the package is not installed' }
$Family = $app.PackageFamilyName
$Private = "$env:LOCALAPPDATA\Packages\$Family"
Write-Output "installed $($app.PackageFullName)"

$Alias = "$env:LOCALAPPDATA\Microsoft\WindowsApps\pn-scripts-assistant.exe"
if (-not (Test-Path $Alias)) { Fail 'other programs cannot start it by its name' }

# 2.
$p = Open-It
if (-not $p) { Fail 'no window opened' }
if ($p.Path -notlike "$($app.InstallLocation)*") { Fail "another copy opened: $($p.Path)" }
powershell -NoProfile -ExecutionPolicy Bypass -File "$PSScriptRoot\first-start-check.ps1" -ProcessId $p.Id -Watch 45 -Private $Private | Tee-Object -Variable first
if (($first -join "`n") -notmatch 'first start check OK') { Fail 'the first start' }

# 3.
$row = (Invoke-RestMethod -TimeoutSec 60 "http://$Address/api/upkeep?fresh=1").items | Where-Object { $_.name -eq 'PN Scripts Assistant' }
Write-Output "updates: $($row | ConvertTo-Json -Compress)"
if ($row.channel -ne 'store' -or $row.newer -or $row.page -or $row.why_key -ne 'upd.store') { Fail 'it does not leave its updates to the Store' }
if ($row.kept -ne (Split-Path $Brain)) { Fail 'it does not say what stays after removal' }

# Another program is given the name that every update leaves, and is shown
# what this copy cannot write under AppData.
Invoke-RestMethod -Method Post -Headers @{ Origin = "http://$Address" } "http://$Address/api/vault/recovery/kept" | Out-Null
powershell -NoProfile -ExecutionPolicy Bypass -File "$PSScriptRoot\desk-window-check.ps1" -ProcessId $p.Id -Address $Address | Tee-Object -Variable desk
if (($desk -join "`n") -notmatch 'desk window check OK') { Fail 'the Programs page' }
$read = @'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$A = [System.Windows.Automation.AutomationElement]; $T = [System.Windows.Automation.TreeScope]
$w = $A::RootElement.FindFirst($T::Children, (New-Object System.Windows.Automation.PropertyCondition($A::ProcessIdProperty, PID)))
$w.FindAll($T::Descendants, [System.Windows.Automation.Condition]::TrueCondition) | ForEach-Object { $_.Current.Name } | Select-Object -Unique
'@ -replace 'PID', $p.Id
$page = (powershell -NoProfile -Command $read) -join "`n"
$entry = @($page -split "`n" | Where-Object { $_ -match 'mcp|WindowsApps|claude_desktop_config' }) -join ' '
Write-Output "Claude Desktop, to be put in by hand: $($entry -replace '\s+', ' ')"
if ($page -notmatch 'Put this in yourself') { Fail 'it would write where Claude Desktop does not see it' }
if ($entry -notmatch 'Microsoft\\+WindowsApps\\+pn-scripts-assistant\.exe') { Fail 'another program would be given a place that the next update takes away' }
$hello = '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"check","version":"1"}}}'
$said = ($hello | & $Alias mcp) -join ' '
Write-Output "started by its name: $said"
if ($said -notmatch '"id":1.*pn-scripts-assistant|pn-scripts-assistant.*"id":1') { Fail 'started by its name, it does not answer another program' }

if ($Shot) {
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
    [System.Drawing.Graphics]::FromImage($bmp).CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
    $bmp.Save($Shot)
}

# 4.
$keys = Get-Keys $Settings
if (-not (Test-Path $Brain)) { Fail "the brain is not at $Brain" }
if ($keys.Count -eq 0) { Fail "no key in $Settings\keys" }
$inside = @(Get-ChildItem $Private -Recurse -File -ErrorAction SilentlyContinue | Where-Object { $_.FullName -match 'pn-scripts-assistant' -and $_.FullName -notmatch 'WebView|EBWebView' } | ForEach-Object { $_.FullName })
Write-Output "in the package's own folder: $($inside.Count) files of the program $($inside | Select-Object -First 10)"
if ($inside | Where-Object { $_ -match '\\keys\\|\.sqlite|last-root' }) { Fail 'something that has to stay is in the folder Windows deletes' }
if (-not (Invoke-RestMethod "http://$Address/api/vault").sealed) { Fail 'the brain is not sealed' }

# 5.
Close-It
Remove-AppxPackage $app.PackageFullName
for ($i = 0; $i -lt 60 -and (Test-Path $Private); $i++) { Start-Sleep 1 }
if (Get-AppxPackage | Where-Object { $_.PackageFamilyName -eq $Family }) { Fail 'it was not removed' }
if (-not (Test-Path $Brain) -or (Compare-Object $keys (Get-Keys $Settings))) { Fail 'removing it took the brain or its key' }
Write-Output "removed; the package's folder is $(if (Test-Path $Private) { 'still there' } else { 'gone' }), the brain and its key are there"

# 6.
Add-AppxPackage $Package
Start-Process $Alias
if (-not (Wait-Up)) { Fail 'installed again, it did not open the brain that was there' }
$row = (Invoke-RestMethod -TimeoutSec 60 "http://$Address/api/upkeep").items | Where-Object { $_.name -eq 'PN Scripts Assistant' }
if ($row.channel -ne 'store') { Fail 'started by its name, it does not know that it is from the Store' }
$vault = Invoke-RestMethod "http://$Address/api/vault"
if (-not $vault.sealed -or (Compare-Object $keys (Get-Keys $Settings))) { Fail 'installed again, it does not use the same key' }
if (-not (Invoke-RestMethod "http://$Address/api/terms").accepted) { Fail 'installed again, it asks for the terms as if it were new' }
Write-Output 'installed again: the same brain, with the same key'
Close-It

# 7.
if ($Ordinary) {
    $to = Join-Path ([IO.Path]::GetTempPath()) 'store-check-ordinary'
    Expand-Archive $Ordinary -DestinationPath $to -Force
    $exe = (Get-ChildItem $to -Recurse -Filter pn-scripts-assistant.exe | Select-Object -First 1).FullName
    Remove-Item (Join-Path (Split-Path $exe) 'PORTABLE')   # as the installer puts it
    if (Test-Path $Roaming) { Fail "the package wrote to $Roaming" }
    Start-Process $exe -ArgumentList 'serve', '-addr', $Address | Out-Null
    if (-not (Wait-Up)) { Fail 'the ordinary copy did not open the brain' }
    $row = (Invoke-RestMethod -TimeoutSec 60 "http://$Address/api/upkeep").items | Where-Object { $_.name -eq 'PN Scripts Assistant' }
    if ($row.channel -eq 'store') { Fail 'the ordinary copy thinks the Store updates it' }
    if (-not (Invoke-RestMethod "http://$Address/api/vault").sealed -or (Compare-Object $keys (Get-Keys $Roaming))) { Fail 'the ordinary copy did not get the key' }
    Write-Output "the ordinary copy ($($row.channel)) opens the same brain with the same key"
    Close-It
}

# 8.
if ($Kit) {
    $tool = 'C:\Program Files (x86)\Windows Kits\10\App Certification Kit\appcert.exe'
    & $tool reset | Out-Null
    & $tool test -appxpackagepath $Package -reportoutputpath $Kit | Select-Object -Last 5
    [xml]$report = Get-Content $Kit
    Write-Output "Certification Kit: $($report.REPORT.OVERALL_RESULT)"
    foreach ($test in $report.SelectNodes('//TEST')) {
        $result = $test.RESULT.InnerText
        if ($result -ne 'PASS') { Write-Output "  $result`: $($test.NAME): $(@($test.MESSAGES.MESSAGE | ForEach-Object { $_.TEXT }) -join ' | ')" }
    }
    if ($report.REPORT.OVERALL_RESULT -ne 'PASS') { Fail 'the Certification Kit has something to say' }
}

Get-AppxPackage | Where-Object { $_.PackageFamilyName -eq $Family } | Remove-AppxPackage
Write-Output 'store package check OK'
exit 0
