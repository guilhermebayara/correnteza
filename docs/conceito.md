# Conceito

Conceito do Maré decidido pelo Gui em 06/12 no modelo Ciclo, substituindo o conceito anterior por estado do motor.

## Princípio

Visão simples, focada no ciclo de cada torrent. Uma linha por torrent, sem cartões na lista principal. App só no modo escuro (aparência escura forçada), fundo neutro escuro e borda nativa da janela. Azul (#86A8F5) representa recebimento; luar (#EADCBC) representa devolução e substitui o âmbar em todo o app.

## Ícone e marca

O ícone do app é montado em Liquid Glass (`app/Resources/Mare.icon`) com fundo sólido `#111B30` e dois grupos de formas chapadas em tela de 1024: atrás a maré (`agua.svg`, preenchimento `#86A8F5`) e na frente a lua em anel (`lua.svg`, preenchimento `#EADCBC`). O sistema aplica o vidro, a máscara e os modos escuro, transparente e de um tom nos padrões do formato.

A marca na barra lateral usa só as duas formas em 24 pt, sem quadrado de fundo, ao lado do nome em 21 pt bold arredondada. No app Debug o nome é "Maré Debug".

O pacote continua sem acento (`Mare.app` e `Mare Debug.app`); o Finder mostra "Maré" e "Maré Debug" pelo nome de exibição localizado.

## Cores e tipografia

- Fundo do conteúdo `#141414`; barra lateral `#18181A`; divisórias `#232326`. Borda da janela apenas nativa.
- Texto `#ECE9E4`; secundário `#A39F9A`; terciário `#8F8B86`; texto de botão comum `#D4D0C9`.
- Recebimento (azul) `#86A8F5`; devolução (luar) `#EADCBC`; pausado `#6F6C68`; erro `#E0796A`; texto curto de erro `#E0A196`; linha d'água do gráfico `#4A4A50`.
- Campo de busca em pílula: 200 por 30 pt, raio 15, fundo `#1E1E20`, borda `#2D2D30`.
- Botão principal em pílula: fundo `#EADCBC`, texto `#1B1914` semibold 13 pt, raio igual à metade da altura.
- Botão secundário em pílula: borda `#333336`, fundo transparente.
- Botão de apagar em pílula: fundo `#3A201C`, borda `#6B3A33`, texto `#F3C9C2`.
- Item ativo da barra lateral: fundo `#1F2433`, texto `#DFE5F5`, contagem `#AAB5D0`, raio 8.
- Linha selecionada `#1B2030`; linha sob o mouse `#1D1D1F`; caixa de marcar `#4F73C9`, raio 5.
- Tipografia: fonte do sistema. Versão arredondada (`.rounded`) na marca, na frase do resumo, nas velocidades grandes e nos títulos de folha. Números sempre com algarismos de largura fixa.

## Etapas do ciclo

Cada torrent cai em uma etapa só, definida pela situação dos arquivos selecionados:

- Chegando: ainda falta baixar algum arquivo selecionado. Inclui buscando metadados, pausado incompleto, verificando, erro com arquivos incompletos e devolvido que voltou a baixar.
- Prontos: tudo selecionado completo e ainda não devolvido (`returned` falso), semeando ou pausado.
- Devolvidos: tudo selecionado completo e `returned` verdadeiro.

## Janela normal (a partir de uns 700 pt de largura)

Barra lateral (216 pt). Semáforo no recuo do Uai e do BFO: centro do vermelho a 24 pt da borda esquerda e a 21 pt do topo, passo de 23 pt entre centros, e botão de esconder a barra a 84 pt da esquerda no mesmo eixo. Abaixo, a marca (ícone de 24 pt e nome em 21 pt bold arredondada). Depois os filtros em 13 pt, um por linha, com contagem à direita em 12 pt terciário (`#AAB5D0` quando ativo):

- Tudo (sem ícone): todos os torrents.
- Chegando: anel azul de 14 pt com dois terços preenchidos.
- Prontos: meia lua de 14 pt em luar.
- Devolvidos: lua cheia de 14 pt em luar.

Abaixo dos filtros fica espaço livre preparado para áreas futuras. No pé da barra, o número da porta em 12 pt secundário.

Topo do conteúdo (52 pt, divisória embaixo). Nome do filtro ativo em 15 pt semibold, campo de busca em pílula e botão Adicionar em pílula. Quando a barra lateral está escondida, o cabeçalho se alinha ao eixo do semáforo (21 pt do topo).

Resumo (recuo 22 pt em cima, 24 dos lados, 18 embaixo; divisória embaixo):

- À esquerda, "Você recebeu X e já devolveu Y." em 20 pt semibold arredondada, X em azul e Y em luar.
- À direita, o botão das velocidades: "↓ 12,4 MB/s" em azul e "↑ 1,8 MB/s" em luar, 20 pt heavy arredondada, cada um com a sua unidade, e uma setinha para abrir o painel de velocidade.
- Embaixo, o gráfico da linha d'água e os rótulos "10 min" à esquerda e "agora" à direita, em 11 pt terciário.

Gráfico da linha d'água. Curva contínua com 60 pt de altura desenhada em `Shape` / `Path` (sem `Canvas`): devolução sobe em luar acima da linha (22 pt úteis), linha d'água de 1 pt em `#4A4A50`, e recebimento desce em azul abaixo dela (37 pt úteis). Os pontos são as 60 faixas de 10 s no centro de cada faixa, ligados por curvas cúbicas monótonas suaves; faixa sem dado vale zero e encosta na linha. O preenchimento usa gradiente horizontal de opacidade de 0,2 na faixa mais antiga até 0,9 na mais recente. Um ponto de 3 pt em `#ECE9E4` marca "agora" sobre a linha. A escala usa piso de 64 KB/s. Com a janela aberta e tudo parado, um timer avança as faixas a cada virada de 10 s enquanto houver amostra nos últimos 10 minutos e para ao esvaziar. Sem animação contínua.

Lista. Em Tudo, aparecem as três seções na ordem Chegando, Prontos e Devolvidos, omitindo seções vazias. Com um filtro ativo, aparece só a seção dele. Dentro de cada seção vale a ordenação do menu Visualizar.

- Cabeçalho de seção em 13 pt semibold com resumo em 13 pt terciário ao lado:
  - Chegando: "2 · faltam 7,9 GB" (o que falta dos selecionados).
  - Prontos: "2 · falta devolver 1,4 GB" (soma do que cada torrent ainda deve até a razão 1).
  - Devolvidos: "3 · 14,2 GB no disco" e, à direita, o botão "Fazer faxina" (pílula de 26 pt, fundo `#2A2722`, texto `#EADCBC` semibold 12 pt).
- Linha: caixa de marcar de 16 pt (visível ao passar o mouse e sempre que houver algum selecionado), setinha que abre os arquivos, glifo de 28 pt, nome em 14 pt medium com reticências, texto de estado abaixo em 12 pt secundário e velocidade à direita em 13 pt (92 pt de largura).
- Nos Prontos, o botão "Abrir" fica sempre visível (pílula secundária de 26 pt, 12 pt medium) quando há arquivo selecionado completo; nas outras etapas, "Abrir" e "Mostrar no Finder" aparecem ao passar o mouse.
- Textos de estado:
  - Chegando: "72% de 28,4 GB · 3 min" (sem ETA quando nulo), "Buscando informações do torrent", "Pausado · 41% de 3,7 GB", "Verificando 37%" ou o texto curto do erro em `#E0A196`. O devolvido que voltou a baixar termina com " · devolvido" em luar.
  - Prontos: "razão 0,42 · falta devolver 438 MB" ou "Pausado · razão 0,42".
  - Devolvidos: "razão 2,4 · 5,9 GB" em secundário (com prefixo "Pausado · " quando pausado).
- Velocidade: com recebimento, "↓ 9,8 MB/s" em azul; sem recebimento e com envio, "↑ 1,1 MB/s" em luar, inclusive no devolvido que voltou a baixar; zero fica vazio.

Glifo de 28 pt (coordenadas em quadro de 28, centro em 14):

- Anel de raio 12, traço 2,5 pt, pontas arredondadas, começando no topo no sentido horário.
- Chegando: trilho `#2A2D36` e arco azul com o progresso dos selecionados; no centro, círculo vazio de raio 6,5 com traço de 1 pt em `#3A3A3D`. Buscando metadados usa anel azul tracejado (3 e 4,2). Pausado usa arco `#6F6C68` e duas barras de 2 por 8 pt em `#8F8B86`. Verificando usa arco azul com o progresso da verificação. Erro usa anel inteiro `#E0796A` e "!" no centro. Devolvido que voltou a baixar troca o centro por um círculo cheio em luar de raio 6,5.
- Prontos e Devolvidos: anel inteiro azul com opacidade 0,35 e, no centro, lua de raio 7 com contorno de 1 pt em `#4A4740`. A parte acesa em luar mostra a razão até 1 como fase da lua (crescente curvada para a direita com r < 0,5, meia lua em 0,5, gibosa curvada para a esquerda com r > 0,5, lua cheia em r ≥ 1). Pausado nos Prontos usa `#6F6C68` no lugar do luar.
- Sem animação; muda apenas quando o estado ou o valor muda.

Faxina. "Fazer faxina" abre uma folha de 560 pt de largura: título "Faxina" em 21 pt bold arredondada, subtítulo em 13 pt secundário, uma linha por devolvido em cartão com raio 10 (`#161618`, borda `#29292B`), caixa de marcar marcada por padrão, nome em 14 pt, "razão 2,4 · 5,9 GB" em 12 pt secundário e controle de duas opções ("Só da lista" por padrão e "Com os arquivos" em `#3A201C` com texto `#F3C9C2`). Linha desmarcada fica apagada, sem o controle, e ganha " · fica semeando". Rodapé com "Sai da lista: N · Libera X no disco", botão Cancelar e botão Fazer faxina, que chama `DELETE` de cada linha marcada com `deleteFiles` conforme a escolha, sem pergunta extra.

Arquivos de um torrent, barra de seleção e painel de velocidade mantêm o comportamento anterior com as cores e botões em pílula da paleta do Maré.

## Janela estreita (abaixo de uns 700 pt)

- A barra lateral recolhe. No topo, alinhados ao eixo do semáforo (21 pt do topo): menu "Tudo ▾" com os filtros e as contagens e botão Adicionar só com "+" (30 pt).
- Resumo compacto: velocidades em 18 pt arredondada, gráfico da linha d'água com 36 pt (13 pt acima, 1 pt de linha, 22 pt abaixo) e "Recebeu X, devolveu Y" em 12 pt secundário.
- Linhas em dois níveis, com glifo de 22 pt e sem caixa de marcar: nome e velocidade na primeira linha, estado na segunda. Ao passar o mouse, as ações ("Abrir" e "Mostrar no Finder") aparecem no lugar da velocidade.
- A busca some no modo estreito.

## Estados e comportamento

- Vazio (nenhum torrent), filtro sem itens, busca sem resultado e caixas de erro por código (`volume_offline`, `missing_folder`, `disk_full`, `other`) com "Tentar de novo" e "Verificar de novo" permanecem como antes com as cores novas.
- Busca filtra pelo nome dentro do filtro ativo sem diferenciar maiúsculas nem acentos (`Cmd-F`).
- Ordenação no menu Visualizar ("Ordenar por": Mais recentes, Nome, Tamanho e Velocidade), aplicada dentro de cada seção e salva no app.
- Seleção por caixa de marcar, clique, `Cmd`-clique, `Shift`-clique, `Cmd-A` nos visíveis e `Esc`; a seleção acompanha a lista visível.
- `returned` marca o torrent sem disparar aviso do macOS.
