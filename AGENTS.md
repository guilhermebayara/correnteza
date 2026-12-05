# Correnteza

Cliente BitTorrent nativo para macOS (Apple Silicon), de uso pessoal do Gui. Interface em Swift e SwiftUI para macOS 14 ou superior, acoplada a um motor em Go baseado na biblioteca `github.com/anacrolix/torrent`.

Este arquivo vale para qualquer agente e sessão. O `CLAUDE.md` aponta para cá.

## Antes de qualquer trabalho

1. Leia `docs/decisoes.md`. O que está registrado lá foi decidido pelo Gui e segue valendo. Se algo parecer errado, traga como pergunta no relatório sem reabrir a decisão por conta própria.
2. Leia `SPEC.md` quando tocar na API HTTP, nos eventos SSE ou no esquema do `state.json`.
3. Faça apenas o escopo pedido na sessão.
4. O Correnteza é feito só no Antigravity e no Cursor, inclusive interface (decisão do Gui em 04/12). Qualquer decisão de interface ou layout novo que a tarefa não pediu interrompe a mudança naquele ponto e volta ao chat como pergunta.

## Arquitetura em poucas linhas

- `app/`: aplicativo nativo em SwiftUI (`XcodeGen` a partir de `app/project.yml`, nunca edite o `.xcodeproj` na mão). Ao abrir, `EngineManager` sobe o binário `correnteza-engine` embutido em `Contents/Resources/` via `Process`, ouvindo apenas em `127.0.0.1` em porta escolhida pelo sistema e autenticado por token de sessão.
- `engine/`: programa em Go que encapsula o cliente `anacrolix/torrent`, expõe a API REST e o stream SSE em `127.0.0.1`, e grava a fila em `state.json` de forma atômica. O contrato completo fica em `SPEC.md`.
- Ao fechar a janela, o app e o motor continuam vivos para seguir semeando e baixando. O encerramento acontece apenas ao sair pelo menu (`Correnteza > Sair` ou `Cmd-Q`). Clicar no ícone do Dock com a janela fechada reabre a janela principal. Se o app cair de repente, o motor fecha sozinho ao detectar EOF no `stdin` (`--exit-on-stdin-eof`), gravando o estado antes de encerrar.

## Dois apps, estado e downloads

Do mesmo código saem dois aplicativos que podem rodar ao mesmo tempo sem conflito de porta ou arquivos em disco:

| Identidade | Configuração | Bundle ID | Pasta de estado (`state.json`) | Pasta padrão de download |
|---|---|---|---|---|
| App de uso (`Correnteza`) | Release (`scripts/build.sh uso`) | `com.correnteza.app` | `~/Library/Application Support/Correnteza` | `~/Downloads` |
| App Debug (`Correnteza Debug`) | Debug (`scripts/build.sh debug`) | `com.correnteza.app.debug` | `~/Library/Application Support/Correnteza Debug` | `~/Downloads/Correnteza Debug` |

- Em builds Debug, a variável de ambiente `CORRENTEZA_TEST_DATA_DIR` redireciona estado e downloads para `<pasta>/data` e `<pasta>/downloads` durante experimentos ou benchmarks.
- O código Debug resolve o caminho real (seguindo links simbólicos), compara sem diferenciar maiúsculas e minúsculas e recusa abrir se houver sobreposição (igual, dentro ou contendo) com a pasta de dados ou de downloads do app de uso. O Release ignora `CORRENTEZA_TEST_DATA_DIR`.
- O app de uso fixa uma porta BitTorrent livre entre `49152` e `65535` em `state.json` (`--persist-listen-port`); o Debug sorteia a porta a cada abertura (`--listen-port 0`).
- Nunca feche, reinicie nem reconstrua o app de uso que o Gui estiver rodando. Nunca abra, leia ou altere o `state.json` nem as pastas de download dele.

## Como construir e testar

- Build Debug (padrão na worktree): `./scripts/build.sh debug`
  Gera o binário do motor em `app/Resources/correnteza-engine`, atualiza o projeto pelo `xcodegen` e compila `app/.build/Build/Products/Debug/Correnteza Debug.app`.
- Build de uso (Release): `./scripts/build.sh uso`
  Compila `app/.build/Build/Products/Release/Correnteza.app` e desfaz o registro do build de desenvolvimento no LaunchServices para que links `magnet:` e arquivos `.torrent` continuem apontando para `/Applications`. O script nunca substitui ou fecha qualquer app em execução.
- Instalar o app de uso em `/Applications`:
  saia do Correnteza se estiver aberto e rode `./scripts/instalar.sh` (compila com `scripts/build.sh uso`, recusa se o `com.correnteza.app` estiver aberto, copia para `/Applications/Correnteza.app` e registra no Launch Services).
- Suíte completa (motor e app): `./scripts/test.sh`
  Roda `go -C engine test -race ./...` e os testes unitários do app (`CorrentezaTests`) via `xcodebuild test` com `CORRENTEZA_TEST_DATA_DIR` em pasta temporária isolada.
- Testes apenas do motor em Go: `go -C engine test -race -v ./...`

## Branches

- `main` é a branch de homologação.
- `producao` aponta para a versão estável que o Gui usa no dia a dia e avança somente por fast-forward a partir de um commit já existente em `main`, em rodadas, quando o Gui pedir.
- Toda tarefa nasce numa branch `tst-<assunto>` criada a partir de `origin/main` (preferencialmente em uma git worktree separada quando o Gui estiver usando o app).
- Ao concluir, envie a branch `tst-<assunto>` e abra PR com squash para a `main` depois da revisão do Gui.
- Nunca faça force push. Nunca faça commit direto na `main` ou na `producao`.

