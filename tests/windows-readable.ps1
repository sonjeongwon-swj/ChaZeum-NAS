function Test-ReadableDashboard($handle,[bool]$server,[int[]]$scales){
    if($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Disposable Windows VM required'}
    Add-Type -Path "$PSScriptRoot/windows-readable.cs"
    $original=[CzReadable]::Bounds($handle);$initialDpi=[CzReadable]::DPI($handle)
    if(!$scales){$scales=@($initialDpi)}
    $pages=if($server){@('폴더 공유','미디어 서버','사진 서버','백업 서버','동기화 서버','VPN 서버','저장장치 상태','백업 복원 점검','문서 검색 서버','RAID 재구축','볼륨 스냅샷','연결된 디스크','시스템 관리','백업 파일 버전')}else{@('NAS에 연결','내 PC 백업','내 PC 동기화','내 기기 등록','문서 검색')}
    $checks=0;$measured=0;$scrollChecks=0
    try{
        foreach($dpi in $scales){
            if($dpi -ne $initialDpi){throw "Installed-window check requires the desktop DPI"}
            foreach($small in $false,$true){
                if($small){[CzReadable]::Resize($handle,[int](620*$dpi/96),[int](445*$dpi/96))}
                else{[CzReadable]::Resize($handle,[int](1080*$dpi/96),[int](800*$dpi/96))}
                for($idx=0;$idx -lt $pages.Count;$idx++){
                    [CzWindow]::Click($handle,100+$idx)
                    $deadline=[datetime]::UtcNow.AddSeconds(14)
                    do{if([CzWindow]::Read($handle,4) -eq $pages[$idx]){break};Start-Sleep -Milliseconds 60}while([datetime]::UtcNow -lt $deadline)
                    if([CzWindow]::Read($handle,4) -ne $pages[$idx]){throw "Page did not open: $($pages[$idx])"}
                    foreach($id in @(4,5,7,9,10,12,13,16,17,18,20,22,23,24,28,30,31,33,34,35,36,37,38,39,40,41,45,46,47)){
                        $measured+=[CzReadable]::Fits($handle,$id,$dpi,$false)
                    }
                    for($navi=0;$navi -lt $pages.Count;$navi++){
                        $measured+=[CzReadable]::Fits($handle,100+$navi,$dpi,($navi -lt 9))
                    }
                    $checks++
                }
                if($small){foreach($axis in 0,1){if(![CzReadable]::Scrolls($handle,$axis)){throw "Missing narrow-window scrollbar $axis"};[CzReadable]::Edges($handle,$axis);$scrollChecks++}}
            }
        }
    }finally{
        [CzReadable]::Resize($handle,($original.Right-$original.Left),($original.Bottom-$original.Top))
    }
    return [ordered]@{scales=$scales;pages=$pages.Count;pageChecks=$checks;textChecks=$measured;scrollEdges=$scrollChecks}
}
