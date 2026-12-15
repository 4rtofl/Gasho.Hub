// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The automations of a working server (4rtofl/Gasho.Epic#251, docs/automations.md): gasho-daemon keeps them and tells
// their list (automations → MachineInfo.automations); a browser pauses or resumes one and reads what they started
// (automation.set, automation.runs), relayed to the gasho-daemon that has them.
//
// go/internal/relay/automations.go exports nothing; 4rtofl/Gasho.Hub#214 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
