using System.Text.Json;
using Xunit;
namespace Overhead;
public class DomainTests
{
    static Flight Flight(string id, DateTimeOffset? time=null)=>new("Delta DL881","LAX → CVG","Boeing 737","1 mi · 7500 ft","details",(time??DateTimeOffset.UtcNow).ToString("O"),"abc123",id);
    [Fact] public void DefaultsAreValid()=>Assert.Null(new Config().Validate());
    [Fact] public void OverviewShowsOnlySupportedFlightDetails()
    {
        var f = Flight("example") with { Route = "SJC → PDX (route lookup)" };
        Assert.Equal(f.Aircraft + Environment.NewLine + f.Position, f.SummaryText());
        Assert.Contains("Inferred departure: KSEA", (f with { InferredOrigin = "KSEA" }).SummaryText());
        Assert.DoesNotContain("PDX", f.SummaryText());
        Assert.DoesNotContain(f.Title, f.HistoryDetails(includeSummary: false));
        Assert.DoesNotContain(f.Position, f.HistoryDetails(includeSummary: false));
        Assert.Contains(f.Title, f.HistoryDetails());
        Assert.Contains(f.Position, f.HistoryDetails());
        Assert.Contains("Unverified callsign reference", f.HistoryDetails(includeSummary: false));
    }

    [Fact] public void HistorySeparatesIdentityAndUnverifiedReferencesFromTheItinerary()
    {
        var flight = Flight("example") with { Full = "SEA → PDX\nCallsign: TEST · ICAO: abc123", Route = "SEA → PDX (route lookup)" };
        Assert.Equal("Callsign: TEST · ICAO: abc123", flight.IdentityText());
        Assert.Equal("Unverified callsign reference: SEA → PDX", flight.ReferenceText());
        Assert.DoesNotContain("PDX", flight.ItineraryText());
        Assert.Null(flight.DepartureCredit());
        var legacy = flight with { Full = "SEA → PDX", Route = "Route unavailable", AircraftId = "abc123" };
        Assert.Equal("Aircraft ID: abc123", legacy.IdentityText());
        Assert.Null(legacy.ReferenceText());
        Assert.DoesNotContain("PDX", legacy.HistoryDetails());
    }

    [Fact] public void HistoryUsesLocalDatesAndPreservesLegacyTimestamps()
    {
        var time = DateTimeOffset.Parse("2026-12-03T00:30:00+11:00");
        var flight = Flight("time", time);
        Assert.Equal(time.ToLocalTime().Date, flight.LocalTime()!.Value.Date);
        Assert.Equal(time.ToLocalTime().ToString("g"), flight.LocalTimeText());
        var legacy = flight with { Time = "missing" };
        Assert.Null(legacy.LocalTime());
        Assert.Equal("missing", legacy.LocalTimeText());
    }

    [Fact] public void OverviewShortensSuccessfulUpdatesAndPreservesErrors()
    {
        var cfg = new Config();
        const string timestamp = "2026-12-03T12:15:00-08:00";
        var local = DateTimeOffset.Parse(timestamp).ToLocalTime().ToString("g");
        Assert.Equal($"adsb.lol · Last update {local}",
            cfg.MonitoringStatus($"adsb.lol | 2 qualifying aircraft | 84 returned | {timestamp} | next check ~120s"));
        Assert.Equal($"adsb.lol · Next check after {local}", cfg.MonitoringStatus("Provider cooldown until " + timestamp));
        foreach (var message in new[] { "Provider cooldown until unknown", "Monitoring paused: check storage.",
            "adsb.lol | failure | 0 returned | " + timestamp + " | retrying", "Data unavailable: HTTP 429" })
            Assert.Equal(message, cfg.MonitoringStatus(message));
    }

