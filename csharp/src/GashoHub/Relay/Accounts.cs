// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The accounts of Claude, Codex and Antigravity on a working server (4rtofl/Gasho.Epic#161, #777): the commands that log
// in, log out, choose the default one and add an API connection, and what the relay keeps of the accounts a gasho-daemon
// tells (capabilities → MachineInfo). Only the fields the protocol names are kept, so that nothing else a gasho-daemon
// sends (a token above all) gets to a browser.
//
// go/internal/relay/accounts.go exports nothing; 4rtofl/Gasho.Hub#214 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
