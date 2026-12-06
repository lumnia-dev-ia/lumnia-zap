// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

//go:build windows

package main

import "syscall"

func frotaDiscoPct(string) (int, bool)      { return 0, false }
func frotaDesacoplar() *syscall.SysProcAttr { return nil }
