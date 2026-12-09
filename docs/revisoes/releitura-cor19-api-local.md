# Quinta leitura: apagar para a Lixeira e API local

Codex · GPT-6.2 Sol · High · com a Lixeira o erro de conferência vira recuperável e o rigor pode baixar de Astra, mas o fluxo do app é novo (primeira rodada) e a API local ainda protege dado que não volta da Lixeira.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A leitura não faz commit: o resultado vai como comentário no PR 15 e no PR 17.

---

Você vai reler duas correções do Maré, cliente BitTorrent nativo para macOS (app em SwiftUI e motor em Go, repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md` antes de começar. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre: se algo parecer errado, traga como pergunta.

Decisão nova (09/12, em `docs/decisoes.md`): "Apagar com os arquivos" manda para a Lixeira do macOS. O motor não apaga mais nada: com `deleteFiles=true` ele lista o que conferiu como do torrent (`trashFiles`) e as pastas que podem sair se ficarem vazias (`trashDirs`), e o app chama `FileManager.trashItem`. Com isso, conferência imperfeita é recuperável. As corridas entre conferir e mover, a autoria de arquivo homônimo e a proteção por nome e inode da hora da consulta foram para espera em `docs/a-construir.md`; não as repita.

As leituras anteriores estão nos PRs 15 e 17 (a quarta em https://github.com/guilhermebayara/correnteza/pull/15#issuecomment-7567725031 e https://github.com/guilhermebayara/correnteza/pull/17#issuecomment-7567728603).

Escopo fechado: o diff do PR 15 (`gh pr diff 15`) e o do PR 17 (`gh pr diff 17`), cada um inteiro, e o efeito dos dois juntos depois do merge na `main`. Não revise interface, layout, estilo nem o que está fora desses diffs.

## PR 15, apagar para a Lixeira

Responda cada item com "ok", "defeito" ou "dúvida", com arquivo e linha.

1. Nenhum caminho do motor apaga arquivo ou pasta (`engine/internal/manager/remove_files.go`, `manager.go`). O que sai do disco passa pelo app.
2. O app (`app/Sources/Services/FileTrasher.swift`, `TorrentStore.remove`) só manda para a Lixeira o que está em `trashFiles`; pasta de `trashDirs` sai por `rmdir` quando vazia, ou vai para a Lixeira inteira quando guarda só um `.DS_Store` comum. Diga se alguma pasta com outro conteúdo pode sair, ou se algo sai de vez em vez de ir para a Lixeira.
3. `trashDirs` nunca traz `savePath`, pasta atrás de link nem pasta que guarda arquivo que o motor manteve.
4. O DELETE confere o volume de cada arquivo antes de tirar da fila (`filesReachable`), e devolve 409 com o disco de qualquer arquivo desconectado.
5. `filesError` e o texto que o app junta dizem a verdade: storage não aberto, árvore recusada, metadados da remoção pendente ilegíveis ou de outro infohash, falha ao ler o banco de peças, arquivo que não foi para a Lixeira.
6. Os testes do app não mandam nada para a Lixeira de verdade.
7. O `SPEC.md` bate com o código, e os testes cobrem os itens 1 a 6.

## PR 17, API local do motor

8. `resolvePath` resolve o alvo de link parte a parte, e o volume vale pela grafia escrita e pela resolvida.
9. O nome do arquivo único sem nome usável é conferido com o hash que a biblioteca passa ao storage.
10. `retryableOpenError`: erro que reconectar o disco não resolve (nome longo, inválido, laço de links) dá 400; destino fora do ar ou erro de disco mantém na fila.
11. O `resume` confere de novo um storage já aberto (`ensureOpen` e `recheck`), e o link físico para arquivo de pasta protegida é recusado (`sharesProtectedInode`).
12. A conferência entre a abertura e a primeira gravação no meio de um download, e o código do erro ao retomar, estão em espera. Procure outro caminho em que o motor grave fora do destino conferido ou dentro de uma pasta do Maré.
13. O `SPEC.md` bate com o código, e os testes cobrem os itens 8 a 11.

## Formato

Dois comentários: o dos itens 1 a 7 no PR 15 (`gh pr comment 15 --body-file`) e o dos itens 8 a 13 no PR 17 (`gh pr comment 17 --body-file`). Em português, sem travessão, com a tabela "Item | Resultado | Onde". Depois da tabela, os achados na ordem do peso: ação imediata (grava ou apaga dado errado sem volta), trava o que vem depois, espera. Uma linha de porquê por achado. Termine cada comentário com a linha "Quinta leitura do Codex, GPT-6.2 Sol, esforço High".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se ela aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
