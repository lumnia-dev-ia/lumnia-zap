package main

// Os quatro ajustes de 04-12: pedido explícito vale como "abre", Chrome
// escolhido no perfil, aviso de horário só para quando enviar e aviso de
// bloco ausente só com rascunho numerado. Mais as ferramentas novas do
// Beatitude liberadas.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func filaNavegador(t *testing.T) func() []int64 {
	t.Helper()
	beatitude.mu.Lock()
	antiga := beatitude.fila
	beatitude.fila = nil
	beatitude.mu.Unlock()
	t.Cleanup(func() {
		beatitude.mu.Lock()
		beatitude.fila = antiga
		beatitude.mu.Unlock()
	})
	return func() []int64 {
		beatitude.mu.Lock()
		defer beatitude.mu.Unlock()
		var ids []int64
		for _, p := range beatitude.fila {
			if p.Navegador > 0 {
				ids = append(ids, p.Navegador)
			}
		}
		return ids
	}
}

const tarefaReserva = `Tudo certo. <navegador>{"tarefa":"No site do Coco Bambu, reservar mesa para 4 no sábado às 13h30 em nome dela; parar antes de confirmar se pedir cartão."}</navegador>`

// 1. Pedido explícito de reservar, marcar ou agendar vale como o "abre".
func TestNavegadorPedidoExplicitoValeComoAbre(t *testing.T) {
	storePreciso(t)
	naFila := filaNavegador(t)

	v, aviso, espera := beatitudeSepararNavegador(tarefaReserva, "reserva no Coco Bambu sábado 13h30 pra 4", true)
	if v != "Tudo certo." || espera || !strings.Contains(aviso, "Você pediu") || strings.Contains(aviso, "*abre*") {
		t.Fatalf("pedido explícito deveria começar sem abre: v=%q espera=%v aviso=%q", v, espera, aviso)
	}
	if !strings.Contains(aviso, "paro antes de pagar") {
		t.Fatalf("a parada continua dita: %q", aviso)
	}
	if ids := naFila(); len(ids) != 1 {
		t.Fatalf("a tarefa entra na fila na hora: %v", ids)
	}
	if id, _ := beatitudeNavPendente(); id != 0 {
		t.Fatalf("a automática não fica esperando abre (id %d)", id)
	}
	if beatitudeEhAprovacaoNavegador("abre") {
		t.Fatal("abre solto não deveria achar tarefa pendente")
	}
}

func TestNavegadorSemPedidoExplicitoEsperaAbre(t *testing.T) {
	storePreciso(t)
	naFila := filaNavegador(t)
	casos := []struct {
		pedido      string
		podeSozinho bool
	}{
		{"vê se tem mesa no Coco Bambu sábado", true},       // consulta, não manda reservar
		{"não reserva ainda, só vê o preço", true},          // negado
		{"reserva no Coco Bambu sábado 13h30 pra 4", false}, // delegada: o pedido é da ponte
	}
	for _, c := range casos {
		_, aviso, espera := beatitudeSepararNavegador(tarefaReserva, c.pedido, c.podeSozinho)
		if !espera || !strings.Contains(aviso, "Responda *abre*") {
			t.Errorf("%q: deveria esperar o abre: espera=%v aviso=%q", c.pedido, espera, aviso)
		}
	}
	if ids := naFila(); len(ids) != 0 {
		t.Fatalf("nada roda sem abre: %v", ids)
	}
	if id, _ := beatitudeNavPendente(); id == 0 {
		t.Fatal("a última proposta fica pendente do abre")
	}
}

func TestNavegadorPedidoExplicito(t *testing.T) {
	sim := []string{"reserva mesa no Coco Bambu", "Pode reservar o hotel", "marca a consulta no site da clínica", "agenda o corte no site do salão", "Marque para sábado"}
	nao := []string{"vê o preço do hotel", "não reserva ainda", "nunca marque nada sem me perguntar", "quanto custa a passagem?", "a marcação do voo"}
	for _, p := range sim {
		if !beatitudeNavPedidoExplicito(p) {
			t.Errorf("%q deveria valer como pedido explícito", p)
		}
	}
	for _, p := range nao {
		if beatitudeNavPedidoExplicito(p) {
			t.Errorf("%q não deveria valer como pedido explícito", p)
		}
	}
}