## Segredos e escrita

- Segredos, tokens reais, senhas e e-mails pessoais nunca entram em repositório, commit, log ou relatório. Use o e-mail anônimo do GitHub (`...@users.noreply.github.com`) nos commits.
- Documentos, commits, PRs e relatórios seguem português do Brasil, no tom de um colega explicando o trabalho.
- Regras de estilo do Gui: sem travessão, sem a construção "não é x, é y" e sem enfileirar três itens apenas para dar ritmo. Nomes de símbolos e caminhos no código permanecem como estão.

## Leveza

Regra do Gui para todos os projetos: nada consome recurso sem motivo escrito, e a frequência de atualização acompanha a frequência com que o dado muda de verdade. Quando reduzir consumo custar qualidade perceptível ao usuário, a sessão mede os dois lados e traz a pergunta no relatório antes de escolher.

### Timers e laços em execução

Todo timer ou laço em segundo plano tem um comentário `// Roda sozinho:` junto ao código explicando motivo, frequência e comportamento com a janela fechada:

| Onde | O que faz | Frequência | Motivo e comportamento com janela fechada |
|---|---|---|---|
| `engine/internal/manager/manager.go` (`samplerLoop`) | Amostra velocidades no anel de 600 posições, atualiza contadores a cada 5 min e emite `event: snapshot` se houver inscrito | 1 s durante transferência | Roda com ou sem janela aberta enquanto houver torrent baixando, buscando metadados ou semeando com conexões; só monta `snapshot` quando há inscrito em `mode=full`. Ao semear com conexões em 0 B/s por 60 s seguidos, desliga o timer e arma um load atômico no storage (`ReadAt`/`WriteAt`/`WriteTo`), religando na próxima transferência. |
| `engine/internal/manager/manager.go` (`watchCompletion`) | Observa conclusão via `SubscribePieceStateChanges` | Sob demanda por peça concluída | Assina peças apenas enquanto houver inscrito em `mode=lifecycle` ou em `mode=full` sem ticker ativo, conferindo somente o torrent daquela peça sem remontar o snapshot inteiro. Sem ouvintes ou com tudo concluído, nada fica assinado. |
| `engine/internal/manager/manager.go` (`scheduleSaveLocked`) | Grava `state.json` de forma atômica | Debounce de 300 ms após mudança | Agrupa vários cliques seguidos na seleção de arquivos numa única gravação; descarregado de forma síncrona no `Close()`. |
| `app/Sources/State/TorrentStore.swift` (`streamTask`) | Lê stream SSE `mode=full` | Reagindo a eventos do motor (reconexão em 1 s se cair) | Cancelado assim que a janela fecha (`setWindowVisible(false)`) ou quando o `EngineManager` entra em `.failed` ou `.stopped`. |
| `app/Sources/State/TorrentStore.swift` (`lifecycleTask`) | Lê stream SSE `mode=lifecycle` | Zero envio periódico (reconexão em 2 s se cair) | Aberto com janela fechada apenas enquanto houver download pendente para disparar notificação nativa ao concluir. Para automaticamente quando `EngineManager` entra em `.failed` ou `.stopped`, ou quando não há download pendente. |
| `app/Sources/Services/EngineManager.swift` (`stopSync` e `handleTermination`) | Espera saída limpa ou backoff de reinício | Passos de 50 ms até 3 s no encerramento; 1 a 4 s até 5 vezes em queda | Executados somente em encerramento pelo menu ou recuperação de falha inesperada do processo filho. |

### Alarme de regressão

A pegada física (`footprint`) é a medida de memória do app, porque o RSS sozinho inclui páginas compartilhadas pelo sistema. Os números abaixo foram medidos no `Correnteza Debug.app` em cenários de 3 minutos cada com enxame local em `127.0.0.1`, usando `top` (amostras de 5 s), `ps` e `footprint`. Servem exclusivamente como alarme de regressão: aumento acima dessa ordem pede investigação antes do merge.

Os cenários (a) e (b) vêm da medição inicial da COR-1; os cenários (c), (d) e (e) foram atualizados na COR-6 após a entrada do anel de 600 amostras no motor.

| Cenário (3 min) | App CPU | App pegada física (`footprint`) | App RSS | App wakeups/s | Motor CPU | Motor RSS | Motor wakeups/s |
|---|---:|---:|---:|---:|---:|---:|---:|
| (a) Sem torrent, janela fechada | 0,164% | n/d | 78,36 MB | 0,261 | 0,131% | 19,02 MB | 1,260 |
| (b) Sem torrent, janela aberta | 0,008% | n/d | 57,14 MB | 0,011 | 0,133% | 19,38 MB | 1,021 |
| (c) Torrent ativo, janela fechada | 0,006% | 52,33 MB | 60,97 MB | 0,106 | 1,117% | 45,53 MB | 8,733 |
| (d) Torrent ativo, janela aberta | 1,006% | 49,67 MB | 91,41 MB | 0,361 | 0,953% | 42,76 MB | 13,006 |
| (e) Só semeando, com conexão e zero envio, janela fechada | 0,000% | 50,00 MB | 87,88 MB | 0,061 | 0,147% | 25,08 MB | 1,472 |

## Fim de toda sessão

Termine toda sessão com um relatório curto em português contendo a tabela abaixo com endereços completos e clicáveis:

| O quê | Onde ver |
|---|---|
| Descrição do item | Endereço completo e clicável |

## .gitignore

Arquivos gerados não entram no repositório (`engine/bin/`, `app/.build/`, `app/Correnteza.xcodeproj/` e `app/Resources/correnteza-engine`).
