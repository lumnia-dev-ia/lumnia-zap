// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

// aviso_migracao.go — a partir da 1.2 o Lumnia Zap é só a ponte WhatsApp ↔
// Claude. Um computador que tinha o módulo antigo ligado ganha um aviso no
// topo do painel e uma linha no log. Nada mais muda: os arquivos do módulo
// em store/ ficam onde estão, sem leitura além do campo "ligado".

import (
	"encoding/json"
	"os"
)

const (
	avisoMigracaoArquivo = "store/beatitude.json"
	avisoMigracaoTexto   = "Este computador usava o Beatitude. O Beatitude agora é um programa próprio, o Beatitude Zap. Fale com a Lumnia antes de continuar."
)

var avisoMigracao string

// avisoMigracaoLer devolve o aviso se o arquivo existir com "ligado": true.
func avisoMigracaoLer(caminho string) string {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return ""
	}
	var cfg struct {
		Ligado bool `json:"ligado"`
	}
	if json.Unmarshal(b, &cfg) != nil || !cfg.Ligado {
		return ""
	}
	return avisoMigracaoTexto
}

// initAvisoMigracao roda uma vez ao subir.
func initAvisoMigracao() {
	avisoMigracao = avisoMigracaoLer(avisoMigracaoArquivo)
	if avisoMigracao != "" && panel.logger != nil {
		panel.logger.Warnf("Migração: %s", avisoMigracao)
	}
}

// avisoMigracaoStatus entra no /api/panel/status.
func avisoMigracaoStatus(resp map[string]interface{}) {
	if avisoMigracao != "" {
		resp["aviso_migracao"] = avisoMigracao
	}
}
