// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the TypeScript gasho-hub's checks mean, for JSON values decoded into object? (Dictionary<string, object?>,
// List<object?>, double, string, bool, null): JavaScript's typeof, truthiness, Number.isSafeInteger, string lengths in
// UTF-16 units, \p{Cc}, String(v). The relay keeps to them so that it takes and refuses what it took and refused
// (src/js.rs of the Rust gasho-hub).
//
// go/internal/relay/js.go exports nothing; 4rtofl/Gasho.Hub#208 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
