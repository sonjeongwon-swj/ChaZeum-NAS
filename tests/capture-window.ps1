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
function Save-Window([IntPtr]$handle, [string]$name) {
    $rect = [CzCapture+Rect]::new()
    $deadline = [DateTime]::UtcNow.AddSeconds(8)
    do {
        if (-not [CzCapture]::GetWindowRect($handle, [ref]$rect)) { throw 'No window bounds' }
        $width = $rect.Right - $rect.Left
        $height = $rect.Bottom - $rect.Top
        if ($width -ge 300 -and $height -ge 150) { break }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)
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
