$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()
$form=New-Object Windows.Forms.Form
$form.Text='차즘 NAS · 빈 디스크 준비'
$form.AutoScaleMode='Dpi';$form.StartPosition='CenterScreen'
$form.Font=New-Object Drawing.Font('맑은 고딕',10)
$form.BackColor=[Drawing.Color]::FromArgb(246,248,251)
$form.ClientSize=New-Object Drawing.Size(760,529);$form.MinimumSize=New-Object Drawing.Size(690,550)
$panel=New-Object Windows.Forms.TableLayoutPanel
$panel.Dock='Fill';$panel.Padding=New-Object Windows.Forms.Padding(22)
$panel.ColumnCount=1;$panel.RowCount=0;$form.Controls.Add($panel)
function AddRow($control,$height,[bool]$grow=$false){
    $n=$panel.RowCount;$panel.RowCount=$n+1
    $unit=if($grow){'Percent'}else{'Absolute'}
    [void]$panel.RowStyles.Add((New-Object Windows.Forms.RowStyle($unit,[float]$height)))
    $control.Dock='Fill';$panel.Controls.Add($control,0,$n)
}
function Caption([string]$text){$c=New-Object Windows.Forms.Label;$c.Text=$text;$c.AutoSize=$true;$c.TextAlign='MiddleLeft';$c}
function Button([string]$text){$b=New-Object Windows.Forms.Button;$b.Text=$text;$b.AutoSize=$true;$b.Height=32;$b}
$header=Caption '빈 디스크 준비';$header.Font=New-Object Drawing.Font('맑은 고딕',18,[Drawing.FontStyle]::Bold)
AddRow $header 47
AddRow (Caption '새 NTFS 볼륨에 사용할 빈 디스크를 직접 선택하세요. 기존 자료가 있는 디스크는 연결된 디스크에서 열 수 있습니다.') 50
$list=New-Object Windows.Forms.CheckedListBox
$list.Name='candidates';$list.CheckOnClick=$true;$list.DisplayMember='Text';$list.HorizontalScrollbar=$true;$list.IntegralHeight=$false
AddRow $list 100 $true
$options=New-Object Windows.Forms.FlowLayoutPanel;$options.WrapContents=$false
$options.Controls.Add((Caption '구성 방식'))
$layout=New-Object Windows.Forms.ComboBox;$layout.Name='layout';$layout.Width=157;$layout.DropDownStyle='DropDownList'
[void]$layout.Items.Add('단독 디스크');[void]$layout.Items.Add('양방향 미러');[void]$layout.Items.Add('패리티');$layout.SelectedIndex=0
$options.Controls.Add($layout);$options.Controls.Add((Caption '볼륨 용량 (GiB)'))
$size=New-Object Windows.Forms.NumericUpDown;$size.Name='size';$size.Maximum=8388608;$size.Minimum=0;$size.Width=105
$options.Controls.Add($size);$options.Controls.Add((Caption '0 = 최대'));AddRow $options 44
AddRow (Caption '단독은 1개, 양방향 미러는 2개 이상, 패리티는 3개 이상을 선택하세요.') 38
$actions=New-Object Windows.Forms.FlowLayoutPanel;$actions.WrapContents=$false
$refresh=Button '새로 고침';$prepare=Button '선택한 디스크 준비';$manage=Button 'Windows 디스크 관리'
foreach($button in @($refresh,$prepare,$manage)){$actions.Controls.Add($button)}
AddRow $actions 45
$status=New-Object Windows.Forms.TextBox;$status.ReadOnly=$true;$status.Multiline=$true;$status.ScrollBars='Vertical';$status.BackColor=[Drawing.Color]::White
AddRow $status 74
$script:proc=$null;$script:operation='';$script:lastRead=[datetime]::MinValue
$script:lastChoice='';$script:request='';$script:success='';$script:confirming=$false
function RunDrive($body){
    if($script:proc){return}
    $i=New-Object Diagnostics.ProcessStartInfo
    $i.FileName=$env:CZ_RECOVERY_APP;$i.Arguments='recovery';$i.UseShellExecute=$false;$i.CreateNoWindow=$true
    $i.RedirectStandardInput=$true;$i.RedirectStandardOutput=$true;$i.RedirectStandardError=$true
    $i.StandardOutputEncoding=[Text.Encoding]::UTF8;$i.StandardErrorEncoding=[Text.Encoding]::UTF8
    try{
        $script:operation=$body.action
        $script:proc=[Diagnostics.Process]::Start($i)
        $script:out=$script:proc.StandardOutput.ReadToEndAsync();$script:err=$script:proc.StandardError.ReadToEndAsync()
        $bytes=[Text.Encoding]::UTF8.GetBytes(($body|ConvertTo-Json -Compress))
        $script:proc.StandardInput.BaseStream.Write($bytes,0,$bytes.Length);$script:proc.StandardInput.Close()
        if($body.action -eq 'drive-prepare'){$panel.Enabled=$false;$status.Text='선택한 디스크를 준비하고 있습니다…'}
    }catch{$status.Text=$_.Exception.Message;if($script:proc){$script:proc.Dispose()};$script:proc=$null;$panel.Enabled=$true}
}
function ReadDrives {RunDrive @{action='drive-list'}}
$timer=New-Object Windows.Forms.Timer;$timer.Interval=250
$timer.add_Tick({
    if($script:confirming){return}
    if(-not $script:proc){
        if(([datetime]::UtcNow-$script:lastRead).TotalSeconds -gt 15){ReadDrives}
        return
    }
    if(-not $script:proc.HasExited){return}
    try {
        $p=$script:proc;$code=$p.ExitCode;$o=$script:out.GetAwaiter().GetResult();$e=$script:err.GetAwaiter().GetResult()
        $p.Dispose();$script:proc=$null;$panel.Enabled=$true;$script:lastRead=[datetime]::UtcNow
        if($code -ne 0){throw $e}
        $value=$o|ConvertFrom-Json
        if($script:operation -eq 'drive-prepare'){
            $script:success='준비 완료 · '+$value.drive+'  '+$value.name
            $status.Text=$script:success;ReadDrives;return
        }
        $checked=@($list.CheckedItems|ForEach-Object {$_.Id})
        $list.BeginUpdate()
        try {
            $list.Items.Clear()
            foreach($d in @($value.rows|Where-Object {$_.blank -and $_.present -and -not $_.system}|Sort-Object number)){
                $cap=if($d.size -ge 1e12){'{0:N2} TB' -f ($d.size/1e12)}else{'{0:N1} GB' -f ($d.size/1e9)}
                $item=[pscustomobject]@{Id=$d.id;Eligible=$d.eligible;Text=('디스크 {0} · {1} · {2} · {3}' -f $d.number,$d.name,$cap,$d.id)}
                [void]$list.Items.Add($item,[bool]($d.id -in $checked))
            }
        }finally{$list.EndUpdate()}
        $status.Text=if($script:success){$script:success}elseif($list.Items.Count){'준비할 디스크를 선택하세요.'}else{'온라인 상태인 빈 RAW 디스크가 없습니다.'}
    }catch{$script:proc=$null;$panel.Enabled=$true;$script:lastRead=[datetime]::UtcNow;$status.Text=$_.Exception.Message}
})
$refresh.add_Click({ReadDrives})
$manage.add_Click({Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) 'mmc.exe') -ArgumentList (Join-Path ([Environment]::SystemDirectory) 'diskmgmt.msc')})
$prepare.add_Click({
    if($script:proc){$status.Text='디스크 조회가 끝나면 다시 선택하세요.';return}
    $chosen=@($list.CheckedItems);$count=$chosen.Count
    $mode=@('Standalone','Mirror','Parity')[$layout.SelectedIndex]
    if(($mode -eq 'Standalone' -and $count -ne 1) -or ($mode -eq 'Mirror' -and $count -lt 2) -or ($mode -eq 'Parity' -and $count -lt 3)){
        $status.Text='구성 방식에 맞는 수의 빈 디스크를 선택하세요.';return
    }
    if($mode -ne 'Standalone' -and @($chosen|Where-Object {-not $_.Eligible}).Count){$status.Text='Windows 저장소 공간에 추가할 수 있는 디스크를 선택하세요.';return}
    $ids=@($chosen|ForEach-Object {$_.Id})
    $capacity=if($size.Value){[string]$size.Value+' GiB'}else{'최대 용량'}
    $msg=@('다음 빈 디스크에 새 NTFS 볼륨을 만듭니다.',($layout.Text+' · '+$capacity))+@($chosen|ForEach-Object {$_.Text})
    $script:confirming=$true
    try{$answer=[Windows.Forms.MessageBox]::Show($form,($msg -join [Environment]::NewLine),'선택한 빈 디스크 확인','YesNo','Warning','Button2')}
    finally{$script:confirming=$false}
    if($answer -ne 'Yes'){return}
    $choice=(@($ids|Sort-Object)+@($mode,[string]$size.Value))|ConvertTo-Json -Compress
    if($choice -ne $script:lastChoice){$script:request=[guid]::NewGuid().ToString('N');$script:lastChoice=$choice}
    RunDrive @{action='drive-prepare';layout=$mode;disks=$ids;gib=[uint64]$size.Value;requestId=$script:request}
})
$form.add_FormClosing({param($sender,$a) if($script:proc -and $script:operation -eq 'drive-prepare'){$a.Cancel=$true}})
$form.add_Shown({$timer.Start();ReadDrives})
try{[void]$form.ShowDialog()}finally{$timer.Dispose();if($script:proc){$script:proc.Dispose()};$form.Dispose()}
