# Conceito

Conceito aprovado pelo Gui em 04/12 e completado pelo chat em 05/12. O original fica num canvas do Claude.

## Princípio

Visão simples, fácil de acompanhar e gerenciar. Nada de acervo, coleção ou cartões. Uma linha por torrent. App só no modo escuro (aparência escura forçada), fundo neutro levemente quente, marinho só na seleção e no botão principal. Azul é sempre recebimento; âmbar é sempre devolução.

## Cores

- Fundo do conteúdo #151413; barra lateral #1a1917; borda da janela #2a2825; divisórias #24221f.
- Texto #ece9e4; secundário #a39e96; terciário (contagens, ícones) #8f8a83; texto de botão comum #d4d0c9.
- Recebimento (azul) #8fb2ee; devolução (âmbar) #e7b56e; pausado #6f6a63; erro #e0796a, texto curto de erro #e0a196.
- Campo de texto: fundo #1f1e1b, borda #2e2c28, raio 7.
- Botão principal: fundo #2c4a80, texto #eef3fc. Item ativo da barra lateral: fundo #22324f, texto #dbe6fa. Linha selecionada #1d2534; linha sob o mouse #1d1c1a. Caixa de marcar com destaque #4a73b8.
- Botão secundário: borda #34322e, fundo transparente. Botão de apagar: fundo #3a201c, borda #6b3a33, texto #f3c9c2.
- Trilho da barra de progresso #2a2825, 3 pt de altura, raio 2.
- Fonte do sistema. Números com algarismos de largura fixa.

## Janela normal (a partir de uns 700 pt de largura)

