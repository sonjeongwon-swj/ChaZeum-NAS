$ErrorActionPreference='Stop'
if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'A hosted Windows VM is required'}
if(Get-Service 'ChaZeumNAS6*' -ErrorAction SilentlyContinue){throw 'Expected no installed role'}
Add-Type -Path "$PSScriptRoot/windows-ui.cs"
Add-Type -Path "$PSScriptRoot/windows-search-reader.cs"
Add-Type -Path "$PSScriptRoot/windows-dialogs.cs"
. "$PSScriptRoot/capture-window.ps1"
function Wait-UI([scriptblock]$condition){
    $limit=[datetime]::UtcNow.AddSeconds(65)
    do {$result=& $condition;if($result){return $result};Start-Sleep -Milliseconds 200}while([datetime]::UtcNow -lt $limit)
    [ChaZeumTestDialogs]::VisibleText() | ForEach-Object {Write-Host $_}
    throw 'Client UI condition timed out'
}
$setup=(Resolve-Path 'candidate/Chazeum-NAS_Setup_6.4.0.4.exe').Path
$expected=Get-Content -LiteralPath 'candidate/SHA256SUMS-unsigned.txt' | Where-Object {$_.EndsWith([IO.Path]::GetFileName($setup))}
if(($expected -split '\s+')[0] -ne (Get-FileHash -LiteralPath $setup).Hash){throw 'Candidate digest mismatch'}
$process=Start-Process -FilePath $setup -PassThru
$w=Wait-UI {
    $h=[CzWindow]::FindWindow('#32770','차즘 NAS 6.4.0.4 통합 설치')
    if([CzWindow]::IsWindowVisible($h)){
        [uint32]$owner=0;$null=[CzWindow]::GetWindowThreadProcessId($h,[ref]$owner)
        if($owner -eq $process.Id){$h}
    }
}
if(-not [CzFixtureReader]::Post($w,0x466,[IntPtr]202,[IntPtr]::Zero)){throw 'Client selection failed'}
$null=Wait-UI { (Get-Service 'ChaZeumNAS6Client' -ErrorAction SilentlyContinue).Status -eq 'Running' }
if(Get-Service 'ChaZeumNAS6Server' -ErrorAction SilentlyContinue){throw 'Client choice also installed server'}
if((Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\ChazeumNAS\SixTransport\Client').Binding -ne ''){throw 'The fresh client has an unexpected server binding'}
# An elevated setup asks the user to use the actual Start menu shortcut.
$null=Wait-UI {
    if([CzFixtureReader]::ConfirmClientSetup($process.Id)){return $true}
    $process.HasExited
}
if(-not $process.WaitForExit(15000) -or $process.ExitCode -ne 0){throw 'Client setup did not finish'}
$app=Join-Path $env:ProgramFiles 'ChaZeumNAS6-Preview/Client/ChaZeumVPN.exe'
$ui=[CzWindow]::FindWindow('ChaZeumNAS64DashboardClient','차즘 NAS 6.4 · 사용자용')
if($ui -eq [IntPtr]::Zero){$null=Start-Process -FilePath $app -ArgumentList dashboard -PassThru}
$ui=Wait-UI {$h=[CzWindow]::FindWindow('ChaZeumNAS64DashboardClient','차즘 NAS 6.4 · 사용자용');if([CzWindow]::IsWindowVisible($h) -and [CzWindow]::GetDlgItem($h,104) -ne [IntPtr]::Zero){$h}}
. "$PSScriptRoot/windows-supporter.ps1"
Test-SupporterForm $ui $app $false
if([CzWindow]::GetDlgItem($ui,109) -ne [IntPtr]::Zero -or [CzWindow]::GetDlgItem($ui,111) -ne [IntPtr]::Zero){throw 'The client exposed a server storage control'}
[CzWindow]::Click($ui,104)
$null=Wait-UI {[CzWindow]::Read($ui,4) -eq '문서 검색'}
if([CzWindow]::Read($ui,8) -ne ''){throw 'Client preselected a search share'}
Save-Window $ui 'client-search'
. "$PSScriptRoot/windows-readable.ps1"
Test-ReadableDashboard $ui $false @()|ConvertTo-Json -Depth 4|Set-Content 'client-layout-results.json' -Encoding utf8
'PASS - same installer, client-only Windows service and native search page' | Set-Content 'client-results.txt'
