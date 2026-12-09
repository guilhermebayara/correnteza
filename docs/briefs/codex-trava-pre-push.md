# Brief para o Codex: trava de pre-push

Codex · GPT-6.2 Luna · High · mudança mecânica e pequena em shell e documentação (Sol Light serve também).

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. Não precisa de Xcode.

---

Pasta: `/Users/guibayara/Developer/correnteza`. Leia o `AGENTS.md` (seção "Branches") antes. Crie a branch `tst-trava-push` a partir de `origin/main`, com `git` e `gh` pelo terminal. Nunca force push e nunca faça commit direto na `main`.

Objetivo: um gancho `pre-push` versionado em `.githooks/pre-push` que impeça o que o `AGENTS.md` já proíbe.

Especificação:

1. Recusa qualquer push cujo destino seja `refs/heads/main`, com mensagem em português dizendo para abrir PR de uma `tst-<assunto>`.
2. Recusa qualquer push cujo destino seja `refs/heads/producao`, a não ser que a variável `MARE_PRODUCAO_OK=1` esteja definida no comando, e nesse caso só aceita se o commit enviado já estiver em `origin/main` (`git merge-base --is-ancestor`) e se o avanço for fast-forward da `producao` atual.
3. Recusa push com `--force` ou `--force-with-lease` para `main` ou `producao` (o gancho recebe as linhas `local ref, local sha, remote ref, remote sha` no stdin; um destino que não é ancestral do envio indica reescrita).
4. Qualquer outra branch passa sem custo e sem chamar a rede além do que o git já faz.
5. O script é `sh` simples, executável (`chmod +x`), com um comentário curto no topo explicando o motivo.
6. Acrescente em `AGENTS.md`, na seção "Branches", uma linha: depois de clonar, rodar `git config core.hooksPath .githooks`, e conferir com `git config core.hooksPath`. Acrescente também a linha na tabela de conferência que o `scripts/test.sh` ou `scripts/build.sh` já tenham, se houver uma, para avisar quando `core.hooksPath` não estiver ajustado (só aviso, sem falhar).
7. Tire o item "Trava de pre-push em `.githooks/`" de `docs/a-construir.md`.

Aceite: mostre no relatório a saída de testes manuais num repositório temporário (`git init --bare` como remoto): push para `tst-x` passa, push para `main` recusa, push para `producao` sem a variável recusa, com a variável e fast-forward de commit da main passa, com reescrita recusa.

Entrega: PR com squash para a `main`, sem "Closes" de issue (Linear só leitura). Corpo com a tabela "O quê | Onde ver" e endereços completos.

Regras: só este escopo. Interface ou layout novo não é seu: pare e avise. Segredos reais nunca entram. Português, sem travessão, sem "não é x, é y", sem trios para dar ritmo.
