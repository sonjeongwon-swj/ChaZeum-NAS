$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$os=Get-CimInstance Win32_OperatingSystem
$cpuUsage=$null
try {
    $cpu=Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'"
    if ($null -ne $cpu.PercentProcessorTime -and $cpu.PercentProcessorTime -ge 0 -and $cpu.PercentProcessorTime -le 100) {
        $cpuUsage=[int]$cpu.PercentProcessorTime
    }
} catch {}
$total=[int64]$os.TotalVisibleMemorySize*1024
$free=[int64]$os.FreePhysicalMemory*1024
$processors=@(Get-CimInstance Win32_Processor)
$gpus=@(Get-CimInstance Win32_VideoController -ErrorAction SilentlyContinue|ForEach-Object {$_.Name})
$links=@(Get-NetAdapter -ErrorAction Stop|Where-Object Status -eq 'Up')
$initial=@{};$watch=[Diagnostics.Stopwatch]::StartNew()
foreach($link in $links){
    $stats=$link|Get-NetAdapterStatistics -ErrorAction SilentlyContinue
    if($stats){$initial[$link.InterfaceGuid]=@([int64]$stats.ReceivedBytes,[int64]$stats.SentBytes,$watch.Elapsed.TotalSeconds)}
}
if($initial.Count){Start-Sleep -Milliseconds 600}
$adapters=@(foreach($adapter in $links){
    $stat=$adapter|Get-NetAdapterStatistics -ErrorAction SilentlyContinue
    $then=$initial[$adapter.InterfaceGuid];$rx=$null;$tx=$null
    if($stat -and $then){
        $seconds=$watch.Elapsed.TotalSeconds-$then[2]
        if($seconds -gt 0 -and $stat.ReceivedBytes -ge $then[0] -and $stat.SentBytes -ge $then[1]){
            $rx=[int64](([int64]$stat.ReceivedBytes-$then[0])/$seconds)
            $tx=[int64](([int64]$stat.SentBytes-$then[1])/$seconds)
        }
    }
    [ordered]@{name=[string]$adapter.Name;link=[string]$adapter.LinkSpeed;received=if($stat){[int64]$stat.ReceivedBytes}else{$null};sent=if($stat){[int64]$stat.SentBytes}else{$null};rx=$rx;tx=$tx}
})
$multi=$null
try{$multi=[bool](Get-SmbServerConfiguration).EnableMultiChannel}catch{}
$hv='관리 서비스 없음';$vms=@()
$svc=Get-Service vmms -ErrorAction SilentlyContinue
if($svc){
    $hv='관리 서비스 중지'
    if($svc.Status -eq 'Running'){
        try{
            $vms=@(Get-CimInstance -Namespace root/virtualization/v2 -ClassName Msvm_ComputerSystem|Where-Object {$_.Name -match '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'}|ForEach-Object {
                [ordered]@{name=$_.ElementName;state=[string]$_.EnabledState}
            })
            $hv='관리 서비스 실행 중'
        }catch{$hv='가상 컴퓨터 목록 조회 불가'}
    }
}
[ordered]@{hostName=[Environment]::MachineName;cpu=$cpuUsage;processor=(@($processors.Name|Sort-Object -Unique) -join ' / ');threads=[int]([Environment]::ProcessorCount);graphics=$gpus;ram=$total;used=$total-$free;adapters=$adapters;multi=$multi;hyperv=$hv;vms=$vms}|ConvertTo-Json -Depth 5 -Compress
