import SwiftUI

/// Lista da Horizonte: grupos por etapa (Chegando, Prontos, Devolvidos), cada um num cartão
/// com o cabeçalho acima. A linha que muda de etapa desliza até o grupo novo e fica
/// realçada por um segundo.
struct TorrentListView: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded: Set<String> = []
    @State private var highlighted: Set<String> = []
    @State private var knownStages: [String: CycleStage] = [:]
    @Namespace private var rows
    let compact: Bool
    let sort: TorrentSort
    let onSelect: (String, [String]) -> Void
    let onCleanup: () -> Void
    let onAdd: () -> Void

    var body: some View {
        let sections = store.sections(sortedBy: sort)
        let visibleTorrents = sections.flatMap(\.torrents)
        let ids = visibleTorrents.map(\.id)
        let allIDs = Set(store.torrents.map(\.id))
        let selection = store.selectedTorrentIDs
        let stageSignature = visibleTorrents.map { "\($0.id):\($0.cycleStage.rawValue)" }

        Group {
            if allIDs.isEmpty {
                EmptyQueueView(onAdd: onAdd)
                    .transition(.opacity)
            } else if visibleTorrents.isEmpty {
                EmptyFilterView(filter: store.selectedFilter, query: store.searchQuery, others: allIDs.count)
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(sections) { section in
                                sectionHeader(section)
                                VStack(spacing: 0) {
                                    ForEach(Array(section.torrents.enumerated()), id: \.element.id) { index, torrent in
                                        if index > 0 { WindowDivider() }
                                        row(torrent, selection: selection, ids: ids)
                                    }
                                }
                                .background(WindowColor.group, in: RoundedRectangle(cornerRadius: 10))
                                .clipShape(RoundedRectangle(cornerRadius: 10))
                                .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.divider) }
                            }
                        }
                        .padding(.leading, 14)
                        .padding(.trailing, 16)
                        .padding(.bottom, 14)
                        .animation(stageAnimation, value: stageSignature)
                    }
                    // O aviso de concluído e o painel da barra pedem para rolar até o item.
                    .onChange(of: store.revealRequest, initial: true) { _, request in
                        guard let request else { return }
                        withAnimation(Motion.unlessReduced(.easeOut(duration: 0.2), reduceMotion)) {
                            proxy.scrollTo(request.torrentID, anchor: .center)
                        }
                        store.finishReveal(request)
                    }
                }
            }
        }
        .frame(maxHeight: .infinity)
        .animation(Motion.unlessReduced(.easeOut(duration: 0.2), reduceMotion), value: allIDs.isEmpty)
        .onChange(of: allIDs) { _, current in
            expanded.formIntersection(current)
        }
        .onChange(of: stageSignature, initial: true) { _, _ in
            noteStageChanges()
        }
    }

    private var stageAnimation: Animation? {
        reduceMotion ? Motion.fade : Motion.stageSlide
    }

    @ViewBuilder
    private func row(_ torrent: Torrent, selection: Set<String>, ids: [String]) -> some View {
        VStack(spacing: 0) {
            TorrentRowView(
                torrent: torrent,
                error: store.errorText[torrent.id],
                selected: selection.contains(torrent.id),
                highlighted: highlighted.contains(torrent.id),
                source: store.sources[torrent.id],
                onSelect: { onSelect(torrent.id, ids) },
                onChoose: { ChooserWindows.shared.open(torrentID: torrent.id, store: store) },
                onTogglePause: { Task { await store.togglePause(torrent) } },
                onRetry: { Task { await store.resume(torrent) } }
            )
            .contextMenu { TorrentContextMenu(torrent: torrent, expanded: $expanded) }
            // A caixa de erro fica embaixo da linha do torrent.
            if torrent.status == .error, let error = store.errorText[torrent.id] {
                TorrentErrorBox(torrent: torrent, error: error)
                    .padding(.leading, 12 + TorrentRowView.unitWidth + 10)
                    .padding(.trailing, 12)
                    .padding(.bottom, 10)
            }
            if expanded.contains(torrent.id), !torrent.files.isEmpty {
                TorrentFilesView(torrent: torrent, compact: compact)
                    .padding(.bottom, 6)
            }
        }
        .id(torrent.id)
        .matchedGeometryEffect(id: torrent.id, in: rows)
        .transition(reduceMotion ? .opacity : .asymmetric(
            insertion: .opacity.combined(with: .offset(y: -6)),
            removal: .opacity
        ))
    }

    /// Guarda a etapa de cada linha e realça por um segundo as que mudaram de grupo.
    private func noteStageChanges() {
        var moved: Set<String> = []
        var current: [String: CycleStage] = [:]
        for torrent in store.torrents {
            current[torrent.id] = torrent.cycleStage
            if let before = knownStages[torrent.id], before != torrent.cycleStage { moved.insert(torrent.id) }
        }
        knownStages = current
        guard !moved.isEmpty else { return }
        highlighted.formUnion(moved)
        // Roda sozinho: uma espera única de 1 s depois de uma mudança de etapa, sem repetir.
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(1))
            withAnimation(Motion.unlessReduced(.easeOut(duration: 0.6), reduceMotion)) {
                highlighted.subtract(moved)
            }
        }
    }

    private func sectionHeader(_ section: CycleSection) -> some View {
        HStack(spacing: 6) {
            Text(section.stage.title)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(WindowColor.text)
            Text(verbatim: section.summaryText)
                .font(.system(size: 12))
                .monospacedDigit()
                .foregroundStyle(WindowColor.secondary)
                .lineLimit(1)
            Spacer(minLength: 8)
            if section.stage == .returned {
                Button(tr("Fazer faxina", "Tidy up"), action: onCleanup)
                    .buttonStyle(WindowButtonStyle(
                        height: 22, fontSize: 12, weight: .medium, horizontalPadding: 10,
                        fill: WindowColor.cleanupButton, ink: WindowColor.send
                    ))
            }
        }
        .padding(.horizontal, 6)
        .padding(.top, 10)
        .padding(.bottom, 5)
    }
}

