#!/usr/bin/env bash
# Copyright (c) 2026 Lumnia — Diego Penna Moreira
# SPDX-License-Identifier: MIT
#
# comando-root — o pouco que o Zap (usuário beatitude, sem sudo) pode pedir ao
# root, a mando do painel /frota do app. Instalado pelo instalar.sh em
# /usr/local/lib/lumnia/comando-root (root:root 0755) e liberado no sudoers só
# com estes argumentos. Nada de texto vindo de fora vira comando.

set -euo pipefail
PATH=/usr/sbin:/usr/bin:/sbin:/bin

BANCO=/home/beatitude/lumnia-zap/whatsapp-bridge/store/messages.db

agendada_em_breve() {
  [ -f "$BANCO" ] || return 1
  local n
  n=$(sqlite3 "$BANCO" "SELECT COUNT(*) FROM panel_schedules WHERE enabled = 1 AND mode = 'once'
    AND on_date || ' ' || at_time BETWEEN strftime('%Y-%m-%d %H:%M', 'now', 'localtime')
    AND strftime('%Y-%m-%d %H:%M', 'now', 'localtime', '+10 minutes');" 2>/dev/null || echo 0)
  [ "${n:-0}" -gt 0 ]
}

case "${1:-}" in
  atualizar)
    systemctl start --no-block lumnia-atualizar.service
    echo "manutenção iniciada"
    ;;
  reiniciar_zap)
    systemctl restart --no-block lumnia-zap.service
    ;;
  reiniciar_tela)
    systemctl restart --no-block lumnia-tela.service
    echo "tela reiniciada; o Chrome reabre sozinho"
    ;;
  rodar_manha)
    systemctl start --no-block lumnia-manha.service
    echo "rodada da manhã iniciada"
    ;;
  reiniciar_maquina)
    if agendada_em_breve; then
      echo "mensagem agendada nos próximos 10 min; reinício recusado"
      exit 3
    fi
    systemd-run --quiet --on-active=30s /bin/systemctl reboot
    echo "reinício agendado para daqui a 30 s"
    ;;
  *)
    echo "uso: comando-root atualizar|reiniciar_zap|reiniciar_tela|rodar_manha|reiniciar_maquina" >&2
    exit 2
    ;;
esac
