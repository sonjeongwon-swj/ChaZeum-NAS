using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Text;

public static class CzReadable {
    [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left, Top, Right, Bottom; }
    [StructLayout(LayoutKind.Sequential)] struct ScrollInfo { public uint size,mask;public int min,max;public uint page;public int pos,track; }
    [DllImport("user32")] static extern bool GetWindowRect(IntPtr h,out Rect r);
    [DllImport("user32")] static extern bool GetClientRect(IntPtr h,out Rect r);
    [DllImport("user32")] static extern IntPtr SetThreadDpiAwarenessContext(IntPtr dpi);
    [DllImport("user32")] static extern bool SetWindowPos(IntPtr h,IntPtr after,int x,int y,int w,int height,uint flags);
    [DllImport("user32")] static extern uint GetDpiForWindow(IntPtr h);
    [DllImport("user32")] static extern bool GetScrollInfo(IntPtr h,int axis,ref ScrollInfo s);
    [DllImport("user32",EntryPoint="SendMessageW")] static extern IntPtr Send(IntPtr h,int message,IntPtr w,IntPtr l);
    [DllImport("user32")] static extern IntPtr GetDlgItem(IntPtr parent,int id);
    [DllImport("user32")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32")] static extern IntPtr GetDC(IntPtr h);
    [DllImport("user32")] static extern int ReleaseDC(IntPtr h,IntPtr dc);
    [DllImport("gdi32")] static extern IntPtr SelectObject(IntPtr dc,IntPtr obj);
    [DllImport("gdi32")] static extern bool DeleteObject(IntPtr obj);
    [DllImport("gdi32",CharSet=CharSet.Unicode)] static extern IntPtr CreateFont(int h,int w,int escape,int orientation,int weight,uint italic,uint underline,uint strike,uint charset,uint output,uint clip,uint quality,uint pitch,string face);
    [DllImport("user32",CharSet=CharSet.Unicode)] static extern int DrawText(IntPtr dc,string value,int len,ref Rect r,uint flags);
    [DllImport("user32",EntryPoint="SendMessageW",CharSet=CharSet.Unicode)] static extern IntPtr ReadText(IntPtr h,int msg,IntPtr capacity,StringBuilder buf);

    public static int DPI(IntPtr window){return (int)GetDpiForWindow(window);}
    public static Rect Bounds(IntPtr h){var prev=SetThreadDpiAwarenessContext((IntPtr)(-4));try{Rect r;GetWindowRect(h,out r);return r;}finally{SetThreadDpiAwarenessContext(prev);}}
    public static void Resize(IntPtr h,int w,int height){var prev=SetThreadDpiAwarenessContext((IntPtr)(-4));try{if(!SetWindowPos(h,IntPtr.Zero,0,0,w,height,0x16))throw new Win32Exception();}finally{SetThreadDpiAwarenessContext(prev);}}
    public static void Scale(IntPtr h,int dpi){Send(h,0x2e0,(IntPtr)(dpi|(dpi<<16)),IntPtr.Zero);}
    public static bool Scrolls(IntPtr h,int axis){var s=new ScrollInfo();s.size=(uint)Marshal.SizeOf(s);s.mask=3;GetScrollInfo(h,axis,ref s);return s.page>0 && s.max-s.min+1>s.page;}
    public static void Edges(IntPtr h,int axis){var msg=0x114+axis;Send(h,msg,(IntPtr)7,IntPtr.Zero);var s=new ScrollInfo();s.size=(uint)Marshal.SizeOf(s);s.mask=7;GetScrollInfo(h,axis,ref s);if(s.pos!=s.max-(int)s.page+1)throw new Exception("Last scroll position unreachable");Send(h,msg,(IntPtr)6,IntPtr.Zero);}
    public static int Fits(IntPtr parent,int id,int dpi,bool withState){
        var child=GetDlgItem(parent,id);if(child==IntPtr.Zero || !IsWindowVisible(child))return 0;
        var buf=new StringBuilder(2048);ReadText(child,13,(IntPtr)buf.Capacity,buf);var text=buf.ToString();if(text.Length==0)return 0;
        if(withState && !text.Contains("켜짐"))text+="  ·  켜짐";
        var prev=SetThreadDpiAwarenessContext((IntPtr)(-4));
        var dc=GetDC(child);
        bool isNav=id>=100 || id==22 || id==23;
        bool body=id==5 || id==7 || id==10 || id==13 || id==30 || id==35 || id==38 || id==39;
        int size=id==4?32:(id==5 || id==30)?16:(id==38 || id==39)?14:15;
        int weight=id==4?700:(id==5 || id==30 || id==38 || id==39)?400:600;
        var font=CreateFont(-(size*dpi+48)/96,0,0,0,weight,0,0,0,1,0,0,5,0,"맑은 고딕");
        var old=SelectObject(dc,font);
        try {
            Rect bounds;GetClientRect(child,out bounds);
            int available=bounds.Right-(isNav?(22*dpi+48)/96:0);
            var need=new Rect();if(body)need.Right=available;
            DrawText(dc,text,-1,ref need,(uint)(0x400|0x800|(body?0x10:0x20)));
            if(need.Right>available+1 || need.Bottom>bounds.Bottom+1)throw new Exception("Text does not fit: #"+id+" ["+text+"] needs "+need.Right+"x"+need.Bottom+", has "+available+"x"+bounds.Bottom+" at "+dpi+" DPI");
            return 1;
        }finally{SelectObject(dc,old);DeleteObject(font);ReleaseDC(child,dc);SetThreadDpiAwarenessContext(prev);}
    }
}
