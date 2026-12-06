namespace Overhead;

internal readonly record struct AlertPlan(DateTimeOffset Expiration, bool Silent);

// Used only on the window thread. History and acknowledgment are independent of banners.
internal sealed class FlightAlerts
{
    readonly Queue<long> banners = new();
    DateTimeOffset? resumed;
    bool locked, sleeping;

    public void SetLocked(bool value, DateTimeOffset now)
    {
        locked = value;
        if (!value) resumed = now;
    }

    public void SetSleeping(bool value, DateTimeOffset now)
    {
        sleeping = value;
        if (!value) resumed = now;
    }

    public AlertPlan? Plan(Flight flight, DateTimeOffset now, long ticks)
    {
        if (locked || sleeping || !DateTimeOffset.TryParse(flight.Time, out var detected)) return null;
        if (now < resumed) resumed = null; // A clock correction must not mute future flights.
        var age = now - detected;
        if (detected < resumed || age >= TimeSpan.FromMinutes(1) || age < TimeSpan.FromSeconds(-30))
            return null;

        // Bound both the Windows queue lifetime and the number of simultaneous pop-ups.
        var expiration = (detected < now ? detected : now).AddMinutes(1);
        while (banners.TryPeek(out var first) && ticks - first >= 15_000) banners.Dequeue();
        bool silent = banners.Count >= 3;
        if (!silent) banners.Enqueue(ticks);
        return new AlertPlan(expiration, silent);
    }
}
