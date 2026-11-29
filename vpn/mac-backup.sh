#!/bin/bash
# ChaZeum NAS: per-user scheduled backup using macOS tools.
set -euo pipefail
app="$HOME/Library/Application Support/ChaZeumNAS"
plist="$HOME/Library/LaunchAgents/org.chazeum.nas.backup.plist"
label=org.chazeum.nas.backup
domain="gui/$(id -u)"
umask 077
on_smb() {
  local target="${1%/}/" row mountpoint
  while IFS= read -r row; do
    mountpoint="${row#* on }"
    mountpoint="${mountpoint%% (smbfs*}"
    if [[ "$row" != "$mountpoint" && "$target" == "$mountpoint/"* ]]; then return 0; fi
  done < <(/sbin/mount -t smbfs)
  return 1
}
if [[ "${1:-}" == run ]]; then
  [[ -f "$app/source" && -f "$app/share" && -f "$app/device" ]] || exit 1
  IFS= read -r source < "$app/source"
  IFS= read -r share < "$app/share"
  IFS= read -r device < "$app/device"
  [[ "$device" =~ ^[a-fA-F0-9-]{36}$ && -d "$source" && -d "$share" ]] || exit 1
  on_smb "$share" || exit 1
  target="$share/Mac-$device"
  /bin/mkdir -p "$target"
  [[ ! -L "$target" ]] || exit 1
  temp="$app/work-$device.dmg"
  partial="$target/.chazeum-mac-$device.dmg"
  trap '/bin/rm -f "$temp" "$partial"' EXIT
  /usr/bin/hdiutil create -quiet -ov -srcfolder "$source" -format UDZO "$temp"
  /bin/cp "$temp" "$partial"
  /usr/bin/cmp -s "$temp" "$partial"
  /bin/mv -f "$partial" "$target/Backup.dmg"
  exit 0
fi
action=$(/usr/bin/osascript -e 'button returned of (display dialog "차즘 NAS Mac 백업 설정" buttons {"닫기","예약 제거","폴더 선택"} default button "폴더 선택")')
[[ "$action" != "닫기" ]] || exit 0
if [[ "$action" == "예약 제거" ]]; then
  /bin/launchctl bootout "$domain/$label" 2>/dev/null || true
  /bin/rm -f "$plist"
  exit 0
fi
choose() { /usr/bin/osascript -e "POSIX path of (choose folder with prompt \"$1\")"; }
source=$(choose "이 Mac에서 백업할 폴더")
share=$(choose "Finder에서 연결한 CZ-Backup-In 공유 폴더")
on_smb "$share" || { echo 'SMB로 연결한 NAS 폴더를 선택하세요.' >&2; exit 1; }
if on_smb "$source"; then echo "로컬 원본을 선택하세요." >&2; exit 1; fi
[[ "$app/" != "$source"* ]] || { echo '작업 영역과 다른 로컬 데이터 폴더를 선택하세요.' >&2; exit 1; }
/bin/mkdir -p "$app" "$HOME/Library/LaunchAgents"
if [[ ! -f "$app/device" ]]; then /usr/bin/uuidgen > "$app/device"; fi
/bin/launchctl bootout "$domain/$label" 2>/dev/null || true
printf '%s\n' "$source" > "$app/source"
printf '%s\n' "$share" > "$app/share"
if [[ "$0" != "$app/backup.sh" ]]; then /bin/cp "$0" "$app/backup.sh"; fi
/usr/bin/plutil -create xml1 "$plist.tmp"
/usr/bin/plutil -insert Label -string "$label" "$plist.tmp"
/usr/bin/plutil -insert ProgramArguments -json '["/bin/bash"]' "$plist.tmp"
/usr/bin/plutil -insert ProgramArguments.1 -string "$app/backup.sh" "$plist.tmp"
/usr/bin/plutil -insert ProgramArguments.2 -string run "$plist.tmp"
/usr/bin/plutil -insert StartInterval -integer 900 "$plist.tmp"
/usr/bin/plutil -insert RunAtLoad -bool YES "$plist.tmp"
/usr/bin/plutil -insert StandardErrorPath -string "$app/backup.log" "$plist.tmp"
/usr/bin/plutil -lint "$plist.tmp" >/dev/null
/bin/mv "$plist.tmp" "$plist"
/bin/launchctl bootstrap "$domain" "$plist"
echo '로그인 중 15분마다 백업합니다. Finder에서 NAS 연결을 유지하세요.'