    [Theory]
    [InlineData("", false, 180)]
    [InlineData("fixture", false, 90)]
    [InlineData("fixture", true, 15)]
    public void ProviderDisplayReflectsTheActualTarget(string key, bool feeder, int seconds)
    {
        var cfg = new Config { APIKey = key, FeederKey = feeder, Interval = 10 };
        Assert.Contains($"{seconds} s target", cfg.ProviderSummary());
        Assert.Contains($"Minimum {seconds} s", Config.PollingSummary(cfg.Provider, key, feeder, cfg.Interval));
        Assert.DoesNotContain("fixture", cfg.ProviderSummary());
        Assert.Contains("Every 10 s", (cfg with { Provider = "adsb.fi", Adaptive = false }).ProviderSummary());
        Assert.Contains("Choose", Config.PollingSummary(cfg.Provider, key, feeder, double.NaN));
    }
    [Fact] public void InferredDepartureSurvivesPersistenceWithoutPromotingReferenceDestination()
    {
        var f=Flight("one") with {InferredOrigin="KBFI", Route="AAA → BBB (route lookup)"};
        var saved=JsonSerializer.Deserialize<Flight>(JsonSerializer.Serialize(f))!;
        Assert.Equal("Inferred departure: KBFI · Destination unavailable",saved.ItineraryText());
        Assert.DoesNotContain("BBB",saved.ItineraryText());
        Assert.Contains("Unverified callsign reference: AAA → BBB",saved.HistoryDetails());
    }
    [Fact] public void CheckOnlyIdentifiableSavedLegsInFreeHistoryWindow()
    {
        var at = DateTimeOffset.Parse("2026-11-20T23:59:00Z");
        var f = Flight("one", at) with { Full = "Callsign: QXE2117 · ICAO: ABC123" };
        Assert.Equal("QXE2117", f.ObservedCallsign());
        Assert.False(f.CanCheckDeparture(at));
        Assert.True(f.CanCheckDeparture(at.AddMinutes(2)));
        Assert.True(f.CanCheckDeparture(at.AddDays(7)));
        Assert.False(f.CanCheckDeparture(at.AddDays(8)));
        Assert.False((f with { AircraftId = "abc124" }).CanCheckDeparture(at.AddDays(1)));
        Assert.False((f with { AircraftId = "~abc123", Callsign = "TEST" }).CanCheckDeparture(at.AddDays(1)));
        Assert.False(Flight("two", at).CanCheckDeparture(at.AddDays(1)));
    }

    [Fact] public void HistoricalReplyUpdatesOnlyItsEncounterAndPreservesDelivery()
    {
        var at = DateTimeOffset.Parse("2026-11-20T12:00:00Z");
        var report = new ReportedDeparture("KHHR", at.AddMinutes(-10), at.AddMinutes(15));
        var state = new HistoryState().Record(Flight("one", at)).Record(Flight("two", at));
        var next = state.WithDeparture("one", report);
        var saved = JsonSerializer.Deserialize<HistoryState>(JsonSerializer.Serialize(next))!;
        var f = saved.Flights.First();
        Assert.Equal("Provider-reported departure: KHHR", f.DepartureText());
        Assert.Contains("FlyItalyADSB", f.HistoryDetails());
        Assert.Null(saved.Flights.Last().DepartureText());
        Assert.Null((f with { InferredOrigin = "KSEA" }).DepartureText());
        Assert.Null((f with { Time = report.LastSeen.ToString("O") }).DepartureText());
        Assert.Null((f with { ReportedOrigin = report with { Airport = "ZZZZ" } }).DepartureText());
        Assert.Same(saved, saved.Record(Flight("one")));
        Assert.Same(saved, saved.WithDeparture("one", report));
        var cleared = saved.Clear();
        Assert.Same(cleared, cleared.WithDeparture("two", report));
        Assert.True(cleared.Contains("one"));
    }

