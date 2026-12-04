package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const (
	marcaTesteGrupo   = "120363000000000000@g.us"
	marcaTesteMilena  = "5511977770000@s.whatsapp.net"
	marcaTesteOutroCh = "5511966660000@s.whatsapp.net"
)

// ---------------------------------------------------------------- apoio

// marcaAmbiente: banco em memória com mensagens, rascunhos, runs, painel e
// beatitude_marcas; Beatitude ligado num grupo; ponte pareada com o servidor
// falso; envios ao grupo capturados.
type marcaAmbiente struct {
	grupo    []string
	pedidos  []string // falas e eventos recebidos pelo servidor falso, corpo cru
	eventos  []beatitudeEvento
	mu       sync.Mutex
	resposta func(ev beatitudeEvento) (int, string)
	rotas    map[string]func(metodo string, corpo []byte) (int, string)
	srv      *httptest.Server
}

func (a *marcaAmbiente) sends() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.grupo...)
}

// responder troca a resposta do servidor falso com segurança (handlers de
// chamadas que estouraram o tempo ainda podem estar rodando).
func (a *marcaAmbiente) responder(f func(ev beatitudeEvento) (int, string)) {
	a.mu.Lock()
	a.resposta = f
	a.mu.Unlock()
}

func (a *marcaAmbiente) corpos() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.pedidos...)
}

