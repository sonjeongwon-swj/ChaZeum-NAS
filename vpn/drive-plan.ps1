# Pure calculations shared by preview and preparation. Sizes are device bytes.
# Width counts independent device slices in a stripe; Data counts user-data slices.
$driveProfiles=@{
    Standalone=@{Minimum=1; Width=1; Data=1; Columns=1; Copies=1; Faults=0; Native='Simple'; Label='단독 디스크'}
    Mirror=@{Minimum=2; Width=2; Data=1; Columns=1; Copies=2; Faults=1; Native='Mirror'; Label='미러'}
    Parity=@{Minimum=3; Width=3; Data=2; Columns=3; Copies=0; Faults=1; Native='Parity'; Label='패리티'}
    StripedMirror=@{Minimum=4; Width=4; Data=2; Columns=2; Copies=2; Faults=1; Native='Mirror'; Label='스트라이프 미러'}
    TripleMirror=@{Minimum=5; Width=3; Data=1; Columns=1; Copies=3; Faults=2; Native='Mirror'; Label='3중 미러'}
    DualParity=@{Minimum=7; Width=7; Data=5; Columns=7; Copies=0; Faults=2; Native='Parity'; Label='이중 패리티'}
}

function Get-DriveLimit([uint64[]]$sizes,[string]$mode) {
    $count=$sizes.Count
    $geometry=$driveProfiles[$mode]
    if(!$geometry -or $count -lt $geometry.Minimum -or ($mode -eq 'Standalone' -and $count -ne 1)){return [decimal]0}
    $width=$geometry.Width
    $sorted=@($sizes|Sort-Object -Descending)
    [decimal]$remaining=0
    foreach($size in $sorted){$remaining+=[decimal]$size}
    # Every copy/stripe uses distinct devices. With the largest k devices
    # removed, the others must still supply width-k slices per stripe.
    [decimal]$stripes=$remaining/$width
    for($k=1;$k -lt $width;$k++){
        $remaining-=[decimal]$sorted[$k-1]
        $stripes=[Math]::Min($stripes,($remaining/($width-$k)))
    }
    return [decimal]::Floor($stripes*$geometry.Data)
}

function Get-DrivePlan([uint64[]]$sizes,[string]$mode,[uint64]$requestedGiB=0){
    if($mode -eq 'Auto'){
        $mirror=Get-DriveLimit $sizes 'Mirror'
        $parity=Get-DriveLimit $sizes 'Parity'
        $mode=if($parity -gt $mirror){'Parity'}else{'Mirror'}
    }
    $limit=Get-DriveLimit $sizes $mode
    [decimal]$bytes=$requestedGiB*[decimal]1073741824
    $problem=''
    if($mode -eq 'Standalone' -and $sizes.Count -ne 1){$problem='빈 디스크 한 개를 선택하세요.'}
    elseif(!$driveProfiles.ContainsKey($mode)){$problem='보호 방식을 다시 선택하세요.'}
    elseif($sizes.Count -lt $driveProfiles[$mode].Minimum){$problem="$($driveProfiles[$mode].Label)에는 빈 디스크 $($driveProfiles[$mode].Minimum)개 이상이 필요합니다."}
    elseif($limit -le 0){$problem='디스크 용량과 구성을 다시 확인하세요.'}
    elseif($requestedGiB -gt 8388608 -or ($bytes -gt 0 -and $bytes -ge $limit)){$problem='선택한 디스크로 만들 수 있는 크기보다 작게 입력하거나 전체 용량을 사용하세요.'}
    elseif($requestedGiB -eq 0 -and $limit -gt ([decimal]8388608*1073741824)){$problem='세부 설정에서 NTFS 볼륨 크기를 8 PiB 이하로 지정하세요.'}
    [pscustomobject]@{Mode=$mode;MaximumBytes=$limit;RequestedBytes=$bytes;Problem=$problem}
}

function Format-DriveCapacity([decimal]$bytes){
    if($bytes -ge 1000000000000){return ('{0:0.##} TB' -f ($bytes/1000000000000))}
    if($bytes -ge 1000000000){return ('{0:0.##} GB' -f ($bytes/1000000000))}
    return ('{0:0.##} MB' -f ($bytes/1000000))
}
