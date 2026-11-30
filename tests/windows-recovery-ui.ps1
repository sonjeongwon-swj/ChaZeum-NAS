Add-Type -Path "$PSScriptRoot/windows-ui.cs"
Add-Type -Path "$PSScriptRoot/windows-recovery-ui.cs"
Add-Type -Path "$PSScriptRoot/windows-dialogs.cs"
. "$PSScriptRoot/capture-window.ps1"
function Open-RecoveryWindow([int]$page,[string]$title){
    [CzWindow]::Click($script:dashboard,$page)
    $null=Await-State {[CzWindow]::Read($script:dashboard,4) -eq $title} "server navigation $title" 15
    $action=[CzWindow]::Item($script:dashboard,18)
    if(-not [CzWindow]::IsWindowEnabled($action) -or -not [CzWindow]::IsWindowVisible($action)){throw "The action button for $title is unavailable"}
    [CzWindow]::Click($script:dashboard,18)
    $w=Await-State {
        $handle=[CzRecoveryUI]::ByTitle(('차즘 NAS · '+$title))
        if([CzWindow]::IsWindowVisible($handle)){return $handle}
    } "recovery form $title" 25
    $null=Await-State { $c=@([CzRecoveryUI]::Controls($w,'COMBOBOX'));$c.Count -ge 2 -and [CzWindow]::IsWindowEnabled($c[0]) } 'recovery controls ready' 30
    return $w
}
function Test-RecoveryDashboard {
    $null=Start-Process -FilePath $app -ArgumentList dashboard -PassThru
    $script:dashboard=Await-State {
        $h=[CzWindow]::FindWindow('ChaZeumNAS64DashboardServer','차즘 NAS 6.4 · 서버용')
        if([CzWindow]::IsWindowVisible($h)){return $h}
    } 'reopened installed server' 25
    $w=Open-RecoveryWindow 109 'RAID 재구축'
    $combo=@([CzRecoveryUI]::Controls($w,'COMBOBOX'))
    if($combo.Count -ne 3 -or [CzRecoveryUI]::Selection($combo[0]) -ne -1){throw 'Unexpected preselected RAID pool or missing choices'}
    $null=Await-State {[CzRecoveryUI]::SelectText($combo[0],$name)} 'failed fixture pool in RAID form' 20
    if([CzRecoveryUI]::Selection($combo[1]) -ne -1 -or [CzRecoveryUI]::Selection($combo[2]) -ne -1){throw 'A member or spare was chosen without user input'}
    if(-not [CzRecoveryUI]::SelectText($combo[1],$request.failed) -or -not [CzRecoveryUI]::SelectText($combo[2],$request.spare)){throw 'Could not select the exact failed member and spare'}
    Save-Window $w 'raid'
    [CzRecoveryUI]::Button($w,'재구축 시작 · 재개')
    $dialog=Await-State {$h=[CzWindow]::FindWindow('#32770','선택한 디스크 확인');if([CzWindow]::IsWindowVisible($h)){return $h}} 'RAID confirmation' 15
    [CzWindow]::Click($dialog,7) # decline first; the selection alone must not change disks
    $null=Await-State {[CzWindow]::IsWindowEnabled($w)} 'declined RAID confirmation' 15
    if($request.spare -in @($pool|Get-PhysicalDisk).UniqueId){throw 'Declining added the spare'}
    [CzRecoveryUI]::Button($w,'재구축 시작 · 재개')
    $dialog=Await-State {$h=[CzWindow]::FindWindow('#32770','선택한 디스크 확인');if([CzWindow]::IsWindowVisible($h)){return $h}} 'second RAID confirmation' 15
    [CzWindow]::Click($dialog,6)
    $status=@([CzRecoveryUI]::Controls($w,'EDIT'))[-1]
    $null=Await-State {[CzRecoveryUI]::Text($status).Contains('재구축 요청을 접수했습니다.')} 'RAID request accepted in the management form' 100
    [CzRecoveryUI]::Close($w)
    return $true
}
function Test-SnapshotWindow {
    $w=Open-RecoveryWindow 110 '볼륨 스냅샷'
    $combo=@([CzRecoveryUI]::Controls($w,'COMBOBOX'))
    if([CzRecoveryUI]::Selection($combo[0]) -ne -1){throw 'A data volume was selected automatically'}
    $null=Await-State {[CzRecoveryUI]::SelectText($combo[0],$letter+'  ')} 'fixture volume in the VSS form' 30
    $null=Await-State {[CzWindow]::IsWindowEnabled($combo[1]) -and [CzRecoveryUI]::SelectText($combo[1],$snap.id)} 'pre-failure snapshot in the form' 30
    $edits=@([CzRecoveryUI]::Controls($w,'EDIT'))
    if($edits.Count -ne 3 -or [CzRecoveryUI]::Text($edits[1])){throw 'Missing inputs or an automatically chosen restore destination'}
    [CzRecoveryUI]::Set($edits[0],'강의 자료');[CzRecoveryUI]::Set($edits[1],$work)
    [CzRecoveryUI]::Button($w,'선택 시점 복원')
    $status=Await-State {$t=[CzRecoveryUI]::Text($edits[2]);if($t.Contains('복원 검증 완료')){return $t}} 'validated folder restored through the GUI' 60
    $uiPath=($status -split '\r?\n')[-1]
    if((Get-FileHash -LiteralPath (Join-Path $uiPath $leaf)).Hash -ne $before){throw 'File restored via the form differs from the original'}
    Save-Window $w 'snapshots'
    [CzRecoveryUI]::Close($w);[CzRecoveryUI]::Close($script:dashboard)
    return $true
}