func novoMarcaAmbiente(t *testing.T) *marcaAmbiente {
	t.Helper()
	restaura := storeAgendado(t)
	if err := panelMetaCriar(panel.store.db); err != nil {
		t.Fatal(err)
	}
	marcaCriarTabela()
	for _, col := range []string{"espera_ms INTEGER", "transcricao_ms INTEGER", "claude_ms INTEGER", "modelo_ms INTEGER",
		"api_ms INTEGER", "entrega_ms INTEGER", "total_ms INTEGER", "turnos INTEGER", "tokens_entrada INTEGER",
		"tokens_cache INTEGER", "tokens_saida INTEGER", "custo_usd REAL", "modelo TEXT"} {
		_, _ = panel.store.db.Exec("ALTER TABLE beatitude_runs ADD COLUMN " + col)
	}
	a := &marcaAmbiente{}
	a.resposta = func(ev beatitudeEvento) (int, string) {
		return 200, `{"degrau":1,"canal":"agenda_propria","link":"https://calendar.google.com/e/1","frase":"Evento criado no Google Agenda."}`
	}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.pedidos = append(a.pedidos, r.URL.Path+" "+string(b))
		a.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer bz_teste_0123456789" {
			w.WriteHeader(401)
			return
		}
		a.mu.Lock()
		rota := a.rotas[r.URL.Path]
		a.mu.Unlock()
		if rota != nil {
			st, corpo := rota(r.Method, b)
			w.WriteHeader(st)
			_, _ = w.Write([]byte(corpo))
			return
		}
		switch r.URL.Path {
		case ponteRotaCriarEvento:
			var ev beatitudeEvento
			_ = json.Unmarshal(b, &ev)
			a.mu.Lock()
			a.eventos = append(a.eventos, ev)
			resp := a.resposta
			a.mu.Unlock()
			st, corpo := resp(ev)
			w.WriteHeader(st)
			_, _ = w.Write([]byte(corpo))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"recebidas":1,"novas":1}`))
		}
	}))
	antigoCfg, antigoPonte := beatitude.cfg, ponte.cfg
	antigoHook, antigoEnfileirar, antigoMordomo := beatitudeSendHook, marcaEnfileirar, beatitudeMarcaMordomo
	antigoLocal, antigaEspera := beatitudeAgendaLocal, marcaEspera
	beatitude.cfg = beatitudeConfig{Ligado: true, GrupoJID: marcaTesteGrupo, GrupoNome: "Beatitude"}
	ponte.cfg = ponteConfig{Token: "bz_teste_0123456789", URL: a.srv.URL}
	beatitudeSendHook = func(s string) {
		a.mu.Lock()
		a.grupo = append(a.grupo, s)
		a.mu.Unlock()
	}
	beatitudeAgendaLocal = func(ev beatitudeEvento) (*agendaEvento, error) {
		return nil, errAgendaTeste
	}
	marcas.mu.Lock()
	marcas.naFila, marcas.avisadoEm = nil, ""
	marcas.mu.Unlock()
	_, _ = panel.store.db.Exec(`INSERT INTO chats VALUES (?, 'Milena Vitorio', ?)`, marcaTesteMilena, time.Now())
	_, _ = panel.store.db.Exec(`INSERT INTO chats VALUES (?, 'Beatitude', ?)`, marcaTesteGrupo, time.Now())
	t.Cleanup(func() {
		a.srv.Close()
		beatitude.cfg, ponte.cfg = antigoCfg, antigoPonte
		beatitudeSendHook, marcaEnfileirar, beatitudeMarcaMordomo = antigoHook, antigoEnfileirar, antigoMordomo
		beatitudeAgendaLocal, marcaEspera = antigoLocal, antigaEspera
		falas.mu.Lock()
		falas.pendentes = nil
		falas.mu.Unlock()
		restaura()
	})
	return a
}

type erroTeste string

func (e erroTeste) Error() string { return string(e) }

const errAgendaTeste = erroTeste("agenda do iPhone não ligada")

func msgTexto(id, chat, texto string, meu bool, em time.Time) *events.Message {
	j, _ := types.ParseJID(chat)
	return &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: j, IsFromMe: meu},
			ID:            id,
			Timestamp:     em,
		},
		Message: &waE2E.Message{Conversation: proto.String(texto)},
	}
}

func inserirMsg(t *testing.T, id, chat, texto string, meu bool, em time.Time, midia string) {
	t.Helper()
	_, err := panel.store.db.Exec(`INSERT INTO messages (id, chat_jid, sender, content, timestamp, is_from_me, media_type, filename) VALUES (?, ?, '', ?, ?, ?, ?, '')`,
		id, chat, texto, em, meu, midia)
	if err != nil {
		t.Fatal(err)
	}
}

func esperarAte(t *testing.T, cond func() bool) {
	t.Helper()
	limite := time.Now().Add(3 * time.Second)
	for time.Now().Before(limite) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ---------------------------------------------------------------- detecção

func TestMarcaExtrair(t *testing.T) {
	valem := map[string]string{
		"#beatitude, criar e enviar invite":           "criar e enviar invite",
		"#bea, criar e enviar invite":                 "criar e enviar invite",
		"#BEA me lembra amanhã às 9h":                 "me lembra amanhã às 9h",
		"me lembra amanhã às 9h #bea":                 "me lembra amanhã às 9h",
		"combinado então. #Béa: marca sexta às 14h.":  "combinado então.: marca sexta às 14h",
		"marca com ela #BEATITUDE e manda o convite!": "marca com ela e manda o convite",
		"#bea":   marcaPedidoVazio,
		"#bea.":  marcaPedidoVazio,
		" #bea ": marcaPedidoVazio,
	}
	for texto, quer := range valem {
		got, ok := marcaExtrair(texto)
		if !ok {
			t.Errorf("%q deveria valer", texto)
			continue
		}
		if got != quer {
			t.Errorf("%q: pedido %q, queria %q", texto, got, quer)
		}
	}
	naoValem := []string{"#beatriz chegou", "#beach day", "#beat", "bea, criar invite", "x#bea", "##bea", "email@#bea", "#be a", "#beatitudes", ""}
	for _, texto := range naoValem {
		if _, ok := marcaExtrair(texto); ok {
			t.Errorf("%q não deveria valer", texto)
		}
	}
}

func TestMarcaDaMensagem(t *testing.T) {
	agora := time.Now()
	if m, ok := marcaDaMensagem(msgTexto("A1", marcaTesteMilena, "#bea, criar e enviar invite", true, agora), marcaTesteGrupo); !ok || m.Pedido != "criar e enviar invite" || m.Chat != marcaTesteMilena {
		t.Fatalf("marca minha numa conversa deveria valer: %+v %v", m, ok)
	}
	if _, ok := marcaDaMensagem(msgTexto("A2", marcaTesteMilena, "#bea vem amanhã?", false, agora), marcaTesteGrupo); ok {
		t.Error("mensagem da outra pessoa com #bea não vale")
	}
	if _, ok := marcaDaMensagem(msgTexto("A3", marcaTesteGrupo, "#bea pendentes", true, agora), marcaTesteGrupo); ok {
		t.Error("no grupo Beatitude vale o fluxo de sempre, não a marca")
	}
	if _, ok := marcaDaMensagem(msgTexto("A4", "status@broadcast", "#bea", true, agora), marcaTesteGrupo); ok {
		t.Error("status não vale")
	}
	audio := msgTexto("A5", marcaTesteMilena, "", true, agora)
	audio.Message = &waE2E.Message{AudioMessage: &waE2E.AudioMessage{}}
	if _, ok := marcaDaMensagem(audio, marcaTesteGrupo); ok {
		t.Error("áudio não vale nesta versão")
	}
	foto := msgTexto("A6", marcaTesteMilena, "", true, agora)
	foto.Message = &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("#bea guarda isso")}}
	if _, ok := marcaDaMensagem(foto, marcaTesteGrupo); ok {
		t.Error("legenda de foto não é texto digitado")
	}
	ext := msgTexto("A7", marcaTesteMilena, "", true, agora)
	ext.Message = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("respondendo: #bea marca")}}
	if m, ok := marcaDaMensagem(ext, marcaTesteGrupo); !ok || m.Pedido != "respondendo: marca" {
		t.Errorf("texto com citação deveria valer: %+v %v", m, ok)
	}
}

// ---------------------------------------------------------------- idempotência

func TestMarcaIdempotenteMesmoDepoisDeReiniciar(t *testing.T) {
	a := novoMarcaAmbiente(t)
	_ = a
	var mu sync.Mutex
	var enfileiradas []string
	marcaEnfileirar = func(m marcaBea) {
		mu.Lock()
		enfileiradas = append(enfileiradas, m.WaID)
		mu.Unlock()
	}
	marcaEspera = 0
	agora := time.Now()
	msg := msgTexto("M1", marcaTesteMilena, "#bea, criar e enviar invite", true, agora)
	beatitudeOnMarca(msg)
	beatitudeOnMarca(msg) // o WhatsApp entrega de novo (reconexão)
	esperarAte(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(enfileiradas) >= 1 })
	time.Sleep(100 * time.Millisecond)

	// "reinício": a memória some, o banco fica
	marcas.mu.Lock()
	marcas.naFila = nil
	marcas.mu.Unlock()
	beatitudeOnMarca(msg)
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	n := len(enfileiradas)
	mu.Unlock()
	if n != 1 {
		t.Fatalf("a mesma marca entrou %d vezes na fila, queria 1", n)
	}
	if e := marcaEstado("M1"); e != marcaEstadoEspera {
		t.Errorf("estado = %q, queria %q", e, marcaEstadoEspera)
	}

	// marca velha (Mac dormindo): não roda sozinha e não é registrada
	beatitudeOnMarca(msgTexto("M2", marcaTesteMilena, "#bea outra coisa", true, agora.Add(-30*time.Minute)))
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	n = len(enfileiradas)
	mu.Unlock()
	if n != 1 || marcaEstado("M2") != "" {
		t.Errorf("marca atrasada não deveria rodar sozinha (fila %d, estado %q)", n, marcaEstado("M2"))
	}

	// marca feita não volta a rodar nem pela execução
	marcaMudarEstado("M1", marcaEstadoFeita)
	beatitudeMarcaMordomo = func(string, []beatitudeAnexo, beatitudeOpcoes) (string, beatitudeMedida, error) {
		t.Fatal("o mordomo não deveria rodar para marca já feita")
		return "", beatitudeMedida{}, nil
	}
	beatitudeExecutarMarca(marcaBea{WaID: "M1", Chat: marcaTesteMilena, Em: agora, Pedido: "x"})
}

func TestMarcaEnviadaPelaPonteNuncaViraMarca(t *testing.T) {
	novoMarcaAmbiente(t)
	agora := time.Now()
	marcaAnotarEnvioDaPonte("P1", "Oi Milena, combinado #bea", agora)
	marcaAnotarEnvioDaPonte("P2", "texto sem marca", agora)
	if e := marcaEstado("P1"); e != marcaEstadoPonte {
		t.Errorf("envio da ponte com #bea: estado %q, queria %q", e, marcaEstadoPonte)
	}
	if e := marcaEstado("P2"); e != "" {
		t.Errorf("envio sem marca não precisa de registro (estado %q)", e)
	}
	inserirMsg(t, "P1", marcaTesteMilena, "Oi Milena, combinado #bea", true, agora, "")
	if l := marcaPendentesDeHoje(agora.Add(time.Second)); len(l) != 0 {
		t.Errorf("o #agir não pode pegar o que a ponte mandou: %+v", l)
	}
}

// ---------------------------------------------------------------- #agir

func TestMarcaAgirSoAsDeHojeNaoTratadas(t *testing.T) {
	a := novoMarcaAmbiente(t)
	agora := time.Now()
	hoje := agora.In(panelLoc)
	meiaNoite := time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, panelLoc)
	em := func(seg int) time.Time { // hoje, em ordem, sem passar de agora
		t0 := meiaNoite.Add(time.Duration(seg) * time.Second)
		if t0.After(agora) {
			t0 = agora.Add(-time.Duration(100-seg) * time.Millisecond)
		}
		return t0
	}
	inserirMsg(t, "H1", marcaTesteMilena, "#bea, criar e enviar invite", true, em(1), "")       // nunca vista: entra
	inserirMsg(t, "H2", marcaTesteMilena, "#bea já feita", true, em(2), "")                     // feita
	inserirMsg(t, "H3", marcaTesteOutroCh, "#BEA marca o jantar", true, em(3), "")              // esperando (reinício): entra
	inserirMsg(t, "H4", marcaTesteMilena, "#bea da ponte", true, em(4), "")                     // mandada pela ponte
	inserirMsg(t, "H5", marcaTesteMilena, "#bea de ontem", true, meiaNoite.Add(-time.Hour), "") // ontem
	inserirMsg(t, "H6", marcaTesteMilena, "#bea da Milena", false, em(5), "")                   // da outra pessoa
	inserirMsg(t, "H7", marcaTesteGrupo, "#bea no grupo", true, em(6), "")                      // grupo Beatitude
	inserirMsg(t, "H8", marcaTesteMilena, "#beatriz chegou", true, em(7), "")                   // não é marca
	inserirMsg(t, "H9", marcaTesteMilena, "#bea na foto", true, em(8), "image")                 // legenda de mídia
	inserirMsg(t, "H10", marcaTesteMilena, "#bea falhou", true, em(9), "")                      // falhou (já avisado)
	marcaReservar(marcaBea{WaID: "H2", Chat: marcaTesteMilena, Em: em(2), Pedido: "x"})
	marcaMudarEstado("H2", marcaEstadoFeita)
	marcaReservar(marcaBea{WaID: "H3", Chat: marcaTesteOutroCh, Em: em(3), Pedido: "x"})
	marcaAnotarEnvioDaPonte("H4", "#bea da ponte", em(4))
	marcaReservar(marcaBea{WaID: "H10", Chat: marcaTesteMilena, Em: em(9), Pedido: "x"})
	marcaMudarEstado("H10", marcaEstadoFalhou)

	var ids []string
	for _, m := range marcaPendentesDeHoje(agora) {
		ids = append(ids, m.WaID+"="+m.Pedido)
	}
	quer := []string{"H1=criar e enviar invite", "H3=marca o jantar"}
	if strings.Join(ids, "|") != strings.Join(quer, "|") {
		t.Fatalf("pendentes = %v, queria %v", ids, quer)
	}

	var mu sync.Mutex
	var fila []string
	marcaEnfileirar = func(m marcaBea) {
		mu.Lock()
		fila = append(fila, m.WaID)
		mu.Unlock()
	}
	marcaAgir(agora)
	esperarAte(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(fila) == 2 })
	mu.Lock()
	got := strings.Join(fila, ",")
	mu.Unlock()
	if got != "H1,H3" && got != "H3,H1" {
		t.Errorf("fila = %q, queria H1 e H3", got)
	}
	if s := a.sends(); len(s) == 0 || !strings.Contains(s[0], "2 marcas #bea de hoje") {
		t.Errorf("aviso do #agir: %v", s)
	}
	// "#agir" de novo, com as duas na fila: nada a mais
	marcaAgir(agora)
	if s := a.sends(); !strings.Contains(s[len(s)-1], "nenhuma marca") {
		t.Errorf("segundo #agir deveria dizer que não há nada: %v", s)
	}
	if !marcaEhAgir("#agir") || !marcaEhAgir(" #AGIR ") || marcaEhAgir("#agir agora") || marcaEhAgir("agir") {
		t.Error("reconhecimento do #agir")
	}
}

func TestMarcaAvisoAoConectarUmaVez(t *testing.T) {
	a := novoMarcaAmbiente(t)
	agora := time.Now()
	inserirMsg(t, "W1", marcaTesteMilena, "#bea marca sexta", true, agora.Add(-time.Second), "")
	marcaAvisarPendentes(agora)
	marcaAvisarPendentes(agora) // nova conexão, mesmo quadro: não repete
	s := a.sends()
	if len(s) != 1 || !strings.Contains(s[0], "1 marca #bea de hoje") || !strings.Contains(s[0], "#agir") {
		t.Fatalf("aviso ao conectar: %v", s)
	}
	if marcaEstado("W1") != "" {
		t.Error("o aviso não processa nem registra a marca")
	}
}

// ---------------------------------------------------------------- criar-evento

func TestCriarEventoRespostasDoServidor(t *testing.T) {
	a := novoMarcaAmbiente(t)
	casos := []struct {
		nome      string
		ev        beatitudeEvento
		status    int
		corpo     string
		contem    []string
		naoContem []string
		comAcao   bool
	}{
		{"sem convidados", beatitudeEvento{Titulo: "Ligar para a Milena", Inicio: "2026-12-04T09:00"},
			200, `{"degrau":1,"canal":"agenda_propria","link":"https://calendar.google.com/e/9","frase":"Pronto: Ligar para a Milena amanhã às 9h."}`,
			[]string{"Ligar para a Milena amanhã às 9h", "https://calendar.google.com/e/9"}, []string{"sim"}, true},
		{"com convidados", beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-04T14:00", Convidados: []string{"milena@exemplo.com"}},
			200, `{"degrau":2,"canal":"convite","acao_id":"a-1","numero":7,"status":"aguardando_sim","frase":"Convite para a Milena sexta às 14h. Responda sim 7."}`,
			[]string{"sim 7", "Convite para a Milena"}, []string{"Nada foi"}, true},
		{"número em texto e frase sem ele", beatitudeEvento{Titulo: "Café", Inicio: "2026-12-04T10:00", Convidados: []string{"x@y.com"}},
			200, `{"degrau":2,"canal":"convite","acao_id":"a-2","numero":"12","status":"aguardando_sim","frase":"Convite do café pronto."}`,
			[]string{"Convite do café pronto.", "*sim 12*"}, nil, true},
		{"convite sem número", beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-04T14:00", Convidados: []string{"m@x.com"}},
			200, `{"degrau":2,"canal":"convite","status":"aguardando_sim"}`,
			[]string{"nada espera o seu sim", "nada foi enviado"}, []string{"sim 1"}, false},
		{"fallback 422 sem agenda do iPhone", beatitudeEvento{Titulo: "Jantar", Inicio: "2026-12-05T20:00"},
			422, `{"erro":"agenda_nao_conectada","fallback_local":true}`,
			[]string{"Google ou Microsoft não está conectada", "Nada foi criado"}, nil, false},
		{"403 bloqueada", beatitudeEvento{Titulo: "X", Inicio: "2026-12-05T20:00"},
			403, `{"erro":"bloqueada"}`, []string{beatitudeEventoBloqueado}, nil, false},
		{"400", beatitudeEvento{Titulo: "X", Inicio: "2026-12-05T20:00"},
			400, `{"erro":"inicio_invalido"}`, []string{"o Beatitude recusou (código 400)", "Nada foi criado"}, []string{"Pronto", "inicio_invalido"}, false},
		{"400 com frase", beatitudeEvento{Titulo: "X", Inicio: "2026-12-05T20:00"},
			400, `{"erro":"corpo_invalido","frase":"Faltou o horário do evento."}`, []string{"Faltou o horário do evento", "Nada foi criado"}, []string{"corpo_invalido", "veio incompleto"}, false},
		{"400 sem frase, código conhecido", beatitudeEvento{Titulo: "X", Inicio: "2026-12-05T20:00"},
			400, `{"erro":"corpo_invalido"}`, []string{"o evento veio incompleto"}, []string{"corpo_invalido"}, false},
		{"422 sem fallback", beatitudeEvento{Titulo: "X", Inicio: "2026-12-05T20:00"},
			422, `{"erro":"sem_contato"}`, []string{"a pessoa não tem e-mail em Pessoas", "Nada foi criado"}, []string{"sem_contato"}, false},
		{"502", beatitudeEvento{Titulo: "X", Inicio: "2026-12-05T20:00"},
			502, `{"erro":"criar_evento_falhou","frase":"A agenda do Google não respondeu."}`, []string{"A agenda do Google não respondeu", "Nada foi criado"}, nil, false},
	}
	for _, c := range casos {
		c := c
		a.resposta = func(beatitudeEvento) (int, string) { return c.status, c.corpo }
		linha, acao := beatitudeCriarEvento(c.ev, "wa-"+c.nome)
		for _, s := range c.contem {
			if !strings.Contains(linha, s) {
				t.Errorf("%s: %q deveria conter %q", c.nome, linha, s)
			}
		}
		for _, s := range c.naoContem {
			if strings.Contains(linha, s) {
				t.Errorf("%s: %q não deveria conter %q", c.nome, linha, s)
			}
		}
		if c.comAcao != (acao.Resumo != "") {
			t.Errorf("%s: ação ao app = %+v", c.nome, acao)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.eventos) != len(casos) {
		t.Fatalf("o servidor recebeu %d eventos, queria %d", len(a.eventos), len(casos))
	}
	if ev := a.eventos[1]; ev.EventoID != "wa-com convidados" || ev.Fuso != beatitudeFusoPadrao || ev.Meet == nil || !*ev.Meet {
		t.Errorf("corpo do convite: %+v", ev)
	}
	if ev := a.eventos[0]; ev.Meet != nil {
		t.Errorf("sem convidados, meet fica com o padrão do servidor: %+v", ev)
	}
}

func TestCriarEventoFallbackNoIPhone(t *testing.T) {
	a := novoMarcaAmbiente(t)
	a.resposta = func(beatitudeEvento) (int, string) { return 422, `{"fallback_local":true}` }
	var gravado beatitudeEvento
	beatitudeAgendaLocal = func(ev beatitudeEvento) (*agendaEvento, error) {
		gravado = ev
		return &agendaEvento{Titulo: ev.Titulo}, nil
	}
	linha, acao := beatitudeCriarEvento(beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-04T14:00", Convidados: []string{"m@x.com"}}, "wa-1")
	if gravado.Titulo != "Reunião" || !strings.Contains(linha, "agenda do iPhone") || !strings.Contains(linha, "não foi enviado") || acao.Resumo == "" {
		t.Errorf("fallback: %q %+v", linha, acao)
	}
	// sem par com o app: vai direto à reserva, sem chamar o servidor
	ponte.cfg = ponteConfig{}
	antes := len(a.corpos())
	linha, _ = beatitudeCriarEvento(beatitudeEvento{Titulo: "Café", Inicio: "2026-12-04T10:00"}, "wa-2")
	if len(a.corpos()) != antes || !strings.Contains(linha, "não está pareado") {
		t.Errorf("sem par: %q", linha)
	}
}

func TestTirarEventos(t *testing.T) {
	r := "Combinado.\n<evento>{\"titulo\":\"A\",\"inicio\":\"2026-12-04 09:00\"}</evento>\n<evento>{\"titulo\":\"\",\"inicio\":\"x\"}</evento>\n<evento>não é json</evento>"
	vis, evs, ruins := beatitudeTirarEventos(r)
	if vis != "Combinado." || len(evs) != 1 || ruins != 2 || evs[0].Inicio != "2026-12-04T09:00" {
		t.Errorf("tirar eventos: %q %+v %d", vis, evs, ruins)
	}
	if got := beatitudeSemNumeroDeSim("Marquei.\nResponda sim 3 para enviar.\nEstá esperando o seu sim."); got != "Marquei." {
		t.Errorf("linhas de sim do mordomo: %q", got)
	}
	if beatitudeEventoID("abc", 0) != "abc" || beatitudeEventoID("abc", 1) != "abc#2" {
		t.Error("evento_id")
	}
}

// ---------------------------------------------------------------- fluxo inteiro

func TestMarcaFluxoInteiroSemEscritaNaOrigem(t *testing.T) {
	a := novoMarcaAmbiente(t)
	a.resposta = func(beatitudeEvento) (int, string) {
		return 200, `{"degrau":2,"canal":"convite","acao_id":"a-9","numero":7,"status":"aguardando_sim","frase":"Convite para a Milena sexta às 14h. Responda sim 7."}`
	}
	agora := time.Now().Add(-3 * time.Minute)
	inserirMsg(t, "C0", marcaTesteMilena, "conversa velha demais", false, agora.Add(-30*time.Hour), "")
	inserirMsg(t, "C1", marcaTesteMilena, "Topo sexta às 14h, meu e-mail é milena@exemplo.com", false, agora.Add(-5*time.Minute), "")
	inserirMsg(t, "C2", marcaTesteMilena, "Fechado então", true, agora.Add(-4*time.Minute), "")
	inserirMsg(t, "MK", marcaTesteMilena, "#beatitude, criar e enviar invite", true, agora, "")
	inserirMsg(t, "C3", marcaTesteMilena, "Pode ser no Meet", false, agora.Add(time.Minute), "")
	inserirMsg(t, "C4", marcaTesteMilena, "fora da janela de 2 minutos", false, agora.Add(3*time.Minute), "")
	inserirMsg(t, "Z1", marcaTesteOutroCh, "conversa de outra pessoa", false, agora, "")

	var pedidoAoMordomo string
	var opcRecebidas beatitudeOpcoes
	enviarEm := time.Now().Add(2 * time.Hour).In(panelLoc).Format("2006-01-02 15:04")
	beatitudeMarcaMordomo = func(pedido string, _ []beatitudeAnexo, opc beatitudeOpcoes) (string, beatitudeMedida, error) {
		pedidoAoMordomo, opcRecebidas = pedido, opc
		return "A Milena topou sexta às 14h.\nResponda sim 3 para enviar.\n" +
			`<rascunhos>[{"n":1,"chat_jid":"` + marcaTesteMilena + `","texto":"Te mandei o convite","enviar_em":"` + enviarEm + `"}]</rascunhos>` +
			`<evento>{"titulo":"Reunião com a Milena","inicio":"2026-12-04T14:00","fim":"2026-12-04T15:00","convidados":["milena@exemplo.com"]}</evento>`, beatitudeMedida{}, nil
	}

	m, ok := marcaDaMensagem(msgTexto("MK", marcaTesteMilena, "#beatitude, criar e enviar invite", true, agora), marcaTesteGrupo)
	if !ok || !marcaReservar(m) {
		t.Fatal("marca não reconhecida")
	}
	beatitudeExecutarMarca(m)

	// o mordomo leu só esta conversa, na janela certa
	for _, s := range []string{"Topo sexta às 14h", "Fechado então", "Pode ser no Meet", "criar e enviar invite", "Milena Vitorio"} {
		if !strings.Contains(pedidoAoMordomo, s) {
			t.Errorf("o pedido ao mordomo deveria ter %q:\n%s", s, pedidoAoMordomo)
		}
	}
	for _, s := range []string{"conversa velha demais", "fora da janela", "conversa de outra pessoa"} {
		if strings.Contains(pedidoAoMordomo, s) {
			t.Errorf("o pedido ao mordomo não deveria ter %q", s)
		}
	}
	if !opcRecebidas.SemContextoPronto || !opcRecebidas.SemProgramar || opcRecebidas.EventoID != "MK" {
		t.Errorf("opções da marca: %+v", opcRecebidas)
	}

	// o grupo: aviso antes, cartão, número do servidor (7), nunca o do mordomo (3)
	s := a.sends()
	tudo := strings.Join(s, "\n---\n")
	if len(s) == 0 || !strings.Contains(s[0], `vi #bea na conversa com Milena Vitorio: "criar e enviar invite". Estou olhando.`) {
		t.Errorf("primeira mensagem ao grupo: %v", s)
	}
	if !strings.Contains(tudo, "sim 7") || strings.Contains(tudo, "sim 3") {
		t.Errorf("o número no grupo tem de ser o do servidor:\n%s", tudo)
	}
	if strings.Contains(tudo, "Topo sexta") || strings.Contains(tudo, "milena@exemplo.com") {
		t.Errorf("o grupo não pode citar a mensagem dela:\n%s", tudo)
	}

	// nada sai sozinho para a conversa de origem: o rascunho com horário espera o sim
	var agendado, total int
	_ = panel.store.db.QueryRow(`SELECT COUNT(*), COUNT(agendamento_id) FROM beatitude_rascunhos WHERE chat_jid = ?`, marcaTesteMilena).Scan(&total, &agendado)
	if total != 1 || agendado != 0 {
		t.Errorf("rascunho para a origem: %d gravados, %d programados (queria 1 e 0)", total, agendado)
	}
	var progs int
	_ = panel.store.db.QueryRow(`SELECT COUNT(*) FROM panel_schedules`).Scan(&progs)
	if progs != 0 {
		t.Errorf("%d mensagens programadas pelo painel; queria nenhuma", progs)
	}

	// o evento foi ao servidor com o wa_id da marca
	a.mu.Lock()
	evs := append([]beatitudeEvento(nil), a.eventos...)
	a.mu.Unlock()
	if len(evs) != 1 || evs[0].EventoID != "MK" || len(evs[0].Convidados) != 1 {
		t.Errorf("evento ao servidor: %+v", evs)
	}

	// registro: só o pedido dela vai ao app e ao beatitude_runs
	esperarAte(t, func() bool {
		for _, c := range a.corpos() {
			if strings.Contains(c, "resposta_mordomo") && strings.Contains(c, "marca:MK") {
				return true
			}
		}
		return false
	})
	var falou bool
	for _, c := range a.corpos() {
		if !strings.HasPrefix(c, falasRota) {
			continue
		}
		if strings.Contains(c, "Topo sexta") || strings.Contains(c, "Pode ser no Meet") {
			t.Errorf("texto da outra pessoa foi ao servidor: %s", c)
		}
		if strings.Contains(c, `"wa_id":"marca:MK"`) && strings.Contains(c, "#bea na conversa com Milena Vitorio: criar e enviar invite") && strings.Contains(c, `"processar":false`) {
			falou = true
		}
	}
	if !falou {
		t.Errorf("a marca não foi espelhada em falas-do-grupo: %v", a.corpos())
	}
	var pedidoRun string
	_ = panel.store.db.QueryRow(`SELECT pedido FROM beatitude_runs ORDER BY id DESC LIMIT 1`).Scan(&pedidoRun)
	if pedidoRun != "#bea na conversa com Milena Vitorio: criar e enviar invite" {
		t.Errorf("beatitude_runs guardou %q", pedidoRun)
	}
	if e := marcaEstado("MK"); e != marcaEstadoFeita {
		t.Errorf("estado final %q", e)
	}
}

