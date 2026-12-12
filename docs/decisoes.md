# Decisões do Correnteza

Registro cronológico de decisões tomadas pelo dono e pelas sessões de trabalho. Nenhuma sessão reabre uma decisão fechada aqui sem perguntar antes ao Gui.

## 04/12/2026, Gui: iterar sobre o MVP sem refazer a arquitetura

Manter a arquitetura atual (app nativo em SwiftUI para macOS 14+ comandando o motor em Go `anacrolix/torrent` por HTTP local em `127.0.0.1` e SSE, com persistência atômica em `state.json`). Melhorias entram de forma incremental sobre o código existente.

## 04/12/2026, Gui: semear até sair pelo menu

Fechar a janela principal não encerra o aplicativo nem o motor em Go. O processo continua rodando para manter downloads e semeadura ativos, e clicar no ícone do Dock com a janela fechada reabre a janela. O encerramento do app e do motor acontece somente ao sair pelo menu (`Correnteza > Sair` ou `Cmd-Q`). Se o app cair de forma abrupta, o motor detecta EOF no `stdin` (`--exit-on-stdin-eof`) e fecha de forma limpa gravando o estado.

## 04/12/2026, Gui: desenvolvimento exclusivo no Antigravity e no Cursor

O Correnteza é construído apenas no Antigravity e no Cursor, incluindo a interface. Decisões de visual ou de layout novo que a tarefa não tenha pedido pausam na hora e voltam ao chat como pergunta antes de editar telas.

## 04/12/2026, COR-1: dois apps (uso e Debug) com caminhos separados

O mesmo código gera dois apps independentes que podem rodar simultaneamente sem disputa de porta ou estado:

- App de uso (`Release`): nome `Correnteza`, bundle `com.correnteza.app`, estado em `~/Library/Application Support/Correnteza` e downloads padrão em `~/Downloads`.
- App Debug (`Debug`): nome `Correnteza Debug`, bundle `com.correnteza.app.debug`, estado em `~/Library/Application Support/Correnteza Debug` e downloads padrão em `~/Downloads/Correnteza Debug`. Aceita `CORRENTEZA_TEST_DATA_DIR` em testes isolados e recusa iniciar se apontar para os caminhos do app de uso.
- O motor passa a usar porta de escuta BitTorrent atribuída pelo sistema (`--listen-port 0` por padrão) para evitar colisão na porta `42069` quando os dois apps estiverem abertos juntos (regra atualizada em 05/12/2026 para manter porta fixa apenas no app de uso).

## 04/12/2026, COR-1: fluxo de branches (homologação na main, produção por fast-forward)

- `main` funciona como branch de homologação e recebe mudanças via PR com squash a partir de branches `tst-<assunto>`.
- `producao` nasce do commit inicial do MVP (`5044470`) e avança somente por fast-forward a partir de commits já aceitos na `main`, quando o Gui pedir.
- Nunca há force push nem commit direto na `main` ou na `producao`.

## 04/12/2026, COR-1: leveza sob demanda e resultados medidos

Para atender a regra de que nada consome recurso sem motivo escrito:

1. O ticker de `1 s` do motor só fica ligado quando há pelo menos um inscrito em `GET /api/v1/events?mode=full` e pelo menos um torrent ativo (baixando, obtendo metadados ou semeando com peers conectados). Sem torrent ativo, o motor envia `snapshot` apenas em mudanças discretas da fila.
2. Ao fechar a janela, o app encerra o stream `mode=full`. Quando houver download em andamento, mantém apenas `GET /api/v1/events?mode=lifecycle` sem envios periódicos, reagindo a `SubscribePieceStateChanges` do `anacrolix/torrent` para disparar a notificação nativa assim que concluir. Sem download pendente, o app não mantém nenhum stream SSE aberto.
3. A gravação de `state.json` usa debounce de `300 ms` (`scheduleSaveLocked`) para agrupar alterações rápidas de seleção de arquivos em uma única troca atômica de arquivo, mantendo descarga síncrona no `Close()`.

Medição inicial em 4 cenários de 3 minutos cada no `Correnteza Debug.app` (enxame local em `127.0.0.1` a 256 KiB/s, amostras de 5 s com `top` e `ps`):

