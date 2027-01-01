// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package service

import "errors"

var errNotWindows = errors.New("only on Windows")

func register(string) error { return errNotWindows }

func startAgain(string) error { return errNotWindows }