    [Fact] public void WindowsKeyMigrationAndFailurePreserveSettings()
    {
        if (!OperatingSystem.IsWindows()) return;
        var original = Storage.Dir;
        var temporary = Path.Combine(Path.GetTempPath(), "Overhead-test-" + Guid.NewGuid());
        try {
            Storage.Dir = temporary;
            Storage.Save("settings.json", new Config { APIKey = "synthetic-κλειδί", Radius = 4 });
            var migrated = SettingsFile.Load();
            var path = Path.Combine(temporary, "settings.json");
            var onDisk = Storage.Load("settings.json", new Config());
            Assert.Equal("", onDisk.APIKey);
            Assert.False(string.IsNullOrWhiteSpace(onDisk.EncryptedAPIKey));
            Assert.Equal(migrated.APIKey, SettingsFile.Load().APIKey);
            Assert.Equal(4, migrated.Radius);
            Storage.Save("settings.json", onDisk with { EncryptedAPIKey = "damaged!" });
            var damaged = File.ReadAllBytes(path);
            Assert.Throws<FormatException>(() => { if (OperatingSystem.IsWindows()) SettingsFile.Load(); });
            Assert.Equal(damaged, File.ReadAllBytes(path));
            SettingsFile.Save(migrated with { APIKey = "" });
            Assert.Equal("", SettingsFile.Load().APIKey);
            Assert.Null(Storage.Load("settings.json", new Config()).EncryptedAPIKey);
            Assert.NotNull((migrated with { LookupDepartures = true }).Validate());
            var enabled = migrated with { LookupDepartures = true, HistoryKey = "synthetic-history-key" };
            SettingsFile.Save(enabled);
            Assert.DoesNotContain(enabled.HistoryKey, File.ReadAllText(path));
            Assert.Equal(enabled.HistoryKey, SettingsFile.Load().HistoryKey);
            Assert.Equal(enabled.APIKey, SettingsFile.Load().APIKey);
        }
        finally { Storage.Dir = original; if (Directory.Exists(temporary)) Directory.Delete(temporary, true); }
    }
    [Theory]
    [InlineData("QXE2117", "SJC → PDX")]
    [InlineData("QX2471", "SLC → PDX")]
    [InlineData("QX2227", "PDX → SEA")]
    public void HistoricalCallsignLookupIsOnlyAReference(string callsign, string incorrectRoute)
    {
        var flight = Flight("one") with {
            Title = callsign, Route = incorrectRoute + " (route lookup)",
            Full = $"Old airport names → Old city\nCallsign: {callsign} · ICAO: ABC123"
        };
        var details = flight.HistoryDetails().Split(Environment.NewLine);
        Assert.Contains("Departure unavailable · Destination unavailable", details);
        Assert.Null(flight.DepartureText());
        Assert.Equal("Unverified callsign reference: " + incorrectRoute, Assert.Single(details, s => s.Contains('→')));
        Assert.Contains($"Callsign: {callsign} · ICAO: ABC123", details);
    }
    [Theory]
    [InlineData(91,0,2)] [InlineData(0,181,2)] [InlineData(0,0,0.09)] [InlineData(0,0,51)]
    public void InvalidCoordinatesOrRadius(double lat,double lon,double radius)=>Assert.NotNull(new Config{Lat=lat,Lon=lon,Radius=radius}.Validate());
    [Fact] public void NonFiniteRejected()=>Assert.NotNull(new Config{Lat=double.NaN}.Validate());
    [Fact] public void InvalidAltitudeOrder()=>Assert.NotNull(new Config{MinAlt=10000,MaxAlt=9000}.Validate());
    [Theory]
    [InlineData("adsb.lol", "", false, 10, 180)]
    [InlineData("adsb.lol", "key", false, 10, 90)]
    [InlineData("adsb.lol", "key", true, 10, 15)]
    [InlineData("adsb.lol", "", true, 10, 180)]
    [InlineData("adsb.fi", "", false, 10, 10)]
    [InlineData("flyitalyadsb.com", "key", false, 10, 10)]
    [InlineData("adsb.fi", "", false, 180, 180)]
    public void EffectivePollingInterval(string provider,string key,bool feeder,int target,int expected)=>Assert.Equal((double)expected,Config.EffectiveInterval(provider,key,feeder,target));
    [Fact] public void FlyItalyRequiresKey()=>Assert.NotNull(new Config{Provider="flyitalyadsb.com"}.Validate());
    [Fact] public void FlyItalyWithKeyIsValid()=>Assert.Null(new Config{Provider="flyitalyadsb.com",APIKey="key",Interval=10}.Validate());
    [Fact] public void AdsbFiIsValid()=>Assert.Null(new Config{Provider="adsb.fi",Interval=10}.Validate());
    [Fact] public void LegacySettingsUseSmartDefaults(){var c=JsonSerializer.Deserialize<Config>("{}");Assert.NotNull(c);Assert.True(c!.Adaptive);Assert.True(c.EstimatedCrossings);Assert.False(c.FeederKey);}
    [Fact] public void AlternateProviderInterval()=>Assert.Null(new Config{Provider="airplanes.live",Interval=15}.Validate());
    [Fact] public void UnknownProviderRejected()=>Assert.NotNull(new Config{Provider="example.org"}.Validate());
    [Fact] public void EncounterReplayIsIdempotent(){var h=new HistoryState().Record(Flight("one"));Assert.Same(h,h.Record(Flight("one")));Assert.Single(h.Flights);}
    [Fact] public void ClearRetainsDeliveryLedger(){var h=new HistoryState().Record(Flight("one")).Clear();Assert.Empty(h.Flights);Assert.Same(h,h.Record(Flight("one")));}
    [Fact] public void HistoryEvictionDoesNotForgetDelivered(){var h=new HistoryState();for(int i=0;i<250;i++)h=h.Record(Flight(i.ToString()));Assert.Equal(200,h.Flights.Count);Assert.True(h.Contains("0"));Assert.Same(h,h.Record(Flight("0")));}
    [Fact] public void HistorySerializationRoundTrip(){var h=new HistoryState().Record(Flight("one"));var reload=JsonSerializer.Deserialize<HistoryState>(JsonSerializer.Serialize(h))!;Assert.True(reload.Contains("one"));Assert.Single(reload.Flights);}
    [Fact] public void ImportRepairsKnownEncoding(){var h=HistoryState.Import(new[]{Flight("one") with {Route="LAX â†’ CVG"}});Assert.Equal("LAX → CVG",h.Flights.Single().Route);}
    static readonly DateTimeOffset Now = DateTimeOffset.Parse("2026-12-06T20:00:00Z");

