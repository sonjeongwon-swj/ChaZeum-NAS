$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$utf = [Text.UTF8Encoding]::new($false)
[Console]::InputEncoding = $utf
[Console]::OutputEncoding = $utf
$r = [Console]::In.ReadToEnd() | ConvertFrom-Json
function Exactly($items, [string]$errorText) {
    $a = @($items | Where-Object { $null -ne $_ })
    if ($a.Count -ne 1) { throw $errorText }
    return $a[0]
}
function Subsystem {
    Exactly @(Get-StorageSubSystem | Where-Object { $_.FriendlyName -like 'Windows Storage*' -or $_.Model -eq 'Windows Storage' }) '로컬 Windows 저장소 공간 공급자를 확인할 수 없습니다.'
}
function Pools {
    $ss = Subsystem
    @($ss | Get-StoragePool | Where-Object { -not $_.IsPrimordial -and -not $_.IsClustered })
}
function FailedMember($d) {
    $health = [int]$d.CimInstanceProperties['HealthStatus'].Value
    $ops = @($d.CimInstanceProperties['OperationalStatus'].Value)
    return ([int]$d.CimInstanceProperties['Usage'].Value -eq 4 -or $health -eq 2 -or @($ops | Where-Object { $_ -in 5,6,7,12,13,15,53282 }).Count -gt 0)
}
function Redundant($vd) {
    return ($vd.ResiliencySettingName -in 'Mirror','Parity')
}
function DriveRow($d) {
    [ordered]@{id=[string]$d.UniqueId; name=[string]$d.FriendlyName; serial=[string]$d.SerialNumber; size=[uint64]$d.Size; health=[string]$d.HealthStatus; status=(@($d.OperationalStatus) -join ', '); usage=[string]$d.Usage; failed=[bool](FailedMember $d)}
}
function BlankCandidate($pd) {
    if (-not $pd.CanPool -or [int]$pd.CimInstanceProperties['HealthStatus'].Value -ne 0 -or -not $pd.UniqueId) { return $false }
    # A disk number alone is not an identity; match an unpooled disk to its native unique ID.
    $ds=@(Get-Disk -ErrorAction Stop | Where-Object { $_.UniqueId -and $_.UniqueId.Trim() -eq $pd.UniqueId.Trim() })
    if ($ds.Count -ne 1) { return $false }
    $d=$ds[0]
    return (-not $d.IsBoot -and -not $d.IsSystem -and -not $d.IsReadOnly -and $d.PartitionStyle -eq 'RAW' -and $d.NumberOfPartitions -eq 0 -and $d.Size -eq $pd.Size)
}
function PlanPath([string]$id) {
    $hasher=[Security.Cryptography.SHA256]::Create()
    try { $key=[BitConverter]::ToString($hasher.ComputeHash($utf.GetBytes($id))).Replace('-','') } finally { $hasher.Dispose() }
    Join-Path $env:CZ_RECOVERY_VAULT ("rebuild-"+$key+".json")
}
function ReadPlan([string]$id) {
    $path=PlanPath $id
    if ([IO.File]::Exists($path)) { return ([IO.File]::ReadAllText($path,$utf) | ConvertFrom-Json) }
    return $null
}
function SavePlan($plan) {
    $path=PlanPath $plan.pool
    $tmp=$path+'.'+[guid]::NewGuid().ToString('N')+'.tmp'
    try {
        [IO.File]::WriteAllText($tmp,($plan | ConvertTo-Json -Compress),$utf)
        if ([IO.File]::Exists($path)) {
            # File.Replace requires a real backup path in Windows PowerShell 5.1.
            $backup=$tmp+'.bak'
            [IO.File]::Replace($tmp,$path,$backup)
            [IO.File]::Delete($backup)
        } else { [IO.File]::Move($tmp,$path) }
    } finally { if([IO.File]::Exists($tmp)){[IO.File]::Delete($tmp)} }
}
function PoolList {
    $rows=@(foreach($pool in @(Pools)) {
        $vols=@($pool | Get-VirtualDisk)
        $members=@($pool | Get-PhysicalDisk)
        [ordered]@{id=[string]$pool.UniqueId; name=[string]$pool.FriendlyName; health=[string]$pool.HealthStatus; readOnly=[bool]$pool.IsReadOnly;
            disks=@($members | ForEach-Object { DriveRow $_ }); plan=(ReadPlan $pool.UniqueId);
            volumes=@($vols | ForEach-Object { [ordered]@{name=[string]$_.FriendlyName; id=[string]$_.UniqueId; kind=[string]$_.ResiliencySettingName; health=[string]$_.HealthStatus; status=(@($_.OperationalStatus) -join ', ')} })}
    })
    $ss=Subsystem
    $candidates=@($ss | Get-PhysicalDisk | Where-Object { $_.CanPool -and (BlankCandidate $_) } | ForEach-Object {DriveRow $_})
    $jobs=@(Get-StorageJob | ForEach-Object { [ordered]@{name=$_.Name; state=[string]$_.JobState; percent=$_.PercentComplete} })
    [ordered]@{pools=$rows; candidates=$candidates; jobs=$jobs}
}
function WaitReplacement($pool, [string]$id) {
    $until=[datetime]::UtcNow.AddSeconds(25)
    do {
        $disks=@($pool|Get-PhysicalDisk|Where-Object UniqueId -eq $id)
        if ($disks.Count -eq 1 -and [int]$disks[0].CimInstanceProperties['HealthStatus'].Value -eq 0 -and 2 -in $disks[0].CimInstanceProperties['OperationalStatus'].Value) {return}
        Start-Sleep -Milliseconds 700
    } while([datetime]::UtcNow -lt $until)
    throw '교체 디스크가 풀에 준비될 때까지 기다린 후 같은 작업을 재개하세요.'
}
function RequestRepair($pool, $selected) {
    # Windows can expose the new membership before its extents are allocatable.
    # Re-read this exact virtual disk, including repairs already started by Windows.
    $until=[datetime]::UtcNow.AddSeconds(45)
    do {
        $vd=Exactly @($pool|Get-VirtualDisk|Where-Object UniqueId -eq $selected.UniqueId) '이 풀에서 복구할 볼륨을 확인할 수 없습니다.'
        $ops=@($vd.CimInstanceProperties['OperationalStatus'].Value)
        if ([int]$vd.CimInstanceProperties['HealthStatus'].Value -eq 0 -and $ops.Count -eq 1 -and $ops[0] -eq 2) {return}
        try {$vd|Repair-VirtualDisk -ErrorAction Stop;return} catch {$reason=$_.Exception.Message}
        Start-Sleep -Seconds 3
    } while([datetime]::UtcNow -lt $until)
    throw ("재구축 요청을 완료하지 못했습니다. 풀의 남은 용량과 교체 디스크를 확인하고 같은 작업을 재개하세요. Windows: "+$reason)
}
function Rebuild([bool]$finish) {
    if (-not $r.pool -or -not $r.failed -or -not $r.spare -or $r.failed -eq $r.spare) {throw '저장소 풀, 고장 디스크, 서로 다른 교체 디스크를 직접 선택하세요.'}
    $pool=Exactly @(Pools | Where-Object UniqueId -eq $r.pool) '선택한 로컬 저장소 풀이 없습니다.'
    if ($pool.IsReadOnly) {throw '저장소 풀이 읽기 전용입니다. 연결과 남은 디스크를 확인하세요.'}
    $vols=@($pool | Get-VirtualDisk)
    if ($vols.Count -eq 0 -or @($vols | Where-Object { -not (Redundant $_) }).Count) {throw '이 기능은 미러 또는 패리티 가상 디스크로만 구성된 풀을 지원합니다.'}
    $members=@($pool | Get-PhysicalDisk)
    $plan=ReadPlan $pool.UniqueId
    $same=$plan -and $plan.pool -eq $pool.UniqueId -and $plan.failed -eq $r.failed -and $plan.spare -eq $r.spare
    if ($same -and $plan.state -eq 'Complete') { return $plan }
    if ($plan -and $plan.state -ne 'Complete' -and -not $same) {throw '이 풀의 기존 복구 작업을 먼저 확인하세요.'}
    $replacement=@($members | Where-Object UniqueId -eq $r.spare)
    $old=@($members | Where-Object UniqueId -eq $r.failed)
    if ($finish) {
        if (-not $same -or $replacement.Count -ne 1 -or [int]$replacement[0].CimInstanceProperties['HealthStatus'].Value -ne 0) {throw '이 복구 작업의 교체 디스크를 확인하지 못했습니다.'}
        foreach($vd in $vols) {
            $ops=@($vd.CimInstanceProperties['OperationalStatus'].Value)
            if ([int]$vd.CimInstanceProperties['HealthStatus'].Value -ne 0 -or $ops.Count -ne 1 -or $ops[0] -ne 2) {throw '아직 재구축 중이거나 볼륨이 정상 상태가 아닙니다. 새로 고침 후 다시 확인하세요.'}
        }
        if ($old.Count) {
            if ($old.Count -ne 1 -or [int]$old[0].CimInstanceProperties['Usage'].Value -ne 4) {throw '분리 대상이 이 작업의 사용 중지 디스크가 아닙니다.'}
            $pool | Remove-PhysicalDisk -PhysicalDisks $old[0] -Confirm:$false
        }
        $after=@($pool | Get-PhysicalDisk)
        if (@($after | Where-Object UniqueId -eq $r.failed).Count -or @($after | Where-Object UniqueId -eq $r.spare).Count -ne 1) {throw '풀 구성 변경을 확인하지 못했습니다. 다시 확인하세요.'}
        $plan.state='Complete'
        SavePlan $plan
        return $plan
    }
    $broken=Exactly $old '선택한 고장 디스크가 이 풀에 없습니다.'
    if (-not (FailedMember $broken)) {throw '정상 디스크는 고장 디스크로 선택할 수 없습니다.'}
    if ($replacement.Count) {
        if (-not $same -or $replacement.Count -ne 1) {throw '선택한 교체 디스크는 이미 풀에 속합니다.'}
    } else {
        $ss=Subsystem
        $spare=Exactly @($ss | Get-PhysicalDisk | Where-Object UniqueId -eq $r.spare) '교체 디스크가 없거나 식별자가 중복됩니다.'
        if (-not (BlankCandidate $spare) -or $spare.Size -lt $broken.Size) {throw '고장 디스크와 같거나 더 큰 빈 RAW 디스크를 선택하세요. 부팅·시스템·파티션 디스크는 사용할 수 없습니다.'}
        if (-not $same) {
            $plan=[pscustomobject]@{pool=$pool.UniqueId;failed=$broken.UniqueId;spare=$spare.UniqueId;state='Prepared';started=[datetime]::UtcNow.ToString('o')}
            SavePlan $plan
        }
        $pool | Add-PhysicalDisk -PhysicalDisks $spare
    }
    WaitReplacement $pool $r.spare
    if ([int]$broken.CimInstanceProperties['Usage'].Value -ne 4) { $broken | Set-PhysicalDisk -Usage Retired }
    foreach($vd in $vols) { RequestRepair $pool $vd }
    $plan.state='Repairing'
    SavePlan $plan
    return $plan
}
function DataVolumes {
    @(Get-CimInstance Win32_Volume -Filter 'DriveType=3' | Where-Object { $_.FileSystem -eq 'NTFS' -and $_.DriveLetter })
}
function VolumeRow($v) {
    [ordered]@{id=[string]$v.DeviceID; drive=[string]$v.DriveLetter; label=[string]$v.Label}
}
function ShadowRows($v) {
    @(Get-CimInstance Win32_ShadowCopy | Where-Object { $_.VolumeName -eq $v.DeviceID -and $_.ClientAccessible } |
        Sort-Object InstallDate -Descending | ForEach-Object {
            [ordered]@{id=[string]$_.ID; time=$_.InstallDate.ToLocalTime().ToString('yyyy-MM-dd HH:mm:ss'); volume=[string]$_.VolumeName; device=[string]$_.DeviceObject}
        })
}
try {
    $value = switch ($r.action) {
        'drive-list' { DriveInventory; break }
        'drive-prepare' { NewDataDrive; break }
        'raid-list' { PoolList; break }
        'raid-start' { Rebuild $false; break }
        'raid-finish' { Rebuild $true; break }
        'volumes' { @{volumes=@(DataVolumes | ForEach-Object {VolumeRow $_})}; break }
        {$_ -in 'snapshots','snapshot-create','snapshot-source','snapshot-policy'} {
            $v=Exactly @(DataVolumes | Where-Object DeviceID -eq $r.volume) '선택한 드라이브가 같은 로컬 NTFS 볼륨인지 확인하세요.'
            if ($r.action -in 'snapshots','snapshot-policy') { @{snapshots=@(ShadowRows $v)}; break }
            $selectedId=$r.snapshot
            if ($r.action -eq 'snapshot-create') {
                $new=Invoke-CimMethod -ClassName Win32_ShadowCopy -MethodName Create -Arguments @{Volume=($v.DriveLetter+'\');Context='ClientAccessible'}
                if ($new.ReturnValue -ne 0) {throw "Windows VSS 스냅샷 생성 실패 (코드 $($new.ReturnValue)). VSS 공급자, 여유 공간과 볼륨 지원 여부를 확인하세요."}
                $selectedId=[string]$new.ShadowID
            }
            $s=Exactly @(ShadowRows $v | Where-Object { $_.id -eq $selectedId }) '선택한 복원 시점이 해당 볼륨에 없습니다.'
            [ordered]@{snapshot=$s;drive=$v.DriveLetter}; break
        }
        default {throw '지원하지 않는 복구 작업입니다.'}
    }
    [Console]::Out.Write(($value | ConvertTo-Json -Depth 8 -Compress))
} catch {
    [Console]::Error.Write($_.Exception.Message)
    exit 1
}