/// Menu de contexto da linha: as mesmas ações dos atalhos, sobre a seleção quando a linha
/// faz parte dela.
private struct TorrentContextMenu: View {
    @Environment(TorrentStore.self) private var store
    let torrent: Torrent
    @Binding var expanded: Set<String>

    var body: some View {
        let targets = store.selectedTorrentIDs.contains(torrent.id) ? store.selectedTorrents : [torrent]
        if torrent.awaitingSelection == true, torrent.status != .error {
            Button(tr("Escolher arquivos…", "Choose files…")) {
                ChooserWindows.shared.open(torrentID: torrent.id, store: store)
            }
            Divider()
        }
        if torrent.canOpen {
            Button(tr("Abrir", "Open")) { TorrentLocation.open(torrent) }
        }
        Button(tr("Mostrar no Finder", "Show in Finder")) { TorrentLocation.reveal(torrent) }
        if !torrent.files.isEmpty, !torrent.isAwaitingChoice {
            Button(expanded.contains(torrent.id) ? tr("Ocultar arquivos", "Hide files") : tr("Mostrar arquivos", "Show files")) {
                if expanded.remove(torrent.id) == nil { expanded.insert(torrent.id) }
            }
        }
        Divider()
        let allPaused = targets.allSatisfy { $0.status == .paused }
        Button(allPaused ? tr("Retomar", "Resume") : tr("Pausar", "Pause")) {
            Task { await store.setPaused(targets, paused: !allPaused) }
        }
        Divider()
        Button(tr("Tirar da lista", "Remove from list")) {
            Task { await store.remove(targets, deleteFiles: false) }
        }
        Button(tr("Apagar com os arquivos", "Delete with files")) {
            Task { await store.remove(targets, deleteFiles: true) }
        }
    }
}

/// Sem nenhum torrent: as formas de adicionar e o botão.
private struct EmptyQueueView: View {
    let onAdd: () -> Void

