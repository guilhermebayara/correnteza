# Decisoes do Correnteza

Registro cronologico de decisoes tomadas pelo dono e pelas sessoes de trabalho. Nenhuma sessao reabre uma decisao fechada aqui sem perguntar antes no chat.

## 04/12/2026, Gui: iterar sobre o MVP sem refazer a arquitetura

Manter a arquitetura atual (app nativo em SwiftUI para macOS 14+ comandando o motor em Go `anacrolix/torrent` por HTTP local em `127.0.0.1` e SSE, com persistencia atomica em `state.json`). Melhorias entram de forma incremental sobre o codigo existente.

## 04/12/2026, Gui: semear ate sair pelo menu

Fechar a janela principal nao encerra o aplicativo nem o motor em Go. O processo continua rodando para manter downloads e semeadura ativos, e clicar no icone do Dock com a janela fechada reabre a janela. O encerramento do app e do motor acontece somente ao sair pelo menu (`Correnteza > Sair` ou `Cmd-Q`). Se o app cair de forma abrupta, o motor detecta EOF no `stdin` (`--exit-on-stdin-eof`) e fecha de forma limpa gravando o estado.

## 04/12/2026, Gui: desenvolvimento exclusivo no Antigravity e no Cursor

O Correnteza e construido apenas no Antigravity e no Cursor, incluindo a interface. Decisoes de visual ou de layout novo que a tarefa nao tenha pedido pausam na hora e voltam ao chat como pergunta antes de editar telas.

## 04/12/2026, COR-1: dois apps (uso e Debug) com caminhos separados

O mesmo codigo gera dois apps independentes que podem rodar simultaneamente sem disputa de porta, token ou estado:

- App de uso (`Release`): nome `Correnteza`, bundle `com.correnteza.app`, estado em `~/Library/Application Support/Correnteza` e downloads padrao em `~/Downloads`.
- App Debug (`Debug`): nome `Correnteza Debug`, bundle `com.correnteza.app.debug`, estado em `~/Library/Application Support/Correnteza Debug` e downloads padrao em `~/Downloads/Correnteza Debug`. Aceita `CORRENTEZA_TEST_DATA_DIR` em testes isolados e recusa iniciar se apontar para os caminhos do app de uso.
- O motor passa a usar porta de escuta BitTorrent atribuida pelo sistema (`--listen-port 0` por padrao) para evitar colisao na porta `42069` quando os dois apps estiverem abertos juntos.

## 04/12/2026, COR-1: fluxo de branches (homologacao na main, producao por fast-forward)

- `main` funciona como branch de homologacao e recebe mudancas via PR com squash a partir de branches `tst-<assunto>`.
- `producao` nasce do commit inicial do MVP (`5044470`) e avanca somente por fast-forward a partir de commits ja aceitos na `main`, quando o Gui pedir.
- Nunca ha force push nem commit direto na `main` ou na `producao`.

## 04/12/2026, COR-1: leveza sob demanda e resultados medidos

Para atender a regra de que nada consome recurso sem motivo escrito:

1. O ticker de `1 s` do motor so fica ligado quando ha pelo menos um inscrito em `GET /api/v1/events?mode=full` e pelo menos um torrent ativo (baixando, obtendo metadados ou semeando com peers conectados). Sem torrent ativo, o motor envia `snapshot` apenas em mudancas discretas da fila.
2. Ao fechar a janela, o app encerra o stream `mode=full`. Quando houver download em andamento, mantem apenas `GET /api/v1/events?mode=lifecycle` sem envios periodicos, reagindo a `SubscribePieceStateChanges` do `anacrolix/torrent` para disparar a notificacao nativa assim que concluir. Sem download pendente, o app nao mantem nenhum stream SSE aberto.
3. A gravacao de `state.json` usa debounce de `300 ms` (`scheduleSaveLocked`) para agrupar alteracoes rapidas de selecao de arquivos em uma unica troca atomica de arquivo, mantendo descarga sincrona no `Close()`.

Medicao em 4 cenarios de 3 minutos cada no `Correnteza Debug.app` (enxame local em `127.0.0.1` a 256 KiB/s, amostras de 5 s com `top` e `ps`):

| Cenario (3 min) | Antes App CPU / RSS / wake/s | Depois App CPU / RSS / wake/s | Antes Motor CPU / RSS / wake/s | Depois Motor CPU / RSS / wake/s |
|---|---|---|---|---|
| (a) Sem torrent, janela fechada | 1,289% / 47,23 MB / 2,409 | 0,164% / 78,36 MB / 0,261 | 0,181% / 16,75 MB / 2,574 | 0,131% / 19,02 MB / 1,260 |
| (b) Sem torrent, janela aberta | 0,008% / 62,67 MB / 0,011 | 0,008% / 57,14 MB / 0,011 | 0,172% / 18,27 MB / 1,960 | 0,133% / 19,38 MB / 1,021 |
| (c) Torrent ativo, janela fechada | 1,619% / 67,13 MB / 0,229 | 0,000% / 104,70 MB / 0,128 | 0,644% / 26,25 MB / 4,520 | 0,767% / 50,08 MB / 7,668 |
| (d) Torrent ativo, janela aberta | 2,036% / 86,22 MB / 0,563 | 1,900% / 103,20 MB / 0,888 | 0,753% / 31,34 MB / 8,206 | 0,731% / 40,26 MB / 11,897 |

## 04/12/2026, COR-1: risco registrado do token via linha de comando

O token de autenticacao entre o app e `correnteza-engine` continua sendo passado na flag `--token`, o que o torna visivel na listagem de processos do proprio Mac (`ps`). Em um Mac pessoal de um unico usuario o risco e considerado baixo, ficando registrado para eventual migracao para `stdin` ou variavel de ambiente em `docs/a-construir.md`.

## 05/12/2026, Gui: porta BitTorrent fixa no app de uso e sorteada no Debug

- App de uso (`Release`): na primeira abertura, o motor escolhe uma porta livre entre `49152` e `65535` via `--persist-listen-port`, grava em `state.json` no campo `listenPort` e reutiliza a mesma porta nas aberturas seguintes. Se a porta salva estiver ocupada ao iniciar, o motor escolhe outra porta livre na mesma faixa, grava a nova no `state.json` e registra a troca no log. O encaminhamento por UPnP segue ativo.
- App Debug (`Debug`): continua usando `--listen-port 0` com porta sorteada pelo sistema a cada abertura, evitando conflito quando rodar junto com o app de uso.
