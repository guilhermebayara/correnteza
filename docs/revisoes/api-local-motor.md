# Revisão: superfície da API local do motor

Codex · GPT-6.2 Sol · High · permissão e caminhos vindos do cliente, primeira rodada e lista fechada; o motor ainda não teve revisão de outra família.

Cole o texto abaixo no Codex, com a pasta `/Users/guibayara/Developer/correnteza` aberta, na `main` (`afa30da`). A revisão não faz commit. Como não há PR de código para revisar, o resultado vai como comentário no PR de documentação que traz este prompt.

---

Você vai revisar a API HTTP local do motor em Go do Maré (repositório guilhermebayara/correnteza). Leia o `AGENTS.md`, o `docs/decisoes.md` e o `SPEC.md` antes. O que está em `docs/decisoes.md` foi decidido pelo Gui e não se reabre. O token do motor passar por `--token` na linha de comando já é risco conhecido e aceito; um outro trabalho vai tirá-lo de lá, então não conte isso como achado.

Escopo fechado: `engine/internal/api/server.go`, `engine/main.go` e, em `engine/internal/manager/manager.go`, as funções que recebem texto ou caminho do cliente (adicionar magnet, adicionar arquivo `.torrent`, `PATCH /settings`, `PUT .../files`, caminhos de destino e `checkSavePath`). Nada de interface, layout, desempenho ou estilo.

Conferir um por um (resposta "ok", "defeito" ou "dúvida", com arquivo e linha):

1. O servidor escuta só em `127.0.0.1` e toda rota exige o token, inclusive `GET /api/v1/events` e qualquer rota que o `ServeMux` acrescente (por exemplo `OPTIONS` e `HEAD`).
2. Página web aberta no navegador do Gui não consegue falar com o motor: sem CORS aberto, e com `Host` e `Origin` estranhos recusados (DNS rebinding). Diga o que acontece hoje com `Host: evil.example`.
3. A comparação do token é de tempo constante e não vaza o token em log, em mensagem de erro nem em resposta.
4. Caminho de destino vindo do cliente (`savePath` ao adicionar e `defaultSavePath` nos ajustes): o que o motor aceita, o que cria no disco e o que recusa. Procure destino relativo, com `..`, em volume desconectado, dentro das pastas do próprio app e dentro de `~/Library/Application Support/Mare`.
5. Upload de `.torrent`: limite de tamanho, arquivo malformado, `info` com nomes de arquivo contendo `..`, `/` inicial ou separadores, e nomes que escapam da pasta de destino quando o torrent é baixado.
6. Magnet inválido ou gigante, e `infoHash` fora do formato (tamanho, caracteres) nas rotas com `{infoHash}`.
7. Corpo JSON sem limite de tamanho, campos desconhecidos e tipos trocados: o motor responde 4xx limpo ou entra em pânico.
8. Pânico em um handler derruba o motor inteiro? Diga onde há `recover` e onde falta.
9. O `state.json` é gravado de forma atômica com permissão restrita (`0600` ou equivalente) e a pasta de dados não fica legível por outros usuários do Mac.

Formato da resposta: um comentário no PR de documentação que traz este prompt (`gh pr comment <número> --body-file`; o Gui informa o número), em português, sem travessão, com a tabela "Item | Resultado | Onde" e depois os achados na ordem do peso: ação imediata (grava dado errado, vaza segredo ou abre acesso), trava o que vem depois, espera. Uma linha de porquê por achado. Termine com "Revisão do Codex, GPT-6.2 Sol, esforço High".

Regras: não edite código, não faça commit nem push. Decisão de interface ou de layout novo não é sua: se aparecer, pare e avise. Segredos e e-mails reais nunca entram na resposta.
