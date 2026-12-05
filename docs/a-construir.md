# O que falta construir

Itens levantados na sessao de fundacao (COR-1) que ficaram para sessoes seguintes, com contexto suficiente para implementar sem depender desta conversa.

## 1. Testes do app e cobertura da leveza (Parte 5, pulada a pedido do Gui)

Na COR-1 a Parte 5 foi pulada a pedido do dono. Fica pendente montar a suite automatizada:

- Alvo `CorrentezaTests` em `app/project.yml` (`type: bundle.unit-test`, `platform: macOS`, ligado ao esquema `Correnteza`).
- Injetar `URLSession` em `EngineClient` (ja pronto no init) e provedores de caminho e binário em `EngineManager` para testar supervisao sem subir o binario real quando nao for preciso.
- Cobrir em `app/Tests/` a logica sem tela: montagem de chamadas e leitura de erros e eventos SSE (`snapshot` e `completed`) com `URLProtocol` dublê, subida/queda/reinicio e `stopSync()` no `EngineManager`, regra da janela fechada (`applicationShouldTerminateAfterLastWindowClosed` devolvendo `false`, `applicationWillTerminate` encerrando o motor, `TorrentStore.setWindowVisible(false)` trocando `mode=full` por `mode=lifecycle` ou encerrando o stream).
- Cobrir em `engine/internal/api/` ou `engine/internal/manager/` os casos da Parte 4: sem inscrito em `mode=full` o ticker de 1s nao roda; sem torrent ativo so ha envio em mudancas discretas de estado; salvamento de `state.json` agrupa gravacoes com debounce de 300 ms e descarrega no `Close()`; flag `--exit-on-stdin-eof` encerra o processo de forma limpa quando `stdin` fecha.
- Script `scripts/test.sh` rodando `go test ./...` em `engine/` e `xcodebuild test` para `CorrentezaTests`, com resumo curto no fim e saida completa apenas quando houver falha.

## 2. Token do motor fora dos argumentos de linha de comando

Hoje `EngineManager` passa `--token <token>` na linha de comando ao iniciar `correnteza-engine`, o que deixa o token visivel para outros processos do proprio Mac via `ps`. Em uma sessao de endurecimento, passar o token por `stdin` antes do loop de `exit-on-stdin-eof` (ou por variavel de ambiente ou arquivo temporario com permissao `0600` apagado logo apos a leitura) e ajustar `SPEC.md`.

## 3. Trava de pre-push em `.githooks/`

Criar `.githooks/pre-push` (como nos repositorios de referencia) bloqueando push direto para `main` e exigindo variavel de aprovacao explicita para avancar `producao` por fast-forward a partir de um commit ja presente em `origin/main`. Registrar no `AGENTS.md` a conferencia de `core.hooksPath`.

## 4. Marca visual no icone do Debug

O MVP ainda nao tem conjunto de icones proprio (`AppIcon` no asset catalog). Quando o app ganhar icone proprio em `app/`, criar uma variante simples para o alvo Debug (por exemplo uma faixa ou selo discreto de Debug) para diferenciar os dois icones no Dock e no Seletor de Aplicativos alem do nome `Correnteza Debug`.