| Cenário (3 min) | Antes App CPU / RSS / wake/s | Depois App CPU / RSS / wake/s | Antes Motor CPU / RSS / wake/s | Depois Motor CPU / RSS / wake/s |
|---|---|---|---|---|
| (a) Sem torrent, janela fechada | 1,289% / 47,23 MB / 2,409 | 0,164% / 78,36 MB / 0,261 | 0,181% / 16,75 MB / 2,574 | 0,131% / 19,02 MB / 1,260 |
| (b) Sem torrent, janela aberta | 0,008% / 62,67 MB / 0,011 | 0,008% / 57,14 MB / 0,011 | 0,172% / 18,27 MB / 1,960 | 0,133% / 19,38 MB / 1,021 |
| (c) Torrent ativo, janela fechada | 1,619% / 67,13 MB / 0,229 | 0,000% / 104,70 MB / 0,128 | 0,644% / 26,25 MB / 4,520 | 0,767% / 50,08 MB / 7,668 |
| (d) Torrent ativo, janela aberta | 2,036% / 86,22 MB / 0,563 | 1,900% / 103,20 MB / 0,888 | 0,753% / 31,34 MB / 8,206 | 0,731% / 40,26 MB / 11,897 |

## 04/12/2026, COR-1: risco registrado do token via linha de comando

O token de autenticação entre o app e `correnteza-engine` continua sendo passado na flag `--token`, o que o torna visível na listagem de processos do próprio Mac (`ps`). Em um Mac pessoal de um único usuário o risco é considerado baixo, ficando registrado para eventual migração para `stdin` ou variável de ambiente em `docs/a-construir.md`.

## 05/12/2026, Gui: porta BitTorrent fixa no app de uso e sorteada no Debug

- App de uso (`Release`): na primeira abertura, o motor escolhe uma porta livre entre `49152` e `65535` via `--persist-listen-port`, grava em `state.json` no campo `listenPort` e reutiliza a mesma porta nas aberturas seguintes. Se a porta salva estiver ocupada ao iniciar, o motor escolhe outra porta livre na mesma faixa, grava a nova no `state.json` e registra a troca no log. O encaminhamento por UPnP segue ativo.
- App Debug (`Debug`): continua usando `--listen-port 0` com porta sorteada pelo sistema a cada abertura, evitando conflito quando rodar junto com o app de uso.

## 05/12/2026, chat do Correnteza: links magnet e .torrent no Debug nunca como destino padrão

O `Correnteza Debug` continua declarando os tipos `magnet:` e `.torrent` em seu `Info-Debug.plist` para permitir testes locais, mas com `LSHandlerRank` definido como `None` para ambos. Assim o Launch Services nunca escolhe o build Debug como aplicativo padrão para esses links ou arquivos, mantendo o app de uso (`/Applications/Correnteza.app`) intacto com a configuração original em `app/Info.plist`.

## 05/12/2026, Gui: histórico de velocidade de 10 minutos no motor

O histórico de velocidade usado pelo gráfico dos últimos 10 minutos (600 amostras de 1 segundo) fica no próprio motor em Go, usando um anel de tamanho fixo na memória. A amostragem roda em um laço único com ou sem janela aberta sempre que houver transferência em curso (torrent baixando, obtendo metadados ou semeando com conexões), garantindo o gráfico preenchido ao abrir a janela e preparando a leitura de velocidade no ícone do Dock. Os snapshots de SSE continuam sendo montados e enviados apenas quando há cliente inscrito em `mode=full`. Quando houver apenas semeadura com conexões e velocidade zerada por 60 segundos seguidos, o laço desliga e arma uma verificação atômica nas leituras e gravações do storage para religar de imediato na próxima transferência sem gastar recursos enquanto ocioso.

## 05/12/2026, Gui

O motor usa a `anacrolix/torrent v1.64.0` original, sem cópia nem remendo. O limite mínimo diferente de zero é de 64 KB/s (64.000 B/s).

Cada peer pode pedir um bloco de até 256 KiB de uma vez. Esse tamanho é também o teto dos dados de pedidos alocados por conexão. Assim a troca de limite pode levar até cerca de 5 s para valer também no envio.

## 05/12/2026, Gui: ferramentas do Correnteza (substituída em 07/12)

Substitui a decisão de 04/12 sobre Antigravity e Cursor. O Correnteza passa a ser feito no Antigravity, no Cursor e no Codex. O Claude fica fora por enquanto, inclusive na revisão. O teste começa com apps mais simples, planejados no chat. O Claude entra depois no que for para frente.

