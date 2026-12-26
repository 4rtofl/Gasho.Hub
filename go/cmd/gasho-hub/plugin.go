// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
)

// plugin is `plugin add|list|remove` (plugin in src/main.rs of the Rust gasho-hub): it changes the plugins folder; a
// running Gasho server notices at once.
func plugin(args []string) int {
	dir := config.PluginsDir()
	fail := func(message string) int {
		fmt.Fprintln(os.Stderr, message)
		return 1
	}
	value := func(m *plugins.Object, k string) string {
		v, _ := m.Get(k)
		s, _ := v.(string)
		return s
	}
	what := ""
	if len(args) > 0 {
		what = args[0]
	}
	switch what {
	case "add":
		link := slices.Contains(args[1:], "--link")
		i := slices.IndexFunc(args[1:], func(a string) bool { return !strings.HasPrefix(a, "--") })
		if i < 0 {
			return fail(usage)
		}
		// path.resolve: absolute, with "." and ".." taken out as written (links are not followed).
		from, err := filepath.Abs(args[1+i])
		if err != nil {
			return fail(err.Error())
		}
		read, err := plugins.ReadPluginFolder(from, "")
		if err != nil {
			return fail(from + ": " + err.Error())
		}
		id, name, version := value(read.Manifest, "id"), value(read.Manifest, "name"), value(read.Manifest, "version")
		target := filepath.Join(dir, id)
		real, err := filepath.EvalSymlinks(from)
		if err != nil {
			return fail(err.Error())
		}
		if deletedByAdd(real, target, link) {
			return fail(fmt.Sprintf("%s: adding it would delete it, since it is in the folder to be replaced (%s). "+
				"Nothing was changed. Move it out of the plugins folder (%s), then add it from there.", from, target, dir))
		}
		err = func() error {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			// Built aside and then swapped in, so that the Gasho server never reads a half-copied plugin.
			tmp := filepath.Join(dir, fmt.Sprintf(".%s-%d", id, os.Getpid()))
			_ = os.RemoveAll(tmp)
			var err error
			if link {
				err = os.Symlink(real, tmp)
			} else {
				err = copyFolder(from, tmp)
			}
			if err != nil {
				return err
			}
			return plugins.SwapPluginFolder(dir, id, tmp)
		}()
		if err != nil {
			return fail(err.Error())
		}
		if link {
			fmt.Printf("linked %s %s (%s) in %s -> %s\n", name, version, id, target, real)
		} else {
			fmt.Printf("installed %s %s (%s) in %s\n", name, version, id, target)
		}
		return 0
	case "list":
		var names []string
		list, _ := os.ReadDir(dir)
		for _, d := range list {
			if !strings.HasPrefix(d.Name(), ".") {
				names = append(names, d.Name())
			}
		}
		slices.Sort(names)
		if len(names) == 0 {
			fmt.Printf("no plugins in %s\n", dir)
		}
		for _, n := range names {
			folder := filepath.Join(dir, n)
			st, err := os.Lstat(folder)
			linked := err == nil && st.Mode()&fs.ModeSymlink != 0
			real, err := filepath.EvalSymlinks(folder)
			shown, to := "", "?"
			if err != nil {
				shown = "error: the link points nowhere"
			} else {
				to = real
				if read, err := plugins.ReadPluginFolder(real, n); errors.Is(err, plugins.ErrOldMake) {
					shown = fmt.Sprintf("%s %s: error: %s", value(read.Manifest, "name"), value(read.Manifest, "version"), plugins.OldMakeNotRun)
				} else if err != nil {
					shown = "error: " + err.Error()
				} else {
					shown = fmt.Sprintf("%s %s (%s)", value(read.Manifest, "name"), value(read.Manifest, "version"), read.Hash)
				}
			}
			tail := ""
			if linked {
				tail = "  [link -> " + to + "]"
			}
			fmt.Printf("%-20s %s%s\n", n, shown, tail)
		}
		return 0
	case "remove":
		if len(args) < 2 || args[1] == "" || strings.Contains(args[1], "/") || strings.HasPrefix(args[1], ".") {
			return fail(usage)
		}
		id := args[1]
		removed, err := plugins.RemovePluginFolder(dir, id)
		if err != nil {
			return fail(err.Error())
		}
		if !removed {
			return fail(fmt.Sprintf("no plugin %s in %s", id, dir))
		}
		if err := forgetPlugin(config.DBFile(), id); err != nil {
			return fail(err.Error())
		}
		fmt.Printf("removed %s\n", id)
		return 0
	default:
		return fail(usage)
	}
}

// deletedByAdd tells whether replacing target (the plugin's folder) deletes real (the folder to add, its links
// followed): it is in target, or it is target and is linked (a copy of it is made before target is removed). When target
// is a link, only the link is removed. The folders are compared as files, not by their paths: on macOS one folder has
// paths that differ in upper and lower case.
func deletedByAdd(real, target string, link bool) bool {
	replaced, err := os.Lstat(target)
	if err != nil || !replaced.IsDir() {
		return false
	}
	for folder := real; ; folder = filepath.Dir(folder) {
		if st, err := os.Stat(folder); err == nil && os.SameFile(st, replaced) {
			return link || folder != real
		}
		if folder == filepath.Dir(folder) {
			return false
		}
	}
}

// forgetPlugin forgets what hub.db (dbFile, opened and migrated as the Gasho server opens it) keeps of a removed
// plugin.
func forgetPlugin(dbFile, id string) error {
	application, err := app.New(dbFile)
	if err != nil {
		return err
	}
	defer application.Close()
	ctx := context.Background()
	if _, err := app.Migrate(ctx, application); err != nil {
		return err
	}
	return plugins.Forget(application.Context(ctx), id)
}

// copyFolder copies a folder, the files links point at included (fs.cp with dereference).
func copyFolder(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	list, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, d := range list {
		src, dst := filepath.Join(from, d.Name()), filepath.Join(to, d.Name())
		st, err := os.Stat(src)
		if err != nil {
			return err
		}
		if st.IsDir() {
			err = copyFolder(src, dst)
		} else {
			err = copyFile(src, dst, st.Mode().Perm())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string, mode fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