    var body: some View {
        VStack(spacing: 10) {
            TorrentGlyphView(state: TorrentGlyphState(kind: .metadata(returned: false)), size: 56, cut: WindowColor.content)
            Text(tr("Nenhum torrent por aqui", "No torrents yet"))
                .font(.system(size: 17, weight: .semibold))
                .padding(.top, 6)
            Text(tr(
                "Arraste um arquivo .torrent para esta janela, cole um link magnet com ⌘V ou clique em Adicionar. A escolha de arquivos abre na hora.",
                "Drag a .torrent file onto this window, paste a magnet link with ⌘V or click Add. The file choice opens straight away."
            ))
            .font(.system(size: 13))
            .foregroundStyle(WindowColor.secondary)
            .multilineTextAlignment(.center)
            .lineSpacing(3)
            .frame(maxWidth: 380)
            Button(tr("Adicionar…", "Add…"), action: onAdd)
                .buttonStyle(WindowButtonStyle.primary())
                .padding(.top, 8)
        }
        .padding(.horizontal, 40)
        .padding(.bottom, 40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// Filtro ou busca sem resultado: diz onde está o resto.
private struct EmptyFilterView: View {
    let filter: SidebarFilter
    let query: String
    let others: Int

    var body: some View {
        VStack(spacing: 8) {
            if query.isEmpty {
                TorrentGlyphView(state: glyph, size: 44, cut: WindowColor.content)
            }
            Text(verbatim: title)
                .font(.system(size: 15, weight: .semibold))
                .padding(.top, 6)
            if !query.isEmpty || others > 0 {
                Text(verbatim: detail)
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 360)
            }
        }
        .padding(.horizontal, 40)
        .padding(.bottom, 60)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var glyph: TorrentGlyphState {
        switch filter {
        case .arriving: return TorrentGlyphState(kind: .ready(ratio: 0.42, paused: false))
        case .ready: return TorrentGlyphState(kind: .arriving(progress: 0.5, paused: false, returned: false))
        case .returned, .all: return TorrentGlyphState(kind: .ready(ratio: 0.42, paused: false))
        }
    }

    private var title: String {
        if !query.isEmpty { return tr("Nada encontrado para “\(query)”", "Nothing found for “\(query)”") }
        switch filter {
        case .arriving: return tr("Nada chegando agora", "Nothing arriving right now")
        case .ready: return tr("Nada pronto agora", "Nothing ready right now")
        case .returned: return tr("Nada devolvido ainda", "Nothing given back yet")
        case .all: return tr("Nenhum torrent por aqui", "No torrents yet")
        }
    }

    private var detail: String {
        if !query.isEmpty { return tr("A busca olha os nomes em \(filter.title).", "The search looks at names in \(filter.title).") }
        let count = Formatters.count(others)
        let where_ = others == 1
            ? tr("1 torrent segue nos outros grupos.", "1 torrent is in the other groups.")
            : tr("\(count) torrents seguem nos outros grupos.", "\(count) torrents are in the other groups.")
        switch filter {
        case .arriving: return tr("Tudo o que você escolheu já chegou. ", "Everything you chose has arrived. ") + where_
        case .ready: return tr("Nenhum torrent está devolvendo abaixo da razão 1. ", "Nothing is below ratio 1. ") + where_
        case .returned: return tr("Quem chegar à razão 1 aparece aqui. ", "Anything that reaches ratio 1 shows up here. ") + where_
        case .all: return ""
        }
    }
}

struct TorrentSelectionBar: View {
    @Environment(TorrentStore.self) private var store
    @State private var isApplying = false

    var body: some View {
        let selection = store.selectedTorrents
        // Só com dois ou mais: uma linha sozinha usa o menu de contexto e os atalhos.
        if selection.count > 1 {
            let allPaused = selection.allSatisfy { $0.status == .paused }
            VStack(spacing: 0) {
                WindowDivider(color: WindowColor.fieldEdge)
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 8) {
                        Text(Self.summary(count: selection.count, totalBytes: selection.reduce(0) { $0 + $1.totalBytes }))
                            .font(.system(size: 13))
                            .monospacedDigit()
                            .foregroundStyle(WindowColor.buttonText)
                            .lineLimit(1)
                            .fixedSize()
                        Spacer(minLength: 8)
                        actions(selection, allPaused: allPaused)
                    }
                    HStack {
                        Spacer(minLength: 0)
                        actions(selection, allPaused: allPaused)
                    }
                }
                .padding(.horizontal, 16)
                .frame(height: 51)
            }
            .background(WindowColor.sidebar)
        }
    }

    static func summary(count: Int, totalBytes: Int64) -> String {
        let label = count == 1 ? tr("selecionado", "selected") : tr("selecionados", "selected")
        return "\(count) \(label) · \(Formatters.bytes(totalBytes))"
    }

    private func actions(_ selection: [Torrent], allPaused: Bool) -> some View {
        HStack(spacing: 8) {
            Button(allPaused ? tr("Retomar", "Resume") : tr("Pausar", "Pause")) {
                apply(to: selection) { torrent in
                    if allPaused { await store.resume(torrent) }
                    else if torrent.status != .paused { await store.pause(torrent) }
                }
            }
            .buttonStyle(WindowButtonStyle.secondary())

            Button(tr("Tirar da lista", "Remove from list")) {
                applyRemoval(deleteFiles: false)
            }
            .buttonStyle(WindowButtonStyle.secondary())

            Button(tr("Apagar com os arquivos", "Delete with files")) {
                applyRemoval(deleteFiles: true)
            }
            .buttonStyle(WindowButtonStyle.delete())
        }
        .fixedSize()
        .disabled(isApplying)
    }

    private func applyRemoval(deleteFiles: Bool) {
        guard !isApplying else { return }
        isApplying = true
        let selection = store.selectedTorrents
        Task {
            defer { isApplying = false }
            await store.removeSelected(selection, deleteFiles: deleteFiles)
        }
    }

    private func apply(to selection: [Torrent], action: @escaping @MainActor (Torrent) async -> Void) {
        guard !isApplying else { return }
        isApplying = true
        Task {
            defer { isApplying = false }
            // Só percorre os torrents desta ação e usa as respostas na ordem em que chegam.
            for torrent in selection { await action(torrent) }
        }
    }
}

private struct TorrentErrorBox: View {
    @Environment(TorrentStore.self) private var store
    let torrent: Torrent
    let error: TorrentErrorText

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(verbatim: tr("\(torrent.name) parou", "\(torrent.name) stopped"))
                .font(.system(size: 13, weight: .semibold))
            Text(verbatim: error.explanation)
                .font(.system(size: 12))
                .lineSpacing(3)
                .foregroundStyle(WindowColor.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 4)
            HStack(spacing: 8) {
                if torrent.error?.canLocate == true {
                    Button(tr("Localizar pasta…", "Locate folder…")) { locate() }
                        .buttonStyle(WindowButtonStyle.primary(height: 26, horizontalPadding: 12, fontSize: 12))
                }
                Button(tr("Tentar de novo", "Try again")) { Task { await store.resume(torrent) } }
                    .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                Button(tr("Verificar de novo", "Check again")) { Task { await store.verify(torrent) } }
                    .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                    .disabled(!torrent.hasMetadata)
            }
            .padding(.top, 12)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, 14)
        .padding(.horizontal, 16)
        .background(WindowColor.error.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.error.opacity(0.35)) }
    }

    /// Localizar pasta (Ambas-Painel): painel do Finder na última pasta conhecida, ou na
    /// mais próxima que existe; o motor confere o que já baixou e retoma.
    private func locate() {
        let request = LocateRequest(torrent: torrent)
        guard let chosen = FolderDisplay.choose(
            startingAt: request.startPath,
            message: request.message,
            prompt: tr("Usar esta pasta", "Use this folder")
        ) else { return }
        let base = request.base(for: chosen)
        Task { await store.locate(torrent, at: base.path) }
    }
}

