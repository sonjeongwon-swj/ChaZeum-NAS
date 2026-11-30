# These disk images only exist on disposable GitHub-hosted Windows test machines.
function New-RecoveryDiskImages {
    param([int]$Count=4,[uint64]$MaximumMiB=6144)
    if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or -not $env:RUNNER_TEMP) {
        throw 'Disposable hosted Windows test machine required.'
    }
    $root = Join-Path $env:RUNNER_TEMP ('cz-disks-' + [guid]::NewGuid().ToString('N'))
    $null = New-Item -ItemType Directory -Path $root
    $result = @()
    foreach ($n in 1..$Count) {
        $path = Join-Path $root "member-$n.vhdx"
        if (Test-Path -LiteralPath $path) { throw 'Fixture path already exists' }
        $known = @(Get-PhysicalDisk | ForEach-Object UniqueId)
        $commands = @('create vdisk file="{0}" maximum={1} type=expandable' -f $path,$MaximumMiB) + @("select vdisk file=""$path""", 'attach vdisk', 'exit')
        $file = Join-Path $root "attach-$n.txt"
        $commands | Set-Content -LiteralPath $file -Encoding ascii
        $trace = & diskpart.exe /s $file
        if ($LASTEXITCODE -ne 0) { throw ($trace -join ' ') }
        $until = [datetime]::UtcNow.AddSeconds(25)
        do {
            Update-HostStorageCache
            $disk = Get-DiskImage -ImagePath $path | Get-Disk -ErrorAction Stop
            $new = @(Get-PhysicalDisk | Where-Object { $_.UniqueId -and $_.UniqueId -notin $known -and $_.Size -eq $MaximumMiB*1MB })
            if ($new.Count -eq 1) { break }
            Start-Sleep -Milliseconds 300
        } while ([datetime]::UtcNow -lt $until)
        if ($new.Count -ne 1 -or $disk.IsBoot -or $disk.IsSystem -or $disk.PartitionStyle -ne 'RAW' -or $disk.Size -ne $MaximumMiB*1MB) {
            throw "Could not positively identify the new fixture disk $n"
        }
        Write-Host "Fixture $n : BusType=$($new[0].BusType) CanPool=$($new[0].CanPool) reason=$($new[0].CannotPoolReason) number=$($disk.Number)"
        $result += [pscustomobject]@{ Path=$path; Physical=$new[0]; Number=$disk.Number }
    }
    return $result
}
