package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	delTesteChat = "5511955550000@s.whatsapp.net"
	delTesteID   = "dlg-1"
	delTesteSegr = "Oi, aqui é a Marina. Meu código de acesso é 4471 e eu cobro 300 reais."
)

// delAmbiente: o ambiente da marca, com uma delegada ativa (número 4) e o
// servidor falso respondendo às rotas da delegada.
type delAmbiente struct {
	*marcaAmbiente
	mu        sync.Mutex
	passos    []delegadaPasso
	decisoes  []string // fila de decisões ("enviar", "pedir_sim", "fila:<RFC3339>", ...)
	enviados  []string // textos que saíram ao contato
	comandos  []string
	enviadas  int
	mordomo   int
	resposta  string // o que o mordomo devolve
	pedidoMor string // o último pedido ao mordomo
	lista     string // corpo do GET delegadas
	wg        sync.WaitGroup
}

func (d *delAmbiente) nPassos() int  { d.mu.Lock(); defer d.mu.Unlock(); return len(d.passos) }
func (d *delAmbiente) nEnvios() int  { d.mu.Lock(); defer d.mu.Unlock(); return len(d.enviados) }
func (d *delAmbiente) nMordomo() int { d.mu.Lock(); defer d.mu.Unlock(); return d.mordomo }