// ---------------------------------------------------------------- ajustes 04-12

func eventoTimeoutCurto(t *testing.T) {
	t.Helper()
	antigoT, antigoR := beatitudeEventoTimeout, beatitudeEventoRetentativa
	beatitudeEventoTimeout, beatitudeEventoRetentativa = 150*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { beatitudeEventoTimeout, beatitudeEventoRetentativa = antigoT, antigoR })
}

func TestCriarEventoTimeoutNaPrimeiraEOKNaSegunda(t *testing.T) {
	a := novoMarcaAmbiente(t)
	eventoTimeoutCurto(t)
	var chamadas int32
	a.responder(func(beatitudeEvento) (int, string) {
		if atomic.AddInt32(&chamadas, 1) == 1 {
			time.Sleep(400 * time.Millisecond) // a resposta se perde
		}
		return 200, `{"degrau":1,"canal":"agenda_propria","link":"https://calendar.google.com/e/5","frase":"Evento criado no Google Agenda."}`
	})
	linha, acao := beatitudeCriarEvento(beatitudeEvento{Titulo: "Ligar para a Milena", Inicio: "2026-12-05T09:00"}, "wa-rede")
	if strings.Contains(linha, "Nada foi criado") || strings.Contains(linha, "confirmação") || strings.Count(linha, "Pronto") != 1 {
		t.Errorf("linha: %q", linha)
	}
	if !strings.Contains(linha, "Ligar para a Milena") || acao.Resumo == "" {
		t.Errorf("linha sem o evento: %q", linha)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.eventos) != 2 || a.eventos[0].EventoID != "wa-rede" || a.eventos[1].EventoID != "wa-rede" {
		t.Fatalf("as duas chamadas têm de levar o mesmo evento_id: %+v", a.eventos)
	}
	b0, _ := json.Marshal(a.eventos[0])
	b1, _ := json.Marshal(a.eventos[1])
	if string(b0) != string(b1) {
		t.Errorf("corpo mudou entre as tentativas:\n%s\n%s", b0, b1)
	}
}

