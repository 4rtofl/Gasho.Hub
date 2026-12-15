// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Beta features (package beta, 4rtofl/Gasho.Epic#262, docs/beta-features.md).
//
// Every browser is given the Beta features in its snapshot (beta). A page says what it is with features: web (the
// version of gasho-web that served it) and beta (the ids of the Beta features it knows); from then on it is sent beta
// again each time what it is told changes. A gasho-daemon says the ids it knows in its capabilities (betaFeatures);
// from then on it is sent beta (enabled: the ids enabled, the screen left out) each time they change. What is told
// changes when a browser turns a feature On or Off (beta.set: kept in hub.db, the same for every device), when the
// channel changes, and when a gasho-daemon connects, says its capabilities or goes.
//
// go/internal/relay/beta.go exports nothing; 4rtofl/Gasho.Hub#215 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
