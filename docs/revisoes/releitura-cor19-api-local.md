# Releitura: correções das revisões da COR-19 e da API local

Codex · GPT-6.2 Sol · Medium · releitura de lista fechada sobre achados que a mesma família já apontou e que foram corrigidos; o risco novo é a correção ter deixado brecha, sem decisão solta.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A releitura não faz commit: o resultado vai como comentário no PR 15 e no PR 17.

---

Você vai reler duas correções do Maré, cliente BitTorrent nativo para macOS (app em SwiftUI e motor em Go, repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md` antes de começar. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre: se algo parecer errado, traga como pergunta.

As duas correções respondem às revisões que você fez: a da COR-19 no PR 10 (https://github.com/guilhermebayara/correnteza/pull/10#issuecomment-7565464471) e a da API local no PR 14 (https://github.com/guilhermebayara/correnteza/pull/14#issuecomment-7565460963). Leia as duas antes.

Escopo fechado: o diff do PR 15 (`gh pr diff 15`) e o diff do PR 17 (`gh pr diff 17`). Não revise interface, layout, estilo nem o que está fora desses diffs. Os achados que as revisões puseram em espera e que viraram linha em `docs/a-construir.md` ficam fora.

## PR 15, apagar com arquivos

Responda cada item com "ok", "defeito" ou "dúvida", com arquivo e linha.

1. `deleteTorrentData` (`engine/internal/manager/remove_files.go`) só apaga caminhos que o storage da anacrolix v1.64.0 usaria para este torrent (`storage/file-client.go`, `NewFileOpts` e `OpenTorrent`), na versão final e com `.part`. Confira o nome `-` (`metainfo.NoName`), o arquivo único sem nome e o torrent de várias partes.
2. Nenhum arquivo fora da lista do torrent sai: pasta pessoal homônima do `.part`, arquivo pessoal com o nome final e outro tamanho, arquivo que outro item da fila usa (comparação por dispositivo e inode, inclusive com nomes NFC e NFD no APFS).
3. Nenhum link dentro da árvore do torrent é seguido. O `savePath` em si continua sendo seguido, de propósito, porque a pasta de downloads pode ser um link para outro disco; diga se isso deixa algum caminho de exclusão fora da lista do torrent.
4. A remoção de pastas vazias, que aceita apagar um `.DS_Store` sozinho, nunca leva pasta com outro conteúdo nem o próprio `savePath`.
5. `filesReachable` recusa pasta sem leitura e confere o volume de novo quando a pasta parece ausente, sempre antes de tirar da fila e do `state.json`.
6. `deletedFiles` e `filesError` dizem a verdade após falha parcial e quando o arquivo some entre a consulta e a exclusão.
7. O `SPEC.md` bate com o código, e os testes novos cobrem os itens 1 a 6.

## PR 17, API local do motor

8. Permissões: pasta de dados e `torrents/` em `0700`, `state.json` e cache em `0600`, também quando já existiam com permissão ampla ou quando sobrou um `.tmp`. Diga se algum arquivo que o motor cria na pasta de dados escapa disso.
9. Com volume desconectado, nem o PATCH nem a inclusão nem a abertura do armazenamento criam pasta ou arquivo sob `/Volumes`. O `resume` volta a abrir quando o disco reaparece.
10. A pasta de dados e o pacote `.app` são recusados como destino, inclusive por link, maiúsculas diferentes e caminho relativo, no PATCH e nas duas inclusões.
11. O PUT de arquivos sem `index`, ou com `null`, dá 400 sem mudar nada.
12. Nenhum magnet que passe pelo parser chega a um pânico na inclusão. Procure outra combinação de `btih` e `btmh` além das testadas.
13. A inclusão de `.torrent` recusado pelo storage devolve 400, não deixa o torrent no cliente nem no `state.json`, e não muda o caso de destino ausente, que segue entrando na fila com erro.
14. A checagem de `Host` e `Origin` acontece antes do token, aceita o que o app manda (`URLSession` para `127.0.0.1` com porta) e recusa o resto.
15. O `SPEC.md` bate com o código, e os testes novos cobrem os itens 8 a 14.

## Formato

Dois comentários: o dos itens 1 a 7 no PR 15 (`gh pr comment 15 --body-file`) e o dos itens 8 a 15 no PR 17 (`gh pr comment 17 --body-file`). Em português, sem travessão, com a tabela "Item | Resultado | Onde". Depois da tabela, os achados na ordem do peso: ação imediata (grava ou apaga dado errado), trava o que vem depois, espera. Uma linha de porquê por achado. Termine cada comentário com a linha "Releitura do Codex, GPT-6.2 Sol, esforço Medium".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se ela aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
