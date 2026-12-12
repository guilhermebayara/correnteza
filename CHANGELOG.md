# Mudanças do Maré

O que muda para quem usa o Maré, versão a versão. Numeração MAIOR.MENOR.CORREÇÃO pela regra comum do gestao; só a MAIOR ganha nome, da série de praias do Brasil (decisão de 08/12 em docs/decisoes.md). Cada merge na `main` com mudança visível ao usuário acrescenta uma linha em "Ainda não lançado"; a rodada de produção dá número a essa seção.

## Ainda não lançado

## 1.0.0 Arpoador (12/12/2026)

Primeira versão de uso diário, instalada em Aplicativos. Só torrent.

- Apagar com os arquivos manda os arquivos para a Lixeira do macOS, de onde dá para recuperar, e só leva o que o Maré baixou e conferiu.
- Adicionar mostra os arquivos antes de baixar: o torrent entra em Chegando esperando a escolha, com grupos que marcam inteiros ou um por um. Arrastar para a janela, Cmd-V com um link magnet e a pasta vigiada dos Ajustes (Cmd-vírgula) também entram assim. Uma pasta que sumiu se localiza pelo Finder na caixa de erro. Na folha dá para trocar a pasta e baixar em ordem, um arquivo depois do outro, na ordem da lista.
- Fora da janela: a velocidade aparece no selo do ícone no Dock e ao lado da lua na barra de menus, só enquanto algo se move. O painel da barra mostra velocidades, a linha d'água, o que está chegando e a faxina. O aviso de concluído diz o tamanho e a pasta, com Abrir e Mostrar no Finder. Nos Ajustes, "Fora da janela" liga abrir ao entrar no Mac, a velocidade na barra e manter o Mac acordado enquanto baixa.

- Interface Horizonte: cores nácar e cobalto do ícone, no escuro e no claro, pela aparência do sistema ou pela escolha nos Ajustes. O gráfico mostra a devolução para cima e o recebimento para baixo. A lista agrupa por etapa em cartões, com o glifo, o percentual ou a razão e a velocidade; passar o mouse mostra pausar e mostrar no Finder. Ao adicionar, a escolha dos arquivos abre numa janela própria, e um magnet ainda sem informações já pode "Baixar tudo". A barra lateral recolhe pelo botão ou Control-Cmd-S. A faxina decide para todos os marcados com "Tirar da lista" ou "Apagar com os arquivos".
- O Maré fala português do Brasil e inglês britânico, pelo idioma do sistema. Adicionar abre o painel do Finder para escolher `.torrent`, Cmd-V com um link magnet adiciona direto, e o item da barra de menus pode ser ocultado nos Ajustes.

## 0.1.0 (08/12/2026)

Primeira versão, ainda fora do uso diário.

### Motor

- Cliente BitTorrent em Go (anacrolix/torrent) rodando à parte, só em 127.0.0.1 e com token de sessão.
- A fila fica salva em `state.json` e volta igual ao abrir o app.
- Fechar a janela mantém downloads e semeadura; o app só encerra pelo menu ou com Cmd-Q.
- Porta BitTorrent fixa no app de uso e sorteada no Debug, que roda ao lado sem conflito.
- Histórico de velocidade dos últimos 10 minutos.
- Aviso do macOS quando um download termina, também com a janela fechada.

### Janela principal

- Lista organizada pelo ciclo do torrent: Chegando, Prontos e Devolvidos.
- Escolha dos arquivos de cada torrent.
- Gráfico da linha d'água com a velocidade de recebimento e de devolução.
- Razão 1 marca o torrent como devolvido, e ele segue semeando até ser apagado.
- "Tirar da lista" e "Apagar com os arquivos", lado a lado; com o disco desconectado, apagar os arquivos é recusado.
- Faxina dos devolvidos numa folha, que segue a busca.
- Cabeçalho alinhado ao semáforo quando a barra lateral está fechada.
