# Sexta leitura: apagar para a Lixeira e API local

Codex · GPT-6.2 Sol · High · a quinta achou gravação fora do destino ao retomar, que não volta da Lixeira, e a correção traz regra nova de recusa (link físico, sair do destino), então ainda pede o rigor da primeira rodada.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A leitura não faz commit: o resultado vai como comentário no PR 15 e no PR 17.

---

Você vai reler duas correções do Maré, cliente BitTorrent nativo para macOS (app em SwiftUI e motor em Go, repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md` antes de começar. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre: se algo parecer errado, traga como pergunta.

Decisão (09/12, em `docs/decisoes.md`): "Apagar com os arquivos" manda para a Lixeira do macOS. O motor não apaga nada: com `deleteFiles=true` ele lista o que conferiu como do torrent (`trashFiles`) e as pastas que podem sair se ficarem vazias (`trashDirs`), e o app chama `FileManager.trashItem`. O que está em espera em `docs/a-construir.md` (corridas entre conferir e mover, autoria de arquivo homônimo, proteção por nome e inode da hora da consulta, pasta preservada por grafia exata e `.DS_Store` de outro item) não se repete.

A quinta leitura está em https://github.com/guilhermebayara/correnteza/pull/15#issuecomment-7569795275 e https://github.com/guilhermebayara/correnteza/pull/17#issuecomment-7569795725. Confira primeiro se cada defeito dela foi corrigido.

Escopo fechado: o diff do PR 15 (`gh pr diff 15`) e o do PR 17 (`gh pr diff 17`), cada um inteiro, e o efeito dos dois juntos depois do merge na `main` (só `docs/a-construir.md` conflita; as duas partes ficam). Não revise interface, layout, estilo nem o que está fora desses diffs.

## PR 15, apagar para a Lixeira

Responda cada item com "ok", "defeito" ou "dúvida", com arquivo e linha.

1. Nenhum caminho do motor apaga arquivo ou pasta baixada. O que sai do disco passa pelo app.
2. O DELETE com arquivos confere, antes de tirar da fila, o volume do final e do `.part` de cada arquivo e o alvo de cada um que for link (`filesReachable`), e devolve 409 com a fila intacta. Junto com o PR 17, diga se sobra caminho em que um disco que saiu passa.
3. O app (`FileTrasher.swift`) só pula sem aviso o arquivo que já sumiu (`lstat` com `ENOENT`). Falta de permissão ou outro erro de consulta entra no aviso, e a pasta com só `.DS_Store` que não foi para a Lixeira também. `TorrentStore.remove` junta o aviso do motor e o do app.
4. A falha de leitura do banco de peças só vira aviso quando segura o arquivo daquela peça.
5. O cache da remoção pendente vale pelo hash v1 ou pelo v2 truncado (`cachedInfo`).
6. Os testes do app não mandam nada para a Lixeira de verdade.
7. O `SPEC.md` bate com o código, e os testes cobrem os itens 2 a 5.

## PR 17, API local do motor

8. Na inclusão e ao retomar um storage já aberto (`precheck`, `recheck`), cada caminho e seu `.part` são recusados quando caem em pasta protegida, saem do destino por link ou são arquivo com mais de um link físico (`sharedInode`). Diga se ainda há caminho em que o motor grava fora do destino conferido ou dentro de uma pasta do Maré.
9. `retryableOpenError` e `prepareTorrentSavePath`: erro que reconectar o disco não resolve (nome longo, inválido, laço de links, as recusas do item 8) dá 400 na inclusão; destino fora do ar ou erro de disco mantém na fila.
10. Recusar todo arquivo com mais de um link físico no destino é mudança de comportamento. Diga se ela quebra algum uso que o `SPEC.md` promete.
11. O `SPEC.md` bate com o código, e os testes cobrem os itens 8 e 9.

## Formato

Dois comentários: o dos itens 1 a 7 no PR 15 (`gh pr comment 15 --body-file`) e o dos itens 8 a 11 no PR 17 (`gh pr comment 17 --body-file`). Em português, sem travessão, com a tabela "Item | Resultado | Onde". Depois da tabela, os achados na ordem do peso: ação imediata (grava ou apaga dado errado sem volta), trava o que vem depois, espera. Uma linha de porquê por achado. Termine cada comentário com a linha "Sexta leitura do Codex, GPT-6.2 Sol, esforço High".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se ela aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
