# 차즘 NAS 6.0.0.1

Windows x64 PC에 있는 폴더를 직접 골라 NAS 계정별로 공유하는 프로그램입니다. 통합 설치 화면에서 서버용 또는 사용자용 한 가지를 선택합니다. 이 저장소에는 두 역할의 프로그램, 통합 설치 프로그램, 시험 코드와 빌드 방법이 들어 있습니다. 무료로 배포하는 MIT 라이선스 프로젝트입니다.

이 버전은 게시자 서명 전 단계입니다. 현재 공개된 자료로는 3080 PC에서 설치를 마쳤거나 서버가 실행됐다고 확인할 수 없습니다. 서명 상태와 배포 승인 절차는 [Code signing policy](CODE_SIGNING.md)에 기록합니다.

## 사용 방식

- 서버 관리자는 공유할 로컬 폴더나 데이터 드라이브를 선택하고 계정별 접근·읽기·쓰기 권한을 정합니다. Windows 파일 공유가 데이터를 제공하며 차즘 서버 서비스가 등록된 기기의 VPN 연결을 관리합니다.
- 아이폰·아이패드는 파일 앱의 **둘러보기 → 더 보기 → 서버에 연결**, 맥은 **Finder → 이동 → 서버에 연결**을 사용합니다. 같은 로컬 네트워크에서 `smb://서버의-로컬-IP`를 입력하고 허가된 NAS 계정으로 접속합니다. 외부에서 접속하려면 해당 기기에서 서버에 도달할 수 있는 VPN이 필요합니다. 이 버전에 동봉된 VPN 설치 프로그램은 Windows용입니다.
- 서버 창과 Windows 서비스, 애플 기기에서 파일 열기, 외부 네트워크 공유는 각각 별도로 시험합니다. 기존 시험 범위는 [6.0 연결과 시험 환경](docs/PREVIEW-6.md)에 있습니다.

## 빌드와 검증

Debian 13 x86-64에서 GCC, GNU binutils, libLLVM 19, MinGW-w64, Python 3와 pypdf, Go 1.25.6을 사용합니다. Go 모듈과 Wintun 원본을 검증하는 코드는 `tools/build_preview.py`에 있습니다. 세 명령은 저장소 루트에서 실행합니다.

```sh
python3 -B tools/build_preview.py
python3 -B installer/unified/build.py out/private-6 out/Chazeum-NAS_Setup_6.0.0.1.exe
sha256sum --check release/6.0.0.1-preview.sha256
```

검증 목록에는 2026년 11월 28일 제작한 두 화면 앱, 두 역할별 설치 파일 및 통합 시험본의 SHA-256이 들어 있습니다. 최종 서명본의 해시는 서명 후 따로 발행합니다. [검증 목록](release/6.0.0.1-preview.sha256)

[사용 안내서](docs/Guide.pdf) · [개인정보 처리](PRIVACY.md) · [배포 절차](RELEASING.md) · [라이선스](LICENSE) · [5.0.2.0 소스](https://github.com/sonjeongwon-swj/ChaZeum-NAS/tree/229cd2fcbb28bd5c9ce1c5fba0ef02bd84f8a01d)
