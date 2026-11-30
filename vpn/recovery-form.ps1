$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()
$raid=$env:CZ_RECOVERY_PAGE -eq 'raid-panel'
$form=New-Object Windows.Forms.Form
$form.Text=if($raid){'차즘 NAS · RAID 재구축'}else{'차즘 NAS · 볼륨 스냅샷'}
$form.AutoScaleDimensions=New-Object Drawing.SizeF(96,96);$form.AutoScaleMode='Dpi'
$form.ClientSize=New-Object Drawing.Size(780,590)
$form.MinimumSize=New-Object Drawing.Size(360,300)
$form.StartPosition='CenterScreen'
$form.BackColor=[Drawing.Color]::FromArgb(246,248,251)
$form.Font=New-Object Drawing.Font('맑은 고딕',10)
$screen=New-Object Windows.Forms.TableLayoutPanel
$screen.Dock='None';$screen.Padding=New-Object Windows.Forms.Padding(22)
$screen.ColumnCount=3
foreach($spec in @(@('Absolute',148),@('Percent',100),@('Absolute',94))){
    [void]$screen.ColumnStyles.Add((New-Object Windows.Forms.ColumnStyle($spec[0],[float]$spec[1])))
}
$viewport=New-Object Windows.Forms.Panel
$viewport.Dock='Fill';$viewport.AutoScroll=$true
$form.Controls.Add($viewport);$viewport.Controls.Add($screen)
function ResizeContent {
    $factor=[Math]::Max(1,$form.DeviceDpi/96.0)
    $minW=[int][Math]::Ceiling(780*$factor);$minH=[int][Math]::Ceiling(590*$factor)
    $avail=$viewport.ClientSize
    $w=[Math]::Max($minW,$avail.Width);$h=[Math]::Max($minH,$avail.Height)
    if($screen.Width -ne $w -or $screen.Height -ne $h){$screen.Size=New-Object Drawing.Size($w,$h)}
}
$viewport.add_SizeChanged({ResizeContent});$form.add_Shown({ResizeContent})
function Label($text) {
    $c=New-Object Windows.Forms.Label
    $c.Text=$text;$c.Dock='Fill';$c.TextAlign='MiddleLeft';return $c
}
function Button($name,$text) {
    $b=New-Object Windows.Forms.Button
    $b.Name=$name;$b.AccessibleName=$text;$b.Text=$text;$b.AutoSize=$true
    $b.FlatStyle='System';$b.MinimumSize=New-Object Drawing.Size(85,32);return $b
}
function Combo($name) {
    $c=New-Object Windows.Forms.ComboBox
    $c.Name=$name;$c.DropDownStyle='DropDownList';$c.Dock='Fill';$c.DisplayMember='Text';return $c
}
function Row($label,$control,$button=$null) {
    $i=$screen.RowCount;$screen.RowCount=$i+1
    [void]$screen.RowStyles.Add((New-Object Windows.Forms.RowStyle('Absolute',43)))
    $screen.Controls.Add((Label $label),0,$i);$screen.Controls.Add($control,1,$i)
    if($button){$screen.Controls.Add($button,2,$i)}else{$screen.SetColumnSpan($control,2)}
}
function Span($control,$height,$grow=$false) {
    $i=$screen.RowCount;$screen.RowCount=$i+1
    $kind=if($grow){'Percent'}else{'Absolute'}
    [void]$screen.RowStyles.Add((New-Object Windows.Forms.RowStyle($kind,[float]$height)))
    $screen.Controls.Add($control,0,$i);$screen.SetColumnSpan($control,3)
}
$header=Label $(if($raid){'교체 디스크로 재구축'}else{'볼륨 복원 시점'})
$header.Font=New-Object Drawing.Font('맑은 고딕',18,[Drawing.FontStyle]::Bold)
Span $header 51
$intro=if($raid){'Windows 저장소 공간의 미러·패리티 풀에서 고장 디스크와 빈 교체 디스크를 고르세요.'}else{'NTFS 볼륨의 시점을 만들고 파일이나 폴더를 선택한 위치에 새 사본으로 복원합니다.'}
Span (Label $intro) 43
$first=Combo 'target';$second=Combo 'memberOrSnapshot';$third=Combo 'replacement'
$relative=New-Object Windows.Forms.TextBox;$relative.Name='relative';$relative.Text='.';$relative.Dock='Fill'
$destination=New-Object Windows.Forms.TextBox;$destination.Name='destination';$destination.Dock='Fill'
$browse=Button 'browse' '찾아보기'
if($raid){Row '저장소 풀' $first;Row '고장 디스크' $second;Row '빈 교체 디스크' $third}
else{
    Row '보호할 볼륨' $first;Row '스냅샷 시점' $second;Row '복원할 상대 경로' $relative;Row '복원 사본을 둘 폴더' $destination $browse
    $interval=Combo 'interval'
    foreach($h in 0,1,6,24){
        $word=if($h){[string]$h+'시간마다'}else{'자동 생성 끄기'}
        [void]$interval.Items.Add([pscustomobject]@{Id=$h;Text=$word})
    }
    $schedule=Button 'schedule' '주기 저장'
    Row '스냅샷 자동 생성' $interval $schedule
}
$actions=New-Object Windows.Forms.FlowLayoutPanel;$actions.Dock='Fill';$actions.WrapContents=$false
$refresh=Button 'refresh' '새로 고침'
$main=Button 'perform' $(if($raid){'재구축 시작 · 재개'}else{'스냅샷 만들기'})
$finish=Button 'finish' $(if($raid){'검증 후 고장 디스크 분리'}else{'선택 시점 복원'})
foreach($b in @($refresh,$main,$finish)){$actions.Controls.Add($b)}
if($raid){
    $prepare=Button 'prepare' 'Windows 저장소 공간'
    $prepare.add_Click({Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) 'control.exe') -ArgumentList '/name Microsoft.StorageSpaces'})
    $actions.Controls.Add($prepare)
}
Span $actions 48
$note=Label $(if($raid){'모든 볼륨이 정상으로 돌아온 뒤 고장 디스크를 풀에서 분리하세요.'}else{'전체 자료는 마침표(.)를, 일부만 복원하려면 예시처럼 상대 경로를 입력하세요. 예: 강의자료\11월'})
Span $note 39
$details=New-Object Windows.Forms.TextBox
$details.Name='status';$details.Multiline=$true;$details.ReadOnly=$true;$details.Dock='Fill';$details.ScrollBars='Vertical'
$details.BackColor=[Drawing.Color]::White
Span $details 100 $true
$script:running=$null;$script:catalog=$null;$script:filling=$false;$script:notice=''
$script:pending='';$script:outTask=$null;$script:errTask=$null
function ItemId($combo){if($combo.SelectedItem){return [string]$combo.SelectedItem.Id};return ''}
function Fill($combo,$items,$selected) {
    $wide=$combo.ClientSize.Width
    foreach($choice in $items){$wide=[Math]::Max($wide,[Windows.Forms.TextRenderer]::MeasureText([string]$choice.Text,$combo.Font).Width+30)}
    $combo.DropDownWidth=[Math]::Min($wide,[Windows.Forms.Screen]::FromControl($combo).WorkingArea.Width)
    $combo.Items.Clear()
    foreach($item in $items){
        [void]$combo.Items.Add($item)
        if($selected -and $item.Id -eq $selected){$combo.SelectedIndex=$combo.Items.Count-1}
    }
}
function DiskItems($disks){
    foreach($d in $disks){
        [pscustomobject]@{Id=$d.id;Text=('{0} · {1:N1} GB · {2} · {3}' -f $d.name,($d.size/1e9),$d.status,$d.id)}
    }
}
function ShowPool {
    $p=@($script:catalog.pools | Where-Object id -eq (ItemId $first))|Select-Object -First 1
    $bad=ItemId $second;$spare=ItemId $third
    if(-not $p){Fill $second @() '';Fill $third @() '';return}
    $candidates=@($script:catalog.candidates)
    if($p.plan -and $p.plan.state -ne 'Complete'){
        $bad=$p.plan.failed;$spare=$p.plan.spare
        $candidates+=@($p.disks|Where-Object id -eq $spare)
    }
    Fill $second @(DiskItems @($p.disks|Where-Object failed)) $bad
    Fill $third @(DiskItems $candidates) $spare
    $lines=@($script:notice,"풀 상태 · $($p.health)")
    $lines+=@($p.volumes | ForEach-Object {"$($_.name) · $($_.kind) · $($_.health) · $($_.status)"})
    if($p.plan){$phase=@{Prepared='준비됨';Repairing='재구축 중';Complete='완료'}[[string]$p.plan.state];$lines+="복구 기록 · $phase"}
    $lines+=@($script:catalog.jobs|ForEach-Object {"Windows 저장소 작업 · $($_.name) · $($_.percent)%"})
    $details.Lines=[string[]]@($lines|Where-Object {$_})
}
function SetBusy([bool]$busy){foreach($c in @($first,$second,$third,$relative,$destination,$actions,$browse,$interval,$schedule)){if($c){$c.Enabled=-not $busy}}}
function RunAction([hashtable]$r) {
    if($script:running){return}
    $i=New-Object Diagnostics.ProcessStartInfo
    $i.FileName=$env:CZ_RECOVERY_APP;$i.Arguments='recovery';$i.UseShellExecute=$false;$i.CreateNoWindow=$true
    $i.RedirectStandardInput=$true;$i.RedirectStandardOutput=$true;$i.RedirectStandardError=$true
    $i.StandardOutputEncoding=[Text.Encoding]::UTF8;$i.StandardErrorEncoding=[Text.Encoding]::UTF8
    try {
        $proc=[Diagnostics.Process]::Start($i)
        $script:running=$proc;$script:pending=$r.action;SetBusy $true
        $script:outTask=$proc.StandardOutput.ReadToEndAsync();$script:errTask=$proc.StandardError.ReadToEndAsync()
        $bytes=[Text.Encoding]::UTF8.GetBytes(($r|ConvertTo-Json -Compress))
        $proc.StandardInput.BaseStream.Write($bytes,0,$bytes.Length);$proc.StandardInput.Close()
        $details.Text='Windows 저장소 작업을 진행하고 있습니다…'
    } catch {$details.Text=$_.Exception.Message;if($script:running){$script:running.Dispose()};$script:running=$null;SetBusy $false}
}
function Reload {
    if($raid){RunAction @{action='raid-list'}}
    elseif(ItemId $first){RunAction @{action='snapshots';volume=(ItemId $first)}}
    else{RunAction @{action='volumes'}}
}
$timer=New-Object Windows.Forms.Timer;$timer.Interval=200
$timer.add_Tick({
    $p=$script:running
    if(-not $p -or -not $p.HasExited){return}
    $cmd=$script:pending
    try{
        $s=$script:outTask.GetAwaiter().GetResult();$err=$script:errTask.GetAwaiter().GetResult();$exit=$p.ExitCode
        $p.Dispose();$script:running=$null;SetBusy $false
        if($exit -ne 0){throw $err}
        $v=$s|ConvertFrom-Json
        switch($cmd){
            'raid-list' {
                $script:catalog=$v;$sel=ItemId $first;$script:filling=$true
                Fill $first @($v.pools|ForEach-Object {[pscustomobject]@{Id=$_.id;Text=($_.name+' · '+$_.health)}}) $sel
                $script:filling=$false
                $details.Text=if($v.pools.Count){'관리할 저장소 풀을 선택하세요.'}else{'Windows 미러·패리티 저장소 풀이 없습니다. 기존 데이터를 보존하려면 빈 디스크로 풀을 먼저 준비하세요.'}
                ShowPool
            }
            'volumes' { $sel=ItemId $first;$script:filling=$true
                Fill $first @($v.volumes|ForEach-Object {[pscustomobject]@{Id=$_.id;Text=($_.drive+'  '+$_.label)}}) $sel
                $script:filling=$false;if(ItemId $first){Reload}else{Fill $second @() ''; $details.Text='보호할 로컬 NTFS 볼륨을 선택하세요.'} }
            {$_ -in 'snapshots','snapshot-policy'} { $id=ItemId $second;if($script:lastSnapshot){$id=$script:lastSnapshot}
                Fill $second @($v.snapshots|ForEach-Object {[pscustomobject]@{Id=$_.id;Text=($_.time+'  '+$_.id)}}) $id
                $script:lastSnapshot=''
                for($n=0;$n -lt $interval.Items.Count;$n++){if($interval.Items[$n].Id -eq $v.policy.hours){$interval.SelectedIndex=$n}}
                if($cmd -eq 'snapshot-policy'){$script:notice='자동 생성 주기를 저장했습니다.'}
                $lines=@($script:notice,"복원 시점 $($v.snapshots.Count)개")
                if($v.policy.snapshot){$lines+="최근 자동 생성 · $(([datetime]$v.policy.last).ToLocalTime().ToString('yyyy-MM-dd HH:mm'))"}
                if($v.policy.problem){$lines+="자동 생성 확인 필요 · $($v.policy.problem)"}
                $details.Lines=[string[]]@($lines|Where-Object {$_}) }
            'snapshot-create' {$script:lastSnapshot=$v.snapshot.id;$script:notice='스냅샷을 만들었습니다.';Reload}
            'snapshot-restore' {$script:notice="복원 검증 완료 · $($v.files)개 파일 · $($v.bytes)바이트 · 제외 $($v.skipped)개";$details.Lines=[string[]]@($script:notice,$v.path)}
            'raid-start' {$script:notice='재구축 요청을 접수했습니다. 새로 고침으로 Windows의 진행 상태를 확인하세요.';Reload}
            'raid-finish' {$script:notice='재구축을 확인하고 고장 디스크를 풀에서 분리했습니다.';Reload}
        }
    } catch{$script:running=$null;$script:filling=$false;SetBusy $false;$details.Text=$_.Exception.Message}
})
$browse.add_Click({$d=New-Object Windows.Forms.FolderBrowserDialog;try{if($d.ShowDialog($form) -eq 'OK'){$destination.Text=$d.SelectedPath}}finally{$d.Dispose()}})
if(-not $raid){$schedule.add_Click({
    if(-not (ItemId $first) -or $interval.SelectedIndex -lt 0){$details.Text='보호할 볼륨과 생성 주기를 먼저 선택하세요.';return}
    RunAction @{action='snapshot-policy';volume=(ItemId $first);hours=[int]$interval.SelectedItem.Id}
})}
$first.add_SelectedIndexChanged({if(-not $script:filling -and -not $script:running){$script:notice='';if($raid){ShowPool}else{Fill $second @() '';Reload}}})
$refresh.add_Click({if($raid){Reload}else{RunAction @{action='volumes'}}})
function RebuildAction($op){
    if(-not (ItemId $first) -or -not (ItemId $second) -or -not (ItemId $third)){$details.Text='저장소 풀, 고장 디스크와 교체 디스크를 모두 선택하세요.';return}
    $msg=if($op -eq 'raid-start'){'빈 교체 디스크를 이 풀에 편입하고 미러 또는 패리티를 재구축합니다.'}else{'볼륨이 정상인지 확인한 다음 지정한 고장 디스크를 풀에서 분리합니다.'}
    $msg+=[Environment]::NewLine+$first.Text+[Environment]::NewLine+'고장 · '+$second.Text+[Environment]::NewLine+'교체 · '+$third.Text
    if([Windows.Forms.MessageBox]::Show($form,$msg,'선택한 디스크 확인','YesNo','Warning','Button2') -eq 'Yes'){
        RunAction @{action=$op;pool=(ItemId $first);failed=(ItemId $second);spare=(ItemId $third)}
    }
}
$main.add_Click({if($raid){RebuildAction 'raid-start'}elseif(ItemId $first){RunAction @{action='snapshot-create';volume=(ItemId $first)}}else{$details.Text='보호할 볼륨을 먼저 선택하세요.'}})
$finish.add_Click({if($raid){RebuildAction 'raid-finish'}elseif((ItemId $second) -and $destination.Text -and $relative.Text){
    RunAction @{action='snapshot-restore';volume=(ItemId $first);snapshot=(ItemId $second);source=$relative.Text;destination=$destination.Text}
}else{$details.Text='복원할 시점과 상대 경로, 사본을 둘 폴더를 선택하세요.'}})
$form.add_FormClosing({param($sender,$eventArgs) if($script:running){$eventArgs.Cancel=$true;$details.Text='현재 작업이 끝나면 창을 닫을 수 있습니다.'}})
$form.add_Shown({$timer.Start();Reload})
try{[void]$form.ShowDialog()}finally{$timer.Dispose();$form.Dispose()}
