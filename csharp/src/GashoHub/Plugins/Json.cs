// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// JSON objects that keep the order of their keys (Object), and Decode: go/internal/plugins/json.go.

namespace Gasho.Hub.Plugins;

using Gasho.Hub.Json;

public static partial class plugins
{
    /// <summary>A JSON object that keeps the order of its keys, as serde_json does in the Rust gasho-hub (its
    /// preserve_order): a manifest is checked key by key in the order it was written, and given to browsers in that
    /// order. A key written twice keeps its first place and its last value.</summary>
    public sealed class Object : json.Marshaler
    {
        /// <summary>The value of key, and whether it is there (a JSON null is there, as null).</summary>
        public (object? Value, bool Ok) Get(string key) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Says whether key is there.</summary>
        public bool Has(string key) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Puts value at key: at its place when it is there, last when it is not.</summary>
        public void Set(string key, object? value) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The keys, in their order.</summary>
        public List<string> Keys() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>How many keys there are.</summary>
        public int Len() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Writes the object with its keys in their order.</summary>
        public byte[] MarshalJSON() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Reads an object, keeping the order of its keys.</summary>
        public void UnmarshalJSON(byte[] data) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }

    /// <summary>An empty object.</summary>
    public static Object NewObject() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Reads one JSON value: objects as Object, arrays as List&lt;object?&gt;, numbers as json.Number (written
    /// as they were read), strings, booleans and null.</summary>
    public static object? Decode(byte[] data) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
}
