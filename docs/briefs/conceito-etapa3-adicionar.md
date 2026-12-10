# Brief para o projeto de chats: conceito da etapa 3 (Adicionar)

Resolvido em 10/12: conceito escolhido em https://claude.ai/artifact/B7ZzRCfuCwTWanoVY37BRb, decisões em docs/decisoes.md (10/12, "conceito da etapa 3").

Para levar ao projeto "Gestão de projetos", nos chats. Recomendação de modelo para o chat: Fable com esforço alto, porque é conceito visual com muita decisão solta, o caso em que o ferramentas.md põe o Fable.

## O que já vale

- Conceito da janela (06/12, vale este): https://claude.ai/artifact/PmMYxotj8mgzhbaAQpmjBG, resumido em `docs/conceito.md` (cores, tipografia, ciclo Chegando, Prontos e Devolvidos, caixas de erro).
- Canvas de 04/12 com a folha Adicionar4 e a barra de menus: https://claude.ai/artifact/YN8xCoSu3afVNK4McTSJmK#artboard-Adicionar4. A folha Adicionar4 guia a etapa 3 (painel, "Repaginação"), mas foi desenhada na paleta antiga e antes do Ciclo.
- Decisões que pesam: Lua cheia e conceito Ciclo; barra lateral mantida; borda só nativa; leveza (nada consome recurso sem motivo, vigiar por evento do sistema e nunca por varredura); macOS 14 ou superior, SwiftUI.
- Uso do Gui: os torrents chegam por link magnet no navegador; ele escolhe por grupo (episódios de uma temporada, discos ou faixas de um álbum); assiste no Mac e na TV.

## O que o app tem hoje

- Folha "Adicionar Magnet Link" (`app/Sources/Views/AddMagnetSheet.swift`), no visual antigo do sistema: campo do link, já preenchido se houver magnet na área de transferência, botão "Colar da área de transferência", campo "Pasta de destino" com "Escolher...", e Cancelar e Adicionar. Não mostra os arquivos: a escolha de arquivos acontece depois, na lista.
- Arrastar um `.torrent` para a janela adiciona (`ExistingTorrentDrop.swift`), com um contorno tracejado na cor de destaque do sistema e o texto "Solte o arquivo .torrent para adicionar", fora das cores do Ciclo. Arrastar o texto de um magnet não funciona.
- Clique em magnet no navegador e duplo clique em `.torrent` chegam pelo `AppDelegate` e adicionam.
- Caixa de erro por item ("<nome> parou", explicação, "Tentar de novo" e "Verificar de novo") para `volume_offline`, `missing_folder`, `disk_full` e `other`.
- Não existe janela de Ajustes. A pasta padrão só aparece como valor inicial da folha.

## O que o conceito precisa resolver

### 1. Folha Adicionar e pasta

- A folha Adicionar4 no visual do Ciclo: escolha dos arquivos por grupo, "Baixar em ordem", "Salvar em", Cancelar e Baixar.
- Como a folha se comporta com um magnet enquanto os metadados ainda não chegaram (pode levar segundos ou minutos): espera na folha, entra na lista como "Buscando informações" e pede a escolha depois, ou outro caminho.
- Mover ao concluir: baixar numa pasta de incompletos e mover para a pasta final ao terminar. Decidir se existe, se liga por item na folha ou como padrão, e onde se escolhe a pasta de incompletos.
- "Localizar pasta" na caixa de erro de pasta sumida ou disco desconectado: o lugar do botão ao lado de "Tentar de novo" e "Verificar de novo", e o que o painel do Finder pede.
- "Mostrar no Finder" de um item sem arquivo baixado e sem pasta de destino.

### 2. Arrastar e magnet copiado

- O retorno visual ao arrastar um `.torrent` ou o texto de um magnet para a janela, nas cores do Ciclo.
- Magnet na área de transferência ao abrir ou ativar o app: oferecer adicionar como (uma faixa discreta, abrir a folha direto, ou nada até o Cmd-V), e como não insistir no mesmo link.

### 3. Pasta vigiada

- Onde se liga e se escolhe a pasta (Downloads por padrão), já que o app não tem Ajustes. Se a resposta for uma janela de Ajustes, ela vale também para a pasta padrão e para as opções que vêm na etapa 4.
- O que acontece com um `.torrent` que aparece na pasta: entra direto com todos os arquivos, ou abre a folha para escolher.
- O que acontece com o arquivo `.torrent` depois que entra (fica, vai para a Lixeira ou para uma subpasta).

## Fora deste conceito

Ícone do Dock, barra de menus, aviso ao terminar e abrir no login são da etapa 4 e têm conceito próprio (etiqueta do Dock antes).

## O que volta para o coordenador

O link do artefato escolhido e uma decisão por ponto (1, 2 e 3), escritos para colar no coordenador do Maré. Ponto sem desenho volta como pergunta, e a construção para nele.
