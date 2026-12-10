# Brief para o projeto de chats: conceito da etapa 4 (Fora da janela)

Resolvido em 10/12: conceito escolhido em https://claude.ai/artifact/9FChhGyjdeAAzDx6WJ7spi, decisões em docs/decisoes.md (10/12, "conceito da etapa 4").

Para levar ao projeto "Gestão de projetos", nos chats. Recomendação de modelo para o chat: Fable com esforço alto, porque é conceito visual com muita decisão solta e uma dúvida técnica sobre o ícone, o caso em que o ferramentas.md põe o Fable.

## O que já vale

- Conceito da janela (06/12): https://claude.ai/artifact/PmMYxotj8mgzhbaAQpmjBG, resumido em `docs/conceito.md` (cores: recebimento azul `#86A8F5`, devolução luar `#EADCBC`).
- Conceito da etapa 3 (10/12): https://claude.ai/artifact/B7ZzRCfuCwTWanoVY37BRb, com a janela de Ajustes (`B-Ajustes`), que a etapa 4 usa.
- Canvas de 04/12 com a barra de menus: https://claude.ai/artifact/YN8xCoSu3afVNK4McTSJmK#artboard-MenuBar. Guia a etapa 4 (painel, "Repaginação"), mas está na paleta antiga e antes do Ciclo.
- Ícone Nácar montado em 10/12 (PR 21), com vidro do macOS (Icon Composer, modos escuro, claro, tingido e transparente).
- Decisões que pesam: fechar a janela não encerra o app nem o motor, que seguem semeando até sair pelo menu; velocidade no ícone do Dock, recebimento e devolução, também com a janela fechada (Gui, 05/12); na barra de menus, ocultável por opção; toda ação de Finder usa o próprio Finder (Gui, 10/12); leveza: nada atualiza mais do que o dado muda, e nada roda sem transferência.
- Uso do Gui: olha a velocidade sobretudo no ícone do Dock, como faz no Folx.

## O que o app tem hoje

- Aviso do macOS quando um download termina (`NotificationManager`), também com a janela fechada. Clicar no aviso não faz nada além de trazer o app.
- Janela de Ajustes (Cmd-vírgula) com Downloads e Pasta vigiada.
- Modo leve no painel de velocidade da janela.
- Sem ícone na barra de menus, sem etiqueta no Dock, sem abrir no login e sem impedir o sono.

## O que o conceito precisa resolver

### 1. Velocidade no ícone do Dock

- A etiqueta: o que mostra (recebimento e devolução, só um, unidade), onde fica sobre o ícone e quando aparece (só com transferência).
- A dúvida técnica que o desenho precisa respeitar: o selo do sistema (`badgeLabel`) mantém o ícone de vidro, mas só mostra um texto curto no círculo vermelho; desenhar sobre o ícone (`NSDockTile.contentView`) troca o ícone de vidro por uma imagem comum do app, que deixa de acompanhar os modos claro, escuro e tingido. O coordenador confere isso no Mac antes de construir; o conceito escolhe entre as duas saídas ou propõe outra.

### 2. Ícone e painel na barra de menus

- O ícone e a velocidade ao lado dele, com a opção de esconder a velocidade (onde se liga: Ajustes ou o próprio painel).
- O painel no visual do Ciclo, partindo do `MenuBar` de 04/12: velocidades, gráfico curto, itens chegando, devolvidos prontos para a faxina, modo leve, abrir a janela e sair.

### 3. Aviso quando um download termina

- O que acontece ao clicar no aviso (por exemplo mostrar o arquivo no Finder ou abrir a janela no item) e se o aviso ganha botões.

### 4. Abrir no login e impedir o sono

- Onde ficam nos Ajustes e os textos.
- Impedir o sono só enquanto há download: se a pessoa vê em algum lugar que o Mac está sendo mantido acordado.

## Fora deste conceito

Porta com UPnP e NAT-PMP, VPN, trackers e detalhes do torrent são da etapa 5.

## O que volta para o coordenador

O link do artefato escolhido e uma decisão por ponto (1 a 4), escritos para colar no coordenador do Maré. Ponto sem desenho volta como pergunta, e a construção para nele.
