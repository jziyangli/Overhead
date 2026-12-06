using System.Diagnostics;
using System.Text.Json;
using System.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Windowing;
using Microsoft.Windows.AppNotifications;
using Microsoft.Windows.AppNotifications.Builder;
using Windows.Graphics;
namespace Overhead;
public sealed partial class MainWindow : Window
{
    Config cfg=new();
    readonly FlightAlerts alerts = new();
    HistoryState historyState=new();
    List<Flight> flights=>historyState.Flights;
    string? settingsLoadError,historyLoadError;
    const string HistoryFile="history-v3.json";
    Microsoft.UI.Dispatching.DispatcherQueueTimer? retryTimer;
    int retryCount; bool fatalEngine, initializing=true;
    CancellationTokenSource pageLifetime=new();
    readonly NavigationView nav=new(){IsBackButtonVisible=NavigationViewBackButtonVisible.Collapsed,IsSettingsVisible=true,PaneDisplayMode=NavigationViewPaneDisplayMode.Auto,OpenPaneLength=220,CompactModeThresholdWidth=700,ExpandedModeThresholdWidth=950};
    readonly NavigationViewItem overview=new(){Content="Overview",Icon=new SymbolIcon(Symbol.Home),Tag="overview"};
    readonly NavigationViewItem history=new(){Content="Flight history",Icon=new SymbolIcon(Symbol.Clock),Tag="history"};
    readonly StackPanel body=new(){Spacing=12,MaxWidth=850,HorizontalAlignment=HorizontalAlignment.Stretch,Margin=new Thickness(28,24,28,32)};
    InfoBar info=new(){IsOpen=false,IsClosable=true};
    TextBlock status=new(){TextWrapping=TextWrapping.Wrap};
    TextBlock latestTitle=new();
    TextBlock latest=new(){TextWrapping=TextWrapping.Wrap};
    TextBlock latestTime=new();
    Button clearHistory=new();
    readonly ScrollViewer scroll=new(){HorizontalScrollBarVisibility=ScrollBarVisibility.Disabled};
    StackPanel flightList=new();
    string page="overview", engineStatus="Starting…";
    Tray? tray; Process? engine; int generation; bool quitting;
    public bool NotificationReady; public string? NotificationError;
    public MainWindow(){
        try{cfg=SettingsFile.Load();if(Storage.IsInstalled)cfg.Startup=Storage.StartupRegistered();}
        catch(Exception ex){settingsLoadError=ex.Message;cfg=new Config();}
        try{historyState=Storage.Load(HistoryFile,new HistoryState());if(historyState.Flights==null||historyState.Delivered==null||historyState.Flights.Any(f=>f==null||f.Title==null||f.Route==null||f.Aircraft==null||f.Position==null||f.Full==null||f.Time==null))throw new InvalidDataException("Invalid history structure.");}
        catch(Exception ex){historyLoadError=ex.Message;historyState=new();}
        Title = "Overhead";
        SystemBackdrop = new MicaBackdrop();
        var work = DisplayArea.GetFromWindowId(AppWindow.Id, DisplayAreaFallback.Nearest).WorkArea;
        var size = WindowLayout.InitialSize(GetDpiForWindow(WinRT.Interop.WindowNative.GetWindowHandle(this)), work.Width, work.Height);
        AppWindow.MoveAndResize(new RectInt32(work.X + (work.Width - size.Width) / 2,
            work.Y + (work.Height - size.Height) / 2, size.Width, size.Height));
        AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "Overhead.ico"));
        // In Minimal mode the pane button floats over the content, even while scrolling.
        void ReservePaneButton() => scroll.Margin = nav.DisplayMode == NavigationViewDisplayMode.Minimal
            ? new Thickness(0, 48, 0, 0) : new Thickness(0);
        nav.DisplayModeChanged += (_, _) => ReservePaneButton();
        nav.Loaded += (_, _) => ReservePaneButton();
        scroll.SizeChanged += (_, e) => body.Margin = e.NewSize.Width < 560
            ? new Thickness(16, 16, 16, 24) : new Thickness(28, 24, 28, 32);
        nav.MenuItems.Add(overview);nav.MenuItems.Add(history);scroll.Content=body;nav.Content=scroll;
        nav.SelectionChanged+=(_,e)=>{scroll.ChangeView(null,0,null,true);page=e.IsSettingsSelected?"settings":((e.SelectedItem as NavigationViewItem)?.Tag as string??"overview");Render();};
        Content=nav;ApplyTheme(); AppWindow.Closing+=(_,e)=>{if(!quitting){e.Cancel=true;if(tray!=null)AppWindow.Hide();else DispatcherQueue.TryEnqueue(Quit);}};
    }
    internal void VerifyStartup()
    {
        Environment.ExitCode = 1;
        body.Loaded += (_, _) => DispatcherQueue.TryEnqueue(() =>
        {
            if (body.Children.Count > 0 && body.XamlRoot != null) Environment.ExitCode = 0;
            Quit();
        });
        Render();
        Show();
    }

    public async void Initialize(bool background){
        try{tray=new Tray(WinRT.Interop.WindowNative.GetWindowHandle(this),OpenOverview,ToggleMonitoring,OpenSettings,Quit,()=>cfg.Enabled&&cfg.Configured);}catch(Exception ex){engineStatus="System tray unavailable: "+ex.Message;}
        if (!cfg.Configured && settingsLoadError == null && historyLoadError == null)
        {
            // The built-in Settings item is created when NavigationView loads.
            nav.Loaded += ShowSetup;
            Show();
        }
        else
        {
            nav.SelectedItem = overview;
            if (!background || !cfg.Configured || tray == null) Show();
        }
        bool sessionWatchFailed = tray != null && !tray.WatchSession(alerts);
        await MigrateHistoryAsync();if(quitting)return;initializing=false;
        if(page=="history")RefreshFlights();if(page=="overview")Render();
        RestartEngine();
        if (sessionWatchFailed) Report("Windows lock detection is unavailable. Flight alerts may appear while locked.", InfoBarSeverity.Warning);
        if(settingsLoadError!=null)Report("Saved settings could not be loaded. Restore settings.json or move it aside before saving: "+settingsLoadError);
        if(historyLoadError!=null)Report("Saved history could not be loaded. Monitoring paused to protect your data: "+historyLoadError);
    }
    void ShowSetup(object sender, RoutedEventArgs args)
    {
        nav.Loaded -= ShowSetup;
        if (!ReferenceEquals(nav.SelectedItem, history)) nav.SelectedItem = nav.SettingsItem;
    }
    void Show(){AppWindow.Show();Activate();}
    void Select(object item,string p){if(page!=p||nav.SelectedItem!=item){nav.SelectedItem=item;if(page!=p){page=p;Render();}}Show();}
    public void OpenOverview()=>Select(overview,"overview"); public void OpenHistory()=>Select(history,"history"); void OpenSettings()=>Select(nav.SettingsItem,"settings");
    void ApplyTheme()
    {
        nav.RequestedTheme = cfg.Theme switch { "Light" => ElementTheme.Light, "Dark" => ElementTheme.Dark, _ => ElementTheme.Default };
        AppWindow.TitleBar.PreferredTheme = cfg.Theme switch {
            "Light" => TitleBarTheme.Light, "Dark" => TitleBarTheme.Dark, _ => TitleBarTheme.UseDefaultAppMode
        };
    }
    [System.Runtime.InteropServices.DllImport("user32.dll")]
    static extern uint GetDpiForWindow(nint hwnd);

    static TextBlock Text(string value, string style = "BodyTextBlockStyle") =>
        new() { Text = value, Style = Resource(style), TextWrapping = TextWrapping.Wrap };

    static TextBlock Heading(string title, bool pageTitle = false)
    {
        var heading = Text(title, pageTitle ? "TitleTextBlockStyle" : "SubtitleTextBlockStyle");
        AutomationProperties.SetHeadingLevel(heading, pageTitle
            ? Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level1
            : Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level2);
        return heading;
    }

    static Style Resource(string key) => (Style)Application.Current.Resources[key];
    static TextBlock Secondary(string value) => new() { Text = value, Style = Resource("SecondaryText") };
    static HyperlinkButton Link(string title, string target) => new()
    {
        Content = new TextBlock { Text = title, TextWrapping = TextWrapping.Wrap },
        NavigateUri = new Uri(target), HorizontalAlignment = HorizontalAlignment.Left,
        Padding = new Thickness(0, 6, 0, 6)
    };

    static Button Btn(string title, Action click, bool accent = false)
    {
        var button = new Button { Content = new TextBlock { Text = title, TextWrapping = TextWrapping.Wrap },
            HorizontalAlignment = HorizontalAlignment.Left, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(button, title);
        if (accent) button.Style = Resource("AccentButtonStyle");
        button.Click += (_, _) => click();
        return button;
    }

    static StackPanel Stack(params UIElement[] elements)
    {
        var panel = new StackPanel { Spacing = 12 };
        foreach (var element in elements) panel.Children.Add(element);
        return panel;
    }

    static Border Card(UIElement content) => new() { Style = Resource("OverheadCard"), Child = content };

    // Segoe Fluent Icons, using the system icon font and theme foreground.
    const string Pin = "\uE81D", Radar = "\uEB44", Plane = "\uE709", Bell = "\uEA8F",
        Pause = "\uE769", Play = "\uE768", Palette = "\uE790", Globe = "\uE774";

    static Grid WithIcon(string glyph, FrameworkElement content)
    {
        var grid = new Grid { ColumnSpacing = 16, VerticalAlignment = VerticalAlignment.Center };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition());
        var icon = new FontIcon { Glyph = glyph, FontSize = 20, IsTextScaleFactorEnabled = false,
            Width = 24, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetAccessibilityView(icon, Microsoft.UI.Xaml.Automation.Peers.AccessibilityView.Raw);
        grid.Children.Add(icon);
        Grid.SetColumn(content, 1);
        grid.Children.Add(content);
        return grid;
    }

    static Grid Columns(FrameworkElement left, FrameworkElement right) => Row(left, right, true);

    static Grid Row(FrameworkElement description, FrameworkElement action, bool equal = false)
    {
        var grid = new Grid { ColumnSpacing = 16 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = equal ? new GridLength(1, GridUnitType.Star) : GridLength.Auto });
        grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        grid.Children.Add(description);
        grid.Children.Add(action);
        Grid.SetColumn(action, 1);
        void Reflow()
        {
            bool narrow = WindowLayout.StackRow(grid.ActualWidth, equal, TextSettings.TextScaleFactor);
            Grid.SetColumnSpan(description, narrow ? 2 : 1);
            Grid.SetColumnSpan(action, narrow ? 2 : 1);
            Grid.SetColumn(action, narrow ? 0 : 1);
            Grid.SetRow(action, narrow ? 1 : 0);
            grid.RowSpacing = narrow ? 10 : 0;
        }
        grid.SizeChanged += (_, _) => Reflow();
        return grid;
    }

    static readonly Windows.UI.ViewManagement.UISettings TextSettings = new();

    static StackPanel Label(string title, params UIElement[] details)
    {
        var panel = new StackPanel { Spacing = 4, VerticalAlignment = VerticalAlignment.Center };
        panel.Children.Add(Text(title, "BodyStrongTextBlockStyle"));
        foreach (var item in details) panel.Children.Add(item);
        return panel;
    }

    static Expander Expand(string title, TextBlock summary, UIElement content, string symbol, bool open = false)
    {
        var header = WithIcon(symbol, Label(title, summary));
        header.Margin = new Thickness(0, 9, 0, 9);
        var expander = new Expander
        {
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            Header = header, Content = content, IsExpanded = open
        };
        AutomationProperties.SetName(expander, title);
        return expander;
    }
    void Add(UIElement e)=>body.Children.Add(e);
    void Section(string title)
    {
        var heading = Heading(title);
        heading.Margin = new Thickness(0, 8, 0, 0);
        Add(heading);
    }
    void Render(){
        pageLifetime.Cancel();pageLifetime.Dispose();pageLifetime=new CancellationTokenSource();
        body.Children.Clear();
        detection = null;
        radiusInput = null;
        monitoring = null;
        // Each render owns new controls; never reparent controls from an old visual tree.
        info=new InfoBar{IsOpen=false,IsClosable=true};
        status = Secondary("");
        latestTitle = Text("", "SubtitleTextBlockStyle");
        latest = Secondary("");
        latestTime = Secondary("");
        flightList = new StackPanel { Spacing = 6 };
        var heading = Heading(page switch { "settings" => "Settings", "history" => "Flight history", _ => "Overview" }, true);
        if (page == "history")
        {
            clearHistory = Btn("Clear history", ClearHistory);
            Add(Row(heading, clearHistory));
        }
        else Add(heading);
        Add(info);
        if(page=="settings")Settings();else if(page=="history")History();else Overview();
    }
    void Report(string message, InfoBarSeverity severity = InfoBarSeverity.Error)
    {
        info.Message = message;
        info.Severity = severity;
        info.IsOpen = true;
        info.StartBringIntoView();
    }
    string AreaText() => $"{cfg.Radius:g} mi radius · {cfg.MinAlt:N0}–{cfg.MaxAlt:N0} ft" +
        (cfg.AGL ? " above site (estimated)" : "");

    string LocationText() => !cfg.Configured ? "Choose a location" :
        string.IsNullOrWhiteSpace(cfg.LocationLabel) ? $"{cfg.Lat:F4}, {cfg.Lon:F4}" : cfg.LocationLabel;

    void ShowLatest()
    {
        var flight = flights.MaxBy(f => f.LocalTime() ?? DateTimeOffset.MinValue);
        latestTitle.Text = flight?.Title ?? "No flights detected yet";
        latest.Text = flight?.SummaryText() ?? "";
        latest.Visibility = flight is null ? Visibility.Collapsed : Visibility.Visible;
        latestTime.Text = flight?.LocalTimeText() ?? "";
        latestTime.Visibility = latest.Visibility;
    }

    void Overview()
    {
        SetStatus(engineStatus);
        var title = !cfg.Configured ? "Set up monitoring" : cfg.Enabled ? "Monitoring on" : "Monitoring paused";
        var action = !cfg.Configured ? "Set monitoring location" : cfg.Enabled ? "Pause monitoring" : "Resume monitoring";
        var monitor = Btn(action, () => { if (cfg.Configured) ToggleMonitoring(); else OpenSettings(); }, true);
        var state = Stack(Text(title, "SubtitleTextBlockStyle"));
        state.Spacing = 4;
        if (cfg.Configured && cfg.Enabled) state.Children.Add(status);
        if (!cfg.Notifications) state.Children.Add(Secondary("Flight notifications are off."));
        var icon = !cfg.Configured ? Pin : cfg.Enabled ? Radar : Pause;
        Add(Card(Row(WithIcon(icon, state), monitor)));
        if (!NotificationReady) Add(Card(Text("Windows notifications unavailable. " + NotificationError)));
        if (cfg.Configured)
        {
            var edit = Btn("Change area", OpenDetection);
            AutomationProperties.SetName(edit, "Change detection settings");
            Add(Card(Row(WithIcon(Pin, Label("Detection area", Text(LocationText()), Secondary(AreaText()))), edit)));
        }
        Section("Latest flight");
        ShowLatest();
        var details = Stack(latestTitle, latest, latestTime);
        details.Spacing = 6;
        Add(Card(Row(WithIcon(Plane, details), Btn("View flight history", OpenHistory))));
    }

    void OpenDetection()
    {
        OpenSettings();
        if (detection is null || radiusInput is not { } target) return;
        void FocusRadius(object sender, RoutedEventArgs args)
        {
            target.Loaded -= FocusRadius;
            DispatcherQueue.TryEnqueue(Microsoft.UI.Dispatching.DispatcherQueuePriority.Low, () =>
            {
                if (target != radiusInput || detection?.IsExpanded != true) return;
                target.Focus(FocusState.Programmatic);
                target.StartBringIntoView();
            });
        }
        target.Loaded += FocusRadius;
        detection.IsExpanded = true;
    }

    void History()
    {
        Add(flightList);
        RefreshFlights();
    }

    async void ClearHistory()
    {
        var dialog = new ContentDialog
        {
            Title = "Clear flight history?", Content = "This removes all saved flights. You can't undo this.",
            PrimaryButtonText = "Clear", CloseButtonText = "Cancel",
            DefaultButton = ContentDialogButton.Close, XamlRoot = nav.XamlRoot, RequestedTheme = nav.RequestedTheme
        };
        if (await dialog.ShowAsync() != ContentDialogResult.Primary) return;
        try
        {
            if (initializing) { Report("History is still loading.", InfoBarSeverity.Warning); return; }
            if (historyLoadError != null) { Report("Restore the damaged history file before clearing history."); return; }
            var next = historyState.Clear();
            Storage.Save(HistoryFile, next);
            historyState = next;
            RefreshFlights();
            foreach (var name in new[] { "history-v2.json", "history.json" })
                File.Delete(Path.Combine(Storage.Dir, name));
        }
        catch (Exception ex) { Report(ex.Message); }
    }

    string? pendingDeparture;
    void RefreshFlights()
    {
        clearHistory.IsEnabled = flights.Count > 0;
        var open = flightList.Children.OfType<Expander>().Where(item => item.IsExpanded)
            .Select(item => item.Tag).ToHashSet();
        flightList.Children.Clear();
        if (flights.Count == 0) { flightList.Children.Add(Card(Secondary("No flights detected yet."))); return; }
        var records = flights.Select(f => (Flight: f, Time: f.LocalTime())).OrderByDescending(item => item.Time);
        foreach (var day in records.GroupBy(item => item.Time?.Date))
        {
            var heading = Heading(day.Key?.ToString("D") ?? "Unknown date");
            heading.Margin = new Thickness(0, 10, 0, 4);
            flightList.Children.Add(heading);
            foreach (var (flight, time) in day)
            {
                var timestamp = Secondary(time?.ToString("t") ?? flight.Time);
                timestamp.VerticalAlignment = VerticalAlignment.Center;
                var header = Row(Label(flight.Title, Secondary(flight.Position)), timestamp);
                header.Margin = new Thickness(0, 10, 8, 10);
                var entry = new Expander
                {
                    HorizontalAlignment = HorizontalAlignment.Stretch, HorizontalContentAlignment = HorizontalAlignment.Stretch,
                    Header = header, Tag = flight.EncounterId
                };
                AutomationProperties.SetName(entry, $"{flight.Title}, {flight.LocalTimeText()}, {flight.Position}");
                entry.Expanding += (_, _) => entry.Content ??= FlightDetails(flight);
                entry.IsExpanded = flight.EncounterId is not null && open.Contains(flight.EncounterId);
                flightList.Children.Add(entry);
            }
        }
    }

    FrameworkElement FlightDetails(Flight f)
    {
        var copied = Secondary("Copied to clipboard");
        copied.Visibility = Visibility.Collapsed;
        AutomationProperties.SetLiveSetting(copied, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        var copy = Btn("Copy details", () =>
        {
            copied.Visibility = Visibility.Collapsed;
            try
            {
                var data = new Windows.ApplicationModel.DataTransfer.DataPackage();
                data.SetText(f.HistoryDetails());
                Windows.ApplicationModel.DataTransfer.Clipboard.SetContent(data);
                copied.Visibility = Visibility.Visible;
                Microsoft.UI.Xaml.Automation.Peers.FrameworkElementAutomationPeer.FromElement(copied)
                    ?.RaiseAutomationEvent(Microsoft.UI.Xaml.Automation.Peers.AutomationEvents.LiveRegionChanged);
            }
            catch (Exception ex) { Report("Could not copy flight details. " + ex.Message); }
        });
        var details = Stack(Text(f.Aircraft, "BodyStrongTextBlockStyle"));
        details.Spacing = 4;
        if (f.IdentityText() is { } identity) details.Children.Add(Secondary(identity));
        details.Children.Add(Text(f.ItineraryText()));
        if (f.DepartureCredit() is { } credit) details.Children.Add(Secondary(credit));
        if (f.ReferenceText() is { } reference) details.Children.Add(Secondary(reference));
        foreach (var line in details.Children.OfType<TextBlock>()) line.IsTextSelectionEnabled = true;
        UIElement actions = cfg.LookupDepartures && f.CanCheckDeparture(DateTimeOffset.UtcNow)
            ? Row(copy, Btn("Check departure with FlyItalyADSB", () => CheckDeparture(f))) : copy;
        return Stack(details, actions, copied);
    }

    void CheckDeparture(Flight f)
    {
        if (pendingDeparture is not null) { Report("A departure lookup is in progress.", InfoBarSeverity.Informational); return; }
        try
        {
            if (engine is null || engine.HasExited) { Report("Resume monitoring to check this departure.", InfoBarSeverity.Warning); return; }
            engine.StandardInput.WriteLine(JsonSerializer.Serialize(new { Lookup = new {
                f.EncounterId, f.AircraftId, f.Time, Callsign = f.ObservedCallsign(), f.Registration
            }}));
            pendingDeparture = f.EncounterId;
            Report("Checking the recorded flight leg...", InfoBarSeverity.Informational);
        }
        catch (Exception ex) { Report("Could not request the departure: " + ex.Message); }
    }

    void ReceiveDeparture(EngineMessage message)
    {
        var id = pendingDeparture;
        if (id is null || message.Event?.EncounterId != id) return;
        pendingDeparture = null;
        if (message.Event.ReportedOrigin is not { } report)
        {
            if (page == "history") Report(message.Status ?? "Departure unavailable.", InfoBarSeverity.Informational);
            return;
        }
        var next = historyState.WithDeparture(id, report);
        if (next == historyState) return;
        try { Storage.Save(HistoryFile, next); }
        catch (Exception ex) { Report("Could not save departure: " + ex.Message); return; }
        historyState = next;
        if (page == "history")
        {
            RefreshFlights();
            var departure = flights.First(f => f.EncounterId == id).DepartureText();
            Report(departure ?? "Departure evidence conflicts. Airport withheld.", InfoBarSeverity.Informational);
        }
        else if (page == "overview") Render();
    }
    bool Commit(Config next, bool restart)
    {
        if (settingsLoadError != null)
        {
            Report("Restore or move the damaged settings.json file, then restart Overhead.");
            return false;
        }
        if (next.Validate() is string error) { Report(error); return false; }
        var startupChanged = cfg.Startup != next.Startup;
        try
        {
            if (startupChanged) Storage.Startup(next.Startup);
            SettingsFile.Save(next);
        }
        catch (Exception ex)
        {
            if (startupChanged)
            {
                try { Storage.Startup(cfg.Startup); }
                catch (Exception rollback) { Report($"Check Windows startup apps. {rollback.Message}"); return false; }
            }
            Report(ex.Message);
            return false;
        }
        cfg = next;
        info.IsOpen = false;
        ApplyTheme();
        tray?.Refresh();
        if (restart) RestartEngine();
        if (page == "overview") Render();
        return true;
    }
    void ToggleMonitoring()
    {
        if (!cfg.Configured) { OpenSettings(); return; }
        // A tray action must leave pending edits and expanded sections intact.
        if (Commit(cfg with { Enabled = !cfg.Enabled }, true) && monitoring != null)
            monitoring.IsOn = cfg.Enabled;
    }
    void Launch(string target)
    {
        try { Process.Start(new ProcessStartInfo(target) { UseShellExecute = true }); }
        catch (Exception ex) { Report("Could not open the requested item. " + ex.Message); }
    }
    void SetStatus(string value)
    {
        engineStatus = value;
        status.Text = cfg.MonitoringStatus(value);
        ToolTipService.SetToolTip(status, status.Text == value ? null : value);
    }
    void StopEngine(){pendingDeparture=null;generation++;retryTimer?.Stop();retryTimer=null;if(engine!=null){try{if(!engine.HasExited){engine.StandardInput.Close();if(!engine.WaitForExit(300)){engine.Kill(true);engine.WaitForExit(1000);}}}catch(Exception ex){SetStatus("Could not stop monitoring: "+ex.Message);}engine.Dispose();engine=null;}}
    ProcessStartInfo EngineStart(string args="")=>new(Path.Combine(AppContext.BaseDirectory,"Overhead.Engine.exe"),args){UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true,RedirectStandardInput=true,StandardOutputEncoding=Encoding.UTF8,StandardErrorEncoding=Encoding.UTF8};
    async Task MigrateHistoryAsync(){
        if(historyLoadError!=null||File.Exists(Path.Combine(Storage.Dir,HistoryFile)))return;
        try{
            List<Flight> imported;
            if(File.Exists(Path.Combine(Storage.Dir,"history-v2.json"))) imported=Storage.Load("history-v2.json",new List<Flight>());
            else if(File.Exists(Path.Combine(Storage.Dir,"history.json"))){
                using var p=Process.Start(EngineStart("--history"));if(p==null)throw new InvalidOperationException("Could not start history importer.");
                using var timeout=new CancellationTokenSource(TimeSpan.FromSeconds(10));
                try{var output=p.StandardOutput.ReadToEndAsync(timeout.Token);var stderr=p.StandardError.ReadToEndAsync(timeout.Token);await p.WaitForExitAsync(timeout.Token);await stderr;if(p.ExitCode!=0)throw new InvalidOperationException("History importer failed.");imported=(await output).Split('\n',StringSplitOptions.RemoveEmptyEntries).Select(line=>JsonSerializer.Deserialize<EngineMessage>(line)?.Event).OfType<Flight>().ToList();}
                catch{try{if(!p.HasExited)p.Kill(true);}catch{}throw;}
            }else imported=new();
            if(quitting)return;var next=HistoryState.Import(imported);Storage.Save(HistoryFile,next);historyState=next;
        }catch(Exception ex){historyLoadError=ex.Message;Report("Could not import previous history: "+ex.Message);}
    }
    void RestartEngine(bool automatic=false){
        if(initializing)return;StopEngine();if(!automatic)retryCount=0;fatalEngine=false;
        if(settingsLoadError!=null||historyLoadError!=null){SetStatus("Monitoring paused: saved data requires attention.");return;}
        if(!cfg.Configured){SetStatus("Choose a monitoring location in Settings.");return;}
        if(!cfg.Enabled||quitting){SetStatus("Monitoring paused.");return;}
        SetStatus("Connecting to "+cfg.Provider+"…");int g=generation;
        try{var p=new Process{StartInfo=EngineStart(),EnableRaisingEvents=true};
            p.OutputDataReceived+=(_,a)=>{if(a.Data!=null){try{var msg=JsonSerializer.Deserialize<EngineMessage>(a.Data);if(msg!=null)DispatcherQueue.TryEnqueue(()=>{if(g==generation)Receive(msg);});}catch(JsonException ex){DispatcherQueue.TryEnqueue(()=>{if(g==generation)SetStatus("Invalid engine message: "+ex.Message);});}}};
            p.ErrorDataReceived+=(_,a)=>{if(!string.IsNullOrWhiteSpace(a.Data))DispatcherQueue.TryEnqueue(()=>{if(g==generation)SetStatus("Engine: "+a.Data);});};
            p.Exited+=(_,_)=>DispatcherQueue.TryEnqueue(()=>{if(g==generation&&!quitting)ScheduleRetry(g);});
            p.Start();engine=p;p.StandardInput.AutoFlush=true;p.BeginOutputReadLine();p.BeginErrorReadLine();
        }catch(Exception ex){SetStatus("Unable to start monitoring: "+ex.Message);ScheduleRetry(g);}
    }
    void ScheduleRetry(int g){if(fatalEngine||quitting||!cfg.Enabled)return;retryTimer?.Stop();retryCount=Math.Min(retryCount+1,6);var seconds=Math.Min(60,1<<retryCount);SetStatus($"Monitoring engine stopped. Reconnecting in {seconds} seconds.");retryTimer=DispatcherQueue.CreateTimer();retryTimer.Interval=TimeSpan.FromSeconds(seconds);retryTimer.IsRepeating=false;retryTimer.Tick+=(_,_)=>{if(g==generation&&!quitting&&!fatalEngine)RestartEngine(true);};retryTimer.Start();}
    void Ack(string id){try{if(engine!=null&&!engine.HasExited)engine.StandardInput.WriteLine(JsonSerializer.Serialize(new{Ack=id}));}catch(Exception ex){SetStatus("Could not acknowledge alert; engine will retry: "+ex.Message);}}
    void Receive(EngineMessage m){
        if (m.Kind == "departure") { ReceiveDeparture(m); return; }
        if(m.Kind=="fatal"){fatalEngine=true;retryTimer?.Stop();SetStatus(m.Status??"Monitoring requires attention.");return;}
        if(m.Kind=="status"&&m.Status!=null){SetStatus(m.Status);if(m.Status.StartsWith(cfg.Provider+" | ",StringComparison.Ordinal))retryCount=0;return;}
        if(m.Kind!="event"||!HistoryState.Valid(m.Event)){SetStatus("Invalid aircraft message ignored.");return;}
        var f=m.Event!;var id=f.EncounterId!;
        if(historyState.Contains(id)){Ack(id);return;}
        var next=historyState.Record(f);
        try{Storage.Save(HistoryFile,next);}catch(Exception ex){SetStatus("History save failed; alert will be retried: "+ex.Message);Report("History save failed: "+ex.Message);return;}
        historyState=next;Ack(id);
        if(page=="history")RefreshFlights();if(page=="overview")ShowLatest();
        if (cfg.Notifications && cfg.Enabled) Notify(f, false);
    }
    void Notify(Flight f, bool test)
    {
        if (!NotificationReady) { Report("Windows notifications unavailable: " + NotificationError); return; }
        try
        {
            var builder = new AppNotificationBuilder().AddArgument("action", "history")
                .AddText(test ? "Test · " + f.Title : f.Title);
            if ((test ? f.Route : f.DepartureText()) is { } departure) builder.AddText(departure);
            builder.AddText(f.Aircraft + " · " + f.Position)
                .AddButton(new AppNotificationButton("View flight history").AddArgument("action", "history"));
            var notification = builder.BuildNotification();
            var now = DateTimeOffset.UtcNow;
            var plan = test ? new AlertPlan(now.AddMinutes(1), false) : alerts.Plan(f, now, Environment.TickCount64);
            if (plan is not { } delivery) return;
            notification.Expiration = delivery.Expiration;
            notification.SuppressDisplay = delivery.Silent;
            AppNotificationManager.Default.Show(notification);
            if (test) Report("Test sent. Windows controls whether a banner appears.", InfoBarSeverity.Success);
        }
        catch (Exception ex) { Report("Notification failed: " + ex.Message); }
    }
    public void Quit(){if(quitting)return;quitting=true;pageLifetime.Cancel();StopEngine();tray?.Dispose();try{if(NotificationReady)AppNotificationManager.Default.Unregister();}catch{}Close();Application.Current.Exit();}
}
