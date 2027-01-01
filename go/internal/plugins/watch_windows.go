// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

// watchesFolders: on Windows a folder that is watched is held open, and cannot be renamed, nor one above it, which is how
// a plugin is replaced (SwapPluginFolder). They are looked at every linkPoll instead.
const watchesFolders = false