O conceito visual sai do chat e fica em `docs/conceito.md`. Cada sessão aplica o que está decidido. Decisões de interface ou layout que o conceito não cobre voltam ao chat. A revisão é sempre feita por outra família de modelos em relação à de quem construiu.

## 05/12/2026, chat do Correnteza: lacunas decididas da janela principal

- A lista de arquivos mostra “Primeiro” para marcar prioridade alta. Clicar de novo volta à prioridade normal.
- A caixa de erro oferece “Tentar de novo” e “Verificar de novo”.
- O pé da barra lateral mostra apenas o número da porta.
- A ordenação fica em “Ordenar por”, no menu Visualizar, e a escolha fica salva no app.
- O painel de velocidade edita os limites do modo ativo, normal ou leve.
- O app usa aparência escura forçada.
- O evento `returned` marca o torrent na lista e não dispara aviso do macOS.

## 05/12/2026, chat do Correnteza: a seleção acompanha a lista visível

Se um torrent sai das linhas visíveis por filtro, busca, mudança de estado ou remoção, ele também sai da seleção na hora. A barra mostra os itens que sobraram e some quando a seleção fica vazia. As ações em lote só alcançam os selecionados visíveis.

## 05/12/2026, chat do Correnteza: o estado define o filtro

Devolvidos inclui apenas torrents em `seeding` com `returned` verdadeiro. Um devolvido que volta a baixar fica em Baixando, com barra e velocidade de recebimento em azul e “ · ✓ Devolvido” em âmbar no fim do texto de estado. Cada torrent pertence a no máximo um filtro de estado.

## 05/12/2026, Gui: recuo do semáforo como no Uai e no BFO

Na janela normal e na estreita, o centro do vermelho fica a 24 pt da borda esquerda e a 21 pt do topo. O passo entre centros é de 23 pt. O botão da barra lateral começa a 84 pt da esquerda e fica no mesmo eixo. O topo do conteúdo mantém 52 pt e a divisória na borda inferior.

## 06/12/2026, Gui: nome Maré e forma interna sem acento

O aplicativo passa a se chamar Maré (app de uso) e Maré Debug (Debug). Identificadores, arquivos, pastas e variáveis usam a forma interna sem acento (`mare`): bundles `com.mare.app`, `com.mare.app.debug` e `com.mare.app.tests`, módulo `Mare`, testes `MareTests`, binário `mare-engine`, pastas `~/Library/Application Support/Mare`, `~/Library/Application Support/Mare Debug` e `~/Downloads/Mare Debug`, e variável `MARE_TEST_DATA_DIR`. Repositório, worktrees e caminhos de pacote Go permanecem com `correnteza`, sem migração das pastas antigas.

## 06/12/2026, Gui: ícone em Liquid Glass

O ícone do app é um arquivo `.icon` do Icon Composer (`app/Resources/Mare.icon`) com fundo sólido `#111B30` e dois grupos de formas chapadas em tela de 1024: a maré atrás (`agua.svg`, `#86A8F5`) e a lua na frente (`lua.svg`, `#EADCBC`). O sistema aplica o vidro, a máscara e os modos escuro, transparente e de um tom. A marca da barra lateral usa as mesmas formas em 24 pt.

## 06/12/2026, Gui: janela organizada pelo ciclo do torrent

A lista passa a seguir o ciclo dos arquivos selecionados em três etapas disjuntas (Chegando, Prontos e Devolvidos), no filtro Tudo e nos filtros individuais. Sai o filtro Pausados; cada pausado entra na etapa correspondente ao que já completou. A barra lateral permanece visível com espaço reservado abaixo dos filtros para futuras áreas. O luar (`#EADCBC`) substitui o âmbar em todo o app, o glifo de 28 pt assume o papel da barra de progresso, e a borda da janela volta a ser apenas a nativa.

## 06/12/2026, Gui: folha de faxina para devolvidos

O cabeçalho da seção Devolvidos oferece o botão "Fazer faxina", que abre uma folha de 560 pt para escolher por item entre manter semeando, tirar só da lista ou remover com os arquivos. Ao confirmar, o app chama `DELETE` para cada item marcado com `deleteFiles` conforme a escolha, sem confirmação extra.

## 06/12/2026, Gui: gráfico da linha d'água em Shape e avanço com a janela parada

