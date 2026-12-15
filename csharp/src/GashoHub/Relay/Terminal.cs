// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The pty terminals of sessions' folders (4rtofl/Gasho.Epic#84, Gasho.Hub#72): a plugin's web part with the permission
// terminal opens one of a session; gasho-daemon runs the shell of the session's folder (one for each folder) and
// attaches to it; the relay passes keys and sizes to gasho-daemon, and the output to the browser that opened it, and
// to no other. The messages are in docs/terminal.md.
//
// Each open is a terminal of its own, with an id of the relay's: two browsers that open the same folder have two,
// which gasho-daemon attaches to the same shell. Output is not waited for as it is written (flush), and a browser
// that falls behind loses it: once what it has still to write is under terminalLowWater again, gasho-daemon is asked
// to draw the terminal again from its screen (terminal.redraw), and the output up to that is dropped.
//
// go/internal/relay/terminal.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    public sealed partial class Hub
    {
        /// <summary>Closes the terminals of plugins that can no longer open them (removed, disabled, or of a version
        /// without the permission terminal).</summary>
        internal void closeTerminalsNotAllowed() => throw new NotImplementedException("4rtofl/Gasho.Hub#214");
    }
}
