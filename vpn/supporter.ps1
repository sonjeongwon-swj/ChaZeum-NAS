$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()

function Invoke-Registration([string]$action, $request) {
    $start = New-Object Diagnostics.ProcessStartInfo
    $start.FileName = $env:CZ_SUPPORT_HOST
    $start.Arguments = "supporter $action"
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardInput = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.StandardOutputEncoding = [Text.Encoding]::UTF8
    $start.StandardErrorEncoding = [Text.Encoding]::UTF8
    $proc = [Diagnostics.Process]::Start($start)
    try {
        if ($null -ne $request) {
            $bytes = [Text.Encoding]::UTF8.GetBytes(($request | ConvertTo-Json -Compress))
            $proc.StandardInput.BaseStream.Write($bytes, 0, $bytes.Length)
        }
        $proc.StandardInput.Close()
        $out = $proc.StandardOutput.ReadToEnd()
        $err = $proc.StandardError.ReadToEnd()
        $proc.WaitForExit()
        if ($proc.ExitCode -ne 0) { throw $err.Trim() }
        return $out.Trim()
    } finally { $proc.Dispose() }
}

$form = New-Object Windows.Forms.Form
$form.Text = '차즘 NAS · 이용 상태와 후원 등록'
$form.StartPosition = 'CenterScreen'
$form.AutoScaleMode = 'Font'
$form.Font = New-Object Drawing.Font('Malgun Gothic', 10)
$form.ClientSize = New-Object Drawing.Size(590, 365)
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
function Field($type, $caption, $x, $y, $w, $h) {
    $control = New-Object ("Windows.Forms." + $type)
    $control.Text = $caption
    $control.SetBounds($x, $y, $w, $h)
    $form.Controls.Add($control)
    return $control
}
$state = Field Label '' 24 18 540 32
$state.Font = New-Object Drawing.Font('Malgun Gothic', 14, [Drawing.FontStyle]::Bold)
$null = Field Label "30일 체험 후에도 모든 기능을 무료로 이용할 수 있습니다.`r`n1만 원 이상 자율 후원하고, 입금 확인 메일로 받은 시리얼을 등록하세요." 24 62 545 54
$null = Field Label '후원 메일을 받은 이메일 주소' 24 125 540 25
$address = Field TextBox '' 24 152 540 30
$null = Field Label '후원자 시리얼' 24 191 540 25
$code = Field TextBox '' 24 217 540 30
$notice = Field Label '' 24 260 540 46
$submit = Field Button '이메일과 시리얼 등록' 24 312 220 36
$close = Field Button '닫기' 462 312 102 36
$form.AcceptButton = $submit
$form.CancelButton = $close
$close.Add_Click({ $form.Close() })
try { $state.Text = Invoke-Registration 'status' $null }
catch { $state.Text = '무료 이용'; $notice.Text = '이용 상태를 읽지 못했습니다. NAS 기능은 계속 이용할 수 있습니다.' }
$submit.Add_Click({
    try {
        $state.Text = Invoke-Registration 'register' @{Email=$address.Text; Serial=$code.Text}
        $address.Clear()
        $code.Clear()
        $notice.Text = '후원자로 등록됐습니다. 차즘 NAS를 응원해 주셔서 고맙습니다.'
    } catch { $notice.Text = $_.Exception.Message }
})
try { [void]$form.ShowDialog() } finally { $form.Dispose() }
