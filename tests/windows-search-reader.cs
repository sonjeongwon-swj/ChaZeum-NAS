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

    public static string Find(string name, string password, string keyword) {
        SafeAccessTokenHandle token;
        if (!LogonUser(name, Environment.MachineName, password, 2, 0, out token)) throw new System.ComponentModel.Win32Exception();
        using (token) return WindowsIdentity.RunImpersonated(token, delegate {
            using (var handle = CreateFile(@"\\.\pipe\ChaZeumNAS6Documents",0x120003,0,IntPtr.Zero,3,0x120000,IntPtr.Zero)) {
                if (handle.IsInvalid) throw new System.ComponentModel.Win32Exception();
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
