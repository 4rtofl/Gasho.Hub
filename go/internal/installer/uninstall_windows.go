// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package installer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// CanUninstall says whether this system has `uninstall`.
const CanUninstall = true

// Uninstall is `uninstall` (4rtofl/Gasho.Hub#469): it ends gasho-hub and takes away what starts it, its folder on the
// PATH, its versions and what can be made again. The registrations (hub.db), the plugins with what they keep, and
// hub.env stay, for gasho-hub installed again.
func Uninstall(l install.Layout) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	if err := service.Remove(l.Root); err != nil {
		return fmt.Errorf("could not stop gasho-hub; nothing else was removed: %v", err)
	}
	fmt.Println("gasho-hub is stopped, and the sign-in starts it no more")
	if err := sys.RemoveFromPath(l.Current); err != nil {
		fmt.Printf("could not take %s from PATH: %v\n", l.Current, err)
	}
	aside, err := moveAside(install.ThisProgram(), l)
	if err != nil {
		return err
	}
	if aside != "" {
		defer removeLater(aside)
	}
	if err := removeLayout(l); err != nil {
		return fmt.Errorf("could not remove all of %s; end the programs that use it and remove it by hand: %v", l.Root, err)
	}
	// Only where gasho-hub puts them itself: a folder the user chose may hold more.
	for env, dir := range map[string]string{"GASHO_PLUGIN_CACHE": cfg.PluginCacheDir, "GASHO_PLUGIN_HOST_CACHE": cfg.PluginHostCacheDir} {
		if _, chosen := os.LookupEnv(env); !chosen {
			_ = os.RemoveAll(dir)
		}
	}
	fmt.Printf("removed %s\n", l.Root)
	fmt.Println("kept, for gasho-hub installed again (remove them by hand if they are not needed):")
	for _, path := range []string{cfg.DBFile, cfg.PluginsDir, cfg.PluginDataDir, config.EnvFile(os.Getenv)} {
		if _, err := os.Stat(path); path != "" && err == nil {
			fmt.Println("  " + path)
		}
	}
	return nil
}

// moveAside moves this program, when it is in the folder to remove, out of it: Windows lets a program that runs be
// renamed, on the same disk, and not removed. It returns where it is.
func moveAside(program string, l install.Layout) (string, error) {
	root, err := sys.RealPath(l.Root)
	if err != nil {
		return "", nil
	}
	if rel, err := filepath.Rel(root, program); err != nil || !filepath.IsLocal(rel) {
		return "", nil
	}
	name := fmt.Sprintf("gasho-hub-removed-%d.exe", os.Getpid())
	var failed error
	for _, dir := range []string{os.TempDir(), filepath.Dir(root)} {
		to := filepath.Join(dir, name)
		if err := os.Rename(program, to); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		return to, nil
	}
	return "", failed
}

// removeLater removes file, this program, once it has ended.
func removeLater(file string) {
	quoted := strings.ReplaceAll(file, "'", "''")
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf("Wait-Process -Id %d -ErrorAction SilentlyContinue; Remove-Item -LiteralPath '%s' -Force", os.Getpid(), quoted))
	c.Dir = os.TempDir()
	if err := sys.StartApart(c); err != nil {
		fmt.Printf("remove %s by hand\n", file)
	}
}

// removeLayout removes what gasho-hub puts in its folder, and the folder when nothing else is in it. A file is tried
// again for a while: a program that ended, or an antivirus, may have it for a moment.
func removeLayout(l install.Layout) error {
	all := []string{l.Current, l.Versions, l.UpdateFile, l.TrialFile, l.RollbackFile, l.LastErrorFile}
	for _, name := range []string{keeper.ServiceFile, keeper.ServiceFile + ".bak", keeper.LogFile, keeper.LogFile + ".1", keeper.PidFile} {
		all = append(all, filepath.Join(l.Root, name))
	}
	entries, _ := os.ReadDir(l.Root)
	for _, e := range entries {
		// What an update or a check cut off left.
		if strings.HasPrefix(e.Name(), ".check-db") || strings.HasSuffix(e.Name(), ".tmp") {
			all = append(all, filepath.Join(l.Root, e.Name()))
		}
	}
	until := time.Now().Add(10 * time.Second)
	for {
		var failed error
		for _, path := range all {
			failed = errors.Join(failed, os.RemoveAll(path))
		}
		if failed == nil {
			if err := os.Remove(l.Root); err != nil && !errors.Is(err, fs.ErrNotExist) {
				fmt.Printf("left %s, which holds other files: %v\n", l.Root, errText(err))
			}
			return nil
		}
		if !time.Now().Before(until) {
			return failed
		}
		time.Sleep(200 * time.Millisecond)
	}
}
