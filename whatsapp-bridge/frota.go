// Copyright (c) 2026 Lumnia — Diego Penna Moreira
// SPDX-License-Identifier: MIT

package main

// frota.go — o Diego cuida dos computadores do Beatitude sem abrir nenhum
// (especificação "Frota", 05-12).
//
// Três coisas vão no sinal de vida e voltam na resposta:
//   - `frota`: versões e estado das peças desta máquina (nada de conteúdo:
//     sem telefone, nome, texto de mensagem ou caminho de arquivo da pessoa);
//   - `comandos_feitos`: o resultado dos comandos do painel /frota;
//   - na resposta, `comandos` (lista fechada, nunca shell) e `alvo` (o commit
//     que a manutenção da madrugada deve instalar).
//
// O sinal de vida da frota sai mesmo com o WhatsApp desconectado: é
// justamente quando o Diego mais precisa reiniciar o Zap de longe.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	frotaArquivo      = "store/frota.json"
	frotaComandoRoot  = "/usr/local/lib/lumnia/comando-root"
	frotaMaxResultado = 4000
	frotaMaxIDs       = 200
	frotaValidade     = 2 * time.Hour
)

// frotaTipos: a lista fechada. Qualquer outro tipo volta comando_desconhecido.
var frotaTipos = map[string]bool{
	"atualizar_agora": true, "reiniciar_zap": true, "reiniciar_chrome": true,
	"reiniciar_tela": true, "rodar_manha": true, "verificar": true,
	"coletar_log": true, "reiniciar_maquina": true, "segurar": true, "liberar": true,
}

type frotaComando struct {
	ID       string `json:"id"`
	Tipo     string `json:"tipo"`
	CriadoEm string `json:"criado_em"`
}

type frotaFeito struct {
	ID        string `json:"id"`
	OK        bool   `json:"ok"`
	Resultado string `json:"resultado,omitempty"`
	Erro      string `json:"erro,omitempty"`
}

// frotaDisco: o que sobrevive a um reinício do Zap (reiniciar_zap mata o
// próprio processo; o resultado é entregue na volta).
type frotaDisco struct {
	Feitos     []frotaFeito `json:"feitos"`
	Executados []string     `json:"executados"`
}

var frota struct {
	mu       sync.Mutex
	carregou bool
	disco    frotaDisco
	rodando  bool
	fila     []frotaComando
}

func frotaCarregar() {
	if frota.carregou {
		return
	}
	frota.carregou = true
	if b, err := os.ReadFile(frotaArquivo); err == nil {
		_ = json.Unmarshal(b, &frota.disco)
	}
}

func frotaSalvar() {
	b, _ := json.MarshalIndent(frota.disco, "", "  ")
	tmp := frotaArquivo + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, frotaArquivo)
	}
}

// frotaPerfil: nuvem (Linux montado pelo instalar.sh), mac, windows ou linux.
func frotaPerfil() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "windows":
		return "windows"
	}
	if _, err := os.Stat("/etc/systemd/system/lumnia-zap.service"); err == nil {
		return "nuvem"
	}
	return "linux"
}

func frotaConf() string {
	casa, _ := os.UserHomeDir()
	return filepath.Join(casa, ".config", "lumnia")
}

