function Test-SupporterForm($dashboard, $exe, [bool]$capture) {
    $button = 47
    if ([CzWindow]::Read($dashboard,$button) -ne '이용 상태 · 후원 등록') { throw 'Supporter action missing' }
    [CzWindow]::Click($dashboard,$button)
    $limit = [DateTime]::UtcNow.AddSeconds(25)
    do {
        $form = [CzWindow]::FindWindow('#32770','차즘 NAS · 이용 상태와 후원 등록')
        if ([CzWindow]::IsWindowVisible($form)) { break }
        Start-Sleep -Milliseconds 120
    } while ([DateTime]::UtcNow -lt $limit)
    if (![CzWindow]::IsWindowVisible($form)) { throw 'Supporter form did not open' }
    try {
        if ([CzWindow]::Read($form,320) -ne '체험 30일 남음') { throw 'Unexpected trial label in dialog' }
        [CzWindow]::Click($form,1)
        $until=[datetime]::UtcNow.AddSeconds(6)
        do { $problem=[CzWindow]::Read($form,323); if($problem){break}; Start-Sleep -Milliseconds 80 } while([datetime]::UtcNow -lt $until)
        if(!$problem.Contains('이메일')){throw 'The form did not validate a blank registration'}
        $p = [Diagnostics.ProcessStartInfo]::new()
        $p.FileName=$exe; $p.Arguments='supporter status'; $p.UseShellExecute=$false; $p.RedirectStandardOutput=$true
        $p.StandardOutputEncoding=[Text.Encoding]::UTF8
        $proc=[Diagnostics.Process]::Start($p)
        try { $status=$proc.StandardOutput.ReadToEnd().Trim(); $proc.WaitForExit(); if ($proc.ExitCode -ne 0 -or $status -ne '체험 30일 남음'){throw 'Unexpected first-launch status'} } finally { $proc.Dispose() }
        if ($capture) { Save-Window $form 'supporter' }
    } finally { [void][CzFixtureReader]::Post($form,0x10,[IntPtr]::Zero,[IntPtr]::Zero) }
}
