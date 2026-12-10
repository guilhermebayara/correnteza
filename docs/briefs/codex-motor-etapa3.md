# Brief para o Codex: motor da etapa 3 (escolha antes de baixar, incompletos, Localizar pasta)

Codex · GPT-6.2 Astra · High · construção grande com estado intermediário e mover arquivos entre pastas e volumes (o caso "construção grande com corrida" da tabela); depois dela o Claude revisa como outra família.

Roda no Mac, pela sessão do Claude Code na pasta `/Users/guibayara/Developer/correnteza`, de preferência com o Gui fora, e nunca reiniciando o Maré de uso.

---

Pasta: `/Users/guibayara/Developer/correnteza`. Leia o `AGENTS.md` inteiro, o `SPEC.md` e `docs/decisoes.md` (em especial "10/12/2026, Gui: conceito da etapa 3") antes de mexer. Você está na worktree da branch `tst-motor-etapa3`, criada de `origin/main`. Nunca force push e nunca commit direto na `main`.

Objetivo: o motor passa a sustentar a etapa 3 do app. Esta tarefa é só do motor (`engine/`) e do `SPEC.md`. O app vem depois, em outra tarefa, e usa o contrato que você escrever no `SPEC.md`.

1. Escolha antes de baixar.
   - `POST /api/v1/torrents/magnet` e `POST /api/v1/torrents/file` aceitam `awaitSelection` (bool, padrão `false`, para não mudar quem já chama).
   - Com `awaitSelection: true`, quando os metadados existem (já na entrada, no caso do `.torrent`, ou quando chegam, no caso do magnet), nenhum arquivo fica selecionado, nada baixa e nenhum arquivo é criado no disco. O torrent aparece com `status: "awaiting_selection"` e o campo novo `awaitingSelection: true`. Antes dos metadados, o status continua `"metadata"`, com `awaitingSelection: true`.
   - O primeiro `PUT /api/v1/torrents/{infoHash}/files` com pelo menos um arquivo selecionado tira a espera, grava e começa a baixar (respeitando `paused`). Um PUT sem nenhum selecionado mantém a espera.
   - `awaitingSelection` persiste em `state.json` e sobrevive a reinício. O torrent em espera continua semeando nada e não conta como download pendente para o stream `lifecycle`.
   - Atualize o amostrador e o `watchCompletion` para o novo status sem acordar laço à toa (seção "Leveza" do `AGENTS.md`, com o comentário `// Roda sozinho:` onde couber).

2. Pasta de incompletos e mover ao concluir.
   - `GET` e `PATCH /api/v1/settings` ganham `incompletePath` (string) e `useIncompletePath` (bool). Padrão: ligado, em `<pasta pessoal>/Downloads/Maré incompletos`. As mesmas regras de `defaultSavePath` valem para `incompletePath` (identidade no disco, volume desconectado, pastas protegidas do motor e do app, nome inválido).
   - Um torrent que entra com a opção ligada guarda `savePath` (o destino final, escolhido na folha) e baixa em `downloadPath` (campo novo no `Torrent` e no `state.json`), uma subpasta própria dentro de `incompletePath` para não misturar torrents de nomes iguais. Com a opção desligada, `downloadPath` fica vazio e tudo vai direto para `savePath`. Mudar a opção vale para os próximos torrents.
   - Quando todos os arquivos selecionados terminam e passam pelo hash, o motor fecha o armazenamento do torrent, move os arquivos para `savePath` e reabre o armazenamento lá, sem baixar de novo. No mesmo volume, `rename`. Em volume diferente, cópia conferida pelo tamanho e só depois a remoção da origem; se a cópia falhar, nada da origem sai e o torrent fica com `error` (`disk_full`, `volume_offline`, `missing_folder` ou `other`), com o texto em português. Arquivo com o mesmo nome no destino: não sobrescreve; o torrent fica em erro `other` dizendo qual arquivo já existe.
   - Durante a mudança, o status é `"moving"` e a semeadura espera. Encerrar o motor no meio deixa um estado que ele retoma na próxima abertura, sem perder arquivo e sem deixar arquivo pela metade no destino.
   - Depois de movido, `downloadPath` fica vazio. Se a pessoa selecionar mais arquivos depois disso, eles baixam direto em `savePath`.
   - O que vale de proteção para o destino hoje (links, `.part`, inodes com mais de um link, pastas protegidas, a lista de "Apagar com os arquivos") vale para `downloadPath` e para o destino da mudança. O apagar com arquivos de um torrent ainda em `downloadPath` lista os arquivos de lá.

3. Localizar pasta.
   - `PUT /api/v1/torrents/{infoHash}/location` com `{ "savePath": "..." }`. Aceito só quando o torrent está em erro `missing_folder` ou `volume_offline`; fora disso, `409 conflict`.
   - O motor confere a pasta nova com as regras de `savePath`, troca o caminho (o de `downloadPath` se o torrent ainda baixava em incompletos, senão o `savePath`), reabre o armazenamento lá, verifica as peças e retoma. Responde com o torrent atualizado.
   - Para o painel do Finder abrir no lugar certo, o `Torrent` ganha `lastKnownPath`: a pasta onde os arquivos deveriam estar agora (o `downloadPath` ou o `savePath`).

4. `SPEC.md`: documente os campos, status e rotas novos, os erros e o formato no `state.json`. Atualize a tabela de laços do `AGENTS.md` se algum laço mudar.

Testes (Go, com `-race`): espera com magnet e com `.torrent`, PUT vazio e PUT com seleção, espera depois de reiniciar; mover no mesmo volume e entre pastas de volumes diferentes quando der para simular (pasta em disco de imagem montado, se o teste rodar no Mac, com `t.Skip` documentado fora dele), conflito de nome no destino, falta de espaço simulada, encerrar no meio da mudança e reabrir; `location` fora de erro (409), pasta inválida (400) e pasta certa retomando. Os testes que já existem continuam passando.

Aceite: `./scripts/test.sh` passa inteiro. Se o app quebrar por causa dos status novos, faça só o mínimo para compilar e passar (por exemplo tratar `awaiting_selection` e `moving` como Chegando) e diga no relatório; a interface nova é da tarefa do app.

Entrega: commits em português na branch `tst-motor-etapa3`. A sessão que te chamou faz push e PR. No fim, escreva o relatório com a tabela "O quê | Onde ver" (arquivo e linha) e qualquer escolha que você teve de fazer sem o brief dizer.

Regras: só este escopo. Interface, layout ou texto novo na tela não é seu: se aparecer, pare e avise no relatório. Sem cópia, remendo ou `replace` de dependência. Não toque no app de uso, no `state.json` dele nem nas pastas de download dele. Segredos reais nunca entram em repositório, commit, log ou relatório. Escreva em português, sem travessão, sem a construção "não é x, é y" e sem enfileirar três itens só para dar ritmo.
