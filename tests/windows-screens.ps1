# Capture only our own top-level windows on the same disposable Windows image as the QA job.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'A disposable GitHub-hosted Windows VM is required.'
}
$setup = Get-Item -LiteralPath 'candidate/Chazeum-NAS_Setup_6.1.0.0.exe'
$expected = '60e19a643fb91b07df18623b76091becf18547209128c2e3e5ae6dd4e91aad3f'
if ((Get-FileHash -LiteralPath $setup.FullName).Hash -ne $expected -or $setup.VersionInfo.FileVersion -ne '6.1.0.0') {
    throw 'The candidate differs from the original double-build QA run.'
}
if (Get-Service -Name 'ChaZeumNAS6*' -ErrorAction SilentlyContinue) {
    throw 'Expected a clean VM with neither role installed.'
}
Add-Type -Path "$PSScriptRoot/windows-ui.cs"
Add-Type -Path "$PSScriptRoot/windows-dialogs.cs"
Add-Type -AssemblyName System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class CzCapture {
    [StructLayout(LayoutKind.Sequential)]
    public struct Rect { public int Left, Top, Right, Bottom; }
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr w, out Rect area);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr w, IntPtr dc, uint flags);
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll", EntryPoint="PostMessageW")]
    public static extern bool Post(IntPtr w, uint message, IntPtr value, IntPtr data);
}
'@
$null = [CzCapture]::SetProcessDPIAware()
$out = New-Item -ItemType Directory -Path screenshots -Force
function Wait-For([scriptblock]$check, [string]$label) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        $value = & $check
        if ($value) { return $value }
        Start-Sleep -Milliseconds 200
    } while ($timer.Elapsed.TotalSeconds -lt 55)
    [ChaZeumTestDialogs]::VisibleText() | ForEach-Object { Write-Host $_ }
    throw "Timed out waiting for $label"
}
function Save-Window([IntPtr]$handle, [string]$name) {
    $rect = [CzCapture+Rect]::new()
    if (-not [CzCapture]::GetWindowRect($handle, [ref]$rect)) { throw 'No window bounds' }
    $width = $rect.Right - $rect.Left
    $height = $rect.Bottom - $rect.Top
    if ($width -lt 300 -or $height -lt 150) { throw "Unexpected $name bounds ($width x $height)" }
    $bitmap = [Drawing.Bitmap]::new($width, $height, [Drawing.Imaging.PixelFormat]::Format24bppRgb)
    try {
        foreach ($flags in 2, 0) {
            $graphics = [Drawing.Graphics]::FromImage($bitmap)
            try {
                $dc = $graphics.GetHdc()
                try { $painted = [CzCapture]::PrintWindow($handle, $dc, $flags) }
                finally { $graphics.ReleaseHdc($dc) }
            } finally { $graphics.Dispose() }
            if (-not $painted) { continue }
            $colors = [Collections.Generic.HashSet[int]]::new()
            for ($y = 10; $y -lt $height; $y += 9) {
                for ($x = 10; $x -lt $width; $x += 9) { $null = $colors.Add($bitmap.GetPixel($x, $y).ToArgb()) }
            }
            if ($colors.Count -ge 12) {
                $bitmap.Save((Join-Path $out.FullName "$name.png"), [Drawing.Imaging.ImageFormat]::Png)
                Write-Host "$name   $width x $height"
                return
            }
        }
        throw "Windows returned a blank capture for $name"
    } finally { $bitmap.Dispose() }
}

$process = Start-Process -FilePath $setup.FullName -PassThru
$chooser = Wait-For {
    $window = [CzWindow]::FindWindow('#32770', '차즘 NAS 6.1.0.0 통합 설치')
    if ($window -ne [IntPtr]::Zero) {
        [uint32]$owner = 0
        $null = [CzWindow]::GetWindowThreadProcessId($window, [ref]$owner)
        if ($owner -eq $process.Id) { $window }
    }
} 'the role chooser'
Start-Sleep -Milliseconds 450
Save-Window $chooser '00-setup'
# Click only the server command link in this installer's own TaskDialog (TDM_CLICK_BUTTON).
if (-not [CzCapture]::Post($chooser, 0x466, [IntPtr]201, [IntPtr]::Zero)) { throw 'Server selection failed' }
$dashboard = Wait-For {
    $window = [CzWindow]::FindWindow('ChaZeumNAS61DashboardServer', '차즘 NAS 6.1 · 서버용')
    if ($window -ne [IntPtr]::Zero) { $window }
} 'the native server dashboard'
$null = Wait-For { (Get-Service 'ChaZeumNAS6Server' -ErrorAction SilentlyContinue).Status -eq 'Running' } 'the server service'
if (Get-Service 'ChaZeumNAS6Client' -ErrorAction SilentlyContinue) { throw 'Unexpected client service' }
$names = '01-files', '02-media', '03-photos', '04-backup', '05-sync', '06-vpn'
$labels = '파일 서버', '미디어 서버', '사진 서버', '백업 서버', '동기화 서버', 'VPN 서버'
for ($i = 0; $i -lt $names.Length; $i++) {
    [CzWindow]::Click($dashboard, (100 + $i))
    $null = Wait-For { [CzWindow]::Read($dashboard, 4) -eq $labels[$i] } $labels[$i]
    if ([CzWindow]::Read($dashboard, 8) -ne '') { throw 'Expected an unconfigured folder' }
    Start-Sleep -Milliseconds 250
    Save-Window $dashboard $names[$i]
}
