// Drives the normal recovery controls on the disposable Windows test machine.
using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Text;

public static class CzRecoveryUI {
    private delegate bool EnumProc(IntPtr window, IntPtr param);
    [DllImport("user32.dll")] private static extern bool EnumChildWindows(IntPtr parent, EnumProc callback, IntPtr param);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] private static extern int GetClassName(IntPtr h, StringBuilder buffer, int size);
    [DllImport("user32.dll")] private static extern IntPtr GetParent(IntPtr h);
    [DllImport("user32.dll")] private static extern int GetDlgCtrlID(IntPtr h);
    [DllImport("user32.dll")] private static extern bool GetWindowRect(IntPtr h, out Rect bounds);
    [StructLayout(LayoutKind.Sequential)] private struct Rect { public int Left, Top, Right, Bottom; }
    [DllImport("user32.dll", EntryPoint="SendMessageW", CharSet=CharSet.Unicode)] private static extern IntPtr TextIn(IntPtr h,int msg,IntPtr a,string value);
    [DllImport("user32.dll", EntryPoint="SendMessageW", CharSet=CharSet.Unicode)] private static extern IntPtr TextOut(IntPtr h,int msg,IntPtr a,StringBuilder value);
    [DllImport("user32.dll", EntryPoint="SendMessageW")] private static extern IntPtr Send(IntPtr h,int msg,IntPtr a,IntPtr b);
    [DllImport("user32.dll", EntryPoint="PostMessageW")] private static extern bool Post(IntPtr h,int msg,IntPtr a,IntPtr b);

    [DllImport("user32.dll",CharSet=CharSet.Unicode)] private static extern IntPtr FindWindow(string cls,string title);
    public static IntPtr ByTitle(string title) {return FindWindow(null,title);}
    public static string Text(IntPtr h) {
        var value=new StringBuilder(8192);
        TextOut(h,13,(IntPtr)value.Capacity,value);
        return value.ToString();
    }
    public static IntPtr[] Controls(IntPtr form,string type) {
        var controls=new List<IntPtr>();
        EnumChildWindows(form,delegate(IntPtr h,IntPtr unused) {
            var cls=new StringBuilder(256);
            GetClassName(h,cls,cls.Capacity);
            string name=cls.ToString();
            if(name.Equals(type,StringComparison.OrdinalIgnoreCase) || name.IndexOf("."+type+".",StringComparison.OrdinalIgnoreCase)>=0) controls.Add(h);
            return true;
        },IntPtr.Zero);
        controls.Sort(delegate(IntPtr a,IntPtr b) {
            Rect x,y;GetWindowRect(a,out x);GetWindowRect(b,out y);
            int diff=x.Top.CompareTo(y.Top);return diff==0 ? x.Left.CompareTo(y.Left) : diff;
        });
        return controls.ToArray();
    }
    public static int Selection(IntPtr h) { return (int)Send(h,0x147,IntPtr.Zero,IntPtr.Zero); }
    public static bool SelectText(IntPtr h,string wanted) {
        int n=(int)Send(h,0x146,IntPtr.Zero,IntPtr.Zero);
        for(int i=0;i<n;i++) {
            int length=(int)Send(h,0x149,(IntPtr)i,IntPtr.Zero);
            if(length<0 || length>4096) continue;
            var item=new StringBuilder(length+1);
            TextOut(h,0x148,(IntPtr)i,item);
            if(item.ToString().IndexOf(wanted,StringComparison.OrdinalIgnoreCase)<0) continue;
            if((int)Send(h,0x14e,(IntPtr)i,IntPtr.Zero)!=i) return false;
            Send(GetParent(h),0x111,(IntPtr)((1<<16)|(GetDlgCtrlID(h)&65535)),h);
            return true;
        }
        return false;
    }
    public static void Set(IntPtr h,string value) {
        if(TextIn(h,12,IntPtr.Zero,value)==IntPtr.Zero)throw new InvalidOperationException("Could not enter restoration path");
    }
    public static void Button(IntPtr form,string label) {
        foreach(var h in Controls(form,"BUTTON")) if(Text(h)==label) {
            if(!Post(h,0xf5,IntPtr.Zero,IntPtr.Zero))throw new Win32Exception();
            return;
        }
        throw new InvalidOperationException("Cannot find button "+label);
    }
    public static string DialogDetails(IntPtr dialog) {
        var all=new StringBuilder();
        EnumChildWindows(dialog,delegate(IntPtr h,IntPtr ignored) {all.AppendLine(Text(h));return true;},IntPtr.Zero);
        return all.ToString();
    }
    public static void CheckDisk(IntPtr list,int index) {
        int count=(int)Send(list,0x18b,IntPtr.Zero,IntPtr.Zero);
        int height=(int)Send(list,0x1a1,(IntPtr)index,IntPtr.Zero);
        if(index<0 || index>=count || height<5) throw new InvalidOperationException("Fixture disk row missing");
        Send(list,0x197,(IntPtr)index,IntPtr.Zero);
        int top=(int)Send(list,0x18e,IntPtr.Zero,IntPtr.Zero);
        var at=(IntPtr)((((index-top)*height+height/2)<<16)|8);
        if(!Post(list,0x201,(IntPtr)1,at) || !Post(list,0x202,IntPtr.Zero,at)) throw new Win32Exception();
    }
    public static void Close(IntPtr window) { Post(window,0x10,IntPtr.Zero,IntPtr.Zero); }
}
