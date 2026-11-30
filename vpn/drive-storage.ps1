# Loaded with the native Windows Storage provider. Discovery only reads device metadata.
$WarningPreference='SilentlyContinue'
function LocalDisk($disk) {
    $bus=[int]$disk.CimInstanceProperties['BusType'].Value
    return ($bus -in 1,2,3,4,7,8,10,11,12,13,14,15,16,17,18,19)
}
function VolumeKey($v) {
    $key=[string]$v.Path
    if(-not $key){$key=[string]$v.UniqueId}
    return $key
}
function DriveInventory {
    $disks=@(Get-Disk | Where-Object {LocalDisk $_})
    $parts=@(Get-Partition -ErrorAction Stop)
    $volumes=@(Get-Volume -ErrorAction Stop)
    $mode=@{};$poolDisks=@{};$seenPhysical=@{};$seenVolumes=@{}
    $rows=New-Object 'System.Collections.Generic.List[object]'
    [uint64]$raw=0;[uint64]$usable=0;[uint64]$free=0
    $ss=@(Get-StorageSubSystem -ErrorAction SilentlyContinue | Where-Object {$_.FriendlyName -like 'Windows Storage*' -or $_.Model -eq 'Windows Storage'})
    foreach($pool in @($ss|Get-StoragePool|Where-Object {-not $_.IsPrimordial -and -not $_.IsClustered})){
        foreach($vd in @($pool|Get-VirtualDisk)){
            $kind=[string]$vd.ResiliencySettingName
            if($kind -eq 'Mirror' -and $vd.NumberOfDataCopies -eq 3){$kind='TripleMirror'}
            elseif($kind -eq 'Mirror' -and $vd.NumberOfDataCopies -eq 2 -and $vd.NumberOfColumns -eq 2){$kind='StripedMirror'}
            elseif($kind -eq 'Parity' -and $vd.PhysicalDiskRedundancy -eq 2){$kind='DualParity'}
            foreach($disk in @($vd|Get-Disk -ErrorAction SilentlyContinue)){$mode[[string]$disk.Number]=$kind}
        }
        foreach($pd in @($pool|Get-PhysicalDisk)){
            $key=[string]$pd.UniqueId
            $lost=13 -in @($pd.CimInstanceProperties['OperationalStatus'].Value)
            if(-not $key -or $poolDisks.ContainsKey($key)){continue}
            $poolDisks[$key]=$true
            $rows.Add([ordered]@{type='member';id=$key;name=[string]$pd.FriendlyName;layout='Member';pool=[string]$pool.FriendlyName;size=[uint64]$pd.Size;present=(-not $lost);system=$false;eligible=$false})
            if(-not $lost){$raw+=[uint64]$pd.Size}
        }
    }
    $eligible=@{}
    foreach($p in @($ss|Get-PhysicalDisk|Where-Object CanPool)) {
        if($p.UniqueId -and [int]$p.CimInstanceProperties['HealthStatus'].Value -eq 0){$eligible[[string]$p.UniqueId]=$true}
    }
    foreach($disk in $disks){
        $number=[string]$disk.Number;$id=[string]$disk.UniqueId
        $isSpaces=[int]$disk.CimInstanceProperties['BusType'].Value -eq 16 -or $mode.ContainsKey($number)
        $layout=if($mode.ContainsKey($number)){$mode[$number]}elseif($isSpaces){'Spaces'}else{'Standalone'}
        $system=[bool]($disk.IsBoot -or $disk.IsSystem)
        $blank=($id -and -not $system -and -not $disk.IsOffline -and -not $disk.IsReadOnly -and -not $isSpaces -and $disk.PartitionStyle -eq 'RAW' -and $disk.NumberOfPartitions -eq 0)
        if($id -and $poolDisks.ContainsKey($id)){continue}
        $physicalKey=if($id){$id}else{'number-'+$number}
        if(-not $system -and -not $isSpaces -and -not $seenPhysical.ContainsKey($physicalKey)){$raw+=[uint64]$disk.Size;$seenPhysical[$physicalKey]=$true}
        $rows.Add([ordered]@{type='disk';id=$id;number=$disk.Number;name=[string]$disk.FriendlyName;layout=$layout;size=[uint64]$disk.Size;system=$system;blank=[bool]$blank;eligible=[bool]($blank -and $eligible.ContainsKey($id));offline=[bool]$disk.IsOffline;present=$true})
        foreach($part in @($parts|Where-Object DiskNumber -eq $disk.Number)){
            if($part.IsHidden -or $part.IsSystem){continue}
            $paths=@($part.AccessPaths)
            foreach($vol in $volumes){
                $key=VolumeKey $vol
                if(-not $key -or $seenVolumes.ContainsKey($key) -or -not $vol.FileSystem -or $vol.Size -le 0){continue}
                if($vol.Path -notin $paths -and $key -notin $paths){continue}
                $seenVolumes[$key]=$true
                $mounts=@($paths|Where-Object {$_ -match '^[A-Za-z]:\\' })
                $root=if($vol.DriveLetter -and [int][char]$vol.DriveLetter -ne 0){[string]$vol.DriveLetter+':\'}elseif($mounts.Count){[string]$mounts[0]}else{''}
                if(-not $system -and -not $disk.IsOffline -and -not $vol.Offline -and $root){$usable+=[uint64]$vol.Size;$free+=[uint64]$vol.SizeRemaining}
                $rows.Add([ordered]@{type='volume';id=$key;disk=$id;number=$disk.Number;name=[string]$vol.FileSystemLabel;layout=$layout;filesystem=[string]$vol.FileSystem;root=$root;size=[uint64]$vol.Size;free=[uint64]$vol.SizeRemaining;system=$system;present=$true;offline=[bool]$disk.IsOffline})
            }
        }
    }
    [ordered]@{rows=$rows.ToArray();raw=$raw;usable=$usable;free=$free}
}

function BlankDisk([string]$id) {
    if(-not $id){throw '디스크 식별자가 없습니다.'}
    $d=Exactly @(Get-Disk|Where-Object UniqueId -eq $id) '선택한 디스크 연결과 식별자를 다시 확인하세요.'
    if(-not (LocalDisk $d) -or [int]$d.CimInstanceProperties['BusType'].Value -eq 16 -or $d.IsSystem -or $d.IsBoot -or $d.IsOffline -or $d.IsReadOnly -or $d.PartitionStyle -ne 'RAW' -or $d.NumberOfPartitions -ne 0){throw '준비할 수 있는 대상은 온라인 상태인 빈 로컬 RAW 디스크뿐입니다. 기존 파티션이 있는 디스크는 개별 볼륨으로 사용하세요.'}
    return $d
}
function NewDataDrive {
    $ids=@($r.disks);$layout=[string]$r.layout
    if($ids.Count -ne @($ids|Sort-Object -Unique).Count -or $ids.Count -lt 1){throw '서로 다른 빈 디스크를 선택하세요.'}
    $geometry=$driveProfiles[$layout]
    if(!$geometry -or $ids.Count -lt $geometry.Minimum -or ($layout -eq 'Standalone' -and $ids.Count -ne 1)){throw '선택한 보호 방식에 필요한 빈 디스크 수를 확인하세요.'}
    if(([string]$r.requestId) -notmatch '^[0-9a-fA-F]{32}$'){throw '디스크 준비 요청 식별자를 확인하세요.'}
    $key='drive-setup-'+$r.requestId
    $plan=ReadPlan $key
    if($plan){
        if($plan.layout -ne $layout -or (@($plan.disks|Sort-Object) -join '|') -ne (@($ids|Sort-Object) -join '|') -or [uint64]$plan.gib -ne [uint64]$r.gib){throw '다른 선택에 같은 준비 요청 번호를 사용할 수 없습니다.'}
        if($plan.state -eq 'Ready'){return $plan}
        throw ("이전 준비 단계 · "+$plan.state+". 디스크 목록과 Windows 디스크 관리에서 기존 작업 결과를 확인하세요. 같은 디스크를 다시 포맷하지 않습니다.")
    }
    $selected=@(foreach($id in $ids){BlankDisk $id})
    if($null -ne $r.expectedSizes){
        if($r.expectedSizes.Count -ne $selected.Count){throw '확인한 디스크 개수가 달라졌습니다. 다시 선택하세요.'}
        for($i=0;$i -lt $selected.Count;$i++){
            if([uint64]$r.expectedSizes[$i] -ne [uint64]$selected[$i].Size){throw '확인한 디스크 용량이 달라졌습니다. 다시 선택하세요.'}
        }
    }
    $space=Get-DrivePlan @($selected|ForEach-Object {$_.Size}) $layout ([uint64]$r.gib)
    if($space.Problem){throw $space.Problem}
    $bytes=[uint64]$space.RequestedBytes
    $physical=@()
    if($layout -ne 'Standalone'){
        $ss=Subsystem
        $candidates=@($ss|Get-PhysicalDisk)
        $physical=@(foreach($d in $selected){
            $pd=Exactly @($candidates|Where-Object UniqueId -eq $d.UniqueId) '저장소 공간에 추가할 디스크를 확인할 수 없습니다.'
            if(-not (BlankCandidate $pd)){throw '선택한 디스크를 Windows 저장소 공간에 추가할 수 없습니다.'}
            $pd
        })
    }
    $name='ChaZeum-'+$layout+'-'+([string]$r.requestId).Substring(0,10)
    $plan=[pscustomobject]@{pool=$key;name=$name;layout=$layout;disks=$ids;gib=[uint64]$r.gib;state='Selected';volume='';drive='';usableBytes=[uint64]0}
    SavePlan $plan
    try {
        if($layout -ne 'Standalone'){
            $pool=New-StoragePool -FriendlyName $name -StorageSubSystemUniqueId $ss.UniqueId -PhysicalDisks $physical -ErrorAction Stop
            $plan.state='PoolCreated';SavePlan $plan
            $argsVD=@{StoragePoolUniqueId=$pool.UniqueId;FriendlyName=$name;ResiliencySettingName=$geometry.Native;ProvisioningType='Fixed';NumberOfColumns=$geometry.Columns;ErrorAction='Stop'}
            if($geometry.Copies){$argsVD.NumberOfDataCopies=$geometry.Copies}else{$argsVD.PhysicalDiskRedundancy=$geometry.Faults}
            if($bytes){$argsVD.Size=$bytes}else{$argsVD.UseMaximumSize=$true}
            $vd=New-VirtualDisk @argsVD
            $plan.state='VirtualDiskCreated';SavePlan $plan
            $until=[datetime]::UtcNow.AddSeconds(25)
            do{$found=@($vd|Get-Disk -ErrorAction SilentlyContinue);if($found.Count -eq 1){break};Start-Sleep -Milliseconds 500}while([datetime]::UtcNow -lt $until)
            $target=Exactly $found '새 가상 디스크가 Windows에 나타나는지 확인하세요.'
        }else{$target=BlankDisk $ids[0]}
        if($target.IsBoot -or $target.IsSystem -or $target.PartitionStyle -ne 'RAW' -or $target.NumberOfPartitions -ne 0){throw '준비 중 대상 상태가 변경됐습니다.'}
        $target=$target|Initialize-Disk -PartitionStyle GPT -PassThru -ErrorAction Stop
        $plan.state='Initialized';SavePlan $plan
        if($layout -eq 'Standalone' -and $bytes){$part=$target|New-Partition -Size $bytes -AssignDriveLetter -ErrorAction Stop}
        else{$part=$target|New-Partition -UseMaximumSize -AssignDriveLetter -ErrorAction Stop}
        $plan.state='PartitionCreated';SavePlan $plan
        # Only the new partition object returned above may be formatted by this operation.
        $unit=4096
        while(([decimal]$part.Size / $unit) -ge 4294967295 -and $unit -lt 2097152){$unit*=2}
        $vol=$part|Format-Volume -FileSystem NTFS -AllocationUnitSize $unit -NewFileSystemLabel 'ChaZeum' -Confirm:$false -ErrorAction Stop
        $plan.usableBytes=[uint64]$vol.Size;$plan.volume=VolumeKey $vol;$plan.drive=[string]$part.DriveLetter+':';$plan.state='Ready'
        SavePlan $plan
        return $plan
    }catch{throw ("디스크 준비 단계 "+$plan.state+" · "+$_.Exception.Message)}
}
