# UI actions and all writable disks in this script are restricted to the hosted test VM.
function Get-DriveBoard {
    $h=[CzWindow]::FindWindow('ChaZeumNAS64DashboardServer','차즘 NAS 6.4 · 서버용')
    if(![CzWindow]::IsWindowVisible($h)){$null=Start-Process -FilePath $app -ArgumentList dashboard -PassThru}
    $h=Await-State {$win=[CzWindow]::FindWindow('ChaZeumNAS64DashboardServer','차즘 NAS 6.4 · 서버용');if([CzWindow]::IsWindowVisible($win)){return $win}} 'installed server window'
    [CzWindow]::Click($h,111)
    $null=Await-State {[CzWindow]::Read($h,4) -eq '연결된 디스크' -and [CzWindow]::Read($h,35).Contains('데이터 디스크')} 'disk home with capacity' 45
    if([CzWindow]::Read($h,36) -ne '디스크 그대로 쓰기' -or [CzWindow]::Read($h,18) -ne '여러 디스크로 보호하기 (RAID)'){throw 'Missing plain or RAID entry point'}
    return $h
}
function Open-PlainView($board){
    [CzWindow]::Click($board,36)
    $null=Await-State {[CzWindow]::Read($board,4) -eq '디스크 그대로 쓰기'} 'plain disk view' 15
}
function Form-Button($form,[string]$caption){
    @([CzRecoveryUI]::Controls($form,'BUTTON')|Where-Object {[CzRecoveryUI]::Text($_) -eq $caption})|Select-Object -First 1
}
function Shown-Text($form,[string]$class){
    @([CzRecoveryUI]::Controls($form,$class)|Where-Object {[CzWindow]::IsWindowVisible($_)}|ForEach-Object {[CzRecoveryUI]::Text($_)}) -join ' '
}
function Get-SetupForm([string]$title){
    return (Await-State {$h=[CzRecoveryUI]::ByTitle($title);if([CzWindow]::IsWindowVisible($h)){return $h}} 'storage setup form' 35)
}
function Check-FinalSelection($form,$selected,$otherIDs,[string]$label,[string]$button,[int]$answer){
    [CzRecoveryUI]::Button($form,$button)
    $dialog=Await-State {$h=[CzWindow]::FindWindow('#32770','선택한 빈 디스크 확인');if([CzWindow]::IsWindowVisible($h)){return $h}} 'final explicit disk confirmation' 25
    $words=[CzRecoveryUI]::DialogDetails($dialog)
    foreach($id in $selected){if(!$words.Contains($id)){throw 'Confirmation misses a selected device'}}
    foreach($id in $otherIDs){if($id -and $words.Contains($id)){throw 'Confirmation includes an unselected device'}}
    if(!$words.Contains($label)){throw 'Confirmation does not show the chosen layout'}
    [CzWindow]::Click($dialog,$answer)
    if($answer -eq 7){$null=Await-State {[CzWindow]::IsWindowEnabled($form)} 'cancelled final confirmation' 15}
}
function Test-PlainSetup($board,$one,$id,$other){
    Open-PlainView $board
    $null=Await-State {[CzWindow]::SelectListRow($board,32,("디스크 "+$one.Number+" "))} 'choose the exact blank disk in plain mode' 40
    $null=Await-State {[CzWindow]::Read($board,18) -eq '이 빈 디스크 준비' -and [CzWindow]::IsWindowVisible([CzWindow]::Item($board,18))} 'plain mode offers initialization only for the selected blank disk'
    [CzWindow]::Click($board,18)
    $form=Get-SetupForm '차즘 NAS · 빈 디스크 처음 쓰기'
    $button=Form-Button $form '디스크 사용 시작'
    $null=Await-State {[CzWindow]::IsWindowEnabled($button) -and (Shown-Text $form 'STATIC').Contains('단독 사용')} 'single chosen disk carries into the standalone confirmation'
    $boxes=@([CzRecoveryUI]::Controls($form,'LISTBOX'))
    if($boxes.Count -ne 1 -or [CzWindow]::Send($boxes[0],0x18b,[IntPtr]::Zero,[IntPtr]::Zero).ToInt64() -ne 1){throw 'Plain setup must only offer the previously chosen disk'}
    Check-FinalSelection $form @($id) @($other) '단독 디스크' '디스크 사용 시작' 7
    if((Get-DiskImage -ImagePath $one.Path|Get-Disk).PartitionStyle -ne 'RAW'){throw 'Declining initialized the disk'}
    if($n -eq 1){Save-Window $form 'drive-setup'}
    Check-FinalSelection $form @($id) @($other) '단독 디스크' '디스크 사용 시작' 6
    $null=Await-State {(Shown-Text $form 'EDIT').Contains('준비 완료') -and (Shown-Text $form 'EDIT').Contains('실제 볼륨 용량')} 'verified final standalone volume' 100
    [CzRecoveryUI]::Close($form)
}
function Get-PlainPicker($board){
    [CzWindow]::Click($board,34)
    return (Wait-DrivePicker $board)
}
function Wait-DrivePicker($board){
    return (Await-State {$h=[CzWindow]::GetLastActivePopup($board);if($h -ne $board -and [CzWindow]::IsWindowVisible($h) -and [CzRecoveryUI]::DialogDetails($h).Contains('이 볼륨에서 공유할 폴더를 선택하세요.')){return $h}} 'volume-scoped Windows folder chooser' 25)
}
function Test-ChooseExistingFolder($board,$root,$folder,$original,$account){
    $null=Await-State {[CzWindow]::SelectListRow($board,32,$root) -and [CzWindow]::IsWindowEnabled([CzWindow]::Item($board,34))} 'formatted volume available without setup' 50
    if([CzWindow]::IsWindowVisible([CzWindow]::Item($board,18))){throw 'An already formatted volume was offered initialization'}
    if($n -eq 1){Save-Window $board 'drive-use'}
    $picker=Get-PlainPicker $board
    [CzWindow]::Click($picker,2)
    $null=Await-State {[CzWindow]::IsWindowEnabled($board)} 'cancelled folder selection'
    if((Recovery @{} -Arguments @('library','get')).revision -ne $original.revision){throw 'Cancelling changed the existing share'}
    $picker=Get-PlainPicker $board
    Add-Type -AssemblyName UIAutomationClient
    Add-Type -AssemblyName UIAutomationTypes
    $scope=[Windows.Automation.TreeScope]::Descendants
    $element=[Windows.Automation.AutomationElement]::FromHandle($picker)
    $type=[Windows.Automation.AutomationElement]::ControlTypeProperty
    $tree=$element.FindFirst($scope,[Windows.Automation.PropertyCondition]::new($type,[Windows.Automation.ControlType]::Tree))
    if(!$tree){throw 'Missing native directory tree'}
    $itemType=[Windows.Automation.PropertyCondition]::new($type,[Windows.Automation.ControlType]::TreeItem)
    $top=$tree.FindFirst($scope,$itemType)
    if($top){
        $exp=$null
        if($top.TryGetCurrentPattern([Windows.Automation.ExpandCollapsePattern]::Pattern,[ref]$exp) -and $exp.Current.ExpandCollapseState -eq 'Collapsed'){$exp.Expand()}
    }
    $name=[Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty,[IO.Path]::GetFileName($folder))
    $child=Await-State {$tree.FindFirst($scope,$name)} 'user-designated existing Korean folder in native picker' 25
    $child.GetCurrentPattern([Windows.Automation.SelectionItemPattern]::Pattern).Select()
    [CzWindow]::Click($picker,1)
    $null=Await-State {[CzWindow]::Read($board,4) -eq '폴더 공유' -and [CzWindow]::Read($board,8) -eq $folder} 'selected existing folder reaches the share editor'
    if([CzWindow]::Send([CzWindow]::Item($board,6),0xf0,[IntPtr]::Zero,[IntPtr]::Zero).ToInt64() -ne 0 -or (Recovery @{} -Arguments @('library','get')).revision -ne $original.revision){throw 'Folder was published before explicit save'}
    [CzWindow]::Set($board,14,$account);[CzWindow]::Click($board,6);[CzWindow]::Click($board,16)
    $null=Await-State {$cfg=Recovery @{} -Arguments @('library','get');$cfg.revision -gt $original.revision -and $cfg.features.files.folder -eq $folder -and $cfg.features.files.enabled} 'one explicitly saved existing folder'
    [CzWindow]::Click($board,111)
    $null=Await-State {[CzWindow]::Read($board,4) -eq '연결된 디스크'} 'return to disk home'
}
function Test-EasyRaid {
    if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Disposable Windows VM required'}
    $board=Get-DriveBoard
    $sizes=if($n -eq 9){18432,12288,6144}elseif($n%2){6144,6144}else{6144,6144,6144}
    $expectedMode=if($n%2){'Mirror'}else{'Parity'}
    $modeName=if($n%2){'미러'}else{'패리티'}
    $limit=if($n -eq 9){18GB}elseif($n%2){6GB}else{12GB}
    $fixtures=@(foreach($mib in $sizes){New-RecoveryDiskImages -Count 1 -MaximumMiB $mib})
    $ids=@($fixtures|ForEach-Object {$_.Physical.UniqueId})
    if($ids.Count -ne $sizes.Count -or @($fixtures|Where-Object {!$_.Physical.CanPool}).Count){throw 'Expected unique eligible disposable disks'}
    $inventory=Recovery @{action='drive-list'}
    $eligible=@($inventory.rows|Where-Object {$_.type -eq 'disk' -and $_.eligible -and $_.blank -and $_.present -and !$_.system}|Sort-Object number)
    $extra=@($eligible|Where-Object {$_.id -notin $ids}|ForEach-Object {$_.id})
    [CzWindow]::Click($board,18)
    $form=Get-SetupForm '차즘 NAS · RAID 쉽게 설정'
    $button=Form-Button $form '보호 공간 만들기'
    $boxes=@([CzRecoveryUI]::Controls($form,'LISTBOX'))
    if($boxes.Count -ne 1 -or !$button){throw 'Missing main setup controls'}
    $box=$boxes[0]
    $null=Await-State {[CzWindow]::Send($box,0x18b,[IntPtr]::Zero,[IntPtr]::Zero).ToInt64() -eq $eligible.Count} 'eligible disks only in the RAID picker' 50
    $combo=@([CzRecoveryUI]::Controls($form,'COMBOBOX'))[0]
    if([CzWindow]::IsWindowVisible($combo) -or [CzWindow]::IsWindowEnabled($button)){throw 'Setup chose disks or opened advanced settings on its own'}
    for($i=0;$i -lt $ids.Count;$i++){
        $index=[array]::IndexOf([object[]]$eligible.id,$ids[$i])
        if($index -lt 0){throw 'Selected fixture was absent from inventory'}
        [CzRecoveryUI]::CheckDisk($box,$index)
        if($i -eq 0){
            Start-Sleep -Milliseconds 350
            if([CzWindow]::IsWindowEnabled($button)){throw 'A single disk can never enable RAID'}
        }
    }
    $expectedText=('{0:0.##} GB' -f ($limit/1e9))
    $null=Await-State {$preview=Shown-Text $form 'STATIC';[CzWindow]::IsWindowEnabled($button) -and $preview.Contains($modeName) -and $preview.Contains($expectedText) -and $preview.Contains('디스크 1개 고장 보호')} 'capacity and one-drive protection before applying'
    if($n -eq 1){
        [CzRecoveryUI]::Button($form,'세부 설정')
        $null=Await-State {[CzWindow]::IsWindowVisible($combo)} 'advanced options opened explicitly'
        if(![CzRecoveryUI]::SelectText($combo,'패리티')){throw 'Manual parity option missing'}
        $null=Await-State {![CzWindow]::IsWindowEnabled($button)} 'insufficient disks for manual parity'
        if(![CzRecoveryUI]::SelectText($combo,'자동 추천')){throw 'Cannot return to automatic choice'}
        [CzRecoveryUI]::Button($form,'세부 설정 접기')
        $null=Await-State {[CzWindow]::IsWindowEnabled($button) -and ![CzWindow]::IsWindowVisible($combo)} 'simple settings restored'
    }
    Check-FinalSelection $form $ids $extra $modeName '보호 공간 만들기' 7
    foreach($f in $fixtures){if((Get-DiskImage -ImagePath $f.Path|Get-Disk).PartitionStyle -ne 'RAW'){throw 'Cancelling changed the selected disks'}}
    if($n -eq 1){Save-Window $form 'easy-mirror'}
    if($n -eq 2){Save-Window $form 'easy-parity'}
    if($n -eq 9){Save-Window $form 'easy-mixed'}
    Check-FinalSelection $form $ids $extra $modeName '보호 공간 만들기' 6
    $null=Await-State {(Shown-Text $form 'EDIT').Contains('준비 완료') -and (Shown-Text $form 'EDIT').Contains('실제 볼륨 용량')} 'normal UI created a protected volume with default maximum size' 160
    $journal=@(Get-ChildItem -LiteralPath (Join-Path (Split-Path $app) 'vault') -Filter 'rebuild-*.json'|ForEach-Object {Get-Content -Raw -LiteralPath $_.FullName|ConvertFrom-Json}|Where-Object {$_.state -eq 'Ready' -and $_.layout -eq $expectedMode -and $_.disks.Count -eq $ids.Count -and (@($_.disks|Sort-Object) -join '|') -eq (@($ids|Sort-Object) -join '|')})
    if($journal.Count -ne 1 -or $journal[0].gib -ne 0){throw 'Actual wizard chose another size or layout'}
    $ready=$journal[0];$pool=Get-StoragePool -FriendlyName $ready.name;$vd=$pool|Get-VirtualDisk
    $vol=Get-Volume -DriveLetter $ready.drive[0]
    $actual=[uint64]$vol.Size
    if($vd.ResiliencySettingName -ne $expectedMode -or $vd.HealthStatus -ne 'Healthy' -or $actual -ne $ready.usableBytes -or $actual -le 0 -or $actual -gt $limit -or $vol.FileSystem -ne 'NTFS'){throw "Preview and actual Windows layout differ: $($vd.ResiliencySettingName), volume $actual, upper bound $limit"}
    $file=Join-Path ($ready.drive+'\') '확인.txt'
    $token=[guid]::NewGuid().ToString('N');[IO.File]::WriteAllText($file,$token)
    if([IO.File]::ReadAllText($file) -ne $token){throw 'New protected volume not writable/readable'}
    if($n -eq 1){Save-Window $form 'easy-ready'}
    $before=Recovery @{} -Arguments @('library','get')
    [CzRecoveryUI]::Button($form,'공유 폴더 선택')
    $picker=Wait-DrivePicker $board
    [CzWindow]::Click($picker,2)
    $null=Await-State {[CzWindow]::IsWindowEnabled($board)} 'cancelled post-setup sharing'
    if((Recovery @{} -Arguments @('library','get')).revision -ne $before.revision){throw 'Finishing RAID automatically changed sharing'}
    [CzRecoveryUI]::Close($board)
    return [ordered]@{round=$n;layout=$expectedMode;disks=$ids.Count;maximumBytes=$limit;actualBytes=$actual;separateFolders=$true;plainShareUI=$true;confirmedInUI=$true;shareAfterSetup=$true;declinedWithoutChange=$true;readWrite=$true;healthy=$true}
}
