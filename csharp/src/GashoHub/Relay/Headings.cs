// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// 「手で決めた状態」: the headings of the sidebar's worktrees (package headings, 4rtofl/Gasho.Epic#221).
//
// The headings, in their order, are ServerInfo.headings ({ id, title }[]), told again to every browser (server) when
// one changes them. The heading each worktree was put in is MachineInfo.worktreeHeadings (the worktree's folder → the
// heading's id, absent when none is put in any), told again with its working server (machine), as worktreeNames is.
//
// A browser asks with heading.add (title), heading.rename (id, title), heading.move (id, delta -1 or 1),
// heading.remove (id: the worktrees put in it go back to 「その他」) and worktree.place (machine, path, heading: absent
// or null takes the worktree out of its heading), each with a requestId, answered with server.result once every browser
// was told; heading.add's result has the new heading's id (CommandResult.headingId).
//
// go/internal/relay/headings.go exports nothing; 4rtofl/Gasho.Hub#215 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