O gráfico de 10 minutos troca `Canvas` por `Shape` e `Path` do SwiftUI, evitando despertares extras com a janela aberta vistos na COR-16, e fica numa subview isolada que lê só as faixas. Com a janela aberta e tudo parado, um timer avança a curva nas viradas de 10 s somente enquanto houver alguma amostra nos últimos 10 minutos, parando assim que o histórico esvazia ou a janela fecha.

## 06/12/2026, Gui: cabeçalho alinhado ao eixo do semáforo sem barra lateral

O semáforo mantém o recuo do Uai e do BFO (24 pt da esquerda, 21 pt do topo). Na janela estreita e na janela larga com a barra lateral escondida, os controles do cabeçalho se alinham ao eixo de 21 pt do semáforo mantendo a divisória do topo em 52 pt.

## 07/12/2026, Gui: faxina segue a busca

Com uma busca ativa, a folha de faxina lista só os devolvidos que aparecem na busca. Sem busca, lista todos os devolvidos, como antes.

## 07/12/2026, Gui: o Maré não cria telemetria própria

O uso do Maré será medido pelo cliente Swift comum do Analise, uma base pequena compartilhada pelos apps de Mac, com fila local offline e só nomes de tela e de ação (nada pessoal, nada de dinheiro). Quem constrói o cliente é o coordenador do Analise; o brief está em docs/briefs/uso-apps-mac.md do repositório analise (PR 14) e a regra, no painel-gestao.md do gestao, em "Apps nativos e o Mac". Nenhuma sessão do Maré cria contador, log de uso ou envio de eventos por conta própria. Quando o cliente existir, o coordenador lista com o Gui os eventos que o Maré deve mandar e liga o cliente.

## 07/12/2026, Gui: ícone do Maré, A · Nácar

Link do artefato escolhido: https://claude.ai/artifact/UiEaDmznh1JmobFHFQHMi3

O ícone é a lua cheia de madrepérola cortada por uma linha d'água exata. A metade de cima é nácar perolado e a de baixo é cobalto escovado. O brilho circular, que lembra um LP, foi aprovado e fica. A lógica de cor do app se mantém: azul para o que se recebe, luar para o que se devolve. As camadas são `mare-nacar-1_agua.svg` e `mare-nacar-2_lua.svg`, com o brilho desenhado em fatias de tom no vetor. O fundo é um gradiente de #12161E a #05070A. A montagem no Icon Composer usa o modo Combined, sem translucidez.

Paleta da interface: por ora o luar e o azul atuais ficam como estão. O Gui decide se eles passam a acompanhar o nácar e o cobalto depois de ver o ícone montado no app (docs/a-construir.md, "Em espera").

## 06/12/2026, chat do Correnteza: lacunas da COR-17

Decididas depois do PR 5, para a COR-19:

- A marca da barra lateral mostra "Maré Debug" no app Debug.
- A marca fica só com as duas formas, sem quadrado de fundo.
- Na janela estreita, nome e velocidade ficam na primeira linha e o estado na segunda; ao passar o mouse, as ações aparecem no lugar da velocidade.
- O devolvido pausado mantém o texto "Pausado · razão 2,4 · 5,9 GB".
- O Finder mostra "Maré" com nome de exibição localizado, e o arquivo continua sem acento.

## 07/12/2026, Gui: o Maré no Claude Code pelo coordenador

Substitui a decisão de 05/12 sobre ferramentas. Desde o reset de 07/12, o Maré é feito no Claude Code pelo coordenador do projeto "Maré": ele planeja com o Gui e registra neste repositório o que as threads executam. A fila mora em docs/a-construir.md e no painel; o Linear fica só para leitura.

- Cada thread nasce de `origin/main` em `tst-<assunto>`, abre PR com squash para a `main`. O coordenador faz pela linha de comando todo merge liberado (testes passando, revisão sem achado que segure, nenhuma escolha do Gui pendente), sem force push, e avisa o Gui; se achar que ele deve olhar antes, espera (Gui, 07/12).
- Para compilar, rodar e testar no Xcode, o coordenador usa uma sessão do Claude Code no Mac pelo Remote Control, que o Gui inicia com `claude rc` na pasta do repositório. O coordenador avisa antes, de preferência para rodar à noite ou com o Gui fora.
- Revisão de outra família: onde o erro é caro e não aparece na tela, o coordenador escreve o prompt em `docs/revisoes/<assunto>.md`, com lista fechada, o Gui cola no Codex e a revisão comenta no PR.
- Conceito visual e exploração grande continuam no projeto de chats, que entrega o link do artefato escolhido e a decisão. Decisão de interface que o conceito não cobre volta ao Gui como pergunta antes de construir.

