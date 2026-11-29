# 차즘 NAS 6.0.0.1 Windows 시험판

2026년 11월 28일 제작. 서버 PC에는 서버용, 다른 Windows x64 PC에는 사용자용 EXE를 사용한다. 서버 PC에서도 사용자용을 함께 설치해 본인의 공유 폴더를 연결할 수 있다. 사용법은 같은 폴더의 Guide.pdf에 있다.

## 이번 빌드의 출처

6.0.0.1은 5.0.2.0에서 분기했다. 통합 설치 프로그램의 소스는 `installer/unified/`에 있다. [기반 소스 커밋](https://github.com/sonjeongwon-swj/ChaZeum-NAS/tree/229cd2fcbb28bd5c9ce1c5fba0ef02bd84f8a01d)

## 연결 방식

같은 PC에서는 서버 기기 등록 키와 Windows 컴퓨터 이름을 확인한 후 루프백으로 SMB에 접속한다. 서로 다른 PC는 최초 1회 공개키 요청과 서버의 승인 코드를 교환한다. 서버가 발급한 코드는 신뢰하는 경로로 전달한다. 집 안에서는 현재 네트워크에 맞는 등록 내부 주소를 먼저 시도한다. 그 밖에서는 등록한 외부 UDP 주소로 시도한다. 두 경로 모두 기기별 WireGuard 키를 사용한다. 사용자 단말은 NAS 주소 하나로 가는 경로를 설정한다. 서버의 기기별 권한은 암호화 터널에서 확인하고, Windows 공유 폴더는 사용자의 NAS 계정과 폴더 권한을 별도로 검사한다.

서버 개인키와 사용자 기기 개인키는 각 PC에서 생성한다. 등록 코드에는 공개 정보만 들어간다. 설정은 Windows DPAPI와 SYSTEM/관리자 전용 폴더로 보호한다. Windows용 Wintun 0.14.1과 WireGuard-Go가 파일에 포함된다. NAS 설치와 기기 등록 과정에 관리자 승인이 필요하다. 기본 UDP 포트는 51820이다. 서버 측 방화벽 규칙은 외부 VPN용 UDP와 가상 인터페이스의 승인 주소 대역을 대상으로 한다. SMB TCP 445를 공유기에서 인터넷으로 전달하지 않는다.

공유기 또는 회선에서 서버의 등록 UDP 주소로 패킷이 들어올 수 있어야 한다. 이 빌드에는 CGNAT 중계, 공유기 자동 설정, iOS용 VPN, 코드서명, 이전 버전에서의 자동 설정 이전 검증이 포함되지 않는다. 서버 IP 또는 외부 주소 변경 시 해당 기기 승인 코드를 다시 발급한다. 기기 등록 변경으로 VPN 서비스가 설정을 다시 읽는 동안 연결이 잠시 끊길 수 있다.

## 재현

Linux x86-64, GCC, GNU binutils의 i386pep, libLLVM-19, Python(pypdf 포함), Go 1.25.6을 사용했다. 패키지 무결성은 go.sum과 Wintun 배포 ZIP의 고정 SHA-256으로 검사한다. Windows용 드라이버는 공식 배포본을 그대로 포함한다. Linux 시험에서 쓰는 SMB 서버 라이브러리는 배포되는 Windows 프로그램에 포함되지 않는다.

```sh
python tools/build_preview.py --go /absolute/path/to/go
cd vpn
go test -v .
go test -count=20 -run '^TestLiveEncryptedUDP$' .
```

SMB 왕복 시험은 별도 Python 환경에 impacket 0.13.0을 설치한 뒤 저장소 루트에서 실행한다. 루프백에 임시 시험 공유를 열며 시험 계정과 임시 파일을 매번 생성한다.

```sh
python tests/live_smb.py /absolute/path/to/go
```

시험 환경은 한 Linux 호스트 위의 독립된 두 WireGuard 피어와 사용자 공간 네트워크다. 실제 암호화된 UDP 패킷 및 SMB 세션을 사용했다. Windows 탐색기, Wintun 드라이버 로드, 부팅과 제거, 서로 다른 두 Windows PC, 실제 외부 회선과 공유기 제품별 호환성은 이 시험으로 검증되지 않았다. Windows 게시자 서명이 없는 검토용 빌드다.

## 구성 요소 원문

- WireGuard-Go https://github.com/WireGuard/wireguard-go
- Wintun 공식 배포와 SHA-256 https://www.wintun.net/
- Windows 네트워크 경로 API https://learn.microsoft.com/en-us/windows/win32/api/netioapi/nf-netioapi-getbestinterfaceex
- SMB 네트워크 보안 https://learn.microsoft.com/en-us/windows-server/storage/file-server/smb-secure-traffic
