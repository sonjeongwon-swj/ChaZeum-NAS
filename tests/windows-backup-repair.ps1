# Run only with the disposable server, share and repository from windows-services-62.ps1.
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {throw 'Disposable Windows VM required'}
$name='같은길이.txt'
$sourceFile=Join-Path $roundPath ('receive/'+$name)
$repo=Join-Path $roundPath 'versions'
function Get-LatestBackup {
    $null=Library @('run','backup')
    return @(Library @('snapshots'))[-1]
}
function Check-BackupBytes($id,$expected) {
    $folder=Library @('restore',$id,(Join-Path $roundPath 'restored'))
    if ([IO.File]::ReadAllText((Join-Path $folder $name)) -cne $expected) {throw 'Restored bytes differ from the selected version'}
}
[IO.File]::WriteAllText($sourceFile,'first')
$originalID=Get-LatestBackup
$stamp=[IO.File]::GetLastWriteTimeUtc($sourceFile)
[IO.File]::WriteAllText($sourceFile,'other')
[IO.File]::SetLastWriteTimeUtc($sourceFile,$stamp)
$changedID=Get-LatestBackup
if ($changedID -eq $originalID) {throw 'Same length and timestamp hid a changed file'}
Check-BackupBytes $originalID 'first'
Check-BackupBytes $changedID 'other'
$meta=Get-Content -Raw -LiteralPath (Join-Path $repo ('snapshots/'+$changedID+'.json'))|ConvertFrom-Json
$sum=$meta.$name.sha256
if ($sum -notmatch '^[a-f0-9]{64}$') {throw 'Bad backup record'}
$object=Join-Path $repo ('objects/'+$sum.Substring(0,2)+'/'+$sum)
[IO.File]::Delete($object)
if ((Get-LatestBackup) -ne $changedID) {throw 'Unexpected new version on missing-object repair'}
Check-BackupBytes $changedID 'other'
[IO.File]::WriteAllText($object,'!')
if ((Get-LatestBackup) -ne $changedID) {throw 'Unexpected new version on short-object repair'}
Check-BackupBytes $changedID 'other'
$actual=(Get-FileHash -LiteralPath $object).Hash.ToLowerInvariant()
if ($actual -ne $sum) {throw 'Repair hash mismatch'}
[ordered]@{round=$round;sameLengthAndTime=$true;originalRestores=$true;latestRestores=$true;missingRepaired=$true;truncatedRepaired=$true;reusedSnapshot=$true;repairedSHA256=$actual}|ConvertTo-Json|Set-Content -Encoding utf8 -LiteralPath 'backup-repair-results.json'