    [Theory]
    [InlineData(-7200, 0)]
    [InlineData(-60, 0)]
    [InlineData(-59, 1)]
    [InlineData(-10, 50)]
    [InlineData(0, 60)]
    [InlineData(30, 60)]
    [InlineData(31, 0)]
    public void ExpirationUsesOriginalObservation(int offset, int remaining)
    {
        var plan = new FlightAlerts().Plan(Flight("one", Now.AddSeconds(offset)), Now, 0);
        Assert.Equal(remaining == 0 ? (DateTimeOffset?)null : Now.AddSeconds(remaining), plan?.Expiration);
    }

    [Fact] public void ResumeWhileLockedKeepsBacklogSilentUntilNewObservation()
    {
        var alerts = new FlightAlerts();
        alerts.SetLocked(true, Now.AddHours(-8));
        alerts.SetSleeping(true, Now.AddHours(-8));
        alerts.SetSleeping(false, Now.AddSeconds(-10));
        Assert.Null(alerts.Plan(Flight("locked", Now), Now, 1));
        alerts.SetLocked(false, Now);
        for (int i = 1; i <= 40; i++)
            Assert.Null(alerts.Plan(Flight(i.ToString(), Now.AddSeconds(-i)), Now, i));
        Assert.False(alerts.Plan(Flight("new", Now), Now, 50)?.Silent);
    }

    [Fact] public void ShortSleepRejectsPriorEventsAndClockRollbackRecovers()
    {
        var alerts = new FlightAlerts();
        alerts.SetSleeping(true, Now.AddSeconds(-5));
        Assert.Null(alerts.Plan(Flight("sleep", Now), Now, 0));
        alerts.SetSleeping(false, Now);
        Assert.Null(alerts.Plan(Flight("old", Now.AddSeconds(-2)), Now, 1));
        var corrected = Now.AddHours(-1);
        Assert.False(alerts.Plan(Flight("fresh", corrected), corrected, 2)?.Silent);
    }

    [Fact] public void BurstLimitSlidesWithoutDelayingOrLosingHistory()
    {
        var alerts = new FlightAlerts();
        var history = new HistoryState();
        for (int i = 0; i < 50; i++)
        {
            var flight = Flight(i.ToString(), Now);
            history = history.Record(flight);
            Assert.Equal(i >= 3, alerts.Plan(flight, Now, i * 100)?.Silent);
        }
        Assert.Equal(50, history.Delivered.Count);
        Assert.True(alerts.Plan(Flight("early", Now), Now, 14999)?.Silent);
        Assert.False(alerts.Plan(Flight("ready", Now), Now, 15000)?.Silent);
        Assert.True(alerts.Plan(Flight("next", Now), Now, 15001)?.Silent);
    }
    [Fact] public void MalformedEventRejected(){Assert.False(HistoryState.Valid(null));Assert.False(HistoryState.Valid(Flight("")));Assert.False(HistoryState.Valid(Flight("id") with {Time="invalid"}));Assert.True(HistoryState.Valid(Flight("id")));}
    [Fact] public void AddressCoordinatesAreCorrectlyOrdered(){using var doc=JsonDocument.Parse("""{"result":{"addressMatches":[{"matchedAddress":"Example","coordinates":{"x":-122.1,"y":47.2}},{"matchedAddress":"Example","coordinates":{"x":-122.1,"y":47.2}},{"matchedAddress":"Invalid","coordinates":{"x":200,"y":47}}]}}""");var match=Assert.Single(LocationParsing.ParseCensus(doc.RootElement));Assert.Equal(47.2,match.Latitude);Assert.Equal(-122.1,match.Longitude);}
    [Theory] [InlineData("null")] [InlineData("[]")] [InlineData("{}")] public void MalformedGeocoderResponse(string json){using var doc=JsonDocument.Parse(json);Assert.Throws<InvalidOperationException>(()=>LocationParsing.ParseCensus(doc.RootElement));}
    [Fact] public void NoAddressResults(){using var doc=JsonDocument.Parse("""{"result":{"addressMatches":[]}}""");Assert.Empty(LocationParsing.ParseCensus(doc.RootElement));}
    [Fact] public void StorageRoundTripAndOverwrite(){var previous=Storage.Dir;var dir=Path.Combine(Path.GetTempPath(),"Overhead-test-"+Guid.NewGuid());try{Storage.Dir=dir;Storage.Save("config.json",new Config{Radius=3});Storage.Save("config.json",new Config{Radius=4});Assert.Equal(4,Storage.Load("config.json",new Config()).Radius);File.WriteAllText(Path.Combine(dir,"config.json"),"{");Assert.Throws<JsonException>(()=>Storage.Load("config.json",new Config()));}finally{Storage.Dir=previous;Directory.Delete(dir,true);}}
}
