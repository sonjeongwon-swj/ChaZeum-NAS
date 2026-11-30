$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$os=Get-CimInstance Win32_OperatingSystem
$cpu=Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'"
$total=[int64]$os.TotalVisibleMemorySize*1024
$free=[int64]$os.FreePhysicalMemory*1024
$adapters=@(Get-NetAdapter -ErrorAction Stop|Where-Object Status -eq 'Up'|ForEach-Object {
    $adapter=$_
    $stat=$adapter|Get-NetAdapterStatistics -ErrorAction SilentlyContinue
    [ordered]@{name=[string]$adapter.Name;link=[string]$adapter.LinkSpeed;received=if($stat){[int64]$stat.ReceivedBytes}else{$null};sent=if($stat){[int64]$stat.SentBytes}else{$null}}
})
$multi=$null
try{$multi=[bool](Get-SmbServerConfiguration).EnableMultiChannel}catch{}
$hv='관리 서비스 없음';$vms=@()
$svc=Get-Service vmms -ErrorAction SilentlyContinue
if($svc){
    $hv='관리 서비스 중지'
    if($svc.Status -eq 'Running'){
        try{
            $vms=@(Get-CimInstance -Namespace root/virtualization/v2 -ClassName Msvm_ComputerSystem -Filter "Caption='Virtual Machine'"|ForEach-Object {
                $state=switch([int]$_.EnabledState){2{'실행 중'} 3{'꺼짐'} 6{'저장됨'} 9{'일시 중지'} default{[string]$_.EnabledState}}
                [ordered]@{name=$_.ElementName;state=$state}
            })
            $hv='관리 서비스 실행 중'
        }catch{$hv='가상 컴퓨터 목록 조회 불가'}
    }
}
[ordered]@{hostName=[Environment]::MachineName;cpu=[int]$cpu.PercentProcessorTime;ram=$total;used=$total-$free;adapters=$adapters;multi=$multi;hyperv=$hv;vms=$vms}|ConvertTo-Json -Depth 5 -Compress
