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

## 6. Montar o ícone Nácar no Icon Composer (trabalho no Mac)

Decisão de 07/12/2026 em docs/decisoes.md. Montar `Mare.icon` com as camadas de `app/Resources/icone-nacar/`: `mare-nacar-1_agua.svg` (água, cobalto) e `mare-nacar-2_lua.svg` (lua, nácar), em um grupo só, modo Combined, sem translucidez, com fundo em gradiente linear de #12161E a #05070A. Depois conferir os modos escuro, claro, tingido e transparente e ajustar o que sumir ou perder o brilho. Exige o Mac (Remote Control, de preferência à noite) e depende do PR 5, que traz `app/Resources/Mare.icon`; as camadas novas entram em `Mare.icon/Assets` no lugar de `agua.svg` e `lua.svg`.

## Pendências das revisões COR-13 e COR-14

- Com a janela fechada, o stream SSE `lifecycle` fica aberto após a resposta da última pausa ou com um torrent com metadados e zero bytes selecionados que o motor informa como `downloading`. Reavaliar o trabalho pendente ao aplicar a resposta e se seleção vazia merece outro status. Hoje o custo é um socket parado, sem envios periódicos.
- A fila SSE acumula transições enquanto o cliente não lê, desde antes do PR 3. Na COR-13, 4.096 ficaram pendentes e chegaram em ordem quando a leitura voltou. Definir um teto por cliente quando houver outro consumidor além do app.
- Se “Mostrar no Finder” ficar sem alvo e sem pasta de destino, tratar o caso junto com “Localizar pasta” na sessão que vai definir a escolha da pasta ao adicionar um torrent (GUI-299).
- Nas medições da COR-14, a janela do Debug reapareceu sozinha tanto na main quanto na branch. O macOS registrou a ativação sem passar pelo gancho de reabertura. A causa ficou indeterminada. Investigar se ocorrer em uso real.

## 7. Velocidade no ícone do Dock (GUI-315)

Antes de construir a velocidade no ícone do Dock (issue 315 do Linear), conferir se desenhar sobre o ícone substitui o vidro Liquid Glass por uma imagem comum do app.

## Em espera: eventos de uso do Maré para o Analise

Esperando o cliente Swift comum do Analise, construído pelo coordenador do Analise (brief no PR 14 do repositório analise). Quando ele existir, listar com o Gui os eventos que o Maré deve mandar, só nomes de tela e de ação, e ligar o cliente. Até lá, nada de telemetria própria (docs/decisoes.md, 07/12/2026).

## Em espera: paleta da interface e o ícone Nácar

Decidir se o luar (#EADCBC) e o azul (#86A8F5) da interface passam a acompanhar o nácar e o cobalto do ícone. Por decisão do Gui em 07/12/2026, ficam como estão até ele ver o ícone montado no app (item 6). Só então reabrir.

## Pendências da revisão COR-18

- Com busca ativa, a faxina abre com todos os devolvidos marcados, inclusive os escondidos pela busca. Esperando o Gui escolher entre listar só os visíveis na busca ou manter todos.
- Sem nenhum arquivo selecionado, a linha de Chegando diz "0% de 0 B". Falta o texto do conceito para esse caso; sem dado errado.
