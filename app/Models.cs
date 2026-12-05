using System.Text.Json;
using Microsoft.Win32;
namespace Overhead;
public record Config
{
    public double Lat {get;set;} public double Lon {get;set;} public double Radius {get;set;}=2;
    public double MinAlt {get;set;} public double MaxAlt {get;set;}=40000; public double Elevation {get;set;}
    public bool Configured {get;set;} public bool AGL {get;set;} public bool IncludeUnknown {get;set;}
    public bool Enabled {get;set;}=true; public bool Startup {get;set;}=true;
    public bool Adaptive {get;set;}=true; public bool EstimatedCrossings {get;set;}=true; public bool FeederKey {get;set;}
    public int Interval {get;set;}=180; public int Reentry {get;set;}=5;
    public string Provider {get;set;}="adsb.lol"; public string APIKey {get;set;}="";
    public string? EncryptedAPIKey {get;set;}
    public bool LookupDepartures { get; set; }
    [System.Text.Json.Serialization.JsonIgnore]
    public string HistoryKey { get; set; } = "";
    public string? EncryptedHistoryKey { get; set; }
    public string Theme {get;set;}="System";
    public string LocationSource {get;set;}="";
    public string LocationLabel {get;set;}="";
    public bool Notifications {get;set;}=true;
    public static double EffectiveInterval(string? provider,string? key,bool feeder,double interval) => Math.Max(interval,provider=="adsb.lol"?(string.IsNullOrWhiteSpace(key)?180:feeder?15:90):10);
    public string ProviderSummary()
    {
        var seconds = EffectiveInterval(Provider, APIKey, FeederKey, Interval);
        return Adaptive ? $"{Provider} · Adaptive · {seconds:N0} s target" : $"{Provider} · Every {seconds:N0} s";
    }

    public string MonitoringStatus(string status)
    {
        const string cooldown = "Provider cooldown until ";
        if (status.StartsWith(cooldown, StringComparison.Ordinal) &&
            DateTimeOffset.TryParse(status[cooldown.Length..], out var resume))
            return $"{Provider} · Next check after {resume.ToLocalTime():g}";
        // Keep diagnostic messages intact when the format isn't recognized.
        var parts = status.Split(" | ");
        if (parts.Length != 5 || parts[0] != Provider || !parts[1].EndsWith(" qualifying aircraft", StringComparison.Ordinal)
            || !DateTimeOffset.TryParse(parts[3], out var time)) return status;
        return $"{Provider} · Last update {time.ToLocalTime():g}";
    }

    public static string PollingSummary(string? provider, string? key, bool feeder, double interval)
    {
        if (!double.IsFinite(interval) || interval < 10 || interval > 600) return "Choose 10 to 600 seconds.";
        var target = EffectiveInterval(provider, key, feeder, interval);
        var limit = provider switch {
            "adsb.lol" => string.IsNullOrWhiteSpace(key) ? "Limit 500/day" : feeder ? "Limit 7,200/day" : "Limit 1,000/day",
            "flyitalyadsb.com" => "Free limit 300,000/month",
            "adsb.fi" => "Limit 1/second",
            _ => "Check your provider’s limits"
        };
        var rate = target > interval ? $"Minimum {target:N0} s · " : "";
        return $"{rate}About {86400 / target:N0} requests/day · {limit}";
    }
    public string? Validate() {
        if (new[]{Lat,Lon,Radius,MinAlt,MaxAlt,Elevation}.Any(x=>!double.IsFinite(x))) return "Enter finite numbers.";
        if (Lat is < -90 or > 90 || Lon is < -180 or > 180) return "Latitude must be −90 to 90 and longitude −180 to 180.";
        if (Radius is < 0.1 or > 50) return "Radius must be 0.1–50 miles.";
        if (MinAlt < -1500 || MaxAlt > 100000 || MinAlt > MaxAlt) return "Enter an ordered altitude range between −1,500 and 100,000 ft.";
        if (Elevation is < -1500 or > 30000) return "Site elevation must be −1,500 to 30,000 ft.";
        if (Interval is < 10 or > 600 || Reentry is < 1 or > 120) return "Check the polling interval and re-entry cooldown.";
        if (APIKey is null || Theme is not ("System" or "Light" or "Dark")) return "Invalid saved appearance or API key setting.";
        if (Provider is not ("adsb.lol" or "airplanes.live" or "adsb.fi" or "flyitalyadsb.com")) return "Unknown provider.";
        if (Provider=="flyitalyadsb.com" && string.IsNullOrWhiteSpace(APIKey)) return "Enter a FlyItalyADSB API key.";
        if (LookupDepartures && Provider != "flyitalyadsb.com" && string.IsNullOrWhiteSpace(HistoryKey))
            return "Enter a FlyItalyADSB history key or turn off departure lookups.";

        return null;
    }
}
public record ReportedDeparture(string Airport, DateTimeOffset FirstSeen, DateTimeOffset LastSeen);

