# Pure calculations shared by preview and preparation. Sizes are device bytes.
function Get-DriveLimit([uint64[]]$sizes,[string]$mode) {
    $count=$sizes.Count
    if($mode -eq 'Standalone' -and $count -eq 1){return [decimal]$sizes[0]}
    $width=if($mode -eq 'Mirror'){2}elseif($mode -eq 'Parity'){3}else{return [decimal]0}
    if($count -lt $width){return [decimal]0}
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
    $dataColumns=if($mode -eq 'Parity'){2}else{1}
    return [decimal]::Floor($stripes*$dataColumns)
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
    elseif($mode -eq 'Mirror' -and $sizes.Count -lt 2){$problem='고장에 대비할 빈 디스크를 두 개 이상 선택하세요.'}
    elseif($mode -eq 'Parity' -and $sizes.Count -lt 3){$problem='패리티를 사용하려면 빈 디스크가 세 개 이상 필요합니다.'}
    elseif($mode -notin 'Standalone','Mirror','Parity' -or $limit -le 0){$problem='디스크 용량과 구성을 다시 확인하세요.'}
    elseif($requestedGiB -gt 8388608 -or ($bytes -gt 0 -and $bytes -ge $limit)){$problem='선택한 디스크로 만들 수 있는 크기보다 작게 입력하거나 전체 용량을 사용하세요.'}
    elseif($requestedGiB -eq 0 -and $limit -gt ([decimal]8388608*1073741824)){$problem='세부 설정에서 NTFS 볼륨 크기를 8 PiB 이하로 지정하세요.'}
    [pscustomobject]@{Mode=$mode;MaximumBytes=$limit;RequestedBytes=$bytes;Problem=$problem}
}

function Format-DriveCapacity([decimal]$bytes){
    if($bytes -ge 1000000000000){return ('{0:0.##} TB' -f ($bytes/1000000000000))}
    if($bytes -ge 1000000000){return ('{0:0.##} GB' -f ($bytes/1000000000))}
    return ('{0:0.##} MB' -f ($bytes/1000000))
}
