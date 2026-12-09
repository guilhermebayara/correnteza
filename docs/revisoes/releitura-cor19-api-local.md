# Quarta leitura: correções da COR-19 e da API local

Codex · GPT-6.2 Astra · High · a regra de apagar mudou de abordagem nesta rodada e o assunto continua sendo apagar dado do disco e estado entre conferência e uso; uma releitura só de confirmação (Sol Medium) não pegaria o que a regra nova abre.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A leitura não faz commit: o resultado vai como comentário no PR 15 e no PR 17.

---

Você vai reler duas correções do Maré, cliente BitTorrent nativo para macOS (app em SwiftUI e motor em Go, repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md` antes de começar. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre: se algo parecer errado, traga como pergunta.

As duas correções já passaram por três rodadas do Codex. As terceiras estão em https://github.com/guilhermebayara/correnteza/pull/15#issuecomment-7566710624 e https://github.com/guilhermebayara/correnteza/pull/17#issuecomment-7566714468, com as anteriores linkadas nos mesmos PRs. Os achados que o coordenador pôs em espera estão nas respostas do PR e em `docs/a-construir.md`; não os repita.

Mudou a abordagem do PR 15. Apagar com arquivos agora parte só do que o próprio motor abriu e conferiu nesta execução: sem o storage do torrent aberto desde que o motor subiu, nada sai; com ele aberto, o arquivo final sai só com o tamanho exato e todas as peças concluídas no banco de peças do motor, o `.part` só com tamanho até o do arquivo e ao menos uma peça concluída, e o arquivo vazio só vazio. A regra antiga (caminho e tamanho exatos contam como do torrent) caiu.

Escopo fechado: o diff do PR 15 (`gh pr diff 15`) e o do PR 17 (`gh pr diff 17`), cada um inteiro, e o efeito dos dois juntos depois do merge na `main`. Não revise interface, layout, estilo nem o que está fora desses diffs.

## PR 15, apagar com arquivos

Responda cada item com "ok", "defeito" ou "dúvida", com arquivo e linha.

1. A regra nova em `deleteTorrentData` (`engine/internal/manager/remove_files.go`) e em `Remove` (`manager.go`): o banco de peças (`pieceCompletion.Get`) só marca concluída a peça que a anacrolix v1.64.0 conferiu pelo hash, ou a do arquivo final que já estava no disco com o tamanho exato ao abrir (`setCompletionFromPartFiles` em `storage/file-torrent.go`). Diga se existe outro caminho em que uma peça aparece concluída sem o motor ter gravado ou conferido aquele arquivo, e se o banco pode guardar peça de uma execução anterior que não vale para o arquivo de agora.
2. `opened`: o storage aberto nesta execução (`wasOpened`, e `removalOpened` para a remoção pendente). Item restaurado ou magnet com metadados tardios cuja abertura foi recusada não perde nada.
3. Nenhum arquivo de outro item da fila sai, inclusive de remoção pendente e de `.part` criado depois da consulta (`collectClaims`: nome sem caixa e em NFC, mais dispositivo e inode).
4. Nenhum link dentro da árvore do torrent é seguido, e a limpeza de pastas vazias e do `.DS_Store` respeita o que o primeiro passe manteve.
5. `deletedFiles` e `filesError` dizem a verdade: falha parcial, arquivo que some, cache ilegível da remoção pendente, storage não aberto.
6. A troca do arquivo final por outro do mesmo tamanho entre a conferência e a exclusão está em espera (`docs/a-construir.md`). Procure outra corrida.
7. O `SPEC.md` bate com o código, e os testes novos cobrem os itens 1 a 5.

## PR 17, API local do motor

8. Pastas reconhecidas pela identidade (`pathGuard` em `destinos.go`): raiz dos volumes e pastas protegidas por dispositivo e inode, cobrindo link, maiúsculas e o firmlink `/System/Volumes/Data`. `isMountPoint` vale quando a raiz configurada é a mesma pasta que `/Volumes`.
9. A abertura confere volume e proteção em cada arquivo e no `.part` dele (`precheck` em `storageFor`), com `resolvePath` seguindo também link quebrado.
10. A causa da falha de abertura decide (`retryableOpenError`): destino fora do ar ou erro de disco mantém a inclusão na fila; pasta protegida e recusa de caminho dão 400 e soltam o torrent. Diga se algum erro da biblioteca cai do lado errado.
11. Abertura recusada de item restaurado ou de magnet tardio aparece como erro do item (`onMetadataReadyLocked`), e o `resume` não limpa a recusa enquanto ela vale.
12. Permissões e o log da falha ao restringir o `state.json`.
13. O disco que sai depois da conferência e antes de a biblioteca criar os arquivos vazios, e a sintaxe completa do `Host`, estão em espera. Procure outro caminho em que o motor grave fora do destino conferido.
14. O `SPEC.md` bate com o código, e os testes novos cobrem os itens 8 a 12.

## Formato

Dois comentários: o dos itens 1 a 7 no PR 15 (`gh pr comment 15 --body-file`) e o dos itens 8 a 14 no PR 17 (`gh pr comment 17 --body-file`). Em português, sem travessão, com a tabela "Item | Resultado | Onde". Depois da tabela, os achados na ordem do peso: ação imediata (grava ou apaga dado errado), trava o que vem depois, espera. Uma linha de porquê por achado. Termine cada comentário com a linha "Quarta leitura do Codex, GPT-6.2 Astra, esforço High".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se ela aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
