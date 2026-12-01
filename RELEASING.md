# 차즘 NAS 6.4.0.4 배포

1. 동일 커밋을 독립된 두 경로에서 빌드해 GUI, 역할별 설치 파일, 통합본 바이트를 대조한다. Linux 기능 시험과 Windows 서버용 설치·설정 보존 시험 결과를 확인한다. 미서명 검수본 해시는 CI 아티팩트의 SHA256SUMS-unsigned.txt에 기록한다.
2. 개인 명의로 발급받은 공개 신뢰 코드서명 인증서 또는 재단이 승인한 인증서로 두 GUI부터 서명한다. 본인 확인을 마친 발급처에서 게시자 이름과 인증서 지문을 대조한 다음 SHA-256 서명과 신뢰된 시각 인증을 적용한다. 단계마다 승인된 인증서의 SHA-256 지문과 Windows SDK로 검증한다. 각 단계마다 `release/verify-release.ps1 -Stage desktop|roles|setup -Unsigned 독립빌드 -Signed 서명결과 -ExpectedCertSha256 인증서지문`에서 해당 단계 하나를 지정한다. 따로 보관한 Microsoft SDK 도구는 선택 인자 `-SignToolPath`로 지정할 수 있다. 각 파일의 인증서 체인, 타임스탬프, 인증서 지문 및 서명 전후 프로그램 본문이 일치해야 한다.
3. `tools/build_preview.py --signed-desktops 경로`로 검증된 GUI를 포함하는 역할 파일을 두 번 만들고 비교한다. 두 역할의 파일을 서명한 뒤 roles 단계를 검증한다. Wintun DLL의 원 공급자 서명과 고정된 해시를 유지한다.
4. `installer/unified/build.py 서명된역할폴더 통합출력 --reference 독립역할빌드 --signed-roles`로 검증된 역할별 파일을 통합한다. 다시 독립 빌드와 비교한 뒤 통합 파일을 서명하고 setup 단계를 검증한다. 각 SignPath 구성 파일은 release 디렉터리에 있다.
5. 최종 서명본의 SHA-256을 배포 페이지에 게시하고 배포 위치에서 다시 받은 설치 파일과 대조한다. 3080 PC에서는 유효한 서명과 일치하는 배포 해시를 확인한 뒤 서버용만 선택한다. 기존 설정과 데이터가 보존되는지, 실제 서버 창과 ChaZeumNAS6Server 서비스가 실행되는지 확인한다. 공유 폴더는 사용자가 직접 선택한다. Windows 보안이 차단하면 진행을 멈추고 화면에 표시된 문구를 기록한다.

[재단 신청](https://signpath.org/apply) · [코드 서명 정책](CODE_SIGNING.md) · [소스 및 시험](README.md)
