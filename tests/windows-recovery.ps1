# Run with the actual installed server on a fresh hosted machine. All writable disks below
# are images created here or a new virtual disk returned by this particular storage pool.
$ErrorActionPreference='Stop'
if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Disposable Windows VM required'}
. "$PSScriptRoot/windows-fixture-disks.ps1"
$app=Join-Path $env:ProgramFiles 'ChaZeumNAS6-Preview/Server/ChaZeumVPN.exe'
if((Get-Service 'ChaZeumNAS6Server').Status -ne 'Running' -or (Get-Service 'ChaZeumNAS6Client' -ErrorAction SilentlyContinue)){throw 'Server-only setup required'}
function Recovery([hashtable]$body,[switch]$ExpectFailure,[string[]]$Arguments=@("recovery")){
    $i=[Diagnostics.ProcessStartInfo]::new()
    $i.FileName=$app;foreach($arg in $Arguments){$i.ArgumentList.Add($arg)};$i.UseShellExecute=$false;$i.CreateNoWindow=$true
    $i.RedirectStandardInput=$true;$i.RedirectStandardOutput=$true;$i.RedirectStandardError=$true
    $i.StandardInputEncoding=[Text.UTF8Encoding]::new($false)
    $i.StandardOutputEncoding=[Text.Encoding]::UTF8;$i.StandardErrorEncoding=[Text.Encoding]::UTF8
    $p=[Diagnostics.Process]::Start($i)
    try{
        $out=$p.StandardOutput.ReadToEndAsync();$err=$p.StandardError.ReadToEndAsync()
        $p.StandardInput.Write(($body|ConvertTo-Json -Compress));$p.StandardInput.Close()
        if(-not $p.WaitForExit(250000)){throw "Timed out waiting for $($body.action)"}
        $msg=$err.GetAwaiter().GetResult()
        if($ExpectFailure){if($p.ExitCode -eq 0){throw "Accepted unsafe input to $($body.action)"};return}
        if($p.ExitCode -ne 0){throw "$($body.action) failed: $msg"}
        $reply=$out.GetAwaiter().GetResult();if($reply){return ($reply|ConvertFrom-Json -Depth 12)}
    }finally{$p.Dispose()}
}
function Await-State([scriptblock]$test,[string]$why,[int]$seconds=150){
    $until=[datetime]::UtcNow.AddSeconds($seconds)
    do{
        $conditionResult=& $test
        if($conditionResult){return $conditionResult}
        Start-Sleep -Milliseconds 750
    }while([datetime]::UtcNow -lt $until)
    Get-Process -Name 'ChaZeumVPN','powershell' -ErrorAction SilentlyContinue | Select-Object Id,SessionId,ProcessName,MainWindowTitle | Format-Table | Out-Host
    if('ChaZeumTestDialogs' -as [type]){[ChaZeumTestDialogs]::VisibleText()|ForEach-Object {Write-Host $_}}
    if('CzWindow' -as [type]) {
        $board=[CzWindow]::FindWindow('ChaZeumNAS64DashboardServer','차즘 NAS 6.4 · 서버용')
        if([CzWindow]::IsWindowVisible($board)){Write-Host ('Dashboard: '+[CzWindow]::Read($board,4)+'; '+[CzWindow]::Read($board,21));[CzWindow]::ListRows($board,32)|ForEach-Object {Write-Host $_}}
        foreach($title in @('차즘 NAS · RAID 쉽게 설정','차즘 NAS · 빈 디스크 처음 쓰기')){
            $form=[CzRecoveryUI]::ByTitle($title)
            if([CzWindow]::IsWindowVisible($form)){Write-Host ([CzRecoveryUI]::DialogDetails($form))}
        }
    }
    throw "Timed out: $why"
}
$n=[int]$env:CZ_TEST_ROUND
$style=if($n%2){'Mirror'}else{'Parity'}
. "$PSScriptRoot/windows-drives.ps1"
. "$PSScriptRoot/windows-recovery-ui.ps1"
. "$PSScriptRoot/windows-easy-storage.ps1"
$driveEvidence=Test-DataDrives
$images=@(New-RecoveryDiskImages)
if($images.Count -ne 4 -or @($images|Where-Object {$_.Physical.CanPool}).Count -ne 4){throw 'Four separate blank disks required'}
$create=@{action='drive-prepare';layout=$style;disks=@($images[0..2]|ForEach-Object {$_.Physical.UniqueId});gib=2;requestId=[guid]::NewGuid().ToString('N')}
$ready=Recovery $create
if($ready.state -ne 'Ready' -or $ready.disks.Count -ne 3 -or -not $ready.volume){throw 'Installed software did not prepare the selected disks'}
$name=$ready.name;$letter=$ready.drive
$pool=Get-StoragePool -FriendlyName $name
$vd=$pool|Get-VirtualDisk
$disk=$vd|Get-Disk
if($disk.IsBoot -or $disk.IsSystem -or $disk.Size -ne 2GB -or $vd.ResiliencySettingName -ne $style -or (Get-Volume -DriveLetter $letter[0]).FileSystem -ne 'NTFS'){throw 'Windows volume does not agree with the chosen layout'}
$c=Recovery @{action='drive-list'}
if(@($c.rows|Where-Object {$_.type -eq 'member' -and $_.id -in $create.disks}).Count -ne 3 -or @($c.rows|Where-Object {$_.type -eq 'volume' -and $_.id -eq $ready.volume -and $_.layout -eq $style}).Count -ne 1){throw 'Inventory did not distinguish all three physical pool members and their data volume'}
$driveEvidence.poolLayout=$style
$driveEvidence|ConvertTo-Json -Depth 5|Set-Content -LiteralPath 'drive-results.json' -Encoding utf8
$root=$letter+'\'
$docs=Join-Path $root '강의 자료'
$null=[IO.Directory]::CreateDirectory($docs)
$leaf='자료 한글.bin';$doc=Join-Path $docs $leaf
$data=[byte[]]::new(4MB)
[Security.Cryptography.RandomNumberGenerator]::Fill($data);[IO.File]::WriteAllBytes($doc,$data)
Set-Content -LiteralPath $doc -Stream 'cz-marker' -Value 'extra stream' -NoNewline
$acl=Get-Acl -LiteralPath $doc;$acl.SetAccessRuleProtection($true,$true);Set-Acl -LiteralPath $doc -AclObject $acl
$expectedAcl=(Get-Acl -LiteralPath $doc).GetSecurityDescriptorSddlForm([Security.AccessControl.AccessControlSections]::Access)
$before=(Get-FileHash -LiteralPath $doc).Hash
$kept=Join-Path $root 'live.bin';[IO.File]::WriteAllBytes($kept,$data)
$work=Join-Path $env:RUNNER_TEMP ('cz-restore-'+[guid]::NewGuid().ToString('N'))
$null=[IO.Directory]::CreateDirectory($work)
$volume=@((Recovery @{action='volumes'}).volumes|Where-Object drive -eq $letter)
if($volume.Count -ne 1){throw 'The new test volume was not uniquely visible'}
$snap=(Recovery @{action='snapshot-create';volume=$volume[0].id}).snapshot
if(-not $snap.id -or $snap.volume -ne $volume[0].id){throw 'Snapshot creation did not return the correct volume'}
[IO.File]::WriteAllText($doc,"live version $n")
$liveHash=(Get-FileHash -LiteralPath $doc).Hash
$deleted=Join-Path $docs 'new-after-snapshot.txt';[IO.File]::WriteAllText($deleted,'newer file')
$vd=$pool|Get-VirtualDisk
$used=@($vd|Get-PhysicalDisk)
$member=@($images|Where-Object {$_.Physical.UniqueId -in $used.UniqueId})[0]
$other=@($images|Where-Object {$_.Physical.UniqueId -in $used.UniqueId -and $_.Path -ne $member.Path})[0]
if(-not $member -or -not $other -or $images[3].Physical.UniqueId -in $used.UniqueId){throw 'Unable to identify a member and separate spare'}
$request=@{action='raid-start';pool=$pool.UniqueId;failed=$member.Physical.UniqueId;spare=$images[3].Physical.UniqueId}
Recovery $request -ExpectFailure
$originalID=$request.failed
$null=Dismount-DiskImage -ImagePath $member.Path
$bad=Await-State { $v=$pool|Get-VirtualDisk;if($v.HealthStatus -ne 'Healthy'){return $v} } 'observable array degradation after physical disconnection'
if((Get-FileHash -LiteralPath $kept).Hash -ne $before){throw 'Live file unreadable following member loss'}
# A disconnected member can acquire a pool placeholder GUID. Prove identity by
# accounting for every surviving original disk before selecting that placeholder.
$remaining=@($images[0..2]|Where-Object Path -ne $member.Path|ForEach-Object {$_.Physical.UniqueId})
$missing=Await-State {
    $inventory=@($pool|Get-PhysicalDisk)
    $absent=@($inventory|Where-Object {$_.UniqueId -notin $remaining -and 13 -in $_.CimInstanceProperties['OperationalStatus'].Value})
    if($inventory.Count -eq 3 -and @($inventory|Where-Object UniqueId -in $remaining).Count -eq 2 -and $absent.Count -eq 1){return $absent[0]}
} 'the unique disconnected member after identifying both surviving originals'
$request.failed=$missing.UniqueId
$null=Await-State {
    $catalog=Recovery @{action='raid-list'}
    $row=@($catalog.pools|Where-Object id -eq $pool.UniqueId)[0]
    $ok=@($row.disks|Where-Object {$_.id -eq $request.failed -and $_.failed}).Count -eq 1 -and @($catalog.candidates|Where-Object id -eq $request.spare).Count -eq 1
    if(-not $ok){Write-Host ("Expected " + ($request|ConvertTo-Json -Compress) + " observed " + ($catalog|ConvertTo-Json -Depth 8 -Compress))}
    return $ok
} 'a failed member and the exact blank spare in the application inventory' 40
Recovery @{action='raid-start';pool=$request.pool;failed=$request.failed;spare=$other.Physical.UniqueId} -ExpectFailure
$guiRAID=$false;$guiSnapshot=$false
if($n -eq 1){
    $guiRAID=Test-RecoveryDashboard
}else{
    $started=Recovery $request
    if($started.state -ne 'Repairing'){throw 'Missing persistent repair plan'}
}
$healthy=Await-State {
    $v=$pool|Get-VirtualDisk
    if($v.HealthStatus -eq 'Healthy' -and (@($v.OperationalStatus) -join ',') -eq 'OK'){return $v}
} 'a healthy redundant volume with completed storage repair' 300
if((Recovery $request).state -ne 'Repairing'){throw 'Resuming the same repair lost the persistent operation'}
$request.action='raid-finish'
$done=Recovery $request
if($done.state -ne 'Complete' -or (Recovery $request).state -ne 'Complete'){throw 'Rebuild did not persist an idempotent completion'}
$members=@($pool|Get-PhysicalDisk)
if($originalID -in $members.UniqueId -or $request.failed -in $members.UniqueId -or $request.spare -notin $members.UniqueId -or ($pool|Get-VirtualDisk).HealthStatus -ne 'Healthy'){throw 'Native final membership or health differs'}
if((Get-FileHash -LiteralPath $kept).Hash -ne $before){throw 'Live data changed after rebuild'}
if(-not @((Recovery @{action='snapshots';volume=$volume[0].id}).snapshots|Where-Object id -eq $snap.id).Count){throw 'The pre-failure snapshot is missing'}
$restore=@{action='snapshot-restore';volume=$volume[0].id;snapshot=$snap.id;source='강의 자료';destination=$work}
$invalid=$restore.Clone();$invalid.source='..\Windows';Recovery $invalid -ExpectFailure
$invalid=$restore.Clone();$invalid.destination=$docs;Recovery $invalid -ExpectFailure
$invalid=$restore.Clone();$invalid.snapshot=([guid]::NewGuid().ToString('B'));Recovery $invalid -ExpectFailure
$v=Recovery $restore
$outFile=Join-Path $v.path $leaf
if($v.files -ne 1 -or $v.bytes -ne 4MB -or (Get-FileHash -LiteralPath $outFile).Hash -ne $before){throw 'The restored file is not the snapshot version'}
if((Get-Content -LiteralPath $outFile -Stream cz-marker -Raw) -ne 'extra stream' -or (Get-Acl -LiteralPath $outFile).GetSecurityDescriptorSddlForm([Security.AccessControl.AccessControlSections]::Access) -ne $expectedAcl){throw 'Restored file stream or Windows permissions changed'}
if((Get-FileHash -LiteralPath $doc).Hash -ne $liveHash -or (Test-Path -LiteralPath (Join-Path $v.path 'new-after-snapshot.txt'))){throw 'Live file or snapshot boundaries changed'}
$restore.source='.'
$all=Recovery $restore
if((Get-FileHash -LiteralPath (Join-Path $all.path 'live.bin')).Hash -ne $before -or $all.files -lt 2){throw 'Volume-root restore failed'}
if($n -eq 1){$guiSnapshot=Test-SnapshotWindow}
$policy=(Recovery @{action='snapshots';volume=$volume[0].id}).policy
if($policy.hours -ne 0){throw 'Automatic snapshots enabled without consent'}
$null=Recovery @{action='snapshot-policy';volume=$volume[0].id;hours=1}
$automatic=Await-State {
    $listing=Recovery @{action='snapshots';volume=$volume[0].id}
    if($listing.policy.problem){throw $listing.policy.problem}
    if($listing.policy.snapshot -and $listing.policy.snapshot -ne $snap.id -and $listing.policy.snapshot -in $listing.snapshots.id){return $listing.policy}
} 'the installed server service to capture the opted-in volume' 90
Restart-Service -Name 'ChaZeumNAS6Server' -ErrorAction Stop
$again=Recovery @{action='snapshots';volume=$volume[0].id}
if($again.policy.snapshot -ne $automatic.snapshot -or $again.policy.hours -ne 1 -or $again.snapshots.Count -ne 2){throw 'Schedule or restore points changed across service restart'}
$off=Recovery @{action='snapshot-policy';volume=$volume[0].id;hours=0}
if($off.policy.hours -ne 0 -or $snap.id -notin $off.snapshots.id){throw 'Disabling the schedule lost a manual restore point'}
[ordered]@{round=$n;guiRAID=$guiRAID;guiSnapshot=$guiSnapshot;layout=$style;membersBefore=3;scheduled=$true;scheduledRestart=$true;lostStatus=($bad.OperationalStatus -join ',');finalHealth=($pool|Get-VirtualDisk).HealthStatus.ToString();replaced=$true;vss=$true;liveHash=$before;restoredHash=(Get-FileHash -LiteralPath $outFile).Hash;liveChangesPreserved=$true;alternateStream=$true;permissions=$true;volumeRestore=$true;guardTests=5}|ConvertTo-Json|Set-Content -LiteralPath 'recovery-results.json' -Encoding utf8
Test-EasyRaid | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath 'easy-storage-results.json' -Encoding utf8

. "$PSScriptRoot/windows-advanced-storage.ps1"
$advanced=switch($n){
    3 {Test-AdvancedProtection 'StripedMirror' '스트라이프 미러' 'Mirror' 4 2 2 1}
    5 {Test-AdvancedProtection 'TripleMirror' '3중 미러' 'Mirror' 5 1 3 2}
    7 {Test-AdvancedProtection 'DualParity' '이중 패리티' 'Parity' 7 7 0 2}
}
if($advanced){$advanced|ConvertTo-Json -Depth 4|Set-Content -LiteralPath 'advanced-storage.json' -Encoding utf8}
