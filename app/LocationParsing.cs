using System.Text.Json;
namespace Overhead;
internal sealed record LocationMatch(string Label, double Latitude, double Longitude, double? AccuracyMeters = null);
internal static class LocationParsing
{
    internal static IReadOnlyList<LocationMatch> ParseCensus(JsonElement root)
    {
        if (root.ValueKind != JsonValueKind.Object || !root.TryGetProperty("result", out var result) || result.ValueKind != JsonValueKind.Object ||
            !result.TryGetProperty("addressMatches", out var matches) || matches.ValueKind != JsonValueKind.Array)
            throw new InvalidOperationException("The address service returned an unexpected response.");
        var list = new List<LocationMatch>();
        foreach (var match in matches.EnumerateArray())
        {
            if (match.ValueKind != JsonValueKind.Object ||
                !match.TryGetProperty("matchedAddress", out var name) || name.ValueKind != JsonValueKind.String ||
                !match.TryGetProperty("coordinates", out var coords) || coords.ValueKind != JsonValueKind.Object ||
                !coords.TryGetProperty("x", out var x) || x.ValueKind != JsonValueKind.Number || !x.TryGetDouble(out var lon) ||
                !coords.TryGetProperty("y", out var y) || y.ValueKind != JsonValueKind.Number || !y.TryGetDouble(out var lat) || !Valid(lat, lon)) continue;
            var label = name.GetString();
            if (string.IsNullOrWhiteSpace(label)) continue;
            var candidate = new LocationMatch(label, lat, lon);
            if (!list.Contains(candidate)) list.Add(candidate);
        }
        return list;
    }

    internal static bool Valid(double lat, double lon) => double.IsFinite(lat) && double.IsFinite(lon) &&
        lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180;
}