func frotaSaida(limite time.Duration, nome string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), limite)
	defer cancel()
	out, err := exec.CommandContext(ctx, nome, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var frotaVersaoNum = regexp.MustCompile(`\d+(\.\d+)+`)

// frotaEstado: o campo `frota` do sinal de vida.
func frotaEstado(whatsappOK bool) map[string]interface{} {
	perfil := frotaPerfil()
	versoes := map[string]string{"zap": beatitudeCurto(versao, 80)}
	e := map[string]interface{}{"perfil": perfil, "versoes": versoes}
	if whatsappOK {
		e["whatsapp"] = "ok"
	} else {
		e["whatsapp"] = "desconectado"
	}
	if perfil != "nuvem" {
		return e
	}
	if v := frotaVersaoNum.FindString(frotaSaida(5*time.Second, "google-chrome", "--version")); v != "" {
		versoes["chrome"] = v
	}
	casa, _ := os.UserHomeDir()
	if v := frotaVersaoNum.FindString(frotaSaida(10*time.Second, filepath.Join(casa, ".local", "bin", "claude"), "--version")); v != "" {
		versoes["claude_code"] = v
	}
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		if m := regexp.MustCompile(`(?m)^VERSION_ID="?([^"\n]+)"?`).FindSubmatch(b); m != nil {
			versoes["ubuntu"] = string(m[1])
		}
	}
	_, err := os.Stat(filepath.Join(frotaConf(), "sem-atualizacao"))
	e["segurada"] = err == nil
	_, err = os.Stat("/var/run/reboot-required")
	e["reboot_pendente"] = err == nil
	if p, ok := frotaDiscoPct("/"); ok {
		e["disco_pct"] = p
	}
	e["chrome_aberto"] = exec.Command("pgrep", "-x", "chrome").Run() == nil
	if b, err := os.ReadFile(filepath.Join(frotaConf(), "manutencao.json")); err == nil {
		var m map[string]interface{}
		if json.Unmarshal(b, &m) == nil {
			e["manutencao"] = m
		}
	}
	return e
}

// frotaAnexar põe `frota` e `comandos_feitos` no corpo do sinal de vida.
func frotaAnexar(sinal map[string]interface{}, whatsappOK bool) []string {
	sinal["frota"] = frotaEstado(whatsappOK)
	frota.mu.Lock()
	defer frota.mu.Unlock()
	frotaCarregar()
	if len(frota.disco.Feitos) == 0 {
		return nil
	}
	feitos := append([]frotaFeito(nil), frota.disco.Feitos...)
	if len(feitos) > 50 {
		feitos = feitos[:50]
	}
	sinal["comandos_feitos"] = feitos
	ids := make([]string, len(feitos))
	for i, f := range feitos {
		ids[i] = f.ID
	}
	return ids
}

// frotaEntregues: o servidor aceitou o sinal de vida; esses resultados saem do disco.
func frotaEntregues(ids []string) {
	if len(ids) == 0 {
		return
	}
	saiu := map[string]bool{}
	for _, id := range ids {
		saiu[id] = true
	}
	frota.mu.Lock()
	defer frota.mu.Unlock()
	resto := frota.disco.Feitos[:0]
	for _, f := range frota.disco.Feitos {
		if !saiu[f.ID] {
			resto = append(resto, f)
		}
	}
	frota.disco.Feitos = resto
	frotaSalvar()
}

var frotaCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// frotaGravarAlvo: o commit que a manutenção da madrugada deve instalar.
func frotaGravarAlvo(commit string) {
	if frotaPerfil() != "nuvem" || !frotaCommit.MatchString(commit) {
		return
	}
	arq := filepath.Join(frotaConf(), "alvo")
	if b, _ := os.ReadFile(arq); strings.TrimSpace(string(b)) == commit {
		return
	}
	_ = os.MkdirAll(frotaConf(), 0o755)
	_ = os.WriteFile(arq, []byte(commit+"\n"), 0o644)
}

// frotaReceber: comandos que vieram na resposta. O servidor entrega cada um
// uma vez só, então vão para uma fila; um trabalhador roda um por vez.
func frotaReceber(cmds []frotaComando) {
	if len(cmds) == 0 {
		return
	}
	frota.mu.Lock()
	frota.fila = append(frota.fila, cmds...)
	if frota.rodando {
		frota.mu.Unlock()
		return
	}
	frota.rodando = true
	frota.mu.Unlock()
	go func() {
		for {
			frota.mu.Lock()
			if len(frota.fila) == 0 {
				frota.rodando = false
				frota.mu.Unlock()
				ponteAcordar() // entrega o resultado já
				return
			}
			c := frota.fila[0]
			frota.fila = frota.fila[1:]
			frota.mu.Unlock()
			frotaExecutarUm(c)
		}
	}()
}

