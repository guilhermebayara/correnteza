# Painel: Correnteza (app Maré)

Situação, decisões que pesam agora, regras do chat e onde. A fila, as sessões e o que só o Gui faz estão no Linear, projeto Correnteza (https://linear.app/gui-bayara, time GUI). Regras comuns em https://github.com/guilhermebayara/gestao. Quem escreve aqui é o chat do Correnteza.
Atualizado: 07/12, noite (merge do PR 5; COR-19 corrige os achados da COR-18 no PR da tst-cor19).

Prioridade: a menor de todas (Gui, 04/12). Avança nas brechas. Ainda em definição se vira produto (Gui, 05/12).

## Situação

- Cliente de torrent nativo para Mac: app em SwiftUI (macOS 14+) que sobe um motor em Go (anacrolix/torrent v1.64.0 original) como processo separado em 127.0.0.1 com token. Estado em state.json; API e eventos em SPEC.md.
- O Gui ainda não usa o app no dia a dia; hoje usa o Folx. Vai instalar o app de uso em /Applications com `./scripts/instalar.sh` quando o core estiver bom.
- Na main: fundação (PR 1), motor (PR 2), ajustes do motor (PR 3), janela principal (PR 4) e Maré com a janela no conceito Ciclo (PR 5, merge em 07/12, `967a560`): nome Maré, `Mare.icon`, paleta, glifo, faxina e gráfico em `Shape`.
- COR-18: revisão do PR 5 sem achado de ação imediata (comentário no PR 5). `./scripts/test.sh` passou no Mac na branch e na main; o `childPID > 0` não repetiu. Medição sem sinal de regressão; a (d) teve só uma rodada válida.
- COR-19 (tst-cor19, PR aberto): apagar com os arquivos agora recusa com o disco desconectado e mantém o torrent na lista; a faxina confere a etapa ao confirmar, junta as falhas com o nome de cada um, trava o Cancelar enquanto roda e soma o que está no disco; o gráfico não duplica o laço ao fechar e reabrir. Falta rodar a suíte do app no Mac.
- Esperando o Gui: com busca ativa, a faxina lista A) só os devolvidos visíveis na busca ou B) todos, como hoje. As lacunas de interface decididas abaixo seguem para depois da COR-19.
- Plano do core (Gui, 05/12): cinco etapas de construção, cada uma seguida de revisão, salvo decisão do Gui caso a caso:
  1. Motor: na main.
  2. Janela principal: na main; Maré e conceito Ciclo no PR 5.
  3. Adicionar: folha Adicionar4, pasta ao adicionar e mover ao concluir (299, com Localizar pasta), arrastar e magnet copiado (298), pasta vigiada (306).
  4. Fora da janela: Dock (315), barra de menus (303), aviso ao terminar (296), abrir no login (304), impedir o sono (305). Antes, desenhar no chat a etiqueta do Dock e conferir se ela troca o ícone de vidro por uma imagem do app.
  5. Rede e detalhes: porta acessível com UPnP e NAT-PMP (300), VPN (301), trackers (302), detalhes do torrent (309).
- Expansões, só depois do core 100%: busca de mídia dentro do app (GUI-312).

## Uso do Gui (entrevista de 04/12 e 05/12)

- Baixa filmes e séries, música e álbuns, programas e jogos. Os torrents chegam por link magnet no navegador.
- Ciclo: escolhe os arquivos, assiste ou usa, semeia um tempo e apaga. Abre a janela para adicionar e escolher arquivos, ver se terminou, acompanhar a velocidade e fazer faxina.
- Escolhe por grupo: episódios de uma temporada, discos ou faixas de um álbum.
- Assiste no Mac, num player, e na TV ou em outro aparelho.
- Semeou o bastante quando devolveu o que recebeu (razão 1). Ao apagar, guardar ou não os arquivos depende do item.
- Olha a velocidade sobretudo no ícone do Dock, como faz no Folx.

## Decisões que pesam agora

