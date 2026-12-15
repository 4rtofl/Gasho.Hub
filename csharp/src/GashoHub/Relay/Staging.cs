// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the staging stage asks of the relay (4rtofl/Gasho.Epic#614, docs/staging.md): when a person last did something
// on a screen, and how many sessions are taking a turn. The stage's front desk (a Durable Object of Gasho.Epic) puts a
// slot to sleep when no one has touched it for a while and no agent is at work. go/internal/relay/staging.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>What the staging stage is told (GET /staging/idle).</summary>
    public record struct Idle
    {
        /// <summary>When a person last did something on a screen (Unix ms), 0 when no one has since the Gasho server
        /// started.</summary>
        public long LastUserInputAt { get; set; }

        /// <summary>How many sessions an agent is taking a turn in (status "busy"), on the working servers connected. A
        /// session waiting for an answer is not one: it waits for a person.</summary>
        public int BusySessions { get; set; }
    }

    public sealed partial class Hub
    {
        /// <summary>Tells when a person last did something and how many sessions are at work, as the event loop has
        /// them; it waits for the loop 5 seconds at most (TimeoutException), or until ct ends.</summary>
        public Task<Idle> Idle(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");
    }
}
