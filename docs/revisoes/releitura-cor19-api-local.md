# Terceira leitura: correções da COR-19 e da API local

Codex · GPT-6.2 Astra · High · a segunda rodada (Sol Medium) ainda achou exclusão de arquivo alheio, e a regra pede outro olhar para achar o que as rodadas anteriores não acharam; o assunto é apagar do disco e corrida entre conferência e uso.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A leitura não faz commit: o resultado vai como comentário no PR 15 e no PR 17.

---

Você vai reler duas correções do Maré, cliente BitTorrent nativo para macOS (app em SwiftUI e motor em Go, repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md` antes de começar. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre: se algo parecer errado, traga como pergunta.

As duas correções já passaram por duas rodadas do Codex. Leia as quatro antes: COR-19 no PR 10 (https://github.com/guilhermebayara/correnteza/pull/10#issuecomment-7565464471) e releitura no PR 15 (https://github.com/guilhermebayara/correnteza/pull/15#issuecomment-7566109543); API local no PR 14 (https://github.com/guilhermebayara/correnteza/pull/14#issuecomment-7565460963) e releitura no PR 17 (https://github.com/guilhermebayara/correnteza/pull/17#issuecomment-7566114237). Os achados que o coordenador pôs em espera estão nas respostas do PR e em `docs/a-construir.md`; não os repita. O foco é o que as rodadas anteriores não acharam.

Escopo fechado: o diff do PR 15 (`gh pr diff 15`) e o diff do PR 17 (`gh pr diff 17`), cada um inteiro, e o efeito dos dois juntos depois do merge na `main` (a função `checkVolumePath` do PR 17 é usada pela exclusão do PR 15). Não revise interface, layout, estilo nem o que está fora desses diffs. Os achados que as revisões puseram em espera e que viraram linha em `docs/a-construir.md` ficam fora.

## PR 15, apagar com arquivos

Responda cada item com "ok", "defeito" ou "dúvida", com arquivo e linha.

1. `deleteTorrentData` (`engine/internal/manager/remove_files.go`) só apaga caminhos que o storage da anacrolix v1.64.0 usaria para este torrent (`storage/file-client.go`, `NewFileOpts` e `OpenTorrent`), na versão final e com `.part`, e não apaga nada de uma árvore que o storage recusaria (`checkPathClaims` contra `checkTorrentFilePaths`, inclusive arquivos de preenchimento).
2. Nenhum arquivo fora da lista do torrent sai: pasta pessoal homônima do `.part`, arquivo pessoal com outro tamanho, arquivo que outro item da fila usa direto ou por link (dispositivo e inode do link e do alvo). Arquivo no caminho exato e com o tamanho exato conta como do torrent, por decisão do coordenador: não reporte isso de novo.
3. Nenhum link dentro da árvore do torrent é seguido. O `savePath` em si continua sendo seguido, de propósito, porque a pasta de downloads pode ser um link para outro disco. A troca de uma pasta por link entre a conferência e a exclusão está em espera; procure outra corrida.
4. A remoção de pastas vazias, que aceita apagar um `.DS_Store` sozinho quando é arquivo comum e de nenhum outro item, nunca leva pasta com outro conteúdo nem o próprio `savePath`.
5. `filesReachable` recusa pasta sem leitura, link quebrado no caminho e volume desconectado (também por alias, maiúsculas ou pasta sem disco montado, depois do merge com o PR 17), sempre antes de tirar da fila e do `state.json`.
6. `deletedFiles` e `filesError` dizem a verdade após falha parcial e quando o arquivo some entre a consulta e a exclusão.
7. O `SPEC.md` bate com o código, e os testes novos cobrem os itens 1 a 6.

## PR 17, API local do motor

8. Permissões: pasta de dados e `torrents/` em `0700`, `state.json` e cache em `0600`, também quando já existiam com permissão ampla ou quando sobrou um `.tmp`. Diga se algum arquivo que o motor cria na pasta de dados escapa disso.
9. Com volume desconectado, nem o PATCH nem a inclusão nem a abertura do armazenamento criam pasta ou arquivo sob `/Volumes`, também por alias, outra grafia de maiúsculas ou pasta que sobrou no ponto de montagem (`isMountPoint` só vale com a raiz `/Volumes`). O `resume` volta a abrir quando o disco reaparece.
10. Nenhum arquivo de torrent cai na pasta de dados nem no pacote `.app`: o destino é recusado no PATCH e nas inclusões, e o caminho de cada arquivo é conferido na abertura do storage, inclusive para magnet cujos metadados chegam depois.
11. O PUT de arquivos sem `index`, ou com `null`, dá 400 sem mudar nada.
12. Nenhum magnet ou `.torrent` chega a um pânico na biblioteca. `usableInfoHashes` deve repetir a condição de `eachShortInfohash` em `torrent.go`; procure outro pânico em `AddTorrentSpec` ou `AddTorrentOpt` alcançável pela API.
13. A inclusão de `.torrent` recusado pelo storage devolve 400, não deixa o torrent no cliente nem no `state.json`, e o destino que sai do ar entre a conferência e a abertura mantém a inclusão na fila com erro.
14. A checagem de `Host` e da presença de `Origin` (mesmo vazio) acontece antes do token, aceita o que o app manda (`URLSession` para `127.0.0.1` com porta) e recusa o resto.
15. O `SPEC.md` bate com o código, e os testes novos cobrem os itens 8 a 14.

## Formato

Dois comentários: o dos itens 1 a 7 no PR 15 (`gh pr comment 15 --body-file`) e o dos itens 8 a 15 no PR 17 (`gh pr comment 17 --body-file`). Em português, sem travessão, com a tabela "Item | Resultado | Onde". Depois da tabela, os achados na ordem do peso: ação imediata (grava ou apaga dado errado), trava o que vem depois, espera. Uma linha de porquê por achado. Termine cada comentário com a linha "Terceira leitura do Codex, GPT-6.2 Astra, esforço High".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se ela aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
