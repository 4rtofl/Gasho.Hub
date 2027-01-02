// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package installer

import (
	"fmt"
	"os"
	"runtime"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// ownFolders: a user's folders are as the umask made them.
func ownFolders(install.Layout, config.Config) error { return nil }

// linkAndPath has a shell find gasho-hub: ~/.local/bin/gasho-hub, and the line that puts its folder on PATH.
func linkAndPath(l install.Layout, home string) error {
	link, taken, err := LinkBin(l, home)
	if err != nil {
		return fmt.Errorf("%s: %v", BinDir(home), errText(err))
	}
	if taken {
		fmt.Printf("left %s as it is (it is not a link); run %s instead\n", link, install.BinaryIn(l.Current))
	} else {
		fmt.Printf("linked %s to %s\n", link, install.BinaryIn(l.Current))
	}
	bin := BinDir(home)
	if !OnPath(bin, os.Getenv("PATH")) {
		rc, line := RCFor(home, os.Getenv("SHELL"), os.Getenv("ZDOTDIR"), runtime.GOOS == "darwin")
		switch added, err := AddLine(rc, line); {
		case err != nil:
			fmt.Printf("could not add %s to PATH in %s: %v\n", bin, rc, errText(err))
		case added:
			fmt.Printf("added %s to PATH in %s\n", bin, rc)
		default:
			fmt.Printf("%s puts %s on PATH already\n", rc, bin)
		}
		fmt.Printf("open a new shell to use gasho-hub (or run: %s)\n", line)
	}
	return nil
}
