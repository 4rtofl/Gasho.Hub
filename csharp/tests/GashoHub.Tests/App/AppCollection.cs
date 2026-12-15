// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

namespace Gasho.Hub.Tests.App;

/// <summary>The tests that change what package app keeps for the whole process (the limit of wrong codes, who hears of
/// devices): one at a time, as Go runs a package's tests.</summary>
[CollectionDefinition(Name)]
public sealed class AppCollection
{
    public const string Name = "app";
}
