$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {throw 'Hosted disposable runner required'}
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
. "$PSScriptRoot/capture-window.ps1"
$dir=Join-Path $env:RUNNER_TEMP ('cz-operator-'+[guid]::NewGuid().ToString('N'))
[void](New-Item -ItemType Directory -Path $dir)
$env:LOCALAPPDATA=Join-Path $dir 'profile'
$env:PYTHONUTF8='1'
Copy-Item -LiteralPath 'publisher/supporter_mail.py','publisher/supporter-console.ps1' -Destination $dir
$runner=(Get-Command python.exe).Source
$scriptFile=Join-Path $dir 'supporter_mail.py'
& $runner $scriptFile --init-key (Join-Path $dir 'publisher.pub')
if ($LASTEXITCODE) {throw 'Fixture key initialization failed'}
$psi=[Diagnostics.ProcessStartInfo]::new($runner)
$psi.UseShellExecute=$false
$psi.ArgumentList.Add($scriptFile)
$proc=[Diagnostics.Process]::Start($psi)
$desc=[Windows.Automation.TreeScope]::Descendants
function Named($element,$name) {
    $match=[Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty,$name)
    $element.FindFirst($desc,$match)
}
function Wait-Until($name,[scriptblock]$predicate) {
    $limit=[datetime]::UtcNow.AddSeconds(30)
    do { $result=& $predicate; if ($result){return $result}; Start-Sleep -Milliseconds 150 } while ([datetime]::UtcNow -lt $limit)
    throw "Timed out waiting for $name"
}
function Click-Button($name) {
    $b=Named $form $name
    $b.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke()
}
try {
    $root=[Windows.Automation.AutomationElement]::RootElement
    $form=Wait-Until 'operator form' {Named $root '차즘 NAS · 운영자 후원 메일'}
    $match=[Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty,[Windows.Automation.ControlType]::Edit)
    $edits=@($form.FindAll($desc,$match) | Sort-Object {$_.Current.BoundingRectangle.Top},{$_.Current.BoundingRectangle.Left})
    if ($edits.Count -ne 8) {throw "Unexpected operator fields $($edits.Count)"}
    $edits[0].GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue('VM-TEST-001')
    $edits[1].GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue('10000')
    $edits[2].GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue('supporter@example.invalid')
    Click-Button '메일 본문 복사'
    $null=Wait-Until 'requires deposit confirmation' {Named $form '은행 거래 내역에서 입금을 확인하고 확인란을 선택하세요.'}
    $checkbox=Named $form '계좌에서 위 금액의 입금을 직접 확인했습니다.'
    $checkbox.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern).Toggle()
    Click-Button '메일 본문 복사'
    $body=Wait-Until 'supporter email on clipboard' {$v=Get-Clipboard -Raw; if($v -match 'CZ1-[A-Za-z0-9_-]{86}' -and $v -match 'CZM-[a-f0-9]{32}' -and $v.Contains('supporter@example.invalid')) {$v}}
    Save-Window ([IntPtr]$form.Current.NativeWindowHandle) 'operator'
    Click-Button '직접 발송 완료'
    $null=Wait-Until 'manual delivery recorded' {Named $form '직접 발송한 것으로 기록했습니다.'}
    & $runner -c "import os,sqlite3,pathlib; p=pathlib.Path(os.environ['LOCALAPPDATA'])/'ChaZeumNAS-Publisher'/'donations.sqlite3'; r=sqlite3.connect(p).execute('SELECT won,state FROM donations').fetchall(); assert r==[(10000,'sent')],r"
    if ($LASTEXITCODE) {throw 'Delivery ledger did not match the operator actions'}
    'PASS: native operator window, deposit approval, email-bound serial, copied email and manual delivery ledger. Only synthetic test data was used.' | Set-Content 'publisher-result.txt' -Encoding utf8
} finally {
    if($form){$form.GetCurrentPattern([Windows.Automation.WindowPattern]::Pattern).Close()}
    if(!$proc.WaitForExit(15000)){throw 'Operator form did not close'}
}
