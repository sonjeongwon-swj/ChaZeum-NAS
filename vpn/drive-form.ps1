$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()
$raid=$env:CZ_RECOVERY_PAGE -eq 'drive-raid-panel'
$pinned=if(-not $raid){[string]$env:CZ_SELECTED_DISK}else{''}
$form=New-Object Windows.Forms.Form
$form.Text=if($raid){'차즘 NAS · RAID 쉽게 설정'}else{'차즘 NAS · 빈 디스크 처음 쓰기'}
$form.AutoScaleDimensions=New-Object Drawing.SizeF(96,96);$form.AutoScaleMode='Dpi';$form.StartPosition='CenterScreen'
$form.Font=New-Object Drawing.Font('맑은 고딕',10)
$form.BackColor=[Drawing.Color]::FromArgb(246,248,251)
$form.ClientSize=New-Object Drawing.Size(760,557);$form.MinimumSize=New-Object Drawing.Size(360,300)
$panel=New-Object Windows.Forms.TableLayoutPanel
$panel.Dock='None';$panel.Padding=New-Object Windows.Forms.Padding(24,17,24,14);$panel.ColumnCount=1;$panel.RowCount=0
$viewport=New-Object Windows.Forms.Panel
$viewport.Dock='Fill';$viewport.AutoScroll=$true
$form.Controls.Add($viewport);$viewport.Controls.Add($panel)
function ResizeContent {
    $factor=[Math]::Max(1,$form.DeviceDpi/96.0)
    $minW=[int][Math]::Ceiling(760*$factor);$minH=[int][Math]::Ceiling(557*$factor)
    $avail=$viewport.ClientSize
    $w=[Math]::Max($minW,$avail.Width);$h=[Math]::Max($minH,$avail.Height)
    if($panel.Width -ne $w -or $panel.Height -ne $h){$panel.Size=New-Object Drawing.Size($w,$h)}
}
$viewport.add_SizeChanged({ResizeContent});$form.add_Shown({ResizeContent})
function AddRow($control,$height,[bool]$grow=$false){
    $n=$panel.RowCount;$panel.RowCount=$n+1
    $unit=if($grow){'Percent'}else{'Absolute'}
    [void]$panel.RowStyles.Add((New-Object Windows.Forms.RowStyle($unit,[float]$height)))
    $control.Dock='Fill';$panel.Controls.Add($control,0,$n)
}
function Caption([string]$text){
    $c=New-Object Windows.Forms.Label;$c.Text=$text;$c.TextAlign='MiddleLeft';$c.AutoSize=$false
    return $c
}
function Button([string]$text){
    $b=New-Object Windows.Forms.Button;$b.Text=$text;$b.AutoSize=$true;$b.MinimumSize=New-Object Drawing.Size(90,34)
    $b.FlatStyle='Flat';$b.FlatAppearance.BorderColor=[Drawing.Color]::FromArgb(181,195,210)
    $b.BackColor=[Drawing.Color]::White
    return $b
}
$header=Caption $(if($raid){'여러 디스크로 보호하기'}else{'빈 디스크 처음 쓰기'})
$header.Font=New-Object Drawing.Font('맑은 고딕',19,[Drawing.FontStyle]::Bold)
AddRow $header 47
$intro=if($raid){'사용할 빈 디스크를 고르세요. 선택한 용량에 맞춰 한 개 고장에 대비할 방식을 추천합니다.'}else{'선택한 빈 디스크에 파일을 담을 공간을 만듭니다. 공유할 폴더는 준비가 끝난 뒤 고르세요.'}
AddRow (Caption $intro) 45
$list=New-Object Windows.Forms.CheckedListBox
$list.Name='candidates';$list.CheckOnClick=$true;$list.DisplayMember='Text';$list.HorizontalScrollbar=$true;$list.IntegralHeight=$false
$list.AccessibleName='사용할 빈 디스크'
AddRow $list 100 $true
$summaryBox=New-Object Windows.Forms.TableLayoutPanel
$summaryBox.ColumnCount=1;$summaryBox.RowCount=2;$summaryBox.Padding=New-Object Windows.Forms.Padding(12,3,8,3)
$summaryBox.BackColor=[Drawing.Color]::FromArgb(229,241,248)
$summary=Caption ''; $summary.Name='capacity';$summary.Dock='Fill';$summary.Font=New-Object Drawing.Font('맑은 고딕',12,[Drawing.FontStyle]::Bold)
$detail=Caption ''; $detail.Name='guidance';$detail.Dock='Fill'
$summaryBox.RowStyles.Add((New-Object Windows.Forms.RowStyle('Percent',52)))|Out-Null
$summaryBox.RowStyles.Add((New-Object Windows.Forms.RowStyle('Percent',48)))|Out-Null
$summaryBox.Controls.Add($summary,0,0);$summaryBox.Controls.Add($detail,0,1)
AddRow $summaryBox 80
$advanced=New-Object Windows.Forms.FlowLayoutPanel;$advanced.WrapContents=$true
function AddField($parent,[string]$label,$widget){
    $caption=Caption $label;$caption.AutoSize=$true;$caption.Margin=New-Object Windows.Forms.Padding(4,6,5,0)
    $parent.Controls.Add($caption);$parent.Controls.Add($widget)
}
$layout=New-Object Windows.Forms.ComboBox;$layout.Name='layout';$layout.Width=205;$layout.DropDownStyle='DropDownList'
if($raid){
    foreach($option in @('자동 추천','미러 · 복사본 2개','패리티 · 복구 정보','스트라이프 미러 · 4개 이상','3중 미러 · 5개 이상','이중 패리티 · 7개 이상')){[void]$layout.Items.Add($option)}
    $layout.SelectedIndex=0;AddField $advanced '보호 방식' $layout
}
$size=New-Object Windows.Forms.NumericUpDown;$size.Name='size';$size.Maximum=8388608;$size.Minimum=0;$size.Width=85
AddField $advanced '크기 (GiB)' $size
$maxHint=Caption '0 = 전체 용량';$maxHint.AutoSize=$true;$maxHint.Margin=New-Object Windows.Forms.Padding(4,6,0,0)
$advanced.Controls.Add($maxHint)
$manage=Button 'Windows 디스크 관리';$advanced.Controls.Add($manage)
$manage.add_Click({Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) 'mmc.exe') -ArgumentList (Join-Path ([Environment]::SystemDirectory) 'diskmgmt.msc')})
$advancedRow=$panel.RowCount;AddRow $advanced 0;$advanced.Visible=$false
$actions=New-Object Windows.Forms.FlowLayoutPanel;$actions.WrapContents=$false
$prepare=Button $(if($raid){'보호 공간 만들기'}else{'디스크 사용 시작'})
$prepare.Name='apply';$prepare.Enabled=$false;$prepare.BackColor=[Drawing.Color]::FromArgb(24,77,113);$prepare.ForeColor=[Drawing.Color]::White
$more=Button '세부 설정';$refresh=Button '새로 고침';$close=Button '닫기'
$share=Button '공유 폴더 선택';$share.Visible=$false
foreach($b in @($prepare,$share,$more,$refresh,$close)){$actions.Controls.Add($b)}
AddRow $actions 46
$status=New-Object Windows.Forms.TextBox
$status.Name='status';$status.ReadOnly=$true;$status.Multiline=$true;$status.ScrollBars='Vertical';$status.BackColor=[Drawing.Color]::White
AddRow $status 56
$script:proc=$null;$script:operation='';$script:lastRead=[datetime]::MinValue
$script:request='';$script:lastChoice='';$script:success='';$script:confirmed=$null;$script:filling=$false
$script:confirming=$false;$script:firstRead=$true;$script:available=$false
$script:ready=$null;$script:chooseFolder=$false;$script:lastProblem=''