/// O que o painel de Localizar pasta pergunta e o que vai para o motor.
struct LocateRequest: Equatable {
    /// Pasta que sumiu: a base do torrent no motor (`error.path` ou `lastKnownPath`).
    let missingBase: String
    /// Pasta do próprio torrent dentro da base, quando ele tem uma.
    let container: String?

    init(torrent: Torrent) {
        let errorPath = torrent.error?.path.flatMap { $0.isEmpty ? nil : $0 }
        let known = torrent.lastKnownPath.flatMap { $0.isEmpty ? nil : $0 }
        missingBase = errorPath ?? known ?? torrent.filesPath
        let hasContainer = torrent.files.count > 1 || torrent.files.first.map { $0.path != torrent.name } ?? false
        container = hasContainer ? torrent.name : nil
    }

    /// Nome da pasta que a pessoa procura no Finder.
    var folderName: String {
        container ?? FolderDisplay.name(missingBase)
    }

    var message: String {
        tr("Onde está a pasta “\(folderName)”?\nEscolha a pasta que tem os arquivos. O Maré confere o que já baixou e continua de onde parou.",
           "Where is the folder “\(folderName)”?\nChoose the folder with the files. Maré checks what it has already downloaded and carries on from there.")
    }

    /// O painel abre onde a pasta do torrent deveria estar, ou na mais próxima que existe.
    var startPath: String { missingBase }

    /// A pessoa escolhe a pasta do torrent; o motor recebe a base, que é a pasta de cima.
    func base(for chosen: URL) -> URL {
        if let container, chosen.lastPathComponent == container {
            return chosen.deletingLastPathComponent()
        }
        return chosen
    }
}
