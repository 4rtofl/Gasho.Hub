// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package installer

import (
	"errors"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// CanUninstall says whether this system has `uninstall`.
const CanUninstall = false

// Uninstall is `uninstall`, which Windows alone has.
func Uninstall(install.Layout) error { return errors.New("only on Windows") }
