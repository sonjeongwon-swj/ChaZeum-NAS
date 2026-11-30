# The caller has installed only the server role in a disposable runner.
$checkScratch=Join-Path $roundPath 'restore-check'
[void](New-Item -ItemType Directory -Path $checkScratch)
$checkKeep=Join-Path $checkScratch 'keep.txt'
[IO.File]::WriteAllText($checkKeep,'preserve')
Set-Feature 'health' @{enabled=$true;folder=$roundPath;moreFolders=@((Join-Path $roundPath 'files'))}
$null=Wait-For { $s=Library @('status','health'); $s.time -gt [datetime]'2020-01-01' -and $s.message.Contains('여유') } 'scheduled volume measurement'
Set-Feature 'verify' @{enabled=$true;folder=(Join-Path $roundPath 'versions');peer=$checkScratch}
$null=Wait-For { $s=Library @('status','verify');$s.ok -and $s.message.Contains('SHA-256') } 'scheduled restore and digest check'
if (@(Get-ChildItem -LiteralPath $checkScratch -Force).Count -ne 1 -or [IO.File]::ReadAllText($checkKeep) -ne 'preserve'){throw 'Restore check modified other files'}
$p=Join-Path $roundPath 'receive/file.txt'
$sum=(Get-FileHash -LiteralPath $p).Hash.ToLowerInvariant()
$object=Join-Path $roundPath ('versions/objects/'+$sum.Substring(0,2)+'/'+$sum)
$validBytes=[IO.File]::ReadAllBytes($object)
try {
    $bad=[byte[]]$validBytes.Clone();$bad[0]=$bad[0] -bxor 1
    [IO.File]::WriteAllBytes($object,$bad)
    $rejected=$false
    try {$null=Library @('run','verify')} catch {$rejected=$true}
    if (-not $rejected -or (Library @('status','verify')).ok){throw 'A corrupt restore was reported as successful'}
    $event=Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='ChaZeum NAS Storage';Id=301} -MaxEvents 1
    if(-not $event){throw 'No restore failure notification in Windows'}
} finally { [IO.File]::WriteAllBytes($object,$validBytes) }
$null=Library @('run','verify')
if(-not (Library @('status','verify')).ok){throw 'Recovery not recorded'}
$readerName='czread'+[guid]::NewGuid().ToString('N').Substring(0,8)
$readerPass=[guid]::NewGuid().ToString('N')+'aB!9'
$fixtureUser=New-LocalUser -Name $readerName -Password (ConvertTo-SecureString $readerPass -AsPlainText -Force)
$documents=Join-Path ([Environment]::GetFolderPath('CommonDocuments')) ('CZ-QA-'+[guid]::NewGuid().ToString('N'))
[void](New-Item -ItemType Directory -Path $documents)
$acl=Get-Acl -LiteralPath $documents
$acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($fixtureUser.SID,'ReadAndExecute','ContainerInherit,ObjectInherit','None','Allow'))
Set-Acl -LiteralPath $documents -AclObject $acl
$keyword='text'+$round
[IO.File]::WriteAllText((Join-Path $documents 'allowed.txt'),$keyword)
Get-ChildItem -LiteralPath 'candidate/test-fixtures' -File | ForEach-Object{
    [IO.File]::WriteAllBytes((Join-Path $documents $_.Name),[IO.File]::ReadAllBytes($_.FullName))
}
$hidden=Join-Path $documents ($keyword+'-restricted.txt'); [IO.File]::WriteAllText($hidden,$keyword)
$acl=Get-Acl -LiteralPath $hidden
$acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($fixtureUser.SID,'ReadData','Deny'))
Set-Acl -LiteralPath $hidden -AclObject $acl
Set-Feature 'search' @{enabled=$true;folder=$documents;account=($env:COMPUTERNAME+'\'+$readerName)}
$null=Wait-For { $s=Library @('status','search'); $s.ok -and $s.message.Contains('CZ-Search') } 'authenticated search server'
$reply=([CzFixtureReader]::Find($readerName,$readerPass,$keyword) | ConvertFrom-Json)
if ($reply.error -or $reply.mode -ne '서버 검색' -or @($reply.files).Count -ne 1 -or $reply.files[0] -ne 'allowed.txt') {throw 'Search returned incorrect results for a restricted Windows user'}
$pdf=[CzFixtureReader]::Find($readerName,$readerPass,'fulltextproof')|ConvertFrom-Json
if (@($pdf.files).Count -ne 1 -or $pdf.files[0] -ne 'm.pdf'){throw ("PDF body search failed on Windows. " + ($pdf | ConvertTo-Json -Compress))}
$korean=[CzFixtureReader]::Find($readerName,$readerPass,'문서찾기')|ConvertFrom-Json
if (@($korean.files).Count -ne 3 -or 'archive.hwp' -notin $korean.files -or 'agenda.hwpx' -notin $korean.files -or 'meeting.docx' -notin $korean.files){throw ("HWP, HWPX or DOCX body search failed on Windows. " + ($korean | ConvertTo-Json -Compress))}
$idxFile=Join-Path (Split-Path $app) 'vault/document-index.dpapi'
$null=Wait-For { (Test-Path -LiteralPath $idxFile) -and (Get-Item -LiteralPath $idxFile).Length -gt 128 } 'encrypted server-side content index'
# Preserve length and modification time to catch a stale timestamp-only index.
$allowedPath=Join-Path $documents 'allowed.txt'
$stamp=[IO.File]::GetLastWriteTimeUtc($allowedPath)
$changed=('z' * $keyword.Length)
[IO.File]::WriteAllText($allowedPath,$changed);[IO.File]::SetLastWriteTimeUtc($allowedPath,$stamp)
$changedReply=[CzFixtureReader]::Find($readerName,$readerPass,$changed)|ConvertFrom-Json
if('allowed.txt' -notin $changedReply.files){throw 'Same-size file edit was missing from the content index'}
[IO.File]::WriteAllText($allowedPath,$keyword)
$pdfPath=Join-Path $documents 'm.pdf'
$originalAcl=Get-Acl -LiteralPath $pdfPath
$deniedAcl=Get-Acl -LiteralPath $pdfPath
$deniedAcl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($fixtureUser.SID,'ReadData','Deny'))
Set-Acl -LiteralPath $pdfPath -AclObject $deniedAcl
try{
    $noAccess=[CzFixtureReader]::Find($readerName,$readerPass,'fulltextproof')|ConvertFrom-Json
    if('m.pdf' -in $noAccess.files){throw 'A cached PDF remained visible after permission was revoked'}
}finally{Set-Acl -LiteralPath $pdfPath -AclObject $originalAcl}
$normal=Library @('find',("\\$env:COMPUTERNAME\CZ-Search"),$keyword)
if ('allowed.txt' -notin $normal.files){throw 'Search via normal NAS client operation failed'}
if ((Get-SmbShareAccess -Name CZ-Search | Where-Object AccountName -Like ("*\"+$readerName)).AccessRight -ne 'Read'){throw 'The document share must be read-only'}
[CzWindow]::Click($win,108)
$null=Wait-For {[CzWindow]::Read($win,4) -eq '문서 검색 서버'} 'server search page'
[CzWindow]::Set($win,26,$keyword);[CzWindow]::Click($win,17)
$null=Wait-For { [CzWindow]::Send([CzWindow]::Item($win,27),0x18b,[IntPtr]::Zero,[IntPtr]::Zero).ToInt64() -gt 0 } 'search result in the native dashboard'
if ($round -eq 1) {
    Save-Window $win 'search-results'
    [CzWindow]::Click($win,107)
    $null=Wait-For { [CzWindow]::Read($win,4) -eq '백업 복원 점검' -and [CzWindow]::Read($win,21).Contains('SHA-256') } 'verified sample on screen'
    Save-Window $win 'verified-backup'
}
