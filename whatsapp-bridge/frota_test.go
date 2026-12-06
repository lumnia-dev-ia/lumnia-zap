// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func frotaLimpar(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	velho, _ := os.Getwd()
	_ = os.MkdirAll(dir+"/store", 0o755)
	_ = os.Chdir(dir)
	t.Cleanup(func() { _ = os.Chdir(velho) })
	frota.mu.Lock()
	frota.carregou = false
	frota.disco = frotaDisco{}
	frota.fila = nil
	frota.mu.Unlock()
}

func TestFrotaFiltroTiraConteudo(t *testing.T) {
	entrada := `2026-12-05 23:51:02 enviei para 5511987654321@s.whatsapp.net "oi Marina, tudo bem?" lisi@exemplo.com (11) 98765-4321 +5511912345678 123@lid`
	s := frotaFiltrar(entrada)
	for _, proibido := range []string{"5511987654321", "Marina", "lisi@exemplo.com", "98765-4321", "5511912345678", "123@lid"} {
		if strings.Contains(s, proibido) {
			t.Fatalf("ficou %q em %q", proibido, s)
		}
	}
	if !strings.Contains(s, "2026-12-05 23:51:02") {
		t.Fatalf("data e hora sumiram: %q", s)
	}
}

func TestFrotaListaFechada(t *testing.T) {
	frotaLimpar(t)
	frotaExecutarUm(frotaComando{ID: "a", Tipo: "rm -rf /", CriadoEm: time.Now().Format(time.RFC3339)})
	if len(frota.disco.Feitos) != 1 || frota.disco.Feitos[0].Erro != "comando_desconhecido" || frota.disco.Feitos[0].OK {
		t.Fatalf("esperava comando_desconhecido: %+v", frota.disco.Feitos)
	}
}

func TestFrotaExpiradoEIdempotente(t *testing.T) {
	frotaLimpar(t)
	velho := time.Now().Add(-3 * time.Hour).Format(time.RFC3339)
	frotaExecutarUm(frotaComando{ID: "b", Tipo: "verificar", CriadoEm: velho})
	frotaExecutarUm(frotaComando{ID: "b", Tipo: "verificar", CriadoEm: velho})
	if len(frota.disco.Feitos) != 1 || frota.disco.Feitos[0].Erro != "expirado" {
		t.Fatalf("esperava um expirado: %+v", frota.disco.Feitos)
	}
	// sobrevive a reinício: relê do disco
	frota.carregou = false
	frota.disco = frotaDisco{}
	if !frotaJaFeito("b") {
		t.Fatal("id executado não foi guardado no disco")
	}
}

func TestFrotaEntreguesSaemDoDisco(t *testing.T) {
	frotaLimpar(t)
	frotaRegistrar(frotaFeito{ID: "c", OK: true})
	frotaRegistrar(frotaFeito{ID: "d", OK: true})
	sinal := map[string]interface{}{}
	ids := frotaAnexar(sinal, true)
	if len(ids) != 2 || sinal["comandos_feitos"] == nil || sinal["frota"] == nil {
		t.Fatalf("anexo errado: %v %v", ids, sinal)
	}
	frotaEntregues([]string{"c"})
	if len(frota.disco.Feitos) != 1 || frota.disco.Feitos[0].ID != "d" {
		t.Fatalf("esperava só d: %+v", frota.disco.Feitos)
	}
}

func TestFrotaColetarLogFiltra(t *testing.T) {
	frotaLimpar(t)
	_ = os.WriteFile("store/bridge.log", []byte("linha 1\nmensagem de 5511987654321: \"segredo\"\n"), 0o644)
	r, err := frotaExecutar("coletar_log")
	if err != nil || strings.Contains(r, "segredo") || strings.Contains(r, "5511987654321") || !strings.Contains(r, "linha 1") {
		t.Fatalf("log mal filtrado: %v %q", err, r)
	}
}
