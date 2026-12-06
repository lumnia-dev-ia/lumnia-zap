// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// desinstalarSistema (Windows clássico): tira a Tarefa Agendada e os atalhos
// e deixa um PowerShell separado terminar o serviço: ele derruba o laço do
// iniciar.cmd (senão ele sobe a ponte de novo em 10 s), espera a ponte sair e
// apaga a pasta — o Windows não deixa apagar o .exe em uso.
func desinstalarSistema(home, pasta string, log func(string, ...interface{})) {
	if out, err := exec.Command("schtasks", "/delete", "/tn", "Lumnia Zap", "/f").CombinedOutput(); err != nil {
		log("Tarefa Agendada: %v %s", err, strings.TrimSpace(string(out)))
	}
	var atalhos []string
	if a := os.Getenv("APPDATA"); a != "" {
		menu := filepath.Join(a, "Microsoft", "Windows", "Start Menu", "Programs")
		atalhos = append(atalhos, filepath.Join(menu, "Lumnia Zap.lnk"), filepath.Join(menu, "Startup", "Lumnia Zap.lnk"))
	}
	atalhos = append(atalhos, filepath.Join(home, "Desktop", "Lumnia Zap.lnk"), filepath.Join(home, "OneDrive", "Desktop", "Lumnia Zap.lnk"))
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", "[Environment]::GetFolderPath('Desktop')").Output(); err == nil {
		if d := strings.TrimSpace(string(out)); d != "" {
			atalhos = append(atalhos, filepath.Join(d, "Lumnia Zap.lnk"))
		}
	}
	for _, l := range atalhos {
		if err := os.Remove(l); err == nil {
			log("atalho removido: %s", l)
		}
	}

	if pasta == "" || filepath.Base(pasta) != "LumniaZap" {
		os.Exit(0)
	}
	q := strings.ReplaceAll(pasta, "'", "''")
	script := `Start-Sleep -Seconds 2; ` +
		`Get-CimInstance Win32_Process -Filter "Name='cmd.exe' or Name='powershell.exe'" | ` +
		`Where-Object { $_.CommandLine -like '*iniciar.cmd*' } | ` +
		`ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }; ` +
		`Stop-Process -Name whatsapp-bridge -Force -ErrorAction SilentlyContinue; ` +
		`for ($i = 0; $i -lt 15; $i++) { Start-Sleep -Seconds 2; ` +
		`Remove-Item -LiteralPath '` + q + `' -Recurse -Force -ErrorAction SilentlyContinue; ` +
		`if (-not (Test-Path -LiteralPath '` + q + `')) { break } }`
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-Command", script)
	cmd.Dir = os.TempDir()
	const detached, novoGrupo = 0x00000008, 0x00000200
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: detached | novoGrupo}
	if err := cmd.Start(); err != nil {
		log("não consegui iniciar a limpeza da pasta (%v); apague %s à mão", err, pasta)
	}
	os.Exit(0)
}
