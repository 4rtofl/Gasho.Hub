// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Subscribing and unsubscribing (push.subscribe, push.unsubscribe), the encryption of a message (RFC 8291) and its
// sending (Notify): go/internal/push/send.go.

namespace Gasho.Hub.Push;

using System.Security.Cryptography;
using Gasho.Hub.Db;

public static partial class push
{
    /// <summary>A subscription a browser sent, checked (checkSubscription of push.ts): an https endpoint, and keys of
    /// the right sizes. Null when it is not one.</summary>
    public static (string Endpoint, string P256dh, string AuthKey)? CheckSubscription(object? v) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>The kinds a browser asked for that there are, in NotificationKinds' order.</summary>
    public static List<string> CheckKinds(object? v) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>The Authorization header for a push service (RFC 8292): a JWT signed with the VAPID key, for the
    /// endpoint's origin, and the public key.</summary>
    public static string VAPIDAuthorization(string endpoint, Keys keys, string subject, long nowMs) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>Encrypts a message for a subscription (RFC 8291, Content-Encoding aes128gcm, one record), with the
    /// ephemeral key and salt (16 bytes) given (new ones for each message, but for tests).</summary>
    public static byte[] EncryptPayload(byte[] plaintext, string p256dh, string authKey, byte[] salt, ECDiffieHellman ephemeral) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>Encrypts a message for a subscription, with a new salt and ephemeral key.</summary>
    public static byte[] EncryptFor(byte[] plaintext, string p256dh, string authKey) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>What a notification says on the lock screen.</summary>
    public record struct Payload
    {
        /// <summary>json: title.</summary>
        public string Title { get; set; }

        /// <summary>json: body.</summary>
        public string Body { get; set; }

        /// <summary>json: kind.</summary>
        public string Kind { get; set; }

        /// <summary>json: tag.</summary>
        public string Tag { get; set; }

        /// <summary>json: url.</summary>
        public string URL { get; set; }

        /// <summary>The app icon's badge (json: badge).</summary>
        public int Badge { get; set; }
    }

    /// <summary>What a notification says on the lock screen: the session's name and what happened, nothing of the
    /// conversation. A plugin's notification says what its title says (written for this, without the body).</summary>
    public static Payload PayloadOf(Dictionary<string, object?> n, string label, int badge) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    public sealed partial class Push
    {
        /// <summary>Keeps a browser's subscription (false when it is not one), and only its newest few.</summary>
        public bool Subscribe(db.DB ctx, string deviceID, object? subscription, object? kinds) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

        /// <summary>Forgets a browser's subscription; another browser's is left (endpoint: what it sent, a string or
        /// not).</summary>
        public void Unsubscribe(db.DB ctx, string deviceID, object? endpoint) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

        /// <summary>Sends a notification to every subscription that asked for its kind, but not to the browsers in
        /// onScreen (one of their pages is on screen), and returns when all are sent. A subscription the push service no
        /// longer knows (404, 410) is forgotten. ctx is the application's database.</summary>
        public Task Notify(db.DB ctx, Dictionary<string, object?> n, string label, int badge, List<string> onScreen, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");
    }
}