## 08/12/2026, Gui: versão 0.1.0 e série de nomes com praias do Brasil

Segue a regra comum de versões do gestao (painel-gestao.md, seção "Versões", 08/12): MAIOR.MENOR.CORREÇÃO, e só a MAIOR ganha nome.

- Versão atual: **0.1.0**, a que já está no `app/Info.plist`. Vale para o que existe na `main` (motor e janela principal).
- Enquanto o Gui não usa o Maré no dia a dia, a versão fica em 0.x. Cada rodada de produção com funcionalidade nova sobe a MENOR (a primeira vira 0.2.0); rodada só com conserto sobe a CORREÇÃO.
- A 1.0 chega quando o Maré entrar no uso diário do Gui, e é a primeira versão com nome.
- Série de nomes da MAIOR: **praias do Brasil** (por exemplo Jericoacoara, Trancoso, Itacaré). O nome de cada MAIOR o coordenador escolhe com o Gui quando ela chegar.

## 08/12/2026, Gui: changelog do Maré

O Maré mantém um `CHANGELOG.md` na raiz, em português. Cada merge na `main` com mudança visível ao usuário acrescenta uma linha na seção "Ainda não lançado"; conserto sem efeito na tela e documentação ficam de fora. Na rodada de produção, essa seção ganha o número da versão e a data.

## 09/12/2026, Gui: apagar com os arquivos manda para a Lixeira

Depois de quatro leituras do Codex seguidas achando um caso novo de apagar dado que não era do torrent, o Gui escolheu a opção A: "Apagar com os arquivos" manda os arquivos para a Lixeira do macOS em vez de apagar de vez. Qualquer erro que reste na conferência vira recuperável.

- O motor não apaga arquivo. Com `deleteFiles=true`, ele lista o que conferiu como do torrent (`trashFiles`) e as pastas da árvore que podem sair se ficarem vazias (`trashDirs`); o app chama `FileManager.trashItem` em cada arquivo. Pasta vazia sai por `rmdir`; pasta só com o `.DS_Store` vai para a Lixeira.
- A conferência continua: só entra o que o motor abriu nesta execução e conferiu no banco de peças, fora o que outro item da fila usa e o que fica atrás de link.
- Os nomes dos botões ("Tirar da lista" e "Apagar com os arquivos") não mudaram.
- Com a Lixeira, as corridas entre conferir e mover e os casos de autoria de arquivo homônimo descem para espera (docs/a-construir.md).

## 10/12/2026, coordenação: token do motor pelo `stdin`

Foi resolvido o risco registrado em 04/12 de expor o token da API local na listagem de processos. O app envia o token pela primeira linha do `stdin` do motor e mantém o pipe aberto. O motor continua encerrando de forma limpa ao detectar EOF quando o app cai.


## 10/12/2026, Gui: conceito da etapa 3 (Adicionar)

Conceito escolhido no projeto de chats: https://claude.ai/artifact/B7ZzRCfuCwTWanoVY37BRb. Cópia das telas usadas em `docs/conceito-etapa3/`. Regra do Gui para esta etapa e as próximas: toda ação de Finder usa o próprio Finder (painel de abrir e escolher do sistema e janela do Finder), sem imitação dentro do app.

1. Folha Adicionar e pasta
- Folha (`B-Folha`): arquivos por grupo, com caixa de três estados no grupo, grupos recolhíveis e "Marcar tudo" e "Nada". Mostra "Vai baixar N arquivos, X GB" em azul, "Baixar em ordem", "Salvar em", o espaço livre, Cancelar e Baixar.
- Magnet sem informações (`B-Lista`): entra direto em Chegando como "Buscando informações do torrent", com o anel tracejado. Quando a lista chega, a linha passa a "Escolha o que baixar · N arquivos · X GB", com um glifo próprio (trilho com o centro azul) e o botão "Escolher arquivos", que abre a mesma folha. Nada baixa antes da escolha.
- Mover ao concluir: existe e é padrão nos Ajustes ("Baixar antes numa pasta de incompletos", com a pasta Incompletos). A folha só avisa embaixo de "Salvar em", com link para Ajustes.
- Localizar pasta (`Ambas-Erro` e `Ambas-Painel`): só em `missing_folder` e `volume_offline`, como botão principal antes de "Tentar de novo" e "Verificar de novo". O painel do Finder pergunta "Onde está a pasta <nome>?", abre na última pasta conhecida ou na mais próxima que exista, e o botão diz "Usar esta pasta". Depois da escolha, o app verifica e retoma.
- Mostrar no Finder sem arquivo nem pasta: abre a pasta existente mais próxima do destino.