func TestCriarEventoTimeoutNasDuas(t *testing.T) {
	a := novoMarcaAmbiente(t)
	eventoTimeoutCurto(t)
	a.responder(func(beatitudeEvento) (int, string) {
		time.Sleep(400 * time.Millisecond)
		return 200, `{"degrau":1}`
	})
	linha, acao := beatitudeCriarEvento(beatitudeEvento{Titulo: "Jantar", Inicio: "2026-12-05T20:00"}, "wa-x")
	quer := `Não tive confirmação do Beatitude para "Jantar". Confira na agenda (ou em Ações, no app) antes de pedir de novo.`
	if linha != quer || acao.Resumo != "" {
		t.Errorf("linha %q, queria %q", linha, quer)
	}
	a.mu.Lock()
	n := len(a.eventos)
	a.mu.Unlock()
	if n != 2 {
		t.Errorf("%d tentativas, queria 2", n)
	}
	// 5xx sem corpo do app (gateway) também é "sem resposta"
	a.responder(func(beatitudeEvento) (int, string) { return 504, "Gateway Timeout" })
	if linha, _ := beatitudeCriarEvento(beatitudeEvento{Titulo: "Jantar", Inicio: "2026-12-05T20:00"}, "wa-y"); linha != quer {
		t.Errorf("504 sem corpo: %q", linha)
	}
}

