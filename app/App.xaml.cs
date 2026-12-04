using Microsoft.UI.Xaml;
using Microsoft.Windows.AppNotifications;
using Microsoft.Windows.AppLifecycle;
namespace Overhead;
public partial class App : Application
{
    static Mutex? mutex;
    static EventWaitHandle? activation;
    static EventWaitHandle? shutdown;
    static EventWaitHandle? historyActivation;
    RegisteredWaitHandle? openWait, historyWait, shutdownWait;
    MainWindow? window;
    public App() { InitializeComponent(); }
    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        var cli = Environment.GetCommandLineArgs();
        if (cli is [_, "--verify-startup"])
        {
            // Exercise the extracted Release resources even if a tray instance
            // is running. Avoid user files, tray registration and network I/O.
            Storage.Dir = Path.Combine(Path.GetTempPath(), "Overhead-check-" + Guid.NewGuid().ToString("N"));
            window = new MainWindow();
            window.VerifyStartup();
            return;
        }
        var instanceName = @"Local\OverheadMonitor-v2";
#if DEBUG
        if (Guid.TryParse(Environment.GetEnvironmentVariable("OVERHEAD_TEST_SESSION"), out var session))
        {
            var profile = Path.Combine(Path.GetTempPath(), "Overhead-validation-" + session.ToString("N"));
            Storage.Dir = Path.Combine(profile, "Overhead");
            Environment.SetEnvironmentVariable("APPDATA", profile); // Go's os.UserConfigDir
            instanceName += "-" + session.ToString("N");
        }
#endif
        mutex = new Mutex(true, instanceName, out bool first);
        activation = new EventWaitHandle(false, EventResetMode.AutoReset, instanceName + "-activate");
        shutdown = new EventWaitHandle(false, EventResetMode.AutoReset, instanceName + "-shutdown");
        historyActivation = new EventWaitHandle(false, EventResetMode.AutoReset, instanceName + "-history");
        bool fromToast=cli.Any(x=>x.Contains("AppNotificationActivated",StringComparison.OrdinalIgnoreCase));
        if (!first) { if (cli.Contains("--quit")) shutdown.Set(); else if(fromToast)historyActivation.Set(); else if (!cli.Contains("--background")) activation.Set(); Exit(); return; }
        if (cli.Contains("--quit")) { Exit(); return; }
        window = new MainWindow();
        openWait=ThreadPool.RegisterWaitForSingleObject(activation, (_,__) => window.DispatcherQueue.TryEnqueue(window.OpenOverview), null, -1, false);
        shutdownWait=ThreadPool.RegisterWaitForSingleObject(shutdown, (_,__) => window.DispatcherQueue.TryEnqueue(window.Quit), null, -1, false);
        historyWait=ThreadPool.RegisterWaitForSingleObject(historyActivation, (_,__) => window.DispatcherQueue.TryEnqueue(window.OpenHistory), null, -1, false);
        try { var manager = AppNotificationManager.Default; manager.NotificationInvoked += (_,__) => window.DispatcherQueue.TryEnqueue(window.OpenHistory); manager.Register(); window.NotificationReady = true; fromToast |= AppInstance.GetCurrent().GetActivatedEventArgs().Kind == ExtendedActivationKind.AppNotification; }
        catch (Exception ex) { window.NotificationError = ex.Message; }
        window.Initialize(cli.Contains("--background") || fromToast);
        if(fromToast) window.OpenHistory();
    }
}