public record Flight(string Title,string Route,string Aircraft,string Position,string Full,string Time,string? AircraftId=null,string? EncounterId=null,string? InferredOrigin=null,
    string? Callsign=null, string? Registration=null, ReportedDeparture? ReportedOrigin=null, bool FromTrack=false)
{
    public string? DepartureText()
    {
        var inferred = AirportCode(InferredOrigin);
        if (ReportedOrigin is { } report)
        {
            var airport = AirportCode(report.Airport);
            if (airport is null || !DateTimeOffset.TryParse(Time, out var observed) ||
                observed <= report.FirstSeen || observed >= report.LastSeen ||
                (inferred is not null && airport != inferred)) return null;
            return $"Provider-reported departure: {airport}";
        }
        return inferred is null ? null : $"Inferred departure: {inferred}";
    }

    static string? AirportCode(string? value)
    {
        if (value is not { Length: >= 3 and <= 5 } || !value.All(char.IsAsciiLetterOrDigit) ||
            !value.Any(char.IsAsciiLetter)) return null;
        var code = value.ToUpperInvariant();
        return code is "ZZZZ" or "UNK" or "XXX" ? null : code;
    }

    public string ItineraryText() => (DepartureText() ?? "Departure unavailable") + " · Destination unavailable";
    public DateTimeOffset? LocalTime() => DateTimeOffset.TryParse(Time, out var observed) ? observed.ToLocalTime() : null;
    public string LocalTimeText() => LocalTime()?.ToString("g") ?? Time;

    public string SummaryText() => string.Join(Environment.NewLine,
        new[] { Aircraft, Position, DepartureText() }.Where(line => !string.IsNullOrWhiteSpace(line)));
    public string? ObservedCallsign()
    {
        if (Callsign is not null) return Callsign;
        // Older workers recorded the observed identity in the last line.
        const string prefix = "Callsign: ";
        var suffix = " · ICAO: " + AircraftId;
        if (string.IsNullOrWhiteSpace(Full)) return null;
        var line = Full.Split('\n')[^1].Trim();
        if (!line.StartsWith(prefix, StringComparison.Ordinal) ||
            !line.EndsWith(suffix, StringComparison.OrdinalIgnoreCase) ||
            line.Length <= prefix.Length + suffix.Length) return null;
        var value = line[prefix.Length..^suffix.Length];
        return value.Equals("unknown", StringComparison.OrdinalIgnoreCase) ? null : value;
    }

    public bool CanCheckDeparture(DateTimeOffset now)
    {
        if (ReportedOrigin is not null || string.IsNullOrEmpty(EncounterId) ||
            AircraftId is not { Length: 6 } || !AircraftId.All(char.IsAsciiHexDigit) ||
            (string.IsNullOrWhiteSpace(ObservedCallsign()) && string.IsNullOrWhiteSpace(Registration)) ||
            !DateTimeOffset.TryParse(Time, out var observed)) return false;
        var days = (now.UtcDateTime.Date - observed.UtcDateTime.Date).Days;
        return days is >= 1 and <= 7;
    }
    public string? IdentityText()
    {
        // Older workers embedded unqualified airport and city pairs in Full.
        // Rebuild the view from structured fields and retain its identity footer.
        var identity = Full.Split('\n').LastOrDefault()?.Trim();
        if (identity?.StartsWith("Callsign: ", StringComparison.Ordinal) == true) return identity;
        return string.IsNullOrWhiteSpace(AircraftId) ? null : $"Aircraft ID: {AircraftId}";
    }

    public string? DepartureCredit() => (ReportedOrigin is not null || FromTrack) && DepartureText() is not null
        ? "Departure data: FlyItalyADSB (CC BY-SA 4.0)" : null;

    public string? ReferenceText() => string.IsNullOrWhiteSpace(Route) || Route == "Route unavailable"
        ? null : "Unverified callsign reference: " + Route.Replace(" (route lookup)", "");

    public string HistoryDetails(bool includeSummary = true)
    {
        var details = new List<string>();
        if (includeSummary) details.Add(Title);
        details.Add(Aircraft);
        if (includeSummary) details.Add(Position);
        if (IdentityText() is { } identity) details.Add(identity);
        details.Add(ItineraryText());
        if (DepartureCredit() is { } credit) details.Add(credit);
        if (ReferenceText() is { } reference) details.Add(reference);
        return string.Join(Environment.NewLine, details);
    }
}
public record EngineMessage(string Kind,string? Status,Flight? Event);
public static class Storage
{
    public static string Dir=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData),"Overhead");
    public static T Load<T>(string name,T fallback) where T:class { var path=Path.Combine(Dir,name); if(!File.Exists(path))return fallback; return JsonSerializer.Deserialize<T>(File.ReadAllText(path)) ?? throw new InvalidDataException("Invalid saved data: "+name); }
    public static void Save<T>(string name,T data) { Directory.CreateDirectory(Dir); var p=Path.Combine(Dir,name); var tmp=p+"."+Guid.NewGuid().ToString("N")+".tmp"; try { using(var stream=new FileStream(tmp,FileMode.CreateNew,FileAccess.Write,FileShare.None)){JsonSerializer.Serialize(stream,data,new JsonSerializerOptions{WriteIndented=true});stream.Flush(true);} File.Move(tmp,p,true); } finally {try{File.Delete(tmp);}catch{}} }
    public static bool IsInstalled => string.Equals(Environment.ProcessPath,Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"Programs","Overhead","Overhead.exe"),StringComparison.OrdinalIgnoreCase);
    [System.Runtime.Versioning.SupportedOSPlatform("windows")]
    public static bool StartupRegistered(){using var k=Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run");return k?.GetValue("Overhead") is string value&&!string.IsNullOrWhiteSpace(value);}
    [System.Runtime.Versioning.SupportedOSPlatform("windows")]
    public static void Startup(bool on) { if(!IsInstalled)throw new InvalidOperationException("Install Overhead before changing startup registration.");using var k=Registry.CurrentUser.CreateSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run"); if(on) k.SetValue("Overhead",$"\"{Environment.ProcessPath}\" --background"); else k.DeleteValue("Overhead",false); }
}
