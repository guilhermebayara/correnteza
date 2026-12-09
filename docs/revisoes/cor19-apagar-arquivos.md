# Revisão: apagar com os arquivos (COR-19)

Codex · GPT-6.2 Sol · High · apagar arquivo do disco é dado pessoal, e este código nunca passou por outra família (a COR-18 revisou o PR 5, a COR-19 escreveu o trecho novo).

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A revisão não faz commit: o resultado vai como comentário no PR 10.

---

Você vai revisar um trecho do Maré, cliente BitTorrent nativo para macOS (app em SwiftUI e motor em Go, repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md` antes de começar. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre: se algo parecer errado, traga como pergunta.

Escopo fechado: o diff do PR 10 (`gh pr diff 10`, merge `e7b4189`, comparado com `967a560`), só nos arquivos `engine/internal/manager/manager.go` (funções `Remove`, `filesReachable`, `safeDeleteTorrentData`), `engine/internal/api/server.go`, `engine/internal/manager/remove_files_test.go` e a parte de apagar em `SPEC.md`. Não revise interface, layout, estilo nem nada fora desse diff.

O que deve ser verdade, a conferir um por um (responda cada item com "ok", "defeito" ou "dúvida", com arquivo e linha):

1. Com `deleteFiles=true` e disco desconectado ou pasta ilegível, a chamada devolve 409 `files_unreachable` e o torrent continua na fila e no `state.json`.
2. Pasta de destino inexistente num disco presente passa, e nada é apagado.
3. `Remove` solta o `m.mu` para conferir o disco e o retoma. Procure corrida: outro `Remove`, `Add`, pausa ou o laço de salvamento entre o `Unlock` e o `Lock`, entrada duplicada em `pendingRemovals`, torrent removido duas vezes, resposta errada de `ErrNotFound`.
4. `safeDeleteTorrentData` nunca apaga fora de `savePath`. Tente `name` com `..`, separadores, nome vazio, nome com caracteres Unicode que normalizam diferente (NFD e NFC no APFS), `savePath` com barra no fim, `savePath` raso como `/` ou o diretório pessoal, e links simbólicos em qualquer componente do caminho (`os.RemoveAll` segue o link do pai, não o do último componente).
5. O `.part` e o nome com `name+".part"` não podem acertar outro item que o usuário tem na mesma pasta.
6. Quando o torrent saiu da lista mas a remoção dos arquivos falhou, a resposta traz `filesError` e `deletedFiles` coerente; o usuário nunca vê "apagado" sem ter apagado, nem o contrário.
7. O que o `SPEC.md` diz sobre apagar bate com o que o código faz.
8. Os testes em `remove_files_test.go` cobrem os itens 1, 2 e 6. Diga qual caso de risco ficou sem teste.

Formato da resposta: um comentário no PR 10 (`gh pr comment 10 --body-file`), em português, sem travessão, com a tabela "Item | Resultado | Onde". Depois da tabela, os achados na ordem do peso: ação imediata (grava ou apaga dado errado), trava o que vem depois, espera. Uma linha de porquê por achado. Termine o comentário com a linha "Revisão do Codex, GPT-6.2 Sol, esforço High".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se ela aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
