using System.Net.Http;
using System.Text.Json;
using Windows.Devices.Geolocation;

namespace Overhead;

internal static class LocationLookup
{
    private static readonly HttpClient Http = new() { Timeout = TimeSpan.FromSeconds(20), MaxResponseContentBufferSize = 2 * 1024 * 1024 };

    // Call from a foreground UI action, never from startup or a background worker.
    public static async Task<LocationMatch> DeviceAsync()
    {
        var access = await Geolocator.RequestAccessAsync();
        if (access != GeolocationAccessStatus.Allowed)
            throw new UnauthorizedAccessException("Windows did not grant location access. Open Windows location settings and enable Location services and desktop app access, or use an address instead.");

        var locator = new Geolocator { DesiredAccuracy = PositionAccuracy.High };
        var position = await locator.GetGeopositionAsync(TimeSpan.FromSeconds(30), TimeSpan.FromSeconds(20));
        var point = position.Coordinate.Point.Position;
        if (!Valid(point.Latitude, point.Longitude))
            throw new InvalidOperationException("Windows returned invalid coordinates.");
        var accuracy = position.Coordinate.Accuracy;
        return new LocationMatch("Windows device location", point.Latitude, point.Longitude,
            double.IsFinite(accuracy) && accuracy >= 0 ? accuracy : null);
    }

    // Search only on explicit request, not while typing. The address is sent to Census.
    public static async Task<IReadOnlyList<LocationMatch>> AddressAsync(string address, CancellationToken cancellationToken = default)
    {
        address = address.Trim();
        if (address.Length < 5 || address.Length > 300)
            throw new ArgumentException("Enter a full U.S. street address, including city and state or ZIP code.");
        var url = "https://geocoding.geo.census.gov/geocoder/locations/onelineaddress?benchmark=Public_AR_Current&format=json&address="
            + Uri.EscapeDataString(address);
        using var response = await Http.GetAsync(url,cancellationToken);
        response.EnsureSuccessStatusCode();
        using var json = JsonDocument.Parse(await response.Content.ReadAsStringAsync(cancellationToken));
        return ParseCensus(json.RootElement);
    }

    internal static IReadOnlyList<LocationMatch> ParseCensus(JsonElement root) => LocationParsing.ParseCensus(root);
    internal static bool Valid(double lat, double lon) => LocationParsing.Valid(lat,lon);
}
