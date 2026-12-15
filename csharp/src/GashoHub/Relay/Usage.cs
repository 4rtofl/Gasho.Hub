// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The plan usage of the working servers' accounts (usage.get → machine.usage), kept in memory, also while a working
// server is offline. Without agent and account it is that of Claude Code's default account, as before the accounts
// (4rtofl/Gasho.Epic#500): the snapshot has those only, and every browser is told them. Those of the other accounts go
// to the browsers that asked for one (conn.accountUsage), since an older one would take them for the default's.
//
// go/internal/relay/usage.go exports nothing; 4rtofl/Gasho.Hub#214 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
