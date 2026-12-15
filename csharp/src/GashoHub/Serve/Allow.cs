// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Who may connect at all, checked first for every request (go/internal/serve/allow.go).

namespace Gasho.Hub.Serve;

using Gasho.Hub.NetAllow;
using Microsoft.AspNetCore.Http;

public static partial class serve
{
    /// <summary>Checks who may connect first, for every request (route of src/serve.rs): an address not in
    /// GASHO_ALLOW_NETS is answered 403 "forbidden" before any part of gasho-hub sees the request. This Gasho server
    /// asking itself through the URL gasho-web tells of (hubself.Asks) is answered before: the relay it comes through
    /// may be an address not allowed, and only this Gasho server has the mark (Gasho.Hub#36).</summary>
    public static RequestDelegate Allow(netallow.AllowList list, RequestDelegate next) => throw new NotImplementedException("4rtofl/Gasho.Hub#216");
}
