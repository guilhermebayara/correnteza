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
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 2) {
                        ForEach(visibleTorrents.filter { $0.status == .error }) { torrent in
                            if let error = store.errorText[torrent.id] {
                                TorrentErrorBox(torrent: torrent, error: error)
                                    .padding(.horizontal, 4)
                                    .padding(.bottom, 6)
                            }
                        }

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
                                    onSelect: { onSelect(torrent.id, $0, ids) },
                                    onExpand: {
                                        if expanded.remove(torrent.id) == nil { expanded.insert(torrent.id) }
                                    }
                                )
                                if expanded.contains(torrent.id), !torrent.files.isEmpty {
                                    TorrentFilesView(torrent: torrent, compact: compact)
                                }
                            }
                        }
                    }
                    .padding(.vertical, 8)
                    .padding(.horizontal, 12)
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
        HStack(alignment: .top, spacing: 10) {
            Text("!")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(WindowColor.sidebar)
                .frame(width: 18, height: 18)
                .background(WindowColor.error, in: Circle())
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 7) {
                Text("\(torrent.name) parou")
                    .font(.system(size: 14, weight: .medium))
                Text(error.explanation)
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.rgb(0xe6cfc9))
                    .fixedSize(horizontal: false, vertical: true)
                HStack(spacing: 8) {
                    Button("Tentar de novo") { Task { await store.resume(torrent) } }
                        .buttonStyle(WindowButtonStyle(fill: WindowColor.text, ink: WindowColor.sidebar))
                    Button("Verificar de novo") { Task { await store.verify(torrent) } }
                        .buttonStyle(WindowButtonStyle(ink: WindowColor.deleteText, border: WindowColor.deleteEdge))
                        .disabled(!torrent.hasMetadata)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 14)
        .padding(.horizontal, 16)
        .background(WindowColor.rgb(0x2a1c19), in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.rgb(0x5a332c)) }
    }
}