// 1b. Correção depois de uma tarefa aprovada refaz sem novo "abre"; sem
// tarefa aprovada, "corrige" não autoriza nada.
func TestNavegadorCorrecaoRefazSemAbre(t *testing.T) {
	storePreciso(t)
	naFila := filaNavegador(t)
	corrigida := `<navegador>{"tarefa":"Mesma reserva, agora com o telefone dela do Caderno.","corrige":true}</navegador>`

	_, aviso, espera := beatitudeSepararNavegador(corrigida, "o telefone é o do caderno", true)
	if !espera || len(naFila()) != 0 {
		t.Fatalf("sem tarefa aprovada, corrige não autoriza: espera=%v aviso=%q", espera, aviso)
	}

	// uma tarefa aprovada há 10 minutos
	_, _ = panel.store.db.Exec(`INSERT INTO beatitude_navegador (tarefa, criado_em, iniciado_em, leitura) VALUES ('reserva', ?, ?, 0)`,
		time.Now().Add(-15*time.Minute), time.Now().Add(-10*time.Minute))
	_, aviso, espera = beatitudeSepararNavegador(corrigida, "o telefone é o do caderno", true)
	if espera || !strings.Contains(aviso, "Refaço a tarefa que você aprovou") || len(naFila()) != 1 {
		t.Fatalf("correção deveria rodar sem abre: espera=%v aviso=%q fila=%v", espera, aviso, naFila())
	}

	// aprovada há mais que a janela: volta a pedir o abre
	_, _ = panel.store.db.Exec(`UPDATE beatitude_navegador SET iniciado_em = ?`, time.Now().Add(-3*time.Hour))
	if _, _, espera := beatitudeSepararNavegador(corrigida, "o telefone é o do caderno", true); !espera {
		t.Fatal("tarefa aprovada fora da janela não autoriza correção")
	}
}

// Leitura segue como antes: roda na hora, sem abre.
func TestNavegadorLeituraSegueIgual(t *testing.T) {
	storePreciso(t)
	naFila := filaNavegador(t)
	_, aviso, espera := beatitudeSepararNavegador(`<navegador>{"tarefa":"voos SP-Rio sexta","leitura":true}</navegador>`, "vê voos", true)
	if espera || !strings.Contains(aviso, "Só consulta") || len(naFila()) != 1 {
		t.Fatalf("leitura: espera=%v aviso=%q", espera, aviso)
	}
}

// 2. Chrome escolhido no perfil: com navegador.chrome_id, sem a regra de
// "mais de um"; sem ele, pergunta e a escolha é gravada com gravar_navegador.
func TestRegraChromeUsaIdDoPerfil(t *testing.T) {
	r := beatitudeRegraChrome()
	for _, quer := range []string{"ler_perfil", "navegador.chrome_id", "sem perguntar", "havendo mais de um, pare e pergunte", "id de cada um"} {
		if !strings.Contains(r, quer) {
			t.Errorf("regra do Chrome sem %q: %s", quer, r)
		}
	}
	i, j := strings.Index(r, "navegador.chrome_id"), strings.Index(r, "havendo mais de um")
	if i < 0 || j < 0 || i > j {
		t.Errorf("o id do perfil tem de vir antes da regra de mais de um Chrome: %s", r)
	}
	b, err := os.ReadFile("beatitude.go")
	if err != nil {
		t.Fatal(err)
	}
	fonte := string(b)
	if !strings.Contains(fonte, `{"navegador_escolha", `) || !strings.Contains(fonte, "gravar_navegador") {
		t.Error("o mordomo precisa da regra que grava a escolha com gravar_navegador")
	}
}

// Ferramentas do Beatitude liberadas (mordomo, navegador e executor):
// gravar_navegador, buscar_lugar, registrar_reserva.
func TestFerramentasNovasDoBeatitudeLiberadas(t *testing.T) {
	liberadas, negadas := beatitudeMontarListas(nil)
	listas := map[string][2][]string{
		"mordomo":   {liberadas, negadas},
		"navegador": {beatitudeNavLiberadas, beatitudeFerramentasNegadas},
	}
	for nome, l := range listas {
		for _, f := range []string{"gravar_navegador", "buscar_lugar", "registrar_reserva", "ler_perfil"} {
			for _, servidor := range []string{"mcp__beatitude__", "mcp__claude_ai_Beatitude__"} {
				if !ferramentaCoberta(servidor+f, l[0]) || ferramentaCoberta(servidor+f, l[1]) {
					t.Errorf("%s: %s%s deveria estar liberada", nome, servidor, f)
				}
			}
		}
	}
}

