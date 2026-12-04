package main

// Rotas da conversa delegada: TODO o acesso ao app fica aqui.
// Fonte: docs/ponte-delegadas.md no projeto Lovable do Beatitude
// (conferido campo a campo em 04-12).
//
// Privacidade: nenhuma destas chamadas leva o texto do contato. O passo leva
// paráfrases de até 160 caracteres e o texto que a ponte quer ENVIAR.
// 404 em qualquer rota: silêncio de 1 h, como nas outras rotas novas.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	delegadaRotaLista   = "/api/ponte/delegadas"
	delegadaRotaPasso   = "/api/ponte/delegada-passo"
	delegadaRotaEnviada = "/api/ponte/delegada-enviada"
	delegadaRotaLidos   = "/api/ponte/avisos-delegada-lidos"
	delegadaRotaComando = "/api/ponte/delegada-comando"
	delegadaPausa404    = time.Hour
)

// ---------------------------------------------------------------- tipos

type delegadaMandato struct {
	Faixa            string   `json:"faixa"`
	Datas            []string `json:"datas"`
	HorarioDe        string   `json:"horario_de"`
	HorarioAte       string   `json:"horario_ate"`
	Pessoas          int      `json:"pessoas"`
	ExtrasPermitidos []string `json:"extras_permitidos"`
	DadosQuePodeDar  []string `json:"dados_que_pode_dar"`
}

type delegadaInfo struct {
	ID            string          `json:"id"`
	Numero        int             `json:"numero"`
	ContatoNome   string          `json:"contato_nome"`
	Telefone      string          `json:"telefone"`
	JID           *string         `json:"jid"`
	Objetivo      string          `json:"objetivo"`
	Mandato       delegadaMandato `json:"mandato"`
	Estado        string          `json:"estado"` // ativa | aguardando_sim_passo
	MensagensAuto int             `json:"mensagens_auto"`
	MaxAuto       int             `json:"max_auto"`
	Resumos       []string        `json:"resumos"`
	UltimaSaidaEm *string         `json:"ultima_saida_em"`
}

type delegadaAviso struct {
	ID         string `json:"id"`
	DelegadaID string `json:"delegada_id"`
	Texto      string `json:"texto"`
}

// delegadaResultado: só em acao "concluir".
type delegadaResultado struct {
	Titulo     string `json:"titulo"`
	Inicio     string `json:"inicio"` // AAAA-MM-DDTHH:MM
	Fim        string `json:"fim,omitempty"`
	Local      string `json:"local,omitempty"`
	Pessoas    int    `json:"pessoas,omitempty"`
	Observacao string `json:"observacao,omitempty"`
}

// delegadaPasso: o bloco <delegada> do mordomo e o corpo de delegada-passo.
type delegadaPasso struct {
	DelegadaID      string             `json:"delegada_id"`
	RefExterna      string             `json:"ref_externa"`
	Acao            string             `json:"acao"`
	Texto           string             `json:"texto"`
	ResumoEntrada   string             `json:"resumo_entrada"`
	ResumoSaida     string             `json:"resumo_saida"`
	DentroDoMandato bool               `json:"dentro_do_mandato"`
	ForaDoMandato   []string           `json:"fora_do_mandato"`
	Resultado       *delegadaResultado `json:"resultado"`
	JID             string             `json:"jid,omitempty"`
}

type delegadaDecisao struct {
	Decisao  string     `json:"decisao"` // enviar | pedir_sim | fila | concluida | parada
	PassoID  string     `json:"passo_id"`
	Numero   numeroFlex `json:"numero"`
	Frase    string     `json:"frase"`
	EnviarEm string     `json:"enviar_em"`
	Erro     string     `json:"erro"`
}

// delegadaErroApp: resposta do app que não é 200. Frase é a do app (409/422).
type delegadaErroApp struct {
	Status int
	Erro   string
	Frase  string
}

func (e *delegadaErroApp) Error() string {
	return fmt.Sprintf("app respondeu %d %s", e.Status, e.Erro)
}

// ---------------------------------------------------------------- chamadas

