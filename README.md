# 차즘 NAS 6.3.0.0

Windows x64 PC를 NAS로 사용하는 무료 MIT 라이선스 프로젝트입니다. 통합 설치 파일 하나에서 서버용과 사용자용 중 한 가지를 선택합니다. 서버 창에서 파일 공유, DLNA 미디어, 사진 수집, 버전 백업, 양방향 동기화, WireGuard VPN을 각각 켜고 폴더와 드라이브를 선택합니다.

Windows 탐색기, iOS·iPadOS 파일 앱과 Mac Finder는 SMB로 연결합니다. Windows 사용자용은 로그인한 계정으로 백업과 동기화를 실행하며, macOS 백업 도우미는 운영체제에 내장된 도구를 사용합니다. 미디어는 선택한 사설 LAN에서 원본으로 재생합니다. 서비스별 설정은 bbolt, 기기 개인키는 Windows DPAPI에 저장합니다.

6.3 서버 관리 창에서 Windows 저장소 공간 미러·패리티의 고장 디스크 재구축과 NTFS 볼륨 VSS 스냅샷 복원을 사용할 수 있습니다. 대상 디스크, 볼륨, 복원 위치는 관리자가 선택합니다.

## 설치와 검증

6.2.0.1에서 긴 DNS 컴퓨터 이름 때문에 첫 설치가 멈추던 오류를 수정했습니다. 서버용은 Windows에서 확인한 로컬 계정용 컴퓨터 이름을 쓰고, 사용자용은 서버가 발급한 연결 정보에서 서버 이름을 받습니다.

6.2에서는 선택한 드라이브의 용량·장치 상태 알림, 백업 샘플 자동 복원 검증, Windows 파일 권한을 적용한 한글·Word·PDF 문서 검색을 추가했습니다. 저장장치, 복원 작업 폴더, 검색 공유는 서버 관리자가 직접 선택합니다.

이 개발 브랜치의 CI 파일은 서명 전 검수용입니다. 게시자 승인 후 서명된 최종 설치본의 SHA-256을 별도로 발행합니다. [사용 안내](vpn/사용%20안내.txt) · [코드 서명](CODE_SIGNING.md) · [6.0.0.1 소스 및 검증](https://github.com/sonjeongwon-swj/ChaZeum-NAS/tree/release/6.0.0.1)

Debian 13에서 Go 1.27.4, GCC, LLVM 19, GNU binutils, MinGW-w64와 Python을 사용합니다. 동일 커밋을 두 개의 독립 경로에 체크아웃한 뒤 각각 `python3 -B tools/build_preview.py`를 실행합니다. `python3 -B tools/check_candidate.py 첫번째경로 두번째경로 출력경로`는 두 개의 역할 프로그램과 화면 프로그램을 대조한 뒤 통합 파일을 두 번 빌드해 바이트와 해시를 검증합니다. [가상 시험 워크플로](.github/workflows/windows-release.yml) · [라이선스](LICENSE)