2. Arrastar e magnet copiado
- Arrastar (`A-Arrastar`): um véu cobre a área da lista com borda tracejada azul, o anel tracejado, "Solte para adicionar" e o nome do arquivo (ou do link) com "entra em Chegando". Vale igual para `.torrent` e para o texto de um magnet, em qualquer filtro e na janela estreita.
- Magnet copiado: o app não lê a área de transferência sozinho. Cmd-V na janela abre a folha com o link. A folha deixa de vir preenchida a partir da área de transferência quando abre. Motivo: o macOS vai alertar quando um app lê a área de transferência sem ação da pessoa.

3. Pasta vigiada
- Janela de Ajustes (Cmd-vírgula, `B-Ajustes`): seção Downloads com a pasta padrão e Incompletos, e seção Pasta vigiada com o interruptor e a pasta (Downloads por padrão). A etapa 4 usa a mesma janela.
- Um `.torrent` que aparece na pasta entra em Chegando esperando a escolha, igual ao magnet.
- Depois de adicionado, o `.torrent` vai para a Lixeira por padrão. Nos Ajustes, as outras opções são "fica na pasta" e "vai para a subpasta Adicionados".
- Vigiar por evento do sistema (FSEvents), nunca por varredura.

Leitura do coordenador onde o conceito não diz, para o Gui corrigir se quiser: a pasta de incompletos começa ligada, em `~/Downloads/Maré incompletos`; a pasta vigiada começa desligada, porque ligada ela mexeria em arquivos de Downloads sem a pessoa pedir.

## 10/12/2026, Gui: lacunas do conceito da etapa 3

- C. Status durante a mudança de pasta: "Passando para <nome da pasta final>" (ex.: "Passando para Séries").
- D. Cmd-V ou Adicionar sem torrent: um passo curto, com o campo do link já preenchido pelo Cmd-V, Cancelar e Adicionar. O magnet entra em Chegando buscando informações, e a escolha vem pelo "Escolher arquivos".
- E. Linha de origem da folha: um texto para cada origem: "Link magnet do navegador", "Arquivo .torrent", "Da pasta vigiada", "Link colado".
- F. Erro missing_folder: "A pasta “<nome>” não está mais onde estava. Mostre onde ela está agora, ou crie a pasta de novo e tente de novo."

## 10/12/2026, Gui: conceito da etapa 4 (Fora da janela)

Conceito escolhido no projeto de chats: https://claude.ai/artifact/9FChhGyjdeAAzDx6WJ7spi. Cópia das telas usadas em `docs/conceito-etapa4/`.

1. Velocidade no Dock: selo do sistema (`badgeLabel`). O ícone de vidro fica sempre, em todos os modos.
- O selo mostra só o que está se movendo: "↓9,8 ↑1,1" baixando e devolvendo, "↑1,1" só devolvendo. Sem transferência, não há selo.
- O número é em MB/s, sem escrever a unidade, com uma casa decimal até 9,9 e inteiro a partir de 10. Abaixo de 0,1 aparece 0,1.
- O selo só é atualizado quando o texto muda.
- Conferir no Mac antes de construir: se o selo cortar o texto com os dois números, ele mostra só "↓9,8" enquanto baixa e só "↑1,1" quando só devolve.

2. Barra de menus: o item e a opção vêm da proposta A, o painel vem da B (`A-Barra` e `B-Barra`).
- O item é o glifo da lua com a linha d'água, em modelo do sistema, e fica sempre na barra.
- Ao lado do glifo, a velocidade aparece em branco como o resto da barra, e só enquanto há transferência.
- Esconder a velocidade se faz nos Ajustes. O painel não tem o interruptor "Velocidade na barra de menus" que aparece em `B-Barra`.
- O painel mostra as velocidades, a linha d'água de 10 minutos e Chegando com as barras de progresso. Prontos e Devolvidos têm uma linha cada, e Devolvidos tem o botão "Fazer faxina".
- Depois vêm o Modo leve e a linha do Mac acordado (só enquanto ele está sendo mantido acordado), e no fim "Abrir o Maré" e "Sair e parar de semear".
- Clicar num item do painel abre a janela nele.

