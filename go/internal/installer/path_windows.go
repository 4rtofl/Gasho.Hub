// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package installer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// ownFolders has the folders of Gasho's that hold the registrations be this user's alone, those there before too: the
// one of hub.db and the plugins, gasho-hub's, and the one of hub.env. One there before that the user chose
// (GASHO_HUB_HOME) is left as it is, as others may use it too: what gasho-hub puts in it is made this user's alone by
// itself (sys.MkdirAll, sys.SetLink, sys.OwnFiles), and it is refused where that is not enough (usable).
func ownFolders(l install.Layout, _ config.Config) error {
	folders := []string{filepath.Join(sys.DataDir(os.Getenv), "gasho"), filepath.Join(install.HomeDir(), ".config", "gasho")}
	if _, err := os.Stat(l.Root); chosen(l) && err == nil {
		if err := usable(l); err != nil {
			return err
		}
	} else {
		folders = append(folders, l.Root)
	}
	for _, dir := range folders {
		if err := sys.OwnDir(dir); err != nil {
			return fmt.Errorf("%s: %v", dir, errText(err))
		}
	}
	return nil
}

// chosen says whether the user chose the folder: it is not the one that is gasho-hub's alone.
func chosen(l install.Layout) bool {
	return !strings.EqualFold(filepath.Clean(l.Root), filepath.Clean(install.DefaultRoot()))
}

// usable says why gasho-hub cannot be in a folder that the user chose, which may hold more: others could put a program
// of theirs in the place of gasho-hub's, or what has the names gasho-hub uses is not gasho-hub's.
func usable(l install.Layout) error {
	refuse := func(path, why string) error {
		return fmt.Errorf("%s %s, so gasho-hub cannot be put in %s; nothing was changed. Choose a folder that is not there yet in GASHO_HUB_HOME", path, why, l.Root)
	}
	if may, err := sys.OthersMayReplace(l.Root); err != nil {
		return fmt.Errorf("%s: %v", l.Root, errText(err))
	} else if may {
		return refuse(l.Root, "lets other users remove or replace what is in it")
	}
	ours, others := inVersions(l)
	for _, name := range others {
		// An update removes the versions no longer used.
		if install.IsVersion(name) {
			return refuse(install.VersionDir(l, name), "is not gasho-hub's")
		}
	}
	here := len(ours) > 0 || len(others) == 0
	if st, err := os.Lstat(l.Versions); err != nil || !st.IsDir() {
		here = false
	}
	for _, path := range append([]string{l.Versions, l.Current}, filesIn(l)...) {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if !here || path == l.Current && !sys.IsLink(path) || filepath.Base(path) == keeper.ServiceFile && !runsGashoHub(path) {
			return refuse(path, "is there already, and is not gasho-hub's")
		}
		if own, err := sys.Own(path); err != nil {
			return fmt.Errorf("%s: %v", path, errText(err))
		} else if !own {
			return refuse(path, "is open to other users")
		}
	}
	return nil
}

// filesIn are the files that gasho-hub has in its folder.
func filesIn(l install.Layout) []string {
	files := []string{l.UpdateFile, l.TrialFile, l.RollbackFile, l.LastErrorFile}
	for _, name := range []string{keeper.ServiceFile, keeper.ServiceFile + ".bak", keeper.LogFile, keeper.LogFile + ".1", keeper.PidFile} {
		files = append(files, filepath.Join(l.Root, name))
	}
	return files
}

// runsGashoHub says whether file is a service's file of gasho-hub's.
func runsGashoHub(file string) bool {
	text, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	argv, ok := service.Argv(string(text))
	return ok && len(argv) == 2 && strings.EqualFold(filepath.Base(argv[0]), install.Program) && argv[1] == "start"
}

// leftover is the name of what an update or an install cut off leaves in `versions` (selfupdate.StagingDir, and
// sys.RemoveTree of one).
var leftover = regexp.MustCompile(`^\.(removing-\.?)?\d+\.\d+\.\d+`)

// inVersions is what is in the folder `versions`: gasho-hub's, and what is not.
func inVersions(l install.Layout) (ours, others []string) {
	entries, _ := os.ReadDir(l.Versions)
	for _, e := range entries {
		if leftover.MatchString(e.Name()) || e.IsDir() && install.IsVersion(e.Name()) && holdsVersion(install.VersionDir(l, e.Name())) {
			ours = append(ours, e.Name())
		} else {
			others = append(others, e.Name())
		}
	}
	return ours, others
}

// holdsVersion says whether dir holds a version of gasho-hub, or what is left of one.
func holdsVersion(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && (len(entries) == 0 || slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return slices.Contains([]string{install.Program, install.Keeper, install.PluginHost}, e.Name())
	}))
}

// linkAndPath has a terminal find gasho-hub: the folder of `current` is on this user's PATH.
func linkAndPath(l install.Layout, _ string) error {
	added, err := sys.AddToPath(l.Current)
	switch {
	case err != nil:
		fmt.Printf("could not add %s to PATH: %v\n", l.Current, err)
	case added:
		fmt.Printf("added %s to PATH; open a new terminal to use gasho-hub\n", l.Current)
	}
	return nil
}
