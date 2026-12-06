// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesinstalarTirarDoClaude(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "claude_desktop_config.json")
	orig := `{"preferences":{"tema":"escuro"},"mcpServers":{"lumnia-zap":{"command":"uv"},"outro":{"command":"x"}}}`
	if err := os.WriteFile(cfg, []byte("\xef\xbb\xbf"+orig), 0o600); err != nil {
		t.Fatal(err)
	}
	tirou, err := desinstalarTirarDoClaude(cfg)
	if err != nil || !tirou {
		t.Fatalf("tirou=%v err=%v", tirou, err)
	}
	var depois map[string]map[string]interface{}
	b, _ := os.ReadFile(cfg)
	if err := json.Unmarshal(b, &depois); err != nil {
		t.Fatal(err)
	}
	if _, ok := depois["mcpServers"]["lumnia-zap"]; ok {
		t.Fatal("lumnia-zap continua")
	}
	if _, ok := depois["mcpServers"]["outro"]; !ok || depois["preferences"]["tema"] != "escuro" {
		t.Fatalf("mexeu no resto: %s", b)
	}
	if tirou, err := desinstalarTirarDoClaude(cfg); err != nil || tirou {
		t.Fatalf("segunda vez: tirou=%v err=%v", tirou, err)
	}
	if tirou, err := desinstalarTirarDoClaude(filepath.Join(dir, "nao-existe.json")); err != nil || tirou {
		t.Fatal("arquivo ausente não é erro")
	}
	ruim := filepath.Join(dir, "ruim.json")
	os.WriteFile(ruim, []byte("{quebrado"), 0o600)
	if _, err := desinstalarTirarDoClaude(ruim); err == nil {
		t.Fatal("arquivo ilegível tem que dar erro e ficar como está")
	}
	if b, _ := os.ReadFile(ruim); string(b) != "{quebrado" {
		t.Fatal("mexeu no arquivo ilegível")
	}
}

func TestDesinstalarTirarDoCodex(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	orig := "model = \"o3\"\n\n[mcp_servers.lumnia-zap]\ncommand = \"uv\"\nargs = [\"run\"]\n\n[mcp_servers.outro]\ncommand = \"x\"\n"
	os.WriteFile(cfg, []byte(orig), 0o600)
	tirou, err := desinstalarTirarDoCodex(cfg)
	if err != nil || !tirou {
		t.Fatalf("tirou=%v err=%v", tirou, err)
	}
	b, _ := os.ReadFile(cfg)
	s := string(b)
	if strings.Contains(s, "lumnia-zap") || !strings.Contains(s, "[mcp_servers.outro]") || !strings.Contains(s, `model = "o3"`) {
		t.Fatalf("resultado: %q", s)
	}
}

func TestDesinstalarVerificar(t *testing.T) {
	e := desinstalarVerificar()
	if e.Pode {
		t.Fatalf("fora da pasta padrão não pode desinstalar: %+v", e)
	}
	if e.Motivo == "" {
		t.Fatal("sem motivo")
	}
	antes := avisoMigracao
	avisoMigracao = avisoMigracaoTexto
	defer func() { avisoMigracao = antes }()
	if e := desinstalarVerificar(); e.Pode {
		t.Fatal("com o módulo antigo ligado não pode")
	}
}

func TestDesinstalarAtalhoNosso(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Lumnia Zap.app")
	os.MkdirAll(filepath.Join(app, "Contents"), 0o755)
	if desinstalarAtalhoNosso(app) {
		t.Fatal("sem Info.plist não é nosso")
	}
	os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("<string>com.outra.coisa</string>"), 0o644)
	if desinstalarAtalhoNosso(app) {
		t.Fatal("outro bundle id")
	}
	os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("<string>dev.lumnia.zap.launcher</string>"), 0o644)
	if !desinstalarAtalhoNosso(app) {
		t.Fatal("é o nosso")
	}
}
