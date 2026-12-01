$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()
$form = New-Object System.Windows.Forms.Form
$server = $env:CZ_ROLE -eq 'Server'
$form.Text = $(if ($server) {'차즘 NAS · 기기 승인'} else {'차즘 NAS · 내 기기 등록'})
$form.ClientSize = New-Object System.Drawing.Size(640,500)
$form.StartPosition = 'CenterScreen'
$form.AutoScaleMode = 'Dpi'
$form.Font = New-Object System.Drawing.Font('Malgun Gothic',10)
function Add-Control($type,$caption,$x,$y,$w,$h) {
 $v = New-Object ('System.Windows.Forms.'+$type)
 $v.Text = $caption
 $v.Location = New-Object System.Drawing.Point($x,$y)
 $v.Size = New-Object System.Drawing.Size($w,$h)
 $form.Controls.Add($v)
 return $v
}
function Run-Vpn([string[]]$arguments) {
 $result = @(& $env:CZ_HOST @arguments 2>&1 | ForEach-Object { $_ })
 if ($LASTEXITCODE -ne 0) {throw ($result -join ' ')}
 return $result
}
try {
 [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
 $data=@(Run-Vpn @('info'))
 if ($server) {
  $null=Add-Control Label '사용자 앱에서 복사한 기기 등록 요청' 18 12 590 25
  $req=Add-Control TextBox '' 18 38 601 32
  $null=Add-Control Label '집 밖 연결 주소 (도메인 또는 공인 IPv4)' 18 79 380 25
  $wan=Add-Control TextBox ([string]$data[1]) 18 106 376 30
  $null=Add-Control Label '서버 UDP 포트' 412 79 170 25
  $port=Add-Control TextBox ([string]$data[2]) 412 106 122 30
  $null=Add-Control Label '외부 접속에는 이 UDP 주소가 집 서버까지 도달해야 합니다. 내부만 시험할 때는 주소를 비워두세요.' 18 145 600 45
  $accept=Add-Control Button '이 기기 승인 · 코드 발급' 18 197 245 38
  $reply=Add-Control TextBox '' 18 244 601 32
  $reply.ReadOnly=$true
  $copy=Add-Control Button '서버 승인 코드 복사' 18 285 220 36
  $copy.Add_Click({if ($reply.Text) {[Windows.Forms.Clipboard]::SetText($reply.Text)}})
  $null=Add-Control Label '등록된 기기 공개키' 18 336 586 25
  $peers=Add-Control ComboBox '' 18 364 594 32
  $peers.DropDownStyle='DropDownList'
  foreach($k in @($data | Select-Object -Skip 3)){[void]$peers.Items.Add($k)}
  $del=Add-Control Button '선택한 기기 차단' 18 405 220 36
  $accept.Add_Click({try {$addr=$wan.Text.Trim();if(!$addr){$addr='-'};$a=@(Run-Vpn @('approve',$req.Text.Trim(),$addr,$port.Text.Trim()));$reply.Text=$a[0];$k=$req.Text.Trim().Substring(5);if(!$peers.Items.Contains($k)){[void]$peers.Items.Add($k)};$status.Text='승인 코드를 해당 사용자에게 전달하세요.'}catch{$status.Text=$_.Exception.Message}})
  $del.Add_Click({try {if($peers.SelectedIndex -lt 0){return};if([Windows.Forms.MessageBox]::Show('선택한 기기의 VPN 연결을 차단할까요?','기기 차단','YesNo') -ne 'Yes'){return};$k=[string]$peers.SelectedItem;$null=Run-Vpn @('revoke',$k);$peers.Items.Remove($k);$reply.Clear();$status.Text='선택한 기기를 차단했습니다.'}catch{$status.Text=$_.Exception.Message}})
 } else {
  $null=Add-Control Label '1. 기기 등록 요청을 복사해 서버 관리자에게 전달하세요.' 18 20 599 32
  $req=Add-Control TextBox ([string]$data[0]) 18 60 598 32
  $req.ReadOnly=$true
  $copy=Add-Control Button '내 기기 등록 요청 복사' 18 102 245 39
  $copy.Add_Click({[Windows.Forms.Clipboard]::SetText($req.Text)})
  $null=Add-Control Label '2. 관리자가 발급한 이 기기 전용 승인 코드를 붙여넣으세요.' 18 179 599 35
  $reply=Add-Control TextBox '' 18 223 598 32
  $accept=Add-Control Button '이 서버 등록' 18 270 190 42
  $null=Add-Control Label '공유기 변경 시 NAS의 새 IPv4 주소 또는 도메인' 18 321 390 24
  $null=Add-Control Label '서버 UDP 포트' 426 321 160 24
  $newAddress=Add-Control TextBox '' 18 348 392 30
  $newPort=Add-Control TextBox '' 426 348 100 30
  $applyRoute=Add-Control Button '등록한 NAS의 접속 주소 변경' 18 389 292 38
  function Show-RegisteredRoute($info) {
   $registered=$info.Count -ge 4 -and $info[3] -eq 'registered'
   $newAddress.Enabled=$registered
   $newPort.Enabled=$registered
   $applyRoute.Enabled=$registered
   if($registered){$newAddress.Text=[string]$info[1];$newPort.Text=[string]$info[2]}
  }
  Show-RegisteredRoute $data
  $accept.Add_Click({try {
   $null=Run-Vpn @('register',$reply.Text.Trim())
   Show-RegisteredRoute @(Run-Vpn @('info'))
   $status.Text='등록했습니다. 이 창을 닫고 드라이브를 연결하세요.'
  }catch{$status.Text=$_.Exception.Message}})
  $applyRoute.Add_Click({try {
   $null=Run-Vpn @('update-endpoint',$newAddress.Text.Trim(),$newPort.Text.Trim())
   $status.Text='새 접속 주소를 저장했습니다. 같은 NAS인지 확인한 뒤 연결합니다.'
  }catch{$status.Text=$_.Exception.Message}})
 }
 $status=Add-Control Label '' 18 453 602 44
 [void]$form.ShowDialog()
} catch { [void][Windows.Forms.MessageBox]::Show($_.Exception.Message,'차즘 NAS'); exit 1 }
