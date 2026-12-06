// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

// desinstalar.go — botão "Desinstalar o Lumnia Zap" no fim do painel.
//
// O que faz, depois da confirmação da pessoa:
//  1. desconecta este computador do WhatsApp (some de "Aparelhos conectados");
//  2. tira a entrada "lumnia-zap" do Claude Desktop e do Codex (o resto dos
//     arquivos de configuração fica intacto);
//  3. tira o início automático (LaunchAgent no Mac; Tarefa Agendada e atalhos
//     no Windows) e o atalho "Lumnia Zap";
//  4. apaga a pasta da instalação, conversas guardadas inclusive.
//
// Só vale para a instalação padrão (Mac: ~/Library/Application Support/
// LumniaZap; Windows: %LOCALAPPDATA%\LumniaZap). Uma cópia rodando de outro
// lugar (clone de desenvolvimento) recusa. Na Microsoft Store quem desinstala
// é o Windows: o painel só explica onde.
//
// Computador que ainda tem o módulo antigo ligado (aviso_migracao.go) também
// recusa: os dados dele moram na mesma pasta e a Lumnia precisa migrar antes.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const desinstalarServidorMCP = "lumnia-zap"

var desinstalando sync.Mutex

// desinstalandoAgora segura o reinício automático do LoggedOut (panel.go)
// enquanto a desinstalação trabalha.
var desinstalandoAgora atomic.Bool

// desinstalarEstado diz se este computador pode desinstalar pelo painel e,
// se não, por quê (texto para a pessoa).
type desinstalarEstado struct {
	Tipo   string `json:"tipo"`
	Pode   bool   `json:"pode"`
	Motivo string `json:"motivo,omitempty"`
	Pasta  string `json:"pasta,omitempty"`
}

// desinstalarPastaPadrao é onde o instalador põe o Zap nesta máquina.
func desinstalarPastaPadrao() string {
	home, _ := os.UserHomeDir()
	switch instalacaoTipo() {
	case "mac":
		return filepath.Join(home, "Library", "Application Support", "LumniaZap")
	case "windows-classica":
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(local, "LumniaZap")
	}
	return ""
}

// desinstalarPastaAtual: a ponte roda com o diretório de trabalho em
// <instalação>/whatsapp-bridge (store/ é relativo a ele).
func desinstalarPastaAtual() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Dir(cwd)
}

func desinstalarVerificar() desinstalarEstado {
	e := desinstalarEstado{Tipo: instalacaoTipo()}
	switch e.Tipo {
	case "windows-store":
		e.Motivo = "Esta é a versão da Microsoft Store. Para desinstalar: Configurações do Windows → Aplicativos → Lumnia Zap → Desinstalar. No Claude, remova a extensão Lumnia Zap em Configurações → Extensões."
		return e
	case "mac", "windows-classica":
	default:
		e.Motivo = "Neste sistema o Lumnia Zap não tem desinstalação pelo painel."
		return e
	}
	if avisoMigracao != "" {
		e.Motivo = "Este computador ainda tem os dados do Beatitude na mesma pasta. Fale com a Lumnia antes de desinstalar."
		return e
	}
	padrao, atual := desinstalarPastaPadrao(), desinstalarPastaAtual()
	if padrao == "" || atual == "" || !mesmoCaminho(padrao, atual) {
		e.Motivo = "Este Lumnia Zap não está na pasta padrão da instalação (" + atual + "). Desinstale à mão."
		return e
	}
	e.Pode, e.Pasta = true, padrao
	return e
}

