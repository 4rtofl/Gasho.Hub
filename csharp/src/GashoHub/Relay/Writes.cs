// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// How the writes to hub.db the relay goes on without have gone (dbWrites): what it keeps of what passes through it
// (working servers as last seen, when a device was last seen, events, notifications and what was read of them, token
// days). Browsers are told that writes fail (ServerInfo.dbWriteFailed) until each kind of write that failed works
// again (4rtofl/Gasho.Epic#40).
//
// go/internal/relay/writes.go exports nothing; 4rtofl/Gasho.Hub#208 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
