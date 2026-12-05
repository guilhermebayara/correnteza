# O que falta construir

Itens levantados na sessão de fundação (COR-1) que ficaram para sessões seguintes, com contexto suficiente para implementar sem depender desta conversa.

## 1. Token do motor fora dos argumentos de linha de comando

Hoje `EngineManager` passa `--token <token>` na linha de comando ao iniciar `correnteza-engine`, o que deixa o token visível para outros processos do próprio Mac via `ps`. Em uma sessão de endurecimento, passar o token por `stdin` antes do loop de `exit-on-stdin-eof` (ou por variável de ambiente ou arquivo temporário com permissão `0600` apagado logo após a leitura) e ajustar `SPEC.md`.

## 2. Trava de pre-push em `.githooks/`

Criar `.githooks/pre-push` (como nos repositórios de referência) bloqueando push direto para `main` e exigindo variável de aprovação explícita para avançar `producao` por fast-forward a partir de um commit já presente em `origin/main`. Registrar no `AGENTS.md` a conferência de `core.hooksPath`.

## 3. Marca visual no ícone do Debug

O MVP ainda não tem conjunto de ícones próprio (`AppIcon` no asset catalog). Quando o app ganhar ícone próprio em `app/`, criar uma variante simples para o alvo Debug (por exemplo uma faixa discreta de Debug) para diferenciar os dois ícones no Dock e no Seletor de Aplicativos além do nome `Correnteza Debug`.

## 4. Localizar pasta na caixa de erro (GUI-299)

Adicionar “Localizar pasta” à caixa de erro. A ação precisa de um endpoint para trocar o `savePath` do torrent.

## 5. Porta aberta no rodapé da barra lateral (GUI-300)

Mostrar “Porta aberta no roteador” no pé da barra lateral quando a sessão de rede disponibilizar essa informação.
