// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// json.Unmarshal into map[string]json.RawMessage (an object's members) and into []json.RawMessage (an array's elements),
// each value kept as it was read (its bytes, unchanged), as the relay reads a message whose large parts it hands on
// without decoding them. A name said twice keeps its last value, as encoding/json does.

namespace Gasho.Hub.Json;

public static partial class json
{
    /// <summary>The members of the JSON object data, their values as they were read; null when data is not JSON or not
    /// an object.</summary>
    public static Dictionary<string, RawMessage>? Members(ReadOnlySpan<byte> data)
    {
        if (!Valid(data))
        {
            return null;
        }
        int i = skipSpace(data, 0);
        if (data[i] != '{')
        {
            return null;
        }
        var members = new Dictionary<string, RawMessage>(StringComparer.Ordinal);
        i = skipSpace(data, i + 1);
        if (data[i] == '}')
        {
            return members;
        }
        while (true)
        {
            int nameEnd = skipValue(data, i);
            string name = (string)Unmarshal(data[i..nameEnd])!;
            i = skipSpace(data, nameEnd);
            // ':'
            i = skipSpace(data, i + 1);
            int valueEnd = skipValue(data, i);
            members[name] = new RawMessage(data[i..valueEnd].ToArray());
            i = skipSpace(data, valueEnd);
            if (data[i] == '}')
            {
                return members;
            }
            // ','
            i = skipSpace(data, i + 1);
        }
    }

    /// <summary>The elements of the JSON array data, as they were read; null when data is not JSON or not an array.
    /// </summary>
    public static List<RawMessage>? Elements(ReadOnlySpan<byte> data)
    {
        if (!Valid(data))
        {
            return null;
        }
        int i = skipSpace(data, 0);
        if (data[i] != '[')
        {
            return null;
        }
        var elements = new List<RawMessage>();
        i = skipSpace(data, i + 1);
        if (data[i] == ']')
        {
            return elements;
        }
        while (true)
        {
            int end = skipValue(data, i);
            elements.Add(new RawMessage(data[i..end].ToArray()));
            i = skipSpace(data, end);
            if (data[i] == ']')
            {
                return elements;
            }
            // ','
            i = skipSpace(data, i + 1);
        }
    }

    static int skipSpace(ReadOnlySpan<byte> data, int i)
    {
        while (i < data.Length && data[i] is (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r')
        {
            i++;
        }
        return i;
    }

    // skipValue is the end of the value that starts at i, of JSON already checked: a string, an object or an array
    // with what they hold, or a literal or a number.
    static int skipValue(ReadOnlySpan<byte> data, int i)
    {
        int depth = 0;
        do
        {
            switch (data[i])
            {
                case (byte)'"':
                    i++;
                    while (data[i] != '"')
                    {
                        i += data[i] == '\\' ? 2 : 1;
                    }
                    i++;
                    break;
                case (byte)'{' or (byte)'[':
                    depth++;
                    i++;
                    break;
                case (byte)'}' or (byte)']':
                    depth--;
                    i++;
                    break;
                case (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r' or (byte)',' or (byte)':':
                    i++;
                    break;
                default:
                    while (i < data.Length && data[i] is not ((byte)',' or (byte)'}' or (byte)']' or (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r' or (byte)':'))
                    {
                        i++;
                    }
                    break;
            }
        } while (depth > 0);
        return i;
    }
}