function CurrentMode {
    if(-not $raid){return 'Standalone'}
    return @('Auto','Mirror','Parity','StripedMirror','TripleMirror','DualParity')[$layout.SelectedIndex]
}
function ModeName([string]$mode){
    return $driveProfiles[$mode].Label
}
function Preview {
    if($script:filling -or $script:ready){return}
    $chosen=@($list.CheckedItems)
    $plan=Get-DrivePlan @($chosen|ForEach-Object {$_.Size}) (CurrentMode) ([uint64]$size.Value)
    $prepare.Enabled=$script:available -and !$script:confirmed -and !$plan.Problem -and $script:operation -ne 'drive-prepare'
    if($plan.Problem){
        $summary.Text=$plan.Problem
        $detail.Text=if($raid){'Windows 시스템 디스크와 기존 파일이 있는 디스크는 여기에 표시되지 않습니다.'}else{'파일이 있는 드라이브는 서버 창에서 폴더만 선택하면 됩니다.'}
    }else{
        $tolerance=if($raid){'디스크 '+$driveProfiles[$plan.Mode].Faults+'개 고장 보호'}else{'단독 사용'}
        $cap=if($plan.RequestedBytes){Format-DriveCapacity $plan.RequestedBytes}else{Format-DriveCapacity $plan.MaximumBytes}
        $sizeWord=if($plan.RequestedBytes){'지정 용량'}else{'예상 최대 용량'}
        $summary.Text="$tolerance  ·  $sizeWord $cap"
        $label=ModeName $plan.Mode
        $detail.Text=if($raid){"$($chosen.Count)개 선택  ·  $label  ·  Windows 예약 공간과 포맷만큼 실제 용량은 줄어듭니다."}else{"$label  ·  준비 후 실제 용량과 드라이브 문자를 보여 드립니다."}
    }
}
function SetWorkState([bool]$busy){
    foreach($c in @($list,$more,$refresh,$size,$layout,$close)){$c.Enabled=-not $busy}
    if($busy){$prepare.Enabled=$false}else{Preview}
}
function ReadDrives {if(!$script:proc -and !$script:confirmed){RunDrive @{action='drive-list'}}}
function RunDrive($body){
    $i=New-Object Diagnostics.ProcessStartInfo
    $i.FileName=$env:CZ_RECOVERY_APP;$i.Arguments='recovery';$i.UseShellExecute=$false;$i.CreateNoWindow=$true
    $i.RedirectStandardInput=$true;$i.RedirectStandardOutput=$true;$i.RedirectStandardError=$true
    $i.StandardOutputEncoding=[Text.Encoding]::UTF8;$i.StandardErrorEncoding=[Text.Encoding]::UTF8
    try{
        $script:operation=$body.action;$script:proc=[Diagnostics.Process]::Start($i)
        $script:out=$script:proc.StandardOutput.ReadToEndAsync();$script:err=$script:proc.StandardError.ReadToEndAsync()
        $bytes=[Text.Encoding]::UTF8.GetBytes(($body|ConvertTo-Json -Compress))
        $script:proc.StandardInput.BaseStream.Write($bytes,0,$bytes.Length);$script:proc.StandardInput.Close()
        if($body.action -eq 'drive-prepare'){SetWorkState $true;$status.Text='선택한 디스크를 준비하고 있습니다…'}
    }catch{
        if($script:proc){$script:proc.Dispose()};$script:proc=$null;$script:operation='';$script:confirmed=$null
        $script:lastRead=[datetime]::UtcNow;$script:available=$false;SetWorkState $false;$status.Text=$_.Exception.Message
    }
}
function FillDisks($inventory){
    $keep=@($list.CheckedItems|ForEach-Object {$_.Id})
    $script:filling=$true;$list.BeginUpdate()
    try{
        $list.Items.Clear()
        $rows=@($inventory.rows|Where-Object {$_.type -eq 'disk' -and $_.blank -and $_.present -and !$_.offline -and !$_.system -and (!$raid -or $_.eligible) -and (!$pinned -or $_.id -eq $pinned)}|Sort-Object number)
        foreach($d in $rows){
            $item=[pscustomobject]@{Id=[string]$d.id;Size=[uint64]$d.size;Text=('디스크 {0}  ·  {1}  ·  {2}' -f $d.number,$d.name,(Format-DriveCapacity $d.size))}
            $checked=$item.Id -in $keep -or ($script:firstRead -and $pinned -and $item.Id -eq $pinned)
            [void]$list.Items.Add($item,[bool]$checked)
        }
    }finally{$script:filling=$false;$list.EndUpdate()}
    $script:firstRead=$false;$script:available=$true
    $status.Text=if($script:lastProblem){$script:lastProblem}elseif($script:success){$script:success}elseif($raid -and $list.Items.Count -lt 2){"보호 공간을 만들려면 Windows에서 사용할 수 있는 빈 디스크 두 개 이상을 연결하세요. 기존 파일은 ‘디스크 그대로 쓰기’에서 열 수 있습니다."}elseif(!$list.Items.Count){'사용할 수 있는 빈 디스크가 없습니다. 기존 파일이 있는 드라이브는 서버 창에서 선택하세요.'}else{'선택 내용을 확인하고 마지막 확인 창에서 적용하세요.'}
    Preview
}
$timer=New-Object Windows.Forms.Timer;$timer.Interval=250
$timer.add_Tick({
    if($script:confirming -or $script:ready){return}
    if(!$script:proc){
        if(([datetime]::UtcNow-$script:lastRead).TotalSeconds -ge 15){ReadDrives}
        return
    }
    if(!$script:proc.HasExited){return}
    try{
        $op=$script:operation;$p=$script:proc;$code=$p.ExitCode
        $o=$script:out.GetAwaiter().GetResult();$e=$script:err.GetAwaiter().GetResult()
        $p.Dispose();$script:proc=$null;$script:operation='';$script:lastRead=[datetime]::UtcNow
        if($code -ne 0){throw $e}
        $value=$o|ConvertFrom-Json
        if($op -eq 'drive-prepare'){
            $script:ready=$value;$script:available=$false
            $script:success='준비 완료 · '+$value.drive+'  ·  실제 볼륨 용량 '+(Format-DriveCapacity $value.usableBytes)
            $status.Text=$script:success
            $summary.Text=if($raid){'보호 공간을 만들었습니다.'}else{'디스크를 사용할 수 있습니다.'}
            $detail.Text=$value.drive+'\  ·  공유할 폴더를 직접 고르세요.'
            $summaryBox.BackColor=[Drawing.Color]::FromArgb(224,243,232)
            $list.Enabled=$false;$list.AccessibleDescription='적용된 디스크'
            $prepare.Visible=$false;$refresh.Visible=$false;$more.Visible=$false;$advanced.Visible=$false
            $panel.RowStyles[$advancedRow].Height=0;$close.Enabled=$true
            $share.Visible=$env:CZ_DRIVE_CHOOSE_FOLDER -eq '1'
            if($share.Visible){$share.Focus()|Out-Null}
            return
        }
        FillDisks $value
        if($script:confirmed){
            $next=$script:confirmed;$script:confirmed=$null
            foreach($id in $next.disks){if($id -notin @($list.Items|ForEach-Object {$_.Id})){throw '확인한 디스크의 연결이 바뀌었습니다. 디스크를 다시 선택하세요.'}}
            RunDrive $next
        }
    }catch{
        $script:proc=$null;$script:operation='';$script:confirmed=$null;$script:lastRead=[datetime]::UtcNow
        $script:success='';$script:available=$false;$script:lastProblem=$_.Exception.Message;SetWorkState $false;$status.Text=$script:lastProblem
    }
})
$list.add_ItemCheck({
    param($sender,$change)
    if($script:filling){return}
    $script:success='';$script:lastProblem=''
    if(!$raid -and $change.NewValue -eq [Windows.Forms.CheckState]::Checked){
        $script:filling=$true
        try{foreach($i in @($list.CheckedIndices)){if($i -ne $change.Index){$list.SetItemChecked($i,$false)}}}finally{$script:filling=$false}
    }
    [void]$form.BeginInvoke([Action]{Preview})
})
$layout.add_SelectedIndexChanged({Preview});$size.add_ValueChanged({Preview})
$more.add_Click({
    $open=!$advanced.Visible;$advanced.Visible=$open
    $panel.RowStyles[$advancedRow].Height=if($open){46}else{0}
    $more.Text=if($open){'세부 설정 접기'}else{'세부 설정'}
    $panel.PerformLayout()
})
$refresh.add_Click({ReadDrives});$close.add_Click({$form.Close()})
$share.add_Click({if($script:ready -and $env:CZ_DRIVE_CHOOSE_FOLDER -eq '1'){$script:chooseFolder=$true;$form.Close()}})
$prepare.add_Click({
    if(!$script:available -or $script:confirmed -or $script:operation -eq 'drive-prepare'){return}
    $chosen=@($list.CheckedItems)
    $sizes=@($chosen|ForEach-Object {[uint64]$_.Size})
    $plan=Get-DrivePlan $sizes (CurrentMode) ([uint64]$size.Value)
    if($plan.Problem){Preview;return}
    $ids=@($chosen|ForEach-Object {$_.Id})
    $msg=@($summary.Text,(ModeName $plan.Mode),'선택한 빈 디스크에 새 NTFS 볼륨을 만듭니다.','')+@($chosen|ForEach-Object {$_.Text+'  ['+$_.Id+']'})
    $script:confirming=$true
    try{$answer=[Windows.Forms.MessageBox]::Show($form,($msg -join [Environment]::NewLine),'선택한 빈 디스크 확인','YesNo','Question','Button2')}
    finally{$script:confirming=$false}
    if($answer -ne 'Yes'){$status.Text='선택을 확인했습니다. 디스크를 바꾸거나 그대로 적용할 수 있습니다.';return}
    $choice=(@($ids|Sort-Object)+@($plan.Mode,[string]$size.Value))|ConvertTo-Json -Compress
    if($choice -ne $script:lastChoice){$script:request=[guid]::NewGuid().ToString('N');$script:lastChoice=$choice}
    $body=@{action='drive-prepare';layout=$plan.Mode;disks=$ids;expectedSizes=$sizes;gib=[uint64]$size.Value;requestId=$script:request}
    if($script:proc){$script:confirmed=$body;SetWorkState $true;$status.Text='확인한 디스크의 연결을 다시 확인하고 있습니다…'}else{RunDrive $body}
})
$form.add_FormClosing({param($sender,$a) if($script:confirmed -or $script:operation -eq 'drive-prepare'){$a.Cancel=$true}})
$form.add_Shown({Preview;$timer.Start();ReadDrives})
try{
    [void]$form.ShowDialog()
    if($script:chooseFolder){
        $result=@{root=([string]$script:ready.drive+'\');id=[string]$script:ready.volume}
        [Console]::Out.Write(($result|ConvertTo-Json -Compress))
    }
}finally{$timer.Dispose();if($script:proc){$script:proc.Dispose()};$form.Dispose()}
