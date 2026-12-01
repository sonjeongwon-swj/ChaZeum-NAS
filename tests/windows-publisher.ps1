$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {throw 'Hosted disposable runner required'}
Add-Type @'
using System;
using System.Collections.Generic;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;
public static class PublisherUI {
    private delegate bool Walk(IntPtr h, IntPtr data);
    [DllImport("user32",CharSet=CharSet.Unicode)] private static extern IntPtr FindWindow(string cls,string name);
    [DllImport("user32")] private static extern bool EnumChildWindows(IntPtr h,Walk callback,IntPtr arg);
    [DllImport("user32",CharSet=CharSet.Unicode)] private static extern int GetClassName(IntPtr w,StringBuilder text,int size);
    [DllImport("user32",CharSet=CharSet.Unicode,EntryPoint="SendMessageW")] private static extern IntPtr Read(IntPtr w,int msg,IntPtr length,StringBuilder s);
    [DllImport("user32",CharSet=CharSet.Unicode,EntryPoint="SendMessageW")] private static extern IntPtr Write(IntPtr w,int msg,IntPtr ignored,string s);
    [DllImport("user32",EntryPoint="PostMessageW")] public static extern bool Post(IntPtr w,int msg,IntPtr a,IntPtr b);
    [StructLayout(LayoutKind.Sequential)] private struct Rect { public int left,top,right,bottom; }
    [DllImport("user32")] private static extern bool GetWindowRect(IntPtr h,out Rect r);
    public static IntPtr Form(){return FindWindow(null,"차즘 NAS · 운영자 후원 메일");}
    private static List<IntPtr> Children(IntPtr h){var found=new List<IntPtr>();EnumChildWindows(h,(w,n)=>{found.Add(w);return true;},IntPtr.Zero);return found;}
    private static string Text(IntPtr h){var b=new StringBuilder(1400);Read(h,13,(IntPtr)b.Capacity,b);return b.ToString();}
    private static string Class(IntPtr h){var b=new StringBuilder(256);GetClassName(h,b,b.Capacity);return b.ToString();}
    private static Rect Bounds(IntPtr h){Rect r;GetWindowRect(h,out r);return r;}
    public static IntPtr Named(IntPtr h,string text){return Children(h).FirstOrDefault(w=>Text(w)==text);}
    public static IntPtr[] Edits(IntPtr h){return Children(h).Where(w=>Class(w).IndexOf(".EDIT.",StringComparison.OrdinalIgnoreCase)>=0).OrderBy(w=>Bounds(w).top).ThenBy(w=>Bounds(w).left).ToArray();}
    public static void Set(IntPtr h,string text){Write(h,12,IntPtr.Zero,text);}
    public static void Click(IntPtr h,string title){var w=Named(h,title);if(w==IntPtr.Zero||!Post(w,0xf5,IntPtr.Zero,IntPtr.Zero))throw new Exception("Missing button: "+title);}
}
'@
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
function Wait-Until($name,[scriptblock]$predicate) {
    $limit=[datetime]::UtcNow.AddSeconds(30)
    do { $result=& $predicate; if ($result){return $result}; Start-Sleep -Milliseconds 150 } while ([datetime]::UtcNow -lt $limit)
    throw "Timed out waiting for $name"
}
function Click-Button($name) { [PublisherUI]::Click($form,$name) }
try {
    $form=Wait-Until 'native operator window' { $w=[PublisherUI]::Form(); if($w -ne [IntPtr]::Zero -and [PublisherUI]::Edits($w).Count -eq 8){ $w } }
    $edits=[PublisherUI]::Edits($form)
    [PublisherUI]::Set($edits[0],'VM-TEST-001')
    [PublisherUI]::Set($edits[1],'10000')
    [PublisherUI]::Set($edits[2],'supporter@example.invalid')
    Click-Button '메일 본문 복사'
    $null=Wait-Until 'requires deposit confirmation' {[PublisherUI]::Named($form,'은행 거래 내역에서 입금을 확인하고 확인란을 선택하세요.') -ne [IntPtr]::Zero}
    Click-Button '계좌에서 위 금액의 입금을 직접 확인했습니다.'
    Click-Button '메일 본문 복사'
    $body=Wait-Until 'supporter email on clipboard' {$v=Get-Clipboard -Raw; if($v -match 'CZ1-[A-Za-z0-9_-]{86}' -and $v -match 'CZM-[a-f0-9]{32}' -and $v.Contains('supporter@example.invalid')) {$v}}
    Save-Window $form 'operator'
    Click-Button '직접 발송 완료'
    $null=Wait-Until 'manual delivery recorded' {[PublisherUI]::Named($form,'직접 발송한 것으로 기록했습니다.') -ne [IntPtr]::Zero}
    & $runner -c "import os,sqlite3,pathlib; p=pathlib.Path(os.environ['LOCALAPPDATA'])/'ChaZeumNAS-Publisher'/'donations.sqlite3'; r=sqlite3.connect(p).execute('SELECT won,state FROM donations').fetchall(); assert r==[(10000,'sent')],r"
    if ($LASTEXITCODE) {throw 'Delivery ledger did not match the operator actions'}
    'PASS: native operator window, deposit approval, email-bound serial, copied email and manual delivery ledger. Only synthetic test data was used.' | Set-Content 'publisher-result.txt' -Encoding utf8
} finally {
    if($form){[void][PublisherUI]::Post($form,0x10,[IntPtr]::Zero,[IntPtr]::Zero)}
    if(!$proc.WaitForExit(15000)){throw 'Operator form did not close'}
}
