// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What package json does as Go 1.27's encoding/json does with the values the Go gasho-hub decodes into any. Go has no
// test of its own for these: the values here were written by Go 1.27.4 itself (json.Unmarshal into any, json.Valid,
// json.Marshal and an Encoder with SetEscapeHTML(false)).

namespace Gasho.Hub.Tests.Json;

using System.Text;
using System.Text.Json;
using Gasho.Hub.Json;

public sealed class JsonTests
{
    static string text(byte[] b) => Encoding.UTF8.GetString(b);

    [Theory]
    [InlineData("", "unexpected end of JSON input")]
    [InlineData(" ", "unexpected end of JSON input")]
    [InlineData("x", "invalid character 'x' looking for beginning of value")]
    [InlineData("{", "unexpected end of JSON input")]
    [InlineData("[", "unexpected end of JSON input")]
    [InlineData("{\"a\"", "unexpected end of JSON input")]
    [InlineData("{\"a\":", "unexpected end of JSON input")]
    [InlineData("{\"a\":1", "unexpected end of JSON input")]
    [InlineData("{\"a\":1,", "unexpected end of JSON input")]
    [InlineData("[1,", "unexpected end of JSON input")]
    [InlineData("[1 2]", "invalid character '2' after array element")]
    [InlineData("{\"a\" 1}", "invalid character '1' after object key")]
    [InlineData("{1:2}", "invalid character '1' looking for beginning of object key string")]
    [InlineData("\"abc", "unexpected end of JSON input")]
    [InlineData("\"\\x\"", "invalid escape sequence `\\x` in string")]
    [InlineData("\"\\u12\"", "invalid escape sequence `\\u12\"` in string")]
    [InlineData("\"\\u12g4\"", "invalid escape sequence `\\u12g4` in string")]
    [InlineData("tru", "unexpected end of JSON input")]
    [InlineData("trux", "invalid character 'x' in literal true (expecting 'e')")]
    [InlineData("nul", "unexpected end of JSON input")]
    [InlineData("nulx", "invalid character 'x' in literal null (expecting 'l')")]
    [InlineData("fals", "unexpected end of JSON input")]
    [InlineData("01", "invalid character '1' after top-level value")]
    [InlineData("-", "unexpected end of JSON input")]
    [InlineData("-a", "invalid character 'a' in numeric literal")]
    [InlineData("1.", "unexpected end of JSON input")]
    [InlineData("1.e", "invalid character 'e' in numeric literal")]
    [InlineData("1e", "unexpected end of JSON input")]
    [InlineData("1e+", "unexpected end of JSON input")]
    [InlineData("1ex", "invalid character 'x' in numeric literal")]
    [InlineData(".5", "invalid character '.' looking for beginning of value")]
    [InlineData("+1", "invalid character '+' looking for beginning of value")]
    [InlineData("1 2", "invalid character '2' after top-level value")]
    [InlineData("{} x", "invalid character 'x' after top-level value")]
    [InlineData("\"a\" \"b\"", "invalid character '\"' after top-level value")]
    [InlineData("\"a\tb\"", "invalid character '\\t' in string")]
    [InlineData("\"\u0001\"", "invalid character '\\x01' in string")]
    [InlineData("[1,]", "invalid character ']' looking for beginning of value")]
    [InlineData("{\"a\":1,}", "invalid character '}' looking for beginning of object key string")]
    [InlineData("'a'", "invalid character '\\'' looking for beginning of value")]
    [InlineData("\uFEFF1", "invalid character '\\ufeff' looking for beginning of value")]
    [InlineData("1e400", "json: cannot unmarshal number 1e400 into Go value of type float64")]
    [InlineData("-1e400", "json: cannot unmarshal number -1e400 into Go value of type float64")]
    public void TestWhatCannotBeReadIsSaidAsGoSaysIt(string input, string want)
    {
        Assert.Equal(want, Assert.Throws<json.Error>(() => json.Unmarshal(input)).Message);
    }

    public static TheoryData<byte[], string> InvalidBytes => new()
    {
        { [0x80], "invalid character '\\x80' looking for beginning of value" },
        { [(byte)'[', 0xff, (byte)']'], "invalid character '\\xff' looking for beginning of value" },
    };

