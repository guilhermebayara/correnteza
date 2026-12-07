# O que falta construir

A fila do Maré. O coordenador mantém este arquivo: uma linha por item, na ordem em que deve entrar, e tira a linha quando a tela mostra o item na `main`. Em 07/12 entraram aqui os itens que estavam em Backlog e em Todo no projeto Correnteza do Linear, que agora é só leitura; o link de cada issue fica como referência.

## Próximos trabalhos

1. **COR-18, revisão do PR 5** (COR-17, tst-mare, `d863c36`): revisão de outra família, já que a COR-17 rodou no Antigravity. Lista fechada de 10 itens na issue: etapas do ciclo, contagens e resumos, seleção com seções, fase da lua, faxina, gráfico, ícone, renome, medição e `./scripts/test.sh`. O resultado vai num comentário no PR 5, sem commit. Os itens 7 a 10 pedem o Mac pelo Remote Control. https://linear.app/gui-bayara/issue/GUI-356/cor-18-revisao-da-cor-17-mare
2. **COR-19, correção do PR 5**: junta os achados da COR-18, pesados pela regra do AGENTS.md, com as lacunas da COR-17 decididas em 06/12 (docs/decisoes.md) e o merge da `main` no PR 5, que nasceu antes do PR 6 e conflita em docs. Sem issue no Linear.

## Etapa 3: Adicionar

- Pasta ao adicionar e mover ao concluir, com "Localizar pasta" na caixa de erro (precisa de um endpoint que troque o `savePath`) e o caso de "Mostrar no Finder" sem alvo e sem pasta de destino. https://linear.app/gui-bayara/issue/GUI-299/pasta-ao-adicionar-e-mover-ao-concluir
- Arrastar e soltar, e magnet copiado. https://linear.app/gui-bayara/issue/GUI-298/arrastar-e-soltar-e-magnet-copiado
- Pasta vigiada. https://linear.app/gui-bayara/issue/GUI-306/pasta-vigiada

## Etapa 4: Fora da janela

- Velocidade no ícone do Dock. Antes, desenhar a etiqueta no projeto de chats e conferir se desenhar sobre o ícone troca o vidro Liquid Glass por uma imagem comum do app. https://linear.app/gui-bayara/issue/GUI-315/velocidade-no-icone-do-dock
- Ícone na barra de menus, com a velocidade ocultável por opção. https://linear.app/gui-bayara/issue/GUI-303/icone-na-barra-de-menus
- Aviso do macOS quando um download termina. Feito em parte: o aviso existe desde a COR-1 (`NotificationManager`, com a janela fechada pelo stream `lifecycle`); falta clicar no aviso e ver o arquivo. https://linear.app/gui-bayara/issue/GUI-296/aviso-do-macos-quando-um-download-termina
- Abrir no login. https://linear.app/gui-bayara/issue/GUI-304/abrir-no-login
- Impedir o Mac de dormir durante download. https://linear.app/gui-bayara/issue/GUI-305/impedir-o-mac-de-dormir-durante-download

## Etapa 5: Rede e detalhes

- Porta fixa com abertura automática no roteador (UPnP e NAT-PMP). A porta fixa do app de uso já está na `main` (decisão de 05/12); falta a abertura conferida e "Porta aberta no roteador" no pé da barra lateral. https://linear.app/gui-bayara/issue/GUI-300/porta-fixa-com-abertura-automatica-no-roteador
- Prender o tráfego a uma VPN. https://linear.app/gui-bayara/issue/GUI-301/prender-o-trafego-a-uma-vpn
- Ver e acrescentar trackers. https://linear.app/gui-bayara/issue/GUI-302/ver-e-acrescentar-trackers
- Detalhes do torrent. https://linear.app/gui-bayara/issue/GUI-309/detalhes-do-torrent

## Expansões, só depois do core 100%

- Busca de mídia dentro do app. https://linear.app/gui-bayara/issue/GUI-312/busca-de-midia-dentro-do-app-expansao-depois-do-core
- Baixar link direto (HTTP) e tirar o Folx do Mac. O momento e o jeito ainda são decisão do Gui. https://linear.app/gui-bayara/issue/GUI-334/correnteza-baixa-link-direto-e-substitui-o-folx

## Pendências técnicas

- Token do motor fora dos argumentos de linha de comando. Hoje `EngineManager` passa `--token <token>`, visível pelo `ps` para outros processos do próprio Mac. Passar por `stdin` antes do laço de `exit-on-stdin-eof` (ou por variável de ambiente, ou arquivo temporário `0600` apagado logo após a leitura) e ajustar o `SPEC.md`.
- Trava de pre-push em `.githooks/`: bloquear push direto para `main` e exigir aprovação explícita para avançar `producao` por fast-forward a partir de um commit já presente em `origin/main`. Registrar no `AGENTS.md` a conferência de `core.hooksPath`.
- Marca visual no ícone do Debug. O PR 5 traz o `Mare.icon`, o mesmo nos dois apps; falta uma variante discreta para o Debug no Dock e no Seletor de Aplicativos.
- Com a janela fechada, o stream SSE `lifecycle` fica aberto após a resposta da última pausa, ou com um torrent com metadados e zero bytes selecionados que o motor informa como `downloading`. Reavaliar o trabalho pendente ao aplicar a resposta e se seleção vazia merece outro status. Hoje o custo é um socket parado, sem envios periódicos (COR-13 e COR-14).
- A fila SSE acumula transições enquanto o cliente não lê. Na COR-13, 4.096 ficaram pendentes e chegaram em ordem quando a leitura voltou. Definir um teto por cliente quando houver outro consumidor além do app.
- Nas medições da COR-14, a janela do Debug reapareceu sozinha na `main` e na branch, sem passar pelo gancho de reabertura. Causa indeterminada. Investigar se ocorrer em uso real.

## Só o Gui

- Apagar `claude/painel-correnteza.md` do projeto "Gestão de projetos": o PR 6 entrou e o painel agora mora aqui. Era o item aberto da issue de limpeza, que fica velha com o Linear só para leitura. https://linear.app/gui-bayara/issue/GUI-290/limpeza-do-correnteza
