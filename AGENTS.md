# Maré

Cliente BitTorrent nativo para macOS (Apple Silicon), de uso pessoal do Gui. Interface em Swift e SwiftUI para macOS 14 ou superior, acoplada a um motor em Go baseado na biblioteca `github.com/anacrolix/torrent`.

Este arquivo vale para qualquer agente e sessão. O `CLAUDE.md` aponta para cá.

## Antes de qualquer trabalho

1. Leia `docs/decisoes.md`. O que está registrado lá foi decidido pelo Gui e segue valendo. Se algo parecer errado, traga como pergunta no relatório sem reabrir a decisão por conta própria.
2. Leia `SPEC.md` quando tocar na API HTTP, nos eventos SSE ou no esquema do `state.json`.
3. Faça apenas o escopo pedido na sessão.
4. Desde o reset de 07/12, o Correnteza é feito no Claude Code pelo coordenador do projeto, que planeja com o Gui e registra aqui o trabalho das threads (decisão do Gui em 07/12, em `docs/decisoes.md`). A fila está em `docs/a-construir.md` e a situação em `docs/painel.md`. O conceito visual vem do projeto de chats e fica em `docs/conceito.md`; a sessão aplica o que está decidido. Decisão de interface ou layout que o conceito não cobre interrompe a mudança naquele ponto e volta ao Gui como pergunta.
5. Compilar, rodar e testar no Xcode acontece no Mac do Gui, por uma sessão do Claude Code pelo Remote Control que ele inicia com `claude rc` na pasta do repositório. Avise antes.

## Arquitetura em poucas linhas

- `app/`: aplicativo nativo em SwiftUI (`XcodeGen` a partir de `app/project.yml`, nunca edite o `.xcodeproj` na mão). Ao abrir, `EngineManager` sobe o binário `mare-engine` embutido em `Contents/Resources/` via `Process`, ouvindo apenas em `127.0.0.1` em porta escolhida pelo sistema e autenticado por token de sessão.
- `engine/`: programa em Go que encapsula o cliente `anacrolix/torrent`, expõe a API REST e o stream SSE em `127.0.0.1`, e grava a fila em `state.json` de forma atômica. O contrato completo fica em `SPEC.md`.
- Ao fechar a janela, o app e o motor continuam vivos para seguir semeando e baixando. O encerramento acontece apenas ao sair pelo menu (`Maré > Sair` ou `Cmd-Q`). Clicar no ícone do Dock com a janela fechada reabre a janela principal. Se o app cair de repente, o motor fecha sozinho ao detectar EOF no `stdin` (`--exit-on-stdin-eof`), gravando o estado antes de encerrar.

## Dois apps, estado e downloads

Do mesmo código saem dois aplicativos que podem rodar ao mesmo tempo sem conflito de porta ou arquivos em disco:

| Identidade | Configuração | Bundle ID | Pasta de estado (`state.json`) | Pasta padrão de download |
|---|---|---|---|---|
| App de uso (`Maré`) | Release (`scripts/build.sh uso`) | `com.mare.app` | `~/Library/Application Support/Mare` | `~/Downloads` |
| App Debug (`Maré Debug`) | Debug (`scripts/build.sh debug`) | `com.mare.app.debug` | `~/Library/Application Support/Mare Debug` | `~/Downloads/Mare Debug` |

- Em builds Debug, a variável de ambiente `MARE_TEST_DATA_DIR` redireciona estado e downloads para `<pasta>/data` e `<pasta>/downloads` durante experimentos ou benchmarks.
- O código Debug resolve o caminho real (seguindo links simbólicos), compara sem diferenciar maiúsculas e minúsculas e recusa abrir se houver sobreposição (igual, dentro ou contendo) com a pasta de dados ou de downloads do app de uso. O Release ignora `MARE_TEST_DATA_DIR`.
- O app de uso fixa uma porta BitTorrent livre entre `49152` e `65535` em `state.json` (`--persist-listen-port`); o Debug sorteia a porta a cada abertura (`--listen-port 0`).
- Nunca feche, reinicie nem reconstrua o app de uso que o Gui estiver rodando. Nunca abra, leia ou altere o `state.json` nem as pastas de download dele.

## Como construir e testar

- Build Debug (padrão na worktree): `./scripts/build.sh debug`
  Gera o binário do motor em `app/Resources/mare-engine`, atualiza o projeto pelo `xcodegen` e compila `app/.build/Build/Products/Debug/Mare Debug.app`.
- Build de uso (Release): `./scripts/build.sh uso`
  Compila `app/.build/Build/Products/Release/Mare.app` e desfaz o registro do build de desenvolvimento no LaunchServices para que links `magnet:` e arquivos `.torrent` continuem apontando para `/Applications`. O script nunca substitui ou fecha qualquer app em execução.
- Instalar o app de uso em `/Applications`:
  saia do Maré se estiver aberto e rode `./scripts/instalar.sh` (compila com `scripts/build.sh uso`, recusa se o `com.mare.app` estiver aberto, copia para `/Applications/Mare.app` e registra no Launch Services).
