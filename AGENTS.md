# Correnteza

Cliente BitTorrent nativo para macOS (Apple Silicon), de uso pessoal do Gui. Interface em Swift e SwiftUI para macOS 14 ou superior, acoplada a um motor em Go baseado na biblioteca `github.com/anacrolix/torrent`.

Este arquivo vale para qualquer agente e sessao. O `CLAUDE.md` aponta para ca.

## Antes de qualquer trabalho

1. Leia `docs/decisoes.md`. O que esta registrado la foi decidido pelo Gui e segue valendo. Se algo parecer errado, traga como pergunta no relatorio sem reabrir a decisao por conta propria.
2. Leia `SPEC.md` quando tocar na API HTTP, nos eventos SSE ou no esquema do `state.json`.
3. Faca apenas o escopo pedido na sessao.
4. O Correnteza e feito so no Antigravity e no Cursor, inclusive interface (decisao do Gui em 04/12). Qualquer decisao de interface ou layout novo que a tarefa nao pediu interrompe a mudanca naquele ponto e volta ao chat como pergunta.

## Arquitetura em poucas linhas

- `app/`: aplicativo nativo em SwiftUI (`XcodeGen` a partir de `app/project.yml`, nunca edite o `.xcodeproj` na mao). Ao abrir, `EngineManager` sobe o binario `correnteza-engine` embutido em `Contents/Resources/` via `Process`, ouvindo apenas em `127.0.0.1` em porta escolhida pelo sistema e autenticado por token de sessao.
- `engine/`: programa em Go que encapsula o cliente `anacrolix/torrent`, expoe a API REST e o stream SSE em `127.0.0.1`, e grava a fila em `state.json` de forma atomica. O contrato completo fica em `SPEC.md`.
- Ao fechar a janela, o app e o motor continuam vivos para seguir semeando e baixando. O encerramento acontece apenas ao sair pelo menu (`Correnteza > Sair` ou `Cmd-Q`). Clicar no icone do Dock com a janela fechada reabre a janela principal. Se o app cair de repente, o motor fecha sozinho ao detectar EOF no `stdin` (`--exit-on-stdin-eof`).

## Dois apps, estado e downloads

Do mesmo codigo saem dois aplicativos que podem rodar ao mesmo tempo sem conflito de porta, token ou arquivos em disco:

| Identidade | Configuracao | Bundle ID | Pasta de estado (`state.json`) | Pasta padrao de download |
|---|---|---|---|---|
| App de uso (`Correnteza`) | Release (`scripts/build.sh uso`) | `com.correnteza.app` | `~/Library/Application Support/Correnteza` | `~/Downloads` |
| App Debug (`Correnteza Debug`) | Debug (`scripts/build.sh debug`) | `com.correnteza.app.debug` | `~/Library/Application Support/Correnteza Debug` | `~/Downloads/Correnteza Debug` |

- Em builds Debug, a variavel de ambiente `CORRENTEZA_TEST_DATA_DIR` redireciona estado e downloads para `<pasta>/data` e `<pasta>/downloads` durante experimentos ou benchmarks.
- O codigo Debug recusa abrir se resolver para a pasta de dados ou para a pasta de downloads do app de uso.
- Nunca feche, reinicie nem reconstrua o app de uso que o Gui estiver rodando. Nunca abra, leia ou altere o `state.json` nem as pastas de download dele.

## Como construir e testar

- Build Debug (padrao na worktree): `./scripts/build.sh debug`
  Gera o binario do motor em `app/Resources/correnteza-engine`, atualiza o projeto pelo `xcodegen` e compila `app/.build/Build/Products/Debug/Correnteza Debug.app`.
- Build de uso (Release): `./scripts/build.sh uso`
  Apenas compila `app/.build/Build/Products/Release/Correnteza.app` e desfaz o registro do build de desenvolvimento no LaunchServices para que links `magnet:` e arquivos `.torrent` continuem apontando para `/Applications`. O script nunca instala, substitui ou fecha qualquer app em execução.
- Instalar o app de uso em `/Applications` em um passo:
  `ditto app/.build/Build/Products/Release/Correnteza.app /Applications/Correnteza.app`
- Testes do motor em Go: `go -C engine test -v ./...`
- A suite automatizada do app SwiftUI e o script `scripts/test.sh` estao descritos em `docs/a-construir.md`.

## Branches

- `main` e a branch de homologacao.
- `producao` aponta para a versao estavel que o Gui usa no dia a dia e avanca somente por fast-forward a partir de um commit ja existente em `main`, em rodadas, quando o Gui pedir.
- Toda tarefa nasce numa branch `tst-<assunto>` criada a partir de `origin/main` (preferencialmente em uma git worktree separada quando o Gui estiver usando o app).
- Ao concluir, envie a branch `tst-<assunto>` e abra PR com squash para a `main` depois da revisao do Gui.
- Nunca faca force push. Nunca faca commit direto na `main` ou na `producao`.

