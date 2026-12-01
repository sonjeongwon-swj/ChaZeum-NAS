# Use fresh, private fixture directories on a disposable Windows CI runner.
$ErrorActionPreference='Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {throw 'This fixture requires a hosted Windows test VM.'}
Add-Type -Path "$PSScriptRoot/windows-ui.cs"
Add-Type -Path "$PSScriptRoot/windows-dialogs.cs"
Add-Type -Path "$PSScriptRoot/windows-search-reader.cs"
$round=[int]$env:CZ_TEST_ROUND
if($round -lt 1 -or $round -gt 20){throw 'Invalid virtual test round'}
if($round -eq 1){. "$PSScriptRoot/capture-window.ps1"}
$fixture=Join-Path $env:RUNNER_TEMP ('ChaZeum62-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $fixture | Out-Null
$unified=Join-Path (Resolve-Path 'candidate') 'Chazeum-NAS_Setup_6.4.0.4.exe'
$app=Join-Path $env:ProgramFiles 'ChaZeumNAS6-Preview/Server/ChaZeumVPN.exe'
$service='ChaZeumNAS6Server'
$admin=[Security.Principal.WindowsIdentity]::GetCurrent().Name
$hostClass='ChaZeumNAS64DashboardServer'
if (Get-Service $service,'ChaZeumNAS6Client' -ErrorAction SilentlyContinue) {throw 'Unexpected installed role'}
if (Get-SmbShare -Name 'CZ-Files','CZ-Backup-In','CZ-Photo-In','CZ-Photo-Albums','CZ-Sync' -ErrorAction SilentlyContinue) {throw 'Share fixture names already in use'}
function Wait-For([scriptblock]$check,[string]$label) {
    $timer=[Diagnostics.Stopwatch]::StartNew()
    do {$value=& $check;if($value){return $value};Start-Sleep -Milliseconds 220}while($timer.Elapsed.TotalSeconds -lt 45)
    Show-TestState
    throw "Timed out waiting for $label"
}
function Library([string[]]$arguments,[object]$request=$null){
    $start=[Diagnostics.ProcessStartInfo]::new()
    $start.FileName=$app;$start.UseShellExecute=$false;$start.CreateNoWindow=$true
    $start.RedirectStandardOutput=$true;$start.RedirectStandardInput=$true;$start.RedirectStandardError=$true
    $start.StandardInputEncoding=[Text.UTF8Encoding]::new($false)
    $start.StandardOutputEncoding=[Text.Encoding]::UTF8;$start.StandardErrorEncoding=[Text.Encoding]::UTF8
    $start.ArgumentList.Add('library')
    foreach($a in $arguments){$start.ArgumentList.Add($a)}
    $process=[Diagnostics.Process]::Start($start)
    if($null -ne $request){$process.StandardInput.Write(($request | ConvertTo-Json -Depth 5 -Compress))}
    $process.StandardInput.Close()
    $read=$process.StandardOutput.ReadToEndAsync();$err=$process.StandardError.ReadToEndAsync()
    if(-not $process.WaitForExit(45000)){throw "Timed out running library $arguments"}
    if($process.ExitCode -ne 0){throw $err.GetAwaiter().GetResult()}
    $text=$read.GetAwaiter().GetResult();$process.Dispose()
    if($text.Trim()){return ($text | ConvertFrom-Json -Depth 9)}
}
function Set-Feature($kind,$feature){
    $saved=Library @('get')
    Library @('set',$kind) @{revision=$saved.revision;feature=$feature}
}
function Window {return [CzWindow]::FindWindow($hostClass,'차즘 NAS 6.4 · 서버용')}
function Show-TestState {
    [ChaZeumTestDialogs]::VisibleText() | ForEach-Object {Write-Host $_}
    Get-Process -ErrorAction SilentlyContinue | Where-Object {$_.Name -match 'chazeum|consent|smartscreen'} | Select-Object Name,Id,MainWindowTitle | Format-Table | Out-Host
    Get-Service 'ChaZeumNAS6*' -ErrorAction SilentlyContinue | Select-Object Name,Status | Format-Table | Out-Host
    $root=Split-Path $app
    if(Test-Path -LiteralPath $root){Get-ChildItem -LiteralPath $root | Select-Object Name,Length | Format-Table | Out-Host}
    Get-WinEvent -FilterHashtable @{LogName='Microsoft-Windows-CodeIntegrity/Operational';StartTime=(Get-Date).AddMinutes(-4)} -ErrorAction SilentlyContinue | Where-Object {$_.Message -match 'ChaZeum'} | Select-Object -First 3 -ExpandProperty Message | Out-Host
}
function Install-Server {
    $process=Start-Process -FilePath $unified -PassThru
    $chooser=Wait-For {
        $w=[CzWindow]::FindWindow('#32770','차즘 NAS 6.4.0.4 통합 설치')
        if($w -ne [IntPtr]::Zero){
            [uint32]$owner=0;$null=[CzWindow]::GetWindowThreadProcessId($w,[ref]$owner)
            if($owner -eq $process.Id -and [CzWindow]::IsWindowVisible($w)){$w}
        }
    } 'installer role selection'
    if($round -eq 1 -and -not (Test-Path -LiteralPath 'screenshots/setup.png')){Save-Window $chooser 'setup'}
    if(-not [CzFixtureReader]::Post($chooser,0x466,[IntPtr]201,[IntPtr]::Zero)){throw 'Server selection failed'}
    if(-not $process.WaitForExit(60000) -or $process.ExitCode -ne 0){Show-TestState;throw 'The role-selection installer did not finish'}
    $handle=Wait-For { $win=Window;if([CzWindow]::IsWindowVisible($win) -and [CzWindow]::GetDlgItem($win,108) -ne [IntPtr]::Zero){$win} } 'native server dashboard'
    $null=Wait-For {(Get-Service $service).Status -eq 'Running'} 'server service Running'
    if(Get-Service 'ChaZeumNAS6Client' -ErrorAction SilentlyContinue){throw 'Client service was installed'}
    if((Get-Item $unified).VersionInfo.FileVersion -ne '6.4.0.4'){throw 'Wrong installer version'}
    return $handle
}
function Close-Window($handle){
    [uint32]$owner=0;$null=[CzWindow]::GetWindowThreadProcessId($handle,[ref]$owner)
    $p=Get-Process -Id $owner
    if(-not $p.CloseMainWindow() -or -not $p.WaitForExit(10000)){throw 'Dashboard close failed'}
}
$lan=[Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces() |
    Where-Object { $_.OperationalStatus -eq 'Up' -and $_.GetIPProperties().GatewayAddresses.Count -gt 0 } |
    ForEach-Object { $_.GetIPProperties().UnicastAddresses } |
    Where-Object { $_.Address.AddressFamily -eq 'InterNetwork' -and $_.Address.IPAddressToString -match '^(10\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.)' } |
    ForEach-Object { $_.Address.IPAddressToString } | Select-Object -First 1
if (-not $lan) {throw 'The test requires a private LAN IPv4 interface'}
$http=[Net.Http.HttpClient]::new([Net.Http.HttpClientHandler]@{UseProxy=$false})
$http.Timeout=[TimeSpan]::FromSeconds(4)
$win=Install-Server
. "$PSScriptRoot/windows-supporter.ps1"
Test-SupporterForm $win $app ($round -eq 1)
$binding=(Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\ChazeumNAS\SixTransport\Server').Binding
if(($binding -split '\|')[-1] -cne [Environment]::MachineName){throw 'The saved SMB account domain differs from the actual Windows NetBIOS name'}
$initial=Library @('get')
foreach($f in $initial.features.PSObject.Properties){if($f.Value.enabled -or $f.Value.folder){throw 'Installer selected a data path'}}
if(@($initial.features.PSObject.Properties).Count -ne 9){throw 'Missing server features'}
if($round -eq 1){
    foreach($entry in @(@(100,'폴더 공유','files'),@(106,'저장장치 상태','health'),@(107,'백업 복원 점검','verify'),@(108,'문서 검색 서버','search'))){
        [CzWindow]::Click($win,$entry[0])
        $null=Wait-For {[CzWindow]::Read($win,4) -eq $entry[1]} $entry[1]
        Start-Sleep -Milliseconds 300
        Save-Window $win $entry[2]
    }
}
$vault=Join-Path (Split-Path $app) 'vault/config.dpapi'
$identity=(Get-FileHash -LiteralPath $vault).Hash
$summary=@()
& {
    $roundPath=Join-Path $fixture ("round-$round")
    foreach($part in 'files','receive','versions','restored','photos','sync','paired','media','vpn'){
        New-Item -ItemType Directory -Path (Join-Path $roundPath $part) -Force | Out-Null
    }
    # Select a real page, edit a real folder/account and save using its native dashboard controls.
    [CzWindow]::Click($win,100)
    $null=Wait-For {[CzWindow]::Read($win,4) -eq '폴더 공유'} 'file page'
    [CzWindow]::Set($win,8,(Join-Path $roundPath 'files'));[CzWindow]::Set($win,14,$admin)
    $check=[CzWindow]::Item($win,6)
    $null=[CzWindow]::Send($check,0xf1,[IntPtr]1,[IntPtr]::Zero)
    [CzWindow]::Click($win,16)
    $null=Wait-For { $s=Get-SmbShare -Name 'CZ-Files' -ErrorAction SilentlyContinue;if($s -and $s.Path -eq (Join-Path $roundPath 'files')){$s} } 'new SMB share'
    $null=Wait-For {([CzWindow]::Read($win,21)).Contains('저장') -or ([CzWindow]::Read($win,21)).Contains('CZ-Files')} 'dashboard save'
    $sharePath="\\$env:COMPUTERNAME\CZ-Files"
    $marker=[guid]::NewGuid().ToString('N')
    [IO.File]::WriteAllText((Join-Path $sharePath 'check.txt'),$marker)
    if([IO.File]::ReadAllText((Join-Path $roundPath 'files/check.txt')) -ne $marker){throw 'SMB round trip failed'}
    foreach($spec in @(
        @{kind='backup';dir='versions';peer='receive'},@{kind='photos';dir='photos';peer=''},@{kind='sync';dir='sync';peer='paired'})){
        $peer=if($spec.peer){Join-Path $roundPath $spec.peer}else{''}
        Set-Feature $spec.kind @{enabled=$true;folder=(Join-Path $roundPath $spec.dir);peer=$peer;account=$admin}
    }
    $received=Join-Path $roundPath 'receive/file.txt'
    [IO.File]::WriteAllText($received,'one');$null=Library @('run','backup')
    $older=@(Library @('snapshots'))[-1]
    [IO.File]::WriteAllText($received,'version two');$null=Library @('run','backup')
    $destination=Library @('restore',$older,(Join-Path $roundPath 'restored'))
    if([IO.File]::ReadAllText((Join-Path $destination 'file.txt')) -ne 'one'){throw 'Version restore failed'}
    $photo=Join-Path $roundPath 'photos/Incoming/example.jpg';[IO.File]::WriteAllText($photo,$marker);[IO.File]::SetLastWriteTimeUtc($photo,[DateTime]::UtcNow.AddMinutes(-3));$null=Library @('run','photos')
    if(@(Get-ChildItem -File -Recurse (Join-Path $roundPath 'photos/Albums')).Count -ne 1){throw 'Photo import'}
    [IO.File]::WriteAllText((Join-Path $roundPath 'paired/sync.txt'),$marker);$null=Library @('run','sync')
    if([IO.File]::ReadAllText((Join-Path $roundPath 'sync/sync.txt')) -ne $marker){throw 'Synchronization'}
    Set-Feature 'vpn' @{enabled=$true;folder=(Join-Path $roundPath 'vpn')}
    if(-not (Test-Path -LiteralPath (Join-Path $roundPath 'vpn/차즘 NAS VPN 연결 안내.txt'))){throw 'VPN setup guide'}
    $clip="round-$round.mp4";[IO.File]::WriteAllText((Join-Path $roundPath ("media/"+$clip)),$marker)
    Set-Feature 'media' @{enabled=$true;folder=(Join-Path $roundPath 'media');address=$lan}
    $mediaID=[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($clip)).TrimEnd('=').Replace('+','-').Replace('/','_')
    $null=Wait-For {
        try { ($http.GetStringAsync("http://${lan}:17610/media/$mediaID").GetAwaiter().GetResult()) -eq $marker }catch { $false }
    } 'media HTTP service on the selected LAN and current folder'
    . "$PSScriptRoot/windows-features-62.ps1"
    . "$PSScriptRoot/windows-management.ps1"
    . "$PSScriptRoot/windows-backup-repair.ps1"
    Close-Window $win
    $win=Install-Server
    $current=Library @('get')
    if($current.features.verify.peer -ne $checkScratch -or $current.features.search.folder -ne $documents -or $current.features.health.folder -ne $roundPath){throw 'A new feature lost its selected location'}
    if($current.features.files.folder -ne (Join-Path $roundPath 'files') -or (Get-FileHash $vault).Hash -ne $identity){throw 'Reinstall changed settings'}
    if([IO.File]::ReadAllText((Join-Path $roundPath 'files/check.txt')) -ne $marker){throw 'Reinstall touched data'}
    $summary+="Round $round PASS - role chooser, server-only reinstall, service Running, retained settings, SMB, backup, photo, sync, media, VPN, disk readings, scheduled restore and corruption alert, per-user document search"
    Write-Host $summary[-1]
    $summary | Set-Content -LiteralPath 'windows-results.txt' -Encoding utf8
    Close-Window $win
}