    [Theory]
    [MemberData(nameof(InvalidBytes))]
    public void TestABytesThatIsNoCharacterIsSaidAsGoSaysIt(byte[] input, string want)
    {
        Assert.Equal(want, Assert.Throws<json.Error>(() => json.Unmarshal(input)).Message);
    }

    [Theory]
    [InlineData("1e-400", "0")]
    [InlineData("123456789012345678901234567890", "1.2345678901234568e+29")]
    [InlineData("0.1", "0.1")]
    [InlineData("1E2", "100")]
    [InlineData("-0", "-0")]
    [InlineData("[1.5e300, 1e-320]", "[1.5e+300,1e-320]")]
    [InlineData("{\"a\":1,\"a\":2}", "{\"a\":2}")]
    [InlineData("\"\\ud800\"", "\"\uFFFD\"")]
    [InlineData("\"\\ud800A\"", "\"\uFFFDA\"")]
    [InlineData("\"\\ud83d\\ude00\"", "\"\U0001F600\"")]
    [InlineData("\"\\udc00\"", "\"\uFFFD\"")]
    [InlineData("\"\\u0000\"", "\"\\u0000\"")]
    [InlineData(" {\"b\":[true,false,null]} ", "{\"b\":[true,false,null]}")]
    [InlineData("\t[1]\r\n", "[1]")]
    public void TestWhatIsReadIsWrittenBackAsGoWritesIt(string input, string want)
    {
        Assert.Equal(want, text(json.Marshal(json.Unmarshal(input))));
    }

    public static TheoryData<byte[], string> BrokenUTF8 => new()
    {
        // Each byte that starts no character is U+FFFD, written as it is (not as \ufffd).
        { [(byte)'{', (byte)'"', (byte)'a', (byte)'"', (byte)':', (byte)'"', 0xff, (byte)'"', (byte)'}'], "{\"a\":\"\uFFFD\"}" },
        { [(byte)'"', 0xed, 0xa0, 0x80, (byte)'"'], "\"\uFFFD\uFFFD\uFFFD\"" },
        { [(byte)'"', 0xe2, 0x82, (byte)'"'], "\"\uFFFD\uFFFD\"" },
        { [(byte)'"', 0xf0, 0x9f, 0x98, (byte)'"'], "\"\uFFFD\uFFFD\uFFFD\"" },
    };

    [Theory]
    [MemberData(nameof(BrokenUTF8))]
    public void TestBrokenUTF8IsReadAsGoReadsIt(byte[] input, string want)
    {
        Assert.Equal(want, text(json.Marshal(json.Unmarshal(input))));
    }

    [Fact]
    public void TestValidIsGosValid()
    {
        Assert.True(json.Valid("1"u8));
        Assert.False(json.Valid("{\"a\":\"\\xff\"}"u8));
        Assert.True(json.Valid([(byte)'"', 0xff, (byte)'"']));
        Assert.False(json.Valid("[1,]"u8));
    }

    [Theory]
    [InlineData("<>&", "\"<>&\"", "\"\\u003c\\u003e\\u0026\"")]
    [InlineData("a\u2028b\u2029c", "\"a\\u2028b\\u2029c\"", "\"a\\u2028b\\u2029c\"")]
    [InlineData("\u0000\u0001\b\t\n\u000b\f\r\u001f\u007f", "\"\\u0000\\u0001\\b\\t\\n\\u000b\\f\\r\\u001f\u007f\"", "\"\\u0000\\u0001\\b\\t\\n\\u000b\\f\\r\\u001f\u007f\"")]
    [InlineData("\"\\/", "\"\\\"\\\\/\"", "\"\\\"\\\\/\"")]
    [InlineData("\u00e9\U0001F600\u65e5\u672c", "\"\u00e9\U0001F600\u65e5\u672c\"", "\"\u00e9\U0001F600\u65e5\u672c\"")]
    public void TestStringsAreWrittenAsGoWritesThem(string input, string stringify, string marshal)
    {
        Assert.Equal(stringify, text(json.Stringify(input)));
        Assert.Equal(marshal, text(json.Marshal(input)));
    }

