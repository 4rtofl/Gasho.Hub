// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package push is Web Push to the browsers that asked for it: push.ts of the TypeScript gasho-hub (4rtofl/Gasho
// 3cbef57) and src/push.rs of the Rust one. The VAPID keys (RFC 8292) are kept in hub.db's meta as the TypeScript
// gasho-hub keeps them (a JWK of the P-256 private key, under "vapid"), and the browsers' subscriptions in
// push_subscriptions. Each function works on the database ctx.
//
// What a browser is told (snapshot.push, push: Info) is here; subscribing and unsubscribing (push.subscribe,
// push.unsubscribe), the encryption of a message (RFC 8291) and its sending (Notify) are in Send.cs.

namespace Gasho.Hub.Push;

using System.Security.Cryptography;
using Gasho.Hub.Db;
using Gasho.Hub.Json;

public static partial class push
{
    /// <summary>Who sends, as the push services see it (VAPID sub): a URL of the project, no personal contact.</summary>
    public const string DefaultVAPIDSubject = "https://github.com/4rtofl/Gasho";

    /// <summary>The kinds of notification a subscription may ask for.</summary>
    public static readonly List<string> NotificationKinds = ["done", "permission", "idle", "error"];

    /// <summary>GASHO_VAPID_SUBJECT, or DefaultVAPIDSubject when it is unset or empty (src/serve.rs).</summary>
    public static string SubjectFromEnv() => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>The VAPID keys.</summary>
    public record struct Keys
    {
        /// <summary>The P-256 private key.</summary>
        public ECDiffieHellman Secret { get; set; }

        /// <summary>The uncompressed P-256 point (65 bytes), base64url: browsers subscribe with it.</summary>
        public string PublicKey { get; set; }
    }

    /// <summary>The VAPID keys in the database, made and kept the first time. A key that cannot be read is made again:
    /// the subscriptions made with the old one stop working, and the browsers subscribe again.</summary>
    public static Keys VAPIDKeys(db.DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>Reads a private key from a JWK: of the curve P-256, with x and y those of d.</summary>
    public static ECDiffieHellman FromJWK(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>Writes a private key as a JWK.</summary>
    public static string ToJWK(ECDiffieHellman secret) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>What a browser is told (snapshot.push): the public key, and its subscriptions.</summary>
    public record struct Info
    {
        /// <summary>The VAPID public key (json: publicKey).</summary>
        public string PublicKey { get; set; }

        /// <summary>The browser's subscriptions (json: subscriptions).</summary>
        public List<InfoSubscription> Subscriptions { get; set; }
    }

    /// <summary>A subscription as its browser is told of it.</summary>
    public record struct InfoSubscription
    {
        /// <summary>The push service's URL (json: endpoint).</summary>
        public string Endpoint { get; set; }

        /// <summary>The kinds of notification it asked for (json: kinds).</summary>
        public List<string> Kinds { get; set; }
    }

    /// <summary>A browser's Web Push subscription, as kept.</summary>
    public record struct Subscription
    {
        /// <summary>The push service's URL.</summary>
        public string Endpoint { get; set; }

        /// <summary>The browser's device id.</summary>
        public string DeviceID { get; set; }

        /// <summary>The browser's P-256 public key, base64url.</summary>
        public string P256dh { get; set; }

        /// <summary>The browser's authentication secret, base64url.</summary>
        public string Auth { get; set; }

        /// <summary>The kinds of notification it asked for.</summary>
        public List<string> Kinds { get; set; }
    }

    /// <summary>The subscriptions of the browsers still registered, oldest first. One left by an older Gasho server for
    /// a browser revoked since is not.</summary>
    public static List<Subscription> Subscriptions(db.DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>A browser's subscriptions, oldest first.</summary>
    public static List<Subscription> SubscriptionsOf(db.DB ctx, string deviceID) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    /// <summary>Web Push with the VAPID keys of the database.</summary>
    public sealed partial class Push
    {
        /// <summary>Who sends (VAPID sub).</summary>
        public string Subject { get; set; } = "";

        /// <summary>What the browser deviceID is told, in JSON: snapshot.push.</summary>
        public json.RawMessage Info(db.DB ctx, string deviceID) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

        /// <summary>The VAPID keys.</summary>
        public Keys Keys() => throw new NotImplementedException("4rtofl/Gasho.Hub#210");
    }

    /// <summary>Reads the VAPID keys of the database ctx (made the first time).</summary>
    public static Push New(db.DB ctx, string subject) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");
}
