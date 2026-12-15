// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What beta.Parse's json.NewDecoder(bytes.NewReader(data)) with DisallowUnknownFields does in Decode(&l) (go/internal/
// beta/beta.go; Go 1.27's encoding/json, on json v2 with v1's options), without reflection: the first JSON value is read
// (what follows it is not looked at), its keys are matched to the fields as strings.EqualFold matches them, a key given
// twice is decoded again into what the first one made (an array into the elements it had, an object into the struct
// or map), and the first error in the order of the text is told, in Go's words. The words of a syntax error are those
// of json.Unmarshal (Scanner), with "unexpected EOF" for a value cut short, as a Decoder says.

namespace Gasho.Hub.Beta;

using Gasho.Hub.Json;

public static partial class beta
{
    sealed class decoder(byte[] data)
    {
        // Here, not in beta: Defined is read as beta is initialized, which may be before beta's fields of another file.
        static readonly string[] listFields = ["features", "concluded"];
        static readonly string[] featureFields = ["id", "name", "description", "epic", "judge", "status", "default", "requires"];
        static readonly string[] concludedFields = ["id", "name", "description", "epic", "judge", "result", "reason", "plugin"];

        int i;

        // The elements of each slice as decoding into it again finds them (a slice's backing array, within its capacity).
        List<Feature> featureSlots = [];
        List<Concluded> concludedSlots = [];

        public List List()
        {
            var (start, end) = first();
            i = start;
            var l = new List();
            switch (data[i])
            {
                case (byte)'n':
                    return l;
                case (byte)'{':
                    members(key =>
                    {
                        switch (match(key, listFields))
                        {
                            case "features":
                                l.Features = features(key)!;
                                break;
                            case "concluded":
                                l.Concluded = concluded(key)!;
                                break;
                            default:
                                throw new GoError($"json: unknown field {quote(key)}");
                        }
                    });
                    return l;
                default:
                    throw typeError(null, "beta.List");
            }
        }

        List<Feature>? features(string path)
        {
            if (skipNull())
            {
                featureSlots = [];
                return null;
            }
            if (data[i] != '[')
            {
                throw typeError(path, "[]beta.Feature");
            }
            int n = 0;
            elements(k =>
            {
                var f = k < featureSlots.Count ? featureSlots[k] : newFeature();
                f = feature(f, $"{path}.{k}");
                if (k < featureSlots.Count)
                {
                    featureSlots[k] = f;
                }
                else
                {
                    featureSlots.Add(f);
                }
                n = k + 1;
            });
            if (n == 0)
            {
                // An empty array is a new empty slice.
                featureSlots = [];
            }
            return featureSlots[..n];
        }

        static Feature newFeature() => new() { ID = "", Name = "", Description = "", Epic = "", Judge = "", Status = "" };

        Feature feature(Feature f, string path)
        {
            if (skipNull())
            {
                return f;
            }
            if (data[i] != '{')
            {
                throw typeError(path, "beta.Feature");
            }
            members(key =>
            {
                string at = $"{path}.{key}";
                switch (match(key, featureFields))
                {
                    case "id":
                        f.ID = str(at) ?? f.ID;
                        break;
                    case "name":
                        f.Name = str(at) ?? f.Name;
                        break;
                    case "description":
                        f.Description = str(at) ?? f.Description;
                        break;
                    case "epic":
                        f.Epic = str(at) ?? f.Epic;
                        break;
                    case "judge":
                        f.Judge = str(at) ?? f.Judge;
                        break;
                    case "status":
                        f.Status = str(at) ?? f.Status;
                        break;
                    case "default":
                        f.Default = boolean(at) ?? f.Default;
                        break;
                    case "requires":
                        f.Requires = requires(f.Requires, at)!;
                        break;
                    default:
                        throw new GoError($"json: unknown field {quote(key)}");
                }
            });
            return f;
        }

        Dictionary<string, string>? requires(Dictionary<string, string>? m, string path)
        {
            if (skipNull())
            {
                return null;
            }
            if (data[i] != '{')
            {
                throw typeError(path, "map[string]string");
            }
            m ??= new Dictionary<string, string>(StringComparer.Ordinal);
            members(key => m[key] = str($"{path}.{key}") ?? "");
            return m;
        }

