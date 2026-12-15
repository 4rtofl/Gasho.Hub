// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

namespace Gasho.Hub.Json;

using System.Globalization;
using System.Text;

/// <summary>Numbers as Go writes them.</summary>
public static class GoFloat
{
    /// <summary>A float as encoding/json writes it (ES6's Number to String): the shortest digits that read back as it,
    /// as a decimal (strconv 'f') between 1e-6 and 1e21, else with an exponent ('e', its leading zero dropped: 1e-7).
    /// bits is 64 for a float64, 32 for a float32.</summary>
    public static string Format(double f, int bits)
    {
        double abs = Math.Abs(f);
        bool exponent = false;
        if (abs != 0)
        {
            if (bits == 64)
            {
                exponent = abs < 1e-6 || abs >= 1e21;
            }
            else
            {
                float a = (float)abs;
                exponent = a < 1e-6f || a >= 1e21f;
            }
        }
        var (negative, digits, point) = Shortest(f, bits);
        var b = new StringBuilder(32);
        if (negative)
        {
            b.Append('-');
        }
        if (!exponent)
        {
            // %f: point is where the decimal point goes in digits.
            if (point <= 0)
            {
                b.Append("0.").Append('0', -point).Append(digits);
            }
            else if (point >= digits.Length)
            {
                b.Append(digits).Append('0', point - digits.Length);
            }
            else
            {
                b.Append(digits, 0, point).Append('.').Append(digits, point, digits.Length - point);
            }
            return b.ToString();
        }
        b.Append(digits[0]);
        if (digits.Length > 1)
        {
            b.Append('.').Append(digits, 1, digits.Length - 1);
        }
        int e = point - 1;
        b.Append('e').Append(e < 0 ? '-' : '+');
        // strconv writes at least two digits; encoding/json takes the leading zero of e-07 away, not of e+07.
        int n = Math.Abs(e);
        if (n < 10 && e >= 0)
        {
            b.Append('0');
        }
        b.Append(n.ToString(CultureInfo.InvariantCulture));
        return b.ToString();
    }

    /// <summary>strconv.FormatFloat(f, 'g', -1, 64), as %v writes a float64: the shortest digits, with an exponent
    /// when it is below -4 or 6 and above (1e+06, 1.5e-05, 123456); NaN, +Inf, -Inf.</summary>
    public static string FormatG(double f)
    {
        if (double.IsNaN(f))
        {
            return "NaN";
        }
        if (double.IsInfinity(f))
        {
            return f > 0 ? "+Inf" : "-Inf";
        }
        var (negative, digits, point) = Shortest(f, 64);
        int exp = point - 1;
        var b = new StringBuilder(32);
        if (negative)
        {
            b.Append('-');
        }
        if (exp < -4 || exp >= 6)
        {
            b.Append(digits[0]);
            if (digits.Length > 1)
            {
                b.Append('.').Append(digits, 1, digits.Length - 1);
            }
            b.Append('e').Append(exp < 0 ? '-' : '+');
            int n = Math.Abs(exp);
            if (n < 10)
            {
                b.Append('0');
            }
            b.Append(n.ToString(CultureInfo.InvariantCulture));
            return b.ToString();
        }
        if (point <= 0)
        {
            b.Append("0.").Append('0', -point).Append(digits);
        }
        else if (point >= digits.Length)
        {
            b.Append(digits).Append('0', point - digits.Length);
        }
        else
        {
            b.Append(digits, 0, point).Append('.').Append(digits, point, digits.Length - point);
        }
        return b.ToString();
    }

    /// <summary>The shortest decimal digits of f that read back as it (no leading or trailing zeros; "0" for zero), and
    /// where the decimal point goes in them.</summary>
    static (bool Negative, string Digits, int Point) Shortest(double f, int bits)
    {
        bool negative = double.IsNegative(f);
        string r = bits == 64
            ? Math.Abs(f).ToString("R", CultureInfo.InvariantCulture)
            : Math.Abs((float)f).ToString("R", CultureInfo.InvariantCulture);
        if (r == "0")
        {
            return (negative, "0", 1);
        }
        int exp = 0;
        int e = r.IndexOf('E', StringComparison.Ordinal);
        string mantissa = r;
        if (e >= 0)
        {
            exp = int.Parse(r.AsSpan(e + 1), NumberStyles.AllowLeadingSign, CultureInfo.InvariantCulture);
            mantissa = r[..e];
        }
        int dot = mantissa.IndexOf('.', StringComparison.Ordinal);
        string whole = dot >= 0 ? mantissa[..dot] : mantissa;
        string fraction = dot >= 0 ? mantissa[(dot + 1)..] : "";
        string digits = whole + fraction;
        int point = whole.Length + exp;
        int lead = 0;
        while (lead < digits.Length - 1 && digits[lead] == '0')
        {
            lead++;
        }
        digits = digits[lead..];
        point -= lead;
        digits = digits.TrimEnd('0');
        if (digits.Length == 0)
        {
            return (negative, "0", 1);
        }
        return (negative, digits, point);
    }
}
