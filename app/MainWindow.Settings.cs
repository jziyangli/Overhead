using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;

namespace Overhead;

public sealed partial class MainWindow
{
    Expander? detection;
    void Settings()
    {
        Section("Detection");
        Add(LocationCard());
        detection = DetectionCard();
        Add(detection);
        Add(ProviderCard());

        Section("Notifications");
        var notifications = Toggle("Flight notifications", cfg.Notifications,
            value => Commit(cfg with { Notifications = value }, false));
        var test = Btn("Send test", () => Notify(new Flight("Alaska Airlines AS123", "SEA → LAX (example)",
            "Boeing 737-900 · N123XX", "1.2 mi · 7,500 ft · 280 kt", "", ""), true));
        Add(Card(Stack(
            Row(WithIcon(Symbol.Message, Text("Flight notifications")), notifications),
            Row(Link("Windows notification settings", "ms-settings:notifications"), test))));

        Section("General");
        var monitoring = Toggle("Monitoring", cfg.Enabled, value => Commit(cfg with { Enabled = value }, true));
        var startup = Toggle("Start at sign-in", Storage.IsInstalled && cfg.Startup, value => Commit(cfg with { Startup = value }, false));
        startup.IsEnabled = Storage.IsInstalled;
        var theme = Combo("", cfg.Theme, "System", "Light", "Dark");
        theme.MinWidth = 120;
        AutomationProperties.SetName(theme, "App theme");
        theme.SelectionChanged += (_, _) =>
        {
            if (theme.SelectedItem is string value && value != cfg.Theme && !Commit(cfg with { Theme = value }, false))
                theme.SelectedItem = cfg.Theme;
        };
        Add(Card(Stack(
            Row(WithIcon(Symbol.View, Text("Monitoring")), monitoring),
            Row(WithIcon(Symbol.Play, Label("Start at sign-in", Secondary(Storage.IsInstalled
                ? "Opens in the system tray." : "Available after installation."))), startup),
            Row(WithIcon(Symbol.FontColor, Text("App theme")), theme),
            Link("Windows startup apps", "ms-settings:startupapps"))));

        Section("About");
        var version = typeof(App).Assembly.GetName().Version?.ToString(3);
        Add(Card(Row(Label($"Overhead {version}", Secondary("For personal use only. Unsuitable for navigation.")),
            Btn("Open data folder", () => { Directory.CreateDirectory(Storage.Dir); Launch(Storage.Dir); }))));
    }

    Expander DetectionCard()
    {
        var summary = Secondary(AreaText());
        var radius = Num("Radius (miles)", cfg.Radius, .1, 50, .1);
        var min = Num("Minimum altitude (ft)", cfg.MinAlt, -1500, 100000, 500);
        var max = Num("Maximum altitude (ft)", cfg.MaxAlt, -1500, 100000, 500);
        var elevation = Num("Site elevation (ft)", cfg.Elevation, -1500, 30000, 100);
        const string above = "Estimated above site";
        var basis = Combo("Altitude reference", cfg.AGL ? above : "Reported altitude", "Reported altitude", above);
        var site = Stack(elevation, Secondary("Subtracts site elevation from reported altitude. Terrain may vary."));
        void ShowElevation() => site.Visibility = (string?)basis.SelectedItem == above ? Visibility.Visible : Visibility.Collapsed;
        basis.SelectionChanged += (_, _) => ShowElevation();
        ShowElevation();
        var unknown = new CheckBox { Content = "Include aircraft with unknown altitude", IsChecked = cfg.IncludeUnknown };
        var feedback = new InfoBar { Severity = InfoBarSeverity.Success, Message = "Detection area saved." };
        var apply = Btn("Apply detection area", () =>
        {
            feedback.IsOpen = false;
            var aboveSite = (string?)basis.SelectedItem == above;
            if (Commit(cfg with {
                Radius = radius.Value, MinAlt = min.Value, MaxAlt = max.Value, AGL = aboveSite,
                Elevation = aboveSite ? elevation.Value : cfg.Elevation, IncludeUnknown = unknown.IsChecked == true
            }, true))
            {
                summary.Text = AreaText();
                feedback.IsOpen = true;
            }
        }, true);
        return Expand("Detection area", summary,
            Stack(Columns(radius, basis), Columns(min, max), site, unknown, apply, feedback), Symbol.Find);
    }

