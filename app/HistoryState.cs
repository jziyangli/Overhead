namespace Overhead;

// Pure domain logic: tested without WinUI. The caller commits the new snapshot
// before replacing its in-memory state or acknowledging an engine message.
public sealed record HistoryState
{
    public List<Flight> Flights { get; init; } = new();
    public List<string> Delivered { get; init; } = new();
    public bool Contains(string? id) => !string.IsNullOrWhiteSpace(id) && Delivered.Contains(id, StringComparer.Ordinal);
    public HistoryState Record(Flight flight)
    {
        if (Contains(flight.EncounterId)) return this;
        var ids = Delivered.AsEnumerable();
        if (!string.IsNullOrWhiteSpace(flight.EncounterId)) ids = ids.Append(flight.EncounterId!);
        return this with { Flights = Flights.Append(flight).TakeLast(200).ToList(), Delivered = ids.TakeLast(10000).ToList() };
    }
    public HistoryState Clear() => this with { Flights = new() };
    public HistoryState WithDeparture(string id, ReportedDeparture report)
    {
        var index = Flights.FindIndex(f => f.EncounterId == id);
        if (index < 0 || Flights[index].ReportedOrigin is not null) return this;
        var updated = new List<Flight>(Flights);
        updated[index] = updated[index] with { ReportedOrigin = report };
        return this with { Flights = updated };
    }
    public static HistoryState Import(IEnumerable<Flight> flights)
    {
        var result = new HistoryState();
        foreach (var f in flights) result = result.Record(f with
        {
            Route = Repair(f.Route), Aircraft = Repair(f.Aircraft), Position = Repair(f.Position), Full = Repair(f.Full), Title = Repair(f.Title)
        });
        return result;
    }
    static string Repair(string value) => value.Replace("â†’", "→").Replace("Â·", "·");
    public static bool IsFresh(Flight flight, DateTimeOffset now) => DateTimeOffset.TryParse(flight.Time, out var detected)
        && now - detected <= TimeSpan.FromMinutes(2) && detected - now <= TimeSpan.FromSeconds(30);
    public static bool Valid(Flight? flight) => flight is not null && !string.IsNullOrWhiteSpace(flight.Title)
        && flight.Route is not null && flight.Aircraft is not null && flight.Position is not null && flight.Full is not null
        && DateTimeOffset.TryParse(flight.Time, out _) && !string.IsNullOrWhiteSpace(flight.EncounterId);
}
