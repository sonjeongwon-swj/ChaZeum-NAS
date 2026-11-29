using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class ChaZeumTestDialogs {
    private delegate bool Step(IntPtr hwnd,IntPtr parameter);
    [DllImport("user32.dll")] private static extern bool EnumWindows(Step fn, IntPtr value);
    [DllImport("user32.dll")] private static extern bool EnumChildWindows(IntPtr owner, Step fn, IntPtr value);
    [DllImport("user32.dll")] private static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] private static extern int GetWindowText(IntPtr h,StringBuilder text,int length);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] private static extern int GetClassName(IntPtr h,StringBuilder text,int length);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] private static extern IntPtr SendMessageTimeout(IntPtr h,uint msg,IntPtr max,StringBuilder text,uint flags,uint timeout,out IntPtr result);
    [DllImport("user32.dll")] private static extern uint GetWindowThreadProcessId(IntPtr h,out uint process);
    public static string[] VisibleText() {
        var lines = new List<string>();
        EnumWindows(delegate(IntPtr h,IntPtr _) {
            if (!IsWindowVisible(h)) return true;
            var title=new StringBuilder(600); GetWindowText(h,title,title.Capacity);
            var cls=new StringBuilder(128);GetClassName(h,cls,cls.Capacity);
            uint pid; GetWindowThreadProcessId(h,out pid);
            lines.Add("Window "+pid+" "+cls+" "+title);
            if (cls.ToString()=="#32770"||title.ToString().Contains("Windows Security")||title.ToString().Contains("SmartScreen")){
                EnumChildWindows(h,delegate(IntPtr c,IntPtr unused) {
                    var t=new StringBuilder(1600); IntPtr value;
                    SendMessageTimeout(c,13,(IntPtr)t.Capacity,t,2,180,out value);
                    if (t.Length>0) lines.Add(t.ToString());
                    return true;
                },IntPtr.Zero);
            }
            return true;
        },IntPtr.Zero);
        return lines.ToArray();
    }
}