// ferramentaCoberta: como o Claude Code lê --allowedTools/--disallowedTools:
// o nome exato ou o servidor inteiro (mcp__servidor).
func ferramentaCoberta(ferramenta string, lista []string) bool {
	for _, x := range lista {
		if x == ferramenta || strings.HasPrefix(ferramenta, x+"__") {
			return true
		}
	}
	return false
}

// 3. "Você citou um horário": só quando o pedido diz QUANDO ENVIAR.
func TestHorarioSoQuandoDizQuandoEnviar(t *testing.T) {
	quando := []string{
		"manda às 9h pro Pedro",
		"amanhã cedo responde a Marina",
		"responde a Marina amanhã cedo",
		"manda amanhã pro Coco Bambu pedindo mesa",
		"às 8h30 escreve pra Cris que chego atrasado",
	}
	conteudo := []string{
		"manda pro Coco Bambu: reserva para 4 às 13h30 no sábado",
		"reserva às 13h30 no Coco Bambu",
		"responde que 13h30 está ótimo",
		"manda pro Pedro confirmando a reunião das 15h",
		"pede mesa para 4 às 20h no Fasano",
		"manda pra clínica perguntando se tem consulta às 10h",
	}
	for _, p := range quando {
		if !beatitudePedidoTemHorario(p) {
			t.Errorf("%q diz quando enviar", p)
		}
	}
	for _, p := range conteudo {
		if beatitudePedidoTemHorario(p) {
			t.Errorf("%q: o horário é conteúdo, não quando enviar", p)
		}
	}
	// e o efeito no cartão: rascunho sem enviar_em não trava
	defer storeAgendado(t)()
	bloco := `<rascunhos>[{"n":1,"chat_jid":"5511999990000@s.whatsapp.net","texto":"Oi! Mesa para 4 às 13h30 no sábado, em nome de Lisiane?"}]</rascunhos>`
	info := beatitudeTratarRascunhos(bloco, "1203@g.us", "manda pro restaurante: reserva para 4 às 13h30 no sábado")
	if strings.Contains(info.Cartao, "citou um horário") || strings.Contains(info.Cartao, "sem horário marcado") {
		t.Fatalf("horário de conteúdo não deveria travar: %q", info.Cartao)
	}
	info = beatitudeTratarRascunhos(bloco, "1203@g.us", "manda às 9h pro restaurante pedindo a mesa")
	if !strings.Contains(info.Cartao, "citou um horário") {
		t.Fatalf("pedido com hora de envio e rascunho sem enviar_em continua travando: %q", info.Cartao)
	}
}

// 4. "O texto da mensagem não veio": só com rascunho numerado anunciado.
func TestAvisoSemBlocoSoComRascunhoNumerado(t *testing.T) {
	defer storeAgendado(t)()
	avisa := []string{
		"Rascunho 1 para a Marina, sai amanhã às 8h.",
		"Deixei o rascunho *2* para o Pedro.",
		"*3 · Coco Bambu*",
		"Programei a mensagem 4 para às 9h.",
	}
	cala := []string{
		"Deixei o rascunho no Gmail para o contador.",
		"Os rascunhos de ontem ainda esperam o seu sim.",
		"Rascunho para o Fagotti, com envio amanhã às 8h.",
		"Reservei a mesa para 4 às 13h30.",
		"O rascunho do convite ficou como ação *1*: responda *sim 1*.",
	}
	for _, s := range avisa {
		if i := beatitudeTratarRascunhos(s, "1203@g.us", "x"); i.Cartao != beatitudeAvisoSemBloco {
			t.Errorf("%q anuncia rascunho numerado sem bloco: %q", s, i.Cartao)
		}
	}
	for _, s := range cala {
		if i := beatitudeTratarRascunhos(s, "1203@g.us", "x"); i.Cartao != "" {
			t.Errorf("%q não deveria ganhar aviso: %q", s, i.Cartao)
		}
	}
}
