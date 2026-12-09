# Brief para o Codex: token do motor pelo stdin

Codex · GPT-6.2 Sol · High · construção já especificada, sem interface, em ponto de segredo (Medium seria pouco aqui); depois dela vale uma releitura de outra família, que o coordenador pede.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta. A sessão compila e testa no Mac, então rode quando o Gui estiver fora, e nunca com o Maré de uso aberto sendo reiniciado.

---

Pasta: `/Users/guibayara/Developer/correnteza`. Leia o `AGENTS.md` inteiro, o `SPEC.md` (opções de linha de comando e autenticação) e `docs/decisoes.md` antes de mexer. Crie uma worktree ou branch `tst-token-stdin` a partir de `origin/main`. Use `git` e `gh` pelo terminal. Nunca force push e nunca faça commit direto na `main`.

Objetivo: o token entre o app e o motor deixa de passar por `--token` na linha de comando (hoje visível pelo `ps`) e passa a chegar pelo `stdin` do motor.

Escolha já feita pelo coordenador, entre as opções do item da fila: stdin. Variável de ambiente fica de fora porque também aparece em `ps eww` para o mesmo usuário.

Especificação:

1. O motor deixa de aceitar `--token`. Ele lê a primeira linha do `stdin` (até `\n`, no máximo 256 bytes), usa como token e só então sobe o servidor. Linha vazia, longa demais ou `stdin` fechado antes da linha: sai com status diferente de zero e uma mensagem sem o token.
2. O laço de `--exit-on-stdin-eof` continua valendo e passa a ler o que vier depois dessa linha. Ele precisa seguir fechando o motor ao detectar EOF. Cuidado para a leitura bufferizada da primeira linha não engolir bytes nem esconder o EOF.
3. Em `app/Sources/Services/EngineManager.swift`, tire `"--token", token` dos argumentos e escreva o token mais `\n` no pipe do `stdin` logo depois de iniciar o processo, sem fechar o pipe. Sem log com o token. Mantenha o comportamento de reinício e de encerramento limpo.
4. Atualize o `SPEC.md` (linha de comando e seção de autenticação) e a nota em `docs/decisoes.md` e `docs/a-construir.md`: tire o item "Token do motor fora dos argumentos" da fila e acrescente uma entrada datada em `docs/decisoes.md` dizendo que o risco registrado em 04/12 foi resolvido.
5. Testes: em Go, token pelo stdin válido, linha vazia, linha longa, `stdin` fechado antes da linha, e EOF depois da linha derrubando o motor. No app, o teste de `EngineManager` confere que `--token` não está nos argumentos e que o motor sobe e responde `GET /api/v1/health` com o token certo e 401 com o errado.
6. Confira também `scripts/` (`previa.sh`, `build.sh`, `test.sh`) e qualquer lugar que chame o motor com `--token`; ajuste o que achar.

Aceite: `./scripts/test.sh` passa inteiro (Go com `-race` e os testes do app). Mostre `ps -ww -o args= -p <pid do motor>` do Debug em execução sem o token.

Entrega: PR com squash para a `main`, sem "Closes" de issue (o Linear está só em leitura). O corpo traz a tabela "O quê | Onde ver" com endereços completos (arquivo e linha no GitHub, e o comando do `ps`) e o resultado da suíte. Acrescente uma linha ao `CHANGELOG.md` apenas se houver efeito visível, e aqui não há.

Regras: faça só este escopo. Interface, layout ou texto novo na tela não é seu: se aparecer, pare e avise no relatório. Não toque no app de uso, no `state.json` dele nem nas pastas de download dele. Segredos reais nunca entram em repositório, commit, log ou relatório. Escreva em português, sem travessão, sem a construção "não é x, é y" e sem enfileirar três itens só para dar ritmo.
