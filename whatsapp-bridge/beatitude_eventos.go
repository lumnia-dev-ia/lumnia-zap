package main

// Eventos de agenda pela rota do Beatitude (03-12).
//
// O mordomo não cria evento por ferramenta. Ele devolve, no fim da resposta,
// um bloco <evento>{...}</evento>; a ponte manda à rota criar-evento do app,
// que grava no Google ou no Microsoft da pessoa. O que vai ao grupo é o que o
// SERVIDOR devolveu: o link, ou a frase e o número para o sim. A ponte nunca
// diz que algo foi criado ou que espera o sim sem a confirmação do servidor.
//
// Reserva: só quando o servidor responde 422 com fallback_local (agenda do
// app não conectada), ou quando este computador não está pareado com o app,
// a ponte grava na agenda do iPhone (agenda_apple.go), se estiver ligada.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	ponteRotaCriarEvento     = "/api/ponte/criar-evento"
	beatitudeFusoPadrao      = "America/Sao_Paulo"
	beatitudeAvisoEventoRuim = "O evento veio com defeito e eu descartei: *nada foi criado*. Peça de novo."
	beatitudeEventoBloqueado = "Isso eu não faço. Fica com você."
	beatitudeMaxEventos      = 5
)

const beatitudeRegraEvento = "Agenda: para CRIAR um evento, não use ferramenta de agenda (nem Google, nem Outlook, nem iPhone). Escreva no fim da resposta um bloco por evento, exatamente assim: " +
	"<evento>{\"titulo\":\"...\",\"inicio\":\"AAAA-MM-DDTHH:MM\",\"fim\":\"AAAA-MM-DDTHH:MM\",\"local\":\"...\",\"descricao\":\"...\",\"pessoa\":\"nome de quem está em Pessoas, se houver\",\"convidados\":[\"email@exemplo.com\"]}</evento>. " +
	"Só titulo e inicio são obrigatórios (horário de Brasília). Duração padrão quando ela não disser: almoço e jantar 1h30, reunião 1h, café 30 min, lembrete 15 min. " +
	"A ponte cria pelo Beatitude, na agenda Google ou Microsoft dela, e escreve no grupo o resultado: o link, ou o número para o sim quando há convidados (o convite sai pela agenda Google ou Microsoft dela). Não escreva Meet nem Teams: a frase da ponte diz. " +
	"No texto visível não diga que criou, não escreva número de sim e não diga que espera o sim: quem confirma é a ponte. " +
	"Convidados só com e-mail que ela deu ou que aparece na conversa; sem e-mail, crie sem convidados e diga em uma linha que falta o e-mail para convidar. " +
	"Confira conflito na agenda antes (ler continua liberado); havendo, crie só se ela foi explícita e avise. " +
	"Para AJUSTAR um evento que já existe, use update_event (Google) ou outlook_update_event (Microsoft), sem convidados. Não apague eventos."

// beatitudeEvento: o bloco do mordomo e o corpo mandado a criar-evento.
type beatitudeEvento struct {
	Titulo     string   `json:"titulo"`
	Inicio     string   `json:"inicio"`
	Fim        string   `json:"fim,omitempty"`
	Fuso       string   `json:"fuso,omitempty"`
	Local      string   `json:"local,omitempty"`
	Descricao  string   `json:"descricao,omitempty"`
	Dimensao   string   `json:"dimensao,omitempty"`
	Pessoa     string   `json:"pessoa,omitempty"`
	Convidados []string `json:"convidados,omitempty"`
	Meet       *bool    `json:"meet,omitempty"`
	Texto      string   `json:"texto,omitempty"`
	EventoID   string   `json:"evento_id,omitempty"`
}

var (
	beatitudeEventoRe = regexp.MustCompile(`(?s)<evento>\s*(.*?)\s*</evento>`)
	// linha do mordomo que fala em "sim N": com evento no lote, o número só
	// pode vir do servidor, então a linha sai (o servidor manda a dele)
	beatitudeLinhaSimRe = regexp.MustCompile(`(?i)\bsim\s+\*?\d{1,3}\b|esperando\s+o\s+seu\s+sim|espera\s+o\s+seu\s+sim`)
)

// beatitudeTirarEventos tira os blocos <evento> da resposta. Bloco que não
// é JSON, sem título ou com horário ilegível conta como ruim.
func beatitudeTirarEventos(resposta string) (string, []beatitudeEvento, int) {
	var eventos []beatitudeEvento
	ruins := 0
	for _, m := range beatitudeEventoRe.FindAllStringSubmatch(resposta, -1) {
		var ev beatitudeEvento
		if err := json.Unmarshal([]byte(m[1]), &ev); err != nil {
			ruins++
			continue
		}
		ev.Titulo = strings.TrimSpace(ev.Titulo)
		ev.Inicio = beatitudeNormalizarHora(ev.Inicio)
		ev.Fim = beatitudeNormalizarHora(ev.Fim)
		if ev.Titulo == "" || ev.Inicio == "" {
			ruins++
			continue
		}
		if len(eventos) >= beatitudeMaxEventos {
			ruins++
			continue
		}
		eventos = append(eventos, ev)
	}
	resposta = strings.TrimSpace(beatitudeEventoRe.ReplaceAllString(resposta, ""))
	return resposta, eventos, ruins
}

