# Lumnia Zap

[![lumnia-dev-ia/lumnia-zap MCP server](https://glama.ai/mcp/servers/lumnia-dev-ia/lumnia-zap/badges/score.svg)](https://glama.ai/mcp/servers/lumnia-dev-ia/lumnia-zap)

**Download and full guide: [lumnia.dev/zap](https://lumnia.dev/zap)**

Your personal WhatsApp, connected locally to MCP-compatible AI agents. Read
and reply to your own messages by asking — no bot, no auto-responder, no
business API. Officially supported clients today: **Claude Desktop** and
**OpenAI Codex**. One bridge, one MCP server, several agents:

```
WhatsApp
    ↓
whatsapp-bridge  (local, SQLite)
    ↓
whatsapp-mcp-server
    ↓
   MCP
 ┌──┴─────────┐
 ↓            ↓
Claude      Codex
```

The MCP architecture means other clients can be added later; only the two
above have installers and documentation here today.

Lumnia Zap adds an operational layer on top of
[whatsapp-mcp](https://github.com/lharries/whatsapp-mcp) by Luke Harries, whose
code does the hard part: speaking WhatsApp's multi-device protocol and exposing
it over MCP. What this project adds is everything needed to turn that
into something a non-developer can actually run and keep running.

**What's new here**

A local web panel (served by the bridge itself, no extra process) with
connection status, one-click reconnect, an in-browser QR code for re-pairing,
daily counters, and scheduled messages — once, daily, weekly, or yearly, the
last one being what birthday greetings need. Since 1.1.1 the panel also shows
whether Claude is actually reading *this* installation's database, can repair
Claude's configuration, and runs an end-to-end "test with Claude". A background
service so the bridge survives reboots and restarts itself if it dies: a
launchd agent on macOS, a startup task on Windows. Automatic registration of
the `lumnia-zap` MCP server in Claude Desktop and in OpenAI Codex — both point
at the same server and the same local database. Installers aimed at family
members: signed and notarized by Apple on macOS, distributed through the
Microsoft Store on Windows.

It also carries four upstream bug fixes, described below, without which the
original project does not currently run.

---

## Português

### Instalação

**macOS** (Apple Silicon — M1 ou mais novo). Baixe o
[Instalador-Lumnia-Zap.zip](https://github.com/lumnia-dev-ia/lumnia-zap/releases/latest/download/Instalador-Lumnia-Zap.zip),
descompacte e dê duplo clique. O instalador é assinado e notarizado pela Apple,
então não aparece aviso de segurança. Ele não pede senha de administrador.

**Windows 10/11 64-bit.** Instale pela
[Microsoft Store](https://apps.microsoft.com/detail/9NNDPSDP0G34) (a Microsoft
assina o pacote; não há aviso do SmartScreen). Depois:

1. abra o **Lumnia Zap** pelo Menu Iniciar e escaneie o QR code;
2. instale no Claude a extensão
   [lumnia-zap.mcpb](https://github.com/lumnia-dev-ia/lumnia-zap/releases/latest/download/lumnia-zap.mcpb)
   (abra o arquivo com o Claude Desktop e confirme);
3. saia do Claude pela bandeja (botão direito no ícone perto do relógio →
   **Sair**; o X só esconde) e abra de novo.

Se este PC já tinha a instalação antiga (o `.exe`), o Lumnia Zap da Store
oferece, ao ser aberto, passar o histórico e a conexão para a versão nova. Em
PC que bloqueia a Store ainda existe o instalador manual
[Instalador-Lumnia-Zap-Windows.exe](https://github.com/lumnia-dev-ia/lumnia-zap/releases/latest/download/Instalador-Lumnia-Zap-Windows.exe)
(sem assinatura: o SmartScreen avisa; *Mais informações* → *Executar assim
mesmo*). Não instale os dois: o manual recusa quando acha a versão da Store.
Detalhes em [README-windows.md](README-windows.md).

É preciso ter pelo menos um cliente MCP instalado — o
[Claude Desktop](https://claude.ai/download) e/ou o
[OpenAI Codex](https://developers.openai.com/codex). O instalador (Mac e
Windows manual) detecta os que existirem e configura cada um; se você instalar
o outro depois, basta rodar o instalador de novo. **Se o Claude estiver aberto,
o instalador pede para fechá-lo antes de gravar a configuração** (com ele
aberto, a configuração pode se perder) e, no fim, avisa quando pode abrir. No
Codex, o servidor entra na próxima sessão.

### Conferir se o Claude está lendo

No painel (`http://localhost:8080`), o cartão **Ligação com o Claude** mostra:

- quando o Claude leu pela última vez e se leu o banco **desta** instalação
  (um aviso vermelho quando ele lê o banco de uma instalação antiga);
- no Mac e no Windows manual, se a configuração do Claude tem o Lumnia Zap
  apontando para esta instalação, com o botão **Reparar** (só com o Claude
  fechado);
- **Testar com o Claude**: o painel manda uma mensagem com um código para o
  seu próprio número e mostra o pedido para colar no Claude; as marcas
  *enviada → gravada no banco → o Claude achou* ficam verdes uma a uma.

Quem acabou de instalar vê também o cartão **Primeiros passos**, que some
quando tudo funciona e volta pelo rodapé do painel.

### O que ele faz

Conecta como um aparelho vinculado, igual ao WhatsApp Web — não é a API
comercial da Meta. Suas conversas ficam num banco local na sua máquina, e vão
para o Claude ou para o Codex apenas quando você pede para ler ou processar
algo — através das ferramentas MCP servidas localmente. Não existe servidor da
Lumnia no meio: nada das suas mensagens sobe para infraestrutura de terceiros
além do próprio agente que você chamou.

O painel abre em `http://localhost:8080` e é inacessível de fora da máquina.

### Clientes MCP suportados

| Cliente | macOS | Windows |
|---|---|---|
| Claude Desktop | ✓ validado em uso real | ✓ Microsoft Store + extensão `.mcpb`; instalador manual como alternativa |
| OpenAI Codex | ⚠ implementado, ainda não testado num Mac real | ⚠ implementado, ainda não testado num PC real |

O registro no Codex segue o formato oficial da OpenAI
(`~/.codex/config.toml`; no Windows, `%USERPROFILE%\.codex\config.toml`) e os
testes automatizados cobrem criação, preservação de configuração existente,
atualização e idempotência — mas o ambiente onde esta versão foi produzida não
executa macOS nem Windows, então a passada de ponta a ponta com o Codex de
verdade ainda está pendente. Se você validar, abra uma issue contando.

Os dois clientes usam a MESMA infraestrutura: uma ponte, um banco SQLite, um
servidor MCP. Nada é duplicado.

### Aprovação antes de enviar mensagens

Ferramentas de leitura (`list_chats`, `list_messages`, `search_contacts`…) só
consultam o banco local. Já `send_message`, `send_file` e `send_audio_message`
agem no mundo: mandam mensagem de verdade para uma pessoa de verdade.

**No Codex**, o instalador registra essas três ferramentas com
`approval_mode = "prompt"` — o Codex pede sua confirmação antes de cada envio,
enquanto as de leitura seguem a política de aprovação que você já usa. Isso
fica na seção do próprio `lumnia-zap` no `config.toml`, sem tocar nas suas
preferências globais (o recurso existe a partir do Codex 0.144, de
julho/2026). Para ajustar na mão — por exemplo, exigir aprovação também para
leitura — edite a seção:

```toml
[mcp_servers.lumnia-zap]
default_tools_approval_mode = "prompt"   # tudo pede aprovação
```

**No Claude Desktop**, o próprio app pede permissão ao usar ferramentas de um
servidor MCP, conforme as permissões que você der na conversa — o instalador
não muda nada nesse comportamento.

### Atualizar

O painel confere no GitHub, uma vez a cada seis horas, se há versão nova. Quando
há, aparece **"atualizar para vX.Y.Z"** ao lado da versão, no topo do painel.
Um clique: a ponte baixa o mesmo pacote que o instalador usa, troca os arquivos
e reinicia sozinha em menos de um minuto. O WhatsApp continua vinculado; o
`store/` (sessão, mensagens, configurações, senha da agenda) não é tocado. O
binário anterior fica em `whatsapp-bridge/whatsapp-bridge.anterior` para voltar
atrás. Rodar o instalador de novo continua funcionando, e é o caminho se a ponte
não estiver no ar.

### Agenda da Apple (iCloud) — opcional

Quem vive no calendário do iPhone pode ligar o Zap à agenda do iCloud. A
partir daí o seu Claude lê os compromissos (passado e futuro, recorrências já
expandidas), procura por palavra, acha janelas livres e cria compromissos
direto no calendário do iPhone — sem trocar o calendário padrão do celular e
sem passar nada pelo Google.

Como funciona: a ponte fala CalDAV com o iCloud usando uma **senha específica
de app** que você gera na sua conta Apple (account.apple.com → Início de
Sessão e Segurança → Senhas específicas de apps → "+"). A senha fica só no
seu computador, em `store/apple.json`, e nunca aparece no log. A página de
configuração é `http://localhost:8080/apple`: cole o e-mail da conta Apple e a
senha, toque em **Testar**, escolha quais calendários o Claude lê e em qual ele
grava, e salve.

Enquanto você não configurar, a função não existe: nenhuma ferramenta aparece
no Claude, nada no painel e nenhuma chamada sai para a Apple.

Ferramentas que entram no MCP depois de configurado:

| Ferramenta | O que faz |
|---|---|
| `agenda_listar` | compromissos num intervalo (padrão: hoje + 7 dias) |
| `agenda_buscar` | procura por título, local, notas ou convidado (±1 ano) |
| `agenda_livre` | janelas livres para um compromisso de certa duração |
| `agenda_criar` | cria um compromisso, sem convidados, no calendário escolhido |

O que ele **não** faz, de propósito: não edita nem apaga compromissos (nem os
que ele mesmo criou), não aceita nem recusa convites, não cria evento com
convidados (no iCloud isso dispara o convite na hora), e não lê e-mail nem
contatos do iCloud, embora a senha de app em tese permitisse — o cliente só
fala com a pasta de calendários, e isso está no código. Para revogar, apague a
senha de app que você criou para o Zap na mesma tela da Apple; o Zap percebe na
próxima leitura e a página avisa.

### Aviso honesto

Ao instalar, você dá ao seu assistente acesso de leitura e escrita ao seu
WhatsApp pessoal. Isso é útil e é o objetivo — mas é bom saber exatamente o que
se está aceitando. Evite pedir que o Claude processe conteúdo de origem
duvidosa enquanto essa capacidade está ativa.

---

## The four upstream fixes

These are bug fixes to the original project, not features. They are being
offered back upstream.

**Outdated client library.** WhatsApp periodically rejects old clients with
`Client outdated (405)`, which surfaces as
`websocket: close 1006 (abnormal closure)` — so the QR code never appears.
Fixed by bumping `whatsmeow` and adding the `context.Context` argument that
five call sites now require.

**Media downloads always failed with HTTP 403.** `extractDirectPathFromURL`
stripped the query string from the media URL. But `whatsmeow` builds the final
URL as `directPath + "&hash=…&mms-type=…"`, using `&` as the separator because
it assumes the WhatsApp-signed query (`?ccb=…&oh=…&oe=…`) is already there.
Stripping it produced a malformed URL that the media host rejected. Fixed by
preserving the query string.

**Contact search missed LID-identified chats.** WhatsApp identifies many chats
by an opaque `@lid` identifier instead of a phone number. The code looked up
contacts using that identifier, but the contact store is keyed by phone JID, so
lookups always missed and the raw 15-digit LID became the chat name. Fixed by
resolving LID to phone JID via `Store.GetAltJID` before the lookup, with a
fallback chain of full name → business name → push name → phone number.

**Blocking connect killed the process when run as a service.** The original
code blocked waiting for a QR scan and returned after a 3-minute timeout. Under
launchd that means dying and restarting forever, with no way to see a QR code.
Fixed by making the connection asynchronous so the HTTP server always comes up.

---

## Credits

Built on [lharries/whatsapp-mcp](https://github.com/lharries/whatsapp-mcp) by
Luke Harries, and on [whatsmeow](https://github.com/tulir/whatsmeow) by Tulir
Asokan, which does the actual protocol work.

MIT licensed — see [LICENSE](LICENSE). Copyright is shared: Luke Harries for the
original work, Lumnia for what was added here.

## Status and expectations

This is a personal project shared openly, not a product with support. WhatsApp
will periodically break old clients, and when that happens the fix is a
dependency bump and a rebuild. Issues and pull requests are welcome — a shared
project rots slower than a private one.

Not affiliated with, endorsed by, or connected to WhatsApp or Meta.
