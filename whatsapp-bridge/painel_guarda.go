package main

// painel_guarda.go — utilidades pequenas da ponte usadas por várias partes
// (agenda da Apple, atualização, ligação com o Claude).

import (
	"net/http"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// curto corta s em n caracteres (runas), com reticências quando corta.
func curto(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// exigePainel: toda rota POST de configuração exige o cabeçalho
// X-Lumnia-Painel. Um site qualquer aberto no navegador não consegue mandá-lo
// para localhost sem um preflight de CORS, que a ponte nunca autoriza.
func exigePainel(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || r.Header.Get("X-Lumnia-Painel") != "1" {
		http.Error(w, "use POST pelo painel", http.StatusForbidden)
		return false
	}
	return true
}

// semAcento tira os acentos ("Reunião" → "Reuniao") para comparar nomes.
func semAcento(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	r, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return r
}
