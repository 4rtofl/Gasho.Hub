// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build windows && setup

// gasho-hub-setup is the .exe of a release that installs gasho-hub on Windows (4rtofl/Gasho.Hub#469), opened or run in
// a terminal: it holds the release's programs, unpacks them into a temporary folder and runs their `gasho-hub install`,
// as install.sh does on macOS and Linux, and says what to do next. scripts/native.ts builds it, with the tag setup, and
// gives it payload.tar.gz (the release's tarball) as an overlay: it is no file of the source.
package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/release"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

//go:embed payload.tar.gz
var payload []byte

const next = `
gasho-hub を入れました。Windows にサインインするたびに、自動で動きます。

次にすること：
  1. 登録コードを出す（10 分間、1 回だけ使えます）。新しいターミナルで、次を実行します
       gasho-hub pair
  2. Gasho Canary のアプリで、Gasho サーバーの URL（http://<このマシンの名前か IP アドレス>:7742）と
     登録コードを入れる

取り除くときは、ターミナルで gasho-hub uninstall を実行します。
`

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(version.Version)
		return
	}
	code := 0
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "usage: gasho-hub-windows-x64.exe [version]")
		code = 2
	} else if c, err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	} else {
		code = c
	}
	if opened() {
		fmt.Print("\nEnter を押すと、この窓を閉じます。")
		_, _ = os.Stdin.Read(make([]byte, 1))
	}
	os.Exit(code)
}

func run() (int, error) {
	tmp, err := os.MkdirTemp("", "gasho-hub-setup-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	tarball, unpacked := filepath.Join(tmp, "payload.tar.gz"), filepath.Join(tmp, "release")
	if err := errors.Join(os.WriteFile(tarball, payload, 0o600), os.Mkdir(unpacked, 0o755)); err != nil {
		return 0, err
	}
	if err := release.Unpack(tarball, unpacked); err != nil {
		return 0, err
	}
	code, err := gashoHub(install.BinaryIn(unpacked), "install")
	if err != nil || code != 0 {
		return code, err
	}
	fmt.Print(next)
	if asks() {
		// Somebody is there: the code they need next.
		fmt.Println()
		if _, err := gashoHub(install.BinaryIn(install.LayoutOf().Current), "pair"); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	return 0, nil
}

// gashoHub runs the gasho-hub at program, and returns how it ends.
func gashoHub(program string, args ...string) (int, error) {
	c := exec.Command(program, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := c.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	return 0, err
}

// asks says whether somebody is at the keyboard: the input is a console.
func asks() bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(os.Stdin.Fd()), &mode) == nil
}

// opened says whether this was opened from Explorer, and not run in a terminal: the console is its alone, and closes as
// it ends.
func opened() bool {
	pids := make([]uint32, 2)
	n, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1 && asks()
}