func TestCriarEvento422SemFraseTraduzCodigo(t *testing.T) {
	a := novoMarcaAmbiente(t)
	a.responder(func(beatitudeEvento) (int, string) { return 422, `{"erro":"google_agenda_nao_conectada"}` })
	linha, _ := beatitudeCriarEvento(beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-05T14:00", Convidados: []string{"m@x.com"}}, "wa-g")
	if !strings.Contains(linha, "para convidar alguém, conecte o Google Agenda ou o Outlook em Ajustes do Beatitude") || strings.Contains(linha, "google_agenda_nao_conectada") {
		t.Errorf("linha: %q", linha)
	}
}

func TestCriarEventoDegrau1FraseCurtaTrazTituloEHora(t *testing.T) {
	novoMarcaAmbiente(t) // servidor falso devolve "Evento criado no Google Agenda."
	inicio := time.Now().In(panelLoc).AddDate(0, 0, 1)
	inicio = time.Date(inicio.Year(), inicio.Month(), inicio.Day(), 9, 0, 0, 0, panelLoc)
	linha, _ := beatitudeCriarEvento(beatitudeEvento{Titulo: "Ligar para a Milena", Inicio: inicio.Format("2006-01-02T15:04")}, "wa-d1")
	quer := "Pronto: \"Ligar para a Milena\" está na sua agenda, amanhã às 09:00.\nhttps://calendar.google.com/e/1"
	if linha != quer {
		t.Errorf("linha %q, queria %q", linha, quer)
	}
}

func TestCriarEvento422AgendaNaoConectadaTextoNovo(t *testing.T) {
	a := novoMarcaAmbiente(t)
	quer := "para convidar alguém, conecte o Google Agenda ou o Outlook em Ajustes do Beatitude"
	for _, cod := range []string{"agenda_nao_conectada", "google_agenda_nao_conectada"} {
		a.responder(func(beatitudeEvento) (int, string) { return 422, `{"erro":"` + cod + `"}` })
		linha, _ := beatitudeCriarEvento(beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-05T14:00", Convidados: []string{"m@x.com"}}, "wa-"+cod)
		if !strings.Contains(linha, quer) || strings.Contains(linha, cod) {
			t.Errorf("%s: linha %q", cod, linha)
		}
	}
}

func TestCriarEventoDegrau2ComProvedorUsaFraseDoServidor(t *testing.T) {
	a := novoMarcaAmbiente(t)
	a.responder(func(beatitudeEvento) (int, string) {
		return 200, `{"degrau":2,"canal":"convite","acao_id":"a-5","numero":4,"status":"aguardando_sim","provedor":"outlook","frase":"Convite pelo Outlook, com Teams, sexta às 14h. Responda sim 4."}`
	})
	linha, acao := beatitudeCriarEvento(beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-05T14:00", Convidados: []string{"m@x.com"}}, "wa-p")
	if linha != "Convite pelo Outlook, com Teams, sexta às 14h. Responda sim 4." || acao.Resumo == "" {
		t.Errorf("linha %q", linha)
	}
	a.responder(func(beatitudeEvento) (int, string) {
		return 200, `{"degrau":2,"canal":"convite","acao_id":"a-6","numero":5,"status":"aguardando_sim","provedor":"google"}`
	})
	linha, _ = beatitudeCriarEvento(beatitudeEvento{Titulo: "Reunião", Inicio: "2026-12-05T14:00", Convidados: []string{"m@x.com"}}, "wa-q")
	if strings.Contains(linha, "Meet") || strings.Contains(linha, "Teams") || !strings.Contains(linha, "sim 5") {
		t.Errorf("sem frase, a ponte não fala de Meet nem Teams: %q", linha)
	}
}
