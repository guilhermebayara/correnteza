import SwiftUI

struct TorrentListView: View {
    @Environment(TorrentStore.self) private var store
    @State private var expanded: Set<String> = []
    let compact: Bool
    let sort: TorrentSort
    let onSelect: (String, Bool, [String]) -> Void
    let onCleanup: () -> Void

    var body: some View {
        let sections = store.sections(sortedBy: sort)
        let visibleTorrents = sections.flatMap(\.torrents)
        let ids = visibleTorrents.map(\.id)
        let allIDs = Set(store.torrents.map(\.id))
        let selection = store.selectedTorrentIDs
        let hasAnySelection = !selection.isEmpty

        Group {
            if allIDs.isEmpty {
                emptyQueue
            } else if visibleTorrents.isEmpty {
                let query = store.searchQuery
                Text(query.isEmpty
                     ? "Nenhum torrent em \(store.selectedFilter.rawValue)."
                     : "Nada encontrado para “\(query)”.")
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(sections.enumerated()), id: \.element.id) { index, section in
                            sectionHeader(section)
                                .padding(.top, index == 0 ? 4 : 16)
                                .padding(.bottom, 4)

                            ForEach(section.torrents) { torrent in
                                TorrentRowView(
                                    torrent: torrent,
                                    error: store.errorText[torrent.id],
                                    compact: compact,
                                    selected: selection.contains(torrent.id),
                                    hasAnySelection: hasAnySelection,
                                    expanded: expanded.contains(torrent.id),
                                    source: store.sources[torrent.id],
                                    onSelect: { onSelect(torrent.id, $0, ids) },
                                    onExpand: {
                                        if expanded.remove(torrent.id) == nil { expanded.insert(torrent.id) }
                                    },
                                    onChoose: { store.choosingTorrentID = torrent.id }
                                )
                                .id(torrent.id)
                                // A caixa de erro fica embaixo da linha do torrent (Ambas-Erro).
                                if torrent.status == .error, let error = store.errorText[torrent.id] {
                                    TorrentErrorBox(torrent: torrent, error: error)
                                        .padding(.leading, compact ? 12 : 54)
                                        .padding(.trailing, 12)
                                        .padding(.top, 2)
                                        .padding(.bottom, 8)
                                }
                                if expanded.contains(torrent.id), !torrent.files.isEmpty {
                                    TorrentFilesView(torrent: torrent, compact: compact)
                                }
                            }
                        }
                    }
                    .padding(.vertical, 8)
                    .padding(.horizontal, 12)
                }
                // O aviso de concluído e o painel da barra pedem para rolar até o item.
                .onChange(of: store.revealRequest, initial: true) { _, request in
                    guard let request else { return }
                    withAnimation(.easeOut(duration: 0.2)) {
                        proxy.scrollTo(request.torrentID, anchor: .center)
                    }
                    store.finishReveal(request)
                }
                }
            }
        }
        .frame(maxHeight: .infinity)
        .onChange(of: allIDs) { _, current in
            expanded.formIntersection(current)
        }
    }

    private func sectionHeader(_ section: CycleSection) -> some View {
        HStack(spacing: 8) {
            Text(section.stage.rawValue)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(WindowColor.text)
            Text(section.summaryText)
                .font(.system(size: 13))
                .monospacedDigit()
                .foregroundStyle(WindowColor.tertiary)
                .lineLimit(1)
            Spacer(minLength: 8)
            if section.stage == .returned {
                Button("Fazer faxina", action: onCleanup)
                    .buttonStyle(WindowButtonStyle(
                        height: 26,
                        fontSize: 12,
                        weight: .semibold,
                        horizontalPadding: 12,
                        fill: WindowColor.cleanupButton,
                        ink: WindowColor.send
                    ))
            }
        }
        .padding(.horizontal, 12)
    }

    private var emptyQueue: some View {
        VStack(spacing: 9) {
            Image(systemName: "arrow.down.to.line")
                .font(.system(size: 32))
                .foregroundStyle(WindowColor.tertiary)
                .accessibilityHidden(true)
            Text("Nenhum torrent na lista")
                .font(.system(size: 15, weight: .medium))
            Text("Clique num link magnet no navegador, arraste um arquivo .torrent para cá ou cole um link com Cmd-V.")
                .font(.system(size: 13))
                .foregroundStyle(WindowColor.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 340)
        }
        .padding(16)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background {
            RoundedRectangle(cornerRadius: 10)
                .strokeBorder(WindowColor.secondaryEdge, style: StrokeStyle(dash: [5, 4]))
        }
        .padding(20)
    }
}

struct TorrentSelectionBar: View {
    @Environment(TorrentStore.self) private var store
    @State private var isApplying = false

    var body: some View {
        let selection = store.selectedTorrents
        if !selection.isEmpty {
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
        let label = count == 1 ? "selecionado" : "selecionados"
        return "\(count) \(label) · \(Formatters.bytes(totalBytes))"
    }

    private func actions(_ selection: [Torrent], allPaused: Bool) -> some View {
        HStack(spacing: 8) {
            Button(allPaused ? "Retomar" : "Pausar") {
                apply(to: selection) { torrent in
                    if allPaused { await store.resume(torrent) }
                    else if torrent.status != .paused { await store.pause(torrent) }
                }
            }
            .buttonStyle(WindowButtonStyle.secondary())

            Button("Tirar da lista") {
                applyRemoval(deleteFiles: false)
            }
            .buttonStyle(WindowButtonStyle.secondary())

            Button("Apagar com os arquivos") {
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
            Text("\(torrent.name) parou")
                .font(.system(size: 13, weight: .semibold))
            Text(error.explanation)
                .font(.system(size: 12))
                .lineSpacing(3)
                .foregroundStyle(WindowColor.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 4)
            HStack(spacing: 8) {
                if torrent.error?.canLocate == true {
                    Button("Localizar pasta…") { locate() }
                        .buttonStyle(WindowButtonStyle(height: 26, fontSize: 12, weight: .semibold, horizontalPadding: 12,
                                                       fill: WindowColor.primaryButton, ink: WindowColor.primaryButtonText))
                }
                Button("Tentar de novo") { Task { await store.resume(torrent) } }
                    .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                Button("Verificar de novo") { Task { await store.verify(torrent) } }
                    .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                    .disabled(!torrent.hasMetadata)
            }
            .padding(.top, 12)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, 14)
        .padding(.horizontal, 16)
        .background(WindowColor.rgb(0x1d1614), in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.rgb(0x4a2a25)) }
    }

    /// Localizar pasta (Ambas-Painel): painel do Finder na última pasta conhecida, ou na
    /// mais próxima que existe; o motor confere o que já baixou e retoma.
    private func locate() {
        let request = LocateRequest(torrent: torrent)
        guard let chosen = FolderDisplay.choose(
            startingAt: request.startPath,
            message: request.message,
            prompt: "Usar esta pasta"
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
        "Onde está a pasta “\(folderName)”?\nEscolha a pasta que tem os arquivos. O Maré confere o que já baixou e continua de onde parou."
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
