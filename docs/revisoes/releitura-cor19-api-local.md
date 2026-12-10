# Sétima leitura: só os itens corrigidos da sexta

Codex · GPT-6.2 Sol · Medium · releitura que só confirma as correções da sexta leitura, com lista fechada; a correção não mexe além dos itens.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A leitura não faz commit: o resultado vai como comentário no PR 15 e no PR 17.

---

Você vai confirmar as correções da sexta leitura de dois PRs do Maré, cliente BitTorrent nativo para macOS (repositório guilhermebayara/correnteza). Leia o `AGENTS.md` e o `docs/decisoes.md`; o que está decidido ali, e o que está em espera em `docs/a-construir.md`, não se reabre.

A sexta leitura está em https://github.com/guilhermebayara/correnteza/pull/15#issuecomment-7570980571 e https://github.com/guilhermebayara/correnteza/pull/17#issuecomment-7570983510. Escopo fechado: só os itens abaixo, nos commits `ae66e83` (PR 15) e `42eee51` (PR 17), e o efeito dos dois juntos. Não procure casos novos fora deles.

## PR 15

1. O DELETE com arquivos dá 409 e mantém a fila quando não consegue consultar o final, o `.part` ou o alvo de um link (`filesReachable`); só a ausência (`ENOENT`, `ENOTDIR`) passa.
2. A falha de leitura do banco de peças só vira aviso quando o tamanho autorizaria o arquivo (`planTrash`).
3. No app, a pasta cujo `.DS_Store` não responde ao `lstat` entra no aviso (`FileTrasher.swift`).
4. Os testes cobrem 1 a 3, e os de listagem conferem que o motor não apagou o que listou.

## PR 17

5. Ao retomar, um storage já aberto é trocado por um novo, aberto com a conferência, e o anterior fecha com seus arquivos e mapeamentos (`ensureOpen`, `reopen`). Diga se alguma gravação depois de retomar ainda pode usar o storage anterior.
6. Laço de links no destino padrão e arquivo no lugar de pasta (`ENOTDIR`) dão 400 (`prepareTorrentSavePath`, `isPermanentPathError`).
7. Os testes cobrem 5 e 6, com gravação real antes da pausa.

## Formato

Dois comentários: itens 1 a 4 no PR 15 (`gh pr comment 15 --body-file`) e 5 a 7 no PR 17 (`gh pr comment 17 --body-file`). Em português, sem travessão, com a tabela "Item | Resultado | Onde" ("ok", "defeito" ou "dúvida", com arquivo e linha). Depois, os defeitos pelo peso: ação imediata, trava o que vem depois, espera, com uma linha de porquê. Termine com "Sétima leitura do Codex, GPT-6.2 Sol, esforço Medium".

Regras: não edite arquivos, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se aparecer, pare e avise no comentário. Segredos e e-mails reais nunca entram no comentário.