3. Aviso de download concluído (`B-Aviso`).
- Título "<nome> chegou". Corpo "<tamanho> em <pasta>. Começa a devolver."
- Clicar no corpo abre a janela do Maré com o item marcado em Prontos, e a lista rola até ele. Se o item já foi apagado, a janela abre sem marca.
- Dois botões: "Abrir" abre o arquivo no app padrão, ou no Finder se for pasta; "Mostrar no Finder" seleciona o item no próprio Finder.
- Cada download tem o seu aviso. Item devolvido continua sem aviso.

4. Ajustes (`A-Ajustes`): seção nova "Fora da janela", depois de Pasta vigiada.
- "Abrir o Maré ao entrar no Mac": abre sem janela e volta a semear o que estava semeando.
- "Velocidade ao lado do ícone na barra de menus".
- "Manter o Mac acordado enquanto baixa": vale só enquanto algo está chegando. A tela pode apagar, e semear sozinho não segura o Mac acordado.
- Os textos de apoio estão no artboard. O estado "Mantendo o Mac acordado até terminar de baixar" aparece só no painel da barra de menus.
- Leitura do chat, mantida pelo coordenador para o Gui corrigir se quiser: os três interruptores começam ligados.

## 11/12/2026, Gui: idiomas, barra de menus e atalhos de adicionar

Pedido do Gui para depois da etapa 4. Muda dois pontos de 10/12: o item da barra de menus deixa de ficar sempre na barra, e o Cmd-V deixa de passar pelo passo curto.

1. O app é bilíngue e segue o idioma do sistema: português do Brasil e inglês britânico. Sem escolha de idioma dentro do app.
2. Opção nos Ajustes para ocultar o item da barra de menus. O ícone do Dock continua sempre lá e abre a janela.
3. O botão Adicionar abre direto o painel do Finder para escolher arquivos `.torrent`. Escolhido o arquivo, segue para a folha de escolha como hoje.
4. Colar um link magnet na janela (Cmd-V fora de um campo de texto) reconhece o torrent e o adiciona sem apertar Adicionar. O item entra em Chegando como "Buscando informações do torrent", e a escolha vem pelo "Escolher arquivos".

Leitura do coordenador, para o Gui corrigir se quiser: nenhum dos quatro pede conceito do projeto de chats. O item 2 é mais um interruptor na seção "Fora da janela", o item 3 usa o painel do próprio Finder, e o item 4 não tem tela nova. O texto em inglês britânico sai do Claude e o Gui confere nas capturas.


## 12/12/2026, Gui: o que entra na 1.0 (Arpoador)

Resposta do Gui às quatro perguntas sobre a v1. Completa a decisão de versões de 08/12.

1. A 1.0 sai com a interface Horizonte na `main` e o app instalado. A etapa 5 (porta no roteador, VPN, trackers e detalhes do torrent) fica para depois da 1.0, como 1.1.
2. A primeira rodada de produção já sai como 1.0, sem passar pela 0.2.0, e é instalada na pasta Aplicativos (`./scripts/instalar.sh`) para o uso diário.
3. A 1.0 é só torrent. O Folx continua no Mac para link direto (HTTP), que segue nas expansões.
4. Nome da 1.0: **Arpoador**.

## 12/12/2026, Gui: interface Horizonte

Especificação fechada no projeto de chats: https://claude.ai/artifact/D5ZseUcGcC2GVCqWatR4aZ ("Maré: Horizonte, especificação"). Ela vale sobre o conceito Ciclo de 06/12 para tudo o que desenha, e fecha junto os pedidos de 11/12.