Barra lateral (216 pt). Semáforo da janela no alto da barra (barra de título unificada, sem título de janela), com o botão de esconder a barra lateral à direita do semáforo. Abaixo, a marca: um ícone de quatro traços verticais de alturas diferentes (os dois primeiros azuis, os dois últimos âmbar, sobre uma linha de base #5d5953) e o nome do app em 17 pt semibold. O nome vem da identidade do app (Correnteza ou Correnteza Debug). Depois, os filtros, um por linha (13 pt, 7 por 10 pt de recuo, raio 7), cada um com um ponto de 7 pt na cor do estado e a contagem à direita (12 pt, terciário):

- Todos (sem ponto): todos os torrents.
- Baixando (azul): downloading ou metadata.
- Semeando (âmbar): seeding e ainda não devolvido.
- Devolvidos (âmbar): seeding com returned verdadeiro.
- Pausados (#6f6a63): paused.

Os filtros de estado são disjuntos. Torrents em verifying ou error aparecem só em Todos. No pé da barra, o estado da porta: ponto e texto em 12 pt secundário. Por enquanto o motor só informa o número da porta, então o texto é "Porta 54321" com ponto #6f6a63; a indicação "Porta aberta no roteador" em verde chega com a sessão de rede (GUI-300).

O semáforo segue o recuo do Uai e do BFO. O centro do vermelho fica a 24 pt da esquerda e a 21 pt do topo, com 23 pt entre centros. O botão da barra lateral começa a 84 pt da esquerda e acompanha o eixo do semáforo. O modo estreito usa o mesmo recuo dos botões nativos.

Topo do conteúdo (52 pt, divisória embaixo). O nome do filtro ativo (15 pt semibold), um espaço, a busca (200 por 30 pt, ícone de lupa, texto "Buscar") e o botão Adicionar (principal, 30 pt). Adicionar abre a folha que já existe hoje; a folha nova vem numa sessão seguinte.

Resumo (recuo 22 pt em cima, 24 dos lados, 18 embaixo; divisória embaixo).

- À esquerda, a frase "Você recebeu X e já devolveu Y." em 20 pt semibold, com X em azul e Y em âmbar. X e Y são lifetimeReceivedBytes e lifetimeSentBytes do snapshot (o total guarda o histórico dos torrents já apagados).
- À direita, o botão das velocidades: "Recebendo" (11 pt secundário) sobre o valor total em 22 pt semibold azul, "Devolvendo" sobre o valor em âmbar, e uma setinha para baixo. Sem borda quando fechado; com o painel aberto, borda #3a4f78 e fundo #1b1f27. Clicar abre o painel de velocidade.
- Embaixo, o gráfico de horizonte dos últimos 10 minutos, com 80 pt de altura: devolução em âmbar crescendo para cima a partir da linha de base (30 pt de altura útil), uma linha de base de 1 pt #3a3833, recebimento em azul crescendo para baixo (43 pt). Barras com 3 pt de intervalo e cantos levemente arredondados na ponta, opacidade de 0,35 nas mais antigas até 1 nas mais recentes.

Lista (recuo 8 por 12 pt). Uma linha por torrent (recuo 11 por 12 pt, raio 9, 2 pt entre linhas):

- Caixa de marcar (16 pt) para a seleção; setinha (22 pt) que abre a lista de arquivos; o nome (14 pt medium, com reticências) e, na mesma altura, à direita, o texto de estado (12 pt); 7 pt abaixo, a barra de progresso; à direita de tudo, a velocidade (92 pt de largura, 13 pt, alinhada à direita).
- Ao passar o mouse, antes da velocidade: botão "Abrir" (26 pt, fundo #2a2825) e botão de ícone de pasta "Mostrar no Finder".
- Estado e cor por situação:
  - Baixando: barra e velocidade em azul; texto "72% de 2,9 GB · 3 min" (o tempo vem de etaSeconds, omitido quando nulo); velocidade "↓ 9,8 MB/s".
  - Devolvido que voltou a baixar: fica em Baixando, com barra e velocidade de recebimento em azul e “ · ✓ Devolvido” em âmbar no fim do texto de estado.
  - Buscando metadados: "Buscando informações do torrent", barra vazia.
  - Semeando sem ter devolvido: barra cheia em âmbar; "Semeando · razão 0,42"; velocidade "↑ 1,1 MB/s" em âmbar.
  - Devolvido: barra cheia em âmbar; "✓ Devolvido · razão 2,4" em âmbar; velocidade em âmbar.
  - Pausado: barra em #6f6a63; "Pausado · 41% de 754 MB"; sem velocidade.
  - Verificando: barra em azul com o progresso da verificação; "Verificando 37%".
  - Com erro: barra e ponto em #e0796a; o texto curto do erro em #e0a196 (ver Estados).
  - Velocidade: com recebimento, mostra "↓" em azul; sem recebimento e com envio, "↑" em âmbar; zero fica vazio.
- Linha selecionada com fundo #1d2534; sob o mouse, #1d1c1a.

Arquivos de um torrent (setinha aberta). Lista recuada logo abaixo da linha, com altura máxima de uns 320 pt e rolagem própria, montada só quando aberta. Segue o desenho da folha de Adicionar do conceito: pastas como linhas de grupo (semibold, com caixa que marca ou desmarca a pasta toda e o resumo "3 de 8 · 2,2 GB"), arquivos recuados 26 pt por nível, cada um com caixa de marcar (o selected), o nome (desmarcado em terciário), o tamanho e o progresso em porcentagem à direita (12 pt, secundário). Shift-clique marca ou desmarca um intervalo. Ao passar o mouse num arquivo, aparece o botão de texto "Primeiro" (prioridade high); quando a prioridade já é alta, "Primeiro" fica sempre visível em azul, e clicar volta para normal. Duplo clique num arquivo completo abre o arquivo.

Barra de seleção (52 pt, no pé, fundo #1a1917, borda de cima #2e2c28). Aparece só com um ou mais selecionados: "2 selecionados · 12,1 GB" (13 pt, #d4d0c9), e à direita "Pausar" (vira "Retomar" quando todos os selecionados estão pausados), "Tirar da lista" e "Apagar com os arquivos" (botão de apagar). As duas ações de apagar agem na hora, sem pergunta extra (decisão do Gui).

Painel de velocidade (popover de 290 pt, fundo #1f1e1b, borda #3a3833, raio 12, recuo 16). Em cima, "Modo leve" (semibold) com "Limites baixos de uma vez" embaixo (12 pt secundário) e um interruptor à direita; divisória; depois "Limite de recebimento" e "Limite de devolução", cada um com um campo de 92 por 26 pt à direita. Os campos mostram e editam os limites do modo ativo: com o modo leve desligado, downloadLimit e uploadLimit; ligado, lightDownloadLimit e lightUploadLimit. O campo aceita "Sem limite", vazio ou 0 (sem limite), e valores como "2 MB/s", "500 KB/s" ou "2" (lido como MB/s). Abaixo de 64 KB/s o motor arredonda para 64 KB/s, e o campo mostra o valor que voltou. Acima de 1 GB/s, o campo não envia e mostra embaixo, em 12 pt #e0a196, "O máximo é 1 GB/s". Um rodapé discreto lembra que a troca pode levar alguns segundos para valer.

## Janela estreita (abaixo de uns 700 pt)

- A barra lateral recolhe. No topo: semáforo, à direita um menu "Todos ▾" com os filtros e as contagens, e o botão Adicionar só com "+" (30 pt).
- Resumo compacto (recuo 14 por 16 pt): "↓ 12,4 MB/s" em azul e "↑ 1,8 MB/s" em âmbar, 18 pt semibold, juntos clicáveis para abrir o painel de velocidade; o gráfico com 40 pt (14 pt para cima, 21 para baixo, 2 pt entre barras); e "Recebeu X, devolveu Y" em 12 pt secundário.
- Cada linha em três níveis: nome (13 pt) e velocidade; a barra; o texto de estado em 11 pt secundário. Sem caixa de marcar: a seleção usa clique e Cmd-clique, e a barra de seleção esconde a contagem se faltar espaço.
- A busca some no estreito.

## Estados

- Vazio (nenhum torrent): no lugar do resumo, a frase em 18 pt e "Nada transferindo agora." em 12 pt secundário, sem gráfico. No lugar da lista, uma área com borda tracejada #34322e, raio 10, margem 20, com um ícone de download (32 pt, #8f8a83), "Nenhum torrent na lista" (15 pt medium) e "Clique num link magnet no navegador, arraste um arquivo .torrent para cá ou cole um link com Cmd-V." (13 pt secundário, até 340 pt de largura). Arrastar e colar chegam numa sessão seguinte; o texto já fica assim.
- Filtro sem itens: "Nenhum torrent em Baixando." centralizado, 13 pt secundário. Busca sem resultado: "Nada encontrado para “texto”."
- Com erro: para cada torrent em erro, uma caixa no alto da lista (margem 16, recuo 14 por 16, raio 10, fundo #2a1c19, borda #5a332c): um círculo de 18 pt #e0796a com "!", o título "Nome do torrent parou" (14 pt medium), a explicação (13 pt, #e6cfc9) e dois botões: "Tentar de novo" (fundo #ece9e4, texto #1a1917), que chama resume, e "Verificar de novo" (borda #6b3a33, texto #f3c9c2), que chama verify. Textos por código:
  - volume_offline: curto "Disco desconectado"; explicação "A pasta dele fica no disco “NOME”, que não está conectado. Conecte o disco e tente de novo." O nome sai do savePath (o componente depois de /Volumes/).
  - missing_folder: curto "Pasta não encontrada"; explicação "A pasta dele (caminho) não existe mais. Recrie a pasta ou mova os arquivos de volta e tente de novo."
  - disk_full: curto "Disco cheio · faltam 2,1 GB"; explicação "O disco onde ele baixa ficou sem espaço. Libere espaço e tente de novo." O "faltam" compara o que falta baixar com o espaço livre do volume, calculado só quando o erro aparece; sem o número, fica só "Disco cheio".
  - other: curto "Parou com erro"; explicação com a mensagem do motor.

## Comportamento

- Busca: filtra pelo nome do torrent dentro do filtro ativo, sem diferenciar maiúsculas nem acentos. Cmd-F põe o foco na busca.
- Ordenação no menu Visualizar, "Ordenar por": Mais recentes (padrão, addedAt decrescente), Nome, Tamanho e Velocidade. A escolha fica salva no app.
- Seleção: caixa de marcar, clique na linha, Cmd-clique e Shift-clique. Cmd-A seleciona os visíveis; Esc limpa.
- A seleção acompanha as linhas visíveis. Quando um torrent sai da lista, sai da seleção e das ações em lote na hora.
- Abrir: aparece quando há pelo menos um arquivo selecionado completo. Torrent de um arquivo abre o arquivo; de vários, abre a pasta do torrent. Mostrar no Finder revela o arquivo ou a pasta; se ainda não existem no disco, revela a pasta de destino.
- returned não dispara aviso do macOS; o app só marca a linha.
