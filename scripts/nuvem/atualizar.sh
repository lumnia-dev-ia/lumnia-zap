#!/usr/bin/env bash
# Copyright (c) 2026 Lumnia — Diego Penna Moreira
# SPDX-License-Identifier: MIT
#
# atualizar.sh — o computador do Beatitude na nuvem se atualiza sozinho.
#
# Roda como root, de madrugada, pelo lumnia-atualizar.timer (instalar.sh).
# A máquina da nuvem compila o Zap do código (não usa a release assinada do
# Mac e do Windows), então atualizar é: buscar a branch, compilar, trocar o
# binário e reiniciar. Sem Apple, sem Microsoft, sem ninguém tocar.
#
# Seguro por construção:
#   - compila num arquivo à parte; se a compilação falhar, nada muda;
#   - guarda o binário anterior e o commit anterior;
#   - depois de reiniciar, confere se o serviço subiu e o painel responde;
#     se não, volta ao binário e ao commit anteriores e reinicia de novo;
#   - não reinicia com mensagem agendada para os próximos 10 minutos;
#   - não mexe na sessão do WhatsApp nem nas configurações (store/ não é do git).
#
# Frota (05-12): a madrugada cuida da máquina inteira, nesta ordem, e grava o
# resultado de cada passo em ~/.config/lumnia/manutencao.json (vai ao app no
# sinal de vida):
#   1. sistema e Chrome (unattended-upgrade, com a origem do Google — 51lumnia);
#   2. Claude Code (claude update, como beatitude);
#   3. Zap: o commit em ~/.config/lumnia/alvo (canal teste/estável do app) ou,
#      sem ele, a branch instalada;
#   4. Chrome: se o que está aberto ficou velho, fecha e reabre (sem tarefa do
#      mordomo em curso e sem mensagem agendada nos próximos 10 min);
#   5. reinício da máquina, se o Ubuntu pedir, só aos domingos.
#
# Para segurar uma máquina numa versão: touch /home/beatitude/.config/lumnia/sem-atualizacao
# Para rodar agora, na mão:              systemctl start lumnia-atualizar.service

set -euo pipefail

USUARIO=beatitude
CASA=/home/$USUARIO
DESTINO=$CASA/lumnia-zap
PONTE=$DESTINO/whatsapp-bridge
CONF=$CASA/.config/lumnia
LOG=$CONF/atualizacao.log

mkdir -p "$CONF"
log() { printf '%s %s\n' "$(date '+%F %T')" "$*" | tee -a "$LOG"; }
como() { sudo -u "$USUARIO" -H bash -lc "$1"; }

[ "$(id -u)" = 0 ] || { echo "Rode como root."; exit 1; }
MANUT=$CONF/manutencao.json
PASSOS=$(mktemp)
trap 'rm -f "$PASSOS"' EXIT
# passo nome resultado [antes] [depois] [erro]
passo() {
  jq -nc --arg p "$1" --arg r "$2" --arg a "${3:-}" --arg d "${4:-}" --arg e "${5:-}" \
    '{passo:$p, resultado:$r} + (if $a != "" then {antes:$a} else {} end)
      + (if $d != "" then {depois:$d} else {} end) + (if $e != "" then {erro:($e|.[0:300])} else {} end)' >> "$PASSOS"
}
gravar_manutencao() {
  jq -s --arg em "$(date -Iseconds)" '{em:$em, passos:.}' "$PASSOS" > "$MANUT.tmp" && mv -f "$MANUT.tmp" "$MANUT"
  chown "$USUARIO:$USUARIO" "$MANUT" 2>/dev/null || true
}

if [ -f "$CONF/sem-atualizacao" ]; then
  log "segurada por $CONF/sem-atualizacao; nada feito"
  passo segurada nao_se_aplica; gravar_manutencao; exit 0
fi
[ -d "$DESTINO/.git" ] || { log "sem $DESTINO; rode o instalar.sh"; exit 1; }

