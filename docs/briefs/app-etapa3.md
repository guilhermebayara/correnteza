# Brief: app da etapa 3 (Claude no Mac)

Claude · Opus · esforço alto · interface nova a partir do conceito, com bastante estado (folha, espera, Ajustes, FSEvents); Opus é o modelo da regra para construção e interface.

Começa depois que o PR do motor (brief `codex-motor-etapa3.md`) estiver na `main`, porque usa o contrato novo do `SPEC.md`.

## Fontes

- Decisões de 10/12 em `docs/decisoes.md` ("conceito da etapa 3"), que valem sobre qualquer leitura das telas.
- Telas em `docs/conceito-etapa3/` (cópia do canvas https://claude.ai/artifact/B7ZzRCfuCwTWanoVY37BRb): `B-Folha`, `B-Lista`, `A-Arrastar`, `Ambas-Erro`, `Ambas-Painel`, `B-Ajustes`. Cores e tipografia da janela em `docs/conceito.md`.
- Toda ação de Finder usa o próprio Finder: `NSOpenPanel` para escolher pasta e para Localizar pasta (com a mensagem e o botão do conceito), `NSWorkspace` para mostrar no Finder. O `Ambas-Painel` mostra só o texto e o comportamento; o painel é o do sistema.

## O que construir

1. Folha Adicionar nova no lugar de `AddMagnetSheet`: arquivos por grupo (pastas do torrent), caixa de três estados no grupo, grupos recolhíveis, "Marcar tudo" e "Nada", "Vai baixar N arquivos, X GB" em azul, "Baixar em ordem", "Salvar em" pelo painel do Finder, o aviso de incompletos com link para Ajustes quando a opção está ligada, espaço livre do volume e Cancelar e Baixar. Baixar manda a seleção pelo `PUT .../files`.
2. Toda entrada (magnet do navegador, `.torrent` aberto, arrastado ou da pasta vigiada, Cmd-V) chama o motor com `awaitSelection: true`. Linha de Chegando em espera com o glifo próprio, "Escolha o que baixar · N arquivos · X GB" (ou "Da pasta vigiada · escolha o que baixar · ...") e o botão "Escolher arquivos", que abre a folha. O cabeçalho de Chegando conta "N esperam escolha". Status `moving` aparece em Chegando com texto curto do motor; se o conceito não tiver texto para ele, pare e pergunte.
3. Caixa de erro: "Localizar pasta…" como botão principal só em `missing_folder` e `volume_offline`, painel do Finder aberto em `lastKnownPath` ou na pasta existente mais próxima, botão "Usar esta pasta", e `PUT .../location`. "Mostrar no Finder" sem arquivo abre a pasta existente mais próxima do destino.
4. Arrastar: véu do `A-Arrastar` sobre a área da lista, para `.torrent` e para texto de magnet, em qualquer filtro e na janela estreita, no lugar do `ExistingTorrentDrop` atual.
5. Cmd-V na janela abre a folha com o link. A folha para de ler a área de transferência sozinha ao abrir, e o botão "Colar da área de transferência" sai.
6. Janela de Ajustes (Cmd-vírgula) do `B-Ajustes`: Downloads (Salvar em e Incompletos com o interruptor, gravados no motor pelo `PATCH /settings`) e Pasta vigiada (interruptor, pasta e o destino do `.torrent` depois de adicionado: Lixeira, fica, ou subpasta "Adicionados"), gravados nas preferências do app. Pasta vigiada começa desligada.
7. Pasta vigiada por FSEvents, só com o interruptor ligado, com o comentário `// Roda sozinho:` e linha nova na tabela de laços do `AGENTS.md`. Um `.torrent` novo na pasta entra em espera; depois do motor aceitar, o arquivo segue a opção escolhida. Não reprocessa o mesmo arquivo.

## Aceite

`./scripts/test.sh` inteiro, testes novos do app para a folha (contagem e três estados), para o Cmd-V sem leitura automática e para a pasta vigiada (arquivo novo entra uma vez e vai para a Lixeira). Prévia com `./scripts/previa.sh` e capturas de cada tela em `/Users/guibayara/Developer/correnteza-capturas/etapa3/`, para o Gui comparar com o conceito. Linha no `CHANGELOG.md`. Decisão de interface que o conceito não cobre para a mudança naquele ponto e volta como pergunta.
