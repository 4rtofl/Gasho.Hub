// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A gasho-daemon sends its whole list of sessions whenever one of them changed: while Claude works, mostly the tokens
// a session used. Browsers that said they take it (features: "machine.sessions") are told only the sessions that
// changed; the rest (an older screen, the apps) get the whole machine as before. Each list taken bumps the machine's
// sessionsSeq, which machine and machine.sessions carry: a browser that finds one missing asks for the machine again
// (machine.get). docs/sessions.md.
//
// go/internal/relay/sessions.go exports nothing; 4rtofl/Gasho.Hub#208 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
