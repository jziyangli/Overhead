namespace Overhead;

internal static class WindowLayout
{
    // AppWindow uses physical pixels. WinUI controls use effective pixels.
    internal static (int Width, int Height) InitialSize(uint dpi, int workWidth, int workHeight)
    {
        double scale = dpi == 0 ? 1 : dpi / 96d;
        int Fit(int desired, int available) =>
            Math.Max(1, (int)Math.Round(Math.Min(desired * scale, available * .94)));
        return (Fit(1040, workWidth), Fit(760, workHeight));
    }

    internal static bool StackRow(double width, bool fields, double textScale) =>
        width < (fields ? 480 : 420) * Math.Max(1, textScale);
}