// beatitudeNormalizarHora aceita "AAAA-MM-DDTHH:MM" e "AAAA-MM-DD HH:MM" e
// devolve sempre o primeiro. Vazio ou ilegível vira "".
func beatitudeNormalizarHora(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, f := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(f, s, panelLoc); err == nil {
			return t.Format("2006-01-02T15:04")
		}
	}
	return ""
}

// beatitudeSemNumeroDeSim tira do texto do mordomo as linhas que falam em
// "sim N" ou "esperando o seu sim".
func beatitudeSemNumeroDeSim(visivel string) string {
	var out []string
	for _, l := range strings.Split(visivel, "\n") {
		if beatitudeLinhaSimRe.MatchString(l) {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// beatitudeEventoID: o wa_id do pedido; o segundo evento do mesmo pedido
// ganha "#2", e assim por diante.
func beatitudeEventoID(base string, i int) string {
	if base == "" {
		base = "beatitude-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	if i == 0 {
		return base
	}
	return base + "#" + strconv.Itoa(i+1)
}

// numeroFlex aceita o número do sim como número ou como texto.
type numeroFlex string

func (n *numeroFlex) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "null" {
		s = ""
	}
	*n = numeroFlex(s)
	return nil
}

type ponteRespostaEvento struct {
	Degrau        int        `json:"degrau"`
	Canal         string     `json:"canal"`
	Link          string     `json:"link"`
	Frase         string     `json:"frase"`
	AcaoID        string     `json:"acao_id"`
	Numero        numeroFlex `json:"numero"`
	Status        string     `json:"status"`
	Provedor      string     `json:"provedor"` // "google" | "outlook" no degrau 2; só lido
	FallbackLocal bool       `json:"fallback_local"`
	Erro          string     `json:"erro"`
}

// beatitudeAgendaLocal: a gravação na agenda do iPhone. Variável para os testes.
var beatitudeAgendaLocal = func(ev beatitudeEvento) (*agendaEvento, error) {
	if !agendaConectada() {
		return nil, fmt.Errorf("agenda do iPhone não ligada")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	notas := ev.Descricao
	return agendaCriar(ctx, agendaPedidoCriar{Titulo: ev.Titulo, Inicio: ev.Inicio, Fim: ev.Fim, Local: ev.Local, Notas: notas})
}

// beatitudeCriarEvento manda o evento ao Beatitude e devolve a linha que vai
// ao grupo (sem a marca) e o que vai ao app.
func beatitudeCriarEvento(ev beatitudeEvento, id string) (string, falaAcaoLocal) {
	ev.EventoID = id
	if ev.Fuso == "" {
		ev.Fuso = beatitudeFusoPadrao
	}
	if len(ev.Convidados) > 0 && ev.Meet == nil {
		sim := true
		ev.Meet = &sim
	}
	titulo := "\"" + ev.Titulo + "\""
	quando := beatitudeQuandoEvento(ev.Inicio)

	if !pontePareado() {
		return beatitudeEventoNoIPhone(ev, "Este "+maquina()+" não está pareado com o app Beatitude")
	}
	status, dados, err := beatitudeChamarCriarEvento(ev)
	if err != nil {
		// Sem resposta não dá para dizer que nada foi criado: o servidor pode
		// ter criado e a resposta se perdido. O app é idempotente pelo evento_id.
		return "Não tive confirmação do Beatitude para " + titulo + ". Confira na agenda (ou em Ações, no app) antes de pedir de novo.", falaAcaoLocal{}
	}
	var r ponteRespostaEvento
	_ = json.Unmarshal(dados, &r)
	numero := strings.TrimSpace(string(r.Numero))
	frase := strings.TrimSpace(r.Frase)

	switch {
	case status == http.StatusOK && r.Status == "aguardando_sim" && numero != "":
		if frase == "" { // sem a frase do app, nada de Meet ou Teams por conta própria
			frase = "Convite " + titulo + " " + quando + " pronto."
		}
		if !strings.Contains(frase, numero) {
			frase += " Responda *sim " + numero + "* para enviar."
		}
		return frase, falaAcaoLocal{Tipo: "outro", Resumo: "Convite " + titulo + " esperando o seu sim " + numero}
	case status == http.StatusOK && r.Degrau == 1:
		// A linha sempre diz o que foi marcado e quando, seja qual for a frase do app.
		if !strings.Contains(strings.ToLower(frase), strings.ToLower(ev.Titulo)) {
			frase = "Pronto: " + titulo + " está na sua agenda, " + quando + "."
		}
		if r.Link != "" && !strings.Contains(frase, r.Link) {
			frase += "\n" + r.Link
		}
		return frase, falaAcaoLocal{Tipo: "outro", Resumo: "Evento " + titulo + " criado na agenda, " + quando}
	case status == http.StatusOK && len(ev.Convidados) > 0:
		return "O Beatitude não confirmou o convite " + titulo + ": nada espera o seu sim e *nada foi enviado*.", falaAcaoLocal{}
	case status == http.StatusOK:
		return "O Beatitude respondeu sem confirmar " + titulo + ". Confira na agenda antes de contar com ele.", falaAcaoLocal{}
	case status == http.StatusUnprocessableEntity && r.FallbackLocal:
		return beatitudeEventoNoIPhone(ev, "Sua agenda Google ou Microsoft não está conectada no Beatitude")
	case status == http.StatusForbidden:
		return beatitudeEventoBloqueado, falaAcaoLocal{}
	}
	return "Não consegui criar " + titulo + ": " + beatitudeCurto(beatitudeMotivoEvento(frase, r.Erro, status), 200) + ". *Nada foi criado.*", falaAcaoLocal{}
}

// Ajustáveis nos testes.
var (
	beatitudeEventoTimeout     = ponteTimeoutHTTP
	beatitudeEventoRetentativa = 3 * time.Second
)

// beatitudeChamarCriarEvento: uma segunda tentativa, só uma, com o mesmo
// corpo (o mesmo evento_id), 3 s depois de uma falha sem resposta: rede,
// timeout ou um 5xx sem corpo do app (gateway que desistiu antes da função).
// err != nil quando nenhuma das duas trouxe resposta do app.
func beatitudeChamarCriarEvento(ev beatitudeEvento) (int, []byte, error) {
	var ultimo error
	for tentativa := 1; tentativa <= 2; tentativa++ {
		if tentativa == 2 {
			time.Sleep(beatitudeEventoRetentativa)
		}
		status, dados, err := ponteChamarBrutoTimeout(ponteRotaCriarEvento, ev, beatitudeEventoTimeout)
		if err == nil && status >= 500 && !beatitudeRespostaDoApp(dados) {
			err = fmt.Errorf("o servidor respondeu %d sem corpo do app", status)
		}
		if err == nil {
			return status, dados, nil
		}
		ultimo = err
		if panel.logger != nil {
			panel.logger.Warnf("Beatitude: criar-evento sem resposta (tentativa %d de 2): %v", tentativa, err)
		}
	}
	return 0, nil, ultimo
}

// beatitudeRespostaDoApp: o corpo é JSON do app (traz frase ou erro).
func beatitudeRespostaDoApp(dados []byte) bool {
	var r ponteRespostaEvento
	return json.Unmarshal(dados, &r) == nil && (strings.TrimSpace(r.Frase) != "" || strings.TrimSpace(r.Erro) != "")
}

// beatitudeErrosEvento: os códigos do app, em português de gente.
var beatitudeErrosEvento = map[string]string{
	"corpo_invalido":              "o evento veio incompleto",
	"agenda_nao_conectada":        "para convidar alguém, conecte o Google Agenda ou o Outlook em Ajustes do Beatitude",
	"google_agenda_nao_conectada": "para convidar alguém, conecte o Google Agenda ou o Outlook em Ajustes do Beatitude", // nome antigo do app
	"destino_fora":                "a pessoa não tem e-mail em Pessoas",
	"sem_contato":                 "a pessoa não tem e-mail em Pessoas",
	"criar_evento_falhou":         "a agenda não respondeu",
}

// beatitudeMotivoEvento: a frase do app primeiro; sem ela, o código traduzido;
// código desconhecido nunca aparece cru.
func beatitudeMotivoEvento(frase, erro string, status int) string {
	if f := strings.TrimRight(strings.TrimSpace(frase), "."); f != "" {
		return f
	}
	if t, ok := beatitudeErrosEvento[strings.TrimSpace(erro)]; ok {
		return t
	}
	return "o Beatitude recusou (código " + strconv.Itoa(status) + ")"
}

// beatitudeEventoNoIPhone: a reserva, com o motivo dito na frente.
func beatitudeEventoNoIPhone(ev beatitudeEvento, motivo string) (string, falaAcaoLocal) {
	titulo := "\"" + ev.Titulo + "\""
	criado, err := beatitudeAgendaLocal(ev)
	if err != nil || criado == nil {
		return motivo + ", e a agenda do iPhone não está ligada neste " + maquina() + ". *Nada foi criado.*", falaAcaoLocal{}
	}
	linha := motivo + "; criei " + titulo + " na agenda do iPhone, " + beatitudeQuandoEvento(ev.Inicio) + "."
	if len(ev.Convidados) > 0 {
		linha += " O convite *não foi enviado*: convidar precisa da agenda Google ou Microsoft conectada no Beatitude."
	}
	return linha, falaAcaoLocal{Tipo: "outro", Resumo: "Evento " + titulo + " criado na agenda do iPhone"}
}

func beatitudeQuandoEvento(inicio string) string {
	t, err := time.ParseInLocation("2006-01-02T15:04", inicio, panelLoc)
	if err != nil {
		return inicio
	}
	return beatitudeQuando(t, time.Now().In(panelLoc))
}