- Suíte completa (motor e app): `./scripts/test.sh`
  Roda `go -C engine test -race ./...` e os testes unitários do app (`MareTests`) via `xcodebuild test` com `MARE_TEST_DATA_DIR` em pasta temporária isolada.
- Testes apenas do motor em Go: `go -C engine test -race -v ./...`
- Prévia isolada da janela: `./scripts/previa.sh` compila e abre o Debug com um enxame local descartado ao sair. Use `./scripts/previa.sh --vazia` para abrir com a fila vazia.

## Branches

- `main` é a branch de homologação.
- `producao` aponta para a versão estável que o Gui usa no dia a dia e avança somente por fast-forward a partir de um commit já existente em `main`, em rodadas, quando o Gui pedir.
- Toda tarefa nasce numa branch `tst-<assunto>` criada a partir de `origin/main` (preferencialmente em uma git worktree separada quando o Gui estiver usando o app).
- Ao concluir, envie a branch `tst-<assunto>` e abra PR com squash para a `main` depois da revisão do Gui.
- Nunca faça force push. Nunca faça commit direto na `main` ou na `producao`.
- Depois de clonar, rode `git config core.hooksPath .githooks` e confira com `git config core.hooksPath`.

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
| `engine/internal/manager/manager.go` (`samplerLoop`) | Amostra velocidades no anel de 600 posições, emite `event: snapshot` se houver inscrito `full` e `event: totals` quando a soma muda e há inscrito `totals` | 1 s durante transferência | Roda com ou sem janela aberta enquanto houver arquivos selecionados para baixar, metadados pendentes ou semeadura com conexões. Um torrent sem seleção só mantém o laço ativo quando está enviando dados. A espera com metadados e a mudança de pasta dispensam o timer. A lista de arquivos é montada apenas para `mode=full`. Após 60 s sem tráfego em semeadura, o timer para e a próxima atividade do storage acorda o laço. |
| `engine/internal/manager/manager.go` (`watchCompletion`) | Observa conclusão e avança downloads em ordem via `SubscribePieceStateChanges` | Sob demanda por peça | Downloads em ordem usam a assinatura enquanto houver peça pendente, mesmo com a janela fechada e sem SSE. Também acompanha a conclusão com inscrito em `mode=lifecycle` ou em `mode=full` sem amostrador ativo. A espera pela escolha e a mudança de pasta ficam fora da assinatura. |
| `engine/internal/manager/move.go` (`runMove`) | Move os arquivos conferidos para o destino final | Uma vez por conclusão em Incompletos ou retomada do diário | Trabalha com a janela aberta ou fechada, sem timer. O encerramento interrompe a cópia entre blocos. |
| `engine/internal/manager/manager.go` (`scheduleSaveLocked` e `scheduleFinalCounterSaveLocked`) | Grava `state.json` de forma atômica | Ações agrupadas em 300 ms e contadores em até uma gravação periódica a cada 5 min | A última gravação pendente espera o próximo prazo mesmo com o amostrador parado. A remoção confirmada e o encerramento gravam de forma síncrona. |
| `engine/internal/manager/sse.go` (`deliver`) | Entrega eventos enquanto a inscrição SSE existir | Ao chegar um evento | Guarda as transições em ordem quando o cliente demora a ler. Conserva apenas o snapshot periódico mais recente da fila. |
| `app/Sources/State/TorrentStore.swift` (`streamTask`) | Lê stream SSE `mode=full` | Reagindo a eventos do motor (reconexão em 1 s se cair) | Cancelado assim que a janela fecha (`setWindowVisible(false)`) ou quando o `EngineManager` entra em `.failed` ou `.stopped`. |
| `app/Sources/State/TorrentStore.swift` (`chartAdvanceTask`) | Avança as faixas do gráfico da linha d'água nas viradas de 10 s | A cada virada de 10 s enquanto houver amostra nos últimos 10 min | Só roda com a janela visível e amostras recentes; para assim que a última amostra expira ou a janela fecha. |
| `app/Sources/State/TorrentStore.swift` (`totalsTask`) | Lê stream SSE `mode=totals` para o selo do Dock e a velocidade da barra de menus | Só quando a soma das velocidades muda; o motor manda no máximo um por segundo, durante transferência (reconexão em 2 s se cair) | Aberto com a janela e o painel da barra fechados, enquanto o motor está de pé. Sem transferência, a conexão fica parada e nada chega. Com a janela ou o painel abertos, dá lugar ao `mode=full`. O selo só é trocado quando o texto muda. |
| `app/Sources/State/TorrentStore.swift` (`lifecycleTask`) | Lê stream SSE `mode=lifecycle` | Zero envio periódico (reconexão em 2 s se cair) | Aberto com janela fechada apenas enquanto houver download pendente para disparar notificação nativa ao concluir. Para automaticamente quando `EngineManager` entra em `.failed` ou `.stopped`, ou quando não há download pendente. |
| `app/Sources/Services/WatchFolder.swift` (`startStream`) | Recebe do FSEvents as mudanças da pasta vigiada e lista a pasta uma vez por aviso | Sob demanda, com atraso de 1 s para juntar eventos; sem timer e sem varredura periódica | Só existe com o interruptor dos Ajustes ligado. Fica ligado com a janela aberta ou fechada, porque o .torrent pode chegar a qualquer hora. Para ao desligar o interruptor e ao encerrar o app. |
| `app/Sources/Services/EngineManager.swift` (`stopSync` e `handleTermination`) | Espera saída limpa ou backoff de reinício | Passos de 50 ms até 3 s no encerramento; 1 a 4 s até 5 vezes em queda | Executados somente em encerramento pelo menu ou recuperação de falha inesperada do processo filho. |