    FrameworkElement ProviderCard()
    {
        var summary = Secondary(cfg.ProviderSummary());
        var provider = Combo("Aircraft provider", cfg.Provider, "adsb.lol", "adsb.fi", "flyitalyadsb.com", "airplanes.live");
        var key = new PasswordBox { Password = cfg.APIKey };
        var feeder = new CheckBox { Content = "I have an ADSB.lol feeder key", IsChecked = cfg.FeederKey };
        var interval = Num("Target interval (seconds)", cfg.Interval, 10, 600, 5);
        var cooldown = Num("Time away before another alert (min)", cfg.Reentry, 1, 120);
        var quota = Secondary("");
        var attribution = new HyperlinkButton();
        var adaptive = new CheckBox { Content = "Check more often as aircraft approach", IsChecked = cfg.Adaptive };
        var estimates = new CheckBox { Content = "Include estimated crossings", IsChecked = cfg.EstimatedCrossings };
        var departures = new CheckBox { Content = "Look up departures with FlyItalyADSB", IsChecked = cfg.LookupDepartures };
        var historyKey = new PasswordBox { Header = "FlyItalyADSB history key", Password = cfg.HistoryKey };
        var history = Stack(historyKey, Secondary("Sends the aircraft ID and date when the departure is unknown."),
            Link("FlyItalyADSB tracks (CC BY-SA 4.0)", "https://flyitalyadsb.com/data/api/docs/history/"));

        void UpdateOptions()
        {
            var selected = (string?)provider.SelectedItem;
            var italy = selected == "flyitalyadsb.com";
            key.Header = italy ? "FlyItalyADSB API key" : "API key (optional)";
            key.Visibility = italy || selected == "adsb.lol" ? Visibility.Visible : Visibility.Collapsed;
            feeder.Visibility = selected == "adsb.lol" && !string.IsNullOrWhiteSpace(key.Password)
                ? Visibility.Visible : Visibility.Collapsed;
            history.Visibility = departures.IsChecked == true ? Visibility.Visible : Visibility.Collapsed;
            historyKey.Visibility = italy ? Visibility.Collapsed : Visibility.Visible;
            attribution.NavigateUri = new Uri(selected switch {
                "adsb.fi" => "https://adsb.fi/", "flyitalyadsb.com" => "https://flyitalyadsb.com/data/api/",
                "airplanes.live" => "https://airplanes.live/api-docs/", _ => "https://www.adsb.lol/docs/open-data/api"
            });
            attribution.Content = selected == "adsb.fi" ? "Aircraft positions provided by adsb.fi (personal use only)" : "Provider terms";
            quota.Text = Config.PollingSummary(selected, key.Password, feeder.IsChecked == true, interval.Value);
        }

        provider.SelectionChanged += (_, _) =>
        {
            var original = (string?)provider.SelectedItem == cfg.Provider;
            key.Password = original ? cfg.APIKey : "";
            feeder.IsChecked = original && cfg.FeederKey;
            UpdateOptions();
        };
        key.PasswordChanged += (_, _) => UpdateOptions();
        feeder.Click += (_, _) => UpdateOptions();
        departures.Click += (_, _) => UpdateOptions();
        interval.ValueChanged += (_, _) => UpdateOptions();
        UpdateOptions();
        var feedback = new InfoBar { Severity = InfoBarSeverity.Success, Message = "Data settings saved." };
        var apply = Btn("Apply data settings", () =>
        {
            feedback.IsOpen = false;
            if (!double.IsFinite(interval.Value) || !double.IsFinite(cooldown.Value) ||
                interval.Value != Math.Truncate(interval.Value) || cooldown.Value != Math.Truncate(cooldown.Value))
            {
                Report("Enter whole numbers for the interval and time away.");
                return;
            }
            if (provider.SelectedItem is not string selected) return;
            var lookup = departures.IsChecked == true;
            if (Commit(cfg with {
                Provider = selected, LookupDepartures = lookup,
                HistoryKey = lookup && selected != "flyitalyadsb.com" ? historyKey.Password.Trim() : "",
                APIKey = key.Visibility == Visibility.Visible ? key.Password.Trim() : "",
                FeederKey = feeder.Visibility == Visibility.Visible && feeder.IsChecked == true,
                Interval = (int)interval.Value, Reentry = (int)cooldown.Value,
                Adaptive = adaptive.IsChecked == true, EstimatedCrossings = estimates.IsChecked == true
            }, true))
            {
                summary.Text = cfg.ProviderSummary();
                feedback.IsOpen = true;
            }
        }, true);
        var controls = Stack(provider, key, feeder, Columns(interval, cooldown), quota, adaptive, estimates,
            departures, history, Secondary("Your provider receives the location. ADSBDB receives callsigns and aircraft IDs."),
            attribution, apply, feedback);
        return Expand("Aircraft data", summary, controls, Symbol.World);
    }

