// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAvisoMigracao(t *testing.T) {
	dir := t.TempDir()
	arq := filepath.Join(dir, "cfg.json")
	if avisoMigracaoLer(arq) != "" {
		t.Fatal("sem arquivo não avisa")
	}
	casos := map[string]bool{
		`{"ligado":true,"grupo_jid":"1@g.us"}`: true,
		`{"ligado":false}`:                     false,
		`{}`:                                   false,
		`não é json`:                           false,
	}
	for conteudo, avisa := range casos {
		if err := os.WriteFile(arq, []byte(conteudo), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := avisoMigracaoLer(arq) != ""; got != avisa {
			t.Errorf("%s: avisa=%v, esperado %v", conteudo, got, avisa)
		}
		if _, err := os.Stat(arq); err != nil {
			t.Fatal("o arquivo não pode sumir")
		}
	}
}