### Alarme de regressão

As duas branches foram medidas na mesma sessão com o mesmo script e o `Correnteza Debug.app`. Os builds medidos correspondem a `7f3c249` na `main` e `ff9469f` na `tst-motor`. Cada cenário durou 180 s em um enxame local em `127.0.0.1`. O download ativo usou um arquivo de 128 MiB, com a fonte limitada a 256 KiB/s. Na semeadura, o peer manteve a conexão com keep-alive sem pedir blocos.

```sh
top -l 37 -s 5 -c d -n 2 -pid "$APP_PID" -pid "$MOTOR_PID" -stats pid,cpu,rsize,idlew
ps -o pid=,rss= -p "$APP_PID,$MOTOR_PID"
footprint -f bytes -p "$APP_PID"
```

Descarte a primeira amostra do `top`. Use a média de CPU nas 36 amostras seguintes e some o `IDLEW` em delta, dividindo o total por 180 para obter despertares por segundo. Calcule o RSS médio com o `ps` a cada 5 s. A pegada física do app é a média do campo `phys_footprint` nos segundos 10, 90 e 170. Pegada e RSS estão em MiB. Use a tabela como alarme de regressão de consumo.

| Cenário (3 min) | App main (CPU / pegada / RSS / IDLEW/s) | App tst-motor (CPU / pegada / RSS / IDLEW/s) | Motor main (CPU / RSS / IDLEW/s) | Motor tst-motor (CPU / RSS / IDLEW/s) |
|---|---:|---:|---:|---:|
| (c) Torrent ativo, janela fechada | 0,000% / 52,79 / 88,28 / 0,083 | 0,003% / 50,68 / 90,58 / 0,061 | 1,192% / 45,75 / 13,256 | 1,331% / 47,34 / 17,250 |
| (d) Torrent ativo, janela aberta | 0,800% / 60,83 / 118,13 / 1,033 | 1,000% / 53,18 / 110,13 / 0,694 | 1,094% / 49,09 / 16,544 | 1,061% / 48,94 / 14,583 |
| (e) Só semeando, conectado e sem envio, janela fechada | 0,117% / 50,60 / 30,56 / 0,194 | 0,028% / 51,42 / 41,23 / 0,139 | 0,192% / 21,50 / 2,350 | 0,206% / 18,95 / 1,911 |

## Peso de cada achado

Regra do Gui (05/12) para todos os projetos. Antes de decidir a próxima etapa, o coordenador pesa cada achado (defeito de revisão, caso de borda, pergunta de relatório, ideia de melhoria). A meta é cobrir com precisão os usos recorrentes e seguir construindo, sem ficar preso em caso raro.

- Ação imediata: o que grava dado errado, faz um texto afirmar algo falso ou quebra um uso que acontece de verdade. Segura o merge e vai para a correção.
- Trava o que vem depois: o que a próxima feature vai precisar ou piorar se ficar. Entra antes dela.
- Espera: o resto. Vai com uma linha para `docs/a-construir.md` e entra quando a tela ou a regra for mexida de novo.

Quanto mais de borda e menos crítico, mais dá para esperar e ver se o problema existe de fato. Deixar um caso sem solução só vale se isso não gera dado inconsistente, regra espalhada ou conserto mais caro depois; se gera, sobe para ação imediata. A revisão continua procurando tudo, e o peso decide o que vira trabalho agora. O coordenador diz ao Gui o porquê de cada achado em uma linha. A correção segue a lista do coordenador e traz como pergunta, no relatório, o achado que ela acha que está no grupo errado. Revisão nova depois de correção só quando a correção mexe além dos itens apontados.

## Fim de toda sessão

Termine toda sessão com um relatório curto em português contendo a tabela abaixo com endereços completos e clicáveis:

| O quê | Onde ver |
|---|---|
| Descrição do item | Endereço completo e clicável |

## .gitignore

Arquivos gerados não entram no repositório (`engine/bin/`, `app/.build/`, `app/Mare.xcodeproj/` e `app/Resources/mare-engine`).