    static NumberBox Num(string label,double value,double min,double max,double step=1)=>new(){Header=label,Value=value,Minimum=min,Maximum=max,SmallChange=step,LargeChange=step*5,SpinButtonPlacementMode=NumberBoxSpinButtonPlacementMode.Compact,MinWidth=0,ValidationMode=NumberBoxValidationMode.InvalidInputOverwritten};
    static ComboBox Combo(string label,string selected,params string[] options){var c=new ComboBox{Header=label,MinWidth=0,HorizontalAlignment=HorizontalAlignment.Stretch};foreach(var s in options)c.Items.Add(s);c.SelectedItem=selected;return c;}
    ToggleSwitch Toggle(string label,bool value,Func<bool,bool> change){var t=new ToggleSwitch{IsOn=value};AutomationProperties.SetName(t,label);bool reverting=false;t.Toggled+=(_,_)=>{if(reverting)return;if(!change(t.IsOn)){reverting=true;t.IsOn=!t.IsOn;reverting=false;}};return t;}
    FrameworkElement LocationCard(){
        const string device="Use this PC’s location", search="Search by address", manual="Enter coordinates";
        var token=pageLifetime.Token;
        var saved=Secondary("");
        void UpdateSaved() => saved.Text = LocationText();
        UpdateSaved();
        var method=Combo("Location method",string.IsNullOrWhiteSpace(cfg.LocationSource)?(cfg.Configured?manual:device):cfg.LocationSource switch{"device"=>device,"address"=>search,_=>manual},device,search,manual);
        var lat=Num("Latitude",cfg.Configured?cfg.Lat:double.NaN,-90,90,.0001);
        var lon=Num("Longitude",cfg.Configured?cfg.Lon:double.NaN,-180,180,.0001);
        var address=new TextBox{Header="U.S. street address",PlaceholderText="Street address, city, state, ZIP",MaxLength=300};
        var results=new ComboBox{Header="Matching addresses",HorizontalAlignment=HorizontalAlignment.Stretch,MaxWidth=580,Visibility=Visibility.Collapsed};
        var progress=new ProgressRing{IsActive=false,Width=24,Height=24,HorizontalAlignment=HorizontalAlignment.Left};
        AutomationProperties.SetName(progress,"Looking up location");
        var progressText=Text("Looking up location…");
        var progressRow=new StackPanel{Orientation=Orientation.Horizontal,Spacing=8,Visibility=Visibility.Collapsed};
        progressRow.Children.Add(progress);progressRow.Children.Add(progressText);
        var preview=Text("");preview.Visibility=Visibility.Collapsed;
        var feedback=new InfoBar{IsOpen=false,IsClosable=true};
        LocationMatch? candidate=null;
        string candidateSource="";
        bool busy=false;
        void Message(string message,InfoBarSeverity severity=InfoBarSeverity.Informational){feedback.Message=message;feedback.Severity=severity;feedback.IsOpen=true;}
        void Preview(LocationMatch match,string source){candidate=match;candidateSource=source;lat.Value=match.Latitude;lon.Value=match.Longitude;
            preview.Text=$"{match.Latitude:F5}, {match.Longitude:F5}" + (match.AccuracyMeters is double accuracy ? $" · Accurate to about {accuracy:N0} m" : "");preview.Visibility=Visibility.Visible;}
        Button deviceButton=null!, searchButton=null!;
        var coordinates=Columns(lat,lon);
        var apply=Btn("Apply location",()=>{
            if(busy)return;
            if(!LocationLookup.Valid(lat.Value,lon.Value)){Message("Enter valid latitude and longitude.",InfoBarSeverity.Error);return;}
            bool matched=candidate!=null&&Math.Abs(candidate.Latitude-lat.Value)<1e-9&&Math.Abs(candidate.Longitude-lon.Value)<1e-9;
            var selected=(string?)method.SelectedItem;
            if(selected!=manual&&(!matched||candidateSource!=(selected==device?"device":"address"))){Message("Get a device location or select an address first, or choose Enter coordinates.",InfoBarSeverity.Warning);return;}
            string source=selected==manual?"manual":candidateSource;
            string label=selected==manual?"":candidate!.Label;
            // Save through the existing config path and restart monitoring only after an explicit Apply.
            if (!Commit(cfg with{Lat=lat.Value,Lon=lon.Value,Configured=true,LocationSource=source,LocationLabel=label},true)) return;
            UpdateSaved();
            Message("Location saved.",InfoBarSeverity.Success);
        },true);
        void UpdateApply() => apply.IsEnabled = !busy && ((string?)method.SelectedItem == manual || candidate != null);
        void SetBusy(bool value){busy=value;progress.IsActive=value;progressRow.Visibility=value?Visibility.Visible:Visibility.Collapsed;method.IsEnabled=!value;deviceButton.IsEnabled=!value;searchButton.IsEnabled=!value;address.IsEnabled=!value;results.IsEnabled=!value;lat.IsEnabled=!value&&(string?)method.SelectedItem==manual;lon.IsEnabled=lat.IsEnabled;UpdateApply();}
        deviceButton=Btn("Get current location",async()=>{
            if(busy)return;SetBusy(true);feedback.IsOpen=false;candidate=null;preview.Visibility=Visibility.Collapsed;
            try{var match=await LocationLookup.DeviceAsync();if(!token.IsCancellationRequested)Preview(match,"device");}
            catch(UnauthorizedAccessException ex){Message(ex.Message,InfoBarSeverity.Warning);}
            catch(Exception){Message("Windows could not determine your location. Check Location services, desktop app permission and your network, or enter an address.",InfoBarSeverity.Error);}
            finally{SetBusy(false);}
        });
        async Task FindAddressAsync(){
            if(busy)return;SetBusy(true);feedback.IsOpen=false;candidate=null;preview.Visibility=Visibility.Collapsed;results.Items.Clear();results.Visibility=Visibility.Collapsed;
            try{
                var matches=await LocationLookup.AddressAsync(address.Text,token);if(token.IsCancellationRequested)return;
                foreach(var match in matches)results.Items.Add(new ComboBoxItem{Content=Text(match.Label),Tag=match});
                if(matches.Count==0){Message("No matching address found. Check the street, city, state and ZIP code, or enter coordinates manually.",InfoBarSeverity.Warning);return;}
                results.Visibility=Visibility.Visible;
                if(matches.Count==1)results.SelectedIndex=0;
                else {preview.Text="Select the correct address from the results.";preview.Visibility=Visibility.Visible;}
            }
            catch(OperationCanceledException) when(token.IsCancellationRequested){}
            catch(ArgumentException ex){Message(ex.Message,InfoBarSeverity.Warning);}
            catch(Exception){Message("Address search is temporarily unavailable. Check your connection and try again, or enter coordinates manually.",InfoBarSeverity.Error);}
            finally{SetBusy(false);}
        }
        searchButton=Btn("Find address",async()=>await FindAddressAsync());
        address.KeyDown+=async(_,e)=>{if(e.Key==Windows.System.VirtualKey.Enter){e.Handled=true;await FindAddressAsync();}};
        results.SelectionChanged+=(_,_)=>{if(results.SelectedItem is ComboBoxItem item&&item.Tag is LocationMatch match)Preview(match,"address");UpdateApply();};
        address.TextChanged+=(_,_)=>{candidate=null;preview.Visibility=Visibility.Collapsed;results.Items.Clear();results.Visibility=Visibility.Collapsed;feedback.IsOpen=false;UpdateApply();};
        var devicePanel=Stack(Row(deviceButton, Link("Location settings", "ms-settings:privacy-location")));
        var addressPanel=Stack(address,searchButton,results,Secondary("Search sends your address to the U.S. Census Bureau. Results are approximate."));
        void UpdateMethod(){var selected=(string?)method.SelectedItem;devicePanel.Visibility=selected==device?Visibility.Visible:Visibility.Collapsed;addressPanel.Visibility=selected==search?Visibility.Visible:Visibility.Collapsed;coordinates.Visibility=selected==manual?Visibility.Visible:Visibility.Collapsed;lat.IsEnabled=lon.IsEnabled=selected==manual&&!busy;UpdateApply();}
        method.SelectionChanged+=(_,_)=>{candidate=null;preview.Visibility=Visibility.Collapsed;results.SelectedIndex=-1;feedback.IsOpen=false;if((string?)method.SelectedItem!=manual){lat.Value=cfg.Configured?cfg.Lat:double.NaN;lon.Value=cfg.Configured?cfg.Lon:double.NaN;}UpdateMethod();};
        UpdateMethod();
        var content = Stack(method, devicePanel, addressPanel, progressRow, feedback, preview, coordinates,
            Secondary("The saved location is shared with your aircraft provider. It stays fixed until you change it."), apply);
        return Expand("Monitoring location", saved, content, Symbol.MapPin, !cfg.Configured);
    }

}
