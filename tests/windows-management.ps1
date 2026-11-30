# Bound to the disposable server installed by windows-services-62.ps1.
if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Disposable Windows VM required'}
Add-Type -Path "$PSScriptRoot/windows-recovery-ui.cs"
function Select-TestFolder($board,$path){
    $picker=Wait-For {$h=[CzWindow]::GetLastActivePopup($board);if($h -ne $board -and [CzWindow]::IsWindowVisible($h)){$h}} 'folder picker'
    $edit=Wait-For {[CzRecoveryUI]::Controls($picker,'Edit')|Where-Object {[CzWindow]::IsWindowVisible($_)}|Select-Object -First 1} 'editable folder path'
    [CzRecoveryUI]::Set($edit,$path);[CzWindow]::Click($picker,1)
}
$probeVm=$null
$vmService=Get-Service vmms -ErrorAction SilentlyContinue
if($vmService.Status -eq 'Running' -and (Get-Command New-VM -ErrorAction SilentlyContinue)) {
    $vmName='CZ-Inventory-'+[guid]::NewGuid().ToString('N')
    try{$probeVm=New-VM -Name $vmName -NoVHD -Generation 2 -MemoryStartupBytes 128MB -Path $fixture -ErrorAction Stop}catch{Write-Host ('VM definition unavailable: '+$_.Exception.Message)}
}
try{
    $node=Library @('system-report')
    if($probeVm -and !@($node.VMs|Where-Object {$_.Name -eq $probeVm.Name -and $_.State -eq '꺼짐'}).Count){throw 'The app missed the specifically created powered-off Hyper-V VM'}
}finally{if($probeVm){Get-VM -Id $probeVm.Id -ErrorAction Stop|Remove-VM -Force -ErrorAction Stop}}
if(!$node.Processor -or $node.Threads -lt 1 -or $node.HostName -ne [Environment]::MachineName -or $node.CPU -lt 0 -or $node.CPU -gt 100 -or $node.Used -le 0 -or $node.Used -gt $node.RAM -or !$node.Adapters.Count -or !$node.Docker -or !$node.HyperV){throw 'Incomplete real local system metrics'}
$containerCount=$null
if ($node.Docker -eq '로컬 엔진 연결됨') {
    if ($null -eq $node.Containers) {throw 'The list from a connected Docker engine must be an array'}
    $containerCount=$node.Containers.Count
} elseif ($null -ne $node.Containers) {throw 'An unavailable Docker engine must not report a count'}
$os=Get-CimInstance Win32_OperatingSystem
if($node.RAM -ne ([int64]$os.TotalVisibleMemorySize*1024)){throw 'Installed server memory measurement differs from Windows'}
[CzWindow]::Click($win,112)
$null=Wait-For {[CzWindow]::Read($win,4) -eq '시스템 관리'} 'system page'
[CzWindow]::Click($win,40)
$null=Wait-For {$v=[CzWindow]::Read($win,42);$v.Contains('CPU 사용률') -and $v.Contains('Hyper-V') -and $v.Contains($node.Adapters[0].Name)} 'real system and optional engines in UI'
if($round -eq 1){Save-Window $win 'system-monitor'}
$scan=Join-Path $fixture '폴더 분석';$sub=Join-Path $scan '하위';$null=[IO.Directory]::CreateDirectory($sub)
foreach($f in @((Join-Path $scan '하나.txt'),(Join-Path $sub '둘.txt'))){[IO.File]::WriteAllText($f,'same-size-same-bytes')}
[IO.File]::WriteAllText((Join-Path $scan '다른.txt'),'not the duplicated contents')
$prior=(Get-ChildItem -File -Recurse -LiteralPath $scan|Get-FileHash).Hash -join '|'
$use=Library @('analyze-folder',$scan)
if($use.Files -ne 3 -or $use.DuplicateGroups -ne 1 -or $use.Duplicates[0].Count -ne 2 -or $use.Largest[0].Name -ne '다른.txt'){throw 'Wrong size or duplicate report'}
[CzWindow]::Click($win,41);Select-TestFolder $win $scan
$null=Wait-For {$v=[CzWindow]::Read($win,42);$v.Contains('1개 묶음') -and $v.Contains('다른.txt') -and $v.Contains('둘.txt')} 'chosen folder, large and duplicate files in UI'
if(((Get-ChildItem -File -Recurse -LiteralPath $scan|Get-FileHash).Hash -join '|') -ne $prior){throw 'Analysis modified original data'}
if($round -eq 1){Save-Window $win 'folder-analysis'}
$versions=@(Library @('file-versions','file.txt'))
$oldRow=@($versions|Where-Object ID -eq $older)
if($versions.Count -lt 2 -or $oldRow.Count -ne 1){throw 'Missing previously verified backup versions'}
[CzWindow]::Click($win,113)
$null=Wait-For {[CzWindow]::Read($win,4) -eq '백업 파일 버전'} 'file version history page'
[CzWindow]::Set($win,43,'file.txt');[CzWindow]::Click($win,45)
$null=Wait-For {[CzWindow]::ListRows($win,44).Count -eq $versions.Count -and [CzWindow]::IsWindowEnabled([CzWindow]::Item($win,46))} 'same versions via installed window'
$which=[array]::IndexOf([object[]]$versions.ID,$older)
if([CzWindow]::Send([CzWindow]::Item($win,44),0x186,[IntPtr]$which,[IntPtr]::Zero).ToInt64() -ne $which){throw 'Failed to select old version'}
$target=Join-Path $fixture '고른 복원 위치';$null=[IO.Directory]::CreateDirectory($target)
[IO.File]::WriteAllText((Join-Path $target 'file.txt'),'keep existing')
[CzWindow]::Click($win,46);Select-TestFolder $win $target
$null=Wait-For {[CzWindow]::Read($win,21).Contains('복원한 파일')} 'one-file restore completed in UI'
$copies=@(Get-ChildItem -LiteralPath $target -Filter file.txt -File -Recurse|Where-Object DirectoryName -ne $target)
if($copies.Count -ne 1 -or (Get-FileHash -LiteralPath $copies[0].FullName).Hash -ne $oldRow[0].Record.sha256 -or [IO.File]::ReadAllText((Join-Path $target 'file.txt')) -ne 'keep existing'){throw 'Single-file restore or original preservation failed'}
if($round -eq 1){Save-Window $win 'file-versions'}
. "$PSScriptRoot/windows-readable.ps1"
Test-ReadableDashboard $win $true @()|ConvertTo-Json -Depth 4|Set-Content 'layout-results.json' -Encoding utf8
[CzWindow]::Click($win,111)
$null=Wait-For {[CzWindow]::Read($win,4) -eq '연결된 디스크' -and [CzWindow]::Read($win,107).Contains('켜짐') -and [CzWindow]::Read($win,108).Contains('켜짐')} 'all original Korean menu labels and enabled states'
if($round -eq 1){Save-Window $win 'readable-home'}
[ordered]@{round=$round;cpu=$node.CPU;memory=$node.RAM;adapters=$node.Adapters.Count;docker=$node.Docker;hyperv=$node.HyperV;containers=$containerCount;virtualMachines=$node.VMs.Count;identifiedTestVM=($null -ne $probeVm);files=$use.Files;duplicateGroups=$use.DuplicateGroups;versions=$versions.Count;restoredSha=$oldRow[0].Record.sha256;rateSamples=@($node.Adapters|Where-Object {$null -ne $_.Rx -and $null -ne $_.Tx}).Count;nativeUI=$true;preserved=$true}|ConvertTo-Json -Depth 4|Set-Content 'management-results.json' -Encoding utf8