    // A C# string holds what a Go string cannot: an unpaired surrogate. It is written as U+FFFD, as Go writes a byte that
    // starts no character.
    [Fact]
    public void TestAnUnpairedSurrogateIsWrittenAsUFFFD()
    {
        string input = "a" + (char)0xD800 + "b";
        Assert.Equal("\"a\uFFFDb\"", text(json.Stringify(input)));
        Assert.Equal("\"a\uFFFDb\"", text(json.Marshal(input)));
    }

    [Theory]
    [InlineData(1.0, "1")]
    [InlineData(0.0, "0")]
    [InlineData(-0.0, "-0")]
    [InlineData(1e20, "100000000000000000000")]
    [InlineData(1e21, "1e+21")]
    [InlineData(123456789.0, "123456789")]
    [InlineData(1e-6, "0.000001")]
    [InlineData(1e-7, "1e-7")]
    [InlineData(1.5e-7, "1.5e-7")]
    [InlineData(1.23e-10, "1.23e-10")]
    [InlineData(5e-324, "5e-324")]
    [InlineData(1.7976931348623157e308, "1.7976931348623157e+308")]
    [InlineData(0.1, "0.1")]
    [InlineData(100.5, "100.5")]
    [InlineData(-2.5e30, "-2.5e+30")]
    [InlineData(1e100, "1e+100")]
    [InlineData(1.2345678901234567e19, "12345678901234567000")]
    [InlineData(-5.0, "-5")]
    [InlineData(9007199254740992.0, "9007199254740992")]
    public void TestNumbersAreWrittenAsGoWritesThem(double f, string want)
    {
        Assert.Equal(want, text(json.Marshal(f)));
        // System.Text.Json writes them alike (json.FloatConverter), for the typed values.
        Assert.Equal(want, JsonSerializer.Serialize(f, json.Options.Html()));
    }

    [Theory]
    [InlineData(double.NaN, "json: unsupported value: NaN")]
    [InlineData(double.PositiveInfinity, "json: unsupported value: +Inf")]
    public void TestWhatIsNoNumberOfJSONIsRefused(double f, string want)
    {
        Assert.Equal(want, Assert.Throws<json.Error>(() => json.Marshal(f)).Message);
    }

    [Fact]
    public void TestOtherValuesAreWrittenAsGoWritesThem()
    {
        var keys = new Dictionary<string, object?>
        {
            ["b"] = 1L, ["a"] = 2L, ["\u00e9"] = 3L, ["Z"] = 4L, ["\U0001F600"] = 5L, ["\uffff"] = 6L, ["aa"] = 7L, [""] = 8L,
        };
        // A map's keys in the order of their UTF-8 bytes.
        Assert.Equal("{\"\":8,\"Z\":4,\"a\":2,\"aa\":7,\"b\":1,\"\u00e9\":3,\"\uffff\":6,\"\U0001F600\":5}", text(json.Marshal(keys)));
        Assert.Equal("[null,true,\"x\"]", text(json.Marshal(new List<object?> { null, true, "x" })));
        Assert.Equal("null", text(json.Marshal(null)));
        Assert.Equal("[]", text(json.Marshal(new List<string>())));
        Assert.Equal("\"aGk=\"", text(json.Marshal(new byte[] { 0x68, 0x69 })));
        // A RawMessage is written compacted; one that is not JSON is an error.
        Assert.Equal("{\"a\":[1,2]}", text(json.Marshal(json.RawMessage.Of(" { \"a\" : [ 1 , 2 ] } "))));
        Assert.Equal("json: error calling MarshalJSON for type *jsontext.Value: invalid character 'b' looking for beginning of object key string",
            Assert.Throws<json.Error>(() => json.Marshal(json.RawMessage.Of("{bad}"))).Message);
        // System.Text.Json writes a string with Marshal's escapes too.
        Assert.Equal("\"\\u003c\\u2028\\u003e\"", JsonSerializer.Serialize("<\u2028>", json.Options.Html()));
        Assert.Equal("\"<\\u2028>\"", JsonSerializer.Serialize("<\u2028>", json.Options.Plain()));
    }
}
