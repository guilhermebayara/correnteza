# O que falta construir

A fila do Maré. O coordenador mantém este arquivo: uma linha por item, na ordem em que deve entrar, e tira a linha quando a tela mostra o item na `main`. Em 07/12 entraram aqui os itens que estavam em Backlog e em Todo no projeto Correnteza do Linear, que agora é só leitura; o link de cada issue fica como referência.

## Próximos trabalhos

1. **Ícone Nácar no Icon Composer**, abaixo em "Montar o ícone Nácar"; exige o Mac.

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

## Montar o ícone Nácar no Icon Composer (trabalho no Mac)

Decisão de 07/12 em docs/decisoes.md. Montar `Mare.icon` com as camadas de `app/Resources/icone-nacar/`: `mare-nacar-1_agua.svg` (água, cobalto) e `mare-nacar-2_lua.svg` (lua, nácar), em um grupo só, modo Combined, sem translucidez, com fundo em gradiente linear de #12161E a #05070A. Depois conferir os modos escuro, claro, tingido e transparente e ajustar o que sumir ou perder o brilho. As camadas novas entram em `Mare.icon/Assets` no lugar de `agua.svg` e `lua.svg`. Exige o Mac (Remote Control, de preferência à noite).

## Em espera

- Eventos de uso do Maré para o Analise: esperando o cliente Swift comum do Analise (brief no PR 14 do repositório analise). Quando existir, listar com o Gui os eventos, só nomes de tela e de ação, e ligar o cliente. Até lá, nada de telemetria própria (docs/decisoes.md, 07/12).
- Paleta da interface e o ícone Nácar: decidir se o luar (#EADCBC) e o azul (#86A8F5) passam a acompanhar o nácar e o cobalto. Ficam como estão até o Gui ver o ícone montado no app.

## Pendências técnicas

- Sem nenhum arquivo selecionado, a linha de Chegando diz "0% de 0 B". Falta o texto do conceito para esse caso; sem dado errado (revisão COR-18).
- Token do motor fora dos argumentos de linha de comando. Hoje `EngineManager` passa `--token <token>`, visível pelo `ps` para outros processos do próprio Mac. Passar por `stdin` antes do laço de `exit-on-stdin-eof` (ou por variável de ambiente, ou arquivo temporário `0600` apagado logo após a leitura) e ajustar o `SPEC.md`.
- Marca visual no ícone do Debug. O PR 5 traz o `Mare.icon`, o mesmo nos dois apps; falta uma variante discreta para o Debug no Dock e no Seletor de Aplicativos.
- Com a janela fechada, o stream SSE `lifecycle` fica aberto após a resposta da última pausa, ou com um torrent com metadados e zero bytes selecionados que o motor informa como `downloading`. Reavaliar o trabalho pendente ao aplicar a resposta e se seleção vazia merece outro status. Hoje o custo é um socket parado, sem envios periódicos (COR-13 e COR-14).
- A fila SSE acumula transições enquanto o cliente não lê. Na COR-13, 4.096 ficaram pendentes e chegaram em ordem quando a leitura voltou. Definir um teto por cliente quando houver outro consumidor além do app.
- Corpo JSON da API: rejeitar sobra depois do primeiro valor e campo desconhecido. Hoje o limite de 1 MiB protege a leitura e o resto é ignorado (revisão da API local, 09/12).
- `infoHash` nas rotas: responder formato inválido com 400 em vez de 404. Hoje o mapa impede que um valor fora do formato alcance uma entrada (revisão da API local, 09/12).
- Modo dos arquivos que o motor não regrava (cache órfão, `.tmp` que sobrou, banco de peças em `0660` ou no modo do SQLite). A pasta de dados em `0700` já fecha o acesso; uniformizar se a pasta mudar de lugar (releitura da API local, 09/12).
- Upload de `.torrent` que completa um magnet já na fila usa o storage do magnet, e uma recusa de caminhos aparece como erro do item em vez de 400 (releitura da API local, 09/12).
- Disco que sai depois da conferência e antes de o storage criar os arquivos vazios: a biblioteca pode criar as pastas deles no disco interno, sob o caminho do volume. Fechar abrindo o storage por um descritor da pasta conferida, ou conferindo de novo dentro do storage antes de cada criação (terceira leitura da API local, 09/12).
- Conferência de destino vale na abertura e ao retomar. Uma pasta trocada por link no meio de um download em andamento só é vista na próxima pausa e retomada; fechar conferindo também antes da primeira gravação de cada arquivo, se aparecer em uso real (quarta leitura da API local, 09/12).
- Ao retomar, o erro de um arquivo num volume desconectado sob uma pasta base acessível aparece como erro genérico em vez de disco desconectado. O item continua bloqueado (quarta leitura da API local, 09/12).
- `Host` da API local: validar a autoridade inteira (porta numérica, colchetes só em IPv6). Hoje a lista aceita grafias a mais do mesmo endereço local, e o Bearer continua exigido (terceira leitura da API local, 09/12).
- Destino por link que muda entre a conferência e a abertura do storage passa pela proteção das pastas do Maré. Exige outro processo mexendo no link no mesmo instante (releitura da API local, 09/12).
- Falta teste para o arquivo único sem nome usável aberto com um hash diferente do v1 (torrent só v2). O código já usa o hash que a biblioteca passa ao storage; o teste só confirmaria isso (sexta leitura da API local, 10/12).
- Apagar com arquivos segura a fila (`queueMu`) enquanto lê o disco. Se o volume demorar a responder, a inclusão e o encerramento esperam junto. Medir só se aparecer em uso real (releitura da COR-19 pelo Codex, 09/12).
- Apagar com arquivos confere o tamanho e as peças e o app move para a Lixeira depois. Um processo que troque o arquivo ou uma pasta por outro nesse intervalo faria o substituto ir para a Lixeira, de onde dá para recuperar. Fechar só se aparecer em uso real (terceira e quarta leituras da COR-19, 09/12).
- Apagar com arquivos usa o banco de peças como prova de autoria. Um arquivo pessoal homônimo com o tamanho exato que já estava no destino ao abrir é marcado concluído pela biblioteca sem hash, e a mesma peça autoriza o final e o `.part`. Com a Lixeira, recuperável. Fechar guardando no motor quais peças passaram pelo hash, se aparecer em uso real (quarta leitura da COR-19, 09/12).
- Apagar com arquivos protege os arquivos dos outros itens pelo nome e pelo inode da hora da consulta. Um `.part` que outro item crie depois, por um destino com outra grafia, ou um magnet cujos metadados cheguem durante a remoção, fica de fora da proteção. Com a Lixeira, recuperável (quarta leitura da COR-19, 09/12).
- Apagar com arquivos guarda a pasta de um arquivo que fica pela grafia exata. Num APFS que ignora maiúsculas, duas grafias da mesma pasta podem levar para a Lixeira a pasta de um arquivo que fica, com o `.DS_Store` dela; e um `.DS_Store` que só outro item declara não segura a pasta. Só limpeza de pasta, recuperável (quinta leitura da COR-19, 10/12).
- O teste do cache da remoção pendente usa metadados v1 para conferir o hash v2 truncado. Um teste com torrent só v2 de verdade confirmaria o fluxo inteiro (sexta leitura da COR-19, 10/12).
- Nas medições da COR-14, a janela do Debug reapareceu sozinha na `main` e na branch, sem passar pelo gancho de reabertura. Causa indeterminada. Investigar se ocorrer em uso real.

## Só o Gui

- Apagar `claude/painel-correnteza.md` do projeto "Gestão de projetos": o PR 6 entrou e o painel agora mora aqui. Era o item aberto da issue de limpeza, que fica velha com o Linear só para leitura. https://linear.app/gui-bayara/issue/GUI-290/limpeza-do-correnteza
