# Painel: Correnteza (app Maré)

Situação, decisões que pesam agora, regras do projeto e onde. A fila está em docs/a-construir.md. Regras comuns em https://github.com/guilhermebayara/gestao (painel-gestao.md). Quem escreve aqui é o coordenador do Maré, no Claude Code, a cada merge ou decisão.
Atualizado: 11/12 (etapa 4 na main: PR 32).

Prioridade: a menor de todas (Gui, 04/12). Avança nas brechas. Ainda em definição se vira produto (Gui, 05/12).

## Situação

- Cliente de torrent nativo para Mac: app em SwiftUI (macOS 14+) que sobe um motor em Go (anacrolix/torrent v1.64.0 original) como processo separado em 127.0.0.1 com token. Estado em state.json; API e eventos em SPEC.md.
- O Gui ainda não usa o app no dia a dia; hoje usa o Folx. Vai instalar o app de uso em /Applications com `./scripts/instalar.sh` quando o core estiver bom.
- Na main: fundação (PR 1), motor (PR 2), ajustes do motor (PR 3), janela principal (PR 4), Maré com a janela no conceito Ciclo (PR 5, `967a560`), painel no repositório (PR 6), medição de uso pelo Analise (PR 8), registro do ícone Nácar (PR 9) a COR-19 (PR 10, `e7b4189`) as lacunas de interface da COR-17 (COR-20, PR 11), apagar com os arquivos para a Lixeira (PR 15, `e3f0f95`) a API local do motor (PR 17, `413b0cd`) e o token do motor pelo stdin, fora do `ps` (PR 19, `073888c`, feito pelo Codex no Mac e revisado pelo Claude) e o ícone Nácar montado no `Mare.icon` (PR 21, prévias dos seis modos aprovadas pelo Gui em 10/12) e o motor da etapa 3 (PR 24, `60463c0`, Codex Astra High revisado pelo Claude): escolha antes de baixar, pasta de incompletos com mover ao concluir e Localizar pasta.
- COR-18, revisão do PR 5, sem achado de ação imediata. A COR-19 corrigiu os achados: apagar com os arquivos recusa com o disco desconectado, a faxina confere a etapa e junta as falhas, e lista só os devolvidos visíveis na busca (Gui, 07/12). Testado no Mac: Go 38/38, app 34/34.
- Apagar com os arquivos vai para a Lixeira do macOS (Gui, 09/12, decisões): o motor lista o que conferiu e o app move. Sete leituras do Codex; a sétima voltou limpa. Testado no Mac: Go 94/94 e app 41/41 com os dois PRs juntos. Ao retomar, o motor reabre o armazenamento do torrent, e um arquivo do destino com mais de um link físico é recusado.
- Etapa 3 na main (conceito de 10/12, https://claude.ai/artifact/B7ZzRCfuCwTWanoVY37BRb): PRs 24, 26 e 27. Etapa 4 na main (conceito de 10/12, https://claude.ai/artifact/9FChhGyjdeAAzDx6WJ7spi): PR 32 (`63eca8a`), capturas vistas pelo Gui, com a linha nos Ajustes quando o sistema nega o selo. Próximo: os pedidos de 11/12.
- Plano do core (Gui, 05/12): cinco etapas de construção, cada uma seguida de revisão, salvo decisão do Gui caso a caso:
  1. Motor: na main.
  2. Janela principal: na main; Maré e conceito Ciclo no PR 5.
  3. Adicionar (na main, 10/12): folha Adicionar4, pasta ao adicionar e mover ao concluir (com Localizar pasta), arrastar e magnet copiado, pasta vigiada.
  4. Fora da janela (na main, 11/12): Dock, barra de menus, aviso ao terminar, abrir no login, impedir o sono.
  5. Rede e detalhes: porta acessível com UPnP e NAT-PMP, VPN, trackers, detalhes do torrent.
- Expansões, só depois do core 100%: busca de mídia dentro do app e link direto no lugar do Folx.

## Uso do Gui (entrevista de 04/12 e 05/12)

- Baixa filmes e séries, música e álbuns, programas e jogos. Os torrents chegam por link magnet no navegador.
- Ciclo: escolhe os arquivos, assiste ou usa, semeia um tempo e apaga. Abre a janela para adicionar e escolher arquivos, ver se terminou, acompanhar a velocidade e fazer faxina.
- Escolhe por grupo: episódios de uma temporada, discos ou faixas de um álbum.
- Assiste no Mac, num player, e na TV ou em outro aparelho.
- Semeou o bastante quando devolveu o que recebeu (razão 1). Ao apagar, guardar ou não os arquivos depende do item.
- Olha a velocidade sobretudo no ícone do Dock, como faz no Folx.

## Decisões que pesam agora

- Ferramentas (Gui, 07/12): o Maré está no Claude Code pelo coordenador desde o reset de 07/12. Compilar e testar no Xcode usa o Remote Control no Mac, com aviso antes. Revisão de outra família pelo prompt em docs/revisoes/. Registro em docs/decisoes.md.
- Pedidos de 11/12 (Gui): app em português do Brasil e inglês britânico pelo sistema; item da barra de menus ocultável; Adicionar abre o painel do Finder; Cmd-V com magnet adiciona direto.
- Uso (Gui, 07/12): o Maré não cria telemetria própria. O Analise mede por um cliente Swift comum; quando existir, listamos os eventos (em espera no "a construir").
- Versão (Gui, 08/12): **0.1.0**, em 0.x até o uso diário; cada rodada de produção com funcionalidade nova sobe a MENOR, e a 1.0 é a primeira com nome. Série de nomes da MAIOR: praias do Brasil. Regra comum na seção "Versões" do painel-gestao.md. A 1.0 se chama **Arpoador** e é a primeira rodada de produção, com o Horizonte na `main` e o app na pasta Aplicativos; só torrent, e a etapa 5 vira 1.1 (Gui, 12/12).
- Nome (Gui, 05/12): **Maré**. Forma interna sem acento ("mare") em bundle, binário e arquivos; Correnteza fica como codinome do repositório e das pastas.
- Repaginação (Gui, 05/12 e 06/12): Lua cheia com o gráfico da Linha d'água; conceito com carta branca pelo ciclo (Chegando, Prontos, Devolvidos), faxina como folha, glifo de anel e lua, barra lateral mantida para expansão, ícone Maré cheia. Adicionar, Dock e barra de menus do canvas de 04/12 guiam as etapas 3 e 4.
- Semáforo e topo da janela (06/12): recuo do Uai e do BFO; no estreito e sem barra lateral, os controles alinham ao eixo do semáforo. Borda só nativa.
- Iterar sobre o MVP, sem refazer; core 100% antes de expansão (Gui, 04/12).
- Leveza (Gui, 05/12): cada feature da forma mais eficiente possível, sem cortar feature. Buscar o jeito mais barato e medir.
- Semear até o Gui sair pelo menu: fechar a janela não encerra o app nem o motor (Gui, 04/12).
- Velocidade (Gui, 05/12): no ícone do Dock, recebimento e devolução, também com a janela fechada. Na barra de menus, ocultável por opção, e desde 11/12 o item inteiro também.
- Razão 1 (Gui, 04/12): marca como devolvido e segue semeando até o Gui apagar. Apagar: "Tirar da lista" e "Apagar com os arquivos", lado a lado, sem pergunta extra.
- Rejeitado (Gui, 04/12): acervo com cartões e filtros por tipo, a Fusão e a navegação no topo.
- As demais decisões (biblioteca, limites, porta, magnet no Debug, histórico de velocidade, lacunas da janela de 05/12) estão em docs/decisoes.md.

## Regras do projeto

- Peso de cada achado: no AGENTS.md. O coordenador separa os achados antes da correção, com o porquê de cada um em uma linha para o Gui.
- Conceito visual e estudo grande vêm do projeto de chats, com o link do artefato escolhido.
- Mac: compilar, rodar, testar e medir passa pela sessão do Claude Code no Mac pelo Remote Control, que o Gui inicia com `claude rc` em /Users/guibayara/Developer/correnteza. O coordenador avisa antes; de preferência à noite ou com o Gui fora.
- Medições: alternar main e branch, carga de 1 minuto abaixo de 4, sem `nettop`, foco da janela igual em todas as rodadas, IDLEW do `top` em delta e pegada física do app. Há Debugs compilados em outras worktrees: conferir pelo caminho do executável.
- Revisões não fazem commit: o resultado vai num comentário no PR.
- Construção e correção: sem cópia, remendo ou `replace` de dependência.
- Uma feature só sai do "a construir" quando a tela a mostra; PR só do motor deixa a linha aberta.
- Código dos trabalhos: COR, para nomear thread e branch. Próximo: COR-21.

## Onde

Repositório https://github.com/guilhermebayara/correnteza · PR 5 https://github.com/guilhermebayara/correnteza/pull/5 · pasta no Mac /Users/guibayara/Developer/correnteza · capturas da COR-17 /Users/guibayara/Developer/correnteza-capturas/cor-17 · conceito com carta branca (06/12, vale este) https://claude.ai/artifact/PmMYxotj8mgzhbaAQpmjBG · conceito de 04/12 (Adicionar4, MenuBar) https://claude.ai/artifact/YN8xCoSu3afVNK4McTSJmK · Linear, só leitura: projeto Correnteza (https://linear.app/gui-bayara, time GUI)
