using System.Security.Cryptography;
using System.Text;

namespace Overhead;

[System.Runtime.Versioning.SupportedOSPlatform("windows")]
internal static class SettingsFile
{
    private const string Name = "settings.json";

    public static Config Load()
    {
        var saved = Storage.Load(Name, new Config());
        bool migrate = !string.IsNullOrEmpty(saved.APIKey);
        if (!string.IsNullOrEmpty(saved.EncryptedAPIKey))
        {
            if (migrate) throw new InvalidDataException("Conflicting stored credentials.");
            saved.APIKey = Unlock(saved.EncryptedAPIKey);
        }
        if (!string.IsNullOrEmpty(saved.EncryptedHistoryKey)) saved.HistoryKey = Unlock(saved.EncryptedHistoryKey);
        var error = saved.Validate();
        if (error != null) throw new InvalidDataException(error);
        if (migrate) Save(saved);
        return saved with { EncryptedAPIKey = null, EncryptedHistoryKey = null };
    }

    public static void Save(Config config)
    {
        Storage.Save(Name, config with { APIKey = "", EncryptedAPIKey = Protect(config.APIKey),
            EncryptedHistoryKey = Protect(config.HistoryKey) });
    }

    static string Unlock(string encrypted)
    {
        var bytes = ProtectedData.Unprotect(Convert.FromBase64String(encrypted), null, DataProtectionScope.CurrentUser);
        try { return new UTF8Encoding(false, true).GetString(bytes); }
        finally { CryptographicOperations.ZeroMemory(bytes); }
    }

    static string? Protect(string key)
    {
        if (string.IsNullOrEmpty(key)) return null;
        var bytes = Encoding.UTF8.GetBytes(key);
        try { return Convert.ToBase64String(ProtectedData.Protect(bytes, null, DataProtectionScope.CurrentUser)); }
        finally { CryptographicOperations.ZeroMemory(bytes); }
    }
}