- Ferramentas (Gui, 06/12): depois do reset de segunda, o Correnteza passa para o Claude Code, pelo projeto com coordenador "Correnteza (coordenador)". O teste mostrou que outros modelos executam bem interfaces planejadas no chat. Revisão de outra família como nos outros projetos. Falta registrar em docs/decisoes.md (substitui a entrada de 05/12 sobre ferramentas) na COR-19.
- Uso (Gui, 07/12): o Maré não cria telemetria própria. O Analise mede por um cliente Swift comum; quando existir, listamos os eventos (em espera no "a construir").
- Coordenador (gestão, 06/12): o chat escreve na issue uma meta curta (o que entregar, o que não mexer, como conferir, Closes GUI-n), o Gui cola no coordenador. Para compilar, testar e medir no Mac, a thread usa uma sessão do Claude Code no Mac pelo Remote Control, que o Gui inicia na pasta do repo; o chat avisa quando a meta precisa do Mac.
- Lacunas da COR-17 decididas pelo chat (06/12), para a COR-19: a marca da barra lateral mostra "Maré Debug" no Debug; a marca fica só com as duas formas, sem quadrado de fundo; no estreito, nome e velocidade na primeira linha e estado na segunda, com as ações ao passar o mouse no lugar da velocidade; o devolvido pausado mantém "Pausado · razão 2,4 · 5,9 GB"; o Finder mostra "Maré" com nome de exibição localizado, mantendo o arquivo sem acento.
- Nome (Gui, 05/12): **Maré**. Forma interna sem acento ("mare") em bundle, binário e arquivos; Correnteza fica como codinome do repositório e das pastas.
- Repaginação (Gui, 05/12 e 06/12): Lua cheia com o gráfico da Linha d'água; conceito com carta branca pelo ciclo (Chegando, Prontos, Devolvidos), faxina como folha, glifo de anel e lua, barra lateral mantida para expansão, ícone Maré cheia. Adicionar, Dock e barra de menus do canvas de 04/12 guiam as etapas 3 e 4.
- Semáforo e topo da janela (chat, 06/12): recuo do Uai e do BFO; no estreito e sem barra lateral, os controles alinham ao eixo do semáforo. Borda só nativa.
- Iterar sobre o MVP, sem refazer; core 100% antes de expansão (Gui, 04/12).
- Leveza (Gui, 05/12): cada feature da forma mais eficiente possível, sem cortar feature. Buscar o jeito mais barato e medir.
- Semear até o Gui sair pelo menu: fechar a janela não encerra o app nem o motor (Gui, 04/12).
- Velocidade (Gui, 05/12): no ícone do Dock, recebimento e devolução, também com a janela fechada (GUI-315). Na barra de menus, ocultável por opção (GUI-303).
- Razão 1 (Gui, 04/12): marca como devolvido e segue semeando até o Gui apagar. Apagar: "Tirar da lista" e "Apagar com os arquivos", lado a lado, sem pergunta extra.
- Rejeitado (Gui, 04/12): acervo com cartões e filtros por tipo, a Fusão e a navegação no topo.
- As demais decisões (biblioteca, limites, porta, magnet no Debug, histórico de velocidade, lacunas da janela de 05/12) estão em docs/decisoes.md.

## Regras do chat

- Peso de cada achado: no AGENTS.md. O chat separa os achados antes de escrever a correção, com o porquê de cada um em uma linha para o Gui.
- Estudos conceituais no chat, como artefato, quando a prévia desenhada der conta: etiqueta do Dock antes da etapa 4. Antes de desenhar, ler o gosto visual do Gui.
- App nativo: metas que usam o Mac rodam de preferência à noite ou com o Gui fora; o chat avisa antes.
- Medições: alternar main e branch, carga de 1 minuto abaixo de 4, sem `nettop`, foco da janela igual em todas as rodadas, IDLEW do `top` em delta e pegada física do app. Há Debugs compilados em outras worktrees: conferir pelo caminho do executável.
- Revisões não fazem commit: o resultado vai num comentário no PR com "Refs GUI-n".
- Construção e correção: sem cópia, remendo ou `replace` de dependência.
- Features fecham quando a tela as mostra: PRs só do motor usam "Refs" para elas.
- Código das sessões: COR. Próxima a criar: COR-20.

## Onde

Repositório https://github.com/guilhermebayara/correnteza · PR 5 https://github.com/guilhermebayara/correnteza/pull/5 · pasta no Mac /Users/guibayara/Developer/correnteza · capturas da COR-17 /Users/guibayara/Developer/correnteza-capturas/cor-17 · conceito com carta branca (06/12, vale este) https://claude.ai/artifact/PmMYxotj8mgzhbaAQpmjBG · conceito de 04/12 (Adicionar4, MenuBar) https://claude.ai/artifact/YN8xCoSu3afVNK4McTSJmK · Linear: projeto Correnteza
