"""Build a compact, accessible Korean vector guide. Illustrations mirror the UI, not real accounts."""
from pathlib import Path
from io import BytesIO
import fitz
from fontTools import ttLib,subset
P=Path(__file__).parent
pages=[
("서버 PC에 공유 폴더 만들기","3080 PC · 서버용","서버용 설치","드라이브 또는 폴더","공유 이름 선택",[
("1   서버용 열기","시험할 Windows x64 PC에서 서버용 EXE를 엽니다. 최초 설치 때 관리자 승인이 필요합니다. 시작 메뉴에서 ‘차즘 NAS 6.0 서버용’을 다시 열 수 있습니다."),
("2   위치 선택","서버 상태에서 ‘+ 드라이브·폴더’를 누릅니다. 드라이브 전체를 고르거나 ‘폴더 찾아보기’에서 폴더 하나를 고릅니다. 첫 시험에는 비어 있는 폴더를 사용하세요."),
("3   공유 시작","다른 사람이 볼 공유 이름을 정하고 ‘공유 추가’를 누릅니다. 표시된 실제 경로를 확인한 뒤 승인하세요. 폴더마다 별도 이름과 접근 권한을 지정할 수 있습니다.")]),
("공유 폴더에 권한 주기","서버용 · 공유 권한표","공유 이름 / 위치","아이디 A","아이디 B",[
("NAS 아이디","‘+ 아이디·권한’에서 NAS 아이디와 암호를 정합니다. 파일에 접근하는 사람마다 자기 아이디를 사용합니다."),
("폴더별 권한","표에서 공유 폴더와 아이디가 만나는 칸을 고릅니다. ‘접근 안 됨’, ‘읽기’, ‘읽기·쓰기·삭제’ 중 하나를 선택하고 ‘권한 저장’을 누릅니다."),
("서버와 같은 PC","같은 PC에서도 사용자용을 설치할 수 있습니다. 처음부터 서버가 표시되면 NAS 아이디·암호와 빈 드라이브 문자를 골라 연결합니다. 이 경로는 로컬로 연결됩니다.")]),
("노트북에서 처음 한 번 기기 등록","Windows · 사용자용","기기 등록 요청 복사","서버에서 기기 승인","드라이브 연결",[
("1   노트북에서 요청","사용자용 EXE를 설치하고 ‘6.0 기기 등록’을 엽니다. ‘내 기기 등록 요청 복사’를 눌러 서버 관리자에게 전달하세요."),
("2   서버에서 승인","서버에서 ‘6.0 기기 승인’에 요청을 붙여넣습니다. 밖에서도 쓸 때는 서버에 도달하는 외부 도메인 또는 IPv4와 UDP 포트를 입력하세요. ‘이 기기 승인’을 누르고 승인 코드를 해당 노트북에 전달합니다."),
("3   파일 탐색기 열기","노트북에 승인 코드를 붙여넣고 ‘이 서버 등록’을 누릅니다. 등록 창을 닫고 NAS 아이디·암호, 빈 드라이브 문자를 선택해 ‘드라이브 연결’을 누르세요. 공유가 여러 개면 원하는 폴더를 고릅니다.")]),
("집 안과 집 밖에서 연결하기","자동 연결 · Windows 기준","같은 PC는 로컬","집 안은 내부 주소","집 밖은 등록한 주소",[
("집 안의 다른 PC","사용자 앱은 현재 네트워크와 서버가 승인 코드에 넣은 내부 주소를 대조합니다. 등록한 서버와 암호화 통신을 확인한 다음 공유 폴더를 엽니다."),
("집 밖의 노트북","집 서버가 켜져 있고 등록한 UDP 주소에 도달해야 합니다. 외부에서 들어올 수 없는 회선용 중계 기능은 이번 판에 없습니다. 서버 주소나 내부 IP가 바뀌었으면 같은 기기에 승인 코드를 다시 발급하세요."),
("아이폰·아이패드","이번 설치 파일은 Windows x64용입니다. 아이폰·아이패드의 기존 파일 앱 접속은 별도 구성입니다. 이번 Windows 기기 승인 코드는 모바일용 VPN 프로필로 사용할 수 없습니다.")]),
("시험 파일을 저장하고 다시 열기","시험 결과와 확인 범위","가상 기기 간 통신","공유 폴더 읽기·쓰기","Windows 실기기 확인",[
("이번에 확인한 결과","격리한 두 기기에서 실제 암호화 통신을 시험했습니다. 네트워크 공유에 256 KiB 파일을 저장하고 새 로그인으로 다시 열어 전체 내용이 같은지 확인했습니다."),
("집 밖 실기기 확인","집 와이파이를 끄고 노트북을 휴대폰 핫스폿에 연결합니다. ‘드라이브 연결’ 후 시험 파일을 만들어 저장하고 닫았다가 다시 여세요. 실제 속도는 ‘확인·자동 연결’ 화면에서 측정할 수 있습니다."),
("설치 상태","미서명 비공개 시험판입니다. Windows 설치 차단이나 실제 집 밖 접속 여부는 아직 확인되지 않았습니다. 해당 기기만 차단할 때는 서버의 ‘6.0 기기 승인’에서 등록된 공개키를 골라 차단하세요.")])]
common='차즘 NAS 6.0.0.1 · 시작 안내 / 1234567890  D: 영상자료  H: 강의원고 읽기·쓰기 읽기 접근 안 됨'
chars=str(pages)+common
def face(bold):
 f=ttLib.TTFont('/usr/share/fonts/opentype/noto/NotoSansCJK-'+('Bold' if bold else 'Regular')+'.ttc',fontNumber=1,recalcTimestamp=False);q=subset.Subsetter(options=subset.Options(retain_gids=True));q.populate(text=chars);q.subset(f);o=BytesIO();f.save(o);return o.getvalue()
