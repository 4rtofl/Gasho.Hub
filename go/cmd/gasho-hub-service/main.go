// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build windows

// gasho-hub-service keeps gasho-hub running on Windows (package keeper): what the sign-in starts, with the service's
// file as its argument. It is built without a window (-H windowsgui); what it says is in the log beside that file.
package main

import (
	"os"
	"sync"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

func main() {
	defer hublog.Crash()
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	stop := make(chan struct{})
	if err := sys.OnTold(hublog.Crash, sync.OnceFunc(func() { close(stop) })); err != nil {
		os.Exit(3)
	}
	// One that runs already is the one that the sign-in would start.
	if err := keeper.Run(keeper.Options{File: os.Args[1]}, stop); err != nil && err != keeper.ErrRunning {
		os.Exit(1)
	}
}
