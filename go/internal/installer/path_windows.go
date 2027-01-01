// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package installer

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// ownFolders has the folders of Gasho's that hold the registrations be this user's alone, those there before too: the
// one of hub.db and the plugins, gasho-hub's, and the one of hub.env. One the user chose elsewhere is left as it is
// (the files in it are made this user's: sys.OwnFiles).
func ownFolders(l install.Layout, cfg config.Config) error {
	folders := []string{filepath.Join(sys.DataDir(os.Getenv), "gasho"), l.Root, filepath.Join(install.HomeDir(), ".config", "gasho")}
	for _, dir := range folders {
		if err := sys.OwnDir(dir); err != nil {
			return fmt.Errorf("%s: %v", dir, errText(err))
		}
	}
	return nil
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
