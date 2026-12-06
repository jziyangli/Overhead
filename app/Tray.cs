using System.Runtime.InteropServices;
namespace Overhead;
internal sealed class Tray : IDisposable
{
    const uint Callback=0x8101;
    const uint PowerBroadcast = 0x218, SessionChange = 0x2B1;
    const int Suspend = 4, ResumeCritical = 6, ResumeSuspend = 7, ResumeAutomatic = 18;
    const int SessionLock = 7, SessionUnlock = 8;
    [DllImport("wtsapi32.dll", SetLastError=true)]
    static extern bool WTSRegisterSessionNotification(nint window, uint flags);
    [DllImport("wtsapi32.dll")]
    static extern bool WTSUnRegisterSessionNotification(nint window);
    FlightAlerts? alerts;
    bool registered;

    public bool WatchSession(FlightAlerts policy)
    {
        alerts = policy;
        registered = WTSRegisterSessionNotification(hwnd, 0); // This session only.
        return registered;
    }
    readonly nint hwnd; readonly nint icon; readonly Subclass proc; readonly uint taskbar;
    readonly Action open,pause,settings,quit; readonly Func<bool> enabled; bool disposed;
    [StructLayout(LayoutKind.Sequential,CharSet=CharSet.Unicode)] struct NID { public uint Size; public nint Hwnd; public uint Id,Flags,Message; public nint Icon; [MarshalAs(UnmanagedType.ByValTStr,SizeConst=128)]public string Tip; public uint State,Mask; [MarshalAs(UnmanagedType.ByValTStr,SizeConst=256)]public string Info; public uint Version; [MarshalAs(UnmanagedType.ByValTStr,SizeConst=64)]public string Title; public uint InfoFlags; public Guid Guid; public nint Balloon; }
    [StructLayout(LayoutKind.Sequential)] struct Point {public int X,Y;}
    delegate nint Subclass(nint h,uint m,nint w,nint l,nuint id,nuint data);
    [DllImport("comctl32.dll")] static extern bool SetWindowSubclass(nint h,Subclass cb,nuint id,nuint data);
    [DllImport("comctl32.dll")] static extern bool RemoveWindowSubclass(nint h,Subclass cb,nuint id);
    [DllImport("comctl32.dll")] static extern nint DefSubclassProc(nint h,uint m,nint w,nint l);
    [DllImport("shell32.dll",CharSet=CharSet.Unicode)] static extern bool Shell_NotifyIcon(uint op,ref NID n);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern nint LoadImage(nint h,string name,uint type,int cx,int cy,uint flags);
    [DllImport("user32.dll")] static extern bool DestroyIcon(nint h);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern uint RegisterWindowMessage(string s);
    [DllImport("user32.dll")] static extern nint CreatePopupMenu();
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern bool AppendMenu(nint m,uint flags,nuint id,string? text);
    [DllImport("user32.dll")] static extern uint TrackPopupMenu(nint m,uint flags,int x,int y,int r,nint h,nint rect);
    [DllImport("user32.dll")] static extern bool DestroyMenu(nint m);
    [DllImport("user32.dll")] static extern bool SetForegroundWindow(nint h);
    [DllImport("user32.dll")] static extern bool GetCursorPos(out Point p);
    [DllImport("user32.dll")] static extern bool PostMessage(nint h,uint m,nint w,nint l);
    public Tray(nint hwnd,Action open,Action pause,Action settings,Action quit,Func<bool> enabled) {this.hwnd=hwnd;this.open=open;this.pause=pause;this.settings=settings;this.quit=quit;this.enabled=enabled;icon=LoadImage(0,Path.Combine(AppContext.BaseDirectory,"Overhead.ico"),1,0,0,0x50);taskbar=RegisterWindowMessage("TaskbarCreated");proc=Handle;if(icon==0)throw new InvalidOperationException("Could not load tray icon.");if(!SetWindowSubclass(hwnd,proc,1,0)){DestroyIcon(icon);throw new InvalidOperationException("Could not register tray window callback.");}if(!Add()){RemoveWindowSubclass(hwnd,proc,1);DestroyIcon(icon);throw new InvalidOperationException("Could not add tray icon.");}}
    NID Data()=>new(){Size=(uint)Marshal.SizeOf<NID>(),Hwnd=hwnd,Id=1,Flags=1|2|4|0x80,Message=Callback,Icon=icon,Tip=enabled()?"Overhead – monitoring":"Overhead – paused",Info="",Title=""};
    bool Add(){var n=Data();if(!Shell_NotifyIcon(0,ref n))return false;n.Version=4;Shell_NotifyIcon(4,ref n);return true;}
    public void Refresh(){var n=Data();Shell_NotifyIcon(1,ref n);}
    nint Handle(nint h,uint m,nint w,nint l,nuint id,nuint data)
    {
        if (m == taskbar) { Add(); return 0; }
        if (m == Callback)
        {
            switch ((uint)((long)l & 0xffff))
            {
                case 0x400: case 0x401: open(); break;
                case 0x7b: Menu(); break;
            }
            return 0;
        }
        if (m == PowerBroadcast && (int)w is Suspend or ResumeCritical or ResumeSuspend or ResumeAutomatic)
            alerts?.SetSleeping((int)w == Suspend, DateTimeOffset.UtcNow);
        if (m == SessionChange && (int)w is SessionLock or SessionUnlock)
            alerts?.SetLocked((int)w == SessionLock, DateTimeOffset.UtcNow);
        return DefSubclassProc(h,m,w,l);
    }
    void Menu(){GetCursorPos(out var p);var m=CreatePopupMenu();if(m==0)return;AppendMenu(m,0,1,"Open Overhead");AppendMenu(m,0,2,enabled()?"Pause monitoring":"Resume monitoring");AppendMenu(m,0,3,"Settings");AppendMenu(m,0x800,0,null);AppendMenu(m,0,4,"Quit Overhead");SetForegroundWindow(hwnd);var id=TrackPopupMenu(m,0x100|2,p.X,p.Y,0,hwnd,0);PostMessage(hwnd,0,0,0);DestroyMenu(m);switch(id){case 1:open();break;case 2:pause();break;case 3:settings();break;case 4:quit();break;}}
    public void Dispose(){if(disposed)return;disposed=true;if(registered)WTSUnRegisterSessionNotification(hwnd);var n=Data();Shell_NotifyIcon(2,ref n);RemoveWindowSubclass(hwnd,proc,1);if(icon!=0)DestroyIcon(icon);}
}
