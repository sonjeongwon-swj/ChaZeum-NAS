$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()
$form = New-Object Windows.Forms.Form
$form.Text = '차즘 NAS · 운영자 후원 메일'
$form.Font = New-Object Drawing.Font('Malgun Gothic', 10)
$form.AutoScaleMode = 'Font'
$form.StartPosition = 'CenterScreen'
$form.ClientSize = New-Object Drawing.Size(640, 680)
$form.AutoScroll = $true
function Field($type, $caption, $x, $y, $w, $h) {
    $v = New-Object ("Windows.Forms." + $type)
    $v.Text = $caption
    $v.SetBounds($x,$y,$w,$h)
    $form.Controls.Add($v)
    return $v
}
function InputField($label,$x,$y,$w) {
    $null = Field Label $label $x $y $w 24
    return Field TextBox '' $x ($y+25) $w 30
}
function Start-Request($request) {
    $info = New-Object Diagnostics.ProcessStartInfo
    $info.FileName = $env:CZ_MAIL_PYTHON
    $info.Arguments = '"' + $env:CZ_MAIL_SCRIPT + '" --console-request'
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.RedirectStandardInput = $true
    $info.RedirectStandardOutput = $true
    $info.StandardOutputEncoding = [Text.Encoding]::UTF8
    $p = [Diagnostics.Process]::Start($info)
    $data = [Text.Encoding]::UTF8.GetBytes(($request | ConvertTo-Json -Depth 4 -Compress))
    try { $p.StandardInput.BaseStream.Write($data,0,$data.Length) } finally { $p.StandardInput.Close() }
    return $p
}
function Read-Reply($p) {
    try {
        $raw = $p.StandardOutput.ReadToEnd()
        $p.WaitForExit()
        if ($p.ExitCode -ne 0 -or !$raw) { throw '운영자 키와 프로그램 실행 환경을 확인하세요.' }
        $result = $raw | ConvertFrom-Json
        if ($result.error) { throw [string]$result.error }
        return $result
    } finally { $p.Dispose() }
}
$null = Field Label '거래 내역 확인 후 후원자에게 시리얼을 발송합니다.' 20 12 600 28
$null = Field Label '발송 대기 거래' 20 47 160 25
$pending = Field ComboBox '' 20 74 596 30
$pending.DropDownStyle = 'DropDownList'
$receipt = InputField '은행 거래번호 (거래당 고유 값)' 20 116 376
$amount = InputField '확인한 입금액 (원)' 416 116 200
$recipient = InputField '후원자 이메일' 20 178 596
$verified = Field CheckBox '계좌에서 위 금액의 입금을 직접 확인했습니다.' 20 239 596 28
$sender = InputField '발송 이메일' 20 286 290
$account = InputField 'SMTP 계정' 326 286 290
$hostBox = InputField 'SMTP 서버' 20 347 290
$port = InputField '포트' 326 347 98
$null = Field Label '연결 보안' 449 347 165 24
$security = Field ComboBox '' 449 372 167 30
$security.DropDownStyle = 'DropDownList'
[void]$security.Items.AddRange(@('TLS','STARTTLS'))
$security.SelectedIndex = 0
$port.Text = '465'
$security.Add_SelectedIndexChanged({ if ($security.Text -eq 'TLS') {$port.Text='465'} else {$port.Text='587'} })
$password = InputField 'SMTP 앱 비밀번호 (저장한 경우 비워 두세요)' 20 409 380
$password.UseSystemPasswordChar = $true
$connect = Field Button '발송 연결 확인' 423 430 193 34
$remember = Field CheckBox '이 Windows 계정에 발송 인증 저장' 20 469 598 26
$reviewed = Field CheckBox '이전 발송 내역을 확인했으며 같은 시리얼을 다시 보냅니다.' 20 497 600 28
$copy = Field Button '메일 본문 복사' 297 542 148 40
$mark = Field Button '직접 발송 완료' 454 542 162 40
$send = Field Button '시리얼 발급 및 이메일 발송' 20 542 268 40
$status = Field Label '' 20 614 598 53
function Load-Pending([bool]$loadMail) {
    $content = Read-Reply (Start-Request @{action='load'})
    if ($loadMail) {
        $prefs = $content.settings
        $remember.Checked = [bool]$prefs.remember
        foreach ($pair in @(@($sender,'sender'),@($account,'user'),@($hostBox,'host'),@($security,'security'),@($port,'port'))) {
            $v = $prefs.($pair[1])
            if ($v) { $pair[0].Text = [string]$v }
        }
    }
    $script:rows = @($content.pending | Where-Object { $null -ne $_ })
    $pending.Items.Clear()
    foreach ($row in $script:rows) { [void]$pending.Items.Add(([string]$row.receipt + '   ' + $row.email)) }
}
$pending.Add_SelectedIndexChanged({
    if ($pending.SelectedIndex -ge 0) {
        $row = $script:rows[$pending.SelectedIndex]
        $receipt.Text = $row.receipt
        $amount.Text = [string]$row.won
        $recipient.Text = $row.email
        $verified.Checked = $false
        $reviewed.Checked = $false
    }
})
$script:active = $null
$timer = New-Object Windows.Forms.Timer
$timer.Interval = 250
$timer.Add_Tick({
    if (!$script:active -or !$script:active.HasExited) { return }
    $timer.Stop()
    try {
        $reply = Read-Reply $script:active
        if ($reply.body) { [Windows.Forms.Clipboard]::SetText([string]$reply.body) }
        $status.Text = $reply.message
        $verified.Checked = $false
        $reviewed.Checked = $false
    } catch { $status.Text = $_.Exception.Message }
    finally { $script:active = $null; $send.Enabled = $true; $copy.Enabled = $true; $mark.Enabled = $true; $connect.Enabled = $true }
    try { Load-Pending $false } catch { $status.Text += ' 대기 목록을 다시 열어 확인하세요.' }
})
function Submit($action) {
    if ($action -in @('send','prepare') -and !$verified.Checked) { $status.Text='은행 거래 내역에서 입금을 확인하고 확인란을 선택하세요.'; return }
    try {
        $mail = @{sender=$sender.Text;user=$account.Text;host=$hostBox.Text;port=$port.Text;security=$security.Text;password=$password.Text}
        $script:active = Start-Request @{action=$action;receipt=$receipt.Text;won=$amount.Text;email=$recipient.Text;confirmed=$verified.Checked;reviewed=$reviewed.Checked;remember=$remember.Checked;mail=$mail}
        $send.Enabled = $false
        $copy.Enabled = $false
        $mark.Enabled = $false
        $connect.Enabled = $false
        $status.Text = '선택한 거래를 처리하고 있습니다.'
        $timer.Start()
    } catch { $status.Text = $_.Exception.Message }
}
$send.Add_Click({ Submit 'send' })
$copy.Add_Click({ Submit 'prepare' })
$mark.Add_Click({ Submit 'mark-sent' })
$connect.Add_Click({ Submit 'connect' })
$form.Add_Shown({ try { Load-Pending $true } catch { $status.Text = $_.Exception.Message } })
$form.Add_FormClosing({ param($s,$eventArgs) if ($script:active) { $eventArgs.Cancel = $true; $status.Text = '발송 결과를 기다리고 있습니다.' } })
try { [void]$form.ShowDialog() } finally { $timer.Dispose(); $form.Dispose() }
