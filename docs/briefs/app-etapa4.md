# Brief: etapa 4 (Claude no Mac)

Claude · Opus · esforço alto · interface nova a partir do conceito, com laços que rodam com a janela fechada (selo, barra de menus, sono); Opus é o modelo da regra para construção e interface.

## Fontes

- Decisões de 10/12 em `docs/decisoes.md` ("conceito da etapa 4"), que valem sobre qualquer leitura das telas.
- Telas em `docs/conceito-etapa4/` (cópia do canvas https://claude.ai/artifact/9FChhGyjdeAAzDx6WJ7spi): `A-Barra` (item da barra), `B-Barra` (painel, sem o interruptor de velocidade), `B-Aviso`, `A-Ajustes`. Cores e tipografia em `docs/conceito.md`. A janela de Ajustes já existe (`SettingsView.swift`).
- Toda ação de Finder usa o próprio Finder (`NSWorkspace`).

## O que construir

0. Antes de tudo, conferir no Mac se o `badgeLabel` com "↓9,8 ↑1,1" aparece inteiro. Se cortar, seguir a regra das decisões (só o que baixa, ou só o que devolve) e registrar o que viu no PR.
1. Selo do Dock com o formato das decisões, atualizado só quando o texto muda, também com a janela fechada.
2. Item da barra de menus com o glifo da lua e linha d'água em modelo do sistema (template), sempre presente, com a velocidade ao lado só enquanto há transferência e se o ajuste estiver ligado. Painel do `B-Barra` sem o interruptor de velocidade: velocidades, linha d'água de 10 minutos, Chegando com barras, uma linha para Prontos e uma para Devolvidos com "Fazer faxina", Modo leve, linha do Mac acordado só quando ativa, "Abrir o Maré" e "Sair e parar de semear". Clicar num item abre a janela nele.
3. Aviso de download concluído do `B-Aviso`: título, corpo, clique no corpo abrindo a janela com o item marcado em Prontos (e a lista rolando até ele, ou sem marca se o item sumiu), botões "Abrir" e "Mostrar no Finder".
4. Seção "Fora da janela" nos Ajustes, depois de Pasta vigiada, com os três interruptores e os textos do `A-Ajustes`, ligados por padrão. Abrir no login por `SMAppService`, abrindo sem janela. Manter acordado por asserção de energia do sistema só enquanto algo está chegando (a tela pode apagar), solta quando nada baixa.
5. Velocidade com a janela fechada: hoje o app só lê velocidades pelo stream `full`, que fecha com a janela. Se precisar, acrescente ao motor um modo leve do stream (por exemplo `mode=totals`, só os totais de recebimento e devolução, emitido pelo amostrador que já roda durante a transferência, e nada sem transferência), com `SPEC.md` e teste Go. O painel aberto pode usar o `full` enquanto estiver visível.

Leveza: cada laço novo leva o comentário `// Roda sozinho:` e uma linha na tabela de laços do `AGENTS.md`. Nada atualiza sem transferência. Medir CPU e despertares do app com a janela fechada e só semeando, contra a tabela de alarme do `AGENTS.md`, e trazer o número no PR.

## Aceite

`./scripts/test.sh` inteiro, testes do formato do selo (0,1, 9,9, 10, só devolvendo, sem transferência), do texto do aviso e do ajuste de sono. Prévia com `./scripts/previa.sh` e capturas do Dock com selo, da barra com e sem velocidade, do painel, do aviso e dos Ajustes em `/Users/guibayara/Developer/correnteza-capturas/etapa4/`. Linha no `CHANGELOG.md`. Decisão de interface que o conceito não cobre para a mudança naquele ponto e volta como pergunta.
