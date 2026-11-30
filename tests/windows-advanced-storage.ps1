# Each device in this test is a new file-backed disk of this disposable Windows runner.
function Test-AdvancedProtection([string]$mode,[string]$label,[string]$native,[int]$count,[int]$columns,[int]$copies,[int]$faults){
    if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Disposable Windows VM required'}
    $board=Get-DriveBoard
    $images=@(New-RecoveryDiskImages -Count $count -MaximumMiB 6144)
    $ids=@($images|ForEach-Object {$_.Physical.UniqueId})
    $raw=Recovery @{action='drive-list'}
    $eligible=@($raw.rows|Where-Object {$_.type -eq 'disk' -and $_.eligible -and $_.blank -and $_.present -and !$_.system}|Sort-Object number)
    [CzWindow]::Click($board,18)
    $form=Get-SetupForm '차즘 NAS · RAID 쉽게 설정'
    [CzRecoveryUI]::Button($form,'세부 설정')
    $combo=Await-State {[CzRecoveryUI]::Controls($form,'COMBOBOX')|Where-Object {[CzWindow]::IsWindowVisible($_)}|Select-Object -First 1} 'advanced layout choices'
    if(![CzRecoveryUI]::SelectText($combo,$label)){throw "Missing layout: $label"}
    $box=@([CzRecoveryUI]::Controls($form,'LISTBOX'))[0]
    $button=Form-Button $form '보호 공간 만들기'
    $null=Await-State {[CzWindow]::Send($box,0x18b,[IntPtr]::Zero,[IntPtr]::Zero).ToInt64() -eq $eligible.Count} 'only eligible physical disks'
    for($k=0;$k -lt $ids.Count;$k++){
        $index=[array]::IndexOf([object[]]$eligible.id,$ids[$k])
        if($index -lt 0){throw 'New fixture missing from the native picker'}
        [CzRecoveryUI]::CheckDisk($box,$index);Start-Sleep -Milliseconds 190
        if($k -lt $ids.Count-1 -and [CzWindow]::IsWindowEnabled($button)){throw 'Insufficient disks enabled an advanced configuration'}
    }
    $null=Await-State {[CzWindow]::IsWindowEnabled($button) -and (Shown-Text $form 'STATIC').Contains("디스크 ${faults}개 고장 보호")} 'accurate fault count before commit'
    $other=@($eligible|Where-Object id -notin $ids|ForEach-Object {$_.id})
    Check-FinalSelection $form $ids $other $label '보호 공간 만들기' 6
    $null=Await-State {(Shown-Text $form 'EDIT').Contains('준비 완료')} 'advanced protected volume created' 135
    $entry=@(Get-ChildItem -LiteralPath (Join-Path (Split-Path $app) 'vault') -Filter 'rebuild-*.json'|ForEach-Object {Get-Content -Raw -LiteralPath $_.FullName|ConvertFrom-Json}|Where-Object {$_.layout -eq $mode -and $_.state -eq 'Ready' -and (@($_.disks|Sort-Object) -join '|') -eq (@($ids|Sort-Object) -join '|')})
    if($entry.Count -ne 1){throw 'Advanced layout journal not found'}
    $pool=Get-StoragePool -FriendlyName $entry[0].name;$vd=$pool|Get-VirtualDisk
    if($vd.ResiliencySettingName -ne $native -or $vd.NumberOfColumns -ne $columns -or $vd.PhysicalDiskRedundancy -ne $faults -or ($copies -and $vd.NumberOfDataCopies -ne $copies) -or $vd.HealthStatus -ne 'Healthy'){throw "Unexpected actual geometry: $($vd|Select-Object ResiliencySettingName,NumberOfColumns,NumberOfDataCopies,PhysicalDiskRedundancy,HealthStatus|ConvertTo-Json -Compress)"}
    $file=Join-Path ($entry[0].drive+'\') '디스크 고장 후 검증.bin'
    $buffer=[byte[]]::new(1048576);[Security.Cryptography.RandomNumberGenerator]::Fill($buffer);[IO.File]::WriteAllBytes($file,$buffer)
    $before=(Get-FileHash -LiteralPath $file).Hash
    $used=@($vd|Get-PhysicalDisk|ForEach-Object {$_.UniqueId})
    $loss=@($images|Where-Object {$_.Physical.UniqueId -in $used}|Select-Object -First $faults)
    if($loss.Count -ne $faults){throw 'Expected separate in-use fixture disks'}
    try{
        foreach($img in $loss){$null=Dismount-DiskImage -ImagePath $img.Path -ErrorAction Stop}
        $null=Await-State {($pool|Get-VirtualDisk).HealthStatus -ne 'Healthy'} 'actual virtual member removal' 65
        if(@($loss|Where-Object {(Get-DiskImage -ImagePath $_.Path).Attached}).Count){throw 'Simulated failed disk still attached'}
        if((Get-FileHash -LiteralPath $file).Hash -ne $before){throw 'Lost data after member failure'}
    }finally{foreach($img in $loss){if(!(Get-DiskImage -ImagePath $img.Path).Attached){$null=Mount-DiskImage -ImagePath $img.Path}}}
    [CzRecoveryUI]::Close($form)
    return [ordered]@{mode=$mode;native=$native;members=$count;columns=$columns;copies=$copies;faults=$faults;bytes=[uint64]$entry[0].usableBytes;readAfterLoss=$true;sha=$before}
}