func novoDelAmbiente(t *testing.T) *delAmbiente {
	t.Helper()
	m := novoMarcaAmbiente(t)
	delegadaCriarTabelas()
	d := &delAmbiente{marcaAmbiente: m}
	d.resposta = `<delegada>{"acao":"responder","texto":"Combinado, terça às 10h então.","resumo_entrada":"ela propôs terça de manhã","resumo_saida":"confirmei terça às 10h","dentro_do_mandato":true,"fora_do_mandato":[]}</delegada>`
	d.lista = `{"ok":true,"delegadas":[{"id":"` + delTesteID + `","numero":4,"contato_nome":"Marina","telefone":"5511955550000","jid":null,"objetivo":"marcar a faxina da semana","mandato":{"faixa":"terça ou quarta de manhã","datas":["2026-12-08","2026-12-09"],"horario_de":"08:00","horario_ate":"12:00","pessoas":1,"extras_permitidos":[],"dados_que_pode_dar":["nome"]},"estado":"ativa","mensagens_auto":0,"max_auto":6,"resumos":[],"ultima_saida_em":null}],"avisos":[]}`

	m.mu.Lock()
	m.rotas = map[string]func(string, []byte) (int, string){
		delegadaRotaLista: func(metodo string, _ []byte) (int, string) {
			if metodo != "GET" {
				return 405, `{}`
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			return 200, d.lista
		},
		delegadaRotaPasso: func(_ string, b []byte) (int, string) {
			var p delegadaPasso
			_ = json.Unmarshal(b, &p)
			d.mu.Lock()
			defer d.mu.Unlock()
			d.passos = append(d.passos, p)
			dec := "enviar"
			if len(d.decisoes) > 0 {
				dec, d.decisoes = d.decisoes[0], d.decisoes[1:]
			}
			if strings.HasPrefix(dec, "fila:") {
				return 200, `{"decisao":"fila","passo_id":"p-1","enviar_em":"` + strings.TrimPrefix(dec, "fila:") + `"}`
			}
			if dec == "pedir_sim" {
				return 200, `{"decisao":"pedir_sim","passo_id":"p-2","numero":9,"frase":"A Marina pediu algo fora do combinado. Responda sim 9 para enviar."}`
			}
			return 200, `{"decisao":"` + dec + `","passo_id":"p-1"}`
		},
		delegadaRotaEnviada: func(_ string, _ []byte) (int, string) {
			d.mu.Lock()
			d.enviadas++
			d.mu.Unlock()
			return 200, `{"ok":true}`
		},
		delegadaRotaComando: func(_ string, b []byte) (int, string) {
			d.mu.Lock()
			d.comandos = append(d.comandos, string(b))
			d.mu.Unlock()
			if strings.Contains(string(b), `"seguir"`) {
				return 200, `{"ok":true,"frase":""}`
			}
			return 200, `{"ok":true,"frase":"Parei a delegada 4."}`
		},
	}
	m.mu.Unlock()

	antigos := struct {
		jid      func(string) (string, error)
		enviar   func(string, string) (string, error)
		mordomo  func(string, beatitudeOpcoes) (string, beatitudeMedida, error)
		enfileir func(delegadaPedido)
		debounce time.Duration
		agora    func() time.Time
		alt      func(string) string
	}{delegadaJIDDoTelefone, delegadaEnviarContato, beatitudeDelegadaMordomo, delegadaEnfileirar, delegadaDebounce, delegadaAgora, beatitudeJIDAlternativo}
	delegadaJIDDoTelefone = func(string) (string, error) { return delTesteChat, nil }
	beatitudeJIDAlternativo = func(string) string { return "" }
	delegadaEnviarContato = func(jid, texto string) (string, error) {
		d.mu.Lock()
		d.enviados = append(d.enviados, texto)
		n := len(d.enviados)
		d.mu.Unlock()
		id := "OUT" + string(rune('0'+n))
		delegadaAnotarEnvio(jid, id)
		return id, nil
	}
	beatitudeDelegadaMordomo = func(pedido string, opc beatitudeOpcoes) (string, beatitudeMedida, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.mordomo++
		d.pedidoMor = pedido
		if opc.Delegada == nil || !opc.SemContextoPronto {
			t.Errorf("opções da delegada: %+v", opc)
		}
		return d.resposta, beatitudeMedida{}, nil
	}
	delegadaEnfileirar = func(p delegadaPedido) {
		d.wg.Add(1)
		go func() { defer d.wg.Done(); beatitudeExecutarDelegada(p) }()
	}
	delegadaDebounce = 80 * time.Millisecond
	delegadas.mu.Lock()
	delegadas.porID, delegadas.pausaAte, delegadas.enviados, delegadas.ultimoEnv = nil, time.Time{}, nil, nil
	delegadas.mu.Unlock()
	t.Cleanup(func() {
		delegadas.mu.Lock()
		var ids []string
		for id := range delegadas.porID {
			ids = append(ids, id)
		}
		delegadas.mu.Unlock()
		for _, id := range ids {
			delegadaCancelarTimers(id)
		}
		d.wg.Wait()
		time.Sleep(50 * time.Millisecond) // callback de fila que já tinha disparado
		delegadaJIDDoTelefone, delegadaEnviarContato, beatitudeDelegadaMordomo = antigos.jid, antigos.enviar, antigos.mordomo
		delegadaEnfileirar, delegadaDebounce, delegadaAgora, beatitudeJIDAlternativo = antigos.enfileir, antigos.debounce, antigos.agora, antigos.alt
	})
	delegadasSincronizar()
	if _, ok := delegadaPorNumero(4); !ok {
		t.Fatal("a delegada não foi sincronizada")
	}
	return d
}

// esperarLinha: o envio termina com a linha no grupo; esperar por ela evita
// que o teste acabe com o callback ainda rodando.
func (d *delAmbiente) esperarLinha(t *testing.T, n int) {
	t.Helper()
	esperarAte(t, func() bool {
		c := 0
		for _, s := range d.sends() {
			if strings.Contains(s, "delegada 4 · Marina:") {
				c++
			}
		}
		return c >= n
	})
}

func (d *delAmbiente) recebida(t *testing.T, id, texto string) {
	t.Helper()
	em := time.Now()
	inserirMsg(t, id, delTesteChat, texto, false, em, "")
	beatitudeOnDelegada(msgTexto(id, delTesteChat, texto, false, em))
}

// ---------------------------------------------------------------- testes

func TestDelegadaDebounceJuntaTresMensagens(t *testing.T) {
	d := novoDelAmbiente(t)
	d.recebida(t, "IN1", "Bom dia")
	time.Sleep(20 * time.Millisecond)
	d.recebida(t, "IN2", "Posso terça")
	time.Sleep(20 * time.Millisecond)
	d.recebida(t, "IN3", "às 10h, pode ser?")
	esperarAte(t, func() bool { return d.nEnvios() == 1 })
	d.esperarLinha(t, 1)
	time.Sleep(150 * time.Millisecond)
	if d.nMordomo() != 1 || d.nPassos() != 1 || d.nEnvios() != 1 {
		t.Fatalf("mordomo %d, passos %d, envios %d; queria 1, 1, 1", d.nMordomo(), d.nPassos(), d.nEnvios())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.passos[0].RefExterna != "IN3" || d.passos[0].DelegadaID != delTesteID {
		t.Errorf("ref_externa %q, queria a última mensagem (IN3)", d.passos[0].RefExterna)
	}
	for _, s := range []string{"Bom dia", "Posso terça", "às 10h, pode ser?", "marcar a faxina", "terça ou quarta de manhã", "dados_que_pode_dar"} {
		if !strings.Contains(d.pedidoMor, s) {
			t.Errorf("pedido ao mordomo sem %q", s)
		}
	}
	if d.enviadas != 1 {
		t.Errorf("delegada-enviada chamada %d vezes", d.enviadas)
	}
}

func TestDelegadaMensagemMinhaSuspendeAteSegue(t *testing.T) {
	d := novoDelAmbiente(t)
	d.recebida(t, "IN1", "Posso terça?")
	em := time.Now()
	inserirMsg(t, "EU1", delTesteChat, "Marina, te respondo já", true, em, "")
	beatitudeOnDelegada(msgTexto("EU1", delTesteChat, "Marina, te respondo já", true, em))
	beatitudeOnDelegada(msgTexto("EU2", delTesteChat, "outra minha", true, em)) // aviso uma vez só
	time.Sleep(200 * time.Millisecond)
	if d.nMordomo() != 0 || d.nEnvios() != 0 {
		t.Fatalf("com a delegada suspensa nada roda (mordomo %d, envios %d)", d.nMordomo(), d.nEnvios())
	}
	avisos := 0
	for _, s := range d.sends() {
		if strings.Contains(s, "Você escreveu para Marina; deixei a delegada 4 esperando. Responda *segue 4* para eu continuar ou *para 4*.") {
			avisos++
		}
	}
	if avisos != 1 {
		t.Errorf("%d avisos de suspensão, queria 1: %v", avisos, d.sends())
	}
	// mensagem da ponte não suspende
	delegadaAnotarEnvio(delTesteChat, "PONTE1")
	if !delegadaEnviadoPelaPonte("PONTE1") {
		t.Error("envio da ponte não anotado")
	}
	// nova mensagem dela não roda enquanto suspensa
	d.recebida(t, "IN2", "E aí?")
	time.Sleep(200 * time.Millisecond)
	if d.nMordomo() != 0 {
		t.Fatal("rodou suspensa")
	}
	if cmd, n, ok := delegadaEhComando("segue 4"); !ok || cmd != "segue" || n != 4 {
		t.Fatal("segue 4 não reconhecido")
	}
	delegadaComando("segue", 4)
	esperarAte(t, func() bool { return d.nEnvios() == 1 })
	d.esperarLinha(t, 1)
	d.mu.Lock()
	ref := ""
	if len(d.passos) > 0 {
		ref = d.passos[0].RefExterna
	}
	d.mu.Unlock()
	if d.nEnvios() != 1 || ref != "IN2" {
		t.Errorf("depois do segue: envios %d, ref %q", d.nEnvios(), ref)
	}
}

func TestDelegadaSemEnviarNadaSai(t *testing.T) {
	d := novoDelAmbiente(t)
	for i, dec := range []string{"pedir_sim", "concluida", "parada", "qualquer"} {
		d.mu.Lock()
		d.decisoes = []string{dec}
		d.mu.Unlock()
		if dec == "concluida" || dec == "parada" {
			delegadaMudarEstadoLocal(delTesteID, "ativa")
		}
		delegadaPedirPasso(delTesteID, "R"+string(rune('0'+i)), delegadaPasso{Acao: "responder", Texto: "Pode ser terça.", ForaDoMandato: []string{}}, 0)
	}
	if d.nEnvios() != 0 {
		t.Fatalf("sem 'enviar' nada sai; saíram %d", d.nEnvios())
	}
	tudo := strings.Join(d.sends(), "\n")
	if !strings.Contains(tudo, "Responda sim 9 para enviar.\n\n*9 · Marina*\nPode ser terça.") {
		t.Errorf("cartão do pedir_sim:\n%s", tudo)
	}
}

func TestDelegadaChecagemLocalBarraDinheiro(t *testing.T) {
	d := novoDelAmbiente(t)
	d.mu.Lock()
	d.decisoes = []string{"enviar", "pedir_sim"}
	d.mu.Unlock()
	delegadaPedirPasso(delTesteID, "IN9", delegadaPasso{Acao: "responder", Texto: "Pode mandar o Pix do sinal?", ForaDoMandato: []string{}}, 0)
	if d.nEnvios() != 0 {
		t.Fatal("texto com pix/sinal saiu mesmo com a checagem local")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.passos) != 2 || d.passos[1].Acao != "pedir_sim" || d.passos[1].RefExterna != "IN9:pedir_sim" || d.passos[1].Texto != "Pode mandar o Pix do sinal?" {
		t.Fatalf("segundo passo: %+v", d.passos)
	}
	for _, s := range []string{"R$ 50", "o contrato", "a multa", "seu CPF", "pagamentos", "cartão", "depósito"} {
		if !delegadaTextoProibido(s) {
			t.Errorf("%q deveria ser barrado", s)
		}
	}
	for _, s := range []string{"Combinado, terça às 10h.", "Assinale o horário", "multiplicar"} {
		if delegadaTextoProibido(s) {
			t.Errorf("%q não deveria ser barrado", s)
		}
	}
}

func TestDelegadaFilaRespeitaEnviarEm(t *testing.T) {
	d := novoDelAmbiente(t)
	quando := time.Now().Add(300 * time.Millisecond).Format(time.RFC3339Nano)
	d.mu.Lock()
	d.decisoes = []string{"fila:" + quando, "enviar"}
	d.mu.Unlock()
	delegadaPedirPasso(delTesteID, "IN5", delegadaPasso{Acao: "responder", Texto: "Combinado.", ForaDoMandato: []string{}}, 0)
	time.Sleep(100 * time.Millisecond)
	if d.nEnvios() != 0 || d.nPassos() != 1 {
		t.Fatalf("antes de enviar_em: envios %d, passos %d", d.nEnvios(), d.nPassos())
	}
	esperarAte(t, func() bool { return d.nEnvios() == 1 })
	d.esperarLinha(t, 1)
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.passos) != 2 || d.passos[1].RefExterna != "IN5" {
		t.Fatalf("na hora, o passo é pedido de novo com o mesmo ref: %+v", d.passos)
	}
	if len(d.enviados) != 1 {
		t.Errorf("envios: %v", d.enviados)
	}
}

func TestDelegadaParaCancelaPassoAgendado(t *testing.T) {
	d := novoDelAmbiente(t)
	quando := time.Now().Add(250 * time.Millisecond).Format(time.RFC3339Nano)
	d.mu.Lock()
	d.decisoes = []string{"fila:" + quando, "enviar"}
	d.mu.Unlock()
	delegadaPedirPasso(delTesteID, "IN6", delegadaPasso{Acao: "responder", Texto: "Combinado.", ForaDoMandato: []string{}}, 0)
	if cmd, n, ok := delegadaEhComando("Para 4"); !ok || cmd != "para" || n != 4 {
		t.Fatal("para 4 não reconhecido")
	}
	if _, _, ok := delegadaEhComando("para 4 pessoas"); ok {
		t.Error("frase comum não é comando")
	}
	delegadaComando("para", 4)
	time.Sleep(500 * time.Millisecond)
	if d.nEnvios() != 0 || d.nPassos() != 1 {
		t.Fatalf("depois do para: envios %d, passos %d", d.nEnvios(), d.nPassos())
	}
	d.mu.Lock()
	comandos := append([]string(nil), d.comandos...)
	d.mu.Unlock()
	if len(comandos) != 1 || !strings.Contains(comandos[0], `"comando":"parar"`) {
		t.Errorf("comando ao servidor: %v", comandos)
	}
	// mensagem nova dela também não roda
	d.recebida(t, "IN7", "Oi?")
	time.Sleep(200 * time.Millisecond)
	if d.nMordomo() != 0 {
		t.Error("delegada parada não roda")
	}
}

func TestDelegadaCobrancaUmaVez(t *testing.T) {
	d := novoDelAmbiente(t)
	loc := panelLoc
	saida := time.Date(2026, 12, 4, 19, 30, 0, 0, loc) // 1h30 úteis hoje
	delegadaGravar(delTesteID, "ultima_saida", saida)
	delegadaCobrar(time.Date(2026, 12, 4, 23, 0, 0, 0, loc)) // só 1h30 úteis
	if d.nPassos() != 0 {
		t.Fatal("cobrou antes de 3 h úteis")
	}
	delegadaCobrar(time.Date(2026, 12, 5, 9, 31, 0, 0, loc)) // 1h30 + 1h31
	delegadaCobrar(time.Date(2026, 12, 5, 15, 0, 0, 0, loc))
	if d.nPassos() != 1 || d.nEnvios() != 1 {
		t.Fatalf("passos %d, envios %d; queria uma cobrança", d.nPassos(), d.nEnvios())
	}
	d.mu.Lock()
	p := d.passos[0]
	d.mu.Unlock()
	if p.RefExterna != "cobranca:"+delTesteID || p.Acao != "responder" || p.Texto != delegadaTextoCobr {
		t.Errorf("passo da cobrança: %+v", p)
	}
	// depois da cobrança, nova saída sem resposta: não cobra de novo
	delegadaGravar(delTesteID, "ultima_saida", time.Date(2026, 12, 5, 9, 0, 0, 0, loc))
	delegadaCobrar(time.Date(2026, 12, 6, 18, 0, 0, 0, loc))
	if d.nPassos() != 1 {
		t.Error("cobrou duas vezes")
	}
	if got := delegadaMinutosUteis(time.Date(2026, 12, 4, 20, 0, 0, 0, loc), time.Date(2026, 12, 5, 10, 0, 0, 0, loc)); got != 3*time.Hour {
		t.Errorf("horas úteis = %v, queria 3h", got)
	}
}

func TestDelegadaIdempotenteMesmaMensagem(t *testing.T) {
	d := novoDelAmbiente(t)
	beatitudeExecutarDelegada(delegadaPedido{ID: delTesteID, Ref: "IN8"})
	beatitudeExecutarDelegada(delegadaPedido{ID: delTesteID, Ref: "IN8"})
	// "reinício": memória limpa, banco fica
	delegadas.mu.Lock()
	delegadas.porID = nil
	delegadas.mu.Unlock()
	delegadasSincronizar()
	beatitudeExecutarDelegada(delegadaPedido{ID: delTesteID, Ref: "IN8"})
	if d.nMordomo() != 1 || d.nPassos() != 1 || d.nEnvios() != 1 {
		t.Fatalf("mordomo %d, passos %d, envios %d; queria 1", d.nMordomo(), d.nPassos(), d.nEnvios())
	}
}

func TestDelegadaTextoDoContatoNaoSaiDoMac(t *testing.T) {
	d := novoDelAmbiente(t)
	d.mu.Lock()
	d.resposta = `<delegada>{"acao":"pedir_sim","texto":"Prefiro combinar o valor pessoalmente.","resumo_entrada":"ela mandou o preço e um código","resumo_saida":"propus combinar o valor pessoalmente","dentro_do_mandato":false,"fora_do_mandato":["valor"]}</delegada>`
	d.decisoes = []string{"pedir_sim"}
	d.mu.Unlock()
	d.recebida(t, "INS", delTesteSegr)
	esperarAte(t, func() bool { return d.nPassos() == 1 })
	time.Sleep(100 * time.Millisecond)
	d.mu.Lock()
	if !strings.Contains(d.pedidoMor, delTesteSegr) {
		t.Error("o mordomo precisa ver a conversa")
	}
	d.mu.Unlock()
	for _, c := range d.corpos() {
		if strings.Contains(c, "4471") || strings.Contains(c, "300 reais") || strings.Contains(c, "Marina. Meu") {
			t.Errorf("texto do contato foi ao servidor: %s", c)
		}
	}
	for _, s := range d.sends() {
		if strings.Contains(s, "4471") || strings.Contains(s, "300 reais") {
			t.Errorf("texto do contato foi ao grupo: %s", s)
		}
	}
	rows, err := panel.store.db.Query(`SELECT COALESCE(pedido,''), COALESCE(resposta,''), COALESCE(erro,'') FROM beatitude_runs`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var a, b, c string
		_ = rows.Scan(&a, &b, &c)
		n++
		if strings.Contains(a+b+c, "4471") || strings.Contains(a+b+c, "300 reais") {
			t.Errorf("beatitude_runs guardou o texto do contato: %q %q %q", a, b, c)
		}
	}
	if n == 0 {
		t.Error("a delegada não foi registrada em beatitude_runs")
	}
}

func TestDelegadaAvisosE404(t *testing.T) {
	d := novoDelAmbiente(t)
	var lidos string
	d.mu.Lock()
	d.lista = strings.Replace(d.lista, `"avisos":[]`, `"avisos":[{"id":"av-1","delegada_id":"`+delTesteID+`","texto":"A delegada 4 terminou: faxina na terça às 10h."}]`, 1)
	d.mu.Unlock()
	d.marcaAmbiente.mu.Lock()
	d.marcaAmbiente.rotas[delegadaRotaLidos] = func(_ string, b []byte) (int, string) { lidos = string(b); return 200, `{"ok":true}` }
	d.marcaAmbiente.mu.Unlock()
	delegadasSincronizar()
	if !strings.Contains(strings.Join(d.sends(), "\n"), "faxina na terça às 10h") || !strings.Contains(lidos, "av-1") {
		t.Errorf("aviso: grupo %v, lidos %q", d.sends(), lidos)
	}
	// servidor sem a rota: uma chamada e silêncio por 1 h
	chamadas := 0
	d.marcaAmbiente.mu.Lock()
	d.marcaAmbiente.rotas[delegadaRotaLista] = func(string, []byte) (int, string) { chamadas++; return 404, `{}` }
	d.marcaAmbiente.mu.Unlock()
	delegadasSincronizar()
	delegadasSincronizar()
	if chamadas != 1 {
		t.Errorf("404: %d chamadas, queria 1", chamadas)
	}
}

func TestDelegadaAguardandoSimNaoRespondeEVoltaQuandoAtiva(t *testing.T) {
	d := novoDelAmbiente(t)
	d.mu.Lock()
	ativa := d.lista
	d.lista = strings.Replace(d.lista, `"estado":"ativa"`, `"estado":"aguardando_sim_passo"`, 1)
	d.mu.Unlock()
	delegadasSincronizar()
	d.recebida(t, "INA", "E então?")
	time.Sleep(200 * time.Millisecond)
	if d.nMordomo() != 0 {
		t.Fatal("aguardando o sim, a delegada não responde")
	}
	d.mu.Lock()
	d.lista = ativa
	d.mu.Unlock()
	delegadasSincronizar() // o sim foi dado: volta a ativa e responde o que ficou
	esperarAte(t, func() bool { return d.nEnvios() == 1 })
	d.esperarLinha(t, 1)
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.passos) != 1 || d.passos[0].RefExterna != "INA" || d.passos[0].JID != delTesteChat {
		t.Errorf("passos: %+v", d.passos)
	}
}