// desinstalarHandler: GET devolve o estado; POST com {"confirmo": true}
// desinstala. A resposta sai antes do trabalho, porque a ponte termina junto.
func desinstalarHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, desinstalarVerificar())
		return
	}
	if !exigePainel(w, r) {
		return
	}
	var c struct {
		Confirmo bool `json:"confirmo"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&c); err != nil || !c.Confirmo {
		http.Error(w, "falta a confirmação", http.StatusBadRequest)
		return
	}
	e := desinstalarVerificar()
	if !e.Pode {
		writeJSON(w, map[string]interface{}{"ok": false, "erro": e.Motivo})
		return
	}
	if !desinstalando.TryLock() {
		writeJSON(w, map[string]interface{}{"ok": true})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(1500 * time.Millisecond) // deixa a resposta chegar ao navegador
		desinstalarExecutar(e.Pasta)
	}()
}

// desinstalarExecutar faz o trabalho e termina a ponte. Cada passo é
// independente: uma falha vai para o log e o resto continua.
func desinstalarExecutar(pasta string) {
	log := func(f string, a ...interface{}) {
		if panel.logger != nil {
			panel.logger.Warnf("Desinstalar: "+f, a...)
		}
	}
	desinstalandoAgora.Store(true)
	log("começando (%s)", pasta)

	// 1. WhatsApp: tira este aparelho da conta.
	panel.mu.RLock()
	client := panel.client
	panel.mu.RUnlock()
	if client != nil && client.Store != nil && client.Store.ID != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if err := client.Logout(ctx); err != nil {
			log("logout do WhatsApp falhou (%v); remova o aparelho pelo celular", err)
			client.Disconnect()
		} else {
			log("aparelho desconectado do WhatsApp")
		}
		cancel()
	}

	// 2. Claude Desktop e Codex.
	home, _ := os.UserHomeDir()
	for _, d := range pastasConfigClaudePonte() {
		tirou, err := desinstalarTirarDoClaude(filepath.Join(d, "claude_desktop_config.json"))
		switch {
		case err != nil:
			log("Claude (%s): %v", d, err)
		case tirou:
			log("Claude: entrada removida em %s", d)
		}
	}
	if home != "" {
		if tirou, err := desinstalarTirarDoCodex(filepath.Join(codexHome(home), "config.toml")); err != nil {
			log("Codex: %v", err)
		} else if tirou {
			log("Codex: entrada removida")
		}
	}

	// 3 e 4. Início automático, atalhos e a pasta: dependem do sistema.
	if panel.store != nil && panel.store.db != nil {
		_ = panel.store.db.Close()
	}
	desinstalarSistema(home, pasta, log) // não volta: termina a ponte
}

// desinstalarTirarDoClaude remove mcpServers["lumnia-zap"] preservando o resto
// do arquivo. Devolve se havia o que tirar.
func desinstalarTirarDoClaude(caminho string) (bool, error) {
	raw, err := os.ReadFile(caminho)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	limpo := []byte(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"))
	if len(strings.TrimSpace(string(limpo))) == 0 {
		return false, nil
	}
	cfg := map[string]interface{}{}
	if err := json.Unmarshal(limpo, &cfg); err != nil {
		return false, fmt.Errorf("arquivo ilegível, não mexi")
	}
	srv, _ := cfg["mcpServers"].(map[string]interface{})
	if _, ok := srv[desinstalarServidorMCP]; !ok {
		return false, nil
	}
	delete(srv, desinstalarServidorMCP)
	cfg["mcpServers"] = srv
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, err
	}
	return true, desinstalarGravar(caminho, b)
}

// desinstalarTirarDoCodex tira as tabelas [mcp_servers.lumnia-zap...].
func desinstalarTirarDoCodex(caminho string) (bool, error) {
	raw, err := os.ReadFile(caminho)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	novo := removerSecoesLumniaZap(string(raw))
	if novo == string(raw) {
		return false, nil
	}
	return true, desinstalarGravar(caminho, []byte(novo))
}

// desinstalarGravar troca o arquivo de uma vez (temporário + rename).
func desinstalarGravar(caminho string, b []byte) error {
	tmp := caminho + ".lumnia-novo"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, caminho); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// desinstalarAtalhoNosso confere se um .app é o atalho do Zap antes de apagar
// (o Info.plist cita o bundle id do atalho).
func desinstalarAtalhoNosso(app string) bool {
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	return err == nil && strings.Contains(string(b), "dev.lumnia.zap.launcher")
}
