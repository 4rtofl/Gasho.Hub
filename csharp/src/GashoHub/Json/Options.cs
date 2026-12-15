// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

namespace Gasho.Hub.Json;

using System.Text.Encodings.Web;
using System.Text.Json;
using System.Text.Json.Serialization;

public static partial class json
{
    /// <summary>The escapes of Go's encoding/json for System.Text.Json: only ", \, the control characters, U+2028 and
    /// U+2029 (and &lt; &gt; &amp; for json.Marshal); every other character, emoji included, is written as itself, as Go
    /// writes it (System.Text.Json's own encoders escape what is not ASCII, or outside the BMP).</summary>
    public sealed class Escapes : JavaScriptEncoder
    {
        /// <summary>json.Marshal's: &lt;, &gt; and &amp; escaped.</summary>
        public static readonly Escapes Html = new(escapeHtml: true);

        /// <summary>An Encoder's with SetEscapeHTML(false): JSON.stringify's.</summary>
        public static readonly Escapes Plain = new(escapeHtml: false);

        readonly bool escapeHtml;

        Escapes(bool escapeHtml) => this.escapeHtml = escapeHtml;

        public override int MaxOutputCharactersPerInputCharacter => 12;

        public override bool WillEncode(int unicodeScalar) =>
            unicodeScalar < 0x20 || unicodeScalar == '"' || unicodeScalar == '\\' || unicodeScalar == 0x2028 ||
            unicodeScalar == 0x2029 || (escapeHtml && (unicodeScalar == '<' || unicodeScalar == '>' || unicodeScalar == '&')) ||
            unicodeScalar is >= 0xD800 and <= 0xDFFF;

        public override unsafe int FindFirstCharacterToEncode(char* text, int textLength)
        {
            for (int i = 0; i < textLength; i++)
            {
                char c = text[i];
                if (char.IsHighSurrogate(c) && i + 1 < textLength && char.IsLowSurrogate(text[i + 1]))
                {
                    i++;
                    continue;
                }
                if (WillEncode(c))
                {
                    return i;
                }
            }
            return -1;
        }

        public override int FindFirstCharacterToEncodeUtf8(ReadOnlySpan<byte> utf8Text)
        {
            for (int i = 0; i < utf8Text.Length; i++)
            {
                byte b = utf8Text[i];
                if (b < 0x80)
                {
                    if (WillEncode(b))
                    {
                        return i;
                    }
                    continue;
                }
                int r = utf8.DecodeRune(utf8Text[i..], out int size);
                if (r < 0 || WillEncode(r))
                {
                    return i;
                }
                i += size - 1;
            }
            return -1;
        }

        public override unsafe bool TryEncodeUnicodeScalar(int unicodeScalar, char* buffer, int bufferLength, out int numberOfCharactersWritten)
        {
            string escape = unicodeScalar switch
            {
                '"' => "\\\"",
                '\\' => "\\\\",
                '\b' => "\\b",
                '\f' => "\\f",
                '\n' => "\\n",
                '\r' => "\\r",
                '\t' => "\\t",
                // Go writes what is not UTF-8 as U+FFFD itself.
                >= 0xD800 and <= 0xDFFF => "\uFFFD",
                _ when WillEncode(unicodeScalar) => "\\u" + unicodeScalar.ToString("x4", System.Globalization.CultureInfo.InvariantCulture),
                _ => char.ConvertFromUtf32(unicodeScalar),
            };
            if (escape.Length > bufferLength)
            {
                numberOfCharactersWritten = 0;
                return false;
            }
            for (int i = 0; i < escape.Length; i++)
            {
                buffer[i] = escape[i];
            }
            numberOfCharactersWritten = escape.Length;
            return true;
        }
    }

    /// <summary>A double written as encoding/json writes a float64 (GoFloat.Format), and read as Go reads one.</summary>
    public sealed class FloatConverter : JsonConverter<double>
    {
        public override double Read(ref Utf8JsonReader reader, Type typeToConvert, JsonSerializerOptions options) => reader.GetDouble();

        public override void Write(Utf8JsonWriter writer, double value, JsonSerializerOptions options)
        {
            if (double.IsNaN(value) || double.IsInfinity(value))
            {
                throw new Error("json: unsupported value: " + GoFloat.FormatG(value));
            }
            writer.WriteRawValue(GoFloat.Format(value, 64), skipInputValidation: true);
        }
    }

    /// <summary>The options of System.Text.Json that write and read typed values as Go's encoding/json does: its escapes
    /// and numbers, names matched without regard to case when read (as Go matches a struct's fields), unknown names let
    /// go. A source-generated context is made on them: new XJson(json.Options.Html()).</summary>
    public static class Options
    {
        /// <summary>json.Marshal's (and the API's: Laravel Go's web.JSON is json.Marshal).</summary>
        public static JsonSerializerOptions Html() => Make(Escapes.Html);

        /// <summary>An Encoder's with SetEscapeHTML(false) (what the relay and hub.db keep).</summary>
        public static JsonSerializerOptions Plain() => Make(Escapes.Plain);

        static JsonSerializerOptions Make(JavaScriptEncoder encoder)
        {
            var o = new JsonSerializerOptions
            {
                Encoder = encoder,
                PropertyNameCaseInsensitive = true,
                WriteIndented = false,
                MaxDepth = Scanner.MaxDepth,
                NumberHandling = JsonNumberHandling.Strict,
            };
            o.Converters.Add(new FloatConverter());
            return o;
        }
    }
}
