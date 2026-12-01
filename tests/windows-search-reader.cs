// Read a fixture search as an ordinary Windows user on a disposable QA VM.
using System;
using System.IO;
using System.IO.Pipes;
using System.Text;
using System.Runtime.InteropServices;
using System.Security.Principal;
using Microsoft.Win32.SafeHandles;

public static class CzFixtureReader {
    [DllImport("advapi32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    private static extern bool LogonUser(string name, string domain, string password, int type, int provider, out SafeAccessTokenHandle token);
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    private static extern SafePipeHandle CreateFile(string name, uint access, uint share, IntPtr attributes, uint creation, uint flags, IntPtr template);
    [DllImport("user32.dll", EntryPoint="PostMessageW")]
    public static extern bool Post(IntPtr window, uint message, IntPtr argument, IntPtr data);
    private delegate bool Enumerate(IntPtr h,IntPtr state);
    [DllImport("user32.dll")] private static extern bool EnumWindows(Enumerate fn,IntPtr state);
    [DllImport("user32.dll")] private static extern bool EnumChildWindows(IntPtr w,Enumerate fn,IntPtr state);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] private static extern int GetWindowText(IntPtr w,StringBuilder s,int capacity);
    [DllImport("user32.dll")] private static extern uint GetWindowThreadProcessId(IntPtr w,out uint pid);
    public static bool ConfirmClientSetup(uint pid) {
        bool closed=false;
        EnumWindows(delegate(IntPtr w,IntPtr ignored){
            uint owner;GetWindowThreadProcessId(w,out owner);if(owner!=pid)return true;
            var s=new StringBuilder(600);GetWindowText(w,s,s.Capacity);
            if(s.ToString()!="차즘 NAS 6.4.0.3 통합 설치")return true;
            bool hasText=false;
            EnumChildWindows(w,delegate(IntPtr child,IntPtr unused){
                s.Clear();GetWindowText(child,s,s.Capacity);
                if(s.ToString().Contains("사용자용을 설치했습니다."))hasText=true;
                return !hasText;
            },IntPtr.Zero);
            if(hasText){closed=Post(w,0x10,IntPtr.Zero,IntPtr.Zero);return false;}
            return true;
        },IntPtr.Zero);
        return closed;
    }
    private static Exception WinError(string step) {
        int err=Marshal.GetLastWin32Error();return new IOException(step+" (Windows "+err+"): "+new System.ComponentModel.Win32Exception(err).Message);
    }

    private static SafePipeHandle OpenSearch() {
        var timer = System.Diagnostics.Stopwatch.StartNew();
        while (true) {
            var handle = CreateFile(@"\\.\pipe\ChaZeumNAS6Documents",0x12019b,0,IntPtr.Zero,3,0x120000,IntPtr.Zero);
            if (!handle.IsInvalid) return handle;
            int error = Marshal.GetLastWin32Error();
            handle.Dispose();
            if ((error != 2 && error != 231) || timer.Elapsed.TotalSeconds >= 4)
                throw new System.ComponentModel.Win32Exception(error, "Could not open the selected user's search pipe (" + error + ")");
            System.Threading.Thread.Sleep(100);
        }
    }
    public static string Find(string name, string password, string keyword) {
        SafeAccessTokenHandle token;
        if (!LogonUser(name, Environment.MachineName, password, 2, 0, out token)) throw WinError("Fixture user logon");
        using (token) return WindowsIdentity.RunImpersonated(token, delegate {
            using (var handle = OpenSearch()) {
                using (var p = new NamedPipeClientStream(PipeDirection.InOut, false, true, handle)) {
                    byte[] q = Encoding.UTF8.GetBytes("\""+keyword+"\"");
                    p.Write(BitConverter.GetBytes(q.Length),0,4); p.Write(q,0,q.Length); p.Flush();
                    byte[] head=ReadExactly(p,4); int size=BitConverter.ToInt32(head,0);
                    if (size<1 || size>4*1024*1024) throw new IOException("Invalid response size");
                    string result=Encoding.UTF8.GetString(ReadExactly(p,size)); p.WriteByte(1); p.Flush(); return result;
                }
            }
        });
    }
    private static byte[] ReadExactly(Stream s, int count) {
        byte[] data=new byte[count]; int pos=0;
        while(pos<count){ int n=s.Read(data,pos,count-pos); if(n==0)throw new EndOfStreamException(); pos+=n; }
        return data;
    }
}
