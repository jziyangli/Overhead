using Xunit;

namespace Overhead;

public class WindowLayoutTests
{
    [Theory]
    [InlineData(96, 1040, 760)]
    [InlineData(120, 1300, 950)]
    [InlineData(144, 1560, 1140)]
    [InlineData(192, 2080, 1520)]
    [InlineData(0, 1040, 760)]
    public void LaunchSizeTracksMonitorScale(int dpi, int width, int height) =>
        Assert.Equal((width, height), WindowLayout.InitialSize((uint)dpi, 3840, 2100));

    [Theory]
    [InlineData(96, 1366, 728)]
    [InlineData(192, 1280, 680)]
    [InlineData(144, 900, 1600)]
    public void LaunchFitsWorkArea(int dpi, int width, int height)
    {
        var size = WindowLayout.InitialSize((uint)dpi, width, height);
        Assert.InRange(size.Width, 1, width - 1);
        Assert.InRange(size.Height, 1, height - 1);
    }

    [Theory]
    [InlineData(419, false, 1, true)]
    [InlineData(420, false, 1, false)]
    [InlineData(460, true, 1, true)]
    [InlineData(480, true, 1, false)]
    [InlineData(700, true, 1.5, true)]
    [InlineData(760, false, 2, true)]
    public void ControlsReflowBeforeLabelsAreCrowded(double width, bool fields, double scale, bool stacked) =>
        Assert.Equal(stacked, WindowLayout.StackRow(width, fields, scale));
}
