// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// desinstalarSistema (Mac): apaga o atalho, o LaunchAgent e a pasta (no Mac
// dá para apagar o binário em uso) e por fim tira o serviço do launchd, o que
// encerra esta ponte. Sem o plist, nada volta no próximo login.
func desinstalarSistema(home, pasta string, log func(string, ...interface{})) {
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		app := filepath.Join(dir, "Lumnia Zap.app")
		if desinstalarAtalhoNosso(app) {
			if err := os.RemoveAll(app); err != nil {
				log("atalho %s: %v", app, err)
			} else {
				log("atalho removido: %s", app)
			}
		}
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", prontidaoServico+".plist")
	if err := os.Remove(plist); err != nil && !os.IsNotExist(err) {
		log("LaunchAgent: %v", err)
	}
	if pasta != "" && filepath.Base(pasta) == "LumniaZap" {
		if err := os.RemoveAll(pasta); err != nil {
			log("pasta %s: %v", pasta, err)
		}
	}
	alvo := fmt.Sprintf("gui/%d/%s", os.Getuid(), prontidaoServico)
	_ = exec.Command("/bin/launchctl", "bootout", alvo).Run() // encerra esta ponte
	os.Exit(0)
}
