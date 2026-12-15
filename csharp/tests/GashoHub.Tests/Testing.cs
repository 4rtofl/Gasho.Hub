// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the tests share: the environment set for one test (Go's t.Setenv), a folder of its own (t.TempDir), and the
// repository's folder.

namespace Gasho.Hub.Tests;

using System.Reflection;

/// <summary>The tests that change the environment: one at a time, none beside them.</summary>
[CollectionDefinition(Name, DisableParallelization = true)]
public sealed class EnvCollection
{
    public const string Name = "environment";
}

/// <summary>t.Setenv and t.TempDir: what a test sets back as it ends (Dispose).</summary>
public sealed class T : IDisposable
{
    readonly List<(string Name, string? Value)> env = [];
    readonly List<string> dirs = [];

    /// <summary>Sets name for this test (os.Unsetenv for null); it is set back as the test ends.</summary>
    public void Setenv(string name, string? value)
    {
        env.Add((name, Environment.GetEnvironmentVariable(name)));
        Environment.SetEnvironmentVariable(name, value);
    }

    /// <summary>A new empty folder, removed as the test ends.</summary>
    public string TempDir()
    {
        string dir = Path.Combine(Path.GetTempPath(), "gasho-hub-test-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(dir);
        dirs.Add(dir);
        return dir;
    }

    public void Dispose()
    {
        for (int i = env.Count - 1; i >= 0; i--)
        {
            Environment.SetEnvironmentVariable(env[i].Name, env[i].Value);
        }
        foreach (var dir in dirs)
        {
            try
            {
                Directory.Delete(dir, recursive: true);
            }
            catch (IOException)
            {
            }
        }
    }

    /// <summary>The repository's folder (Go's tests read tests/schema from it).</summary>
    public static string Root() =>
        typeof(T).Assembly.GetCustomAttributes<AssemblyMetadataAttribute>().First(a => a.Key == "RepositoryRoot").Value!;
}