1. Paleta nácar e cobalto do ícone, nos dois modos. A aparência segue o sistema, com Sistema, Escuro e Claro nos Ajustes. Isso resolve a espera "paleta da interface e o ícone Nácar".
2. Gráfico espelhado no topo: devolução para cima em nácar, recebimento para baixo em cobalto, cada metade na própria escala, com a coluna de números à esquerda.
3. Lista por etapa (Chegando, Prontos, Devolvidos) em cartões. Na linha, o glifo e o número numa coluna fixa: percentual em Chegando, razão em Prontos e Devolvidos. Passar o mouse troca a velocidade por pausar ou retomar e mostrar no Finder.
4. Janela de escolha própria, aberta na hora de adicionar. Um magnet abre buscando informações, com "Baixar tudo". Isso troca o passo do item 4 de 11/12: o Cmd-V adiciona direto e já abre a janela de escolha.
5. Barra lateral de 216, recolhível pelo botão à direita do cabeçalho dela ou Control-Cmd-S; recolhe sozinha abaixo de 700 de largura.
6. Faxina com dois botões lado a lado, "Tirar da lista" e "Apagar com os arquivos", que valem para todos os marcados, sem confirmação a mais.
7. Animações de até 300 ms, mola sem quique, só por ação ou dado novo, e nenhuma com Reduzir movimento.

Leituras do coordenador ao construir, para o Gui corrigir se quiser:
- Item que chega pela pasta vigiada não abre a janela de escolha: espera em Chegando com "Escolher arquivos".
- Cancelar na janela de escolha deixa o item esperando em Chegando; "Escolher arquivos" reabre a janela.
- As marcas de seleção saem da linha: clique escolhe, Cmd e Shift somam. A barra de seleção aparece só com dois ou mais.
- Os arquivos de um item continuam pelo menu de contexto ("Mostrar arquivos").
- Para quem não usa Cmd-V, o menu Arquivo tem "Adicionar link magnet…".
- O ponto da porta no pé da barra lateral fica neutro até a etapa 5 saber se a porta está aberta.
- O motor ganhou `selectAll` no PUT de arquivos para o "Baixar tudo" antes dos metadados (SPEC.md).

## 12/12/2026, Gui: ícones de versão e changelog

Desenho e estudo no projeto de chats: https://claude.ai/artifact/NaWcwagKcst7E5E2ug6b5T (seções Decisão e Changelog). Muda a série de nomes de 08/12.

- O ícone do app (Nácar) não muda por versão. Cada versão MAIOR ganha um ícone de versão à parte, usado no Sobre, no changelog e nas notas de versão.
- Nomes de versão: praias de grandes cidades, o Rio pode se repetir. A 1.0 é Arpoador.
- Ícone de versão: linguagem Perfil, a vista da ponta da praia olhando ao longo dela, em placa redonda sem lua e sem aro, linha d'água sempre na mesma altura. Cada versão tem uma dupla de cores clara e escura tirada do lugar e da hora da praia; o reflexo inverte as duas. Textura do chão da praia só de 64 px para cima.
- Notas de versão: abrem sozinhas uma vez, só depois de uma versão maior, com o ícone em 128 e o que mudou.
- Histórico de versões: janela no menu Ajuda, com link no Sobre, uma linha por praia com ícone em 64; menores e correções dentro de cada linha.
- Sobre: Nácar grande e selo de 22 px com a praia e a versão exata.
- Dados: o app lê do versoes.json, ao lado do CHANGELOG.md; o README mostra o ícone da versão atual.
- Texto: para quem usa, uma frase por item, com Novo, Mudou ou Corrigido.

Leituras do coordenador ao construir, para o Gui corrigir se quiser:
- O ícone de versão não vira `.icon` do Icon Composer, porque não aparece no Dock: fica em `versoes/1-arpoador/` como SVG, com e sem textura, e em PNG para o app e o GitHub.
- A pasta `versoes/` fica na raiz, ao lado do CHANGELOG.md, e entra inteira no pacote. O versoes.json traz os textos nos dois idiomas do app.
- As notas não abrem quando o Maré abre sozinho no login; aparecem na próxima abertura.
- O CHANGELOG.md segue com "Ainda não lançado" no topo (decisão de 08/12). A 0.1.0 virou uma linha em "Antes da 1.0".

## 12/12/2026, Gui: rodada 1.1.0 e links magnet

As notas de versão, o histórico e o Sobre (PR 37) vão à produção como 1.1.0, pela regra de versões: funcionalidade nova sobe a MENOR. A etapa 5 passa a ser 1.2. Na mesma rodada entra a linha "Abrir links magnet no Maré" nos Ajustes, em "Fora da janela", com o botão "Usar o Maré": o macOS pede confirmação e passa a abrir os links magnet no app em que a pessoa clicou.