func frotaJaFeito(id string) bool {
	frota.mu.Lock()
	defer frota.mu.Unlock()
	frotaCarregar()
	for _, x := range frota.disco.Executados {
		if x == id {
			return true
		}
	}
	return false
}

func frotaRegistrar(f frotaFeito) {
	f.Resultado = beatitudeCurto(frotaFiltrar(f.Resultado), frotaMaxResultado)
	f.Erro = beatitudeCurto(frotaFiltrar(f.Erro), 300)
	frota.mu.Lock()
	defer frota.mu.Unlock()
	frotaCarregar()
	frota.disco.Feitos = append(frota.disco.Feitos, f)
	frota.disco.Executados = append(frota.disco.Executados, f.ID)
	if n := len(frota.disco.Executados); n > frotaMaxIDs {
		frota.disco.Executados = frota.disco.Executados[n-frotaMaxIDs:]
	}
	frotaSalvar()
}

func frotaExecutarUm(c frotaComando) {
	if c.ID == "" || frotaJaFeito(c.ID) {
		return
	}
	if t, err := time.Parse(time.RFC3339, c.CriadoEm); err == nil && time.Since(t) > frotaValidade {
		frotaRegistrar(frotaFeito{ID: c.ID, Erro: "expirado"})
		return
	}
	if !frotaTipos[c.Tipo] {
		frotaRegistrar(frotaFeito{ID: c.ID, Erro: "comando_desconhecido"})
		return
	}
	// reiniciar_zap mata este processo: o resultado é gravado antes.
	if c.Tipo == "reiniciar_zap" && frotaPerfil() == "nuvem" {
		frotaRegistrar(frotaFeito{ID: c.ID, OK: true, Resultado: "reinício pedido ao sistema"})
		if out, err := frotaRoot("reiniciar_zap"); err != nil && panel.logger != nil {
			panel.logger.Warnf("frota: reiniciar_zap: %v %s", err, out)
		}
		return
	}
	res, err := frotaExecutar(c.Tipo)
	f := frotaFeito{ID: c.ID, OK: err == nil, Resultado: res}
	if err != nil {
		f.Erro = err.Error()
	}
	frotaRegistrar(f)
}

