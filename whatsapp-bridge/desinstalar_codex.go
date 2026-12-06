// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

// desinstalar_codex.go — tirar o lumnia-zap do config.toml do Codex na
// desinstalação. Cópia das funções do instalador (installer/codex.go), que é
// outro módulo Go: mudar lá, mudar aqui.

import (
	"os"
	"path/filepath"
	"strings"
)

// codexHome devolve a pasta de configuração do Codex, respeitando a variável
// CODEX_HOME documentada pela OpenAI (padrão: ~/.codex nos dois sistemas).
func codexHome(home string) string {
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		return v
	}
	return filepath.Join(home, ".codex")
}

// removerSecoesLumniaZap devolve o texto sem nada que pertença ao lumnia-zap:
//
//   - tabelas [mcp_servers.lumnia-zap] e subtabelas ([...tools.send_message]),
//     com aspas ou sem ([mcp_servers."lumnia-zap"]);
//   - a chave inline `lumnia-zap = {...}` dentro de uma tabela [mcp_servers];
//   - chaves pontilhadas na raiz, tipo `mcp_servers.lumnia-zap.command = ...`.
//
// Todas as outras linhas — inclusive comentários e linhas em branco — passam
// sem alteração.
func removerSecoesLumniaZap(texto string) string {
	if texto == "" {
		return ""
	}
	linhas := strings.Split(texto, "\n")
	out := make([]string, 0, len(linhas))
	var tabela []string // caminho da tabela atual; vazio = raiz
	pulando := false    // dentro de uma tabela do lumnia-zap

	for _, l := range linhas {
		if caminho, ok := cabecalhoTabela(l); ok {
			tabela = caminho
			pulando = ehLumniaZap(caminho)
			if pulando {
				continue
			}
			out = append(out, l)
			continue
		}
		if pulando {
			continue
		}
		if i := strings.Index(l, "="); i > 0 {
			chave := append(append([]string{}, tabela...), caminhoChave(strings.TrimSpace(l[:i]))...)
			if ehLumniaZap(chave) {
				continue
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// ehLumniaZap diz se um caminho de tabela/chave pertence ao nosso servidor.
func ehLumniaZap(caminho []string) bool {
	return len(caminho) >= 2 && caminho[0] == "mcp_servers" && caminho[1] == "lumnia-zap"
}

// cabecalhoTabela reconhece linhas [tabela] e [[tabela]] e devolve o caminho
// normalizado (sem aspas). Nomes de tabela contendo "]" dentro de aspas são
// um caso patológico que não tratamos — nenhum cliente MCP gera isso.
func cabecalhoTabela(linha string) ([]string, bool) {
	t := strings.TrimSpace(linha)
	if !strings.HasPrefix(t, "[") {
		return nil, false
	}
	t = strings.TrimPrefix(t, "[")
	t = strings.TrimPrefix(t, "[") // [[array de tabelas]]
	fim := strings.Index(t, "]")
	if fim < 0 {
		return nil, false
	}
	return caminhoChave(t[:fim]), true
}

// caminhoChave separa um caminho TOML pontilhado em partes, respeitando
// aspas: `mcp_servers."lumnia-zap".tools` vira [mcp_servers lumnia-zap tools].
func caminhoChave(s string) []string {
	var partes []string
	var atual strings.Builder
	var aspas byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case aspas != 0:
			if c == aspas {
				aspas = 0
			} else {
				atual.WriteByte(c)
			}
		case c == '"' || c == '\'':
			aspas = c
		case c == '.':
			partes = append(partes, strings.TrimSpace(atual.String()))
			atual.Reset()
		default:
			atual.WriteByte(c)
		}
	}
	partes = append(partes, strings.TrimSpace(atual.String()))
	return partes
}