# Mensagem agendada para os próximos 10 minutos (vale para tudo que reinicia algo).
BANCO=$PONTE/store/messages.db
agendada_em_breve() {
  [ -f "$BANCO" ] || return 1
  local n
  n=$(sqlite3 "$BANCO" "SELECT COUNT(*) FROM panel_schedules WHERE enabled = 1 AND mode = 'once'
    AND on_date || ' ' || at_time BETWEEN strftime('%Y-%m-%d %H:%M', 'now', 'localtime')
    AND strftime('%Y-%m-%d %H:%M', 'now', 'localtime', '+10 minutes');" 2>/dev/null || echo 0)
  [ "${n:-0}" -gt 0 ]
}
tarefa_do_mordomo() { pgrep -u "$USUARIO" -f 'claude( .*)? -p' >/dev/null 2>&1; }
versao_chrome() { google-chrome --version 2>/dev/null | grep -oE '[0-9]+(\.[0-9]+)+' | head -1; }
versao_claude() { como "~/.local/bin/claude --version 2>/dev/null" | grep -oE '[0-9]+(\.[0-9]+)+' | head -1; }

# ------------------------------------------------------------ 1. sistema e Chrome
CHROME_ANTES=$(versao_chrome || true)
if command -v unattended-upgrade >/dev/null; then
  if SAIDA=$(timeout 1500 unattended-upgrade 2>&1); then
    CHROME_DEPOIS=$(versao_chrome || true)
    passo sistema ok "chrome $CHROME_ANTES" "chrome $CHROME_DEPOIS"
    log "sistema: ok (chrome $CHROME_ANTES → $CHROME_DEPOIS)"
  else
    passo sistema falhou "" "" "$(printf '%s' "$SAIDA" | tail -3 | tr '\n' ' ')"
    log "sistema: unattended-upgrade falhou"
  fi
else
  passo sistema nao_se_aplica "" "" "unattended-upgrades ausente"
fi

# ------------------------------------------------------------ 2. Claude Code
CLAUDE_ANTES=$(versao_claude || true)
if como "test -x ~/.local/bin/claude"; then
  if SAIDA=$(como "timeout 300 ~/.local/bin/claude update" 2>&1); then
    CLAUDE_DEPOIS=$(versao_claude || true)
    passo claude_code ok "$CLAUDE_ANTES" "$CLAUDE_DEPOIS"
    log "claude code: $CLAUDE_ANTES → $CLAUDE_DEPOIS"
  else
    passo claude_code falhou "$CLAUDE_ANTES" "" "$(printf '%s' "$SAIDA" | tail -2 | tr '\n' ' ')"
    log "claude code: update falhou"
  fi
else
  passo claude_code nao_se_aplica "" "" "claude ausente"
fi

# ------------------------------------------------------------ 3. Zap
atualizar_zap() {
BRANCH=$(cat "$CONF/branch" 2>/dev/null || como "git -C '$DESTINO' rev-parse --abbrev-ref HEAD")
ALVO=$(tr -dc '0-9a-f' < "$CONF/alvo" 2>/dev/null || true)
[ "${#ALVO}" = 40 ] || ALVO=""
ANTES=$(como "git -C '$DESTINO' rev-parse HEAD")
if [ -n "$ALVO" ]; then
  [ "$ANTES" = "$ALVO" ] && { log "em dia (alvo ${ALVO:0:7})"; passo zap em_dia "${ANTES:0:7}"; return 0; }
  como "git -C '$DESTINO' fetch -q --depth 1 origin '$ALVO'" || { passo zap falhou "${ANTES:0:7}" "" "não achei o commit ${ALVO:0:7}"; return 1; }
else
  como "git -C '$DESTINO' fetch -q --depth 1 origin '$BRANCH'" || { passo zap falhou "${ANTES:0:7}" "" "git fetch da branch $BRANCH falhou"; return 1; }
fi
DEPOIS=$(como "git -C '$DESTINO' rev-parse FETCH_HEAD")
if [ "$ANTES" = "$DEPOIS" ]; then
  log "em dia ($BRANCH ${ANTES:0:7})"
  passo zap em_dia "${ANTES:0:7}"
  return 0
fi

# Mensagem agendada para os próximos 10 minutos: deixa para a próxima rodada.
if agendada_em_breve; then
  log "mensagem agendada nos próximos 10 min; atualização adiada"
  passo zap adiado "${ANTES:0:7}" "${DEPOIS:0:7}" "mensagem agendada nos próximos 10 min"
  return 0
fi

voltar() {
  log "voltando para ${ANTES:0:7}: $1"
  como "git -C '$DESTINO' reset -q --hard '$ANTES'"
  if [ -f "$PONTE/whatsapp-bridge.anterior" ]; then
    como "cp -p '$PONTE/whatsapp-bridge.anterior' '$PONTE/whatsapp-bridge'"
  fi
  systemctl restart lumnia-zap.service || true
  passo zap falhou "${ANTES:0:7}" "${DEPOIS:0:7}" "$1; voltou ao anterior"
  return 1
}

log "atualizando $BRANCH ${ANTES:0:7} → ${DEPOIS:0:7}"
como "git -C '$DESTINO' reset -q --hard FETCH_HEAD"
VERSAO=${DEPOIS:0:7}

# Go: o código novo pode pedir um Go mais novo (1.1.4: whatsmeow de nov/2026 →
# Go 1.26). Instala o "toolchain" do go.mod antes de compilar. Se a troca
# falhar, o Go antigo fica e o próprio go build tenta baixar o que falta.
GO_QUER=$(sed -n 's/^toolchain go\([0-9.]*\)$/\1/p' "$PONTE/go.mod")
if [ -n "$GO_QUER" ] && ! /usr/local/go/bin/go version 2>/dev/null | grep -q "go$GO_QUER "; then
  log "instalando Go $GO_QUER"
  TMPGO=$(mktemp -d)
  if curl -fsSL "https://go.dev/dl/go$GO_QUER.linux-amd64.tar.gz" | tar -C "$TMPGO" -xz &&
     "$TMPGO/go/bin/go" version >/dev/null 2>&1; then
    rm -rf /usr/local/go.anterior
    mv /usr/local/go /usr/local/go.anterior 2>/dev/null || true
    mv "$TMPGO/go" /usr/local/go
  else
    log "aviso: não consegui baixar o Go $GO_QUER; sigo com $(/usr/local/go/bin/go version 2>/dev/null)"
  fi
  rm -rf "$TMPGO"
fi
if ! como "cd '$PONTE' && CGO_ENABLED=1 /usr/local/go/bin/go build -trimpath \
     -ldflags='-X main.versao=nuvem-$VERSAO' -o whatsapp-bridge.novo ." >>"$LOG" 2>&1; then
  como "rm -f '$PONTE/whatsapp-bridge.novo'"
  voltar "a compilação falhou (detalhes acima no log)"
  return 1
fi
como "cd '$DESTINO/whatsapp-mcp-server' && ~/.local/bin/uv sync -q" >>"$LOG" 2>&1 || log "aviso: uv sync falhou; segue com o ambiente anterior"

# troca por rename (o binário em uso não é sobrescrito no lugar)
como "cp -p '$PONTE/whatsapp-bridge' '$PONTE/whatsapp-bridge.anterior' 2>/dev/null || true"
como "mv -f '$PONTE/whatsapp-bridge.novo' '$PONTE/whatsapp-bridge'"
chmod +x "$DESTINO"/scripts/nuvem/*.sh 2>/dev/null || true
systemctl restart lumnia-zap.service

# confere: serviço ativo e painel respondendo, em até 60 s
for _ in $(seq 1 12); do
  sleep 5
  if systemctl is-active --quiet lumnia-zap.service &&
     curl -fsS --max-time 4 http://127.0.0.1:8080/api/panel/status >/dev/null 2>&1; then
    log "ok: nuvem-$VERSAO no ar"
    passo zap ok "${ANTES:0:7}" "${DEPOIS:0:7}"
    return 0
  fi
done
voltar "o Zap não respondeu depois de reiniciar"
}
atualizar_zap || true

# ------------------------------------------------------------ 4. Chrome aberto e velho
# O binário trocado pelo apt aparece como "(deleted)" no processo em execução.
CHROME_PID=$(pgrep -u "$USUARIO" -o -x chrome || true)
if [ -z "$CHROME_PID" ]; then
  passo reiniciar_chrome nao_se_aplica "" "" "Chrome fechado"
elif readlink "/proc/$CHROME_PID/exe" 2>/dev/null | grep -q '(deleted)'; then
  if tarefa_do_mordomo || agendada_em_breve; then
    passo reiniciar_chrome adiado "" "" "mordomo em tarefa ou mensagem agendada; fica para a próxima madrugada"
  else
    pkill -TERM -u "$USUARIO" -x chrome || true
    for _ in $(seq 1 20); do pgrep -u "$USUARIO" -x chrome >/dev/null || break; sleep 0.5; done
    sudo -u "$USUARIO" -H env DISPLAY=:1 setsid google-chrome --no-first-run --no-default-browser-check \
      --password-store=basic >/dev/null 2>&1 < /dev/null &
    passo reiniciar_chrome ok "" "$(versao_chrome)"
    log "chrome reiniciado na versão nova"
  fi
else
  passo reiniciar_chrome em_dia
fi

# ------------------------------------------------------------ 5. reinício semanal
REINICIAR=0
if [ -f /var/run/reboot-required ]; then
  if [ "$(date +%u)" != 7 ]; then
    passo reiniciar_maquina adiado "" "" "o Ubuntu pediu reinício; fica para domingo"
  elif tarefa_do_mordomo || agendada_em_breve; then
    passo reiniciar_maquina adiado "" "" "mordomo em tarefa ou mensagem agendada"
  else
    passo reiniciar_maquina ok "" "" "reiniciando a pedido do Ubuntu"
    REINICIAR=1
  fi
fi

gravar_manutencao
log "manutenção: $(jq -r '[.passos[] | "\(.passo)=\(.resultado)"] | join(" ")' "$MANUT")"
if [ "$REINICIAR" = 1 ]; then
  log "reiniciando a máquina"
  systemctl reboot
fi
