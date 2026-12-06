// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import "syscall"

func frotaDiscoPct(caminho string) (int, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(caminho, &st) != nil || st.Blocks == 0 {
		return 0, false
	}
	return int(100 - (st.Bavail*100)/st.Blocks), true
}

// frotaDesacoplar: o Chrome reaberto não morre junto com o Zap.
func frotaDesacoplar() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
