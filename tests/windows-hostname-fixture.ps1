# Exercise the release EXE against the two different names returned by Windows.
# Only the volatile TCP/IP host name on a disposable hosted runner is used.
function Invoke-WithLongDnsName([scriptblock]$Test) {
    if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
        throw 'This test requires an isolated GitHub-hosted Windows runner.'
    }
    Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Text;
public static class ChaZeumComputerNames {
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    private static extern bool GetComputerNameEx(int format, StringBuilder text, ref uint size);
    public static string Read(int format) {
        var text = new StringBuilder(256);
        uint size = (uint)text.Capacity;
        if (!GetComputerNameEx(format, text, ref size))
            throw new Win32Exception(Marshal.GetLastWin32Error());
        return text.ToString();
    }
}
'@
    $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Services\Tcpip\Parameters', $true)
    try {
        $original = $key.GetValue('Hostname')
        $kind = $key.GetValueKind('Hostname')
        $dns = [ChaZeumComputerNames]::Read(5)
        $short = [ChaZeumComputerNames]::Read(4)
        if ($short.Length -lt 1 -or $short.Length -gt 15) { throw 'Unexpected native NetBIOS name' }
        $long = [guid]::NewGuid().ToString()
        try {
            $key.SetValue('Hostname', $long, $kind)
            if ([ChaZeumComputerNames]::Read(5) -cne $long -or [ChaZeumComputerNames]::Read(4) -cne $short) {
                throw 'The Windows name APIs did not expose the required 36-character DNS test case.'
            }
            Write-Host "Confirmed via GetComputerNameExW: physical DNS length 36, NetBIOS length $($short.Length)"
            & $Test
            "PASS - native Windows physical DNS length 36, NetBIOS length $($short.Length)" | Set-Content 'hostname-results.txt'
        } finally {
            $key.SetValue('Hostname', $original, $kind)
            if ([ChaZeumComputerNames]::Read(5) -cne $dns) { throw 'The runner hostname was not restored' }
        }
    } finally {
        $key.Dispose()
    }
}
