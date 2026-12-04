# Development builds before the first GitHub release

2.2.6 moves the app and tests to .NET 10. The x64 installer still bundles .NET and the Windows App SDK. No separate runtime installation is required. Settings and history formats are unchanged.

2.2.5 fixes a startup crash in the 2.2.4 installer. Publish now includes the compiled application XAML and resource index. Installer validation checks for both files independently and launches the extracted Release app with `--verify-startup` to load Overview in isolation. Use the corrected installer for new installations and upgrades.

2.2.4 simplifies Overview, groups Flight history by local date and opens location setup on first launch. Select **Change area** to edit the radius and altitude range. Expand **Aircraft data** for providers, polling and departure lookups. Use each section’s Apply button to save edits. Monitoring, notifications, startup and theme changes take effect immediately.

2.2.3 adds targeted departure checks, distinguishes inferred and provider-reported departures, and omits unsupported origins from alerts. Live keyed responses and geographic coverage await validation.

The 2.2.2 candidate repairs the broken history view, distinguishes reference metadata and inferred departures, requires positive departure evidence for re-entry, protects credentials and fixes MSI linking. The historical replay and flight-instance evaluator run offline. The Windows validation record includes the outstanding release checks.