## Segredos e escrita

- Segredos, tokens reais, senhas e e-mails pessoais nunca entram em repositorio, commit, log ou relatorio. Use o e-mail anonimo do GitHub (`...@users.noreply.github.com`) nos commits.
- Documentos, commits, PRs e relatorios seguem portugues do Brasil, no tom de um colega explicando o trabalho.
- Regras de estilo do Gui: sem travessao, sem a construcao "nao e x, e y" e sem enfileirar tres itens apenas para dar ritmo. Nomes de simbolos e caminhos no codigo permanecem como estao.

## Leveza

Regra do Gui para todos os projetos: nada consome recurso sem motivo escrito, e a frequencia de atualizacao acompanha a frequencia com que o dado muda de verdade. Quando reduzir consumo custar qualidade perceptivel ao usuario, a sessao mede os dois lados e traz a pergunta no relatorio antes de escolher.

### Timers e laços em execucao

Todo timer ou laco em segundo plano tem um comentario `// Roda sozinho:` junto ao codigo explicando motivo, frequencia e comportamento com a janela fechada:

| Onde | O que faz | Frequencia | Motivo e comportamento com janela fechada |
|---|---|---|---|
| `engine/internal/manager/manager.go` (`tickerLoop`) | Calcula velocidades e emite `event: snapshot` | 1 s sob demanda | So roda quando existe cliente inscrito em `mode=full` e pelo menos um torrent ativo (baixando, buscando metadados ou semeando com peers). Com janela fechada ou fila ociosa, fica desligado. |
| `engine/internal/manager/manager.go` (`scheduleSaveLocked`) | Grava `state.json` de forma atomica | Debounce de 300 ms apos mudanca | Agrupa varios cliques seguidos na selecao de arquivos numa unica gravacao; descarregado de forma sincrona no `Close()`. |
| `app/Sources/State/TorrentStore.swift` (`streamTask`) | Le stream SSE `mode=full` | Reagindo a eventos do motor (reconexao em 1 s se cair) | Cancelado assim que a janela fecha (`setWindowVisible(false)`). |
| `app/Sources/State/TorrentStore.swift` (`lifecycleTask`) | Le stream SSE `mode=lifecycle` | Zero envio periodico (reconexao em 2 s se cair) | Aberto com janela fechada apenas enquanto houver download pendente para disparar notificacao nativa quando concluir (`SubscribePieceStateChanges` no motor). Sem download pendente, nenhuma conexao SSE fica aberta. |
| `app/Sources/Services/EngineManager.swift` (`stopSync` e `handleTermination`) | Espera saida limpa ou backoff de reinicio | Passos de 50 ms ate 3 s no encerramento; 1 a 4 s ate 5 vezes em queda | Executados somente em encerramento pelo menu ou recuperacao de falha inesperada do processo filho. |

### Alarme de regressao

Os numeros abaixo foram medidos apos a Parte 4 no `Correnteza Debug.app`, em quatro cenarios de 3 minutos cada com enxame local em `127.0.0.1`, usando `top` (amostras de 5 s) e `ps`. Servem exclusivamente como alarme de regressao (nunca como meta): aumento acima dessa ordem pede investigacao antes do merge.

| Cenario (3 min) | App CPU | App RSS | App wakeups/s | Motor CPU | Motor RSS | Motor wakeups/s |
|---|---:|---:|---:|---:|---:|---:|
| (a) Sem torrent, janela fechada | 0,164% | 78,36 MB | 0,261 | 0,131% | 19,02 MB | 1,260 |
| (b) Sem torrent, janela aberta | 0,008% | 57,14 MB | 0,011 | 0,133% | 19,38 MB | 1,021 |
| (c) Torrent ativo, janela fechada | 0,000% | 104,70 MB | 0,128 | 0,767% | 50,08 MB | 7,668 |
| (d) Torrent ativo, janela aberta | 1,900% | 103,20 MB | 0,888 | 0,731% | 40,26 MB | 11,897 |

## Fim de toda sessao

Termine toda sessao com um relatorio curto em portugues contendo a tabela abaixo com enderecos completos e clicaveis:

| O que | Onde ver |
|---|---|
| Descricao do item | Endereco completo e clicavel |

## .gitignore

Arquivos gerados nao entram no repositorio (`engine/bin/`, `app/.build/`, `app/Correnteza.xcodeproj/` e `app/Resources/correnteza-engine`).