        List<Concluded>? concluded(string path)
        {
            if (skipNull())
            {
                concludedSlots = [];
                return null;
            }
            if (data[i] != '[')
            {
                throw typeError(path, "[]beta.Concluded");
            }
            int n = 0;
            elements(k =>
            {
                var c = k < concludedSlots.Count ? concludedSlots[k] : new Concluded
                {
                    ID = "", Name = "", Description = "", Epic = "", Judge = "", Result = "", Reason = "", Plugin = "",
                };
                c = oneConcluded(c, $"{path}.{k}");
                if (k < concludedSlots.Count)
                {
                    concludedSlots[k] = c;
                }
                else
                {
                    concludedSlots.Add(c);
                }
                n = k + 1;
            });
            if (n == 0)
            {
                concludedSlots = [];
            }
            return concludedSlots[..n];
        }

        Concluded oneConcluded(Concluded c, string path)
        {
            if (skipNull())
            {
                return c;
            }
            if (data[i] != '{')
            {
                throw typeError(path, "beta.Concluded");
            }
            members(key =>
            {
                string at = $"{path}.{key}";
                switch (match(key, concludedFields))
                {
                    case "id":
                        c.ID = str(at) ?? c.ID;
                        break;
                    case "name":
                        c.Name = str(at) ?? c.Name;
                        break;
                    case "description":
                        c.Description = str(at) ?? c.Description;
                        break;
                    case "epic":
                        c.Epic = str(at) ?? c.Epic;
                        break;
                    case "judge":
                        c.Judge = str(at) ?? c.Judge;
                        break;
                    case "result":
                        c.Result = str(at) ?? c.Result;
                        break;
                    case "reason":
                        c.Reason = str(at) ?? c.Reason;
                        break;
                    case "plugin":
                        c.Plugin = str(at) ?? c.Plugin;
                        break;
                    default:
                        throw new GoError($"json: unknown field {quote(key)}");
                }
            });
            return c;
        }

        /// <summary>A string; null for null (which leaves the field as it is).</summary>
        string? str(string path)
        {
            if (skipNull())
            {
                return null;
            }
            if (data[i] != '"')
            {
                throw typeError(path, "string");
            }
            return token();
        }

        /// <summary>A bool; null for null.</summary>
        bool? boolean(string path)
        {
            if (skipNull())
            {
                return null;
            }
            switch (data[i])
            {
                case (byte)'t':
                    i += 4;
                    return true;
                case (byte)'f':
                    i += 5;
                    return false;
            }
            throw typeError(path, "bool");
        }

        /// <summary>The field a key names: the one it is, else one it is as strings.EqualFold matches them; null for
        /// none.</summary>
        static string? match(string key, string[] fields)
        {
            foreach (var f in fields)
            {
                if (f == key)
                {
                    return f;
                }
            }
            foreach (var f in fields)
            {
                if (equalFold(key, f))
                {
                    return f;
                }
            }
            return null;
        }

        /// <summary>strings.EqualFold(key, field) for a field of lower-case ASCII letters: besides the letters' upper
        /// case, U+017F (ſ) is s and U+212A (K) is k.</summary>
        static bool equalFold(string key, string field)
        {
            int k = 0;
            foreach (char want in field)
            {
                if (k >= key.Length)
                {
                    return false;
                }
                int r = utf8.CodePoint(key, ref k);
                if (!(r == want || r == char.ToUpperInvariant(want) || (want == 's' && r == 0x17F) || (want == 'k' && r == 0x212A)))
                {
                    return false;
                }
            }
            return k == key.Length;
        }

        /// <summary>An *json.UnmarshalTypeError of the value at i, for the field path (from the List; null for the List
        /// itself).</summary>
        GoError typeError(string? path, string type)
        {
            string value = data[i] switch
            {
                (byte)'{' => "object",
                (byte)'[' => "array",
                (byte)'"' => "string",
                (byte)'t' or (byte)'f' => "bool",
                _ => "number",
            };
            if (path is null)
            {
                return new GoError($"json: cannot unmarshal {value} into Go value of type {type}");
            }
            // Go's heuristic: a path that ends in an index is not a struct field.
            string last = path[(path.LastIndexOf('.') + 1)..];
            string into = last != "" && !last.AsSpan().ContainsAnyExceptInRange('0', '9') ? "" : "Go struct field ";
            return new GoError($"json: cannot unmarshal {value} into {into}List.{path} of type {type}");
        }

