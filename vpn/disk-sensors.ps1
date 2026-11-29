# Volume identifiers arrive as JSON data on stdin, independent of PowerShell syntax.
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$ids = @([Console]::In.ReadToEnd() | ConvertFrom-Json)
$parts = @(Get-Partition)
$physical = @(Get-PhysicalDisk -ErrorAction SilentlyContinue)
$results = foreach ($id in $ids) {
    $row = [ordered]@{ID=$id; State=$null; Temperature=$null; Wear=$null; Errors=$null}
    try {
        $part = $parts | Where-Object { $_.AccessPaths -contains $id } | Select-Object -First 1
        if ($null -ne $part) {
            $disk = Get-Disk -Number $part.DiskNumber
            $state = $disk.CimInstanceProperties['HealthStatus']
            if ($null -ne $state -and $null -ne $state.Value) {$row.State = [int]$state.Value}
            $match = @($physical | Where-Object {
                ($disk.UniqueId -and $_.UniqueId -eq $disk.UniqueId) -or
                ($disk.SerialNumber -and $_.SerialNumber -and $_.SerialNumber.Trim() -eq $disk.SerialNumber.Trim())
            })
            if ($match.Count -eq 1) {
                $v = $match[0] | Get-StorageReliabilityCounter
                if ($v.Temperature -gt 0) {$row.Temperature = [int]$v.Temperature}
                if ($null -ne $v.Wear -and $v.Wear -le 100) {$row.Wear = [int]$v.Wear}
                if ($null -ne $v.ReadErrorsUncorrected -or $null -ne $v.WriteErrorsUncorrected) {
                    $row.Errors = [uint64]$v.ReadErrorsUncorrected + [uint64]$v.WriteErrorsUncorrected
                }
            }
        }
    } catch { }
    [pscustomobject]$row
}
[Console]::Write((ConvertTo-Json -InputObject @($results) -Compress))
