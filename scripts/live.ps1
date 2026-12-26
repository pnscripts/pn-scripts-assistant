# probe only: the package with its download pressed, and one question answered.
param([string]$Package, [string]$Ordinary)
$ErrorActionPreference = 'Stop'
if ($Ordinary) {
Expand-Archive $Ordinary -DestinationPath C:\ord
$e=(Get-ChildItem C:\ord -Recurse -Filter pn-scripts-assistant.exe).FullName
Remove-Item (Join-Path (Split-Path $e) PORTABLE)
Start-Process $e
$private='C:\none'
} else {
Import-Module Appx -UseWindowsPowerShell -WarningAction SilentlyContinue
$sdk = Get-ChildItem 'C:\Program Files (x86)\Windows Kits\10\bin\10.*\x64\signtool.exe' | Sort-Object FullName | Select-Object -Last 1
$cert = New-SelfSignedCertificate -Type Custom -Subject 'CN=PN Scripts' -KeyUsage DigitalSignature -CertStoreLocation Cert:\CurrentUser\My -TextExtension '2.5.29.37={text}1.3.6.1.5.5.7.3.3', '2.5.29.19={text}'
[IO.File]::WriteAllBytes("$env:TEMP\c.cer", $cert.Export('Cert'))
foreach ($s in 'TrustedPeople','Root') { Import-Certificate -FilePath "$env:TEMP\c.cer" -CertStoreLocation "Cert:\LocalMachine\$s" | Out-Null }
& $sdk.FullName sign /fd SHA256 /sha1 $cert.Thumbprint $Package | Out-Null
Add-AppxPackage $Package
$fam = (Get-AppxPackage | Where-Object Name -like '*PNScriptsAssistant*').PackageFamilyName
Start-Process explorer.exe "shell:AppsFolder\$fam!PNScriptsAssistant"
$private = "$env:LOCALAPPDATA\Packages\$fam"
}
Start-Sleep 15
$p = Get-Process pn-scripts-assistant | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/first-start-check.ps1 -ProcessId $p.Id -Watch 5 -Press -Private $private
for ($i = 0; $i -lt 180; $i++) {
  try { $m = Invoke-RestMethod -TimeoutSec 5 http://127.0.0.1:8790/api/models/local; if (-not $m.cannot_answer) { break }; if ($i % 6 -eq 0) { "$i $($m | ConvertTo-Json -Compress)" } } catch { if ($i % 6 -eq 0) { "$i not open yet" } }
  Start-Sleep 5
}
"ready: $($m | ConvertTo-Json -Compress -Depth 4)"
Get-Process | Where-Object { $_.Name -like '*ollama*' -or $_.Name -like 'pn-*' } | ForEach-Object { "$($_.Name) $($_.Path)" }
"ollama inside the package's folder: $(Test-Path "$private\LocalCache\Local\pn-scripts-assistant\ollama"); models: $((Get-ChildItem "$env:USERPROFILE\.ollama\models" -Recurse -File | Measure-Object Length -Sum).Sum)"
$t = Invoke-RestMethod http://127.0.0.1:8790/api/terms; "terms $($t.accepted)"

"memory free MB: $([int]((Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory/1024)) of $([int]((Get-CimInstance Win32_OperatingSystem).TotalVisibleMemorySize/1024)); commit free MB $([int]((Get-CimInstance Win32_OperatingSystem).FreeVirtualMemory/1024))"
foreach ($q in @{u='api/chat';b=@{model='llama3.2:3b';stream=$false;messages=@(@{role='user';content='2+3? One number.'})}}, @{u='api/embed';b=@{model='bge-m3';input='hello'}}) {
  $o = Invoke-WebRequest -SkipHttpErrorCheck -TimeoutSec 600 -Method Post -ContentType 'application/json' -Body ($q.b | ConvertTo-Json -Depth 5) "http://127.0.0.1:11434/$($q.u)"
  "ollama $($q.u): $($o.StatusCode) $($o.Content.Substring(0,[Math]::Min(500,$o.Content.Length)))"
}
$body = @{ message = 'What is two plus three? Answer with one number.' } | ConvertTo-Json
$clock = [Diagnostics.Stopwatch]::StartNew()
$r = Invoke-WebRequest -SkipHttpErrorCheck -TimeoutSec 900 -Method Post -Headers @{ Origin = 'http://127.0.0.1:8790' } -ContentType 'application/json' -Body $body http://127.0.0.1:8790/api/chat
"answer after $([int]$clock.Elapsed.TotalSeconds) s: $($r.Content.Substring([Math]::Max(0,$r.Content.Length-1500)))"
Get-Process pn-scripts-assistant | ForEach-Object { $_.CloseMainWindow() | Out-Null }
Start-Sleep 8
"left running: $(@(Get-Process | Where-Object { $_.Name -like '*ollama*' -or $_.Name -like 'pn-*' }).Count)"
if ($fam) { Get-AppxPackage | Where-Object PackageFamilyName -eq $fam | Remove-AppxPackage }
Start-Sleep 5
"after removal, ollama: $(Test-Path $private), models kept: $(Test-Path "$env:USERPROFILE\.ollama\models")"
'live OK'
