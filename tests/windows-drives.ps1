# This file is invoked only by the disposable hosted Windows recovery test.
function Select-FixtureDrive([string]$path,[char]$letter){
    $disk=Get-DiskImage -ImagePath $path|Get-Disk
    if($disk.IsBoot -or $disk.IsSystem -or (Get-Volume -DriveLetter $letter -ErrorAction SilentlyContinue)){throw 'Unsafe fixture drive-letter change'}
    $p=@($disk|Get-Partition|Where-Object {$_.Type -eq 'Basic'})
    if($p.Count -ne 1){throw 'Expected one data partition on the attached fixture disk image'}
    $p[0]|Set-Partition -NewDriveLetter $letter -ErrorAction Stop
}
function Find-DriveRow($inventory,[string]$type,[string]$id){
    $r=@($inventory.rows|Where-Object {$_.type -eq $type -and $_.id -eq $id})
    if($r.Count -eq 1){return $r[0]}
}
function Test-DataDrives {
    $initial=Recovery @{action='drive-list'}
    $original=Recovery @{} -Arguments @('library','get')
    $evidence=[ordered]@{round=$n;standalone=$false;dataPreserved=$false;idempotent=$false;letterReuseSafe=$false;realSMB=$false;rawDelta=0;guards=0;guiHotplug=$false;guiWizard=$false;largeDisks=0;largeRawBytes=0;poolLayout=''}
    $board=Get-DriveBoard
    $fixtures=@(New-RecoveryDiskImages -Count 2)
    $one=$fixtures[0];$two=$fixtures[1];$id=$one.Physical.UniqueId;$other=$two.Physical.UniqueId
    $seen=Await-State {$v=Recovery @{action='drive-list'};if((Find-DriveRow $v disk $id).blank -and (Find-DriveRow $v disk $other).blank){return $v}} 'both directly attached independent RAW disks'
    $evidence.rawDelta=[uint64]$seen.raw-[uint64]$initial.raw
    if($evidence.rawDelta -ne 12GB){throw "Attached 6GiB + 6GiB; raw space changed by $($evidence.rawDelta)"}
    if((Recovery @{} -Arguments @('library','get')).revision -ne $original.revision){throw 'Read-only hotplug changed saved settings'}
    $null=Await-State {([CzWindow]::ListRows($board,32) -like ("디스크 "+$one.Number+" *빈 디스크")).Count -eq 1} 'automatic disk arrival without a refresh click' 45
    if([CzWindow]::Send([CzWindow]::Item($board,32),0x188,[IntPtr]::Zero,[IntPtr]::Zero).ToInt64() -ne -1){throw 'A disk was auto-selected'}
    $wrongSize=@{action='drive-prepare';layout='Standalone';disks=@($id);expectedSizes=@(1);gib=0;requestId=[guid]::NewGuid().ToString('N')}
    Recovery $wrongSize -ExpectFailure
    if((Get-DiskImage -ImagePath $one.Path|Get-Disk).PartitionStyle -ne 'RAW'){throw 'Capacity drift initialized a drive'}
    Test-PlainSetup $board $one $id $other
    $evidence.guiWizard=$true
    $choose=@{action='drive-prepare';layout='Standalone';disks=@($id);gib=0;requestId=[guid]::NewGuid().ToString('N')}
    $journals=@(Get-ChildItem -LiteralPath (Join-Path (Split-Path $app) 'vault') -Filter 'rebuild-*.json'|ForEach-Object {Get-Content -Raw -LiteralPath $_.FullName|ConvertFrom-Json}|Where-Object {$_.state -eq 'Ready' -and $_.layout -eq 'Standalone' -and $_.disks.Count -eq 1 -and $_.disks[0] -eq $id})
    if($journals.Count -ne 1 -or $journals[0].pool -notmatch '^drive-setup-([a-f0-9]{32})$'){throw 'Missing persisted GUI request'}
    $choose.requestId=$matches[1]
    $bad=$choose.Clone();$bad.disks=@($id,$id);Recovery $bad -ExpectFailure
    $bad=$choose.Clone();$bad.layout='Mirror';Recovery $bad -ExpectFailure
    $bad=$choose.Clone();$bad.disks=@((Get-Disk|Where-Object IsBoot|Select-Object -First 1).UniqueId);Recovery $bad -ExpectFailure
    $v=Recovery $choose
    if($v.state -ne 'Ready' -or !$v.volume -or (Recovery $choose).volume -ne $v.volume){throw 'Single-disk preparation or replay failed'}
    $evidence.standalone=$true;$evidence.idempotent=$true
    $row=Find-DriveRow (Recovery @{action='drive-list'}) volume $v.volume
    if($row.root -ne ($v.drive+'\') -or $row.layout -ne 'Standalone' -or $row.size -lt 5GB){throw 'Existing independent volume not detected correctly'}
    $firstLetter=[char]$v.drive[0]
    $dir=Join-Path $row.root '내 자료';$null=[IO.Directory]::CreateDirectory($dir)
    $marker='내 NAS '+[guid]::NewGuid().ToString('N')
    $file=Join-Path $dir '원본.txt';[IO.File]::WriteAllText($file,$marker)
    $digest=(Get-FileHash -LiteralPath $file).Hash
    $bad=$choose.Clone();$bad.requestId=[guid]::NewGuid().ToString('N');Recovery $bad -ExpectFailure
    $bad.layout='Mirror';$bad.disks=@($id,$other);Recovery $bad -ExpectFailure
    $wrong=@{enabled=$true;folder=$dir;account=[Security.Principal.WindowsIdentity]::GetCurrent().Name;boundVolume='different'}
    Recovery @{revision=$original.revision;feature=$wrong} -Arguments @('library','set','files') -ExpectFailure
    Test-ChooseExistingFolder $board $row.root $dir $original $wrong.account
    $bound=(Get-SmbShare -Name 'CZ-Files').Path
    if($bound -eq $dir -or (Get-FileHash -LiteralPath (Join-Path $bound '원본.txt')).Hash -ne $digest){throw 'Shared folder was not mounted by volume identity'}
    $remote='\\localhost\CZ-Files\원본.txt'
    if((Get-FileHash -LiteralPath $remote).Hash -ne $digest){throw 'Shared folder cannot be read over real SMB'}
    $evidence.realSMB=$true
    $otherReq=$choose.Clone();$otherReq.disks=@($other);$otherReq.requestId=[guid]::NewGuid().ToString('N')
    $otherVol=Recovery $otherReq
    $otherFolder=Join-Path ($otherVol.drive+'\') '내 자료';$null=[IO.Directory]::CreateDirectory($otherFolder)
    [IO.File]::WriteAllText((Join-Path $otherFolder '원본.txt'),'different disk')
    $null=Await-State {([CzWindow]::ListRows($board,32) -like ('*'+$v.drive+'\*')).Count -eq 1} 'mounted volume appears in the live list' 45
    if($n -eq 1){Save-Window $board 'drives'}
    $null=Dismount-DiskImage -ImagePath $one.Path
    $null=Await-State {-not (Find-DriveRow (Recovery @{action='drive-list'}) volume $v.volume)} 'removed volume disappears'
    $null=Await-State {([CzWindow]::ListRows($board,32) -like ('*'+$v.drive+'\*')).Count -eq 0} 'dashboard detects removal without manual refresh' 50
    $evidence.guiHotplug=$true;[CzRecoveryUI]::Close($board)
    Select-FixtureDrive $two.Path $firstLetter
    if([IO.File]::ReadAllText((Join-Path ($v.drive+'\내 자료') '원본.txt')) -ne 'different disk'){throw 'Fixture did not reuse the old letter'}
    if([IO.File]::Exists($remote)){throw 'A replacement disk was incorrectly shared'}
    $null=Mount-DiskImage -ImagePath $one.Path
    $attached=Get-DiskImage -ImagePath $one.Path|Get-Disk
    $dataPartition=@($attached|Get-Partition|Where-Object Type -eq 'Basic')
    if($dataPartition.Count -eq 1 -and (-not $dataPartition[0].DriveLetter -or [int][char]$dataPartition[0].DriveLetter -eq 0)){
        $available=@(70..90|ForEach-Object {[char]$_}|Where-Object {$_ -notin @(Get-Volume).DriveLetter})[0]
        Select-FixtureDrive $one.Path $available
    }
    $new=Await-State {$r=Find-DriveRow (Recovery @{action='drive-list'}) volume $v.volume;if($r -and $r.root -and $r.root -ne ($v.drive+'\')){return $r}} 'original volume reconnects at another local letter' 60
    $null=Await-State {try{(Get-FileHash -LiteralPath $remote -ErrorAction Stop).Hash -eq $digest}catch{$false}} 'SMB serves the original volume after it reconnects'
    if((Get-FileHash -LiteralPath (Join-Path $new.root '내 자료\원본.txt')).Hash -ne $digest){throw 'Reconnecting modified existing data'}
    $evidence.dataPreserved=$true;$evidence.letterReuseSafe=$true;$evidence.guards=7
    $cfg=Recovery @{} -Arguments @('library','get')
    $null=Recovery @{revision=$cfg.revision;feature=$original.features.files} -Arguments @('library','set','files')
    foreach($f in $fixtures){$null=Dismount-DiskImage -ImagePath $f.Path}
    if($n -in 10,20){
        $before=Recovery @{action='drive-list'}
        $mib=[uint64][Math]::Floor(24000000000000/1MB)
        if($n -eq 20){
            $hdd=[uint64][Math]::Floor(32000000000000/1MB)
            $ssd=[uint64][Math]::Floor(8000000000000/1MB)
            $large=@(New-RecoveryDiskImages -Count 6 -MaximumMiB $hdd)+@(New-RecoveryDiskImages -Count 2 -MaximumMiB $ssd)
            $expectedRaw=(6*$hdd+2*$ssd)*1MB
        }else{$large=@(New-RecoveryDiskImages -Count 8 -MaximumMiB $mib);$expectedRaw=8*$mib*1MB}
        $after=Recovery @{action='drive-list'}
        foreach($img in $large){
            $r=Find-DriveRow $after disk $img.Physical.UniqueId
            if(-not $r.blank -or $r.size -ne $img.Physical.Size){throw 'Large raw device capacity or identity differs'}
        }
        $total=[uint64]$after.raw-[uint64]$before.raw
        if($total -ne $expectedRaw -or @($large.Physical.UniqueId|Sort-Object -Unique).Count -ne 8){throw 'Aggregate large-disk capacity differs from eight distinct native device sizes'}
        $evidence.largeDisks=8;$evidence.largeRawBytes=$total
        foreach($f in $large){$null=Dismount-DiskImage -ImagePath $f.Path}
    }
    return $evidence
}
