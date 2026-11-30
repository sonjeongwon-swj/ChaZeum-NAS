param([ValidateSet('6.1.0.0','6.2.0.0','6.2.0.1','6.3.0.0','6.4.0.0','6.4.0.1','6.4.0.2')][string]$Previous='6.1.0.0')
$ErrorActionPreference='Stop'
if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Disposable Windows VM required'}
if(Get-Service 'ChaZeumNAS6*' -ErrorAction SilentlyContinue){throw 'Expected clean VM'}
Add-Type -Path "$PSScriptRoot/windows-ui.cs"
Add-Type -Path "$PSScriptRoot/windows-dialogs.cs"
$hash=@{
    '6.4.0.2'='793b65ba7bb875de50f02aecacfa785afe00c608beb74ac306fc990678873a50'
    '6.4.0.1'='3afaf819ab9b89e14eb24c95668e38cc66328dd0e0b73a97dfa766aafe860869'
    '6.4.0.0'='462ef594126a92eee58b5d03aab563d58c845580960f89f444de6888982a4ff6'
    '6.3.0.0'='8965f8d7b0bf9ecb3158a72436412d29c53f4130f782017c78d110c1711a8ed9'
    '6.1.0.0'='60e19a643fb91b07df18623b76091becf18547209128c2e3e5ae6dd4e91aad3f'
    '6.2.0.1'='8191f2350d8cfd6c48bc937cd5a33655729ff856a3ecc8be87e62491f1f172e7'
    '6.2.0.0'='d6ef73118d679f451c190745dc113fcc78c5112c4260ba54b7a968d85f8a8225'
}
$old=(Resolve-Path "baseline/Chazeum-NAS_Setup_$Previous.exe").Path
$new=(Resolve-Path 'candidate/Chazeum-NAS_Setup_6.4.0.3.exe').Path
if((Get-FileHash -LiteralPath $old).Hash -ne $hash[$Previous]){throw 'Wrong migration fixture'}
$app=Join-Path $env:ProgramFiles 'ChaZeumNAS6-Preview/Server/ChaZeumVPN.exe'
$vault=Join-Path (Split-Path $app) 'vault/config.dpapi'
function InstallVersion($installer,$minor){
    $p=Start-Process -FilePath $installer -ArgumentList '/install-server' -PassThru
    if(-not $p.WaitForExit(60000) -or $p.ExitCode -ne 0){[ChaZeumTestDialogs]::VisibleText() | Write-Host;throw 'Upgrade installer failed'}
    $until=[datetime]::UtcNow.AddSeconds(35)
    do {
        $h=[CzWindow]::FindWindow(("ChaZeumNAS6"+$minor+"DashboardServer"),("차즘 NAS 6."+$minor+" · 서버용"))
        if($h -ne [IntPtr]::Zero -and (Get-Service 'ChaZeumNAS6Server').Status -eq 'Running'){return $h}
        Start-Sleep -Milliseconds 200
    }while([datetime]::UtcNow -lt $until)
    throw 'Missing server window or service'
}
function Library($arguments,$request=$null){
    $p=[Diagnostics.ProcessStartInfo]::new();$p.FileName=$app;$p.UseShellExecute=$false;$p.RedirectStandardInput=$true;$p.RedirectStandardOutput=$true;$p.RedirectStandardError=$true
    $p.StandardInputEncoding=[Text.UTF8Encoding]::new($false);$p.StandardOutputEncoding=[Text.Encoding]::UTF8
    $p.ArgumentList.Add('library');foreach($a in $arguments){$p.ArgumentList.Add($a)}
    $proc=[Diagnostics.Process]::Start($p)
    if($null -ne $request){$proc.StandardInput.Write(($request|ConvertTo-Json -Depth 5 -Compress))}
    $proc.StandardInput.Close();$out=$proc.StandardOutput.ReadToEnd();$err=$proc.StandardError.ReadToEnd();$proc.WaitForExit()
    if($proc.ExitCode -ne 0){throw $err};if($out.Trim()){return $out|ConvertFrom-Json}
}
$window=InstallVersion $old ([version]$Previous).Minor
$folder=Join-Path $env:RUNNER_TEMP ('cz-migration-'+[guid]::NewGuid().ToString('N'));[void](New-Item -ItemType Directory -Path $folder)
$marker=Join-Path $folder 'meeting.txt';[IO.File]::WriteAllText($marker,'existing file')
$before=Library @('get');$account=[Security.Principal.WindowsIdentity]::GetCurrent().Name
Library @('set','files') @{revision=$before.revision;feature=@{enabled=$true;folder=$folder;account=$account}}
if(([version]$Previous).Minor -ge 2){
    $before=Library @('get')
    Library @('set','health') @{revision=$before.revision;feature=@{enabled=$true;folder=$folder}}
}
$dataRoot=Join-Path $env:RUNNER_TEMP ('cz-previous-backup-'+[guid]::NewGuid().ToString('N'))
$inputFolder=Join-Path $dataRoot '원본';$backupFolder=Join-Path $dataRoot '백업';$restores=Join-Path $dataRoot '복원'
foreach ($dir in $inputFolder,$backupFolder,$restores) {[void][IO.Directory]::CreateDirectory($dir)}
$name='기존 문서.txt';$sample=Join-Path $inputFolder $name
$fixed=[DateTime]::new(2025,3,2,12,0,0,[DateTimeKind]::Utc)
function Write-Sample($content) { [IO.File]::WriteAllText($sample,$content);[IO.File]::SetLastWriteTimeUtc($sample,$fixed) }
function Backup-Version { $null=Library @('run','backup');return @(Library @('snapshots'))[-1] }
function Read-Restored($id) { $folderOut=Library @('restore',$id,$restores);return [IO.File]::ReadAllText((Join-Path $folderOut $name)) }
$cfg=Library @('get');$null=Library @('set','backup') @{revision=$cfg.revision;feature=@{enabled=$true;folder=$backupFolder;peer=$inputFolder;account=$account}}
Write-Sample 'first'
$v1=Backup-Version
$oldRecord=(Get-Content -Raw -LiteralPath (Join-Path $backupFolder ('snapshots/'+$v1+'.json'))|ConvertFrom-Json).$name
if($oldRecord.PSObject.Properties['changeStamp'] -or (Read-Restored $v1) -cne 'first'){throw 'Not an actual restorable old-format backup'}
Write-Sample 'other'
$onOld=Backup-Version
if($v1 -ne $onOld){throw 'Previous release did not reproduce the same-time edit issue'}
$before=Library @('get');$keyHash=(Get-FileHash -LiteralPath $vault).Hash
[uint32]$owner=0;$null=[CzWindow]::GetWindowThreadProcessId($window,[ref]$owner);$ui=Get-Process -Id $owner
if(-not $ui.CloseMainWindow() -or -not $ui.WaitForExit(10000)){throw 'Old dashboard did not close'}
$newWindow=InstallVersion $new 4
$after=Library @('get')
if($after.revision -ne $before.revision -or (Get-FileHash -LiteralPath $vault).Hash -ne $keyHash){throw 'Existing identity or configuration revision changed'}
foreach($kind in $before.features.PSObject.Properties.Name){
    $a=$before.features.$kind | ConvertTo-Json -Compress
    $b=$after.features.$kind | ConvertTo-Json -Compress
    if($a -cne $b){throw "Lost existing setting: $kind"}
}
foreach($kind in 'health','verify','search'){
    if($kind -notin $before.features.PSObject.Properties.Name -and ($after.features.$kind.enabled -or $after.features.$kind.folder)){throw 'An upgrade selected a new location'}
}
if((Get-SmbShare -Name 'CZ-Files').Path -ne $folder -or [IO.File]::ReadAllText($marker) -ne 'existing file'){throw 'Share or existing file changed'}
if((Read-Restored $v1) -cne 'first'){throw 'New release failed to restore the old format'}
$v2=Backup-Version
if($v2 -eq $v1 -or (Read-Restored $v2) -cne 'other'){throw 'First new backup missed the edit after the upgrade'}
Write-Sample 'third'
$v3=Backup-Version
if($v3 -eq $v2 -or (Read-Restored $v3) -cne 'third' -or (Read-Restored $v1) -cne 'first'){throw 'Preserved-time edit failed with the new format'}
if([IO.File]::ReadAllText($sample) -cne 'third'){throw 'Restore touched the live file'}
[ordered]@{previous='6.4.0.2';reviewed='6.4.0.3';oldIssueObserved=$true;oldFormatRead=$true;firstNewVersion=$true;subsequentEdit=$true;currentFilePreserved=$true;versions=@($v1,$v2,$v3);oldDigest=$oldRecord.sha256}|ConvertTo-Json|Set-Content -Encoding utf8 -LiteralPath 'legacy-backup-results.json'
if(Get-Service 'ChaZeumNAS6Client' -ErrorAction SilentlyContinue){throw 'Unexpected client role'}
"PASS - $Previous to 6.4.0.3: folder, file, SMB share, existing settings, VPN identity, role, server window and service verified" | Set-Content 'migration-results.txt'
