#include "base.h"
#include <stdio.h>
#include <stdlib.h>
static W remote[320],local[320],machine[16]=L"NASBOX";
static int probes,finish=10;
#define OK(x) do{if(!(x)){fprintf(stderr,"6.0 route regression at %d\n",__LINE__);exit(1);}}while(0)
int getstr(H root,T key,T name,W*out,int cap){
 OK(root==HKLM&&eq(name,L"Binding"));return cp(out,cap,eq(key,L"Software\\ChazeumNAS\\SixTransport\\Client")?remote:local);
}
I32 GetComputerNameW(W*out,U32*n){return cp(out,*n,machine);}
I32 SHGetFolderPathW(H w,I32 f,H t,U32 flags,W*out){(void)w;(void)t;(void)flags;OK(f==0x26);return cp(out,260,L"C:\\Program Files")?0:-1;}
int _snwprintf(W*out,size_t n,T format,...){return cp(out,(int)n,format);}
I32 CreateProcessW(T exe,W*c,H a,H b,I32 inherit,U32 flags,H env,T wd,Startup*s,Process*p){(void)c;(void)a;(void)b;(void)flags;(void)env;(void)wd;(void)s;OK(!inherit&&eq(exe,L"C:\\Program Files\\ChaZeumNAS6-Preview\\Client\\ChaZeumVPN.exe"));probes++;p->process=(H)1;p->thread=(H)2;return 1;}
U32 WaitForSingleObject(H h,U32 ms){(void)h;OK(ms>0);return 0;}
I32 GetExitCodeProcess(H h,U32*c){(void)h;*c=finish;return 1;}
I32 CloseHandle(H h){(void)h;return 1;}
I32 TerminateProcess(H h,U32 code){(void)h;(void)code;return 1;}
int main(void){
 T k=L"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";W c[72]=L"@C6:",l[72]=L"@L6:",msg[500];cat(c,72,k);cat(l,72,k);Endpoint ep={0},old={0};
 OK(!current6(&ep));OK(invite(local,320,l,L"127.0.0.1",L"NASBOX"));OK(current6(&ep)&&kind6(ep.host)==1&&route6(&ep,msg,500)&&!probes);
 OK(invite(remote,320,c,L"10.33.1.1",L"NASBOX"));OK(current6(&ep)&&kind6(ep.host)==1);cp(machine,16,L"OTHER");OK(!route6(&ep,msg,500)&&!probes);cp(machine,16,L"NASBOX");
 old=ep;local[0]=0;OK(!route6(&old,msg,500));OK(current6(&ep)&&kind6(ep.host)==2);OK(route6(&ep,msg,500)&&probes==1);finish=0;OK(route6(&ep,msg,500)&&probes==2);finish=1;OK(!route6(&ep,msg,500)&&probes==3);
 cp(ep.ip,16,L"10.55.8.1");OK(!route6(&ep,msg,500)&&probes==3);OK(!invite(msg,500,l,L"10.33.1.1",L"NASBOX"));OK(!invite(msg,500,c,L"8.8.8.8",L"NASBOX"));c[9]=';';OK(!kind6(c));
 puts("6.0 desktop route: machine registry binding, local identity, LAN/WAN/failed service, changed target and fail-closed checks passed (Win32 calls simulated).");return 0;
}