func delegadaPausado() bool {
	delegadas.mu.Lock()
	defer delegadas.mu.Unlock()
	return time.Now().Before(delegadas.pausaAte)
}

func delegadaPausar() {
	delegadas.mu.Lock()
	delegadas.pausaAte = time.Now().Add(delegadaPausa404)
	delegadas.mu.Unlock()
}

// delegadaChamar: POST (corpo != nil) ou GET. Devolve o corpo do 200, ou
// *delegadaErroApp para outro status, ou erro de rede. 404/405 pausam 1 h.
func delegadaChamar(rota string, corpo interface{}) ([]byte, error) {
	if delegadaPausado() {
		return nil, &delegadaErroApp{Status: http.StatusNotFound, Erro: "rota_inexistente"}
	}
	var status int
	var dados []byte
	var err error
	if corpo == nil {
		status, dados, err = ponteGET(rota)
	} else {
		status, dados, err = ponteChamarBruto(rota, corpo)
	}
	if err != nil {
		return nil, err
	}
	if status == http.StatusOK {
		return dados, nil
	}
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		delegadaPausar()
	}
	var e struct {
		Erro  string `json:"erro"`
		Frase string `json:"frase"`
	}
	_ = json.Unmarshal(dados, &e)
	return nil, &delegadaErroApp{Status: status, Erro: e.Erro, Frase: strings.TrimSpace(e.Frase)}
}

// delegadaPonteListar: GET delegadas.
func delegadaPonteListar() ([]delegadaInfo, []delegadaAviso, error) {
	dados, err := delegadaChamar(delegadaRotaLista, nil)
	if err != nil {
		return nil, nil, err
	}
	var r struct {
		Delegadas []delegadaInfo  `json:"delegadas"`
		Avisos    []delegadaAviso `json:"avisos"`
	}
	if err := json.Unmarshal(dados, &r); err != nil {
		return nil, nil, fmt.Errorf("lista de delegadas ilegível: %v", err)
	}
	return r.Delegadas, r.Avisos, nil
}

// delegadaPontePasso: POST delegada-passo. resultado só vai em "concluir".
func delegadaPontePasso(p delegadaPasso) (delegadaDecisao, error) {
	if p.Acao != "concluir" {
		p.Resultado = nil
	}
	if p.ForaDoMandato == nil {
		p.ForaDoMandato = []string{}
	}
	var r delegadaDecisao
	dados, err := delegadaChamar(delegadaRotaPasso, p)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(dados, &r); err != nil {
		return r, fmt.Errorf("decisão ilegível: %v", err)
	}
	return r, nil
}

// delegadaPonteEnviada: POST delegada-enviada.
func delegadaPonteEnviada(passoID, waID string) error {
	_, err := delegadaChamar(delegadaRotaEnviada, map[string]string{"passo_id": passoID, "wa_id": waID})
	return err
}

// delegadaPonteComando: "parar" | "seguir". Devolve a frase do app.
func delegadaPonteComando(numero int, comando string) (string, error) {
	dados, err := delegadaChamar(delegadaRotaComando, map[string]interface{}{"numero": numero, "comando": comando})
	if err != nil {
		return "", err
	}
	var r struct {
		Frase string `json:"frase"`
	}
	_ = json.Unmarshal(dados, &r)
	return strings.TrimSpace(r.Frase), nil
}

// delegadaPonteLidos: POST avisos-delegada-lidos.
func delegadaPonteLidos(ids []string) error {
	_, err := delegadaChamar(delegadaRotaLidos, map[string][]string{"ids": ids})
	return err
}

// delegadaFraseDoErro: a frase do app (409/422), ou uma linha honesta.
func delegadaFraseDoErro(err error, padrao string) string {
	if e, ok := err.(*delegadaErroApp); ok {
		if e.Frase != "" {
			return e.Frase
		}
		if e.Status == http.StatusUnauthorized {
			return "este " + maquina() + " não está mais ligado ao app Beatitude. Ligue de novo no painel do Lumnia Zap"
		}
	}
	return padrao
}