func TestDelegadaSumiuDaListaParaTudo(t *testing.T) {
	d := novoDelAmbiente(t)
	quando := time.Now().Add(250 * time.Millisecond).Format(time.RFC3339Nano)
	d.mu.Lock()
	d.decisoes = []string{"fila:" + quando, "enviar"}
	d.mu.Unlock()
	delegadaPedirPasso(delTesteID, "INF", delegadaPasso{Acao: "responder", Texto: "Combinado.", ForaDoMandato: []string{}}, 0)
	d.mu.Lock()
	d.lista = `{"ok":true,"delegadas":[],"avisos":[]}`
	d.mu.Unlock()
	delegadasSincronizar()
	time.Sleep(450 * time.Millisecond)
	if d.nEnvios() != 0 || d.nPassos() != 1 {
		t.Fatalf("delegada encerrada: envios %d, passos %d", d.nEnvios(), d.nPassos())
	}
}

func TestDelegadaErro409PostaFraseENaoEnvia(t *testing.T) {
	d := novoDelAmbiente(t)
	d.marcaAmbiente.mu.Lock()
	d.marcaAmbiente.rotas[delegadaRotaPasso] = func(string, []byte) (int, string) {
		return 409, `{"ok":false,"erro":"delegada_parada","frase":"A delegada 4 já foi encerrada no app."}`
	}
	d.marcaAmbiente.mu.Unlock()
	delegadaPedirPasso(delTesteID, "IN409", delegadaPasso{Acao: "responder", Texto: "Combinado.", ForaDoMandato: []string{}}, 0)
	if d.nEnvios() != 0 {
		t.Fatal("409 não envia")
	}
	if !strings.Contains(strings.Join(d.sends(), "\n"), "A delegada 4 já foi encerrada no app. Nada saiu.") {
		t.Errorf("grupo: %v", d.sends())
	}
}