fonts=[face(False),face(True)];fm=[fitz.Font(fontbuffer=b) for b in fonts]
doc=fitz.open();ink=(.08,.15,.23);teal=(.03,.35,.35);bg=(.94,.97,.97)
for j,(headline,tag,a,b,c,data) in enumerate(pages):
 p=doc.new_page(width=570,height=592)
 for i,n in enumerate(['FReg','FBold']):p.insert_font(fontname=n,fontbuffer=fonts[i])
 def txt(x,y,t,h=12,bold=False,col=ink):p.insert_text((x,y),t,fontname=('FBold' if bold else 'FReg'),fontsize=h,color=col)
 def body(x,y,t):
  line=''
  for word in t.split():
   v=(line+' '+word).strip()
   if fm[0].text_length(v,fontsize=12)>478 and line:txt(x,y,line);y+=19;line=word
   else:line=v
  if line:txt(x,y,line)
 p.draw_rect((0,0,570,10),fill=teal,color=teal);txt(27,39,common.split(' / ')[0],11,True,teal);txt(495,39,f'{j+1} / 5',11)
 txt(27,85,headline,23,True);txt(27,113,tag,13,False,teal)
 for i,v in enumerate([a,b,c]):
  x=27+i*174;p.draw_rect((x,137,x+164,176),fill=bg,color=(.70,.82,.82));txt(x+8,161,v,11,True)
 if j==1:
  for i,row in enumerate([('D: 영상자료','읽기·쓰기','읽기'),('H: 강의원고','읽기','접근 안 됨')]):
   for k,v in enumerate(row):txt(35+k*174,192+i*19,v,10)
 for i,(k,t) in enumerate(data):
  y=243+i*108;txt(27,y,k,16,True,teal);body(27,y+25,t)
 p.draw_line((27,563),(543,563),color=(.77,.83,.84));txt(27,581,'차즘 NAS   /   '+tag,10)
doc.set_metadata({'title':'차즘 NAS 6.0.0.1 비공개 시험판 시작 안내','author':'ChaZeum NAS'});doc.save(P/'Guide.pdf',garbage=4,deflate=True,no_new_id=True)
