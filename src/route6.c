#include "base.h"
#define SERVER6 L"Software\\ChazeumNAS\\SixTransport\\Server"
#define CLIENT6 L"Software\\ChazeumNAS\\SixTransport\\Client"
extern I32 SHGetFolderPathW(H,I32,H,U32,W*);
extern I32 TerminateProcess(H,U32);

static int published(T key,Endpoint *e){
 W text[320];
 return getstr(HKLM,key,L"Binding",text,CNT(text))&&pair(text,e->host,e->ip,e->machine);
}
int current6(Endpoint *e){
 Endpoint remote={0},local={0};
 int hasRemote=published(CLIENT6,&remote)&&kind6(remote.host)==2;
 int hasLocal=published(SERVER6,&local)&&kind6(local.host)==1;
 if(hasLocal&&(!hasRemote||eq(local.host+4,remote.host+4))){*e=local;return 1;}
 if(hasRemote){*e=remote;return 1;}return 0;
}
static int apppath(W *b,int cap,int server){
 return cap>=260&&SHGetFolderPathW(0,0x26,0,0,b)==0&&cat(b,cap,server?L"\\ChaZeumNAS6-Preview\\Server\\ChaZeumVPN.exe":L"\\ChaZeumNAS6-Preview\\Client\\ChaZeumVPN.exe");
}
int settings6(H win,int server){
 W path[520];return apppath(path,CNT(path),server)&&(N)ShellExecuteW(win,L"runas",path,L"settings",0,1)>32;
}
int route6(const Endpoint *e,W *out,int cap){
 Endpoint registered={0};
 if(!validend(e)||!current6(&registered)||!samehost(registered.host,e->host)||!eq(registered.ip,e->ip)||!eq(registered.machine,e->machine)){
  cp(out,cap,L"등록된 서버와 이 연결 정보가 다릅니다. 기기 등록을 확인하세요.");return 0;
 }
 if(kind6(e->host)==1){
  W name[16];U32 len=CNT(name);
  if(GetComputerNameW(name,&len)&&eq(e->machine,name)&&eq(e->ip,L"127.0.0.1"))return cp(out,cap,L"같은 PC · 로컬 연결");
  cp(out,cap,L"현재 PC의 서버 등록을 확인하지 못했습니다.");return 0;
 }
 W exe[520],cmd[760];Startup si={0};Process proc={0};
 if(!apppath(exe,CNT(exe),0))return 0;
 _snwprintf(cmd,CNT(cmd),L"\"%ls\" check %ls %ls",exe,e->host+4,e->ip);
 si.n=sizeof(si);si.flags=1;
 if(CreateProcessW(exe,cmd,0,0,0,0x08000000,0,0,&si,&proc)){
  U32 code=1;if(WaitForSingleObject(proc.process,29000)==0)GetExitCodeProcess(proc.process,&code);
  else TerminateProcess(proc.process,1460);
  CloseHandle(proc.thread);CloseHandle(proc.process);
  if(code==0)return cp(out,cap,L"같은 네트워크 · 등록된 기기끼리 직접 연결");
  if(code==10)return cp(out,cap,L"집 밖 · 차즘 내장 VPN 연결");
 }
 cp(out,cap,L"등록된 서버가 응답하지 않습니다. 서버가 켜져 있는지, 외부 UDP 주소가 도달 가능한지 확인하세요.");return 0;
}