func frotaRoot(arg string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sudo", "-n", frotaComandoRoot, arg).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

type frotaErro string

func (e frotaErro) Error() string { return string(e) }

func frotaExecutar(tipo string) (string, error) {
	perfil := frotaPerfil()
	if tipo == "coletar_log" {
		return frotaLogs(), nil
	}
	if perfil != "nuvem" {
		return "", frotaErro("nao_se_aplica")
	}
	conf := frotaConf()
	switch tipo {
	case "segurar":
		_ = os.MkdirAll(conf, 0o755)
		if err := os.WriteFile(filepath.Join(conf, "sem-atualizacao"), []byte("frota\n"), 0o644); err != nil {
			return "", err
		}
		return "atualização segurada", nil
	case "liberar":
		if err := os.Remove(filepath.Join(conf, "sem-atualizacao")); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		return "atualização liberada", nil
	case "verificar":
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		casa, _ := os.UserHomeDir()
		out, err := exec.CommandContext(ctx, filepath.Join(casa, "lumnia-zap", "scripts", "nuvem", "verificar.sh"), "--seco").CombinedOutput()
		return string(out), frotaErroSe(err)
	case "reiniciar_chrome":
		return frotaReiniciarChrome()
	case "atualizar_agora":
		out, err := frotaRoot("atualizar")
		return frotaOu(out, "manutenção iniciada; o resultado aparece em manutencao no próximo sinal de vida"), frotaErroSe(err)
	case "rodar_manha":
		out, err := frotaRoot("rodar_manha")
		return frotaOu(out, "rodada da manhã iniciada"), frotaErroSe(err)
	case "reiniciar_tela":
		out, err := frotaRoot("reiniciar_tela")
		return frotaOu(out, "tela reiniciada; o Chrome reabre sozinho"), frotaErroSe(err)
	case "reiniciar_maquina":
		out, err := frotaRoot("reiniciar_maquina")
		return frotaOu(out, "reinício agendado para daqui a 30 s"), frotaErroSe(err)
	}
	return "", frotaErro("comando_desconhecido")
}

func frotaOu(out, padrao string) string {
	if strings.TrimSpace(out) != "" {
		return out
	}
	return padrao
}

func frotaErroSe(err error) error {
	if err == nil {
		return nil
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return frotaErro(fmt.Sprintf("saiu com código %d", ee.ExitCode()))
	}
	return err
}

// frotaTarefaEmCurso: o mordomo está usando o Claude agora (pode estar no Chrome).
func frotaTarefaEmCurso() bool {
	out := frotaSaida(5*time.Second, "pgrep", "-u", fmt.Sprint(os.Getuid()), "-f", `claude( .*)? -p`)
	return out != ""
}

func frotaReiniciarChrome() (string, error) {
	if frotaTarefaEmCurso() {
		return "", frotaErro("tarefa_em_curso: o mordomo está usando o Claude agora; tente em alguns minutos")
	}
	_ = exec.Command("pkill", "-TERM", "-u", fmt.Sprint(os.Getuid()), "-x", "chrome").Run()
	for i := 0; i < 20; i++ {
		if exec.Command("pgrep", "-u", fmt.Sprint(os.Getuid()), "-x", "chrome").Run() != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	cmd := exec.Command("google-chrome", "--no-first-run", "--no-default-browser-check", "--password-store=basic")
	cmd.Env = append(os.Environ(), "DISPLAY=:1")
	cmd.SysProcAttr = frotaDesacoplar()
	if err := cmd.Start(); err != nil {
		return "", err
	}
	_ = cmd.Process.Release()
	return "Chrome reiniciado", nil
}

func frotaLogs() string {
	casa, _ := os.UserHomeDir()
	partes := []string{}
	for _, arq := range []string{"store/bridge.log", filepath.Join(casa, ".config", "lumnia", "atualizacao.log")} {
		if t := frotaCauda(arq, 100); t != "" {
			partes = append(partes, "== "+filepath.Base(arq)+" ==\n"+t)
		}
	}
	if len(partes) == 0 {
		return "(sem logs)"
	}
	txt := strings.Join(partes, "\n")
	if len(txt) > frotaMaxResultado {
		txt = txt[len(txt)-frotaMaxResultado:]
	}
	return txt
}

func frotaCauda(arq string, n int) string {
	f, err := os.Open(arq)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, _ := f.Stat()
	const janela = 64 * 1024
	ini := int64(0)
	if st != nil && st.Size() > janela {
		ini = st.Size() - janela
	}
	buf := make([]byte, janela)
	k, _ := f.ReadAt(buf, ini)
	linhas := strings.Split(strings.TrimRight(string(buf[:k]), "\n"), "\n")
	if len(linhas) > n {
		linhas = linhas[len(linhas)-n:]
	}
	return frotaFiltrar(strings.Join(linhas, "\n"))
}

var frotaFiltros = []*regexp.Regexp{
	regexp.MustCompile(`[^\s"'<>]+@(s\.whatsapp\.net|lid|g\.us|broadcast|newsletter)\b`),
	regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`),
	regexp.MustCompile(`\+?\b\d{10,15}\b`),
	regexp.MustCompile(`\(?\b\d{2}\)?[ ]?9?\d{4}-\d{4}\b`),
	regexp.MustCompile(`"[^"\n]{1,}"`),
	regexp.MustCompile(`“[^”\n]{1,}”`),
}

// frotaFiltrar tira telefones, JIDs, e-mails e tudo entre aspas (onde os logs
// põem texto de mensagem e nomes).
func frotaFiltrar(s string) string {
	for _, r := range frotaFiltros {
		s = r.ReplaceAllString(s, "[removido]")
	}
	return s
}