        void space()
        {
            while (i < data.Length && data[i] is (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r')
            {
                i++;
            }
        }

        /// <summary>Moves past null (true), or to the value that is not null (false).</summary>
        bool skipNull()
        {
            space();
            if (data[i] == 'n')
            {
                i += 4;
                return true;
            }
            return false;
        }

        /// <summary>The string at i, as Go decodes it.</summary>
        string token()
        {
            int start = i;
            i = stringEnd(data, i);
            return (string)json.Unmarshal(data.AsSpan(start, i - start))!;
        }

        /// <summary>Each member of the object at i: its key, with i at its value, which each reads.</summary>
        void members(Action<string> each)
        {
            space();
            i++;
            space();
            if (data[i] == '}')
            {
                i++;
                return;
            }
            while (true)
            {
                space();
                string key = token();
                space();
                i++;
                each(key);
                space();
                if (data[i++] == '}')
                {
                    return;
                }
            }
        }

        /// <summary>Each element of the array at i: its index, with i at it, which each reads.</summary>
        void elements(Action<int> each)
        {
            space();
            i++;
            space();
            if (data[i] == ']')
            {
                i++;
                return;
            }
            for (int k = 0; ; k++)
            {
                space();
                each(k);
                space();
                if (data[i++] == ']')
                {
                    return;
                }
            }
        }

        /// <summary>Where the first JSON value of data is, checked; what a Decoder says of one that is not JSON.</summary>
        (int Start, int End) first()
        {
            space();
            if (i == data.Length)
            {
                throw new GoError("EOF");
            }
            int start = i;
            int end = valueEnd(data, start);
            var value = end < 0 ? data.AsSpan(start) : data.AsSpan(start, end - start);
            if (Scanner.Error(value) is { } error)
            {
                throw new GoError(error == Scanner.UnexpectedEnd ? "unexpected EOF" : error);
            }
            return (start, end);
        }

        /// <summary>Where the string at i ends (after its closing quote); data's length when it does not.</summary>
        static int stringEnd(byte[] data, int i)
        {
            for (i++; i < data.Length; i++)
            {
                if (data[i] == '\\')
                {
                    i++;
                }
                else if (data[i] == '"')
                {
                    return i + 1;
                }
            }
            return data.Length;
        }

        /// <summary>Where the value at start ends as a Decoder reads it; -1 for one that the end of data cuts short. A
        /// value that is not JSON ends where the scanner tells why (just after what is wrong).</summary>
        static int valueEnd(byte[] data, int start)
        {
            switch (data[start])
            {
                case (byte)'{' or (byte)'[':
                    int depth = 0;
                    for (int j = start; j < data.Length; j++)
                    {
                        switch (data[j])
                        {
                            case (byte)'"':
                                j = stringEnd(data, j) - 1;
                                break;
                            case (byte)'{' or (byte)'[':
                                depth++;
                                break;
                            case (byte)'}' or (byte)']':
                                if (--depth == 0)
                                {
                                    return j + 1;
                                }
                                break;
                        }
                    }
                    return -1;
                case (byte)'"':
                    int e = stringEnd(data, start);
                    return e == data.Length && (e - start < 2 || data[e - 1] != '"') ? -1 : e;
                case (byte)'t':
                    return literal(data, start, "true"u8);
                case (byte)'f':
                    return literal(data, start, "false"u8);
                case (byte)'n':
                    return literal(data, start, "null"u8);
                case (byte)'-' or (>= (byte)'0' and <= (byte)'9'):
                    return number(data, start);
                default:
                    return -1;
            }
        }

        static int literal(byte[] data, int start, ReadOnlySpan<byte> word)
        {
            for (int k = 0; k < word.Length; k++)
            {
                if (start + k == data.Length)
                {
                    return -1;
                }
                if (data[start + k] != word[k])
                {
                    return start + k + 1;
                }
            }
            return start + word.Length;
        }

        /// <summary>A number as JSON writes one: -?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?.</summary>
        static int number(byte[] data, int j)
        {
            bool digit(int k) => k < data.Length && data[k] is >= (byte)'0' and <= (byte)'9';
            // Past what is wrong, or -1 at the end of data.
            int wrong(int k) => k == data.Length ? -1 : k + 1;
            if (data[j] == '-')
            {
                j++;
            }
            if (!digit(j))
            {
                return wrong(j);
            }
            if (data[j] == '0')
            {
                j++;
            }
            else
            {
                while (digit(j))
                {
                    j++;
                }
            }
            if (j < data.Length && data[j] == '.')
            {
                j++;
                if (!digit(j))
                {
                    return wrong(j);
                }
                while (digit(j))
                {
                    j++;
                }
            }
            if (j < data.Length && data[j] is (byte)'e' or (byte)'E')
            {
                j++;
                if (j < data.Length && data[j] is (byte)'+' or (byte)'-')
                {
                    j++;
                }
                if (!digit(j))
                {
                    return wrong(j);
                }
                while (digit(j))
                {
                    j++;
                }
            }
            return j;
        }
    }
}
